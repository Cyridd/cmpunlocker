package hxcore

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"
)

// SS0 算力解锁寄存器偏移 (BAR0)
const SS0Offset = 0x409664

// SS1 偏移 (副标志) — v3.0 修正: 0x409668 是 SS0 只读回读镜像 (SS0_READOUT),
// 真正的 SS1 override 在 0x40966C (与 EFI REG_FEAT_OVR_SM_SPD_1 写入口一致)。
// 只影响 40HXCheck/诊断的 SS1 显示值, 不影响解锁判定 (判定只看 SS0)。
const SS1Offset = 0x40966C

// XveRbarCtlOffset: XVE 标准 PCIe Resizable BAR "Control" 寄存器 (BAR0 偏移)。
// size 字段 bits[13:8] = log2(BAR1 当前大小 / MiB); 2^13 MiB = 8 GiB = 满显存。
// 与 EFI 端 XVE_RBAR_CTL_OFF 同一寄存器同一编码。只读, 非破坏性。
// NVIDIA APP / 控制面板不显示 ReBAR — 这是 GPU-Z 式直接判定的读取口。
const XveRbarCtlOffset = 0x88bc0

// GPUUnlockState holds per-card measured compute/PCIe/ReBAR state.
type GPUUnlockState struct {
	BDF         uint32 // PCI BDF (bus<<8 | dev<<3 | fn)
	Speed       uint32 // PCIe gen (0=unknown)
	Width       uint32 // Negotiated link width lanes (0=unknown)
	TLS         uint32 // Target Link Speed (0=unknown)
	SS0         uint32
	SS1         uint32
	SS0OK       bool
	Unlocked    bool
	RebarOK     bool
	RebarSizeMB uint32
	RebarOn     bool
}

// FormatBDF formats a packed PCI BDF as "bb:dd.f" (lowercase hex).
func FormatBDF(bdf uint32) string {
	return fmt.Sprintf("%02x:%02x.%x", (bdf>>8)&0xFF, (bdf>>3)&0x1F, bdf&7)
}

// UnlockState: 一次"解锁是否成功"实测快照
type UnlockState struct {
	BridgeOK  bool   // \\.\40hxBridge 可打开
	WinRingOK bool   // \\.\WinRing0_1_2_0 可打开
	TSOK      bool   // \\.\ThrottleStop 可打开 (v2.5 BYOVD 通道)
	Speed     uint32 // PCIe gen (0=未知)
	Width     uint32 // 协商链路宽度 lanes (0=未知; ×1/×2/×4/×8/×16/×32)
	TLS       uint32 // Target only; it does not establish successful retraining.
	SS0       uint32 // 算力标志寄存器
	SS1       uint32
	SS0OK     bool // 成功读到 SS0
	Unlocked  bool // SS0 == 0x88888888
	// ReBAR (Resizable BAR / BAR1 显存映射窗口) 实测。NVIDIA APP / 控制面板
	// 完全不显示 ReBAR 状态 — 这里像 GPU-Z 一样读 XVE 标准 Resizable BAR
	// Control 的 size 字段直接判定当前 BAR1 大小与是否已放大。
	RebarOK     bool   // 成功读到 ReBAR 控制寄存器
	RebarSizeMB uint32 // 当前 BAR1 大小 (MiB), 由 size 字段 2^N 解码 (0=未读到)
	RebarOn     bool   // BAR1 已放大到满显存 (>=8 GiB) — 即 ReBAR 解锁生效
	// GPUs holds per-card measurements when one or more CMP 40HX cards are found.
	GPUs []GPUUnlockState
}

// 40HX 在 PCI 枚举里的 LocationInformation 形如 "PCI bus 1, device 0, function 0"
// (中文系统为 "PCI 总线 1, 设备 0, 功能 0")。跨语言兼容: 只抽数字 bus/dev/fn。
var locNumRe = regexp.MustCompile(`\d+`)

