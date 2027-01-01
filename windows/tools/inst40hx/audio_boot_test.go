package main

import (
	"os"
	"path/filepath"
	"testing"

	"40hxcore/display"
)

func TestAudioPolicySupport(t *testing.T) {
	image, err := embedded.ReadFile("embed/" + efiFile)
	if err != nil || !audioPolicySupported(image) || audioPolicySupported([]byte("AUDIO.CFG")) {
		t.Fatal("invalid audio policy support", err)
	}
}

func TestAudioWithActiveDisplay(t *testing.T) {
	image, err := embedded.ReadFile("embed/" + efiFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, device := range []display.Device{display.Stock, display.RTX2060S, display.RTX2070} {
		t.Run(string(device), func(t *testing.T) {
			root := t.TempDir()
			dir := root + efiDir
			fallback := filepath.Join(root+efiStdDir, efiStdF)
			write := func(path string, data []byte) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			write(filepath.Join(dir, efiFile), image)
			write(fallback, image)
			write(filepath.Join(dir, display.Policy), []byte(device.Policy()))
			devid := devidPolicyDisabled
			if device != display.Stock {
				devid = devidPolicyEnabled
			}
			write(filepath.Join(dir, devidPolicyFile), []byte(devid))
			check := func(want string) {
				t.Helper()
				if err := checkTargetPolicies(dir, device, true); err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(filepath.Join(dir, audioPolicyFile))
				if err != nil || string(data) != want {
					t.Fatalf("AUDIO.CFG = %q, %v, want %q", data, err, want)
				}
			}
			if err := setAudioPolicy(root, true); err != nil {
				t.Fatal(err)
			}
			check(audioPolicyEnabled)
			write(fallback, []byte("stale"))
			if err := setAudioPolicy(root, false); err != nil {
				t.Fatal(err)
			}
			check(audioPolicyDisabled)
			if err := setAudioPolicy(root, true); err == nil {
				t.Fatal("enabled audio with mismatched EFI copies")
			}
			check(audioPolicyDisabled)
		})
	}
}
