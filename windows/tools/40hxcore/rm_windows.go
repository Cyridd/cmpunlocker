//go:build windows

package hxcore

import (
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modGdi32                = syscall.NewLazyDLL("gdi32.dll")
	procD3DKMTEnumAdapters2 = modGdi32.NewProc("D3DKMTEnumAdapters2")
	procD3DKMTEscape        = modGdi32.NewProc("D3DKMTEscape")
	procD3DKMTCloseAdapter  = modGdi32.NewProc("D3DKMTCloseAdapter")
)

type d3dkmtLuid struct {
	LowPart  uint32
	HighPart int32
}

type d3dkmtAdapterInfo struct {
	HAdapter                     uint32
	AdapterLuid                  d3dkmtLuid
	NumOfSources                 uint32
	BPresentMoveRegionsPreferred int32
}

type d3dkmtEnumAdapters2 struct {
	NumAdapters uint32
	_pad        uint32
	PAdapters   uintptr
}

type d3dkmtEscape struct {
	HAdapter              uint32
	HDevice               uint32
	Type                  uint32
	Flags                 uint32
	PPrivateDriverData    uintptr
	PrivateDriverDataSize uint32
	HContext              uint32
}

type d3dkmtCloseAdapter struct {
	HAdapter uint32
}

// RmGPUInfo holds live per-GPU PCIe and BAR1 state queried through nvlddmkm RM.
type RmGPUInfo struct {
	GpuID       uint32
	Domain      uint32
	Bus         uint16
	Slot        uint16
	BDF         uint32 // bus<<8 | slot<<3
	Transport   string
	Link        RmLinkInfo
	RebarOK     bool
	RebarSizeMB uint32
	RebarOn     bool
}

type rmTransport interface {
	name() string
	escape(buf []byte) error
}

type d3dkmtTransport struct {
	hAdapter uint32
}

func (t *d3dkmtTransport) name() string {
	return fmt.Sprintf("D3DKMTEscape(adapter=0x%x)", t.hAdapter)
}

func (t *d3dkmtTransport) escape(buf []byte) error {
	if len(buf) == 0 {
		return errors.New("empty escape buffer")
	}
	req := d3dkmtEscape{
		HAdapter:              t.hAdapter,
		Type:                  0,
		PPrivateDriverData:    uintptr(unsafe.Pointer(&buf[0])),
		PrivateDriverDataSize: uint32(len(buf)),
	}
	r, _, _ := procD3DKMTEscape.Call(uintptr(unsafe.Pointer(&req)))
	runtime.KeepAlive(buf)
	if int32(r) < 0 {
		return fmt.Errorf("D3DKMTEscape failed: NTSTATUS=0x%08x", uint32(r))
	}
	return nil
}

type nvAdminTransport struct {
	handle    windows.Handle
	adapterID uint32
}

func (t *nvAdminTransport) name() string {
	return fmt.Sprintf("NvAdminDevice(adapter=0x%x)", t.adapterID)
}

func (t *nvAdminTransport) escape(buf []byte) error {
	wrapped := wrapNvAdminEscape(t.adapterID, buf)
	var returned uint32
	err := windows.DeviceIoControl(
		t.handle,
		ioctlNvAdminEscape,
		&wrapped[0], uint32(len(wrapped)),
		&wrapped[0], uint32(len(wrapped)),
		&returned, nil,
	)
	if err != nil {
		return fmt.Errorf("DeviceIoControl(NvAdminEscape) failed: %w", err)
	}
	copy(buf, wrapped[nvAdminHeaderBytes:])
	return nil
}

type rmSession struct {
	tr        rmTransport
	usePtrEsc bool
	hClient   uint32
}

func (s *rmSession) alloc(hRoot, hParent, hNew, class uint32, params []byte) (uint32, uint32, error) {
	if !s.usePtrEsc {
		pkt := buildRmAllocInlinePacket(hRoot, hParent, hNew, class, params)
		if err := s.tr.escape(pkt); err != nil {
			return 0, 0, err
		}
		outHandle, st, escRes, err := parseRmAllocInlinePacket(pkt, params)
		if err != nil {
			return 0, 0, err
		}
		if escRes < 1 {
			return 0, 0, fmt.Errorf("RM_ALLOC_INLINE rejected (escResult=%d)", escRes)
		}
		if outHandle == 0 && class == nv01RootClient && len(params) >= 4 {
			outHandle = binary.LittleEndian.Uint32(params[0:4])
		}
		return outHandle, st, nil
	}
	var ptr uint64
	if len(params) > 0 {
		ptr = uint64(uintptr(unsafe.Pointer(&params[0])))
	}
	pkt := buildRmAlloc21Packet(hRoot, hParent, hNew, class, ptr)
	err := s.tr.escape(pkt)
	runtime.KeepAlive(params)
	if err != nil {
		return 0, 0, err
	}
	outHandle, st, escRes, err := parseRmAlloc21Packet(pkt)
	if err != nil {
		return 0, 0, err
	}
	if escRes < 1 {
		return 0, 0, fmt.Errorf("RM_ALLOC_NVOS21 rejected (escResult=%d)", escRes)
	}
	if outHandle == 0 && class == nv01RootClient && len(params) >= 4 {
		outHandle = binary.LittleEndian.Uint32(params[0:4])
	}
	return outHandle, st, nil
}

