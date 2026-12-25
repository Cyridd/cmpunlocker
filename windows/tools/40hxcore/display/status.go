// SPDX-License-Identifier: MIT
package display

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"time"
)

func (d Device) CheckRegistry(store Store) error {
	saved, err := BackupDevice(store)
	if err != nil {
		return err
	}
	if saved == "" || saved != d {
		return errors.New("no matching display backup for this driver")
	}
	for name, want := range profile {
		got, err := store.Read(name)
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		if (want == nil) != (got == nil) || !bytes.Equal(want, got) {
			return fmt.Errorf("unexpected display setting %s", name)
		}
	}
	for _, name := range []string{"RmDisableGsp", "RmDisableDisplay", "EdidLock"} {
		value, err := store.Read(name)
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		if value != nil {
			return fmt.Errorf("conflicting display setting %s", name)
		}
	}
	image, err := store.Read("vbios")
	if err != nil {
		return err
	}
	if !ValidImage(image) {
		return errors.New("missing or modified V19 software image")
	}
	return nil
}

// Windows decodes FAT times as local wall time. Only the firmware log is
// written by the RTC. DISPLAY.CFG is written by Windows. Pick one clock
// convention up front so an old log cannot pass by trying a second offset.
func FirmwareLogTime(modified time.Time, utcRTC bool) time.Time {
	if !utcRTC {
		return modified
	}
	_, offset := modified.Zone()
	return modified.Add(time.Duration(offset) * time.Second)
}

// ESP timestamps are only a freshness check. A clock disagreement should
// produce an inconclusive result even for an otherwise valid FULL log.
func RecentBoot(log, policy, boot time.Time) bool {
	return !log.Before(policy) && policy.Before(boot) && !log.Before(boot.Add(-5*time.Minute)) && !log.After(boot.Add(5*time.Second))
}

const ReadyMarker = "GEN3_DISPLAY_V2 READY devid="

// J5Failure identifies a completed PDISP initialization with no J5 confirmation.
// Older firmware only recorded ready=false, without a reason.
type J5Failure string

func (j J5Failure) Error() string {
	return "PDISP initialized, J5 unconfirmed (" + string(j) + ")"
}

func field(line, name string) string {
	var found string
	for _, word := range strings.Fields(line) {
		if value, ok := strings.CutPrefix(word, name+"="); ok {
			if found != "" || value == "" {
				return ""
			}
			found = value
		}
	}
	return found
}

func (d Device) matchesSetup(id, sms, swap string) bool {
	if id != string(d) || swap != fmt.Sprint(d != Stock) {
		return false
	}
	return (sms == "34" && (d == Stock || d == RTX2060S)) ||
		(sms == "36" && (d == Stock || d == RTX2070))
}

// CheckLog accepts only the verified body of one FULL log. READY is emitted
// after checking PDISP both before and after gate closure. HPD can be low.
func (d Device) CheckLog(body []byte) error {
	var ready, result, handoff bool
	var shadows, pdisp, clocks bool
	var j5, reason string
	for line := range strings.SplitSeq(string(body), "\n") {
		switch {
		case strings.HasPrefix(line, "CMPUNLOCKER: ABORT"), strings.HasPrefix(line, "GEN3_DISPLAY_SKIPPED"), strings.HasPrefix(line, "TARGET_COUNT "):
			return errors.New("EFI skipped display or aborted")
		case strings.HasPrefix(line, "GEN3_SHADOWS "):
			if shadows || ready || result || field(line, "wdata") != "0" ||
				!d.matchesSetup(strings.ToUpper(field(line, "devid")), field(line, "sms"), field(line, "devid_swap")) {
				return errors.New("EFI shadow or device mismatch")
			}
			shadows = true
		case strings.HasPrefix(line, "GEN3_DISPLAY_J5 "):
			j := field(line, "ready")
			if j5 != "" || ready || result || (j != "true" && j != "false") {
				return errors.New("invalid EFI J5 record")
			}
			j5 = j
		case strings.HasPrefix(line, "GEN3_DISPLAY_J5_IO "):
			if reason != "" || j5 == "" || ready || result {
				return errors.New("unexpected EFI J5 readback")
			}
			reason = field(line, "status")
			switch reason {
			case "Ready", "Unreadable", "HpdRoute", "PadMode", "PadPower", "I2cRelease":
			default:
				return errors.New("unknown EFI J5 status")
			}
			if (reason == "Ready") != (j5 == "true") {
				return errors.New("conflicting EFI J5 status")
			}
		case strings.HasPrefix(line, "GEN3_DISPLAY "):
			if pdisp || ready || result || field(line, "ran") != "true" || field(line, "post_cls") != "c5700400" ||
				field(line, "post_gates_cls") != "c5700400" || field(line, "wdata_end") != "00000000" {
				return errors.New("EFI did not confirm PDISP after gate closure")
			}
			pdisp = true
		case strings.HasPrefix(line, "GEN3_DISPLAY_INIT "):
			if clocks || ready || result || field(line, "clk_init") != "true" {
				return errors.New("EFI did not initialize display clocks")
			}
			clocks = true
		case strings.HasPrefix(line, ReadyMarker):
			fields := strings.Fields(line)
			if ready || result || j5 == "false" || len(fields) != 5 || !strings.HasPrefix(fields[3], "sms=") ||
				!d.matchesSetup(field(line, "devid"), field(line, "sms"), field(line, "swap")) {
				return errors.New("EFI display identity or SM count mismatch")
			}
			ready = true
		case strings.HasPrefix(line, "CMPUNLOCKER-GEN3: RESULT "):
			if result || !strings.HasPrefix(line, "CMPUNLOCKER-GEN3: RESULT Ok(()) ") {
				return errors.New("EFI did not confirm PDISP and Gen3 initialization")
			}
			result = true
		case line == "CMPUNLOCKER: HANDOFF_READY Full":
			if !result || handoff {
				return errors.New("unexpected EFI handoff")
			}
			handoff = true
		}
	}
	if !handoff {
		return errors.New("missing FULL display handoff in the EFI log")
	}
	if !ready {
		if shadows && pdisp && clocks && j5 == "false" {
			if reason == "" {
				reason = "ready=false"
			}
			return J5Failure(reason)
		}
		return errors.New("missing EFI display READY record")
	}
	return nil
}
