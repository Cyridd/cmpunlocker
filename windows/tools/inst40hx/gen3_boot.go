package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	hxcore "40hxcore"
	"golang.org/x/sys/windows"
)

const (
	devidPolicyFile     = "DEVID.CFG"
	devidPolicyEnabled  = "CMP40HX_DEVID_SWAP_V1=1\n"
	devidPolicyDisabled = "CMP40HX_DEVID_SWAP_V1=0\n"
)

func devidPolicySupported(image []byte) bool {
	var path []byte
	for _, c := range efiDir + "\\" + devidPolicyFile + "\x00" {
		path = binary.LittleEndian.AppendUint16(path, uint16(c))
	}
	return bytes.Contains(image, path) &&
		bytes.Contains(image, []byte("CMPUNLOCKER-DEVID: POLICY file="))
}

func verifyDevidImages(selected []byte, primary, fallback string) error {
	if !devidPolicySupported(selected) {
		return errors.New(tr(
			"the selected EFI has no recognized ESP DEVID.CFG policy reader",
			"в выбранном EFI не распознан обработчик файла DEVID.CFG",
			"未识别到所选 EFI 的 DEVID.CFG 读取功能",
		))
	}
	return verifyFuseImages(selected, primary, fallback)
}

// applyDevidSwapOption enables or disables optional volatile PCI Device ID
// swap in \EFI\40HX\DEVID.CFG (auto: 36 SM -> 0x1f07 RTX 2070, 34 SM -> 0x1f06
// RTX 2060 SUPER). The FULL EFI applies the swap during the Fuse stage.
func applyDevidSwapOption(enable bool) bool {
	unlock, err := hxcore.LockDisplayPolicy()
	if err != nil {
		fmt.Println("  [DEVID]", err)
		return false
	}
	defer unlock()
	esp := hxcore.MountESP()
	if esp == "" {
		fmt.Println(tr(
			"  [DEVID] cannot mount the ESP to update DEVID.CFG; no setting changed",
			"  [DEVID] не удалось смонтировать ESP для записи DEVID.CFG; настройки не изменены",
			"  [DEVID] 无法挂载 ESP 以更新 DEVID.CFG；未更改任何设置",
		))
		return false
	}
	defer hxcore.UnmountESP(esp)
	if displayBlocksChange(esp) {
		return false
	}

	if enable {
		selected, _, err := resolveEFIPayload()
		if err == nil {
			err = verifyDevidImages(selected, esp+":"+efiDir+"\\"+efiFile, esp+":"+efiStdDir+"\\"+efiStdF)
		}
		if err != nil {
			fmt.Println("  [DEVID]", err)
			return false
		}
	}

	policy := devidPolicyDisabled
	if enable {
		policy = devidPolicyEnabled
	}
	policyPath := esp + ":" + efiDir + "\\" + devidPolicyFile
	if err := writeVerified(policyPath, []byte(policy)); err != nil {
		fmt.Printf("  [DEVID] EFI policy write/readback failed: %v\n", err)
		return false
	}
	fmt.Printf("  [DEVID] EFI policy %s\\%s: write/readback verified\n", efiDir, devidPolicyFile)
	if enable {
		fmt.Println(tr(
			"  [DEVID] Swap enabled (36 SM → RTX 2070, 34 SM → RTX 2060 SUPER). Shut down fully. Power on through 40HX Unlock, install the NVIDIA driver for the new ID and run -gen3-enable or -gen2-enable for Gen2 only. Shut down fully again, then boot through 40HX Unlock and check -gen3-status.",
			"  [DEVID] Смена ID включена (36 SM → RTX 2070, 34 SM → RTX 2060 SUPER). Полностью выключите ПК. Загрузитесь через 40HX Unlock, установите драйвер NVIDIA для нового ID и выполните -gen3-enable или -gen2-enable для режима Gen2. Снова полностью выключите ПК, загрузитесь через 40HX Unlock и проверьте -gen3-status.",
			"  [DEVID] 已启用 ID 切换（36 SM → RTX 2070，34 SM → RTX 2060 SUPER）。请完全关机，通过 40HX Unlock 启动，安装新 ID 对应的 NVIDIA 驱动并运行 -gen3-enable 或 -gen2-enable（仅 Gen2）。再次完全关机，通过 40HX Unlock 启动，再运行 -gen3-status 检查。",
		))
	} else {
		fmt.Println(tr(
			"  [DEVID] Volatile PCI Device ID swap disabled in DEVID.CFG (stock 0x1f0b retained).",
			"  [DEVID] Временный свап PCI Device ID отключён в DEVID.CFG (сохраняется стоковый 0x1f0b).",
			"  [DEVID] 已在 DEVID.CFG 中关闭临时 PCI Device ID 切换（保持原生 0x1f0b）。",
		))
	}
	return true
}

