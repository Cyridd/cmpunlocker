package main

import (
	hxcore "40hxcore"
	"strings"
	"testing"
)

func TestGen2PnpRecoverScript(t *testing.T) {
	t.Run("uses validated instance ID directly", func(t *testing.T) {
		id := `PCI\VEN_10DE&DEV_1F0B&SUBSYS_00000000&REV_A1\4&123456&0&0010`
		ps := gen2PnpRecoverScript(0x0200, id)
		if !strings.Contains(ps, "$iid='"+id+"'") {
			t.Fatalf("expected direct instance ID in script, got: %s", ps)
		}
		if strings.Contains(ps, "DEVPKEY_Device_BusNumber") {
			t.Fatalf("should not query bus/address when exact instance ID is known: %s", ps)
		}
	})

	t.Run("falls back to bus and address when instance ID missing or unsafe", func(t *testing.T) {
		for _, badID := range []string{"", `PCI\VEN_10DE&DEV_1F0B\bad';calc`, `PCI\VEN_8086&DEV_1234\0`} {
			// BDF 02:03.1 -> bus=2, dev=3, fn=1 -> address=(3<<16)|1 = 196609
			bdf := uint32((2 << 8) | (3 << 3) | 1)
			ps := gen2PnpRecoverScript(bdf, badID)
			if !strings.Contains(ps, "-eq 2)") || !strings.Contains(ps, "-eq 196609)") {
				t.Fatalf("badID=%q: expected bus=2 and addr=196609 filter, got: %s", badID, ps)
			}
		}
	})
}

func TestRediscoverGPUBDF(t *testing.T) {
	t.Run("same BDF still present", func(t *testing.T) {
		read := func(bdf, reg uint32) (uint32, error) {
			if bdf == 0x0200 && reg == 0 {
				return 0x1F0B10DE, nil
			}
			return 0xFFFFFFFF, nil
		}
		bdf, ok := rediscoverGPUBDF(read, 0x0200, nil, nil)
		if !ok || bdf != 0x0200 {
			t.Fatalf("got %04x/%v, want 0200/true", bdf, ok)
		}
	})

	t.Run("renumbered BDF found via instance ID", func(t *testing.T) {
		read := func(bdf, reg uint32) (uint32, error) {
			if (bdf == 0x0100 || bdf == 0x0300) && reg == 0 {
				return 0x1F0B10DE, nil
			}
			return 0xFFFFFFFF, nil
		}
		lookup := func() (uint32, bool) { return 0x0300, true }
		findAll := func() []uint32 { return []uint32{0x0100, 0x0300} }
		bdf, ok := rediscoverGPUBDF(read, 0x0200, lookup, findAll)
		if !ok || bdf != 0x0300 {
			t.Fatalf("got %04x/%v, want 0300/true", bdf, ok)
		}
	})

	t.Run("does not jump to another GPU when multiple GPUs remain", func(t *testing.T) {
		read := func(bdf, reg uint32) (uint32, error) {
			if (bdf == 0x0100 || bdf == 0x0400) && reg == 0 {
				return 0x1F0B10DE, nil
			}
			return 0xFFFFFFFF, nil
		}
		lookup := func() (uint32, bool) { return 0, false }
		findAll := func() []uint32 { return []uint32{0x0100, 0x0400} }
		if bdf, ok := rediscoverGPUBDF(read, 0x0200, lookup, findAll); ok {
			t.Fatalf("unexpectedly matched %04x in ambiguous multi-GPU rediscovery", bdf)
		}
	})

	t.Run("single GPU fallback when only one GPU exists", func(t *testing.T) {
		read := func(bdf, reg uint32) (uint32, error) {
			if bdf == 0x0300 && reg == 0 {
				return 0x1F0B10DE, nil
			}
			return 0xFFFFFFFF, nil
		}
		findAll := func() []uint32 { return []uint32{0x0300} }
		bdf, ok := rediscoverGPUBDF(read, 0x0200, nil, findAll)
		if !ok || bdf != 0x0300 {
			t.Fatalf("got %04x/%v, want 0300/true", bdf, ok)
		}
	})
}

func TestNeedsGuardRetrain(t *testing.T) {
	cases := []struct {
		name string
		st   *hxcore.UnlockState
		want bool
	}{
		{"nil state", nil, false},
		{"both GPUs TLS=2", &hxcore.UnlockState{GPUs: []hxcore.GPUUnlockState{{BDF: 0x0100, TLS: 2}, {BDF: 0x0200, TLS: 2}}}, false},
		{"second GPU dropped to TLS=1", &hxcore.UnlockState{GPUs: []hxcore.GPUUnlockState{{BDF: 0x0100, TLS: 2}, {BDF: 0x0200, TLS: 1}}}, true},
		{"unavailable GPU TLS=0 ignored", &hxcore.UnlockState{GPUs: []hxcore.GPUUnlockState{{BDF: 0x0100, TLS: 2}, {BDF: 0x0200, TLS: 0}}}, false},
		{"legacy flat TLS=1", &hxcore.UnlockState{TLS: 1}, true},
	}
	for _, tc := range cases {
		if got := needsGuardRetrain(tc.st); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestSummarizeAndFormatGen2Results(t *testing.T) {
	partial := []gen2GPUResult{
		{BDF: 0x0100, Cur: 2, TLS: 2, Unlocked: true, AlreadyGen2: true},
		{BDF: 0x0200, Cur: 1, TLS: 2, Unlocked: false, Reason: "Gen2 not confirmed: stayed Gen1"},
	}
	if allOK, allAlready := summarizeGen2Results(partial); allOK || allAlready {
		t.Fatalf("partial: got allOK=%v allAlready=%v, want false/false", allOK, allAlready)
	}
	st := formatGen2Status(partial, true)
	if !strings.Contains(st, "1/2 CMP 40HX GPUs") || !strings.Contains(st, "01:00.0") || !strings.Contains(st, "02:00.0") {
		t.Fatalf("unexpected partial status:\n%s", st)
	}
	txt, icon := formatGen2Popup(partial)
	if icon != mbIconError || !strings.Contains(txt, "01:00.0") || !strings.Contains(txt, "02:00.0") {
		t.Fatalf("unexpected partial popup (icon=%d):\n%s", icon, txt)
	}

	full := []gen2GPUResult{
		{BDF: 0x0100, Cur: 2, TLS: 2, Unlocked: true, AlreadyGen2: true},
		{BDF: 0x0200, Cur: 2, TLS: 2, Unlocked: true},
	}
	if allOK, allAlready := summarizeGen2Results(full); !allOK || allAlready {
		t.Fatalf("full: got allOK=%v allAlready=%v, want true/false", allOK, allAlready)
	}
	stFull := formatGen2Status(full, true)
	if !strings.Contains(stFull, "all 2 CMP 40HX GPUs") {
		t.Fatalf("unexpected full status:\n%s", stFull)
	}
	_, iconFull := formatGen2Popup(full)
	if iconFull != mbIconInfo {
		t.Fatalf("expected info icon for full multi-GPU success, got %d", iconFull)
	}
}
