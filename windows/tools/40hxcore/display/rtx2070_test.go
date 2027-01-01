// SPDX-License-Identifier: MIT
package display

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRTX2070MinimalProfileAndRollback(t *testing.T) {
	romPath := filepath.Join("..", "..", "..", "..", "artifacts", "DUAL-RTX2070-O8G-EVO-V2-D2IS.rom")
	raw, err := os.ReadFile(romPath)
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("local retail RTX 2070 ROM fixture not present")
		}
		t.Fatal(err)
	}
	opt, err := PrepareRTX2070(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(opt) != RTX2070Size || !ValidRTX2070Image(opt) {
		t.Fatalf("unexpected Option ROM size=%d valid=%v", len(opt), ValidRTX2070Image(opt))
	}
	original := raw[0x28600 : 0x28600+RTX2070Size]
	if rtx2070ImageDigest(original) != rtx2070SHA256 || ValidRTX2070Image(original) {
		t.Fatal("retail input changed or passed as the prepared image")
	}
	fromOption, err := PrepareRTX2070(original)
	if err != nil || !bytes.Equal(fromOption, opt) {
		t.Fatal("full and extracted inputs differ", err)
	}
	expected := bytes.Clone(original)
	expected[0x53dd], expected[0x53df], expected[0x53e0] = 0x10, 0x02, 0
	expected[0x55ac], expected[0x6128], expected[0xf3ff] = 0x61, 0, 0xfc
	if !bytes.Equal(opt, expected) {
		t.Fatal("unexpected changes outside J5, J1 level selection and ROM[0] checksum")
	}
	t.Run("retail backup", func(t *testing.T) {
		store := testStore()
		backup, err := json.Marshal(map[string][]byte{
			"$profile": []byte("rtx2070-vbios-only"),
			"$vbios":   []byte(rtx2070SHA256),
		})
		if err != nil {
			t.Fatal(err)
		}
		store.values[Backup] = backup
		store.values["vbios"] = opt
		if Stock.CheckRegistry(store) == nil || Stock.Restore(store) == nil || store.writes != 0 {
			t.Fatal("old backup accepted the new override")
		}
		store.values["vbios"] = original
		if err := Stock.CheckRegistry(store); err != nil {
			t.Fatal(err)
		}
		if err := Stock.Restore(store); err != nil || store.values[Backup] != nil || store.values["vbios"] != nil {
			t.Fatal("failed to restore the previous retail profile", err)
		}
	})
	opt2, err := PrepareRTX2070(opt)
	if err != nil || !bytes.Equal(opt, opt2) {
		t.Fatalf("PrepareRTX2070 on already-extracted Option ROM failed: %v", err)
	}

	for _, tc := range []struct {
		name   string
		device Device
		mode   Mode
		gsp    uint32
		noGsp  bool
	}{
		{"1F07_GSP_ON", RTX2070, RTX2070GSP, 1, false},
		{"1F06_GSP_ON", RTX2060S, RTX2070GSP, 1, false},
		{"1F0B_GSP_ON", Stock, RTX2070GSP, 1, false},
		{"1F07_GSP_OFF", RTX2070, RTX2070Minimal, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := testStore()
			orig := make(map[string][]byte, len(store.values))
			for k, v := range store.values {
				orig[k] = bytes.Clone(v)
			}
			policySet := false
			err := tc.device.Install(store, opt, tc.mode, func(enabled bool) error {
				policySet = enabled
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if !policySet {
				t.Fatal("ESP policy was not enabled")
			}
			if !bytes.Equal(store.values["EnableGpuFirmware"], dword(tc.gsp)) {
				t.Fatalf("EnableGpuFirmware mismatch: got %x", store.values["EnableGpuFirmware"])
			}
			if tc.noGsp {
				if !bytes.Equal(store.values["RmDisableGspLoad"], dword(1)) {
					t.Fatal("expected RmDisableGspLoad=1")
				}
			} else if store.values["RmDisableGspLoad"] != nil {
				t.Fatal("expected RmDisableGspLoad removed in GSP-ON mode")
			}
			// Minimal profile must not touch AdapterType, DevicesConnected, or HDCP/IMP dwords.
			if !bytes.Equal(store.values["AdapterType"], dword(9)) {
				t.Fatal("minimal RTX 2070 profile modified AdapterType")
			}
			if !bytes.Equal(store.values["DevicesConnected"], dword(256)) {
				t.Fatal("minimal RTX 2070 profile modified DevicesConnected")
			}
			if store.values["RMEnableIMP"] != nil || store.values["RMDisableDispClkDisablement"] != nil {
				t.Fatal("minimal RTX 2070 profile wrote legacy display dwords")
			}
			gotMode, err := tc.device.RegistryMode(store)
			if err != nil || gotMode != tc.mode {
				t.Fatalf("RegistryMode: got (%v, %v), want %v", gotMode, err, tc.mode)
			}
			store.values["vbios"] = original
			before := store.writes
			if tc.device.CheckRegistry(store) == nil || tc.device.Restore(store) == nil || store.writes != before {
				t.Fatal("new backup accepted the previous retail image")
			}
			store.values["vbios"] = opt
			if err := tc.device.Restore(store); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(store.values, orig) {
				t.Fatalf("restore mismatch: got %v, want %v", store.values, orig)
			}
		})
	}
}
