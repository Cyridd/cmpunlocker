// SPDX-License-Identifier: MIT
package display

import (
	"bytes"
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
			if err := tc.device.Restore(store); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(store.values, orig) {
				t.Fatalf("restore mismatch: got %v, want %v", store.values, orig)
			}
		})
	}
}
