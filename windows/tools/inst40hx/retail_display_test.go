package main

import (
	"testing"

	"40hxcore/display"
)

func TestRetailDisplayActions(t *testing.T) {
	for _, tc := range []struct {
		action string
		mode   display.Mode
	}{
		{displayChoice(false), display.RTX2070Default},
		{displayChoice(true), display.RTX2070DisplayNoGSP},
		{"-display-enable", display.RTX2070Default},
		{"-display-enable-swap", display.RTX2070Default},
		{"-display-enable-gsp", display.RTX2070DisplayGSP},
		{"-display-enable-swap-gsp", display.RTX2070DisplayGSP},
		{"-display-enable-nogsp", display.RTX2070DisplayNoGSP},
	} {
		if tc.action != displayAuto {
			cmd, i, err := installerCommand([]string{tc.action, "222744.rom"})
			if err != nil || cmd != tc.action || i != 1 {
				t.Fatal(tc.action, cmd, i, err)
			}
		}
		for _, dev := range []display.Device{display.Stock, display.RTX2060S, display.RTX2070} {
			mode, err := retailMode(tc.action, dev)
			if dev == display.Stock && (tc.action == displaySwap || tc.action == displayGSP) {
				if err == nil {
					t.Fatal("accepted swapped command for stock device")
				}
			} else if err != nil || mode != tc.mode {
				t.Fatal(tc.action, dev, mode, err)
			}
		}
	}
	for _, args := range [][]string{
		{displayEnableGSP}, {displayEnableGSP, "-silent"},
		{displayEnableGSP, "222744.rom", displayNoGSP, "222744.rom"},
	} {
		if _, _, err := installerCommand(args); err == nil {
			t.Fatal("accepted", args)
		}
	}
}
