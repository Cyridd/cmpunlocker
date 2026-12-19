package hxcore

// Embedded PTX 6.5 (sm_75 / Turing) microbenchmarks used to verify compute
// unlock directly through nvcuda.dll without kernel-mode BYOVD drivers.
//
// Reference measurements on CMP 40HX (docs/results.md):
//   - INT8 dp4a:     stock ~1.0 TOPS,  unlocked ~28-34 TOPS  (threshold >= 5.0 TOPS)
//   - WMMA FP16:     stock ~1.1 TFLOPS, unlocked ~45-72 TFLOPS (threshold >= 10.0 TFLOPS)
const (
	Dp4aUnlockThresholdTOPS      = 5.0
	WmmaFP16UnlockThresholdTFLOP = 10.0

	cudaProbeBlockThreads = 256
	cudaProbeBlocksPerSM  = 8
	cudaProbeDp4aIters    = 4096
	cudaProbeWmmaIters    = 2048
	// 8 dp4a.s32.s32 instructions/iter * 8 INT8 ops (4 mul + 4 add) = 64 ops/thread/iter.
	cudaProbeDp4aOpsPerThreadIter = 64.0
	// 4 mma.sync.aligned.m16n8k8 instructions/iter * (16*8*8*2 = 2048 FLOPs) = 8192 FLOPs/warp/iter.
	cudaProbeWmmaFlopsPerWarpIter = 8192.0
)

// cudaProbePTX is NUL-terminated for cuModuleLoadData.
const cudaProbePTX = `.version 6.5
.target sm_75
.address_size 64

.visible .entry cmp40_dp4a_bench(
    .param .u64 out_ptr,
    .param .u32 iters
)
{
    .reg .pred %p<2>;
    .reg .b32 %r<16>;
    .reg .b64 %rd<4>;

    ld.param.u64 %rd1, [out_ptr];
    ld.param.u32 %r1, [iters];

    mov.u32 %r2, %ctaid.x;
    mov.u32 %r3, %ntid.x;
    mov.u32 %r4, %tid.x;
    mad.lo.s32 %r2, %r2, %r3, %r4;

    or.b32 %r5, %r2, 0x01020304;
    xor.b32 %r6, %r2, 0x05060708;

    mov.b32 %r8,  %r2;
    mov.b32 %r9,  %r5;
    mov.b32 %r10, %r6;
    mov.b32 %r11, %r2;
    mov.b32 %r12, %r5;
    mov.b32 %r13, %r6;
    mov.b32 %r14, %r2;
    mov.b32 %r15, %r5;

    mov.u32 %r7, 0;
L_DP4A:
    setp.ge.u32 %p1, %r7, %r1;
    @%p1 bra L_DP4A_END;

    dp4a.s32.s32 %r8,  %r5, %r6, %r8;
    dp4a.s32.s32 %r9,  %r6, %r5, %r9;
    dp4a.s32.s32 %r10, %r5, %r6, %r10;
    dp4a.s32.s32 %r11, %r6, %r5, %r11;
    dp4a.s32.s32 %r12, %r5, %r6, %r12;
    dp4a.s32.s32 %r13, %r6, %r5, %r13;
    dp4a.s32.s32 %r14, %r5, %r6, %r14;
    dp4a.s32.s32 %r15, %r6, %r5, %r15;

    add.u32 %r7, %r7, 1;
    bra L_DP4A;
L_DP4A_END:
    xor.b32 %r8, %r8, %r9;
    xor.b32 %r10, %r10, %r11;
    xor.b32 %r12, %r12, %r13;
    xor.b32 %r14, %r14, %r15;
    xor.b32 %r8, %r8, %r10;
    xor.b32 %r12, %r12, %r14;
    xor.b32 %r8, %r8, %r12;

    mul.wide.u32 %rd2, %r2, 4;
    add.u64 %rd3, %rd1, %rd2;
    st.global.u32 [%rd3], %r8;
    ret;
}

.visible .entry cmp40_wmma_fp16_bench(
    .param .u64 out_ptr,
    .param .u32 iters
)
{
    .reg .pred %p<2>;
    .reg .b32 %r<8>;
    .reg .b32 %a<2>;
    .reg .b32 %b<1>;
    .reg .b32 %c<8>;
    .reg .b64 %rd<4>;

    ld.param.u64 %rd1, [out_ptr];
    ld.param.u32 %r1, [iters];

    mov.u32 %r2, %ctaid.x;
    mov.u32 %r3, %ntid.x;
    mov.u32 %r4, %tid.x;
    mad.lo.s32 %r2, %r2, %r3, %r4;

    and.b32 %r5, %r2, 0x00ff;
    or.b32 %a0, %r5, 0x38003800;
    or.b32 %a1, %r5, 0x34003800;
    or.b32 %b0, %r5, 0x38003400;

    mov.b32 %c0, 0;
    mov.b32 %c1, 0;
    mov.b32 %c2, 0;
    mov.b32 %c3, 0;
    mov.b32 %c4, 0;
    mov.b32 %c5, 0;
    mov.b32 %c6, 0;
    mov.b32 %c7, 0;

    mov.u32 %r7, 0;
L_MMA:
    setp.ge.u32 %p1, %r7, %r1;
    @%p1 bra L_MMA_END;

    mma.sync.aligned.m16n8k8.row.col.f16.f16.f16.f16
        {%c0, %c1}, {%a0, %a1}, {%b0}, {%c0, %c1};
    mma.sync.aligned.m16n8k8.row.col.f16.f16.f16.f16
        {%c2, %c3}, {%a0, %a1}, {%b0}, {%c2, %c3};
    mma.sync.aligned.m16n8k8.row.col.f16.f16.f16.f16
        {%c4, %c5}, {%a0, %a1}, {%b0}, {%c4, %c5};
    mma.sync.aligned.m16n8k8.row.col.f16.f16.f16.f16
        {%c6, %c7}, {%a0, %a1}, {%b0}, {%c6, %c7};

    add.u32 %r7, %r7, 1;
    bra L_MMA;
L_MMA_END:
    xor.b32 %c0, %c0, %c1;
    xor.b32 %c2, %c2, %c3;
    xor.b32 %c4, %c4, %c5;
    xor.b32 %c6, %c6, %c7;
    xor.b32 %c0, %c0, %c2;
    xor.b32 %c4, %c4, %c6;
    xor.b32 %c0, %c0, %c4;

    mul.wide.u32 %rd2, %r2, 4;
    add.u64 %rd3, %rd1, %rd2;
    st.global.u32 [%rd3], %c0;
    ret;
}
` + "\x00"

