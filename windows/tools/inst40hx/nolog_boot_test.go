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
		if !(efiSwitches{noLog: &disable}).onlyPolicies(sel, nil) || (efiSwitches{noLog: &disable}).onlyPolicies(sel, []byte{1}) ||
			(efiSwitches{noLog: &disable}).onlyPolicies(map[string]bool{"efi": true}, nil) {
			t.Fatal("incorrect logging-only selection")
		}
	}
	if (efiSwitches{noLog: nil}).onlyPolicies(sel, nil) {
		t.Fatal("unchanged setting counted as an edit")
	}
}

func TestSavedSwitches(t *testing.T) {
	for _, prev := range []*bool{nil, new(false), new(true)} {
		checked := prev != nil && *prev
		if switchChange(prev, checked) != nil {
			t.Fatalf("unchanged %v was written", prev)
		}
		change := switchChange(prev, !checked)
		if change == nil || *change == checked {
			t.Fatalf("explicit change lost for %v", prev)
		}
		for _, changes := range []efiSwitches{{audio: change}, {rebar: change}, {noLog: change, audio: change, rebar: change}} {
			if !changes.onlyPolicies(nil, nil) || changes.onlyPolicies(map[string]bool{"efi": true}, nil) {
				t.Fatal("bad policy isolation")
			}
		}
	}
	root := t.TempDir()
	dir := filepath.Join(root, "EFI", "40HX")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, policy := range [][3]string{{audioPolicyFile, audioPolicyEnabled, audioPolicyDisabled}, {rebarPolicyFile, rebarPolicyEnabled, rebarPolicyDisabled}} {
		for _, v := range []string{policy[1], policy[2], "invalid"} {
			if err := os.WriteFile(filepath.Join(dir, policy[0]), []byte(v), 0600); err != nil {
				t.Fatal(err)
			}
			saved := readSwitch(root, policy[0], policy[1], policy[2])
			if (saved == nil) != (v == "invalid") || saved != nil && *saved != (v == policy[1]) {
				t.Fatal("bad switch", v)
			}
		}
	}
}

func TestRebarUpgradeSources(t *testing.T) {
	const entry = "identifier {11111111-1111-1111-1111-111111111111}\ndescription 40HX Unlock\nloadoptions "
	for _, tc := range []struct {
		options    string
		file, want bool
	}{
		{"", true, true}, {"", false, false}, {rebarEnableLoadOptions, false, true},
		{"norebar", true, false}, {rebarEnableLoadOptions + " norebar", true, false},
	} {
		saved := rebarBootSetting("description Other\nloadoptions norebar\n\n"+entry+tc.options, &tc.file)
		if saved == nil || *saved != tc.want {
			t.Fatal(tc)
		}
	}
}
