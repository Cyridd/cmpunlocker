package main

import (
	"fmt"
	"strings"
)

const installAction = "install"

// Return the action and the optional display image index in args. Validate
// the entire invocation before elevation, including arguments after the verb.
func installerCommand(args []string) (string, int, error) {
	cmd, image := "", -1
	var unattended, customEFI, silent bool
	invalid := func(arg string) (string, int, error) {
		return "", -1, fmt.Errorf(tr("Invalid or conflicting argument %q", "Неверный или несовместимый аргумент %q", "无效或冲突的参数 %q"), arg)
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "-y":
			unattended = true
		case "-silent":
			silent = true
		case "-elevated":
		case "-log", "-lang", efiPayloadFlag, displayStock, displaySwap:
			i++
			if i == len(args) || strings.TrimSpace(args[i]) == "" || strings.HasPrefix(args[i], "-") {
				return invalid(arg)
			}
			switch arg {
			case efiPayloadFlag:
				if customEFI {
					return invalid(arg)
				}
				customEFI = true
			case displayStock, displaySwap:
				if cmd != "" {
					return invalid(arg)
				}
				cmd, image = arg, i
			}
		case "-gen3", "-gen3-status", "-gen3-enable", "-gen3-disable", displayOff, displayStatus,
			"-devid-swap", "-nodevid-swap", "-task", "-rebar", "-norebar", "-uninstall", "-status", "-h", "-help", "--help":
			if cmd != "" {
				return invalid(arg)
			}
			cmd = arg
		default:
			if lang, ok := strings.CutPrefix(arg, "-lang="); !ok || lang == "" {
				return invalid(arg)
			}
		}
	}
	if cmd == "" {
		switch {
		case unattended || customEFI:
			cmd = installAction // Only a literal -y suppresses confirmation.
		case silent:
			return invalid("-silent")
		}
	}
	return cmd, image, nil
}
