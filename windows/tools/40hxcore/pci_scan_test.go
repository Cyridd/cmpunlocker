package hxcore

import "testing"

func TestFindGPUPCI(t *testing.T) {
	for _, tc := range []struct {
		name             string
		known            bool
		knownBDF, target uint32
		multifunction    bool
		wantReads        int
	}{
		{"known high bus", true, 0x4200, 0x4200, false, 1},
		{"stale registry", true, 0x100, 0x1800, false, 770},
		{"no registry", false, 0, 0x1800, false, 769},
		{"multifunction GPU", false, 0, 7, true, 9},
		{"missing GPU", false, 0, 0xFFFFFFFF, false, 8192},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reads := 0
			read := func(bdf, reg uint32) (uint32, error) {
				reads++
				if reg == 0 && bdf == tc.target {
					return 0x1F0B10DE, nil
				}
				if tc.multifunction && bdf == 0 {
					if reg == 0 {
						return 0x12348086, nil
					}
					return 1 << 23, nil
				}
				return 0xFFFFFFFF, nil
			}
			bdf, found := findGPUPCI(read, tc.knownBDF, tc.known)
			if found != (tc.target != 0xFFFFFFFF) || found && bdf != tc.target {
				t.Fatalf("got %x/%v, target %x", bdf, found, tc.target)
			}
			if reads != tc.wantReads {
				t.Fatalf("%d PCI reads, want %d", reads, tc.wantReads)
			}
		})
	}
}

func TestFindAllGPUPCI(t *testing.T) {
	for _, tc := range []struct {
		name       string
		known      []uint32
		present    []uint32
		hasPresent bool
		gpus       map[uint32]bool
		want       []uint32
		wantReads  int
	}{
		{
			name:       "two GPUs from present inventory",
			known:      []uint32{0x0100},
			present:    []uint32{0x0000, 0x0100, 0x0200, 0x0300},
			hasPresent: true,
			gpus:       map[uint32]bool{0x0100: true, 0x0200: true},
			want:       []uint32{0x0100, 0x0200},
			wantReads:  4,
		},
		{
			name:       "deduplicates and sorts registry plus present",
			known:      []uint32{0x0500, 0x0100},
			present:    []uint32{0x0200, 0x0100},
			hasPresent: true,
			gpus:       map[uint32]bool{0x0100: true, 0x0200: true, 0x0500: true},
			want:       []uint32{0x0100, 0x0200, 0x0500},
			wantReads:  3,
		},
		{
			name:       "ignores stale registry entry",
			known:      []uint32{0x0100, 0x0200},
			present:    []uint32{0x0200},
			hasPresent: true,
			gpus:       map[uint32]bool{0x0200: true},
			want:       []uint32{0x0200},
			wantReads:  2,
		},
		{
			name:       "falls back to full scan when present inventory unavailable",
			hasPresent: false,
			gpus:       map[uint32]bool{0x0100: true, 0x0200: true, 0x1000: true},
			want:       []uint32{0x0100, 0x0200, 0x1000},
			wantReads:  8195, // 8192 fn0 reads + 3 header-type reads on matching devices
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reads := 0
			read := func(bdf, reg uint32) (uint32, error) {
				reads++
				if reg == 0 {
					if tc.gpus[bdf] {
						return 0x1F0B10DE, nil
					}
					return 0xFFFFFFFF, nil
				}
				return 0, nil
			}
			got := findAllGPUPCI(read, tc.known, tc.present, tc.hasPresent)
			if len(got) != len(tc.want) {
				t.Fatalf("got %x, want %x", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("got[%d]=%x, want %x", i, got[i], tc.want[i])
				}
			}
			if reads != tc.wantReads {
				t.Fatalf("%d PCI reads, want %d", reads, tc.wantReads)
			}
		})
	}
}

func TestSummarizeUnlockStates(t *testing.T) {
	t.Run("mixed dual GPU stays conservative", func(t *testing.T) {
		var st UnlockState
		summarizeUnlockStates([]GPUUnlockState{
			{BDF: 0x0100, Speed: 2, Width: 4, TLS: 2, SS0: 0x88888888, SS1: 0x88888888, SS0OK: true, Unlocked: true, RebarOK: true, RebarSizeMB: 8192, RebarOn: true},
			{BDF: 0x0200, Speed: 1, Width: 4, TLS: 1, SS0: 0x88888888, SS1: 0x88888888, SS0OK: true, Unlocked: true, RebarOK: true, RebarSizeMB: 64, RebarOn: false},
		}, &st)
		if !st.Unlocked || st.Speed != 1 || st.TLS != 1 || st.RebarOn || st.RebarSizeMB != 64 {
			t.Fatalf("unexpected summary: %+v", st)
		}
	})
	t.Run("all dual GPU unlocked and Gen2", func(t *testing.T) {
		var st UnlockState
		summarizeUnlockStates([]GPUUnlockState{
			{BDF: 0x0100, Speed: 2, Width: 4, TLS: 2, SS0: 0x88888888, SS1: 0x88888888, SS0OK: true, Unlocked: true, RebarOK: true, RebarSizeMB: 8192, RebarOn: true},
			{BDF: 0x0200, Speed: 2, Width: 4, TLS: 2, SS0: 0x88888888, SS1: 0x88888888, SS0OK: true, Unlocked: true, RebarOK: true, RebarSizeMB: 8192, RebarOn: true},
		}, &st)
		if !st.Unlocked || st.Speed != 2 || st.TLS != 2 || !st.RebarOn || st.RebarSizeMB != 8192 {
			t.Fatalf("unexpected summary: %+v", st)
		}
	})
	t.Run("one locked GPU marks aggregate locked", func(t *testing.T) {
		var st UnlockState
		summarizeUnlockStates([]GPUUnlockState{
			{BDF: 0x0100, Speed: 2, Width: 4, TLS: 2, SS0: 0x88888888, SS0OK: true, Unlocked: true},
			{BDF: 0x0200, Speed: 2, Width: 4, TLS: 2, SS0: 0x11111111, SS0OK: true, Unlocked: false},
		}, &st)
		if !st.SS0OK || st.Unlocked || st.SS0 != 0x11111111 {
			t.Fatalf("unexpected summary: %+v", st)
		}
	})
}
