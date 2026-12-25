// SPDX-License-Identifier: MIT
package display

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestFirmwareClockConvention(t *testing.T) {
	for _, minutes := range []int{0, 300, 345, -210, -480} {
		zone := time.FixedZone("test", minutes*60)
		boot := time.Date(2026, 1, 1, 0, 1, 7, 0, zone)
		policy := boot.Add(-time.Hour)
		recent := boot.Add(-7 * time.Second)
		stamp := recent.Add(-time.Duration(minutes) * time.Minute)
		if got := FirmwareLogTime(stamp, true); !got.Equal(recent) || !RecentBoot(got, policy, boot) {
			t.Fatalf("UTC RTC offset %d, got %s", minutes, got)
		}
		if !RecentBoot(FirmwareLogTime(recent, false), policy, boot) {
			t.Fatalf("local RTC offset %d", minutes)
		}
		if minutes != 0 && (RecentBoot(FirmwareLogTime(stamp, false), policy, boot) || RecentBoot(FirmwareLogTime(recent, true), policy, boot)) {
			t.Fatal("accepted a log from the wrong clock convention")
		}
		if RecentBoot(FirmwareLogTime(stamp.Add(-5*time.Minute), true), policy, boot) ||
			RecentBoot(FirmwareLogTime(stamp.Add(13*time.Second), true), policy, boot) ||
			RecentBoot(FirmwareLogTime(stamp, true), recent.Add(time.Second), boot) {
			t.Fatal("accepted stale, future or pre-policy UTC log")
		}
	}
}

func TestPartialJ5Log(t *testing.T) {
	const shadows = "GEN3_SHADOWS sms=36 devid_swap=true devid=1f07 wdata=0\n"
	const j5 = "GEN3_DISPLAY_J5 ready=false\n"
	const pdisp = "GEN3_DISPLAY ran=true post_cls=c5700400 post_gates_cls=c5700400 wdata_end=00000000\n" +
		"GEN3_DISPLAY_INIT clk_init=true\n"
	const ready = "GEN3_DISPLAY_V2 READY devid=1F07 sms=36 swap=true\n"
	const result = "CMPUNLOCKER-GEN3: RESULT Ok(()) LCAP=00453d03\n"
	const end = "CMPUNLOCKER: HANDOFF_READY Full\n"
	const legacy = shadows + j5 + pdisp + result + end
	const io = "GEN3_DISPLAY_J5_IO status=PadMode hpd=0000030e pad=000023a2\n"
	for _, tc := range []struct {
		body   string
		reason J5Failure
	}{
		{legacy, "ready=false"},
		{strings.ReplaceAll(legacy, "GEN3", "FUSE"), "ready=false"},
		{strings.ReplaceAll(shadows+j5+io+pdisp+result+end, "GEN3", "FUSE"), "PadMode"},
		{shadows + j5 + io + pdisp + result + end, "PadMode"},
	} {
		err := RTX2070.CheckLog([]byte(tc.body))
		var failed J5Failure
		if !errors.As(err, &failed) || failed != tc.reason {
			t.Fatalf("expected a partial result, got %v", err)
		}
	}
	for _, invalid := range []string{
		"CMPUNLOCKER-GEN3: POLICY requested=false\n" + legacy,
		strings.Replace(legacy, "GEN3", "FUSE", 1),
		strings.Replace(ready+result+end, "GEN3: RESULT", "FUSE: RESULT", 1),
		legacy + "CMPUNLOCKER: ABORT test\n", shadows + j5 + pdisp + ready + result + end,
		shadows + j5 + pdisp + result, shadows + j5 + result + end, j5 + pdisp + result + end,
		shadows + j5 + io + io + pdisp + result + end,
		shadows + j5 + strings.Replace(io, "PadMode", "Ready", 1) + pdisp + result + end,
		strings.Replace(legacy, "post_gates_cls=c5700400", "post_gates_cls=badf1301", 1),
		strings.Replace(legacy, "wdata_end=00000000", "wdata_end=00000001", 1),
		strings.Replace(legacy, "clk_init=true", "clk_init=false", 1),
		strings.Replace(legacy, "devid=1f07", "devid=1f06", 1),
		strings.Replace(legacy, "sms=36", "sms=34", 1),
		strings.Replace(legacy, "Ok(())", "Err(GateRestore)", 1),
	} {
		var failed J5Failure
		if err := RTX2070.CheckLog([]byte(invalid)); err == nil || errors.As(err, &failed) {
			t.Fatalf("invalid evidence counted as PDISP success: %q", invalid)
		}
	}
	good := shadows + "GEN3_DISPLAY_J5 ready=true\nGEN3_DISPLAY_J5_IO status=Ready hpd=0000030e pad=0000e3a1 spare=00000000 i2c3=00000003\n" + pdisp
	if err := RTX2070.CheckLog([]byte(good + ready + result + end)); err != nil {
		t.Fatal(err)
	}
	if err := RTX2070.CheckLog([]byte(good + result + end)); err == nil {
		t.Fatal("readback alone replaced the READY marker")
	}
}
