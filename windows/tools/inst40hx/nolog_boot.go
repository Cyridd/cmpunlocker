// SPDX-License-Identifier: MIT
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"path/filepath"

	hxcore "40hxcore"
)

func noLogPolicySupported(image []byte) bool {
	var path []byte
	for _, c := range efiDir + "\\" + hxcore.NoLogPolicyFile + "\x00" {
		path = binary.LittleEndian.AppendUint16(path, uint16(c))
	}
	return bytes.Contains(image, path) && bytes.Contains(image, []byte("CMPUNLOCKER-NOLOG: POLICY file="))
}

// A custom signed image must respect an existing opt-out on upgrades too.
func checkNoLogImage(image []byte, root string, change *bool) error {
	if noLogPolicySupported(image) {
		return nil
	}
	if change == nil {
		saved, err := hxcore.ReadNoLogPolicy(root + "\\")
		if err != nil {
			return err
		}
		change = &saved
	}
	if !*change {
		return nil
	}
	return errors.New(tr("Update the selected FULL EFI to a version that supports NOLOG.CFG.",
		"Обновите выбранный FULL EFI до версии с поддержкой NOLOG.CFG.",
		"请将所选 FULL EFI 更新到支持 NOLOG.CFG 的版本。"))
}

func setNoLogPolicy(root string, disable bool) error {
	dir := root + efiDir
	value := hxcore.NoLogPolicyDisabled
	if disable {
		selected, _, err := resolveEFIPayload()
		if err != nil {
			return err
		}
		if err := checkNoLogImage(selected, root, &disable); err != nil {
			return err
		}
		if err := verifyFuseImages(selected, filepath.Join(dir, efiFile), filepath.Join(root+efiStdDir, efiStdF)); err != nil {
			return err
		}
		value = hxcore.NoLogPolicyEnabled
	}
	return writeVerified(filepath.Join(dir, hxcore.NoLogPolicyFile), []byte(value))
}

// A nil change preserves the existing setting, including on CLI upgrades.
func applyNoLogOption(change *bool) bool {
	if change == nil {
		return true
	}
	unlock, err := hxcore.LockDisplayPolicy()
	if err != nil {
		fmt.Println("  [NOLOG.CFG]", err)
		return false
	}
	defer unlock()
	esp := hxcore.MountESP()
	if esp == "" {
		fmt.Println(tr("Cannot mount the ESP to update NOLOG.CFG.", "Не удалось подключить ESP для изменения NOLOG.CFG.", "无法挂载 ESP 以更新 NOLOG.CFG。"))
		return false
	}
	defer hxcore.UnmountESP(esp)
	if err := setNoLogPolicy(esp+":", *change); err != nil {
		fmt.Println("  [NOLOG.CFG]", err)
		return false
	}
	if *change {
		fmt.Println(tr("EFI disk logs disabled. Display checks need a fresh EFI log.",
			"Запись журналов EFI на диск отключена. Для проверки видеовыходов нужен свежий журнал EFI.",
			"已禁用 EFI 磁盘日志。检查显示配置需要新的 EFI 日志。"))
	} else {
		fmt.Println(tr("EFI disk logs enabled in NOLOG.CFG. Cold-boot for a fresh log.",
			"В NOLOG.CFG включена запись журналов EFI. Для нового журнала выполните холодную загрузку.",
			"NOLOG.CFG 已启用 EFI 磁盘日志。请冷启动以生成新日志。"))
	}
	return true
}
