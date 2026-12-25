// SPDX-License-Identifier: MIT
package main

import (
	"os"
	"path/filepath"
	"testing"

	"40hxcore/display"
)

func TestDisplayPolicyAndConflicts(t *testing.T) {
	image, err := embedded.ReadFile("embed/" + efiFile)
	if err != nil || !displayPolicySupported(image) || displayPolicySupported([]byte("DISPLAY.CFG")) {
		t.Fatal("invalid display policy support", err)
	}
	dir := t.TempDir()
	if err := checkDisplayPolicies(dir); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, good, bad string }{
		{gen3PolicyFile, gen3PolicyEnabled, gen3PolicyDisabled},
		{devidPolicyFile, devidPolicyDisabled, devidPolicyEnabled},
		{display.Policy, display.Disabled, display.Enabled},
	} {
		for _, data := range []string{tc.bad, tc.good + "extra", tc.good} {
			if err := os.WriteFile(filepath.Join(dir, tc.name), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if (checkDisplayPolicies(dir) == nil) != (data == tc.good) {
				t.Fatal(tc.name, data)
			}
		}
	}
}

func TestDisplaySwapRequiresEnabledDEVIDAndExactProfile(t *testing.T) {
	for _, device := range []display.Device{display.RTX2060S, display.RTX2070} {
		dir := t.TempDir()
		write := func(name, value string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if checkTargetPolicies(dir, device, false) == nil {
			t.Fatal("missing DEVID.CFG enabled swapped display")
		}
		for _, devid := range []string{devidPolicyDisabled, devidPolicyEnabled + "extra", devidPolicyEnabled} {
			write(devidPolicyFile, devid)
			if (checkTargetPolicies(dir, device, false) == nil) != (devid == devidPolicyEnabled) {
				t.Fatal(devid)
			}
		}
		for _, profile := range []string{display.Disabled, display.Enabled, display.RTX2060S.Policy(), display.RTX2070.Policy(), device.Policy() + "extra"} {
			write(display.Policy, profile)
			if (checkTargetPolicies(dir, device, true) == nil) != (profile == device.Policy()) {
				t.Fatal(device, profile)
			}
			if (checkTargetPolicies(dir, device, false) == nil) != (profile == display.Disabled) {
				t.Fatal("existing configuration replaced", profile)
			}
		}
		write(display.Policy, device.Policy())
		write(gen3PolicyFile, gen3PolicyDisabled)
		if checkTargetPolicies(dir, device, true) == nil {
			t.Fatal("accepted disabled Gen3")
		}
	}
}
