package hxcore

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

func TestLegacyPCIeRegistryCleanup(t *testing.T) {
	path := fmt.Sprintf("Software\\CMP40HX-PCIe-Test-%d", time.Now().UnixNano())
	k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	defer registry.DeleteKey(registry.CURRENT_USER, path)
	defer k.Close()
	cleanup := func() {
		t.Helper()
		if err := disablePcieGen3RegistryAt(registry.CURRENT_USER, path); err != nil {
			t.Fatal(err)
		}
	}
	cleanup()
	for _, v := range []uint32{0, 1, 7, 0x105, 5} {
		if err := k.SetDWordValue(GpuPcieLinkSpeed, v); err != nil {
			t.Fatal(err)
		}
		cleanup()
		got, kind, err := k.GetIntegerValue(GpuPcieLinkSpeed)
		if v == 5 {
			if !errors.Is(err, registry.ErrNotExist) {
				t.Fatal("legacy DWORD still present", err)
			}
		} else if err != nil || kind != registry.DWORD || got != uint64(v) {
			t.Fatal("custom DWORD changed", v, got, kind, err)
		}
	}
	if err := k.SetQWordValue(GpuPcieLinkSpeed, 5); err != nil {
		t.Fatal(err)
	}
	cleanup()
	if got, kind, err := k.GetIntegerValue(GpuPcieLinkSpeed); err != nil || kind != registry.QWORD || got != 5 {
		t.Fatal("custom QWORD changed", got, kind, err)
	}
	if err := k.SetStringValue(GpuPcieLinkSpeed, "5"); err != nil {
		t.Fatal(err)
	}
	cleanup()
	if got, _, err := k.GetStringValue(GpuPcieLinkSpeed); err != nil || got != "5" {
		t.Fatal("custom string changed", got, err)
	}
}
