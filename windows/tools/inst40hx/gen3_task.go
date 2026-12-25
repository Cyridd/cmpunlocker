package main

import (
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"

	hxcore "40hxcore"
)

// Use the registered action instead of localized schtasks column names.
func currentGen3Task() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	out, err := hxcore.RunOut("schtasks.exe", "/query", "/tn", hxcore.Gen3TaskName, "/xml")
	return err == nil && matchesGen3Task(out, exe)
}

func matchesGen3Task(text, exe string) bool {
	// schtasks can emit UTF-16LE or console text with a UTF-16 declaration.
	if strings.HasPrefix(text, "\xff\xfe") || strings.HasPrefix(text, "<\x00") {
		if len(text)%2 != 0 {
			return false
		}
		data := []byte(text)
		words := make([]uint16, len(data)/2)
		for i := range words {
			words[i] = binary.LittleEndian.Uint16(data[2*i:])
		}
		text = string(utf16.Decode(words))
	}
	text = strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	if strings.HasPrefix(text, "<?xml ") {
		_, rest, ok := strings.Cut(text, "?>")
		if !ok {
			return false
		}
		text = rest
	}
	var task struct {
		XMLName xml.Name `xml:"Task"`
		Enabled *bool    `xml:"Settings>Enabled"`
		Actions struct {
			Exec  []struct{ Command, Arguments string } `xml:"Exec"`
			Other []struct{}                            `xml:",any"`
		} `xml:"Actions"`
	}
	if xml.Unmarshal([]byte(text), &task) != nil || (task.Enabled != nil && !*task.Enabled) {
		return false
	}
	if len(task.Actions.Exec) != 1 || len(task.Actions.Other) != 0 {
		return false
	}
	action := task.Actions.Exec[0]
	path := strings.TrimSpace(action.Command)
	if len(path) >= 2 && path[0] == '"' && path[len(path)-1] == '"' {
		path = path[1 : len(path)-1]
	}
	return filepath.IsAbs(path) && strings.EqualFold(filepath.Clean(path), filepath.Clean(exe)) && strings.Join(strings.Fields(action.Arguments), " ") == "-gen3 -silent"
}

// A failed query for one task can also mean that the scheduler is down.
// Confirm absence against a successful listing before reporting success.
func removeGen3Task(run func(string, ...string) (string, error)) error {
	const name = hxcore.Gen3TaskName
	if _, err := run("schtasks.exe", "/query", "/tn", name); err == nil {
		out, err := run("schtasks.exe", "/delete", "/tn", name, "/f")
		if err != nil {
			return fmt.Errorf("Gen3 task deletion failed: %w (%s)", err, strings.TrimSpace(out))
		}
	}
	out, err := run("schtasks.exe", "/query", "/fo", "CSV", "/nh")
	if err != nil || strings.TrimSpace(out) == "" {
		return fmt.Errorf("cannot verify Gen3 task removal: %v", err)
	}
	// The task name is ASCII even when schtasks writes UTF-16LE.
	out = strings.ReplaceAll(out, "\x00", "")
	if strings.Contains(strings.ToLower(out), strings.ToLower(`"\`+name+`"`)) {
		return fmt.Errorf("Gen3 task still registered")
	}
	return nil
}
