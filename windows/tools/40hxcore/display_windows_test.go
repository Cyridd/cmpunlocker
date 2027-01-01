// SPDX-License-Identifier: MIT
package hxcore

import (
	"bytes"
	"errors"
	"fmt"
	"testing"
	"time"

	"40hxcore/display"
	"golang.org/x/sys/windows/registry"
)

func TestDisplayStoreTypesAndDeletion(t *testing.T) {
	// Keep the Windows adapter test in an isolated HKCU fixture.
	path := fmt.Sprintf("Software\\CMP40HX-Display-Test-%d", time.Now().UnixNano())
	key, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	defer registry.DeleteKey(registry.CURRENT_USER, path)
	defer key.Close()
	store := displayStore{key}
	for name, want := range map[string][]byte{
		"vbios":             make([]byte, display.V19Size),
		display.Backup:      []byte("test record"),
		"EnableGpuFirmware": {1, 0, 0, 0},
	} {
		if err := store.Write(name, want); err != nil {
			t.Fatal(err)
		}
		if got, err := store.Read(name); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s readback: %v", name, err)
		}
		if err := store.Write(name, nil); err != nil {
			t.Fatal(err)
		}
		if got, err := store.Read(name); err != nil || got != nil {
			t.Fatal("deleted value still present", name, err)
		}
	}
	if err := key.SetStringValue("EnableGpuFirmware", "invalid"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Read("EnableGpuFirmware"); !errors.Is(err, registry.ErrUnexpectedType) {
		t.Fatal("unexpected type accepted", err)
	}
}

func TestDisplayOnlyAcceptsNewestManagedLog(t *testing.T) {
	root := t.TempDir()
	putLogFile(t, root, "EFI/40HX/40HXUNLK.EFI", "fixture")
	body := "CMPUNLOCKER_LOG_V3 generation=0000001 control=full\nFUSE_DISPLAY_V2 READY devid=1F07 sms=36 swap=true\nCMPUNLOCKER-FUSE: RESULT Ok(()) LCAP=00453d03\nCMPUNLOCKER: HANDOFF_READY Full\n"
	putLogFile(t, root, "EFI/40HX/LOGS/L0000001.LOG", logFixture(body, "CMPUNLOCKER", "S"))
	log, err := readEfiLogMode(root, inspectDisplayLog)
	if err != nil || log.modified.IsZero() {
		t.Fatal(err)
	}
	verified, ok := log.verifiedBody()
	if !ok || display.RTX2070.CheckLog(verified) != nil {
		t.Fatal("valid display log refused")
	}
	putLogFile(t, root, "EFI/40HX/LOGS/L0000002.LOG", "incomplete")
	if _, err := readEfiLogMode(root, inspectDisplayLog); err == nil {
		t.Fatal("fell back to previous boot")
	}
}

func TestRTBootEvidence(t *testing.T) {
	const enabled = "FUSE_SHADOWS g3=0 ttu=1 ss_or=0\n"
	const ok = "CMPUNLOCKER-FUSE: RESULT Ok(()) LCAP=00453d03\n"
	const ready = "CMPUNLOCKER: HANDOFF_READY Full\n"
	if !rtBootEvidence(enabled + ok + ready) {
		t.Fatal("missing TTU readback")
	}
	for _, body := range []string{enabled, enabled + ok, ok + ready, enabled + enabled + ok + ready, "FUSE_SHADOWS ttu=10\n" + ok + ready, enabled + "CMPUNLOCKER-FUSE: RESULT Err(test)\n" + ready} {
		if rtBootEvidence(body) {
			t.Fatal("accepted ambiguous or incomplete TTU record", body)
		}
	}
}