// CudaComputeResult holds per-GPU compute microbenchmark measurements.
type CudaComputeResult struct {
	Measured       bool
	Unlocked       bool
	Dp4aOK         bool
	Dp4aTOPS       float64
	WmmaFP16OK     bool
	WmmaFP16TFLOPS float64
	Error          string
}

func calcDp4aTOPS(totalThreads uint64, iters uint32, elapsedMs float64) float64 {
	if elapsedMs <= 0 || totalThreads == 0 || iters == 0 {
		return 0
	}
	ops := float64(totalThreads) * float64(iters) * cudaProbeDp4aOpsPerThreadIter
	return (ops / (elapsedMs * 1e-3)) / 1e12
}

func calcWmmaFP16TFLOPS(totalThreads uint64, iters uint32, elapsedMs float64) float64 {
	if elapsedMs <= 0 || totalThreads < 32 || iters == 0 {
		return 0
	}
	warps := float64(totalThreads / 32)
	flops := warps * float64(iters) * cudaProbeWmmaFlopsPerWarpIter
	return (flops / (elapsedMs * 1e-3)) / 1e12
}

// EvaluateComputeUnlock determines whether measured dp4a INT8 and WMMA FP16
// throughput exceed the stock CMP 40HX throttle ceiling.
func EvaluateComputeUnlock(dp4aOK bool, dp4aTOPS float64, wmmaOK bool, wmmaTFLOPS float64) (measured, unlocked bool) {
	if !dp4aOK && !wmmaOK {
		return false, false
	}
	dp4aPass := dp4aOK && dp4aTOPS >= Dp4aUnlockThresholdTOPS
	wmmaPass := wmmaOK && wmmaTFLOPS >= WmmaFP16UnlockThresholdTFLOP
	if dp4aOK && wmmaOK {
		return true, dp4aPass && wmmaPass
	}
	return true, dp4aPass || wmmaPass
}