func fuseImageError() error {
	return errors.New(tr(
		"Select the current FULL EFI with Fuse. If you use a signed EFI, sign the new FULL image and update the signed copy.",
		"Выберите актуальный FULL EFI со стадией Fuse. Если используете подписанный EFI, подпишите новый FULL и обновите подписанную копию.",
		"请选择包含 Fuse 阶段的新版 FULL EFI。如使用签名 EFI，请对新版 FULL 映像签名并更新签名副本。",
	))
}

func verifyInstalledFuse(esp string) error {
	selected, _, err := resolveEFIPayload()
	if err != nil {
		return err
	}
	return verifyFuseImages(selected, esp+":"+efiDir+"\\"+efiFile, esp+":"+efiStdDir+"\\"+efiStdF)
}

func verifyFuseImages(selected []byte, primary, fallback string) error {
	if !fuseStageSupported(selected) {
		return fuseImageError()
	}
	for _, path := range []string{primary, fallback} {
		image, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf(tr(
				"cannot read EFI %s: %w",
				"не удалось прочитать EFI %s: %w",
				"无法读取 EFI %s: %w",
			), path, err)
		}
		if !bytes.Equal(image, selected) {
			return fmt.Errorf(tr(
				"EFI at %s differs from the selected image; re-run install to update the EFI first",
				"EFI по пути %s отличается от выбранного образа; сначала обновите EFI через установку",
				"%s 处的 EFI 与所选映像不一致；请先重新安装以更新 EFI",
			), path)
		}
	}
	return nil
}

func setupPCIeTask(target uint32) error {
	action := "-gen3"
	if target == 2 {
		action = "-gen2-only"
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to resolve executable path: %w", err)
	}
	abs, _ := filepath.Abs(exe)
	var lastErr string
	for attempt := 1; attempt <= 3; attempt++ {
		out, cerr := hxcore.RunOut("schtasks.exe", "/create", "/tn", hxcore.Gen3TaskName,
			"/tr", fmt.Sprintf("\"%s\" %s -silent", abs, action),
			"/sc", "onlogon", "/ru", "SYSTEM", "/delay", "0000:15", "/f")
		if cerr == nil {
			if currentPCIeTask() != target {
				return fmt.Errorf("cannot verify Gen%d logon task", target)
			}
			fmt.Println(tr(
				"  [PCIe] SYSTEM task registered (15s logon delay, silent): ",
				"  [PCIe] Задача SYSTEM зарегистрирована (задержка 15с при входе, тихо): ",
				"  [PCIe] SYSTEM 任务已注册(登录延迟15s，静默): ",
			) + abs + " " + action)
			return nil
		}
		lastErr = strings.TrimSpace(out)
		if attempt < 3 {
			time.Sleep(800 * time.Millisecond)
		}
	}
	return fmt.Errorf("PCIe scheduled task creation failed: %s", lastErr)
}

// removeLegacyGen2Artifacts cleans up obsolete BYOVD Gen2 tasks, Run key,
// and kernel driver services/files when upgrading from an older install.
func removeLegacyGen2Artifacts() {
	for _, tn := range []string{"40HXGen2", "40HX PCIe Gen2 Bring-up", "40HXGen2Retry", "40HXGspEnsure"} {
		_, _ = hxcore.RunOut("schtasks.exe", "/delete", "/tn", tn, "/f")
	}
	hxcore.UninstallRunKey()
	hxcore.UninstallDriverServices()
	hxcore.UninstallDriverFiles()
}

