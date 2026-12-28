package hxcore

import (
	"encoding/binary"
	"encoding/xml"
	"math"
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/sys/windows"
)

// ScheduledPCIeTarget returns zero if the task is absent, disabled or stale.
// Pass the installer path to also verify the executable used by the task.
func ScheduledPCIeTarget(exe string) uint32 {
	xml, err := RunOut("schtasks.exe", "/query", "/tn", Gen3TaskName, "/xml")
	if err != nil {
		return 0
	}
	return PCITaskTarget(xml, exe)
}

func PCITaskTarget(text, exe string) uint32 {
	const cpACP = 0 // Use the system ANSI code page on the machine running schtasks.
	return pciTaskTarget(text, exe, cpACP)
}

func pciTaskTarget(text, exe string, codePage uint32) uint32 {
	// schtasks can emit UTF-16LE or console text with a UTF-16 declaration.
	if strings.HasPrefix(text, "\xff\xfe") || strings.HasPrefix(text, "<\x00") {
		if len(text)%2 != 0 {
			return 0
		}
		data := []byte(text)
		words := make([]uint16, len(data)/2)
		for i := range words {
			words[i] = binary.LittleEndian.Uint16(data[2*i:])
		}
		text = string(utf16.Decode(words))
	} else if !utf8.ValidString(text) {
		// A non-ASCII Author or Command can be encoded in the system code page.
		// Decode the complete document before discarding its encoding declaration.
		const mbErrInvalidChars = 0x08
		if len(text) > math.MaxInt32 || strings.HasPrefix(text, "\ufeff") {
			return 0
		}
		data := []byte(text)
		size, err := windows.MultiByteToWideChar(codePage, mbErrInvalidChars, &data[0], int32(len(data)), nil, 0)
		if err != nil {
			return 0
		}
		words := make([]uint16, size)
		n, err := windows.MultiByteToWideChar(codePage, mbErrInvalidChars, &data[0], int32(len(data)), &words[0], size)
		if err != nil || n != size {
			return 0
		}
		text = string(utf16.Decode(words))
	}
	text = strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	if strings.HasPrefix(text, "<?xml ") {
		_, rest, ok := strings.Cut(text, "?>")
		if !ok {
			return 0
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
		return 0
	}
	if len(task.Actions.Exec) != 1 || len(task.Actions.Other) != 0 {
		return 0
	}
	action := task.Actions.Exec[0]
	path := strings.TrimSpace(action.Command)
	if len(path) >= 2 && path[0] == '"' && path[len(path)-1] == '"' {
		path = path[1 : len(path)-1]
	}
	if !filepath.IsAbs(path) || (exe != "" && !strings.EqualFold(filepath.Clean(path), filepath.Clean(exe))) {
		return 0
	}
	switch strings.Join(strings.Fields(action.Arguments), " ") {
	case "-gen2-only -silent":
		return 2
	case "-gen3 -silent":
		return 3
	}
	return 0
}
