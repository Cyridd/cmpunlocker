//go:build windows

package hxcore

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"syscall"
	"unsafe"
)

const (
	transferSize       = 32 << 20
	transfersPerSample = 8
	transferSamples    = 3
)

// PCIeBenchmark reports decimal GB/s. A failed or incomplete test never
// publishes bandwidth or a successful integrity check.
type PCIeBenchmark struct {
	HostToDevice  float64 `json:"h2d_gb_per_s,omitempty"`
	DeviceToHost  float64 `json:"d2h_gb_per_s,omitempty"`
	VerifiedBytes int     `json:"verified_bytes,omitempty"`
	Error         string  `json:"error,omitempty"`
}

func fillTransferPattern(buf []byte, seed uint64) {
	// Vary the whole buffer and change the pattern between round trips.
	for off := 0; off < len(buf); off += 8 {
		seed ^= seed << 13
		seed ^= seed >> 7
		seed ^= seed << 17
		binary.LittleEndian.PutUint64(buf[off:], seed)
	}
}

func measureTransfers(src, dst []byte, transfer func(upload bool) (float64, error)) (*PCIeBenchmark, error) {
	var up, down [transferSamples]float64
	// The warm-up exercises both directions and is checked but not timed in the result.
	for i := -1; i < transferSamples; i++ {
		fillTransferPattern(src, uint64(i+2))
		clear(dst)
		for _, upload := range []bool{true, false} {
			ms, err := transfer(upload)
			if err != nil {
				return nil, err
			}
			if ms <= 0 || math.IsNaN(ms) || math.IsInf(ms, 0) {
				return nil, fmt.Errorf("invalid CUDA transfer time: %g ms", ms)
			}
			if i >= 0 {
				rate := float64(len(src)*transfersPerSample) / (ms * 1e6)
				if upload {
					up[i] = rate
				} else {
					down[i] = rate
				}
			}
		}
		if !bytes.Equal(src, dst) {
			return nil, fmt.Errorf("PCIe data mismatch on round trip %d", i+2)
		}
	}
	slices.Sort(up[:])
	slices.Sort(down[:])
	return &PCIeBenchmark{HostToDevice: up[len(up)/2], DeviceToHost: down[len(down)/2], VerifiedBytes: len(src) * (transferSamples + 1)}, nil
}

// Keep Go output parameters alive and pinned for the syscall below.
//
//go:uintptrescapes
func cudaCall(p *syscall.LazyProc, args ...uintptr) error {
	if r, _, _ := p.Call(args...); r != 0 {
		return fmt.Errorf("%s rc=%d", p.Name, r)
	}
	return nil
}

func (a *cudaAPI) benchmarkPCIe(dev int32, sample func()) *PCIeBenchmark {
	result, err := a.transferTest(dev, sample)
	if err != nil {
		return &PCIeBenchmark{Error: err.Error()}
	}
	return result
}

// transferTest runs on the CUDA probe's locked thread. It owns the context,
// both page-locked host buffers and the device allocation. No link changes.
func (a *cudaAPI) transferTest(dev int32, sample func()) (*PCIeBenchmark, error) {
	alloc := a.dll.NewProc("cuMemAllocHost_v2")
	free := a.dll.NewProc("cuMemFreeHost")
	h2d := a.dll.NewProc("cuMemcpyHtoDAsync_v2")
	d2h := a.dll.NewProc("cuMemcpyDtoHAsync_v2")
	syncCtx := a.dll.NewProc("cuCtxSynchronize")
	for _, p := range []*syscall.LazyProc{alloc, free, h2d, d2h, syncCtx} {
		if err := p.Find(); err != nil {
			return nil, fmt.Errorf("nvcuda.dll missing %s: %w", p.Name, err)
		}
	}
	var ctx uintptr
	if err := cudaCall(a.cuCtxCreate, uintptr(unsafe.Pointer(&ctx)), 0, uintptr(dev)); err != nil {
		return nil, err
	}
	defer a.cuCtxDestroy.Call(ctx)
	var device uint64
	if err := cudaCall(a.cuMemAlloc, uintptr(unsafe.Pointer(&device)), transferSize); err != nil {
		return nil, err
	}
	defer a.cuMemFree.Call(uintptr(device))
	var src, dst *byte
	if err := cudaCall(alloc, uintptr(unsafe.Pointer(&src)), transferSize); err != nil {
		return nil, err
	}
	defer free.Call(uintptr(unsafe.Pointer(src)))
	if err := cudaCall(alloc, uintptr(unsafe.Pointer(&dst)), transferSize); err != nil {
		return nil, err
	}
	defer free.Call(uintptr(unsafe.Pointer(dst)))
	var start, stop uintptr
	for _, event := range []*uintptr{&start, &stop} {
		if err := cudaCall(a.cuEventCreate, uintptr(unsafe.Pointer(event)), 0); err != nil {
			return nil, err
		}
		defer a.cuEventDestroy.Call(*event)
	}
	// Drain partially submitted batches on any error before freeing host memory.
	defer syncCtx.Call()
	transfer := func(upload bool) (float64, error) {
		copyProc, to, from := h2d, uintptr(device), uintptr(unsafe.Pointer(src))
		if !upload {
			copyProc, to, from = d2h, uintptr(unsafe.Pointer(dst)), uintptr(device)
		}
		if err := cudaCall(a.cuEventRecord, start, 0); err != nil {
			return 0, err
		}
		for i := 0; i < transfersPerSample; i++ {
			if err := cudaCall(copyProc, to, from, transferSize, 0); err != nil {
				return 0, err
			}
		}
		if err := cudaCall(a.cuEventRecord, stop, 0); err != nil {
			return 0, err
		}
		sample()
		if err := cudaCall(a.cuEventSynchronize, stop); err != nil {
			return 0, err
		}
		var ms float32
		if err := cudaCall(a.cuEventElapsedTime, uintptr(unsafe.Pointer(&ms)), start, stop); err != nil {
			return 0, err
		}
		return float64(ms), nil
	}
	// SAFETY: CUDA allocated exactly transferSize bytes for each buffer.
	// Both are alive until the synchronous measurement returns.
	return measureTransfers(unsafe.Slice(src, transferSize), unsafe.Slice(dst, transferSize), transfer)
}
