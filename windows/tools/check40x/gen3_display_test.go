package main

import (
	hxcore "40hxcore"
	"strings"
	"testing"
)

func TestGen3DisplayHintMatchesOneLiveGPU(t *testing.T) {
	const status = "FAILED: GPU 0001:0a:00.0 SET_PCIE_SPEED(2) failed: status=0x56"
	link := hxcore.RmLinkInfo{CurSpeed: 1, CapGen: 3}
	gpus := []hxcore.GPUUnlockState{
		{Domain: 0, BDF: 0xa00, Link: link},
		{Domain: 1, BDF: 0xb00, Link: link},
		{Domain: 1, BDF: 0xa00, Link: link},
	}
	hints := gen3DisplayHints(gpus, status+"\r\n")
	if len(hints) != 1 || !strings.Contains(hints[0], "0001:0a:00.0") {
		t.Fatalf("wrong device for display advice: %v", hints)
	}
	for _, log := range []string{"", "SUCCESS", status + "0"} {
		if len(gen3DisplayHints(gpus, log)) != 0 {
			t.Errorf("unexpected advice for %q", log)
		}
	}
	gpus[2].Link.CurSpeed = 3
	if len(gen3DisplayHints(gpus, status)) != 0 {
		t.Fatal("stale refusal applied to another GPU after recovery")
	}
}
