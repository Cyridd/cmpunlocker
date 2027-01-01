package main

import (
	"fmt"
	"strconv"
	"strings"

	hxcore "40hxcore"
)

const installAction = "install"

// Return the action and the optional display image index in args. Validate
// the entire invocation before elevation, including arguments after the verb.
func installerCommand(args []string) (string, int, error) {
	cmd, image := "", -1
	var unattended, customEFI, silent, delay bool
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
		case "-pcie-resume", "-gen3-delay-ms", "-log", "-lang", efiPayloadFlag, displayStock, displayEnableGSP, displayNoGSP, displaySwap, displayGSP, displayDPPlus, displayDPPlusGSP:
			i++
			if i == len(args) || strings.TrimSpace(args[i]) == "" || strings.HasPrefix(args[i], "-") {
				return invalid(arg)
			}
			switch arg {
			case "-pcie-resume":
				if cmd != "" || !hxcore.ValidPCIeSlot(args[i]) {
					return invalid(arg)
				}
				cmd = arg
			case "-gen3-delay-ms":
				ms, err := strconv.ParseUint(args[i], 10, 32)
				if delay || err != nil || ms < 200 || ms > 60000 {
					return invalid(arg)
				}
				delay = true
			case efiPayloadFlag:
				if customEFI {
					return invalid(arg)
				}
				customEFI = true
			case displayStock, displayEnableGSP, displayNoGSP, displaySwap, displayGSP, displayDPPlus, displayDPPlusGSP:
				if cmd != "" {
					return invalid(arg)
				}
				cmd, image = arg, i
			}
		case "-gen2-only", "-gen3", "-gen3-status", "-gen3-disable", displayOff, displayStatus,
			"-devid-swap", "-nodevid-swap", "-rebar", "-norebar", "-audio", "-noaudio", "-uninstall", "-status", "-h", "-help", "--help":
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
	if silent && cmd == "-pcie-resume" {
		return invalid("-silent")
	}
	if delay && (cmd != "-gen3" || silent) {
		return invalid("-gen3-delay-ms")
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