// FindGPUBDFsFromRegistry returns all unique, sorted CMP 40HX BDFs recorded
// under Enum\PCI\VEN_10DE&DEV_1F0B\*\LocationInformation.
func FindGPUBDFsFromRegistry() []uint32 {
	base, err := registry.OpenKey(registry.LOCAL_MACHINE, GpuEnumBase, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer base.Close()
	devs, err := base.ReadSubKeyNames(-1)
	if err != nil {
		return nil
	}
	seen := make(map[uint32]bool)
	var out []uint32
	for _, d := range devs {
		if !strings.Contains(d, GpuVenDev) {
			continue
		}
		dk, err := registry.OpenKey(registry.LOCAL_MACHINE, GpuEnumBase+`\`+d, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		insts, _ := dk.ReadSubKeyNames(-1)
		dk.Close()
		for _, inst := range insts {
			ik, err := registry.OpenKey(registry.LOCAL_MACHINE, GpuEnumBase+`\`+d+`\`+inst, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			loc, _, e := ik.GetStringValue("LocationInformation")
			ik.Close()
			if e != nil {
				continue
			}
			nums := locNumRe.FindAllString(loc, -1)
			if len(nums) >= 3 {
				var n [3]uint32
				for i := 0; i < 3; i++ {
					fmt.Sscanf(nums[i], "%d", &n[i])
				}
				if n[0] <= 255 && n[1] <= 31 && n[2] <= 7 {
					bdf := (n[0] << 8) | (n[1] << 3) | n[2]
					if !seen[bdf] {
						seen[bdf] = true
						out = append(out, bdf)
					}
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// FindGPUBDFFromRegistry: 从 Enum\PCI\VEN_10DE&DEV_1F0B 实例的
// LocationInformation 解析 BDF。用于 PCI config 扫描够不到的设备(寨板/多级桥接/
// 40HX 位于 bus>=8 等拓扑, issue #9 微星 B450+5600G 即此类)。
// 找不到返回 0,false。
func FindGPUBDFFromRegistry() (uint32, bool) {
	bdfs := FindGPUBDFsFromRegistry()
	if len(bdfs) == 0 {
		return 0, false
	}
	return bdfs[0], true
}

// FindAllGPUPCI locates every CMP 40HX (0x1F0B10DE) on the PCI bus, sorted by
// BDF. It probes Windows' present PCI inventory and registry candidates first
// to avoid scanning empty buses, and falls back to a full 0..255 bus scan if
// needed.
func FindAllGPUPCI(wh syscall.Handle) []uint32 {
	known := FindGPUBDFsFromRegistry()
	present, err := presentPCIBDFs()
	return findAllGPUPCI(func(bdf, reg uint32) (uint32, error) {
		return PciRd(wh, bdf, reg)
	}, known, present, err == nil)
}

func findAllGPUPCI(read func(uint32, uint32) (uint32, error), knownBDFs, presentBDFs []uint32, hasPresent bool) []uint32 {
	matches := func(id uint32) bool { return id == 0x1F0B10DE }
	if hasPresent {
		seen := make(map[uint32]bool, len(presentBDFs)+len(knownBDFs))
		candidates := make([]uint32, 0, len(presentBDFs)+len(knownBDFs))
		for _, bdf := range presentBDFs {
			if bdf <= 0xFFFF && !seen[bdf] {
				seen[bdf] = true
				candidates = append(candidates, bdf)
			}
		}
		for _, bdf := range knownBDFs {
			if bdf <= 0xFFFF && !seen[bdf] {
				seen[bdf] = true
				candidates = append(candidates, bdf)
			}
		}
		sort.Slice(candidates, func(i, j int) bool { return candidates[i] < candidates[j] })
		var found []uint32
		for _, bdf := range candidates {
			if id, err := read(bdf, 0); err == nil && matches(id) {
				found = append(found, bdf)
			}
		}
		if len(found) > 0 {
			return found
		}
	}
	var found []uint32
	for bus := uint32(0); bus < 256; bus++ {
		for dev := uint32(0); dev < 32; dev++ {
			for fn := uint32(0); fn < 8; fn++ {
				bdf := (bus << 8) | (dev << 3) | fn
				id, err := read(bdf, 0)
				if err != nil || id&0xFFFF == 0xFFFF || id&0xFFFF == 0 {
					if fn == 0 {
						break
					}
					continue
				}
				if matches(id) {
					found = append(found, bdf)
				}
				if fn == 0 {
					header, err := read(bdf, 0x0C)
					if err == nil && header != 0xFFFFFFFF && header&(1<<23) == 0 {
						break
					}
				}
			}
		}
	}
	return found
}

// FindGPUPCI verifies Windows' known location before probing other PCI devices.
// The fallback covers all buses, including high-bus and multifunction devices.
func FindGPUPCI(wh syscall.Handle) (uint32, bool) {
	bdf, known := FindGPUBDFFromRegistry()
	return findGPUPCI(func(bdf, reg uint32) (uint32, error) {
		return PciRd(wh, bdf, reg)
	}, bdf, known)
}

func findGPUPCI(read func(uint32, uint32) (uint32, error), knownBDF uint32, known bool) (uint32, bool) {
	matches := func(id uint32) bool { return id == 0x1F0B10DE }
	if known && knownBDF <= 0xFFFF {
		if id, err := read(knownBDF, 0); err == nil && matches(id) {
			return knownBDF, true
		}
	}
	for bus := uint32(0); bus < 256; bus++ {
		for dev := uint32(0); dev < 32; dev++ {
			for fn := uint32(0); fn < 8; fn++ {
				bdf := (bus << 8) | (dev << 3) | fn
				id, err := read(bdf, 0)
				if err != nil || id&0xFFFF == 0xFFFF || id&0xFFFF == 0 {
					if fn == 0 {
						break
					} // No function 0, so no physical device.
					continue
				}
				if matches(id) {
					return bdf, true
				}
				if fn == 0 {
					header, err := read(bdf, 0x0C)
					if err == nil && header != 0xFFFFFFFF && header&(1<<23) == 0 {
						break // A single-function device has no functions 1..7.
					}
				}
			}
		}
	}
	return 0, false
}

// ReadUnlockState: 打开两驱动并读 SS0/SS1/链路速率。
// retries: 驱动未就绪(刚进桌面驱动还在加载)时的重试次数;
// delayMs: 每次重试间隔。适合登录后立刻调用时等待驱动就绪。
func ReadUnlockState(retries int, delayMs int) *UnlockState {
	st := &UnlockState{}
	bh, err1 := OpenDevice(`\\.\40hxBridge`)
	wh, err2 := OpenDevice(`\\.\WinRing0_1_2_0`)
	for i := 0; (err1 != nil || err2 != nil) && i < retries; i++ {
		if err1 != nil {
			bh, err1 = OpenDevice(`\\.\40hxBridge`)
		}
		if err2 != nil {
			wh, err2 = OpenDevice(`\\.\WinRing0_1_2_0`)
		}
		time.Sleep(time.Duration(delayMs) * time.Millisecond)
	}
	if err1 != nil || err2 != nil {
		if err1 != nil {
			CloseHandle(bh)
		}
		if err2 != nil {
			CloseHandle(wh)
		}
		return st
	}
	defer CloseHandle(bh)
	defer CloseHandle(wh)
	st.BridgeOK, st.WinRingOK = true, true

	// PCIe gen: 先按 VEN/DEV 定位 40HX 的 BDF, 再读它的 link speed
	// (不校验设备身份会误读其它 PCIe 设备的速率 — 多卡/非 bus1 拓扑的坑)
	if bdf, ok := FindGPUPCI(wh); ok {
		st.Speed = LinkSpeed(wh, bdf)
	}
	if v, err := Bar0Rd(bh, SS0Offset); err == nil {
		st.SS0, st.SS0OK = v, true
		st.Unlocked = v == 0x88888888
	}
	if v, err := Bar0Rd(bh, SS1Offset); err == nil {
		st.SS1 = v
	}
	return st
}

// summarizeUnlockStates aggregates per-GPU snapshots into the top-level fields
// of UnlockState. For a single GPU, all fields match that GPU directly. For
// multiple GPUs, aggregate fields are conservative (minimum speed/width/TLS,
// Unlocked and RebarOn true only when every GPU satisfies them).
func summarizeUnlockStates(gpus []GPUUnlockState, st *UnlockState) {
	st.GPUs = gpus
	if len(gpus) == 0 {
		return
	}
	if len(gpus) == 1 {
		g := gpus[0]
		st.Speed = g.Speed
		st.Width = g.Width
		st.TLS = g.TLS
		st.SS0 = g.SS0
		st.SS1 = g.SS1
		st.SS0OK = g.SS0OK
		st.Unlocked = g.Unlocked
		st.RebarOK = g.RebarOK
		st.RebarSizeMB = g.RebarSizeMB
		st.RebarOn = g.RebarOn
		return
	}
	allSS0OK := true
	allUnlocked := true
	anySS0OK := false
	firstLockedIdx := -1
	firstSS0Idx := -1
	minSpeed := gpus[0].Speed
	minWidth := gpus[0].Width
	var minTLS uint32
	anyRebarOK := false
	allRebarOn := true
	var minRebarMB uint32
	for i, g := range gpus {
		if g.Speed < minSpeed {
			minSpeed = g.Speed
		}
		if g.Width < minWidth {
			minWidth = g.Width
		}
		if g.TLS > 0 && (minTLS == 0 || g.TLS < minTLS) {
			minTLS = g.TLS
		}
		if g.SS0OK {
			anySS0OK = true
			if firstSS0Idx < 0 {
				firstSS0Idx = i
			}
			if !g.Unlocked {
				allUnlocked = false
				if firstLockedIdx < 0 {
					firstLockedIdx = i
				}
			}
		} else {
			allSS0OK = false
			allUnlocked = false
		}
		if g.RebarOK {
			if !anyRebarOK || g.RebarSizeMB < minRebarMB {
				minRebarMB = g.RebarSizeMB
			}
			anyRebarOK = true
			if !g.RebarOn {
				allRebarOn = false
			}
		} else {
			allRebarOn = false
		}
	}
	st.Speed = minSpeed
	st.Width = minWidth
	st.TLS = minTLS
	st.SS0OK = anySS0OK
	st.Unlocked = allSS0OK && allUnlocked
	if firstLockedIdx >= 0 {
		st.SS0 = gpus[firstLockedIdx].SS0
		st.SS1 = gpus[firstLockedIdx].SS1
	} else if firstSS0Idx >= 0 {
		st.SS0 = gpus[firstSS0Idx].SS0
		st.SS1 = gpus[firstSS0Idx].SS1
	}
	st.RebarOK = anyRebarOK
	st.RebarOn = anyRebarOK && allRebarOn
	st.RebarSizeMB = minRebarMB
}

// ReadUnlockStateV2: v2.5 通道 — WinRing0(config: 链路/找卡/BAR0 基址) +
// ThrottleStop(BYOVD, 读 SS0/SS1)。普通模式、无 40hx_bridge、无测试签名也能判定。
func ReadUnlockStateV2(retries int, delayMs int) *UnlockState {
	st := &UnlockState{}
	wh, err2 := OpenDevice(`\\.\WinRing0_1_2_0`)
	for i := 0; err2 != nil && i < retries; i++ {
		wh, err2 = OpenDevice(`\\.\WinRing0_1_2_0`)
		time.Sleep(time.Duration(delayMs) * time.Millisecond)
	}
	if err2 != nil {
		return st // 无 WinRing0 就无法读 config / BAR0 基址
	}
	defer CloseHandle(wh)
	st.WinRingOK = true

	bdfs := FindAllGPUPCI(wh)
	if len(bdfs) == 0 {
		return st
	}

	gpus := make([]GPUUnlockState, 0, len(bdfs))
	for _, bdf := range bdfs {
		gpus = append(gpus, GPUUnlockState{
			BDF:   bdf,
			Speed: LinkSpeed(wh, bdf),
			Width: LinkWidth(wh, bdf),
			TLS:   TargetLinkSpeed(wh, bdf),
		})
	}

	// v2.5: ThrottleStop BYOVD 通道
	th, err3 := OpenThrottleStop()
	for i := 0; err3 != nil && i < retries; i++ {
		th, err3 = OpenThrottleStop()
		time.Sleep(time.Duration(delayMs) * time.Millisecond)
	}
	if err3 != nil {
		summarizeUnlockStates(gpus, st)
		return st
	}
	defer CloseHandle(th)
	st.TSOK = true

	for i := range gpus {
		bar0, err := GPUBar0(wh, gpus[i].BDF)
		if err != nil {
			continue
		}
		if v, err := TSRead(th, bar0+SS0Offset); err == nil {
			gpus[i].SS0, gpus[i].SS0OK, gpus[i].Unlocked = v, true, v == 0x88888888
		}
		if v, err := TSRead(th, bar0+SS1Offset); err == nil {
			gpus[i].SS1 = v
		}
		// ReBAR 实测: 读 XVE 标准 Resizable BAR Control (BAR0+0x88bc0)。size 字段
		// bits[13:8] = log2(MiB); 2^13 MiB = 8 GiB = 满显存放大 (解锁 EFI 的目标)。
		// 只读, 与 EFI u40x_rebar_try 读同一寄存器同一编码 — 非破坏性。
		if v, err := TSRead(th, bar0+XveRbarCtlOffset); err == nil {
			enc := (v >> 8) & 0x3F
			if enc < 32 { // Avoid shift overflow; 6=64 MiB stock, 13=8 GiB unlocked.
				gpus[i].RebarOK = true
				gpus[i].RebarSizeMB = uint32(1) << enc
				gpus[i].RebarOn = gpus[i].RebarSizeMB >= 8192 // >=8 GiB = 满显存
			}
		}
	}
	summarizeUnlockStates(gpus, st)
	return st
}

// ScServiceRunning: 查询服务是否 RUNNING (sc.exe query)
// 返回 false 表示查询失败或未运行。
func ScServiceRunning(name string) bool {
	out, err := RunOut("sc.exe", "query", name)
	if err != nil {
		return false
	}
	return strings.Contains(out, "RUNNING") || strings.Contains(strings.ToLower(out), "running")
}
