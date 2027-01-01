package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"

	hxcore "40hxcore"
)

// Keep driver calls out of the window process. After a failed resume a
// blocked RM or CUDA call must not prevent a partial diagnostics report.
func runProbeWorker(benchmark bool) {
	var st *hxcore.UnlockState
	if benchmark {
		st = hxcore.BenchmarkUnlockState()
	} else {
		st = hxcore.ProbeUnlockState(true)
	}
	probeDisplays(st.GPUs)
	if err := json.NewEncoder(os.Stdout).Encode(st); err != nil {
		os.Exit(2)
	}
}

func probeGPU(parent context.Context, benchmark bool) *hxcore.UnlockState {
	exe, err := os.Executable()
	if err != nil {
		return &hxcore.UnlockState{CudaErr: err.Error()}
	}
	ctx, cancel := context.WithTimeout(parent, 60*time.Second)
	defer cancel()
	args := []string{"-probe-worker"}
	if benchmark {
		args = append(args, "-benchmark")
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.WaitDelay = 2 * time.Second
	data, err := cmd.Output()
	var st hxcore.UnlockState
	if err == nil {
		err = json.Unmarshal(data, &st)
	}
	if err != nil {
		reason := fmt.Sprintf("GPU probe: %v", err)
		if ctx.Err() != nil {
			reason = tr("GPU probe timed out after 60 seconds", "Проверка GPU не завершилась за 60 секунд", "GPU 检测超时（60 秒）")
		}
		return &hxcore.UnlockState{CudaErr: reason}
	}
	return &st
}

func benchmarkComplete(gpus []hxcore.GPUUnlockState) bool {
	for _, g := range gpus {
		b := g.Benchmark
		if b == nil || b.Error != "" || b.VerifiedBytes == 0 || b.HostToDevice <= 0 || b.DeviceToHost <= 0 {
			return false
		}
	}
	return len(gpus) > 0
}
