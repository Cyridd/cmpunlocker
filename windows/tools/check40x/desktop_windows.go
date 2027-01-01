package main

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Win32 DISPLAYCONFIG_PATH_INFO and DISPLAYCONFIG_MODE_INFO. A LUID
// consists of two 32-bit words with 4-byte alignment, including at offset
// 20 in the target. The mode union spans 48 bytes.
type displayPath struct {
	source                                                      [2]uint32
	sourceID, sourceMode, sourceFlags                           uint32
	target                                                      [2]uint32
	targetID, targetMode, technology, rotation, scaling         uint32
	numerator, denominator, scan, available, targetFlags, flags uint32
}

type displayMode struct {
	kind, id uint32
	adapter  [2]uint32
	data     [12]uint32
}

func desktopModes(paths []displayPath, modes []displayMode) map[[2]uint32]string {
	result := make(map[[2]uint32]string)
	for _, p := range paths {
		// Never assign the primary monitor of an unrelated GPU to a CMP.
		if p.flags&1 == 0 || p.target == [2]uint32{} || p.sourceMode >= uint32(len(modes)) {
			continue
		}
		src := modes[p.sourceMode]
		if src.kind != 1 || src.adapter != p.source || src.id != p.sourceID || src.data[0] == 0 || src.data[1] == 0 {
			continue
		}
		label := fmt.Sprintf("%d × %d", src.data[0], src.data[1])
		n, d := p.numerator, p.denominator
		if (n == 0 || d == 0) && p.targetMode < uint32(len(modes)) {
			t := modes[p.targetMode]
			if t.kind == 2 && t.adapter == p.target && t.id == p.targetID {
				n, d = t.data[4], t.data[5] // targetVideoSignalInfo.vSyncFreq
			}
		}
		if n > 0 && d > 0 {
			hz := float64(n) / float64(d)
			if n%d == 0 {
				label += fmt.Sprintf(" · %d Hz", n/d)
			} else {
				label += fmt.Sprintf(" · %.2f Hz", hz)
			}
		}
		// QDC returns paths in priority order. Show the first active
		// desktop per output adapter, even for a cloned display.
		if result[p.target] == "" {
			result[p.target] = label
		}
	}
	return result
}

func activeModes() map[[2]uint32]string {
	dll := windows.NewLazySystemDLL("user32.dll")
	sizes := dll.NewProc("GetDisplayConfigBufferSizes")
	query := dll.NewProc("QueryDisplayConfig")
	if sizes.Find() != nil || query.Find() != nil {
		return nil
	}
	const active = 2 // QDC_ONLY_ACTIVE_PATHS, full 32-bit mode indices
	for attempt := 0; attempt < 3; attempt++ {
		var np, nm uint32
		rc, _, _ := sizes.Call(active, uintptr(unsafe.Pointer(&np)), uintptr(unsafe.Pointer(&nm)))
		if rc != 0 || np == 0 || nm == 0 || np > 1024 || nm > 4096 {
			return nil
		}
		paths := make([]displayPath, np)
		modes := make([]displayMode, nm)
		rc, _, _ = query.Call(active, uintptr(unsafe.Pointer(&np)), uintptr(unsafe.Pointer(&paths[0])),
			uintptr(unsafe.Pointer(&nm)), uintptr(unsafe.Pointer(&modes[0])), 0)
		if rc == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			continue
		}
		if rc != 0 || np > uint32(len(paths)) || nm > uint32(len(modes)) {
			return nil
		}
		return desktopModes(paths[:np], modes[:nm])
	}
	return nil
}
