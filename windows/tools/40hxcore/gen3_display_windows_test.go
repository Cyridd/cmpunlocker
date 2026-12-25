package hxcore

import (
	"strings"
	"testing"
)

func TestDisplayRetryAfterGen3Refusal(t *testing.T) {
	const bdf = "0000:01:00.0"
	for _, speed := range []uint32{1, 2} {
		link := RmLinkInfo{MaxSpeed: 3, CapGen: 3, CurSpeed: speed, CurrGen: speed, GpuGen: speed}
		live := link.displayRetryHint(0x56)
		if !strings.Contains(live, "40HXInstaller.exe -gen3") || link.displayRetryHint(0x55) != "" {
			t.Fatalf("unexpected live advice for Gen%d: %q", speed, live)
		}
		status := "FAILED: " + pcieSpeedError(bdf, speed+1, 0x56, link).Error()
		hint := link.Gen3DisplayHint(status, bdf)
		if !strings.Contains(hint, bdf) || !strings.Contains(hint, live) || !strings.Contains(hint, "0x56") {
			t.Fatalf("unexpected saved advice for %q: %q", status, hint)
		}
	}
}

func TestDisplayRetryRequiresEligibleLiveLink(t *testing.T) {
	const bdf = "0000:01:00.0"
	const status = "FAILED: GPU 0000:01:00.0 SET_PCIE_SPEED(2) failed: status=0x56"
	for _, link := range []RmLinkInfo{
		{CapGen: 3, CurSpeed: 1, SpeedChangesDisabled: true},
		{CapGen: 2, CurSpeed: 1},
		{MaxSpeed: 3, CurSpeed: 1},
		{CapGen: 3},
		{CapGen: 3, CurSpeed: 3},
		{CapGen: 3, CurSpeed: 15},
	} {
		if link.displayRetryHint(0x56) != "" || link.Gen3DisplayHint(status, bdf) != "" {
			t.Errorf("unexpected display advice for %+v", link)
		}
	}
}
