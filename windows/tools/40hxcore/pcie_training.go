package hxcore

import (
	"errors"
	"fmt"
	"time"
)

const (
	nvErrGPULost      = 0x0f
	nvErrGPUReset     = 0x10
	nvErrInvalidState = 0x40
	DefaultGen3Delay  = 200 * time.Millisecond
)

// A marker survives a crash between the request and its readback. A nonempty
// marker blocks later requests until the operator acknowledges that PCI slot.
type linkTrainer struct {
	bdf    string
	set    func(uint32) (uint32, error)
	read   func() (RmLinkInfo, error)
	marker func() (string, error)
	save   func(string) error
	sleep  func(time.Duration)
	logf   func(string, ...any)
}

func (t linkTrainer) train(link RmLinkInfo, target uint32, delay time.Duration) error {
	if target != 2 && target != 3 {
		return errors.New("expected PCIe Gen2 or Gen3")
	}
	saved, err := t.marker()
	if err != nil {
		return fmt.Errorf("GPU %s cannot verify PCIe pause: %w", t.bdf, err)
	}
	if saved != "" {
		return fmt.Errorf("GPU %s PCIe requests paused: %s", t.bdf, saved)
	}
	if validLink(link) && link.CurSpeed >= target {
		t.logf("[PCIe] %s already running at Gen%d x%d.\n", t.bdf, link.CurSpeed, link.CurWidth)
		return nil
	}
	if !validLink(link) || (link.MaxSpeed == 0 && link.CapGen == 0) {
		return fmt.Errorf("GPU %s RM link status unavailable, no request sent", t.bdf)
	}
	if link.MaxSpeed < target && link.CapGen < target {
		return fmt.Errorf("GPU %s does not advertise Gen%d (max=Gen%d, cap=Gen%d)", t.bdf, target, link.MaxSpeed, link.CapGen)
	}
	for speed := link.CurSpeed + 1; speed <= target; speed++ {
		if err := t.save(fmt.Sprintf("SET_PCIE_SPEED(%d) interrupted before verified completion", speed)); err != nil {
			return fmt.Errorf("GPU %s cannot record pending request: %w", t.bdf, err)
		}
		var st uint32
		var after RmLinkInfo
		for attempt := 0; ; attempt++ {
			st, err = t.set(speed)
			if err != nil {
				return t.pause(fmt.Errorf("GPU %s SET_PCIE_SPEED(%d) transport error: %w", t.bdf, speed, err))
			}
			if st == 0 || !retryPcieSpeed(st, link) || attempt >= gen3DefaultRetries {
				break
			}
			t.logf("[PCIe] %s SET_PCIE_SPEED(%d) status=0x%x, retry %d/%d\n", t.bdf, speed, st, attempt+1, gen3DefaultRetries)
			t.sleep(time.Duration(gen3DefaultRetryDelayMs) * time.Millisecond)
			fresh, err := t.read()
			if err != nil || !validLink(fresh) {
				return t.pause(fmt.Errorf("GPU %s SET_PCIE_SPEED(%d) status=0x%x, link unavailable before retry (err=%v)", t.bdf, speed, st, err))
			}
			link = fresh
			if link.CurSpeed >= speed || link.SpeedChangesDisabled || (speed == 3 && link.CurSpeed != 2) ||
				(link.MaxSpeed < target && link.CapGen < target) {
				after = link
				break
			}
		}
		t.logf("[PCIe] %s SET_PCIE_SPEED(%d) -> status=0x%x\n", t.bdf, speed, st)
		if st == nvErrGPUReset || st == nvErrInvalidState || st == nvErrGPULost {
			return t.pause(pcieSpeedError(t.bdf, speed, st, link))
		}
		if st == 0 && speed == 2 {
			t.logf("[PCIe] %s waiting %v before Gen2 readback\n", t.bdf, delay)
			t.sleep(delay)
		}
		var readErr error
		if after.CurSpeed == 0 {
			after, readErr = t.read()
		}
		if readErr != nil || !validLink(after) {
			return t.pause(fmt.Errorf("GPU %s SET_PCIE_SPEED(%d) status=0x%x, link unavailable at readback (err=%v)", t.bdf, speed, st, readErr))
		}
		t.logf("[PCIe] %s after Gen%d request: cur=Gen%d x%d (%s)\n", t.bdf, speed, after.CurSpeed, after.CurWidth, after.GenInfoString())
		if err := t.save(""); err != nil {
			return fmt.Errorf("GPU %s cannot clear pending request: %w", t.bdf, err)
		}
		if after.CurSpeed >= target {
			return nil
		}
		if st != 0 && after.CurSpeed < speed {
			return pcieSpeedError(t.bdf, speed, st, after)
		}
		if after.CurSpeed != speed {
			return fmt.Errorf("GPU %s link stayed at Gen%d x%d after SET_PCIE_SPEED(%d)", t.bdf, after.CurSpeed, after.CurWidth, speed)
		}
		if (after.MaxSpeed < target && after.CapGen < target) || after.SpeedChangesDisabled {
			return fmt.Errorf("GPU %s Gen2 reached, skipping Gen3 (%s)", t.bdf, after.GenInfoString())
		}
		link = after
	}
	return nil
}

func validLink(link RmLinkInfo) bool {
	return link.CurSpeed >= 1 && link.CurSpeed <= 6 && link.CurWidth >= 1 && link.CurWidth <= 32
}

func (t linkTrainer) pause(cause error) error {
	err := t.save(cause.Error())
	return errors.Join(fmt.Errorf("%w. PCIe requests paused for %s. Stop retries and power off the GPU before recovery", cause, t.bdf), err)
}
