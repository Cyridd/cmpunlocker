// SPDX-License-Identifier: MIT
package main

import (
	"testing"

	"40hxcore/display"
)

func TestDPPlusSelection(t *testing.T) {
	if displayChoice(false) != displayAuto || displayChoice(true) != displayNoGSP {
		t.Fatal("unexpected display checkbox combination")
	}
	cmd, index, err := installerCommand([]string{"-display-enable-nogsp", "222744.rom"})
	if err != nil || cmd != displayNoGSP || index != 1 {
		t.Fatal(cmd, index, err)
	}
	cmd, index, err = installerCommand([]string{"-lang", "ru", "-display-enable-dpplus", "stock image.rom", "-elevated"})
	if err != nil || cmd != displayDPPlus || index != 3 {
		t.Fatal(cmd, index, err)
	}
	cmd, index, err = installerCommand([]string{"-display-enable-dpplus-gsp", "image.rom", "-lang=zh"})
	if err != nil || cmd != displayDPPlusGSP || index != 1 {
		t.Fatal(cmd, index, err)
	}
	for _, args := range [][]string{
		{displayDPPlus}, {displayDPPlus, "-silent"}, {displayDPPlus, "a.bin", "-devid-swap"},
		{displayDPPlus, "a.bin", displayGSP, "b.bin"}, {displayStock, "a.bin", displayDPPlus, "b.bin"},
		{displayDPPlus, "a.bin", displayOff}, {displayDPPlus, "a.bin", displayStatus},
		{displayDPPlusGSP}, {displayDPPlusGSP, "-silent"}, {displayDPPlusGSP, "a.bin", "-devid-swap"},
		{displayDPPlusGSP, "a.bin", displayDPPlus, "b.bin"}, {displayGSP, "a.bin", displayDPPlusGSP, "b.bin"},
	} {
		if _, _, err := installerCommand(args); err == nil {
			t.Fatal("accepted conflicting command", args)
		}
	}
	for _, tc := range []struct {
		action string
		device display.Device
		want   display.Mode
	}{
		{displayDPPlus, display.Stock, display.DPPlus},
		{displayDPPlus, display.RTX2060S, display.DPPlus},
		{displayDPPlus, display.RTX2070, display.DPPlus},
		{displayDPPlusGSP, display.RTX2060S, display.DPPlusGSP},
		{displayDPPlusGSP, display.RTX2070, display.DPPlusGSP},
		{displayStock, display.Stock, display.V19},
		{displayAuto, display.RTX2070, display.V19},
		{displaySwap, display.RTX2060S, display.V19},
		{displayGSP, display.RTX2060S, display.V19GSP},
		{displayGSP, display.RTX2070, display.V19GSP},
	} {
		if got, err := displayMode(tc.action, tc.device); err != nil || got != tc.want {
			t.Fatal(tc, got, err)
		}
	}
	for _, tc := range []struct {
		action string
		device display.Device
	}{
		{displayDPPlusGSP, display.Stock}, {displayDPPlusGSP, ""}, {displayDPPlusGSP, "FFFF"},
		{displayDPPlus, "FFFF"}, {displayDPPlus, ""}, {displayStock, display.RTX2070},
		{displaySwap, display.Stock}, {displayGSP, display.Stock}, {"", display.Stock},
	} {
		if _, err := displayMode(tc.action, tc.device); err == nil {
			t.Fatal("accepted mismatched device", tc)
		}
	}
}