// Windows can request a link speed independently of the mandatory FULL Fuse stage.
func configureWindowsPCIe(target uint32) bool {
	owned, release := gen3AcquireSingleInstance()
	if !owned {
		fmt.Println("[PCIe] Another PCIe operation is running")
		return false
	}
	defer release()
	unlock, err := hxcore.LockDisplayPolicy()
	if err != nil {
		fmt.Println("  [PCIe]", err)
		return false
	}
	defer unlock()
	if target != 0 {
		esp := hxcore.MountESP()
		if esp == "" {
			fmt.Println(tr(
				"  [PCIe] Cannot mount the ESP to verify the installed EFI.",
				"  [PCIe] Не удалось подключить ESP для проверки установленного EFI.",
				"  [PCIe] 无法挂载 ESP 以验证已安装的 EFI。",
			))
			return false
		}
		defer hxcore.UnmountESP(esp)
		if err := verifyInstalledFuse(esp); err != nil {
			fmt.Println("  [PCIe]", err)
			return false
		}
		if target == 2 {
			// Remove a stale Gen3 action first so a failed replacement cannot
			// leave it armed at the next sign-in.
			if err := removeGen3Task(hxcore.RunOut); err != nil {
				fmt.Println("[Gen2]", err)
				return false
			}
			if err := hxcore.DisablePcieGen3Registry(); err != nil {
				fmt.Println("[Gen2]", err)
				return false
			}
			if err := setupPCIeTask(2); err != nil {
				fmt.Println("[Gen2]", err)
				return false
			}
			fmt.Println(tr("[Gen2] Logon task set to Gen2 only. Power off before the next boot.", "[Gen2] Задача входа запросит только Gen2. Полностью выключите компьютер.", "[Gen2] 登录任务仅请求 Gen2，请完全关机。"))
			return true
		}
		if err := hxcore.EnablePcieGen3Registry(); err != nil {
			fmt.Printf("  [Gen3] RMPcieLinkSpeed=0x5 registry update failed: %v\n", err)
			return false
		}
		fmt.Println("  [Gen3] NVIDIA registry RMPcieLinkSpeed=0x5: write/readback verified")
		if err := setupPCIeTask(3); err != nil {
			fmt.Printf("  [Gen3] warning: %v\n", err)
			fmt.Println("  [Gen3] You can still run `40HXInstaller.exe -gen3` manually after a full shutdown and boot through 40HX Unlock.")
			return false
		}
		fmt.Println(tr(
			"  [Gen3] Windows policy set. Shut down fully, then power on and select 40HX Unlock.",
			"  [Gen3] Windows настроена. Полностью выключите ПК, затем включите его и выберите 40HX Unlock.",
			"  [Gen3] 已设置 Windows 策略。请完全关机，再开机并选择 40HX Unlock。",
		))
		return true
	}

	regErr := hxcore.DisablePcieGen3Registry()
	if regErr != nil {
		fmt.Printf("  [Gen3] warning: could not clear RMPcieLinkSpeed: %v\n", regErr)
	} else {
		fmt.Println("  [Gen3] NVIDIA registry RMPcieLinkSpeed cleared (if installer-managed 0x5)")
	}
	if err := removeGen3Task(hxcore.RunOut); err != nil {
		fmt.Println("  [PCIe]", err)
		return false
	}
	if regErr != nil {
		return false
	}
	fmt.Println(tr(
		"  [Gen3] Windows cleanup finished. The FULL EFI still runs the Fuse stage.",
		"  [Gen3] Очистка настроек Windows завершена. Стадия Fuse в FULL EFI остаётся активной.",
		"  [Gen3] Windows 设置清理完毕。FULL EFI 仍会执行 Fuse 阶段。",
	))
	return true
}

func gen3AcquireSingleInstance() (bool, func()) {
	name, _ := windows.UTF16PtrFromString(`Global\40HXGen3SingleInstance`)
	h, err := windows.CreateMutex(nil, false, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		_ = windows.CloseHandle(h)
		return false, nil
	}
	if err != nil {
		fmt.Println("[PCIe] Cannot establish exclusive access; skipping:", err)
		return false, nil
	}
	return true, func() {
		_ = windows.CloseHandle(h)
	}
}

// waitForNvDriver waits until nvlddmkm reports SERVICE_RUNNING via SCM.
func waitForNvDriver(timeout time.Duration) bool {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		fmt.Println("[PCIe] OpenSCManager:", err)
		return false
	}
	defer windows.CloseServiceHandle(scm)
	name, _ := windows.UTF16PtrFromString("nvlddmkm")
	service, err := windows.OpenService(scm, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		fmt.Println("[PCIe] OpenService nvlddmkm:", err)
		return false
	}
	defer windows.CloseServiceHandle(service)
	deadline := time.Now().Add(timeout)
	for {
		var state windows.SERVICE_STATUS
		if err := windows.QueryServiceStatus(service, &state); err != nil {
			fmt.Println("[PCIe] QueryServiceStatus nvlddmkm:", err)
			return false
		}
		if state.CurrentState == windows.SERVICE_RUNNING {
			return true
		}
		if state.CurrentState == windows.SERVICE_STOPPED {
			fmt.Printf("[PCIe] nvlddmkm stopped (Win32=%d service=%d); skipping\n", state.Win32ExitCode, state.ServiceSpecificExitCode)
			return false
		}
		if time.Now().After(deadline) {
			fmt.Printf("[PCIe] nvlddmkm did not reach RUNNING within %s; skipping\n", timeout)
			return false
		}
		fmt.Println("[PCIe] Waiting for nvlddmkm to become ready...")
		time.Sleep(2 * time.Second)
	}
}

func resumePCIe(bdf string) bool {
	owned, release := gen3AcquireSingleInstance()
	if !owned {
		fmt.Println("[PCIe] Another PCIe operation is running")
		return false
	}
	defer release()
	if err := hxcore.ResumePCIe(bdf); err != nil {
		fmt.Println("[PCIe]", err)
		return false
	}
	fmt.Println("[PCIe] Cleared pause for", bdf, "without requesting a speed change")
	return true
}

