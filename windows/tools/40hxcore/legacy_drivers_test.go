package hxcore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLegacyCleanupLeavesSharedDrivers(t *testing.T) {
	for _, driver := range legacyDrivers {
		if !strings.HasPrefix(driver, "40hx_") {
			t.Fatalf("unexpected driver service %q", driver)
		}
	}
	root := t.TempDir()
	t.Setenv("SystemRoot", root)
	dir := filepath.Join(root, "System32", "drivers")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"40hx_bridge.sys", "ThrottleStop.sys", "WinRing0x64.sys", "..\\WinRing0x64.dll"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	UninstallDriverFiles()
	if _, err := os.Stat(filepath.Join(dir, "40hx_bridge.sys")); !os.IsNotExist(err) {
		t.Fatal("legacy driver still present")
	}
	for _, name := range []string{"ThrottleStop.sys", "WinRing0x64.sys", "..\\WinRing0x64.dll"} {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != name {
			t.Errorf("shared file %s changed", name)
		}
	}
}
