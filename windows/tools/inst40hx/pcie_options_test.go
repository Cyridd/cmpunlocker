package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	hxcore "40hxcore"
)

func TestPCIeAndDisplayOptions(t *testing.T) {
	for _, args := range [][]string{
		{"-gen2-only", "-silent"}, {"-gen3-disable"}, {"-gen3", "-gen3-delay-ms", "200"},
		{"-gen3", "-gen3-delay-ms", "60000"}, {"-pcie-resume", "0000:AF:1f.0"},
		{displayGSP, "original.rom"}, {displayStock, "dump.bin"}, {displaySwap, "V19.bin"},
	} {
		cmd, i, err := installerCommand(args)
		if err != nil || cmd != args[0] || strings.HasPrefix(cmd, "-display") && i != 1 {
			t.Fatal(args, cmd, i, err)
		}
	}
	for _, args := range [][]string{
		{"-task"}, {"-gen3-enable"}, {"-gen2-enable"},
		{"-gen2-only", "-gen3"}, {"-gen2-enable", "-gen3-enable"}, {"-gen3-delay-ms", "300"},
		{"-gen3", "-gen3-delay-ms", "199"}, {"-gen3", "-gen3-delay-ms", "60001"},
		{"-gen3", "-gen3-delay-ms", "500", "-silent"}, {"-gen2-only", "-gen3-delay-ms", "300"},
		{"-gen3", "-gen3-delay-ms", "200", "-gen3-delay-ms", "500"},
		{"-pcie-resume", "0000:01:00.0", "-gen3"}, {"-pcie-resume", "0000:01:00.0", "-silent"},
		{"-pcie-resume", "0000:00:20.0"}, {"-pcie-resume", "0000:00:00.1"}, {"-pcie-resume", "*"},
		{displayGSP}, {displayGSP, "dump.rom", "-devid-swap"}, {displayGSP, "dump.rom", displayStock, "dump.rom"},
	} {
		if _, _, err := installerCommand(args); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}

func TestDisplayInputIsNeverTheLog(t *testing.T) {
	rom := filepath.Join(t.TempDir(), "original.rom")
	if err := os.WriteFile(rom, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if !sameLogAsInput(rom, rom) || sameLogAsInput(rom+".log", rom) {
		t.Fatal("failed to protect input path")
	}
	if _, err := readDisplayImage(rom); err == nil {
		t.Fatal("accepted truncated ROM")
	}
	if data, err := os.ReadFile(rom); err != nil || string(data) != "original" {
		t.Fatal("input changed")
	}
}

func TestGen2Task(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "40HXInstaller.exe")
	task := "<Task><Actions><Exec><Command>" + exe + "</Command><Arguments>-gen2-only -silent</Arguments></Exec></Actions></Task>"
	if hxcore.PCITaskTarget(task, exe) != 2 || hxcore.PCITaskTarget(task, "") != 2 || matchesGen3Task(task, exe) {
		t.Fatal("wrong logon target")
	}
	for _, args := range []string{"-gen2-only", "-gen2-enable -silent", "-gen2-only -silent -gen3", "-pcie-resume 0000:02:00.0"} {
		if hxcore.PCITaskTarget(strings.Replace(task, "-gen2-only -silent", args, 1), exe) != 0 {
			t.Fatal(args)
		}
	}
}