// A zero target only reads the negotiated link and existing recovery state.
func pcieMain(target uint32, delay time.Duration) bool {
	statusOnly := target == 0
	pauses := hxcore.PCIePauses()
	for _, reason := range pauses {
		fmt.Println("[PCIe]", reason)
	}
	if !statusOnly {
		owned, release := gen3AcquireSingleInstance()
		if !owned {
			fmt.Println("[PCIe] Another PCIe operation is running")
			return false
		}
		defer release()
		if !waitForNvDriver(60 * time.Second) {
			_ = hxcore.WriteGen3Status("FAILED: nvlddmkm not running")
			return false
		}
	}

	rebootNeeded := false
	if target == 3 && len(pauses) == 0 && hxcore.ScheduledPCIeTarget("") != 2 {
		added, err := hxcore.AddMissingPcieGen3Registry()
		if err != nil {
			fmt.Println("[PCIe] RMPcieLinkSpeed:", err)
		}
		if added {
			rebootNeeded = true
			fmt.Println(tr(
				"[PCIe] RMPcieLinkSpeed=0x5 was missing and has been added. Shut down fully and boot through 40HX Unlock to apply it.",
				"[PCIe] Параметр RMPcieLinkSpeed=0x5 отсутствовал и добавлен. Полностью выключите ПК и загрузитесь через 40HX Unlock, чтобы драйвер его применил.",
				"[PCIe] 缺少 RMPcieLinkSpeed=0x5，现已添加。请完全关机，再通过 40HX Unlock 启动使设置生效。",
			))
		}
	}

	if regVal, ok := hxcore.PcieLinkSpeedRegistrySetting(); ok {
		fmt.Printf("[PCIe] registry RMPcieLinkSpeed=0x%x\n", regVal)
	} else {
		fmt.Println("[PCIe] registry RMPcieLinkSpeed is absent")
	}

	if statusOnly {
		scheduled := hxcore.ScheduledPCIeTarget("")
		fmt.Println("[PCIe] Logon task target (0 = unavailable):", scheduled)
		gpus, trErrs := hxcore.QueryRmGPUs()
		if len(gpus) == 0 {
			fmt.Println("[PCIe] No NVIDIA CMP 40HX found via nvlddmkm RM escapes.")
			for _, e := range trErrs {
				fmt.Println("  transport:", e)
			}
			return false
		}
		last := hxcore.ReadGen3Status()
		for _, g := range gpus {
			bdf := fmt.Sprintf("%04x:%02x:%02x.0", g.Domain, g.Bus, g.Slot)
			fmt.Printf("[PCIe] %s (gpu_id=0x%x via %s): cur=Gen%d x%d max=Gen%d x%d BAR1=%d MiB (%s)\n",
				bdf, g.GpuID, g.Transport,
				g.Link.CurSpeed, g.Link.CurWidth, g.Link.MaxSpeed, g.Link.MaxWidth, g.RebarSizeMB, g.Link.GenInfoString())
			if scheduled == 2 || len(pauses) != 0 {
				continue
			}
			if g.Link.MissingGen3() {
				fmt.Println("[PCIe]", hxcore.Gen3PowerOffHint())
			} else if hint := g.Link.Gen3DisplayHint(last, bdf); hint != "" {
				fmt.Println("[PCIe]", hint)
			}
		}
		return true
	}

	found, trained, trErrs, err := hxcore.TrainPCIe(target, delay, func(format string, args ...any) {
		fmt.Printf(format, args...)
	})
	if found == 0 && err == nil {
		msg := "No NVIDIA CMP 40HX found via nvlddmkm RM escapes"
		fmt.Println("[PCIe]", msg)
		for _, e := range trErrs {
			fmt.Println("  transport:", e)
		}
		_ = hxcore.WriteGen3Status("FAILED: " + msg)
		return false
	}
	if err != nil {
		fmt.Printf("[PCIe] FAILED: %v\n", err)
		for _, reason := range hxcore.PCIePauses() {
			fmt.Println("[PCIe]", reason)
		}
		status := "FAILED: " + strings.ReplaceAll(err.Error(), "\nGPU ", "\nFAILED: GPU ")
		if rebootNeeded {
			status += " (RMPcieLinkSpeed=0x5 was just added, shut down fully and boot through 40HX Unlock)"
		}
		_ = hxcore.WriteGen3Status(status)
		return false
	}
	summary := fmt.Sprintf("SUCCESS: %d/%d CMP 40HX GPU(s) reached PCIe Gen%d or higher", trained, found, target)
	fmt.Println("[PCIe]", summary)
	_ = hxcore.WriteGen3Status(summary)
	return true
}