func (s *rmSession) control(hObject, cmd uint32, params []byte) (uint32, error) {
	if !s.usePtrEsc {
		pkt := buildRmControlInlinePacket(s.hClient, hObject, cmd, params)
		if err := s.tr.escape(pkt); err != nil {
			return 0, err
		}
		st, escRes, err := parseRmControlInlinePacket(pkt, params)
		if err != nil {
			return 0, err
		}
		if escRes < 1 {
			return 0, fmt.Errorf("RM_CONTROL_INLINE(0x%x) rejected (escResult=%d)", cmd, escRes)
		}
		return st, nil
	}
	var ptr uint64
	if len(params) > 0 {
		ptr = uint64(uintptr(unsafe.Pointer(&params[0])))
	}
	pkt := buildRmControl54Packet(s.hClient, hObject, cmd, ptr, uint32(len(params)))
	err := s.tr.escape(pkt)
	runtime.KeepAlive(params)
	if err != nil {
		return 0, err
	}
	st, escRes, err := parseRmControl54Packet(pkt)
	if err != nil {
		return 0, err
	}
	if escRes < 1 {
		return 0, fmt.Errorf("RM_CONTROL(0x%x) rejected (escResult=%d)", cmd, escRes)
	}
	return st, nil
}

func (s *rmSession) free(hParent, hObj uint32) {
	if s.hClient == 0 || hObj == 0 {
		return
	}
	pkt := buildRmFreePacket(s.hClient, hParent, hObj)
	_ = s.tr.escape(pkt)
}

func openRmSession(tr rmTransport, allowPtrFallback bool) (*rmSession, error) {
	s := &rmSession{tr: tr}
	rootParams := make([]byte, 4)
	hClient, st, err := s.alloc(0, 0, 0, nv01RootClient, rootParams)
	if err != nil && allowPtrFallback {
		s.usePtrEsc = true
		clear(rootParams)
		hClient, st, err = s.alloc(0, 0, 0, nv01RootClient, rootParams)
	}
	if err != nil {
		return nil, err
	}
	if st != 0 || hClient == 0 {
		return nil, fmt.Errorf("NV01_ROOT_CLIENT alloc failed: status=0x%x hClient=0x%x", st, hClient)
	}
	s.hClient = hClient
	return s, nil
}

func enumD3DKMTAdapters() ([]uint32, error) {
	if err := procD3DKMTEnumAdapters2.Find(); err != nil {
		return nil, err
	}
	var q d3dkmtEnumAdapters2
	r, _, _ := procD3DKMTEnumAdapters2.Call(uintptr(unsafe.Pointer(&q)))
	if int32(r) < 0 {
		return nil, fmt.Errorf("D3DKMTEnumAdapters2(count) failed: NTSTATUS=0x%08x", uint32(r))
	}
	if q.NumAdapters == 0 {
		return nil, nil
	}
	infos := make([]d3dkmtAdapterInfo, q.NumAdapters)
	q.PAdapters = uintptr(unsafe.Pointer(&infos[0]))
	r, _, _ = procD3DKMTEnumAdapters2.Call(uintptr(unsafe.Pointer(&q)))
	runtime.KeepAlive(infos)
	if int32(r) < 0 {
		return nil, fmt.Errorf("D3DKMTEnumAdapters2(list) failed: NTSTATUS=0x%08x", uint32(r))
	}
	handles := make([]uint32, 0, q.NumAdapters)
	for i := uint32(0); i < q.NumAdapters && int(i) < len(infos); i++ {
		if infos[i].HAdapter != 0 {
			handles = append(handles, infos[i].HAdapter)
		}
	}
	return handles, nil
}

func closeD3DKMTAdapters(handles []uint32) {
	for _, h := range handles {
		req := d3dkmtCloseAdapter{HAdapter: h}
		_, _, _ = procD3DKMTCloseAdapter.Call(uintptr(unsafe.Pointer(&req)))
	}
}

