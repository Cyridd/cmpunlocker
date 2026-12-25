// SPDX-License-Identifier: MIT
package display

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestPresentDisplayIdentity(t *testing.T) {
	if got, err := Target(boardID+"&REV_A1\\instance", nil); err != nil || got != Stock || got.Policy() != Enabled {
		t.Fatal(got, err)
	}
	for _, d := range []Device{RTX2060S, RTX2070} {
		base := "PCI\\VEN_10DE&DEV_" + string(d)
		board := base + "&SUBSYS_88041043"
		instance := strings.ToLower(board + "&REV_A1\\instance")
		for _, class := range []string{"CC_0302", "CC_030200"} {
			classID := base + "&" + class
			got, err := Target(instance, []string{board, strings.ToLower(classID)})
			if err != nil || got != d || got.Policy() != "CMP40HX_DISPLAY_V2="+string(d)+"\n" {
				t.Fatal(got, err)
			}
			if !d.MatchesDriver(base) || !d.MatchesDriver(board) || !d.MatchesDriver(classID) {
				t.Fatal("expected matching driver")
			}
			if got, err := Target(board+"0", []string{classID}); err == nil || got != "" {
				t.Fatal("accepted wrong subsystem")
			}
		}
		for _, bad := range [][]string{nil, {board}, {base + "&CC_0300"}, {base + "&CC_0302000"}, {base + "&XCC_0302"}, {stockID + "&CC_0302"}, {base + "&CC_0302", base + "&CC_030000"}} {
			if got, _ := Target(instance, bad); got != "" {
				t.Fatalf("accepted %q", bad)
			}
		}
		for _, bad := range []string{stockID, base + "0", board + "0", base + "&CC_0300", strings.Replace(base, "10DE", "ABCD", 1)} {
			if d.MatchesDriver(bad) {
				t.Fatalf("accepted %q", bad)
			}
		}
	}
	if Device("FFFF").Policy() != "" {
		t.Fatal("unsupported PCI ID")
	}
}

func TestBackupBoundToDriverID(t *testing.T) {
	for _, d := range []Device{Stock, RTX2060S, RTX2070} {
		m := testStore()
		if err := d.apply(m, []byte("fixture"), func(bool) error { return nil }); err != nil {
			t.Fatal(err)
		}
		if got, err := BackupDevice(m); err != nil || got != d {
			t.Fatal(got, err)
		}
		before := m.writes
		if err := d.CheckRegistry(m); err == nil || !strings.Contains(err.Error(), "V19") {
			t.Fatal("expected bad V19", err)
		}
		m.values["RMEnableIMP"] = dword(1)
		if err := d.CheckRegistry(m); err == nil || !strings.Contains(err.Error(), "RMEnableIMP") {
			t.Fatal("expected RM drift", err)
		}
		m.values["RMEnableIMP"] = dword(0)
		delete(m.values, "vbios")
		for _, other := range []Device{Stock, RTX2060S, RTX2070} {
			if other != d && other.Restore(m) == nil {
				t.Fatal("rollback allowed on another device")
			}
		}
		if before != m.writes {
			t.Fatal("status or mismatched rollback modified the store")
		}
		if err := d.Restore(m); err != nil || !reflect.DeepEqual(m.values, testStore().values) {
			t.Fatal(err, m.values)
		}
	}
}

func TestHeadlessDisplayLog(t *testing.T) {
	for _, tc := range []struct {
		d   Device
		sms int
	}{{Stock, 34}, {Stock, 36}, {RTX2060S, 34}, {RTX2070, 36}} {
		ready := fmt.Sprintf("FUSE_DISPLAY_V2 READY devid=%s sms=%d swap=%t\n", tc.d, tc.sms, tc.d != Stock)
		result := "CMPUNLOCKER-FUSE: RESULT Ok(()) LCAP=00453d03\n"
		handoff := "CMPUNLOCKER: HANDOFF_READY Full\n"
		valid := "FUSE_DISPLAY_GPIO sense=00000000\n" + ready + result + handoff
		if err := tc.d.CheckLog([]byte(valid)); err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{
			"CMPUNLOCKER-FUSE: FULL=false\n" + valid,
			"CMPUNLOCKER-FUSE: SKIPPED ZERO control\n" + valid,
			valid + "CMPUNLOCKER: HANDOFF_READY Zero\n",
			result + handoff, ready + result, ready + handoff, ready + valid, valid + "CMPUNLOCKER: ABORT test\n", "FUSE_DISPLAY_SKIPPED expected=1f07\n" + valid,
			strings.Replace(valid, "Ok(())", "Err(GateRestore)", 1), strings.Replace(valid, "sms=3", "sms=2", 1), strings.Replace(valid, "devid=1F", "devid=2F", 1), strings.Replace(valid, "swap=", "swap=x", 1), strings.Replace(valid, "Full", "Zero", 1)} {
			if tc.d.CheckLog([]byte(bad)) == nil {
				t.Fatalf("accepted %q", bad)
			}
		}
	}
}

func TestHeadlessLogFreshness(t *testing.T) {
	boot := time.Unix(100000, 0)
	config := boot.Add(-time.Hour)
	recent := boot.Add(-10 * time.Second)
	if !RecentBoot(recent, config, boot) {
		t.Fatal("recent log rejected")
	}
	if RecentBoot(config, config, boot) || RecentBoot(recent, boot.Add(-time.Second), boot) || RecentBoot(boot.Add(time.Minute), config, boot) || RecentBoot(boot, boot, boot) {
		t.Fatal("stale or conflicting timestamps accepted")
	}
}
