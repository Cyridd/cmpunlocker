// SPDX-License-Identifier: MIT
package display

import (
	"bytes"
	"errors"
	"maps"
	"reflect"
	"testing"
)

func TestDPPlusImagePairs(t *testing.T) {
	pairs := map[string]string{
		v19SHA256:        "8664544fdca8c0f7212a1a8a8cbef1bbb3e93b5a46b99ae410ea3ca595e6e4d9",
		v19Issue51SHA256: "468425115652b02dbedd3ffeee053b74351da4e2fd4f9ec3e709f058946e2ad7",
	}
	for base, plus := range pairs {
		if got, ok := baseV19(plus); got != base || !ok || knownV19(plus) {
			t.Fatal("DP++ must map to exactly one base V19", got)
		}
		record := displayBackup{digest: base}
		if !record.matchesImage(base) || !record.matchesImage(plus) {
			t.Fatal("backup rejected its own V19 or DP++ image")
		}
		for other, otherPlus := range pairs {
			if other != base && (record.matchesImage(other) || record.matchesImage(otherPlus)) {
				t.Fatal("accepted an image from the other ROM family")
			}
		}
		if record.matchesImage("") || record.matchesImage(plus[:63]) {
			t.Fatal("accepted an invalid digest")
		}
	}
}

func TestDPPlusRegistryLifecycle(t *testing.T) {
	// Use fixture digests in this test only. No ROM data ships with the tests.
	original := dpPlusByV19
	t.Cleanup(func() { dpPlusByV19 = original })
	first, second := make([]byte, V19Size), make([]byte, V19Size)
	first[0], second[0] = 1, 2
	dpPlusByV19 = map[string]string{v19SHA256: imageDigest(first), v19Issue51SHA256: imageDigest(second)}
	for _, tc := range []struct {
		dev  Device
		mode Mode
	}{
		{Stock, DPPlus}, {RTX2060S, DPPlus}, {RTX2070, DPPlus},
		{RTX2060S, DPPlusGSP}, {RTX2070, DPPlusGSP},
	} {
		dev, want := tc.dev, tc.mode
		for _, image := range [][]byte{first, second} {
			m := testStore()
			opposite := DPPlusGSP
			if want == DPPlusGSP {
				opposite = DPPlus
				delete(m.values, "EnableGpuFirmware")
				m.values["RmDisableGspLoad"] = dword(1)
			}
			initial := maps.Clone(m.values)
			if err := dev.Install(m, image, want, func(enabled bool) error {
				if !enabled || !bytes.Equal(m.values["vbios"], image) {
					t.Fatal("unexpected policy commit")
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			before := m.writes
			if mode, err := dev.RegistryMode(m); err != nil || mode != want || !mode.IsDPPlus() || mode.GSPEnabled() != (want == DPPlusGSP) {
				t.Fatal(tc, mode, err)
			}
			if want == DPPlusGSP && (!bytes.Equal(m.values["EnableGpuFirmware"], dword(1)) || m.values["RmDisableGspLoad"] != nil) {
				t.Fatal("GSP was not requested")
			}
			if want == DPPlus && (!bytes.Equal(m.values["EnableGpuFirmware"], dword(0)) || !bytes.Equal(m.values["RmDisableGspLoad"], dword(1))) {
				t.Fatal("default DP++ policy did not disable GSP")
			}
			if err := dev.SwitchDPPlus(m, image, opposite); !errors.Is(err, ErrRestoreRequired) || m.writes != before {
				t.Fatal("changed the GSP policy without restoring first", err)
			}
			if err := dev.SwitchDPPlus(m, image, want); err != nil || m.writes != before {
				t.Fatal("already active profile changed", err)
			}
			installed := m.values["EnableGpuFirmware"]
			m.values["EnableGpuFirmware"] = dword(9)
			if dev.CheckRegistry(m) == nil || dev.SwitchDPPlus(m, image, want) == nil || m.writes != before {
				t.Fatal("ignored an independent GSP change")
			}
			m.values["EnableGpuFirmware"] = installed
			other := first
			if bytes.Equal(image, first) {
				other = second
			}
			if err := dev.SwitchDPPlus(m, other, want); !errors.Is(err, ErrROMMismatch) || m.writes != before {
				t.Fatal("switched ROM family", err)
			}
			m.values["vbios"] = other
			if dev.CheckRegistry(m) == nil || dev.Restore(m) == nil || m.writes != before {
				t.Fatal("accepted an incompatible image")
			}
			m.values["vbios"] = image
			m.fail = "EnableGpuFirmware"
			if dev.Restore(m) == nil || m.values[Backup] == nil || m.values["vbios"] != nil {
				t.Fatal("lost backup during interrupted restore")
			}
			if err := dev.Restore(m); err != nil || !reflect.DeepEqual(m.values, initial) {
				t.Fatal("restore did not recover previous settings", err)
			}
		}
	}
	m := testStore()
	if Stock.Install(m, first, DPPlusGSP, nil) == nil || RTX2070.Install(m, first, V19GSP, nil) == nil ||
		Device("FFFF").Install(m, first, DPPlus, nil) == nil || RTX2060S.Install(m, first, Mode(7), nil) == nil ||
		Stock.Enable(m, first, nil) == nil || m.writes != 0 {
		t.Fatal("accepted DP++ without a compatible explicit selection")
	}
}

func TestDPPlusEditsAndGuards(t *testing.T) {
	base := make([]byte, V19Size)
	for _, edit := range dpPlusEdits {
		copy(base[edit.offset:], edit.before)
	}
	for _, b := range base[:0xf3ff] {
		base[0xf3ff] -= b
	}
	for _, offset := range []int{0x53ef, 0x5929, 0x594a, 0x5968, 0x5975, 0x5989, 0x5996, 0x59b7, 0xf400, 0x20400, 0x2ba00, 0x4e200} {
		bad := bytes.Clone(base)
		bad[offset] ^= 1
		if applyEdits(bad, dpPlusEdits[:], true) == nil {
			t.Fatalf("accepted corruption at %#x", offset)
		}
	}
	image := bytes.Clone(base)
	if err := applyEdits(image, dpPlusEdits[:], true); err != nil {
		t.Fatal(err)
	}
	changed := 0
	var sum byte
	for i, b := range image {
		sum += b
		if b != base[i] {
			changed++
		}
	}
	if changed != 24 || sum != 0 || string(image[0x53ef:0x53f7]) != "\x62\x0f\x00\x02\x20\x00\x62\x04" ||
		!bytes.Equal(image[0xf400:], base[0xf400:]) {
		t.Fatal("unexpected DP++ edit or checksum")
	}
	for _, bad := range [][]byte{nil, base, image, image[1:], make([]byte, FullDumpSize)} {
		if _, err := PrepareDPPlus(bad); err == nil {
			t.Fatal("accepted unrecognized input")
		}
		m := testStore()
		if Stock.Install(m, bad, DPPlus, nil) == nil || Stock.SwitchDPPlus(m, bad, DPPlus) == nil || m.writes != 0 {
			t.Fatal("unverified image reached the registry")
		}
	}
}
