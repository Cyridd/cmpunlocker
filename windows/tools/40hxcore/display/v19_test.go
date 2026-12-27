// SPDX-License-Identifier: MIT
package display

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"strings"
	"testing"
)

func TestV19InputAndSegmentGuards(t *testing.T) {
	full := make([]byte, FullDumpSize)
	for _, bad := range [][]byte{nil, full, full[:V19Size], full[:FullDumpSize-1], make([]byte, FullDumpSize+1)} {
		if _, err := PrepareV19(bad); err == nil {
			t.Fatal("accepted unknown image")
		}
	}
	full[0xa1600] = 1
	if _, err := PrepareV19(full); err == nil || !strings.Contains(err.Error(), "differ") {
		t.Fatal(err)
	}
	stock := make([]byte, V19Size)
	copy(stock, "\x55\xaa")
	stock[0x18] = 0x40
	copy(stock[0x40:], "PCIR\xde\x10\x0b\x1f")
	for _, e := range v19Edits {
		copy(stock[e.offset:], e.before)
	}
	for _, offset := range []int{0, 0x44, 0x5231, 0x6834, 0xf401, 0x4e201} {
		invalid := bytes.Clone(stock)
		invalid[offset] ^= 1
		if editV19(invalid) == nil {
			t.Fatalf("accepted corruption at %#x", offset)
		}
	}
	if err := editV19(stock); err != nil {
		t.Fatal(err)
	}
	for _, seg := range v19Segments {
		var sum byte
		for _, b := range stock[seg.start:seg.end] {
			sum += b
		}
		if sum != 0 {
			t.Fatal(seg)
		}
	}
	if ValidImage(stock) {
		t.Fatal("synthetic image passed the digest check")
	}
}

func TestGSPProfileRecovery(t *testing.T) {
	for _, dev := range []Device{Stock, RTX2060S, RTX2070} {
		for _, fail := range []string{"", "EnableGpuFirmware", "RmDisableGspLoad", "ESP"} {
			m := testStore()
			delete(m.values, "EnableGpuFirmware")
			m.values["RmDisableGspLoad"] = dword(1)
			m.fail = fail
			orig := maps.Clone(m.values)
			err := dev.applyProfile(m, []byte("fixture"), true, func(enable bool) error {
				if enable && fail == "ESP" {
					return errors.New("interrupted")
				}
				return nil
			})
			if dev == Stock || fail != "" {
				if err == nil || !reflect.DeepEqual(m.values, orig) || dev == Stock && m.writes != 0 {
					t.Fatal(dev, fail, err)
				}
				continue
			}
			if err != nil || !bytes.Equal(m.values["EnableGpuFirmware"], dword(1)) || m.values["RmDisableGspLoad"] != nil {
				t.Fatal(dev, err)
			}
			if err := dev.CheckRegistry(m); err == nil || !strings.Contains(err.Error(), "V19") {
				t.Fatal(err)
			}
			m.values["EnableGpuFirmware"] = dword(0)
			if err := dev.CheckRegistry(m); err == nil || !strings.Contains(err.Error(), "EnableGpuFirmware") {
				t.Fatal(err)
			}
			delete(m.values, "vbios")
			if dev.Restore(m) == nil || m.values[Backup] == nil {
				t.Fatal("lost recovery record on setting drift")
			}
			m.values["EnableGpuFirmware"] = dword(1)
			if err := dev.Restore(m); err != nil || !reflect.DeepEqual(m.values, orig) {
				t.Fatal(dev, err)
			}
		}
	}
}

func TestInvalidGSPBackup(t *testing.T) {
	for _, tc := range []struct {
		dev  Device
		flag []byte
	}{{Stock, dword(1)}, {RTX2070, nil}, {RTX2060S, dword(0)}} {
		m := testStore()
		if err := tc.dev.apply(m, []byte("test"), func(bool) error { return nil }); err != nil {
			t.Fatal(err)
		}
		var record map[string][]byte
		if err := json.Unmarshal(m.values[Backup], &record); err != nil {
			t.Fatal(err)
		}
		record["$gsp"] = tc.flag
		m.values[Backup], _ = json.Marshal(record)
		delete(m.values, "vbios")
		before := m.writes
		if tc.dev.Restore(m) == nil || before != m.writes {
			t.Fatal("trusted malformed GSP profile")
		}
	}
}
