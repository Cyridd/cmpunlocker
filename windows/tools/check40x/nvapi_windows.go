package main

import (
	"fmt"
	"syscall"
	"unsafe"

	hxcore "40hxcore"
	"golang.org/x/sys/windows"
)

// NVIDIA's nvapi.h (NV_GPU_INFO_V2) and nvapi_interface.h. Version 1
// contains no core counts. Do not treat an unsupported query as zero.
type nvGPUInfoV2 struct {
	version, flags               uint32
	reserved                     uint64
	rayTracingCores, tensorCores uint32
	padding                      [14]uint32
}

type nvAPI struct {
	unload, enumerate, bus, slot, info uintptr
	displayID, displayGPU              uintptr
}

func openNVAPI() (*nvAPI, error) {
	q := windows.NewLazySystemDLL("nvapi64.dll").NewProc("nvapi_QueryInterface")
	if err := q.Find(); err != nil {
		return nil, fmt.Errorf("nvapi64.dll unavailable")
	}
	resolve := func(id uintptr) uintptr { addr, _, _ := q.Call(id); return addr }
	init := resolve(0x0150e828)
	if init == 0 {
		return nil, fmt.Errorf("NvAPI_Initialize unavailable")
	}
	if rc, _, _ := syscall.SyscallN(init); int32(rc) != 0 {
		return nil, fmt.Errorf("NvAPI_Initialize: %d", int32(rc))
	}
	return &nvAPI{
		unload:     resolve(0xd22bdd7e),
		enumerate:  resolve(0xe5ac921f), // NvAPI_EnumPhysicalGPUs
		bus:        resolve(0x1be0b8e5), // NvAPI_GPU_GetBusId
		slot:       resolve(0x2a0a350f), // NvAPI_GPU_GetBusSlotId
		info:       resolve(0xafd1b02c), // NvAPI_GPU_GetGPUInfo
		displayID:  resolve(0xae457190), // NvAPI_DISP_GetDisplayIdByDisplayName
		displayGPU: resolve(0x9ea74659), // NvAPI_SYS_GetPhysicalGpuFromDisplayId
	}, nil
}

func (nv *nvAPI) close() {
	if nv.unload != 0 {
		syscall.SyscallN(nv.unload)
	}
}

type nvAdapter struct {
	handle    uintptr
	bus, slot uint32
}

func (nv *nvAPI) adapters() ([]nvAdapter, error) {
	if nv.enumerate == 0 || nv.bus == 0 || nv.slot == 0 {
		return nil, fmt.Errorf("NVAPI PCI enumeration unavailable")
	}
	var handles [64]uintptr
	var count uint32
	rc, _, _ := syscall.SyscallN(nv.enumerate, uintptr(unsafe.Pointer(&handles[0])), uintptr(unsafe.Pointer(&count)))
	if int32(rc) != 0 || count > uint32(len(handles)) {
		return nil, fmt.Errorf("NvAPI_EnumPhysicalGPUs: %d, count=%d", int32(rc), count)
	}
	var adapters []nvAdapter
	for _, h := range handles[:count] {
		if h == 0 {
			continue
		}
		a := nvAdapter{handle: h}
		b, _, _ := syscall.SyscallN(nv.bus, h, uintptr(unsafe.Pointer(&a.bus)))
		s, _, _ := syscall.SyscallN(nv.slot, h, uintptr(unsafe.Pointer(&a.slot)))
		if int32(b) == 0 && int32(s) == 0 {
			adapters = append(adapters, a)
		}
	}
	return adapters, nil
}

// NVAPI's bus and slot calls provide no PCI domain. Only accept a unique
// function-zero match for the domain-zero GPU reported by RM.
func nvHandle(adapters []nvAdapter, g hxcore.GPUUnlockState) uintptr {
	if g.Domain != 0 || g.BDF == 0 || g.BDF&7 != 0 {
		return 0
	}
	var handle uintptr
	for _, a := range adapters {
		if a.bus == g.BDF>>8 && a.slot == (g.BDF>>3)&31 {
			if handle != 0 {
				return 0
			}
			handle = a.handle
		}
	}
	return handle
}

func validateRTCount(info nvGPUInfoV2, sm uint32) (*uint32, error) {
	// TU106 has at most 36 RT cores, one per active SM. DXVK-NVAPI
	// 0.9.3 returns a fixed RTX 4080 count even for Turing adapters.
	if info.rayTracingCores > 36 || sm > 0 && info.rayTracingCores > sm {
		return nil, fmt.Errorf("implausible NVAPI RT count for TU106 (%d)", info.rayTracingCores)
	}
	return &info.rayTracingCores, nil
}

func (nv *nvAPI) rtCount(handle uintptr, sm uint32) (*uint32, error) {
	if nv.info == 0 {
		return nil, fmt.Errorf("NvAPI_GPU_GetGPUInfo unavailable")
	}
	var info nvGPUInfoV2
	info.version = 2<<16 | uint32(unsafe.Sizeof(info))
	rc, _, _ := syscall.SyscallN(nv.info, handle, uintptr(unsafe.Pointer(&info)))
	if int32(rc) != 0 {
		return nil, fmt.Errorf("NvAPI_GPU_GetGPUInfo: %d", int32(rc))
	}
	return validateRTCount(info, sm)
}

func (nv *nvAPI) ownsDisplay(handle uintptr, name string) bool {
	if handle == 0 || nv.displayID == 0 || nv.displayGPU == 0 {
		return false
	}
	ascii := append([]byte(name), 0)
	var id uint32
	rc, _, _ := syscall.SyscallN(nv.displayID, uintptr(unsafe.Pointer(&ascii[0])), uintptr(unsafe.Pointer(&id)))
	if int32(rc) != 0 {
		return false
	}
	var owner uintptr
	rc, _, _ = syscall.SyscallN(nv.displayGPU, uintptr(id), uintptr(unsafe.Pointer(&owner)))
	return int32(rc) == 0 && owner == handle
}

// Run inside the timeout-bound GPU worker. Neither display detection nor
// the optional NVAPI library is a prerequisite for the compute checks.
func probeDisplays(cards []hxcore.GPUUnlockState) {
	if len(cards) == 0 {
		return
	}
	modes := activeModes()
	nv, err := openNVAPI()
	var adapters []nvAdapter
	if err == nil {
		defer nv.close()
		adapters, err = nv.adapters()
	}
	for i := range cards {
		g := &cards[i]
		if mode := modes[g.AdapterLUID]; mode != "" {
			g.Desktop = mode
			g.DesktopSource = "QueryDisplayConfig"
		}
		if err != nil {
			g.NVAPIError = err.Error()
			continue
		}
		handle := nvHandle(adapters, *g)
		if handle == 0 {
			g.NVAPIError = "no unique NVAPI PCI match"
			continue
		}
		count, infoErr := nv.rtCount(handle, g.SMCount)
		if infoErr != nil {
			g.NVAPIError = infoErr.Error()
		} else {
			g.RTCores = count
		}
		if g.Desktop == "" {
			g.Desktop = activeMode(func(d displayDevice) bool { return nv.ownsDisplay(handle, windows.UTF16ToString(d.name[:])) })
			if g.Desktop != "" {
				g.DesktopSource = "NVAPI / GDI"
			}
		}
	}
}
