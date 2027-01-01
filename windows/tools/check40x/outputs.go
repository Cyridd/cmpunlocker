package main

import (
	"errors"
	"fmt"
	"strings"
	"unsafe"

	hxcore "40hxcore"
	"github.com/lxn/win"
	"golang.org/x/sys/windows"
)

type diagnostics struct {
	state                                *hxcore.UnlockState
	efi                                  efiFacts
	summary, report, gsp, profile, audio string
	benchmark, attention                 bool
}

func unknown() string { return tr("Unavailable", "Нет данных", "不可用") }

func (d *diagnostics) detectOutputs() {
	d.profile, d.audio = unknown(), unknown()
	// The ASUS profile is restricted to one card. Never attribute another
	// GPU's primary monitor or HDA function to the current selection.
	if len(d.state.GPUs) != 1 {
		return
	}
	d.audio = audioStatus(d.state.GPUs[0])
	t, err := hxcore.CurrentDisplayTarget()
	if err != nil {
		return
	}
	g := &d.state.GPUs[0]
	if g.Desktop == "" {
		g.Desktop = activeMode(func(device displayDevice) bool {
			key := windows.UTF16ToString(device.key[:])
			return strings.HasSuffix(strings.ToUpper(key), "\\"+strings.ToUpper(t.DriverKey()))
		})
		if g.Desktop != "" {
			g.DesktopSource = "GDI"
		}
	}
	mode, err := t.CheckRegistry()
	if err != nil {
		return
	}
	switch {
	case mode.IsRTX2070():
		d.profile = "ASUS RTX 2070"
	case mode.IsDPPlus():
		d.profile = "V19 DP++"
	default:
		d.profile = "V19"
	}
	d.profile += " · " + string(t.Device)
}

// DISPLAY_DEVICEW as defined by Win32. Match the driver class slot, since
// another adapter can share the same vendor and device IDs.
type displayDevice struct {
	size        uint32
	name        [32]uint16
	description [128]uint16
	flags       uint32
	id, key     [128]uint16
}

func activeMode(matches func(displayDevice) bool) string {
	dll := windows.NewLazySystemDLL("user32.dll")
	enum := dll.NewProc("EnumDisplayDevicesW")
	settings := dll.NewProc("EnumDisplaySettingsW")
	if enum.Find() != nil || settings.Find() != nil {
		return ""
	}
	for index := uintptr(0); ; index++ {
		var device displayDevice
		device.size = uint32(unsafe.Sizeof(device))
		if ok, _, _ := enum.Call(0, index, uintptr(unsafe.Pointer(&device)), 0); ok == 0 {
			break
		}
		if device.flags&1 == 0 || !matches(device) {
			continue
		}
		var mode win.DEVMODE
		mode.DmSize = uint16(unsafe.Sizeof(mode))
		if ok, _, _ := settings.Call(uintptr(unsafe.Pointer(&device.name[0])), uintptr(^uint32(0)), uintptr(unsafe.Pointer(&mode))); ok != 0 && mode.DmPelsWidth > 0 && mode.DmPelsHeight > 0 {
			label := fmt.Sprintf("%d × %d", mode.DmPelsWidth, mode.DmPelsHeight)
			if mode.DmDisplayFrequency > 1 {
				label += fmt.Sprintf(" · %d Hz", mode.DmDisplayFrequency)
			}
			return label
		}
	}
	return ""
}

