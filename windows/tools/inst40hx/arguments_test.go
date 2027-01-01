package main

import "testing"

func TestInstallerCommand(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		want  string
		image int
	}{
		{nil, "", -1},
		{[]string{"-lang", "ru", "-elevated"}, "", -1},
		{[]string{"-lang=zh", "-gen3-status"}, "-gen3-status", -1},
		{[]string{"-gen3", "-silent"}, "-gen3", -1},
		{[]string{"-y", "-uninstall"}, "-uninstall", -1},
		{[]string{"-y"}, installAction, -1},
		{[]string{"-audio"}, "-audio", -1},
		{[]string{"-noaudio"}, "-noaudio", -1},
		{[]string{"-efi", "signed.efi"}, installAction, -1},
		{[]string{"-log", "test.log", "-lang", "en", displaySwap, "V19 image.bin", "-elevated"}, displaySwap, 5},
	} {
		cmd, image, err := installerCommand(tc.args)
		if err != nil || cmd != tc.want || image != tc.image {
			t.Errorf("%v: got %q, %d, %v", tc.args, cmd, image, err)
		}
	}
	for _, args := range [][]string{
		{"-gen2"}, {"-gen3-staus"}, {"-silent"}, {"-y", "-unknown"},
		{"-lang", "-y"}, {"-efi"}, {"-log"}, {"-status", "-rebar"}, {"-audio", "-noaudio"},
		{displayStock, "-y"}, {"-lang="}, {"-gen3", "extra"}, {"-efi", "a", "-efi", "b"},
	} {
		if _, _, err := installerCommand(args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}
