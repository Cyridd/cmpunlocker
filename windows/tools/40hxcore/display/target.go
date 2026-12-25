// SPDX-License-Identifier: MIT
package display

import (
	"errors"
	"strings"
)

// Device is the ID visible to the running NVIDIA driver, after any EFI swap.
type Device string

const (
	Stock    Device = "1F0B"
	RTX2060S Device = "1F06"
	RTX2070  Device = "1F07"
)

func (d Device) Policy() string {
	switch d {
	case Stock:
		return Enabled
	case RTX2060S, RTX2070:
		return "CMP40HX_DISPLAY_V2=" + string(d) + "\n"
	default:
		return ""
	}
}

func Candidate(id string) Device {
	id = strings.ToUpper(id)
	for _, d := range []Device{Stock, RTX2060S, RTX2070} {
		prefix := "PCI\\VEN_10DE&DEV_" + string(d)
		if id == prefix || strings.HasPrefix(id, prefix+"&") {
			return d
		}
	}
	return ""
}

// Hardware IDs can contain separate subsystem and class variants. A retail
// VGA adapter with the same PCI device ID must never select a driver slot.
func Target(instance string, hardware []string) (Device, error) {
	d := Candidate(instance)
	if d == "" {
		return "", nil
	}
	if d != Stock {
		controller := false
		for _, id := range hardware {
			if Candidate(id) != d {
				continue
			}
			for field := range strings.SplitSeq(strings.ToUpper(id), "&") {
				switch field {
				case "CC_0302", "CC_030200":
					controller = true
				case "CC_0300", "CC_030000":
					return "", nil
				}
			}
		}
		if !controller {
			return "", nil
		}
	}
	if !isASUSDevice(instance, d) {
		return "", errors.New("display requires the ASUS CMP 40HX with SUBSYS_88041043")
	}
	return d, nil
}

func (d Device) MatchesDriver(id string) bool {
	if d == "" || Candidate(id) != d {
		return false
	}
	for field := range strings.SplitSeq(strings.ToUpper(id), "&") {
		if strings.HasPrefix(field, "SUBSYS_") && field != "SUBSYS_88041043" {
			return false
		}
		if d != Stock && strings.HasPrefix(field, "CC_") && field != "CC_0302" && field != "CC_030200" {
			return false
		}
	}
	return true
}
