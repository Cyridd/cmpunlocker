package main

import (
	"strings"
	"testing"

	hxcore "40hxcore"
)

func TestRecoveryTakesPriority(t *testing.T) {
	const pause = "0000:02:00.0 paused, status=0x40"
	const last = "FAILED: GPU 0000:02:00.0 SET_PCIE_SPEED(3) failed: status=0x56"
	gpus := []hxcore.GPUUnlockState{{BDF: 0x200, Link: hxcore.RmLinkInfo{CurSpeed: 2, CapGen: 3}}}
	for _, live := range [][]hxcore.GPUUnlockState{nil, gpus} {
		for _, target := range []uint32{0, 2, 3} {
			notes := pcieNotes(live, last, target, []string{pause})
			if len(notes) == 0 || notes[0] != pause || strings.Contains(strings.Join(notes, " "), "-gen3") {
				t.Fatal(notes)
			}
		}
	}
	if notes := pcieNotes(gpus, last, 2, nil); len(notes) != 1 || !strings.Contains(notes[0], "Gen2") || strings.Contains(notes[0], "-gen3") {
		t.Fatal(notes)
	}
	if notes := pcieNotes(gpus, last, 3, nil); len(notes) != 1 || !strings.Contains(notes[0], "0x56") {
		t.Fatal(notes)
	}
}
