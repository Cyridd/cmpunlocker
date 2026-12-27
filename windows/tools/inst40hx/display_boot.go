// SPDX-License-Identifier: MIT
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	hxcore "40hxcore"
	"40hxcore/display"
)

func displayPolicySupported(image []byte) bool {
	var path []byte
	for _, c := range efiDir + "\\" + display.Policy + "\x00" {
		path = binary.LittleEndian.AppendUint16(path, uint16(c))
	}
	return bytes.Contains(image, path) && bytes.Contains(image, []byte("CMPUNLOCKER-DISPLAY: POLICY file=")) &&
		bytes.Contains(image, []byte(display.ReadyMarker))
}

const (
	displayStock  = "-display-enable"
	displaySwap   = "-display-enable-swap"
	displayAuto   = "display-gui"
	displayGSP    = "-display-enable-swap-gsp"
	displayOff    = "-display-disable"
	displayStatus = "-display-status"
)

func checkDisplayPolicies(dir string) error {
	return checkTargetPolicies(dir, display.Stock, false)
}

func checkTargetPolicies(dir string, device display.Device, active bool) error {
	swap := device != display.Stock
	devid := devidPolicyDisabled
	if swap {
		devid = devidPolicyEnabled
	}
	value := display.Disabled
	if active {
		value = device.Policy()
	}
	for _, policy := range []struct {
		file, expected string
		required       bool
	}{
		{devidPolicyFile, devid, swap},
		{display.Policy, value, active},
	} {
		data, err := os.ReadFile(filepath.Join(dir, policy.file))
		if os.IsNotExist(err) && !policy.required {
			continue
		}
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if string(data) != policy.expected || policy.expected == "" {
			return fmt.Errorf(tr("Check %s for DEV_%s. The DEVID policy must match the active driver.", "Проверьте %s для DEV_%s. Убедитесь, что настройка DEVID соответствует активному драйверу.", "请检查 DEV_%[2]s 的 %[1]s。DEVID 设置须与当前驱动匹配。"), policy.file, device)
		}
	}
	return nil
}

