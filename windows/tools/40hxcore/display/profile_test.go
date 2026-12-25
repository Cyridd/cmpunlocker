// SPDX-License-Identifier: MIT
package display

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
)

type memory struct {
	values map[string][]byte
	fail   string
	writes int
}

func testStore() *memory {
	return &memory{values: map[string][]byte{"EnableGpuFirmware": dword(1), "DevicesConnected": dword(256), "AdapterType": dword(9), "Other": dword(7)}}
}
func (m *memory) Read(name string) ([]byte, error) { return m.values[name], nil }
func (m *memory) Write(name string, data []byte) error {
	m.writes++
	if name == m.fail {
		m.fail = ""
		return errors.New("fixture write failure")
	}
	if data == nil {
		delete(m.values, name)
	} else {
		m.values[name] = data
	}
	return nil
}

func TestTargetAndImage(t *testing.T) {
	if !IsASUS("pci\\ven_10de&dev_1f0b&subsys_88041043&rev_a1\\instance") {
		t.Fatal("expected ASUS device")
	}
	for _, id := range []string{stockID, boardID + "0", "PCI\\VEN_10DE&DEV_1F07&SUBSYS_88041043", stockID + "&SUBSYS_88051043"} {
		if IsASUS(id) {
			t.Errorf("accepted %q", id)
		}
	}
	store := testStore()
	for _, image := range [][]byte{nil, make([]byte, V19Size), make([]byte, V19Size+1)} {
		if Enable(store, image, nil) == nil || store.writes != 0 {
			t.Fatal("invalid image changed configuration")
		}
	}
}

func TestApplyAndInterruptedRollback(t *testing.T) {
	store := testStore()
	image := []byte("synthetic image")
	err := apply(store, image, func(enabled bool) error {
		if !enabled || !bytes.Equal(store.values["vbios"], image) || store.values[Backup] == nil {
			t.Fatal("ESP policy must be written last")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]uint32{"EnableGpuFirmware": 0, "RmDisableGspLoad": 1, "EnableMsHybrid": 0, "RMI2cValidatedPortMask": 0x3ff, "RMDisableOptimalPowerForPadlinkPll": 1, "RMEnableIMP": 0} {
		if !bytes.Equal(store.values[key], dword(want)) {
			t.Error(key)
		}
	}
	if store.values["RmDisableGsp"] != nil || store.values["DevicesConnected"] != nil {
		t.Fatal("unsafe or forced display setting")
	}
	if apply(store, image, nil) == nil {
		t.Fatal("overwrote existing backup")
	}
	if Restore(store) == nil || store.values[Backup] == nil {
		t.Fatal("unrecognized image should be preserved")
	}
	// Simulate interruption after removing the software image, before restoring DWORDs.
	delete(store.values, "vbios")
	store.fail = "EnableGpuFirmware"
	if Restore(store) == nil || store.values[Backup] == nil {
		t.Fatal("lost recovery data after a failed write")
	}
	if err := Restore(store); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(store.values, testStore().values) {
		t.Fatal("prior values not restored")
	}
	if err := Restore(store); err != nil {
		t.Fatal(err)
	}
}

func TestRollbackOnFailures(t *testing.T) {
	for _, name := range []string{Backup, "EnableGpuFirmware", "vbios", "ESP"} {
		t.Run(name, func(t *testing.T) {
			store := testStore()
			store.fail = name
			policy := false
			err := apply(store, []byte("test"), func(enable bool) error {
				policy = enable
				if enable {
					return errors.New("ESP failure")
				}
				return nil
			})
			if err == nil || policy || !reflect.DeepEqual(store.values, testStore().values) {
				t.Fatal("incomplete rollback")
			}
		})
	}
}

func TestConflictsAndStaleBackup(t *testing.T) {
	for _, name := range []string{Backup, "vbios", "RmDisableGsp", "RmDisableDisplay", "EdidLock"} {
		store := testStore()
		store.values[name] = dword(1)
		if apply(store, []byte("test"), nil) == nil || store.writes != 0 {
			t.Fatalf("overwrote %s", name)
		}
	}
	store := testStore()
	store.values[Backup] = []byte("{}")
	if Restore(store) == nil || store.writes != 0 {
		t.Fatal("incomplete backup accepted")
	}
	store = testStore()
	if err := apply(store, []byte("test"), func(bool) error { return nil }); err != nil {
		t.Fatal(err)
	}
	delete(store.values, "vbios")
	store.values["AdapterType"] = dword(3)
	if Restore(store) == nil || !bytes.Equal(store.values["AdapterType"], dword(3)) || store.values[Backup] == nil {
		t.Fatal("clobbered later edits")
	}
}
