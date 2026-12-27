package hxcore

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"40hxcore/display"
	"golang.org/x/sys/windows/registry"
)

func TestPCIeCleanupKeepsDisplayAndPauses(t *testing.T) {
	path := fmt.Sprintf("Software\\CMP40HX-PCIe-Test-%d", time.Now().UnixNano())
	key, exists, err := registry.CreateKey(registry.CURRENT_USER, path, registry.ALL_ACCESS)
	if err != nil || exists {
		t.Fatal(exists, err)
	}
	defer registry.DeleteKey(registry.CURRENT_USER, path)
	defer key.Close()
	first, second := slotGuard{key, "0000:02:00.0"}, slotGuard{key, "0001:02:00.0"}
	if err := first.save("status=0x40"); err != nil {
		t.Fatal(err)
	}
	if err := second.save("status=0x10"); err != nil {
		t.Fatal(err)
	}
	store := displayStore{key}
	original := map[string][]byte{display.Backup: []byte("saved"), "vbios": []byte("image"), "EnableGpuFirmware": {1, 0, 0, 0}, "RmDisableGspLoad": {0, 0, 0, 0}}
	for name, data := range original {
		if err := store.Write(name, data); err != nil {
			t.Fatal(err)
		}
	}
	for _, value := range []uint32{5, 1, 7} {
		if err := key.SetDWordValue(GpuPcieLinkSpeed, value); err != nil {
			t.Fatal(err)
		}
		if err := disablePcieGen3RegistryAt(registry.CURRENT_USER, path); err != nil {
			t.Fatal(err)
		}
		got, _, err := key.GetIntegerValue(GpuPcieLinkSpeed)
		if value == 5 && !errors.Is(err, registry.ErrNotExist) || value != 5 && (err != nil || uint32(got) != value) {
			t.Fatal(value, got, err)
		}
		for name, data := range original {
			if got, err := store.Read(name); err != nil || !bytes.Equal(got, data) {
				t.Fatal(name, got, err)
			}
		}
	}
	if reason, err := first.read(); err != nil || !strings.Contains(reason, "0x40") {
		t.Fatal(reason, err)
	}
	if err := first.save(""); err != nil {
		t.Fatal(err)
	}
	if reason, err := first.read(); err != nil || reason != "" {
		t.Fatal(reason, err)
	}
	if reason, err := second.read(); err != nil || !strings.Contains(reason, "0x10") {
		t.Fatal(reason, err)
	}
}