func openNvAdminDevice() (windows.Handle, []uint32, error) {
	path, err := windows.UTF16PtrFromString(`\\.\NvAdminDevice`)
	if err != nil {
		return windows.InvalidHandle, nil, err
	}
	h, err := windows.CreateFile(
		path,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil,
		windows.OPEN_EXISTING,
		0,
		0,
	)
	if err != nil {
		return windows.InvalidHandle, nil, err
	}
	seen := make(map[uint32]bool)
	var ids []uint32
	for _, mode := range []uint32{nvAdminModeWDDM, nvAdminModeTCC} {
		buf := buildNvAdminEnumAdapters(mode)
		var returned uint32
		if ioErr := windows.DeviceIoControl(
			h, ioctlNvAdminEnumAdapters,
			&buf[0], uint32(len(buf)),
			&buf[0], uint32(len(buf)),
			&returned, nil,
		); ioErr != nil {
			continue
		}
		parsed, pErr := parseNvAdminEnumAdapters(buf)
		if pErr != nil {
			continue
		}
		for _, id := range parsed {
			if id != 0 && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		_ = windows.CloseHandle(h)
		return windows.InvalidHandle, nil, errors.New("NvAdminDevice reported 0 adapters")
	}
	return h, ids, nil
}

func visitRmCMP40GPUs(fn func(s *rmSession, hSub uint32, info *RmGPUInfo) error) ([]RmGPUInfo, []string, error) {
	knownCmp40BDFs := make(map[uint32]bool)
	for _, bdf := range FindGPUBDFsFromRegistry() {
		knownCmp40BDFs[bdf] = true
	}
	seen := make(map[uint32]bool)
	var gpus []RmGPUInfo
	var transportErrs []string
	var firstErr error

	runSession := func(s *rmSession) {
		defer s.free(s.hClient, s.hClient)
		attachedBuf := make([]byte, 128)
		st, err := s.control(s.hClient, nv0000CtrlGpuGetAttachedIDs, attachedBuf)
		if err != nil {
			transportErrs = append(transportErrs, fmt.Sprintf("%s: %v", s.tr.name(), err))
			return
		}
		ids := parseAttachedIDsParams(attachedBuf)
		if st != 0 || len(ids) == 0 {
			attachBuf := buildAttachAllIDsParams()
			_, _ = s.control(s.hClient, nv0000CtrlGpuAttachIDs, attachBuf)
			clear(attachedBuf)
			st, err = s.control(s.hClient, nv0000CtrlGpuGetAttachedIDs, attachedBuf)
			if err != nil || st != 0 {
				return
			}
			ids = parseAttachedIDsParams(attachedBuf)
		}
		for idx, gpuID := range ids {
			if seen[gpuID] {
				continue
			}
			pciBuf := buildGetPciInfoParams(gpuID)
			var domain uint32
			var bus, slot uint16
			if pciSt, pciErr := s.control(s.hClient, nv0000CtrlGpuGetPciInfo, pciBuf); pciErr == nil && pciSt == 0 {
				domain, bus, slot, _ = parseGetPciInfoParams(pciBuf)
			}
			idInfoBuf := buildGetIDInfoParams(gpuID)
			idSt, idErr := s.control(s.hClient, nv0000CtrlGpuGetIDInfo, idInfoBuf)
			if idErr != nil || idSt != 0 {
				continue
			}
			devInst, subInst, err := parseGetIDInfoParams(idInfoBuf)
			if err != nil {
				continue
			}
			hDev := uint32(0x10000001 + idx)
			hSub := uint32(0x20000001 + idx)
			if _, allocSt, allocErr := s.alloc(s.hClient, s.hClient, hDev, nv01Device0, buildNv0080AllocParams(devInst, s.hClient)); allocErr != nil || allocSt != 0 {
				continue
			}
			if _, allocSt, allocErr := s.alloc(s.hClient, hDev, hSub, nv20Subdevice0, buildNv2080AllocParams(subInst)); allocErr != nil || allocSt != 0 {
				s.free(s.hClient, hDev)
				continue
			}

			func() {
				defer s.free(hDev, hSub)
				defer s.free(s.hClient, hDev)

				devPciBuf := make([]byte, 16)
				st, err := s.control(hSub, nv2080CtrlBusGetPciInfo, devPciBuf)
				if err != nil || st != 0 {
					return
				}
				pciDevID := binary.LittleEndian.Uint32(devPciBuf[0:4])
				bdf := (uint32(bus) << 8) | (uint32(slot) << 3)
				if pciDevID != cmp40PciDevID &&
					!((pciDevID == cmp40SwappedDevID2060S || pciDevID == cmp40SwappedDevID2070) && knownCmp40BDFs[bdf]) {
					return
				}
				seen[gpuID] = true

				info := RmGPUInfo{
					GpuID:     gpuID,
					Domain:    domain,
					Bus:       bus,
					Slot:      slot,
					BDF:       bdf,
					Transport: s.tr.name(),
				}
				infoBuf := buildBusGetInfoV2Params()
				if st, err := s.control(hSub, nv2080CtrlBusGetInfoV2, infoBuf); err == nil && st == 0 {
					if parsed, pErr := parseBusGetInfoV2Params(infoBuf); pErr == nil {
						info.Link = parsed
					}
				}
				barBuf := buildBusGetPciBarInfoParams()
				if st, err := s.control(hSub, nv2080CtrlBusGetPciBarInfo, barBuf); err == nil && st == 0 {
					if bar1, ok := parseBusGetPciBarInfoBar1MiB(barBuf); ok {
						info.RebarOK = true
						info.RebarSizeMB = bar1
						info.RebarOn = bar1 >= 8192
					}
				}
				if fn != nil {
					if err := fn(s, hSub, &info); err != nil && firstErr == nil {
						firstErr = err
					}
				}
				gpus = append(gpus, info)
			}()
		}
	}

	if h, adapterIDs, err := openNvAdminDevice(); err == nil {
		defer windows.CloseHandle(h)
		for _, id := range adapterIDs {
			tr := &nvAdminTransport{handle: h, adapterID: id}
			s, sErr := openRmSession(tr, true)
			if sErr != nil {
				transportErrs = append(transportErrs, fmt.Sprintf("%s: %v", tr.name(), sErr))
				continue
			}
			runSession(s)
		}
	} else {
		transportErrs = append(transportErrs, fmt.Sprintf("NvAdminDevice: %v", err))
	}

	if len(gpus) == 0 {
		if handles, err := enumD3DKMTAdapters(); err == nil {
			defer closeD3DKMTAdapters(handles)
			for _, hAdapter := range handles {
				tr := &d3dkmtTransport{hAdapter: hAdapter}
				s, sErr := openRmSession(tr, false)
				if sErr != nil {
					continue
				}
				runSession(s)
			}
		} else {
			transportErrs = append(transportErrs, fmt.Sprintf("D3DKMTEnumAdapters2: %v", err))
		}
	}

	sort.Slice(gpus, func(i, j int) bool {
		if gpus[i].Domain != gpus[j].Domain {
			return gpus[i].Domain < gpus[j].Domain
		}
		return gpus[i].BDF < gpus[j].BDF
	})
	return gpus, transportErrs, firstErr
}

// QueryRmGPUs returns read-only PCIe link and BAR1 information for all CMP 40HX GPUs
// through nvlddmkm RM escapes (without loading any third-party kernel driver).
func QueryRmGPUs() ([]RmGPUInfo, []string) {
	gpus, transportErrs, _ := visitRmCMP40GPUs(nil)
	return gpus, transportErrs
}

// Issue #50 describes one display configuration. RM link data alone cannot
// tell whether this GPU drives a monitor or which P-state it is in.
func (link RmLinkInfo) displayRetryHint(status uint32) string {
	if status != nvErrNotSupported || link.SpeedChangesDisabled || !Gen3Reached(link.CapGen) ||
		(link.CurSpeed != 1 && link.CurSpeed != 2) {
		return ""
	}
	return T(
		"If this 40HX drives a display, try moving the display to another GPU. Run 40HXInstaller.exe -gen3 while the 40HX is idle, then check the link under load.",
		"Если монитор подключён к этой 40HX, попробуйте переключить его на другую видеокарту. Запустите 40HXInstaller.exe -gen3 в простое 40HX, затем проверьте скорость под нагрузкой.",
		"如果此 40HX 正在驱动显示器，请尝试将显示器接到其他显卡。待 40HX 空闲时运行 40HXInstaller.exe -gen3，然后在负载下检查链路速率。",
	)
}

// Gen3DisplayHint pairs a saved refusal with the current link on the same GPU.
func (link RmLinkInfo) Gen3DisplayHint(status, bdf string) string {
	if !LastGen3Unsupported(status, bdf) {
		return ""
	}
	hint := link.displayRetryHint(nvErrNotSupported)
	if hint == "" {
		return ""
	}
	return fmt.Sprintf(T(
		"GPU %s returned 0x56 on the last Gen3 attempt. %s",
		"GPU %s вернул 0x56 при последней попытке включить Gen3. %s",
		"GPU %s 在上次尝试切换到 Gen3 时返回了 0x56。%s",
	), bdf, hint)
}

// TrainPcieGen3 switches every detected CMP 40HX GPU to PCIe Gen3 (8.0 GT/s) via
// NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED (2 -> 3) with retries for transient RM init states.
func TrainPcieGen3(logf func(format string, args ...any)) (found int, trained int, transportErrs []string, err error) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	gpus, trErrs, cbErr := visitRmCMP40GPUs(func(s *rmSession, hSub uint32, info *RmGPUInfo) error {
		bdfStr := fmt.Sprintf("%04x:%02x:%02x.0", info.Domain, info.Bus, info.Slot)
		logf("[Gen3] %s (gpu_id=0x%x via %s): before cur=Gen%d x%d max=Gen%d x%d (%s)\n",
			bdfStr, info.GpuID, info.Transport,
			info.Link.CurSpeed, info.Link.CurWidth, info.Link.MaxSpeed, info.Link.MaxWidth,
			info.Link.GenInfoString())

		if Gen3Reached(info.Link.CurSpeed) {
			logf("[Gen3] %s already running at Gen%d x%d.\n", bdfStr, info.Link.CurSpeed, info.Link.CurWidth)
			trained++
			return nil
		}
		if info.Link.MissingGen3() {
			return fmt.Errorf("GPU %s (max=Gen%d, cap=Gen%d). %s",
				bdfStr, info.Link.MaxSpeed, info.Link.CapGen, Gen3PowerOffHint())
		}
		if info.Link.MaxSpeed == 0 && info.Link.CapGen == 0 {
			return fmt.Errorf(T(
				"GPU %s. RM could not report the supported PCIe speed.",
				"GPU %s. Не удалось получить от RM поддерживаемую скорость PCIe.",
				"GPU %s。无法从 RM 获取支持的 PCIe 速率。",
			), bdfStr)
		}

		for _, targetSpeed := range []uint32{2, 3} {
			if targetSpeed == 2 && info.Link.CurSpeed == 2 {
				continue
			}
			var setSt uint32
			for attempt := 0; ; attempt++ {
				sp := buildSetPcieSpeedParams(targetSpeed)
				var callErr error
				setSt, callErr = s.control(hSub, nv2080CtrlBusSetPcieSpeed, sp)
				if callErr != nil {
					return fmt.Errorf("GPU %s SET_PCIE_SPEED(%d) transport error: %w", bdfStr, targetSpeed, callErr)
				}
				if setSt == 0 || attempt >= gen3DefaultRetries || !retryPcieSpeed(setSt, info.Link) {
					break
				}
				logf("[Gen3] %s SET_PCIE_SPEED(%d) status=0x%x; retry %d/%d in %d ms\n",
					bdfStr, targetSpeed, setSt, attempt+1, gen3DefaultRetries, gen3DefaultRetryDelayMs)
				time.Sleep(time.Duration(gen3DefaultRetryDelayMs) * time.Millisecond)
			}
			logf("[Gen3] %s gpu_id=0x%x SET_PCIE_SPEED(%d) -> status=0x%x\n", bdfStr, info.GpuID, targetSpeed, setSt)
			if setSt != 0 {
				if hint := info.Link.displayRetryHint(setSt); hint != "" {
					logf("[Gen3] %s %s\n", bdfStr, hint)
				}
				return pcieSpeedError(bdfStr, targetSpeed, setSt, info.Link)
			}
			if targetSpeed == 2 {
				time.Sleep(200 * time.Millisecond)
			}
		}

		afterBuf := buildBusGetInfoV2Params()
		st, callErr := s.control(hSub, nv2080CtrlBusGetInfoV2, afterBuf)
		if callErr != nil || st != 0 {
			return fmt.Errorf("GPU %s post-switch BUS_GET_INFO_V2 failed (st=0x%x err=%v)", bdfStr, st, callErr)
		}
		after, pErr := parseBusGetInfoV2Params(afterBuf)
		if pErr != nil {
			return pErr
		}
		info.Link = after
		logf("[Gen3] %s after: cur=Gen%d x%d max=Gen%d x%d\n",
			bdfStr, after.CurSpeed, after.CurWidth, after.MaxSpeed, after.MaxWidth)
		if !Gen3Reached(after.CurSpeed) {
			return fmt.Errorf("GPU %s link stayed at Gen%d x%d after SET_PCIE_SPEED(3)", bdfStr, after.CurSpeed, after.CurWidth)
		}
		trained++
		return nil
	})
	return len(gpus), trained, trErrs, cbErr
}
