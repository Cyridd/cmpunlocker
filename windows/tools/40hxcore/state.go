package hxcore

import (
	"fmt"
	"regexp"
	"sort"

	"golang.org/x/sys/windows/registry"
)

// GPUUnlockState holds per-card measured compute, PCIe, and ReBAR state
// obtained without loading any third-party kernel driver.
type GPUUnlockState struct {
	Domain          uint32
	BDF             uint32 // PCI BDF (bus<<8 | dev<<3 | fn)
	Link            RmLinkInfo
	Speed           uint32 // Negotiated PCIe gen (0=unknown)
	MaxSpeed        uint32 // Maximum advertised PCIe gen (0=unknown)
	Width           uint32 // Negotiated link width lanes (0=unknown)
	MaxWidth        uint32 // Maximum advertised link width lanes (0=unknown)
	ComputeMeasured bool
	Unlocked        bool
	Dp4aOK          bool
	Dp4aTOPS        float64
	WmmaFP16OK      bool
	WmmaFP16TFLOPS  float64
	ComputeErr      string
	RebarOK         bool
	RebarSizeMB     uint32
	RebarOn         bool
}

// FormatBDF formats a packed PCI BDF as "bb:dd.f" (lowercase hex).
func FormatBDF(bdf uint32) string {
	return fmt.Sprintf("%02x:%02x.%x", (bdf>>8)&0xFF, (bdf>>3)&0x1F, bdf&7)
}

