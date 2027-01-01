// SPDX-License-Identifier: MIT
package display

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestKnownV19Digests(t *testing.T) {
	for _, digest := range []string{v19SHA256, v19Issue51SHA256} {
		if !knownV19(digest) || knownV19(digest[:63]) || knownV19(digest+"0") {
			t.Fatal("expected exact V19 digest match")
		}
	}
	if knownV19("") || knownV19(strings.Repeat("0", 64)) {
		t.Fatal("accepted unknown V19 digest")
	}
}

func TestBackupImageIdentity(t *testing.T) {
	m := testStore()
	if err := RTX2070.apply(m, []byte("fixture"), func(bool) error { return nil }); err != nil {
		t.Fatal(err)
	}
	legacy, err := readBackup(m)
	if err != nil || legacy.digest != v19SHA256 {
		t.Fatal("legacy backup must refer to the reference image", err)
	}
	var fields map[string][]byte
	if err := json.Unmarshal(m.values[Backup], &fields); err != nil {
		t.Fatal(err)
	}
	setDigest := func(digest string) {
		fields["$vbios"] = []byte(digest)
		data, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		m.values[Backup] = data
	}
	before := m.writes
	setDigest(v19Issue51SHA256)
	record, err := readBackup(m)
	if err != nil || record.digest != v19Issue51SHA256 || record.device != RTX2070 || len(record.previous) != len(V19.registrySettings()) {
		t.Fatal("wrong image or device identity", err)
	}
	if RTX2070.CheckRegistry(m) == nil || RTX2070.Restore(m) == nil || m.writes != before {
		t.Fatal("accepted or replaced a changed image")
	}
	delete(m.values, "vbios")
	setDigest(strings.Repeat("0", 64))
	if RTX2070.Restore(m) == nil || m.writes != before {
		t.Fatal("trusted unknown backup digest")
	}
	setDigest(v19Issue51SHA256)
	if err := RTX2070.Restore(m); err != nil || m.values[Backup] != nil {
		t.Fatal("failed to resume interrupted rollback", err)
	}
}
