package hxcore

import (
	"encoding/binary"
	"strings"
	"testing"
)

func TestPcieSpeedPolicy(t *testing.T) {
	buf := buildBusGetInfoV2Params()
	binary.LittleEndian.PutUint32(buf[8:], 16<<4|3)
	binary.LittleEndian.PutUint32(buf[16:], 4<<20|1<<16)
	for _, disabled := range []uint32{0, 1} {
		binary.LittleEndian.PutUint32(buf[24:], disabled<<24|2<<12)
		link, err := parseBusGetInfoV2Params(buf)
		if err != nil || link.CurSpeed != 1 || link.CurWidth != 4 || link.CapGen != 3 || link.GpuGen != 1 || link.SpeedChangesDisabled != (disabled != 0) {
			t.Fatalf("unexpected link %+v, err=%v", link, err)
		}
		if retryPcieSpeed(0x56, link) != (disabled == 0) {
			t.Fatalf("unexpected retry policy for %+v", link)
		}
		msg := pcieSpeedError("0000:02:00.0", 2, 0x56, link).Error()
		if !strings.Contains(msg, "status=0x56 (NV_ERR_NOT_SUPPORTED") || !strings.Contains(msg, "cap=Gen3 cur=Gen1 gpu=Gen1") {
			t.Fatal(msg)
		}
	}
}

func TestPcieTransientStatuses(t *testing.T) {
	for _, st := range []uint32{0x03, 0x55, 0x63} {
		if !retryPcieSpeed(st, RmLinkInfo{}) {
			t.Errorf("expected retry for %#x", st)
		}
	}
	for _, st := range []uint32{0, 0x0c, 0x53, 0x5e} {
		if retryPcieSpeed(st, RmLinkInfo{}) {
			t.Errorf("unexpected retry for %#x", st)
		}
	}
}

func TestLastGen3Unsupported(t *testing.T) {
	const bdf = "0000:02:00.0"
	const original = "FAILED: GPU 0000:02:00.0 SET_PCIE_SPEED(2) failed: status=0x56"
	current := "FAILED: " + pcieSpeedError(bdf, 3, 0x56, RmLinkInfo{CapGen: 3}).Error()
	for _, status := range []string{original, current} {
		if !LastGen3Unsupported("header\r\n"+status+"\r\n", bdf) || LastGen3Unsupported(status, "0001:02:00.0") {
			t.Fatalf("incorrect device match for %q", status)
		}
	}
	if LastGen3Unsupported(original+"0", bdf) || LastGen3Unsupported("", bdf) {
		t.Fatal("incorrect status match")
	}
}

func TestMissingGen3(t *testing.T) {
	for _, tc := range []struct {
		current, maximum, capGen uint32
		want                     bool
	}{
		{1, 2, 2, true}, // #45
		{1, 1, 1, true}, // #47
		{2, 2, 0, true},
		{1, 0, 2, true},
		{1, 3, 2, false},
		{1, 2, 3, false},
		{3, 2, 2, false},
		{0, 0, 0, false},
	} {
		link := RmLinkInfo{CurSpeed: tc.current, MaxSpeed: tc.maximum, CapGen: tc.capGen}
		if link.MissingGen3() != tc.want {
			t.Fatalf("unexpected Gen3 advice for %+v", link)
		}
	}
}
