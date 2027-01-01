package main

import (
	hxcore "40hxcore"
	"testing"
)

func TestGen3StatusEnumPrecedence(t *testing.T) {
	for _, tc := range []struct {
		speed, maxSpeed uint32
		want            string
	}{
		{1, 3, verdictComputeOnly},
		{2, 3, verdictComputeOnly},
		{3, 3, verdictUnlockOK},
	} {
		st := hxcore.UnlockState{RmOK: true, CudaOK: true, ComputeMeasured: true, Unlocked: true, Speed: tc.speed, MaxSpeed: tc.maxSpeed}
		if got := statusEnumForBoot(st, true, false, false, true, false); got != tc.want {
			t.Errorf("speed=%d max=%d: got %s, want %s", tc.speed, tc.maxSpeed, got, tc.want)
		}
	}
}

func TestJSONGPUsFromState(t *testing.T) {
	gpus := jsonGPUsFromState([]hxcore.GPUUnlockState{
		{BDF: 0x1000, Speed: 3, MaxSpeed: 3, Width: 16, ComputeMeasured: true, Unlocked: true, Dp4aOK: true, Dp4aTOPS: 28.8, WmmaFP16OK: true, WmmaFP16TFLOPS: 58.2, RebarOK: true, RebarSizeMB: 8192, RebarOn: true},
		{BDF: 0x0200, Link: hxcore.RmLinkInfo{CapGen: 1}, Speed: 1, MaxSpeed: 1, Width: 16, ComputeMeasured: false},
	})
	if len(gpus) != 2 {
		t.Fatalf("got %d GPUs, want 2", len(gpus))
	}
	if gpus[0].BDF != "10:00.0" || gpus[0].PCIe.LinkSpeed != 3 || gpus[0].Compute.Dp4aTOPS == nil || *gpus[0].Compute.Dp4aTOPS != 28.8 || gpus[0].Compute.WmmaFP16TFLOPS == nil {
		t.Fatalf("unexpected GPU 0: %+v", gpus[0])
	}
	if gpus[1].BDF != "02:00.0" || gpus[1].PCIe.LinkSpeed != 1 || gpus[1].PCIe.CapGen != 1 || gpus[1].Compute.Dp4aTOPS != nil {
		t.Fatalf("unexpected GPU 1: %+v", gpus[1])
	}
}

func TestEFISignatureState(t *testing.T) {
	for _, tc := range []struct {
		facts efiFacts
		want  string
	}{
		{efiFacts{Deployed: true, Line: "unsigned"}, "unsigned"},
		{efiFacts{Deployed: true, Line: "未签名"}, "unsigned"},
		{efiFacts{Deployed: true, Signed: true}, "signed"},
		{efiFacts{Unreadable: true}, "unreadable"},
		{efiFacts{Unreadable: true, Deployed: true}, "unreadable"},
		{efiFacts{}, "not_deployed"},
	} {
		if got := tc.facts.state(); got != tc.want {
			t.Errorf("%v: got %s, want %s", tc.facts, got, tc.want)
		}
	}
}

func TestBenchmarkReport(t *testing.T) {
	cards := []hxcore.GPUUnlockState{
		{BDF: 0x100, Speed: 3, Width: 8, BeforeLoad: hxcore.RmLinkInfo{CurSpeed: 1, CurWidth: 8},
			UnderLoad: hxcore.RmLinkInfo{CurSpeed: 3, CurWidth: 8},
			Benchmark: &hxcore.PCIeBenchmark{VerifiedBytes: 128 << 20, HostToDevice: 5.8, DeviceToHost: 6.3}},
		{BDF: 0x200, Speed: 1, Width: 16},
	}
	report := jsonGPUsFromState(cards)
	first, second := report[0].PCIe, report[1].PCIe
	if first.Before.Gen != 1 || first.Loaded.Gen != 3 || first.Loaded.Width != 8 || first.Benchmark.DeviceToHost != 6.3 {
		t.Fatal(first)
	}
	if second.Loaded != nil || second.Benchmark != nil {
		t.Fatal("copied another GPU's measurements")
	}
	if benchmarkComplete(nil) || benchmarkComplete(cards) || !benchmarkComplete(cards[:1]) {
		t.Fatal("incomplete tests must not pass")
	}
	cards[0].Benchmark.Error = "data mismatch"
	if benchmarkComplete(cards[:1]) {
		t.Fatal("damaged transfer passed")
	}
}
