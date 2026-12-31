package main

import (
	"fmt"
	"strings"

	hxcore "40hxcore"
)

func matchesGen3Task(text, exe string) bool { return hxcore.PCITaskTarget(text, exe) == 3 }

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
