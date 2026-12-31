// SPDX-License-Identifier: MIT
package display

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"reflect"
	"testing"
)

// Even a read of a missing or non-DWORD GSP setting would make the display
// profile depend on an unrelated driver policy.
type vbiosOnlyStore struct {
	*memory
	t *testing.T
}

func (s vbiosOnlyStore) checkName(name string) {
	switch name {
	case Backup, "vbios", "RmDisableDisplay", "EdidLock":
	default:
		s.t.Fatalf("unexpected registry access to %s", name)
	}
}

func (s vbiosOnlyStore) Read(name string) ([]byte, error) {
	s.checkName(name)
	return s.memory.Read(name)
}

func (s vbiosOnlyStore) Write(name string, value []byte) error {
	if name != Backup && name != "vbios" {
		s.t.Fatalf("unexpected write to %s", name)
	}
	return s.memory.Write(name, value)
}

func TestVBIOSOnlyPolicy(t *testing.T) {
	for _, dev := range []Device{Stock, RTX2060S, RTX2070} {
		t.Run(string(dev), func(t *testing.T) {
			store := vbiosOnlyStore{testStore(), t}
			store.values["RmDisableGspLoad"] = dword(1)
			store.values["RmDisableGsp"] = dword(1)
			image := []byte("synthetic image")
			if err := dev.applyMode(store, image, RTX2070VBIOSOnly, func(enabled bool) error {
				if !enabled || !bytes.Equal(store.values["vbios"], image) || store.values[Backup] == nil {
					t.Fatal("policy must be applied last")
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			record, err := readBackup(store)
			if err != nil || record == nil || record.device != dev || record.mode != RTX2070VBIOSOnly || len(record.previous) != 0 {
				t.Fatalf("unexpected backup %v, err=%v", record, err)
			}
			if err := dev.CheckRegistry(store); err == nil {
				t.Fatal("accepted synthetic image")
			}
			delete(store.values, "vbios") // interrupted restore
			store.values["EnableGpuFirmware"] = dword(0)
			if err := dev.Restore(store); err != nil || store.values[Backup] != nil {
				t.Fatal("restore failed", err)
			}
			original := maps.Clone(store.values)
			failure := errors.New("failed ESP write")
			err = dev.applyMode(store, image, RTX2070VBIOSOnly, func(enabled bool) error {
				if enabled {
					return failure
				}
				return nil
			})
			if !errors.Is(err, failure) || !reflect.DeepEqual(store.values, original) {
				t.Fatal("failed to roll back", err)
			}
		})
	}
}

func TestVBIOSOnlyWithRetailROM(t *testing.T) {
	path := os.Getenv("CMP40HX_TEST_RTX2070_ROM")
	if path == "" {
		t.Skip("set CMP40HX_TEST_RTX2070_ROM to a local retail RTX 2070 ROM")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	image, err := PrepareRTX2070(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, dev := range []Device{Stock, RTX2060S, RTX2070} {
		store := vbiosOnlyStore{testStore(), t}
		delete(store.values, "EnableGpuFirmware")
		if err := dev.Install(store, image, RTX2070VBIOSOnly, func(bool) error { return nil }); err != nil {
			t.Fatal(err)
		}
		store.values["EnableGpuFirmware"] = dword(0)
		if got, err := dev.RegistryMode(store); err != nil || got != RTX2070VBIOSOnly {
			t.Fatalf("registry mode %d, err=%v", got, err)
		}
		if err := dev.Restore(store); err != nil || store.values[Backup] != nil || store.values["vbios"] != nil {
			t.Fatal("restore failed", err)
		}
	}
}

func TestRTX2070BackupRequiresExactPolicy(t *testing.T) {
	for _, fields := range []map[string][]byte{
		{"$profile": []byte("rtx2070")},
		{"$profile": []byte("rtx2070-vbios-only"), "$gsp": dword(1)},
		{"$profile": []byte("rtx2070-vbios-only"), "EnableGpuFirmware": nil},
	} {
		fields["$vbios"] = []byte(rtx2070SHA256)
		data, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		store := testStore()
		store.values[Backup] = data
		if err := Stock.Restore(store); err == nil || store.writes != 0 {
			t.Fatal("accepted an incomplete or conflicting backup")
		}
	}
}
