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
	displayStock     = "-display-enable"
	displayEnableGSP = "-display-enable-gsp"
	displayNoGSP     = "-display-enable-nogsp"
	displaySwap      = "-display-enable-swap"
	displayAuto      = "display-gui"
	displayGSP       = "-display-enable-swap-gsp"
	displayDPPlus    = "-display-enable-dpplus"
	displayDPPlusGSP = "-display-enable-dpplus-gsp"
	displayOff       = "-display-disable"
	displayStatus    = "-display-status"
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
	return readDisplayProfile(path, displayAuto)
}

func readDisplayProfile(path, action string) ([]byte, error) {
	if path == "" {
		return nil, errors.New(tr("Select the ASUS RTX 2070 EVO V2 ROM (222744.rom) or a legacy ASUS dump / V19 image.", "Выберите ROM ASUS RTX 2070 EVO V2 (222744.rom) или оригинальный дамп ASUS / V19.", "请选择 ASUS RTX 2070 EVO V2 ROM (222744.rom) 或旧版 ASUS 原始转储 / V19 映像。"))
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
	if action == displayDPPlus || action == displayDPPlusGSP {
		v19, err := display.PrepareDPPlus(image)
		if err != nil {
			return nil, fmt.Errorf("%s %w", tr("Invalid ASUS dump or V19 image.", "Неверный дамп ASUS или образ V19.", "ASUS 转储或 V19 映像无效。"), err)
		}
		fmt.Printf("[Display] Verified V19 DP++ in memory, SHA-256=%x\n", sha256.Sum256(v19))
		return v19, nil
	}
	if rtx, err := display.PrepareRTX2070(image); err == nil {
		fmt.Printf("[Display] Verified RTX 2070 software image (J1 DP level table 0, DP++, J5 HDMI-A), SHA-256=%x\n", sha256.Sum256(rtx))
		return rtx, nil
	}
	if action == displayNoGSP || action == displayEnableGSP {
		return nil, errors.New(tr("Invalid ASUS RTX 2070 EVO V2 ROM (expected 222744.rom or its 328,192-byte Option ROM).", "Неверный ROM ASUS RTX 2070 EVO V2 (требуется 222744.rom или его Option ROM 328 192 байт).", "ASUS RTX 2070 EVO V2 ROM 无效（需要 222744.rom 或其 328,192 字节 Option ROM）。"))
	}
	v19, err := display.PrepareV19(image)
	if err != nil {
		return nil, fmt.Errorf("%s %w", tr("Invalid ASUS RTX 2070 EVO V2 ROM (222744.rom) or legacy ASUS dump / V19 image.", "Неверный ROM ASUS RTX 2070 EVO V2 (222744.rom) или дамп ASUS / образ V19.", "ASUS RTX 2070 EVO V2 ROM (222744.rom) 或旧版 ASUS 转储 / V19 映像无效。"), err)
	}
	fmt.Printf("[Display] Verified legacy V19 in memory, SHA-256=%x\n", sha256.Sum256(v19))
	return v19, nil
}

func displayModeForImage(action string, device display.Device, image []byte) (display.Mode, error) {
	if !display.ValidRTX2070Image(image) {
		return displayMode(action, device)
	}
	return retailMode(action, device)
}

func retailMode(action string, device display.Device) (display.Mode, error) {
	if device.Policy() == "" {
		return 0, fmt.Errorf("unsupported device DEV_%s", device)
	}
	if device == display.Stock && (action == displaySwap || action == displayGSP) {
		return 0, errors.New(tr("Use -display-enable or -display-enable-gsp for 1F0B.", "Для 1F0B используйте -display-enable или -display-enable-gsp.", "1F0B 请使用 -display-enable 或 -display-enable-gsp。"))
	}
	switch action {
	case displayAuto, displayStock, displaySwap:
		return display.RTX2070Default, nil
	case displayEnableGSP, displayGSP:
		return display.RTX2070DisplayGSP, nil
	case displayNoGSP:
		return display.RTX2070DisplayNoGSP, nil
	default:
		return 0, fmt.Errorf("unsupported RTX 2070 display action %s", action)
	}
}

func displayMode(action string, device display.Device) (display.Mode, error) {
	swap := device != display.Stock
	switch {
	case action == displayDPPlusGSP:
		if !swap || device.Policy() == "" {
			return 0, errors.New(tr("J1 DP++ with GSP requires an active 1F06 or 1F07.", "Для J1 DP++ с GSP нужен активный 1F06 или 1F07.", "J1 DP++ 开启 GSP 需要已启用的 1F06 或 1F07。"))
		}
		return display.DPPlusGSP, nil
	case action == displayDPPlus && device.Policy() != "":
		return display.DPPlus, nil
	case action == displayGSP && swap && device.Policy() != "":
		return display.V19GSP, nil
	case device.Policy() != "" && (action == displayAuto || action == displayStock && !swap || action == displaySwap && swap):
		return display.V19, nil
	default:
		return 0, fmt.Errorf(tr("DEV_%s does not match this command. Use -display-enable for 1F0B or -display-enable-swap after completing the swap and driver setup.", "DEV_%s не подходит для этой команды. Используйте -display-enable для 1F0B или -display-enable-swap после смены ID и установки драйвера.", "DEV_%s 与命令不匹配。1F0B 请用 -display-enable，完成 ID 切换和驱动安装后请用 -display-enable-swap。"), device)
	}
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
		mode, regErr := target.CheckRegistry()
		regName := tr("Display / RM settings", "Настройки видеовыходов / RM", "显示 / RM 设置")
		if regErr == nil {
			if mode.HasRTXDisplaySettings() {
				regName = tr("RTX 2070 VBIOS and display settings", "VBIOS RTX 2070 и настройки видеовыходов", "RTX 2070 VBIOS 和显示设置")
			} else if mode.IsRTX2070() {
				regName = tr("RTX 2070 VBIOS (minimal)", "VBIOS RTX 2070 (минимальный)", "RTX 2070 VBIOS（精简）")
			} else if mode.IsDPPlus() {
				regName += " / J1 DP++"
			}
			if !mode.ManagesGSP() {
				regName += tr(" (GSP unmanaged)", " (без управления GSP)", "（不管理 GSP）")
			} else if mode.GSPEnabled() {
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
		return fmt.Sprintf(tr("DEV_%s passed the EFI, driver and VBIOS checks. A monitor is required to test the signal.", "DEV_%s прошёл проверки EFI, драйвера и VBIOS. Для проверки сигнала нужен монитор.", "DEV_%s 已通过 EFI、驱动和 VBIOS 检查。请连接显示器验证信号。"), target.Device) + "\n" + regName, nil
	}
	mode, err := displayModeForImage(action, target.Device, image)
	if err != nil {
		return "", err
	}
	swap := target.Device != display.Stock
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
	managed, err := hxcore.DisplayManaged()
	if err != nil {
		return "", err
	}
	if err := checkTargetPolicies(dir, target.Device, managed); err != nil {
		return "", err
	}
	if managed {
		err := target.SwitchDPPlus(image, mode)
		switch {
		case errors.Is(err, display.ErrRestoreRequired):
			return "", errors.New(tr("Restore the previous profile with -display-disable first.", "Сначала восстановите предыдущие настройки через -display-disable.", "请先用 -display-disable 还原之前的设置。"))
		case errors.Is(err, display.ErrROMMismatch):
			return "", errors.New(tr("Select the same ROM used for the installed V19.", "Выберите тот же ROM, из которого был создан установленный V19.", "请选择生成当前 V19 时使用的原始 ROM。"))
		case err != nil:
			return "", err
		}
	} else if err := target.Enable(image, mode, func(enabled bool) error {
		value := display.Disabled
		if enabled {
			value = target.Device.Policy()
		}
		return writeVerified(policyPath, []byte(value))
	}); err != nil {
		return "", err
	}
	if mode.IsRTX2070() {
		return fmt.Sprintf(tr(
			"ASUS RTX 2070 software VBIOS installed for DEV_%s. %s\n\nShut down fully, connect a monitor to J1 or J5 and boot through 40HX Unlock. Check PCIe speed under load.",
			"Для DEV_%s установлен программный VBIOS ASUS RTX 2070. %s\n\nПолностью выключите ПК, подключите монитор к J1 или J5 и загрузитесь через 40HX Unlock. Проверьте скорость PCIe под нагрузкой.",
			"已为 DEV_%s 安装 ASUS RTX 2070 软件 VBIOS。%s\n\n请完全关机，将显示器连接至 J1 或 J5，然后通过 40HX Unlock 启动。在负载下检查 PCIe 速率。"), target.Device, displayGSPNotice(mode)), nil
	}
	if mode == display.DPPlusGSP {
		return fmt.Sprintf(tr("J1 DP++ enabled for DEV_%s with GSP requested. Shut down, connect the passive DP to HDMI adapter and boot through 40HX Unlock. Check the picture and running GSP firmware.",
			"Для DEV_%s включён J1 DP++ с запросом на запуск GSP. Выключите ПК, подключите пассивный переходник DP → HDMI и загрузитесь через 40HX Unlock. Проверьте изображение и запуск GSP.",
			"已为 DEV_%s 启用 J1 DP++ 并请求开启 GSP。请关机，连接被动式 DP 转 HDMI 适配器，然后通过 40HX Unlock 启动。请检查显示输出和 GSP 固件运行状态。"), target.Device), nil
	}
	if mode == display.DPPlus {
		return fmt.Sprintf(tr("J1 DP++ enabled for DEV_%s with GSP off. Shut down, connect the passive DP to HDMI adapter and boot through 40HX Unlock.",
			"J1 DP++ включён для DEV_%s, GSP отключён. Выключите ПК, подключите пассивный переходник DP → HDMI и загрузитесь через 40HX Unlock.",
			"已为 DEV_%s 启用 J1 DP++ 并关闭 GSP。请关机，连接被动式 DP 转 HDMI 适配器，然后通过 40HX Unlock 启动。"), target.Device), nil
	}
	if mode == display.V19GSP {
		return fmt.Sprintf(tr("V19 for DEV_%s requests GSP on. Cold-boot through 40HX Unlock and check the display and running GSP firmware.", "V19 для DEV_%s настроен с GSP. Выключите компьютер, загрузитесь через 40HX Unlock и проверьте изображение и запуск GSP.", "已为 DEV_%s 设置 V19 并请求启用 GSP。请关机后通过 40HX Unlock 启动，检查显示输出和 GSP 固件。"), target.Device), nil
	}
	return fmt.Sprintf(tr("Experimental V19 enabled for DEV_%s with GSP off. Cold-boot through 40HX Unlock, then run the display check.", "Экспериментальный V19 включён для DEV_%s, GSP отключён. Выключите компьютер, загрузитесь через 40HX Unlock и запустите проверку видеовыходов.", "已为 DEV_%s 启用实验性 V19 并关闭 GSP。请关机后通过 40HX Unlock 启动，然后检查显示输出。"), target.Device), nil
}

func displayGSPNotice(mode display.Mode) string {
	switch {
	case mode.GSPEnabled():
		return tr("GSP fallback selected (EnableGpuFirmware=1).", "Выбран резервный режим GSP (EnableGpuFirmware=1).", "已选择 GSP 备用模式（EnableGpuFirmware=1）。")
	case mode.ManagesGSP():
		return tr("CPU-RM selected (EnableGpuFirmware=0).", "Выбран режим CPU-RM (EnableGpuFirmware=0).", "已选择 CPU-RM 模式（EnableGpuFirmware=0）。")
	default:
		return tr("GSP settings stay unchanged.", "Настройки GSP останутся без изменений.", "保留现有 GSP 设置。")
	}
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