func readDisplayImage(path string) ([]byte, error) {
	if path == "" {
		return nil, errors.New(tr("Select an original ASUS dump or V19 image.", "Выберите исходный дамп ASUS или образ V19.", "请选择原始 ASUS 转储或 V19 映像。"))
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	image, err := io.ReadAll(io.LimitReader(f, display.FullDumpSize+1))
	if err != nil {
		return nil, err
	}
	v19, err := display.PrepareV19(image)
	if err != nil {
		return nil, fmt.Errorf("%s %w", tr("Invalid ASUS dump or V19 image.", "Неверный дамп ASUS или образ V19.", "ASUS 转储或 V19 映像无效。"), err)
	}
	fmt.Printf("[Display] Verified V19 in memory, SHA-256=%x\n", sha256.Sum256(v19))
	return v19, nil
}

func displayOption(action string, image []byte) (string, error) {
	unlock, err := hxcore.LockDisplayPolicy()
	if err != nil {
		return "", err
	}
	defer unlock()
	esp := hxcore.MountESP()
	if esp == "" {
		return "", errors.New(tr("Cannot mount the ESP.", "Не удалось подключить раздел ESP.", "无法挂载 ESP。"))
	}
	defer hxcore.UnmountESP(esp)
	dir := esp + ":" + efiDir
	policyPath := filepath.Join(dir, display.Policy)
	if action == displayOff {
		if _, err := os.Stat(policyPath); err == nil {
			if err := writeVerified(policyPath, []byte(display.Disabled)); err != nil {
				return "", err
			}
		} else if !os.IsNotExist(err) {
			return "", err
		}
		if err := hxcore.RestoreDisplayRegistry(); err != nil {
			return "", err
		}
		return tr("Display settings restored. Cold-boot through 40HX Unlock.", "Настройки видеовыходов восстановлены. Выключите компьютер и загрузитесь через 40HX Unlock.", "显示设置已还原。请关机后通过 40HX Unlock 启动。"), nil
	}
	target, err := hxcore.CurrentDisplayTarget()
	if err != nil {
		driverErr := fmt.Errorf("PCI / PnP %s: %w", target.Device, err)
		if action == displayStatus && target.Device != "" {
			// Preserve firmware evidence when the driver fails to start (e.g. Code 43).
			if logErr := target.CheckLog(esp + ":\\"); logErr != nil {
				return "", errors.Join(driverErr, fmt.Errorf("EFI / PDISP: %w", logErr))
			}
			return "", fmt.Errorf("EFI / PDISP OK. %w", driverErr)
		}
		return "", driverErr
	}
	fmt.Printf("[Display] ASUS DEV_%s, nvlddmkm / PnP OK\n", target.Device)
	if action == displayStatus {
		gsp, regErr := target.CheckRegistry()
		regName := tr("V19 / RM settings", "Настройки V19 / RM", "V19 / RM 设置")
		if regErr == nil {
			if gsp {
				regName += tr(" (GSP on)", " (GSP вкл.)", " (GSP 开启)")
			} else {
				regName += tr(" (GSP off)", " (GSP выкл.)", " (GSP 关闭)")
			}
		}
		checks := []struct {
			name string
			err  error
		}{
			{"ESP", checkTargetPolicies(dir, target.Device, true)},
			{regName, regErr},
			{"EFI / PDISP", target.CheckLog(esp + ":\\")},
		}
		passed := "PCI / PnP OK"
		var result error
		for _, check := range checks {
			if check.err != nil {
				result = errors.Join(result, fmt.Errorf("%s: %w", check.name, check.err))
			} else {
				fmt.Println("[Display]", check.name, "OK")
				passed += "\n" + check.name + " OK"
			}
		}
		if result != nil {
			return fmt.Sprintf("DEV_%s\n%s", target.Device, passed), result
		}
		return fmt.Sprintf(tr("DEV_%s passed the EFI, driver and V19 checks. A monitor is required to test the signal.", "DEV_%s прошёл проверки EFI, драйвера и V19. Для проверки сигнала нужен монитор.", "DEV_%s 已通过 EFI、驱动和 V19 检查。请连接显示器验证信号。"), target.Device) + "\n" + regName, nil
	}
	swap := target.Device != display.Stock
	if action != displayAuto && !(action == displayStock && !swap || action == displaySwap && swap || action == displayGSP && swap) {
		return "", fmt.Errorf(tr("DEV_%s does not match this command. Use -display-enable for 1F0B or -display-enable-swap after completing the swap and driver setup.", "DEV_%s не подходит для этой команды. Используйте -display-enable для 1F0B или -display-enable-swap после смены ID и установки драйвера.", "DEV_%s 与命令不匹配。1F0B 请用 -display-enable，完成 ID 切换和驱动安装后请用 -display-enable-swap。"), target.Device)
	}
	selected, _, err := resolveEFIPayload()
	if err != nil {
		return "", err
	}
	if !displayPolicySupported(selected) || (swap && !devidPolicySupported(selected)) {
		return "", errors.New(tr("Update FULL EFI before enabling display.", "Перед включением видеовыходов обновите FULL EFI.", "请先更新 FULL EFI，再启用显示输出。"))
	}
	if err := verifyFuseImages(selected, filepath.Join(dir, efiFile), esp+":"+efiStdDir+"\\"+efiStdF); err != nil {
		return "", err
	}
	if managed, err := hxcore.DisplayManaged(); err != nil {
		return "", err
	} else if managed {
		return "", errors.New(tr("Restore the previous profile with -display-disable first.", "Сначала восстановите предыдущие настройки через -display-disable.", "请先用 -display-disable 还原之前的设置。"))
	}
	if err := checkTargetPolicies(dir, target.Device, false); err != nil {
		return "", err
	}
	err = target.Enable(image, action == displayGSP, func(enabled bool) error {
		value := display.Disabled
		if enabled {
			value = target.Device.Policy()
		}
		return writeVerified(policyPath, []byte(value))
	})
	if err != nil {
		return "", err
	}
	if action == displayGSP {
		return fmt.Sprintf(tr("V19 for DEV_%s requests GSP on. Cold-boot through 40HX Unlock and check the display and running GSP firmware.", "V19 для DEV_%s настроен с GSP. Выключите компьютер, загрузитесь через 40HX Unlock и проверьте изображение и запуск GSP.", "已为 DEV_%s 设置 V19 并请求启用 GSP。请关机后通过 40HX Unlock 启动，检查显示输出和 GSP 固件。"), target.Device), nil
	}
	return fmt.Sprintf(tr("Experimental V19 enabled for DEV_%s with GSP off. Cold-boot through 40HX Unlock, then run the display check.", "Экспериментальный V19 включён для DEV_%s, GSP отключён. Выключите компьютер, загрузитесь через 40HX Unlock и запустите проверку видеовыходов.", "已为 DEV_%s 启用实验性 V19 并关闭 GSP。请关机后通过 40HX Unlock 启动，然后检查显示输出。"), target.Device), nil
}

func reportDisplay(message string, err error) bool {
	icon := uint(mbIconInfo)
	if err != nil && message != "" {
		message += "\n\n" + err.Error()
		icon = mbIconWarn
	} else if err != nil {
		message = tr("Display operation failed. ", "Не удалось выполнить операцию с видеовыходами. ", "显示操作失败。") + err.Error()
		icon = mbIconError
	}
	fmt.Println("[Display]", message)
	msgbox(tr("40HX Display", "Видеовыходы 40HX", "40HX 显示输出"), message, icon)
	return err == nil
}

func displayBlocksChange(esp string) bool {
	data, err := os.ReadFile(filepath.Join(esp+":"+efiDir, display.Policy))
	if err != nil && !os.IsNotExist(err) {
		fmt.Println(tr("[Display] Cannot verify DISPLAY.CFG", "[Display] Не удалось проверить DISPLAY.CFG", "[Display] 无法验证 DISPLAY.CFG"), err)
		return true
	}
	managed, checkErr := hxcore.DisplayManaged()
	if checkErr != nil {
		fmt.Println(tr("[Display] Cannot check registry backup", "[Display] Не удалось проверить резервную копию в реестре", "[Display] 无法检查注册表备份"), checkErr)
		return true
	}
	if managed || (err == nil && string(data) != display.Disabled) {
		fmt.Println(tr("[Display] Run -display-disable before changing the device ID.", "[Display] Перед сменой ID выполните -display-disable.", "[Display] 请先运行 -display-disable，再切换设备 ID。"))
		return true
	}
	return false
}
