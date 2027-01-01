// SPDX-License-Identifier: MIT
package main

import (
	"os"
	"path/filepath"
	"testing"

	hxcore "40hxcore"
)

func TestNoLogPolicy(t *testing.T) {
	image, err := embedded.ReadFile("embed/" + efiFile)
	if err != nil || !noLogPolicySupported(image) || noLogPolicySupported([]byte("NOLOG.CFG")) {
		t.Fatal("invalid NOLOG.CFG support", err)
	}
	root := t.TempDir()
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	primary := filepath.Join(root+efiDir, efiFile)
	fallback := filepath.Join(root+efiStdDir, efiStdF)
	audio := filepath.Join(root+efiDir, audioPolicyFile)
	write(primary, image)
	write(fallback, image)
	write(audio, []byte(audioPolicyEnabled))
	check := func(disabled bool) {
		t.Helper()
		if got, err := hxcore.ReadNoLogPolicy(root); err != nil || got != disabled {
			t.Fatalf("NOLOG.CFG disabled = %t, %v, want %t", got, err, disabled)
		}
		if data, err := os.ReadFile(audio); err != nil || string(data) != audioPolicyEnabled {
			t.Fatal("AUDIO.CFG changed", err)
		}
	}
	check(false)
	old := []byte("old FULL image")
	if err := checkNoLogImage(old, root, nil); err != nil {
		t.Fatal("unexpected opt-out on a clean ESP", err)
	}
	for _, disable := range []bool{true, false} {
		if err := checkNoLogImage(old, root, &disable); (err != nil) != disable {
			t.Fatalf("old EFI, requested opt-out %t: %v", disable, err)
		}
		if err := setNoLogPolicy(root, disable); err != nil {
			t.Fatal(err)
		}
		check(disable)
		if err := checkNoLogImage(old, root, nil); (err != nil) != disable {
			t.Fatalf("old EFI, saved opt-out %t: %v", disable, err)
		}
	}
	for _, path := range []string{primary, fallback} {
		write(path, []byte("stale"))
		if err := setNoLogPolicy(root, true); err == nil {
			t.Fatalf("accepted stale image %s", path)
		}
		check(false)
		write(path, image)
	}
}

func TestOnlyLogChange(t *testing.T) {
	sel := map[string]bool{"efi": false, "devid": false}
	for _, disable := range []bool{true, false} {
		if !onlyLogChange(sel, nil, &disable) || onlyLogChange(sel, []byte{1}, &disable) ||
			onlyLogChange(map[string]bool{"efi": true}, nil, &disable) {
			t.Fatal("incorrect logging-only selection")
		}
	}
	if onlyLogChange(sel, nil, nil) {
		t.Fatal("unchanged setting counted as an edit")
	}
}
