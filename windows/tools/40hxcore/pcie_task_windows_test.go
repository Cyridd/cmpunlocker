package hxcore

import (
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestPCITaskTargetCodePages(t *testing.T) {
	// The declaration in redirected schtasks output can disagree with its bytes.
	const task = `<?xml version="1.0" encoding="UTF-16"?><Task><RegistrationInfo><Author>NAME</Author></RegistrationInfo><Settings><Enabled>true</Enabled></Settings><Actions><Exec><Command>"EXE"</Command><Arguments>-gen3 -silent</Arguments></Exec></Actions></Task>`
	const gbk = "\xb2\xe2\xca\xd4" // U+6D4B U+8BD5
	const name = "\u6d4b\u8bd5"
	const exe = `X:\Tools\40HXInstaller.exe`
	xml := strings.Replace(task, "EXE", exe, 1)
	withAuthor := strings.Replace(xml, "NAME", gbk, 1)
	withPath := strings.Replace(withAuthor, "40HXInstaller.exe", gbk+"40HXInstaller.exe", 1)
	localizedExe := strings.Replace(exe, "40HXInstaller.exe", name+"40HXInstaller.exe", 1)
	utf8Task := strings.ReplaceAll(withPath, gbk, name)
	var wide []byte
	for _, word := range utf16.Encode([]rune(utf8Task)) {
		wide = binary.LittleEndian.AppendUint16(wide, word)
	}
	for _, tc := range []struct {
		label, text, path string
		codePage, want    uint32
	}{
		{"GBK author", withAuthor, exe, 936, 3},
		{"GBK status", withAuthor, "", 936, 3},
		{"GBK Gen2", strings.Replace(withAuthor, "-gen3", "-gen2-only", 1), exe, 936, 2},
		{"GBK command", withPath, localizedExe, 936, 3},
		{"Windows-1251 author", strings.Replace(xml, "NAME", "\xd2\xe5\xf1\xf2", 1), exe, 1251, 3},
		{"UTF-8", utf8Task, localizedExe, 936, 3},
		{"UTF-8 BOM", "\ufeff" + utf8Task, localizedExe, 936, 3},
		{"UTF-16LE", string(wide), localizedExe, 936, 3},
		{"UTF-16LE BOM", "\xff\xfe" + string(wide), localizedExe, 936, 3},
		{"truncated UTF-16LE", string(wide[:len(wide)-1]), localizedExe, 936, 0},
		{"truncated GBK", strings.Replace(xml, "NAME", "\x81", 1), exe, 936, 0},
		{"invalid UTF-8 BOM payload", "\ufeff" + withAuthor, exe, 936, 0},
		{"wrong path", withPath, exe, 936, 0},
		{"wrong arguments", strings.Replace(withAuthor, "-silent", "-status", 1), exe, 936, 0},
		{"disabled", strings.Replace(withAuthor, "true", "false", 1), exe, 936, 0},
		{"extra action", strings.Replace(withAuthor, "</Actions>", "<Exec/></Actions>", 1), exe, 936, 0},
	} {
		t.Run(tc.label, func(t *testing.T) {
			if got := pciTaskTarget(tc.text, tc.path, tc.codePage); got != tc.want {
				t.Fatalf("got Gen%d, want Gen%d", got, tc.want)
			}
		})
	}
}
