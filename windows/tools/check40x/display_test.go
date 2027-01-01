package main

import (
	"encoding/json"
	"strings"
	"testing"
	"unsafe"

	hxcore "40hxcore"
)

func TestDisplayABI(t *testing.T) {
	var p displayPath
	var m displayMode
	var i nvGPUInfoV2
	if unsafe.Sizeof(p) != 72 || unsafe.Offsetof(p.target) != 20 || unsafe.Offsetof(p.numerator) != 48 ||
		unsafe.Sizeof(m) != 64 || unsafe.Offsetof(m.data) != 16 || unsafe.Sizeof(i) != 80 || unsafe.Offsetof(i.rayTracingCores) != 16 {
		t.Fatal("display structures differ from the Windows or NVAPI SDK")
	}
}

func TestActiveDesktopByAdapter(t *testing.T) {
	gpu, other := [2]uint32{42, 5}, [2]uint32{42, 6}
	modes := []displayMode{
		{kind: 1, adapter: other, data: [12]uint32{1280, 720}},
		{kind: 1, adapter: gpu, id: 3, data: [12]uint32{2560, 1440}},
		{kind: 2, adapter: gpu, id: 4, data: [12]uint32{4: 60000, 5: 1001}},
	}
	primary := displayPath{source: other, target: other, flags: 1, numerator: 60, denominator: 1}
	cmp := displayPath{source: gpu, target: gpu, sourceID: 3, targetID: 4, sourceMode: 1, targetMode: 2, flags: 1}
	paths := []displayPath{primary, cmp}
	got := desktopModes(paths, modes)
	if got[gpu] != "2560 × 1440 · 59.94 Hz" || got[other] != "1280 × 720 · 60 Hz" {
		t.Fatal(got)
	}
	paths[1].numerator, paths[1].denominator = 144, 1
	got = desktopModes(append(paths, cmp), modes)
	if got[gpu] != "2560 × 1440 · 144 Hz" {
		t.Fatal(got)
	}
	for _, bad := range []func(*displayPath){
		func(p *displayPath) { p.flags = 0 },
		func(p *displayPath) { p.sourceMode = ^uint32(0) },
		func(p *displayPath) { p.sourceMode = 0 },
		func(p *displayPath) { p.sourceID = 0 },
		func(p *displayPath) { p.target = [2]uint32{} },
	} {
		invalid := cmp
		bad(&invalid)
		if got := desktopModes([]displayPath{primary, invalid}, modes); got[gpu] != "" {
			t.Fatal("accepted inactive or unrelated desktop", got)
		}
	}
}

func TestNVAPIMatchesUniqueSlot(t *testing.T) {
	g := hxcore.GPUUnlockState{BDF: 0x312}
	adapters := []nvAdapter{{handle: 1, bus: 3, slot: 0}, {handle: 2, bus: 3, slot: 2}, {handle: 3, bus: 4, slot: 2}}
	if nvHandle(adapters, g) != 0 {
		t.Fatal("matched wrong PCI function")
	}
	g.BDF = 0x310
	if nvHandle(adapters, g) != 2 || nvHandle(append(adapters, adapters[1]), g) != 0 {
		t.Fatal("wrong or ambiguous slot")
	}
	g.Domain = 1
	if nvHandle(adapters, g) != 0 {
		t.Fatal("domain ambiguous")
	}
}

func TestNVAPIRTCoresAndFallback(t *testing.T) {
	d := diagnostics{state: &hxcore.UnlockState{GPUs: make([]hxcore.GPUUnlockState, 1)}, efi: efiFacts{RTEnabled: true}}
	for _, tc := range []struct {
		cores, sm uint32
		ok        bool
	}{
		{0, 36, true}, {34, 34, true}, {36, 36, true}, {36, 0, true}, {76, 36, false}, {36, 34, false},
	} {
		count, err := validateRTCount(nvGPUInfoV2{rayTracingCores: tc.cores}, tc.sm)
		if (err == nil) != tc.ok || (count != nil) != tc.ok {
			t.Fatal(tc, err)
		}
		g := hxcore.GPUUnlockState{RTCores: count}
		if tc.ok {
			if *count != tc.cores || !strings.Contains(d.rtStatus(g), "NVAPI") {
				t.Fatal("NVAPI did not take precedence", tc)
			}
		} else if !strings.Contains(d.rtStatus(g), "EFI") {
			t.Fatal("missing EFI fallback")
		}
		encoded, err := json.Marshal(jsonGPUsFromState([]hxcore.GPUUnlockState{g}))
		if err != nil || strings.Contains(string(encoded), `"rt_cores":`) != tc.ok {
			t.Fatal(string(encoded), err)
		}
	}
	d.state.GPUs = append(d.state.GPUs, hxcore.GPUUnlockState{})
	if strings.Contains(d.rtStatus(hxcore.GPUUnlockState{}), "EFI") {
		t.Fatal("attributed boot evidence to another card")
	}
}
