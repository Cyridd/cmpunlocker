//go:build windows

package hxcore

import (
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

const (
	cuDeviceAttrMultiprocessorCount = 16
	cuDeviceAttrPciBusID            = 33
	cuDeviceAttrPciDeviceID         = 34
	cuDeviceAttrPciDomainID         = 50
	cuDeviceAttrComputeCapMajor     = 75
	cuDeviceAttrComputeCapMinor     = 76
)

type cudaKey struct {
	Domain uint32
	Bus    uint16
	Slot   uint16
}

type cudaAPI struct {
	dll                  *syscall.LazyDLL
	cuInit               *syscall.LazyProc
	cuDeviceGetCount     *syscall.LazyProc
	cuDeviceGet          *syscall.LazyProc
	cuDeviceGetAttribute *syscall.LazyProc
	cuCtxCreate          *syscall.LazyProc
	cuCtxDestroy         *syscall.LazyProc
	cuModuleLoadData     *syscall.LazyProc
	cuModuleUnload       *syscall.LazyProc
	cuModuleGetFunction  *syscall.LazyProc
	cuMemAlloc           *syscall.LazyProc
	cuMemFree            *syscall.LazyProc
	cuLaunchKernel       *syscall.LazyProc
	cuEventCreate        *syscall.LazyProc
	cuEventRecord        *syscall.LazyProc
	cuEventSynchronize   *syscall.LazyProc
	cuEventElapsedTime   *syscall.LazyProc
	cuEventDestroy       *syscall.LazyProc
}

func loadCudaAPI() (*cudaAPI, error) {
	dll := syscall.NewLazyDLL("nvcuda.dll")
	if err := dll.Load(); err != nil {
		return nil, fmt.Errorf("nvcuda.dll unavailable: %w", err)
	}
	api := &cudaAPI{
		dll:                  dll,
		cuInit:               dll.NewProc("cuInit"),
		cuDeviceGetCount:     dll.NewProc("cuDeviceGetCount"),
		cuDeviceGet:          dll.NewProc("cuDeviceGet"),
		cuDeviceGetAttribute: dll.NewProc("cuDeviceGetAttribute"),
		cuCtxCreate:          dll.NewProc("cuCtxCreate_v2"),
		cuCtxDestroy:         dll.NewProc("cuCtxDestroy_v2"),
		cuModuleLoadData:     dll.NewProc("cuModuleLoadData"),
		cuModuleUnload:       dll.NewProc("cuModuleUnload"),
		cuModuleGetFunction:  dll.NewProc("cuModuleGetFunction"),
		cuMemAlloc:           dll.NewProc("cuMemAlloc_v2"),
		cuMemFree:            dll.NewProc("cuMemFree_v2"),
		cuLaunchKernel:       dll.NewProc("cuLaunchKernel"),
		cuEventCreate:        dll.NewProc("cuEventCreate"),
		cuEventRecord:        dll.NewProc("cuEventRecord"),
		cuEventSynchronize:   dll.NewProc("cuEventSynchronize"),
		cuEventElapsedTime:   dll.NewProc("cuEventElapsedTime"),
		cuEventDestroy:       dll.NewProc("cuEventDestroy_v2"),
	}
	for _, p := range []*syscall.LazyProc{
		api.cuInit, api.cuDeviceGetCount, api.cuDeviceGet, api.cuDeviceGetAttribute,
		api.cuCtxCreate, api.cuCtxDestroy, api.cuModuleLoadData, api.cuModuleUnload,
		api.cuModuleGetFunction, api.cuMemAlloc, api.cuMemFree, api.cuLaunchKernel,
		api.cuEventCreate, api.cuEventRecord, api.cuEventSynchronize,
		api.cuEventElapsedTime, api.cuEventDestroy,
	} {
		if err := p.Find(); err != nil {
			return nil, fmt.Errorf("nvcuda.dll missing %s: %w", p.Name, err)
		}
	}
	return api, nil
}

func (a *cudaAPI) getAttr(dev int32, attr int32) (int32, error) {
	var val int32
	r, _, _ := a.cuDeviceGetAttribute.Call(
		uintptr(unsafe.Pointer(&val)),
		uintptr(attr),
		uintptr(dev),
	)
	if r != 0 {
		return 0, fmt.Errorf("cuDeviceGetAttribute(%d) rc=%d", attr, r)
	}
	return val, nil
}

func (a *cudaAPI) runKernelTimed(fn uintptr, grid, block uint32, dOut uint64, iters uint32, ev0, ev1 uintptr, sample func()) (float64, error) {
	params := [2]uintptr{
		uintptr(unsafe.Pointer(&dOut)),
		uintptr(unsafe.Pointer(&iters)),
	}
	r, _, _ := a.cuEventRecord.Call(ev0, 0)
	if r != 0 {
		return 0, fmt.Errorf("cuEventRecord(start) rc=%d", r)
	}
	r, _, _ = a.cuLaunchKernel.Call(
		fn,
		uintptr(grid), 1, 1,
		uintptr(block), 1, 1,
		0, 0,
		uintptr(unsafe.Pointer(&params[0])),
		0,
	)
	runtime.KeepAlive(&dOut)
	runtime.KeepAlive(&iters)
	runtime.KeepAlive(&params)
	if r != 0 {
		return 0, fmt.Errorf("cuLaunchKernel rc=%d", r)
	}
	r, _, _ = a.cuEventRecord.Call(ev1, 0)
	if r != 0 {
		return 0, fmt.Errorf("cuEventRecord(end) rc=%d", r)
	}
	// Read RM after submitting the kernel and stop event. The CPU-side
	// query stays outside the elapsed time measured on the GPU.
	if sample != nil {
		sample()
	}
	r, _, _ = a.cuEventSynchronize.Call(ev1)
	if r != 0 {
		return 0, fmt.Errorf("cuEventSynchronize rc=%d", r)
	}
	var ms float32
	r, _, _ = a.cuEventElapsedTime.Call(uintptr(unsafe.Pointer(&ms)), ev0, ev1)
	if r != 0 {
		return 0, fmt.Errorf("cuEventElapsedTime rc=%d", r)
	}
	return float64(ms), nil
}

// cuDeviceGetLuid identifies the Windows adapter for this exact CUDA device.
// A missing LUID (for example with a non-WDDM driver) leaves compute usable.
func (a *cudaAPI) displayLUID(dev int32) [2]uint32 {
	var luid [2]uint32
	var nodeMask uint32
	proc := a.dll.NewProc("cuDeviceGetLuid")
	if proc.Find() == nil {
		rc, _, _ := proc.Call(uintptr(unsafe.Pointer(&luid)), uintptr(unsafe.Pointer(&nodeMask)), uintptr(dev))
		if rc == 0 && nodeMask != 0 {
			return luid
		}
	}
	return [2]uint32{}
}

func (a *cudaAPI) deviceResources(dev int32) (uint32, uint32) {
	sm, _ := a.getAttr(dev, cuDeviceAttrMultiprocessorCount)
	total := a.dll.NewProc("cuDeviceTotalMem_v2")
	var size uintptr
	if total.Find() == nil {
		if rc, _, _ := total.Call(uintptr(unsafe.Pointer(&size)), uintptr(dev)); rc != 0 {
			size = 0
		}
	}
	return uint32(max(sm, 0)), uint32(size >> 20)
}

func (a *cudaAPI) probeDevice(dev int32, sample func()) CudaComputeResult {
	var res CudaComputeResult
	sm, err := a.getAttr(dev, cuDeviceAttrMultiprocessorCount)
	if err != nil || sm <= 0 {
		res.Error = fmt.Sprintf("cannot query SM count: %v", err)
		return res
	}
	major, _ := a.getAttr(dev, cuDeviceAttrComputeCapMajor)
	minor, _ := a.getAttr(dev, cuDeviceAttrComputeCapMinor)
	if major < 7 || (major == 7 && minor < 5) {
		res.Error = fmt.Sprintf("compute capability %d.%d below sm_75", major, minor)
		return res
	}

	var ctx uintptr
	if r, _, _ := a.cuCtxCreate.Call(uintptr(unsafe.Pointer(&ctx)), 0, uintptr(dev)); r != 0 {
		res.Error = fmt.Sprintf("cuCtxCreate_v2 rc=%d", r)
		return res
	}
	defer a.cuCtxDestroy.Call(ctx)

	ptxBytes := []byte(cudaProbePTX)
	var mod uintptr
	r, _, _ := a.cuModuleLoadData.Call(uintptr(unsafe.Pointer(&mod)), uintptr(unsafe.Pointer(&ptxBytes[0])))
	runtime.KeepAlive(ptxBytes)
	if r != 0 {
		res.Error = fmt.Sprintf("cuModuleLoadData rc=%d", r)
		return res
	}
	defer a.cuModuleUnload.Call(mod)

	getFunc := func(name string) (uintptr, error) {
		nb := append([]byte(name), 0)
		var fn uintptr
		rc, _, _ := a.cuModuleGetFunction.Call(uintptr(unsafe.Pointer(&fn)), mod, uintptr(unsafe.Pointer(&nb[0])))
		runtime.KeepAlive(nb)
		if rc != 0 {
			return 0, fmt.Errorf("cuModuleGetFunction(%s) rc=%d", name, rc)
		}
		return fn, nil
	}
	fnDp4a, err1 := getFunc("cmp40_dp4a_bench")
	fnWmma, err2 := getFunc("cmp40_wmma_fp16_bench")
	if err1 != nil && err2 != nil {
		res.Error = fmt.Sprintf("%v; %v", err1, err2)
		return res
	}

	grid := uint32(sm) * cudaProbeBlocksPerSM
	block := uint32(cudaProbeBlockThreads)
	totalThreads := uint64(grid) * uint64(block)

	var dOut uint64
	if rc, _, _ := a.cuMemAlloc.Call(uintptr(unsafe.Pointer(&dOut)), uintptr(totalThreads*4)); rc != 0 {
		res.Error = fmt.Sprintf("cuMemAlloc_v2 rc=%d", rc)
		return res
	}
	defer a.cuMemFree.Call(uintptr(dOut))

	var ev0, ev1 uintptr
	if rc, _, _ := a.cuEventCreate.Call(uintptr(unsafe.Pointer(&ev0)), 0); rc != 0 {
		res.Error = fmt.Sprintf("cuEventCreate(0) rc=%d", rc)
		return res
	}
	defer a.cuEventDestroy.Call(ev0)
	if rc, _, _ := a.cuEventCreate.Call(uintptr(unsafe.Pointer(&ev1)), 0); rc != 0 {
		res.Error = fmt.Sprintf("cuEventCreate(1) rc=%d", rc)
		return res
	}
	defer a.cuEventDestroy.Call(ev1)

	// Measure WMMA FP16 first (with up to ~300 ms warmup to bring GPU from P8 to P0).
	if err2 == nil {
		deadline := time.Now().Add(320 * time.Millisecond)
		var best float64
		for i := 0; i < 40; i++ {
			ms, kerr := a.runKernelTimed(fnWmma, grid, block, dOut, cudaProbeWmmaIters, ev0, ev1, nil)
			if kerr != nil {
				res.Error = kerr.Error()
				break
			}
			rate := calcWmmaFP16TFLOPS(totalThreads, cudaProbeWmmaIters, ms)
			if rate > best {
				best = rate
			}
			if i >= 2 && time.Now().After(deadline) {
				break
			}
		}
		for i := 0; i < 3; i++ {
			var readLink func()
			if i == 0 {
				readLink = sample
			}
			ms, kerr := a.runKernelTimed(fnWmma, grid, block, dOut, cudaProbeWmmaIters, ev0, ev1, readLink)
			if kerr != nil {
				break
			}
			if rate := calcWmmaFP16TFLOPS(totalThreads, cudaProbeWmmaIters, ms); rate > best {
				best = rate
			}
		}
		if best > 0 {
			res.WmmaFP16OK = true
			res.WmmaFP16TFLOPS = best
		}
	}

	// Measure INT8 dp4a (GPU is already boosted; run a short warmup + 3 samples).
	if err1 == nil {
		deadline := time.Now().Add(150 * time.Millisecond)
		var best float64
		for i := 0; i < 20; i++ {
			ms, kerr := a.runKernelTimed(fnDp4a, grid, block, dOut, cudaProbeDp4aIters, ev0, ev1, nil)
			if kerr != nil {
				if res.Error == "" {
					res.Error = kerr.Error()
				}
				break
			}
			rate := calcDp4aTOPS(totalThreads, cudaProbeDp4aIters, ms)
			if rate > best {
				best = rate
			}
			if i >= 2 && time.Now().After(deadline) {
				break
			}
		}
		for i := 0; i < 3; i++ {
			var readLink func()
			if i == 0 {
				readLink = sample
			}
			ms, kerr := a.runKernelTimed(fnDp4a, grid, block, dOut, cudaProbeDp4aIters, ev0, ev1, readLink)
			if kerr != nil {
				break
			}
			if rate := calcDp4aTOPS(totalThreads, cudaProbeDp4aIters, ms); rate > best {
				best = rate
			}
		}
		if best > 0 {
			res.Dp4aOK = true
			res.Dp4aTOPS = best
		}
	}

	res.Measured, res.Unlocked = EvaluateComputeUnlock(
		res.Dp4aOK, res.Dp4aTOPS, res.WmmaFP16OK, res.WmmaFP16TFLOPS,
	)
	return res
}

// CUDA contexts are thread-local. The caller keeps the thread locked
// from discovery through the last context destruction.
func cudaDevices() (*cudaAPI, map[cudaKey]int32, error) {
	api, err := loadCudaAPI()
	if err != nil {
		return nil, nil, err
	}
	if r, _, _ := api.cuInit.Call(0); r != 0 {
		return nil, nil, fmt.Errorf("cuInit failed: rc=%d", r)
	}
	var count int32
	if r, _, _ := api.cuDeviceGetCount.Call(uintptr(unsafe.Pointer(&count))); r != 0 {
		return nil, nil, fmt.Errorf("cuDeviceGetCount failed: rc=%d", r)
	}
	devices := make(map[cudaKey]int32)
	for i := int32(0); i < count; i++ {
		var dev int32
		if r, _, _ := api.cuDeviceGet.Call(uintptr(unsafe.Pointer(&dev)), uintptr(i)); r != 0 {
			continue
		}
		dom, errD := api.getAttr(dev, cuDeviceAttrPciDomainID)
		bus, errB := api.getAttr(dev, cuDeviceAttrPciBusID)
		slot, errS := api.getAttr(dev, cuDeviceAttrPciDeviceID)
		if errD != nil || errB != nil || errS != nil {
			continue
		}
		key := cudaKey{Domain: uint32(dom), Bus: uint16(bus), Slot: uint16(slot)}
		devices[key] = dev
	}
	return api, devices, nil
}

// ProbeCudaCompute runs the compute probes for the requested PCI slots.
func ProbeCudaCompute(targets []RmGPUInfo) (map[cudaKey]CudaComputeResult, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	api, devices, err := cudaDevices()
	if err != nil {
		return nil, err
	}
	results := make(map[cudaKey]CudaComputeResult)
	if len(targets) == 0 {
		for key, dev := range devices {
			results[key] = api.probeDevice(dev, nil)
		}
		return results, nil
	}
	for _, t := range targets {
		key := cudaKey{t.Domain, t.Bus, t.Slot}
		if dev, ok := devices[key]; ok {
			results[key] = api.probeDevice(dev, nil)
		}
	}
	return results, nil
}
