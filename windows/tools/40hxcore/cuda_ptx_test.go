package hxcore

import (
	"math"
	"strings"
	"testing"
)

func TestCudaProbePTXContractAndRates(t *testing.T) {
	if !strings.HasSuffix(cudaProbePTX, "\x00") {
		t.Fatal("cudaProbePTX must be NUL-terminated for cuModuleLoadData")
	}
	for _, needle := range []string{
		".target sm_75",
		".visible .entry cmp40_dp4a_bench(",
		".visible .entry cmp40_wmma_fp16_bench(",
		"dp4a.s32.s32",
		"mma.sync.aligned.m16n8k8.row.col.f16.f16.f16.f16",
	} {
		if !strings.Contains(cudaProbePTX, needle) {
			t.Fatalf("cudaProbePTX missing %q", needle)
		}
	}

	// 34 SMs * 8 blocks/SM * 256 threads = 69632 threads.
	threads := uint64(34 * cudaProbeBlocksPerSM * cudaProbeBlockThreads)
	dp4a := calcDp4aTOPS(threads, cudaProbeDp4aIters, 0.73)
	if math.Abs(dp4a-25.0) > 0.2 {
		t.Fatalf("calcDp4aTOPS = %.2f, want ~25.0", dp4a)
	}
	wmma := calcWmmaFP16TFLOPS(threads, cudaProbeWmmaIters, 0.73)
	if math.Abs(wmma-50.0) > 0.5 {
		t.Fatalf("calcWmmaFP16TFLOPS = %.2f, want ~50.0", wmma)
	}
}

func TestEvaluateComputeUnlockThresholds(t *testing.T) {
	if m, u := EvaluateComputeUnlock(false, 0, false, 0); m || u {
		t.Fatalf("no measurements should report (false, false), got (%v, %v)", m, u)
	}
	// Stock card: ~1.0 TOPS dp4a, ~1.13 TFLOPS wmma.
	if m, u := EvaluateComputeUnlock(true, 1.01, true, 1.13); !m || u {
		t.Fatalf("stock rates should be locked, got (%v, %v)", m, u)
	}
	// Unlocked card (even undervolted): ~25 TOPS dp4a, ~45 TFLOPS wmma.
	if m, u := EvaluateComputeUnlock(true, 25.0, true, 45.0); !m || !u {
		t.Fatalf("unlocked rates should pass, got (%v, %v)", m, u)
	}
	// Mixed anomaly: one passes, one locked -> not unlocked when both measured.
	if m, u := EvaluateComputeUnlock(true, 25.0, true, 1.1); !m || u {
		t.Fatalf("mismatched dp4a/wmma must not report unlocked, got (%v, %v)", m, u)
	}
}
