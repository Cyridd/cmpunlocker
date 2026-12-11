package main

import (
	hxcore "40hxcore"
	"testing"
)

func TestTargetOnlyDoesNotProduceUnlockOK(t *testing.T) {
	for _, tc := range []struct {
		speed, target uint32
		want          string
	}{
		{1, 2, verdictComputeOnly},
		{0, 2, verdictComputeOnly},
		{15, 15, verdictComputeOnly},
		{2, 2, verdictUnlockOK},
	} {
		st := hxcore.UnlockState{SS0OK: true, Unlocked: true, Speed: tc.speed, TLS: tc.target}
		if got := statusEnumForBoot(st, true, true, false, false, true, false); got != tc.want {
			t.Errorf("speed=%d target=%d: %s, want %s", tc.speed, tc.target, got, tc.want)
		}
	}
}

func TestJSONGPUsFromState(t *testing.T) {
	gpus := jsonGPUsFromState([]hxcore.GPUUnlockState{
		{BDF: 0x0100, Speed: 2, Width: 4, TLS: 2, SS0: 0x88888888, SS1: 0x88888888, SS0OK: true, Unlocked: true, RebarOK: true, RebarSizeMB: 8192, RebarOn: true},
		{BDF: 0x0200, Speed: 1, Width: 4, TLS: 1, SS0OK: false},
	})
	if len(gpus) != 2 {
		t.Fatalf("got %d GPUs, want 2", len(gpus))
	}
	if gpus[0].BDF != "01:00.0" || gpus[0].PCIe.LinkSpeed != 2 || gpus[0].Compute.SS0 == nil || *gpus[0].Compute.SS0 != 0x88888888 {
		t.Fatalf("unexpected GPU 0: %+v", gpus[0])
	}
	if gpus[1].BDF != "02:00.0" || gpus[1].PCIe.LinkSpeed != 1 || gpus[1].Compute.SS0 != nil {
		t.Fatalf("unexpected GPU 1: %+v", gpus[1])
	}
}
