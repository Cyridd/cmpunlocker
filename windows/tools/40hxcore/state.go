package hxcore

import (
	"fmt"
	"runtime"
	"sort"

	"golang.org/x/sys/windows/registry"
)

// GPUUnlockState holds per-card measured compute, PCIe, and ReBAR state
// obtained without loading any third-party kernel driver.
type GPUUnlockState struct {
	AdapterLUID            [2]uint32 `json:"-"` // only for matching the Windows display path within the worker
	RTCores                *uint32
	NVAPIError             string
	Desktop, DesktopSource string
	SMCount, MemoryMiB     uint32
	Domain                 uint32
	BDF                    uint32 // PCI BDF (bus<<8 | dev<<3 | fn)
	Link                   RmLinkInfo
	BeforeLoad             RmLinkInfo
	UnderLoad              RmLinkInfo
	Benchmark              *PCIeBenchmark
	Speed                  uint32 // Negotiated PCIe gen (0=unknown)
	MaxSpeed               uint32 // Maximum advertised PCIe gen (0=unknown)
	Width                  uint32 // Negotiated link width lanes (0=unknown)
	MaxWidth               uint32 // Maximum advertised link width lanes (0=unknown)
	ComputeMeasured        bool
	Unlocked               bool
	Dp4aOK                 bool
	Dp4aTOPS               float64
	WmmaFP16OK             bool
	WmmaFP16TFLOPS         float64
	ComputeErr             string
	RebarOK                bool
	RebarSizeMB            uint32
	RebarOn                bool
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
			if bdf, ok := parsePciLocation(loc); ok && !seen[bdf] {
				seen[bdf] = true
				out = append(out, bdf)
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
	return probeUnlockState(runCompute, false)
}

// BenchmarkUnlockState adds a pinned-memory transfer test to the standard scan.
func BenchmarkUnlockState() *UnlockState {
	return probeUnlockState(true, true)
}

type cardProbe struct {
	luid               [2]uint32
	smCount, memoryMiB uint32
	compute            CudaComputeResult
	loaded             RmLinkInfo
	benchmark          *PCIeBenchmark
}

func (p *cardProbe) observe(link RmLinkInfo) {
	if link.CurSpeed > 0 && link.CurSpeed >= p.loaded.CurSpeed && link.CurWidth > 0 {
		p.loaded = link
	}
}

func probeUnlockState(runCompute, transfers bool) *UnlockState {
	st := &UnlockState{}
	probes := make(map[cudaKey]*cardProbe)
	var api *cudaAPI
	var devices map[cudaKey]int32
	var cudaErr error
	if runCompute {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
	}
	// Keep the read-only RM session for this exact card open across the
	// CUDA probes. Each sample uses the same subdevice as the initial read.
	rmGPUs, trErrs, _ := visitRmCMP40GPUs(func(s *rmSession, hSub uint32, rg *RmGPUInfo) error {
		if !runCompute || cudaErr != nil {
			return nil
		}
		if api == nil {
			api, devices, cudaErr = cudaDevices()
			if cudaErr != nil {
				st.CudaErr = cudaErr.Error()
				return nil
			}
		}
		key := cudaKey{rg.Domain, rg.Bus, rg.Slot}
		probe := &cardProbe{}
		probes[key] = probe
		dev, ok := devices[key]
		if !ok || rg.BDF == 0 {
			probe.compute.Error = "no matching CUDA device for PCI slot"
			return nil
		}
		sample := func() {
			if link, err := s.readPCIeLink(hSub); err == nil {
				probe.observe(link)
			}
		}
		probe.luid = api.displayLUID(dev)
		probe.smCount, probe.memoryMiB = api.deviceResources(dev)
		probe.compute = api.probeDevice(dev, sample)
		if transfers {
			probe.benchmark = api.benchmarkPCIe(dev, sample)
		}
		return nil
	})
	st.TransportErrs = trErrs
	st.RmOK = len(rmGPUs) > 0
	gpus := make([]GPUUnlockState, 0, len(rmGPUs))
	for _, rg := range rmGPUs {
		before := rg.Link
		probe := probes[cudaKey{rg.Domain, rg.Bus, rg.Slot}]
		if probe != nil && probe.loaded.CurSpeed != 0 {
			rg.Link = probe.loaded
			if rg.Link.MaxSpeed == 0 {
				rg.Link.MaxSpeed = before.MaxSpeed
			}
			if rg.Link.MaxWidth == 0 {
				rg.Link.MaxWidth = before.MaxWidth
			}
			if rg.Link.CapGen == 0 {
				rg.Link.CapGen = before.CapGen
			}
		}
		entry := GPUUnlockState{
			BeforeLoad:  before,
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
		if probe != nil {
			entry.UnderLoad = probe.loaded
			entry.Benchmark = probe.benchmark
			entry.AdapterLUID = probe.luid
			entry.SMCount, entry.MemoryMiB = probe.smCount, probe.memoryMiB
			cr := probe.compute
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
		if transfers && entry.Benchmark == nil {
			reason := entry.ComputeErr
			if reason == "" {
				reason = st.CudaErr
			}
			if reason == "" {
				reason = "PCIe benchmark unavailable"
			}
			entry.Benchmark = &PCIeBenchmark{Error: reason}
		}
		gpus = append(gpus, entry)
	}
	summarizeUnlockStates(gpus, st)
	return st
}
