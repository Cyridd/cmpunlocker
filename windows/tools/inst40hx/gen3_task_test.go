package main

import (
	"encoding/binary"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestGen3TaskUpgrade(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "GPU Tools", "40HXInstaller.exe")
	text := `<?xml version="1.0" encoding="UTF-16"?><Task xmlns="urn:task"><Settings><Enabled>true</Enabled></Settings><Actions><Exec><Command>"` + exe + `"</Command><Arguments>-gen3 -silent</Arguments></Exec></Actions></Task>`
	wide := []byte{0xff, 0xfe}
	for _, word := range utf16.Encode([]rune(text)) {
		wide = binary.LittleEndian.AppendUint16(wide, word)
	}
	for _, input := range []string{text, string(wide)} {
		if !matchesGen3Task(input, strings.ToUpper(exe)) {
			t.Fatal("current task not recognized")
		}
		if matchesGen3Task(input, filepath.Join(t.TempDir(), "40HXInstaller.exe")) {
			t.Fatal("old task accepted")
		}
	}
	for _, input := range []string{
		"", "<Task>",
		strings.Replace(text, "true", "false", 1),
		strings.Replace(text, "-gen3", "-status", 1),
		strings.Replace(text, "</Actions>", "<Exec/></Actions>", 1),
		strings.Replace(text, "</Actions>", "<ComHandler/></Actions>", 1),
	} {
		if matchesGen3Task(input, exe) {
			t.Fatal("incorrect action accepted")
		}
	}
}

func TestRemoveGen3Task(t *testing.T) {
	for _, tc := range []struct {
		mode                  string
		wantDelete, wantError bool
	}{
		{"absent", false, false},
		{"deleted", true, false},
		{"denied", true, true},
		{"remaining", true, true},
		{"unavailable", false, true},
		{"unreadable", false, true},
	} {
		deleted := false
		err := removeGen3Task(func(_ string, args ...string) (string, error) {
			switch {
			case tc.mode == "unavailable":
				return "", errors.New("scheduler unavailable")
			case args[0] == "/delete":
				deleted = true
				if tc.mode == "denied" {
					return "", errors.New("denied")
				}
			case args[1] == "/tn":
				if tc.mode == "absent" || tc.mode == "unreadable" {
					return "", errors.New("query failed")
				}
			case tc.mode == "remaining" || tc.mode == "unreadable":
				return `"\40HX PCIe Gen3 Bring-up","N/A","Ready"`, nil
			default:
				return `"\Another task","N/A","Ready"`, nil
			}
			return "", nil
		})
		if (err != nil) != tc.wantError || deleted != tc.wantDelete {
			t.Errorf("%s: deleted=%v err=%v", tc.mode, deleted, err)
		}
	}
}
