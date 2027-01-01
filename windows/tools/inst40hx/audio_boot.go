package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"path/filepath"

	hxcore "40hxcore"
)

const (
	audioPolicyFile     = "AUDIO.CFG"
	audioPolicyEnabled  = "CMP40HX_AUDIO_V1=1\n"
	audioPolicyDisabled = "CMP40HX_AUDIO_V1=0\n"
)

func audioPolicySupported(image []byte) bool {
	var path []byte
	for _, c := range efiDir + "\\" + audioPolicyFile + "\x00" {
		path = binary.LittleEndian.AppendUint16(path, uint16(c))
	}
	return bytes.Contains(image, path) &&
		bytes.Contains(image, []byte("CMPUNLOCKER-AUDIO: POLICY file="))
}

func verifyAudioImages(selected []byte, primary, fallback string) error {
	if !audioPolicySupported(selected) {
		return errors.New(tr(
			"the selected EFI has no recognized ESP AUDIO.CFG policy reader",
			"в выбранном EFI не распознан обработчик файла AUDIO.CFG",
			"未识别到所选 EFI 的 AUDIO.CFG 读取功能",
		))
	}
	return verifyFuseImages(selected, primary, fallback)
}

// Audio is independent of the installed display profile and device ID.
// Disabling it must also work with an older or mismatched EFI.
func setAudioPolicy(root string, enable bool) error {
	dir := root + efiDir
	policy := audioPolicyDisabled
	if enable {
		selected, _, err := resolveEFIPayload()
		if err != nil {
			return err
		}
		if err := verifyAudioImages(selected, filepath.Join(dir, efiFile), filepath.Join(root+efiStdDir, efiStdF)); err != nil {
			return err
		}
		policy = audioPolicyEnabled
	}
	return writeVerified(filepath.Join(dir, audioPolicyFile), []byte(policy))
}

// applyAudioOption enables or disables the opt-in HDA audio step in
// \EFI\40HX\AUDIO.CFG. When enabled, the FULL EFI writes BAR0+0x8A15C once
// before the unlock, then exposes function 1 (10DE:10F9) and assigns its BAR0
// after the unlock. The change is volatile and takes effect on the next boot.
func applyAudioOption(enable bool) bool {
	unlock, err := hxcore.LockDisplayPolicy()
	if err != nil {
		fmt.Println("  [Audio]", err)
		return false
	}
	defer unlock()
	esp := hxcore.MountESP()
	if esp == "" {
		fmt.Println(tr(
			"  [Audio] cannot mount the ESP to update AUDIO.CFG; no setting changed",
			"  [Audio] не удалось смонтировать ESP для записи AUDIO.CFG; настройки не изменены",
			"  [Audio] 无法挂载 ESP 以更新 AUDIO.CFG；未更改任何设置",
		))
		return false
	}
	defer hxcore.UnmountESP(esp)
	if err := setAudioPolicy(esp+":", enable); err != nil {
		fmt.Println("  [Audio]", err)
		return false
	}
	fmt.Printf("  [Audio] EFI policy %s\\%s: write/readback verified\n", efiDir, audioPolicyFile)
	if enable {
		fmt.Println(tr(
			"  [Audio] HDA audio output enabled. Reboot through 40HX Unlock; Windows should enumerate 10DE:10F9 (High Definition Audio). HDMI/DP sound also needs the display output unlocked.",
			"  [Audio] HDA-аудиовыход включён. Перезагрузитесь через 40HX Unlock; Windows должна обнаружить 10DE:10F9 (High Definition Audio). Звук HDMI/DP также требует разблокированного видеовыхода.",
			"  [Audio] 已启用 HDA 音频输出。请通过 40HX Unlock 重启；Windows 应能识别 10DE:10F9 (High Definition Audio)。HDMI/DP 出声还需要显示输出已解锁。",
		))
	} else {
		fmt.Println(tr(
			"  [Audio] HDA audio step disabled in AUDIO.CFG (stock boot restored).",
			"  [Audio] Шаг HDA-аудио отключён в AUDIO.CFG (обычная загрузка).",
			"  [Audio] 已在 AUDIO.CFG 中关闭 HDA 音频步骤（恢复默认启动）。",
		))
	}
	return true
}
