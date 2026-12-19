package hxcore

import (
	"encoding/binary"
	"testing"
)

func TestRmEscapePacketLayouts(t *testing.T) {
	rootParams := make([]byte, 4)
	allocPkt := buildRmAllocInlinePacket(0, 0, 0, nv01RootClient, rootParams)
	if len(allocPkt) != 0x4C {
		t.Fatalf("RM_ALLOC_INLINE(NV01_ROOT_CLIENT, 4B) len = %#x, want 0x4c", len(allocPkt))
	}
	binary.LittleEndian.PutUint32(allocPkt[0x2C:0x30], 1)
	binary.LittleEndian.PutUint32(allocPkt[0x38:0x3C], 0xC1D00001)
	binary.LittleEndian.PutUint32(allocPkt[0x48:0x4C], 0xC1D00001)
	out := make([]byte, 4)
	hNew, st, escRes, err := parseRmAllocInlinePacket(allocPkt, out)
	if err != nil || escRes != 1 || st != 0 || hNew != 0xC1D00001 {
		t.Fatalf("parseRmAllocInlinePacket got hNew=%#x st=%#x esc=%d err=%v", hNew, st, escRes, err)
	}
	if binary.LittleEndian.Uint32(out) != 0xC1D00001 {
		t.Fatalf("inline root handle = %#x, want 0xc1d00001", binary.LittleEndian.Uint32(out))
	}

	speedParams := buildSetPcieSpeedParams(3)
	ctrlPkt := buildRmControlInlinePacket(0xC1D00001, 0x20000001, nv2080CtrlBusSetPcieSpeed, speedParams)
	if len(ctrlPkt) != 0x48 {
		t.Fatalf("RM_CONTROL_INLINE(SET_PCIE_SPEED) len = %#x, want 0x48", len(ctrlPkt))
	}
	if got := binary.LittleEndian.Uint32(ctrlPkt[0x38:0x3C]); got != nv2080CtrlBusSetPcieSpeed {
		t.Fatalf("cmd = %#x, want %#x", got, nv2080CtrlBusSetPcieSpeed)
	}

	freePkt := buildRmFreePacket(0xC1D00001, 0x10000001, 0x20000001)
	if len(freePkt) != 0x40 {
		t.Fatalf("RM_FREE len = %#x, want 0x40", len(freePkt))
	}
}

func TestBusGetInfoV2AndBarInfoParsing(t *testing.T) {
	buf := buildBusGetInfoV2Params()
	if len(buf) != 420 {
		t.Fatalf("BUS_GET_INFO_V2 size = %d, want 420", len(buf))
	}
	binary.LittleEndian.PutUint32(buf[8:12], (16<<4)|3)
	binary.LittleEndian.PutUint32(buf[16:20], (16<<20)|(3<<16))
	binary.LittleEndian.PutUint32(buf[24:28], (2<<20)|(2<<16)|(2<<12))
	info, err := parseBusGetInfoV2Params(buf)
	if err != nil {
		t.Fatal(err)
	}
	if info.MaxSpeed != 3 || info.MaxWidth != 16 || info.CurSpeed != 3 || info.CurWidth != 16 {
		t.Fatalf("unexpected RmLinkInfo: %+v", info)
	}

	barBuf := buildBusGetPciBarInfoParams()
	if len(barBuf) != 200 {
		t.Fatalf("BUS_GET_PCI_BAR_INFO size = %d, want 200", len(barBuf))
	}
	binary.LittleEndian.PutUint32(barBuf[0:4], 3)
	// BAR1 entry starts at offset 32: +4 barSize (MiB), +8 barSizeBytes (8 GiB).
	binary.LittleEndian.PutUint32(barBuf[36:40], 8192)
	binary.LittleEndian.PutUint64(barBuf[40:48], 8192<<20)
	bar1, ok := parseBusGetPciBarInfoBar1MiB(barBuf)
	if !ok || bar1 != 8192 {
		t.Fatalf("parseBusGetPciBarInfoBar1MiB got %d, %v; want 8192, true", bar1, ok)
	}

	if PcieLinkStatusString(3, 3) != "gen3_reached" ||
		PcieLinkStatusString(2, 3) != "gen2_reached" ||
		PcieLinkStatusString(1, 3) != "gen1_gen3_capable" ||
		PcieLinkStatusString(1, 1) != "gen1" {
		t.Fatal("unexpected PcieLinkStatusString mapping")
	}
}