func audioStatus(g hxcore.GPUUnlockState) string {
	if g.BDF == 0 || g.Domain != 0 {
		return unknown()
	}
	devices, err := windows.SetupDiGetClassDevsEx(nil, "PCI", 0, windows.DIGCF_ALLCLASSES|windows.DIGCF_PRESENT, 0, "")
	if err != nil {
		return unknown()
	}
	defer devices.Close()
	for i := 0; ; i++ {
		dev, err := devices.EnumDeviceInfo(i)
		if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
			return tr("Not detected", "Не обнаружен", "未检测到")
		}
		if err != nil {
			return unknown()
		}
		id, err := devices.DeviceInstanceID(dev)
		if err != nil {
			return unknown()
		}
		if !strings.HasPrefix(strings.ToUpper(id), "PCI\\VEN_10DE&DEV_10F9&") {
			continue
		}
		bus, _ := devices.DeviceRegistryProperty(dev, windows.SPDRP_BUSNUMBER)
		address, _ := devices.DeviceRegistryProperty(dev, windows.SPDRP_ADDRESS)
		if bus == nil || address == nil {
			return unknown()
		}
		if bus != g.BDF>>8 || address != ((g.BDF>>3)&31)<<16|1 {
			continue
		}
		var status, problem uint32
		if windows.CM_Get_DevNode_Status(&status, &problem, dev.DevInst, 0) != nil {
			return unknown()
		}
		if status&windows.DN_STARTED == 0 || status&windows.DN_HAS_PROBLEM != 0 || problem != 0 {
			return tr("Not started", "Не запущен", "未启动")
		}
		return tr("Started", "Запущен", "已启动")
	}
}

func linkText(gen, width uint32) string {
	if gen == 0 {
		return unknown()
	}
	if width == 0 {
		return fmt.Sprintf("Gen%d", gen)
	}
	return fmt.Sprintf("Gen%d ×%d", gen, width)
}

func desktopStatus(g hxcore.GPUUnlockState) string {
	if g.Desktop != "" {
		return g.Desktop
	}
	return unknown()
}

func (d diagnostics) rtStatus(g hxcore.GPUUnlockState) string {
	if g.RTCores != nil {
		return fmt.Sprintf("%d · NVAPI", *g.RTCores)
	}
	if len(d.state.GPUs) == 1 && d.efi.RTEnabled {
		return tr("Enabled in EFI", "Включено в EFI", "EFI 已启用")
	}
	return tr("Unconfirmed", "Не подтверждено", "未确认")
}

func (d diagnostics) appendResults(sb *strings.Builder) {
	fmt.Fprintf(sb, "\nVBIOS: %s\nHDA (10DE:10F9): %s\n", d.profile, d.audio)
	for _, g := range d.state.GPUs {
		fmt.Fprintf(sb, "\nPCIe %04x:%s\n", g.Domain, hxcore.FormatBDF(g.BDF))
		fmt.Fprintf(sb, "  %s: %s\n", tr("RT cores", "RT-ядра", "RT 核心"), d.rtStatus(g))
		if g.NVAPIError != "" {
			fmt.Fprintf(sb, "  NVAPI: %s\n", g.NVAPIError)
		}
		desktop := desktopStatus(g)
		if g.DesktopSource != "" {
			desktop += " (" + g.DesktopSource + ")"
		}
		fmt.Fprintf(sb, "  %s: %s\n", tr("Desktop", "Рабочий стол", "桌面"), desktop)
		fmt.Fprintf(sb, "  %s: %s\n  %s: %s\n", tr("Before load", "До нагрузки", "负载前"), linkText(g.BeforeLoad.CurSpeed, g.BeforeLoad.CurWidth), tr("Under load", "Под нагрузкой", "负载时"), linkText(g.UnderLoad.CurSpeed, g.UnderLoad.CurWidth))
		if g.SMCount > 0 {
			fmt.Fprintf(sb, "  CUDA SM: %d\n", g.SMCount)
		}
		if g.MemoryMiB > 0 {
			fmt.Fprintf(sb, "  CUDA memory: %d MiB\n", g.MemoryMiB)
		}
		if g.ComputeErr != "" {
			fmt.Fprintf(sb, "  CUDA: %s\n", g.ComputeErr)
		}
		if b := g.Benchmark; b != nil {
			if b.Error != "" {
				fmt.Fprintf(sb, "  PCIe benchmark: %s\n", b.Error)
			} else {
				fmt.Fprintf(sb, "  H2D %.2f GB/s   D2H %.2f GB/s   %s: PASS (%d MiB)\n", b.HostToDevice, b.DeviceToHost, tr("Integrity", "Целостность", "完整性"), b.VerifiedBytes>>20)
			}
		} else if d.benchmark {
			fmt.Fprintf(sb, "  PCIe benchmark: %s\n", unknown())
		}
	}
}