// UnlockState aggregates live measurements across all detected CMP 40HX cards.
type UnlockState struct {
	RmOK            bool   // nvlddmkm RM escape succeeded for at least one CMP 40HX
	CudaOK          bool   // nvcuda.dll compute probe ran for at least one CMP 40HX
	Speed           uint32 // Minimum negotiated PCIe gen across GPUs
	MaxSpeed        uint32 // Minimum advertised max PCIe gen across GPUs
	Width           uint32 // Minimum negotiated link width lanes across GPUs
	MaxWidth        uint32
	ComputeMeasured bool
	Unlocked        bool
	Dp4aOK          bool
	Dp4aTOPS        float64
	WmmaFP16OK      bool
	WmmaFP16TFLOPS  float64
	RebarOK         bool
	RebarSizeMB     uint32
	RebarOn         bool
	TransportErrs   []string
	CudaErr         string
	GPUs            []GPUUnlockState
}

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
		stock, swapped := isCmp40EnumDevice(d)
		if !stock && !swapped {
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
			if swapped && !isSwappedCmp40Instance(ik) {
				ik.Close()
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

// FindGPUBDFFromRegistry returns the first CMP 40HX BDF from Windows PnP Enum.
func FindGPUBDFFromRegistry() (uint32, bool) {
	bdfs := FindGPUBDFsFromRegistry()
	if len(bdfs) == 0 {
		return 0, false
	}
	return bdfs[0], true
}

func summarizeUnlockStates(gpus []GPUUnlockState, st *UnlockState) {
	st.GPUs = gpus
	if len(gpus) == 0 {
		return
	}
	if len(gpus) == 1 {
		g := gpus[0]
		st.Speed = g.Speed
		st.MaxSpeed = g.MaxSpeed
		st.Width = g.Width
		st.MaxWidth = g.MaxWidth
		st.ComputeMeasured = g.ComputeMeasured
		st.Unlocked = g.Unlocked
		st.Dp4aOK = g.Dp4aOK
		st.Dp4aTOPS = g.Dp4aTOPS
		st.WmmaFP16OK = g.WmmaFP16OK
		st.WmmaFP16TFLOPS = g.WmmaFP16TFLOPS
		st.RebarOK = g.RebarOK
		st.RebarSizeMB = g.RebarSizeMB
		st.RebarOn = g.RebarOn
		return
	}

	allComputeMeasured := true
	allUnlocked := true
	anyDp4a := false
	anyWmma := false
	minDp4a := 0.0
	minWmma := 0.0
	minSpeed := gpus[0].Speed
	minMaxSpeed := gpus[0].MaxSpeed
	minWidth := gpus[0].Width
	minMaxWidth := gpus[0].MaxWidth
	anyRebarOK := false
	allRebarOn := true
	var minRebarMB uint32

	for _, g := range gpus {
		if g.Speed < minSpeed {
			minSpeed = g.Speed
		}
		if g.MaxSpeed < minMaxSpeed {
			minMaxSpeed = g.MaxSpeed
		}
		if g.Width < minWidth {
			minWidth = g.Width
		}
		if g.MaxWidth < minMaxWidth {
			minMaxWidth = g.MaxWidth
		}
		if g.ComputeMeasured {
			if !g.Unlocked {
				allUnlocked = false
			}
			if g.Dp4aOK && (!anyDp4a || g.Dp4aTOPS < minDp4a) {
				minDp4a = g.Dp4aTOPS
				anyDp4a = true
			}
			if g.WmmaFP16OK && (!anyWmma || g.WmmaFP16TFLOPS < minWmma) {
				minWmma = g.WmmaFP16TFLOPS
				anyWmma = true
			}
		} else {
			allComputeMeasured = false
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
	st.MaxSpeed = minMaxSpeed
	st.Width = minWidth
	st.MaxWidth = minMaxWidth
	st.ComputeMeasured = allComputeMeasured
	st.Unlocked = allComputeMeasured && allUnlocked
	st.Dp4aOK = anyDp4a
	st.Dp4aTOPS = minDp4a
	st.WmmaFP16OK = anyWmma
	st.WmmaFP16TFLOPS = minWmma
	st.RebarOK = anyRebarOK
	st.RebarOn = anyRebarOK && allRebarOn
	st.RebarSizeMB = minRebarMB
}

// ProbeUnlockState queries PCIe speed/width and BAR1 size through nvlddmkm RM
// and verifies compute unlock via nvcuda.dll PTX microbenchmarks (dp4a + WMMA FP16).
// No third-party kernel driver is loaded.
func ProbeUnlockState(runCompute bool) *UnlockState {
	st := &UnlockState{}
	rmGPUs, trErrs := QueryRmGPUs()
	st.TransportErrs = trErrs
	if len(rmGPUs) == 0 {
		return st
	}
	st.RmOK = true

	var cudaMap map[cudaKey]CudaComputeResult
	if runCompute {
		var cudaErr error
		cudaMap, cudaErr = ProbeCudaCompute(rmGPUs)
		if cudaErr != nil {
			st.CudaErr = cudaErr.Error()
		}
	}

	gpus := make([]GPUUnlockState, 0, len(rmGPUs))
	for _, rg := range rmGPUs {
		entry := GPUUnlockState{
			Domain:      rg.Domain,
			BDF:         rg.BDF,
			Link:        rg.Link,
			Speed:       rg.Link.CurSpeed,
			MaxSpeed:    rg.Link.MaxSpeed,
			Width:       rg.Link.CurWidth,
			MaxWidth:    rg.Link.MaxWidth,
			RebarOK:     rg.RebarOK,
			RebarSizeMB: rg.RebarSizeMB,
			RebarOn:     rg.RebarOn,
		}
		if entry.MaxSpeed < rg.Link.CapGen {
			entry.MaxSpeed = rg.Link.CapGen
		}
		if cr, ok := cudaMap[cudaKey{Domain: rg.Domain, Bus: rg.Bus, Slot: rg.Slot}]; ok {
			entry.ComputeMeasured = cr.Measured
			entry.Unlocked = cr.Unlocked
			entry.Dp4aOK = cr.Dp4aOK
			entry.Dp4aTOPS = cr.Dp4aTOPS
			entry.WmmaFP16OK = cr.WmmaFP16OK
			entry.WmmaFP16TFLOPS = cr.WmmaFP16TFLOPS
			entry.ComputeErr = cr.Error
			if cr.Measured {
				st.CudaOK = true
			}
		}
		gpus = append(gpus, entry)
	}
	summarizeUnlockStates(gpus, st)
	return st
}
