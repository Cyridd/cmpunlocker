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
	gen3PolicyFile     = "GEN3.CFG"
	gen3PolicyEnabled  = "CMP40HX_GEN3_V1=1\n"
	gen3PolicyDisabled = "CMP40HX_GEN3_V1=0\n"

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

// applyDevidSwapOption enables or disables optional volatile PCI Device ID
// swap in \EFI\40HX\DEVID.CFG (auto: 36 SM -> 0x1f07 RTX 2070, 34 SM -> 0x1f06
// RTX 2060 SUPER). Requires GEN3 volatile fuse-shadow unlock to be active.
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
			"  [DEVID] Volatile PCI Device ID swap enabled (auto: 36 SM -> RTX 2070 0x1f07, 34 SM -> RTX 2060 SUPER 0x1f06). Cold-reboot, then reinstall the NVIDIA driver for the new ID and press 'Activate PCIe Gen3 now', then reboot once more.",
			"  [DEVID] Временный свап PCI Device ID включён (авто: 36 SM -> RTX 2070 0x1f07, 34 SM -> RTX 2060 SUPER 0x1f06). Выполните холодную перезагрузку, переустановите драйвер NVIDIA под новый ID, нажмите «Включить PCIe Gen3 сейчас» и перезагрузитесь ещё раз.",
			"  [DEVID] 已启用临时 PCI Device ID 切换（自动：36 SM -> RTX 2070 0x1f07，34 SM -> RTX 2060 SUPER 0x1f06）。请冷重启，为新 ID 重新安装 NVIDIA 驱动，点击“立即切换 PCIe Gen3”，然后再重启一次。",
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

func gen3PolicySupported(image []byte) bool {
	var path []byte
	for _, c := range efiDir + "\\" + gen3PolicyFile + "\x00" {
		path = binary.LittleEndian.AppendUint16(path, uint16(c))
	}
	return bytes.Contains(image, path) &&
		bytes.Contains(image, []byte("CMPUNLOCKER-GEN3: POLICY file="))
}

func verifyGen3Images(selected []byte, primary, fallback string) error {
	if !gen3PolicySupported(selected) {
		return errors.New(tr(
			"the selected EFI has no recognized ESP Gen3 policy reader",
			"в выбранном EFI не распознан обработчик файла GEN3.CFG",
			"未识别到所选 EFI 的 GEN3.CFG 读取功能",
		))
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

func setupGen3Task() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to resolve executable path: %w", err)
	}
	abs, _ := filepath.Abs(exe)
	var lastErr string
	for attempt := 1; attempt <= 3; attempt++ {
		out, cerr := hxcore.RunOut("schtasks.exe", "/create", "/tn", hxcore.Gen3TaskName,
			"/tr", fmt.Sprintf("\"%s\" -gen3 -silent", abs),
			"/sc", "onlogon", "/ru", "SYSTEM", "/delay", "0000:15", "/f")
		if cerr == nil {
			fmt.Println(tr(
				"  [Gen3] SYSTEM task registered (15s logon delay, silent): ",
				"  [Gen3] Задача SYSTEM зарегистрирована (задержка 15с при входе, тихо): ",
				"  [Gen3] SYSTEM 任务已注册(登录延迟15s，静默): ",
			) + abs)
			return nil
		}
		lastErr = strings.TrimSpace(out)
		if attempt < 3 {
			time.Sleep(800 * time.Millisecond)
		}
	}
	return fmt.Errorf("Gen3 scheduled task creation failed: %s", lastErr)
}

func removeGen3Task() {
	_, _ = hxcore.RunOut("schtasks.exe", "/delete", "/tn", hxcore.Gen3TaskName, "/f")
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

// applyGen3BootOption enables or disables the volatile pre-OS PCIe Gen3 unlock:
//   - ESP policy file \EFI\40HX\GEN3.CFG (CMP40HX_GEN3_V1=1/0)
//   - NVIDIA RM adapter registry key RMPcieLinkSpeed=0x5 (or cleanup when disabled)
//   - SYSTEM logon task running `40HXInstaller.exe -gen3 -silent` (no third-party driver)
func applyGen3BootOption(enable bool) bool {
	unlock, err := hxcore.LockDisplayPolicy()
	if err != nil {
		fmt.Println("  [Gen3]", err)
		return false
	}
	defer unlock()
	esp := hxcore.MountESP()
	if esp == "" {
		fmt.Println(tr(
			"  [Gen3] cannot mount the ESP to update GEN3.CFG; no setting changed",
			"  [Gen3] не удалось смонтировать ESP для записи GEN3.CFG; настройки не изменены",
			"  [Gen3] 无法挂载 ESP 以更新 GEN3.CFG；未更改任何设置",
		))
		return false
	}
	defer hxcore.UnmountESP(esp)
	if !enable && displayBlocksChange(esp) {
		return false
	}

	if enable {
		selected, _, err := resolveEFIPayload()
		if err == nil {
			err = verifyGen3Images(selected, esp+":"+efiDir+"\\"+efiFile, esp+":"+efiStdDir+"\\"+efiStdF)
		}
		if err != nil {
			fmt.Println("  [Gen3]", err)
			return false
		}
	}

	policy := gen3PolicyDisabled
	if enable {
		policy = gen3PolicyEnabled
	}
	policyPath := esp + ":" + efiDir + "\\" + gen3PolicyFile
	if err := writeVerified(policyPath, []byte(policy)); err != nil {
		fmt.Printf("  [Gen3] EFI policy write/readback failed: %v\n", err)
		return false
	}
	fmt.Printf("  [Gen3] EFI policy %s\\%s: write/readback verified\n", efiDir, gen3PolicyFile)

	if enable {
		if err := hxcore.EnablePcieGen3Registry(); err != nil {
			fmt.Printf("  [Gen3] RMPcieLinkSpeed=0x5 registry update failed: %v\n", err)
			return false
		}
		fmt.Println("  [Gen3] NVIDIA registry RMPcieLinkSpeed=0x5: write/readback verified")
		if err := setupGen3Task(); err != nil {
			fmt.Printf("  [Gen3] warning: %v\n", err)
			fmt.Println("  [Gen3] You can still run `40HXInstaller.exe -gen3` manually after reboot.")
		}
		fmt.Println(tr(
			"  [Gen3] Volatile PCIe Gen3 enabled. Cold-reboot so the EFI unlocks Gen3 before nvlddmkm loads.",
			"  [Gen3] Временная разблокировка PCIe Gen3 включена. Выполните холодную перезагрузку, чтобы EFI открыл Gen3 до загрузки nvlddmkm.",
			"  [Gen3] 已启用临时 PCIe Gen3 解锁。请冷重启，使 EFI 在 nvlddmkm 加载前解锁 Gen3。",
		))
		return true
	}

	if err := hxcore.DisablePcieGen3Registry(); err != nil {
		fmt.Printf("  [Gen3] warning: could not clear RMPcieLinkSpeed: %v\n", err)
	} else {
		fmt.Println("  [Gen3] NVIDIA registry RMPcieLinkSpeed cleared (if installer-managed 0x5)")
	}
	removeGen3Task()
	fmt.Println(tr(
		"  [Gen3] Disabled in GEN3.CFG and logon task removed. Compute unlock is unaffected.",
		"  [Gen3] Отключено в GEN3.CFG, задача автозапуска удалена. Разблокировка вычислений не затронута.",
		"  [Gen3] 已在 GEN3.CFG 中关闭并移除自启任务。算力解锁不受影响。",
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
		fmt.Println("[Gen3] Cannot establish exclusive access; skipping:", err)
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
		fmt.Println("[Gen3] OpenSCManager:", err)
		return false
	}
	defer windows.CloseServiceHandle(scm)
	name, _ := windows.UTF16PtrFromString("nvlddmkm")
	service, err := windows.OpenService(scm, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		fmt.Println("[Gen3] OpenService nvlddmkm:", err)
		return false
	}
	defer windows.CloseServiceHandle(service)
	deadline := time.Now().Add(timeout)
	for {
		var state windows.SERVICE_STATUS
		if err := windows.QueryServiceStatus(service, &state); err != nil {
			fmt.Println("[Gen3] QueryServiceStatus nvlddmkm:", err)
			return false
		}
		if state.CurrentState == windows.SERVICE_RUNNING {
			return true
		}
		if state.CurrentState == windows.SERVICE_STOPPED {
			fmt.Printf("[Gen3] nvlddmkm stopped (Win32=%d service=%d); skipping\n", state.Win32ExitCode, state.ServiceSpecificExitCode)
			return false
		}
		if time.Now().After(deadline) {
			fmt.Printf("[Gen3] nvlddmkm did not reach RUNNING within %s; skipping\n", timeout)
			return false
		}
		fmt.Println("[Gen3] Waiting for nvlddmkm to become ready...")
		time.Sleep(2 * time.Second)
	}
}

// gen3Main queries or activates PCIe Gen3 through nvlddmkm RM controls
// (NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED, 0x20801805) without loading any third-party driver.
func gen3Main(statusOnly bool) bool {
	if !statusOnly {
		owned, release := gen3AcquireSingleInstance()
		if !owned {
			fmt.Println("[Gen3] Another Gen3 instance is already running; skipping")
			return true
		}
		defer release()
		if !waitForNvDriver(60 * time.Second) {
			_ = hxcore.WriteGen3Status("FAILED: nvlddmkm not running")
			return false
		}
	}

	rebootNeeded := false
	if !statusOnly {
		added, err := hxcore.AddMissingPcieGen3Registry()
		if err != nil {
			fmt.Println("[Gen3] RMPcieLinkSpeed:", err)
		}
		if added {
			rebootNeeded = true
			fmt.Println(tr(
				"[Gen3] RMPcieLinkSpeed=0x5 was missing and has been added. Reboot once so the driver picks it up.",
				"[Gen3] Параметр RMPcieLinkSpeed=0x5 отсутствовал и добавлен. Перезагрузитесь, чтобы драйвер его применил.",
				"[Gen3] 缺少 RMPcieLinkSpeed=0x5，现已添加。请重启一次使驱动生效。",
			))
		}
	}

	if regVal, ok := hxcore.PcieLinkSpeedRegistrySetting(); ok {
		fmt.Printf("[Gen3] registry RMPcieLinkSpeed=0x%x\n", regVal)
	} else {
		fmt.Println("[Gen3] registry RMPcieLinkSpeed is absent (run `40HXInstaller.exe -gen3-enable` before reboot)")
	}

	if statusOnly {
		gpus, trErrs := hxcore.QueryRmGPUs()
		if len(gpus) == 0 {
			fmt.Println("[Gen3] No NVIDIA CMP 40HX found via nvlddmkm RM escapes.")
			for _, e := range trErrs {
				fmt.Println("  transport:", e)
			}
			return false
		}
		for _, g := range gpus {
			fmt.Printf("[Gen3] %04x:%02x:%02x.0 (gpu_id=0x%x via %s): cur=Gen%d x%d max=Gen%d x%d BAR1=%d MiB (%s)\n",
				g.Domain, g.Bus, g.Slot, g.GpuID, g.Transport,
				g.Link.CurSpeed, g.Link.CurWidth, g.Link.MaxSpeed, g.Link.MaxWidth, g.RebarSizeMB, g.Link.GenInfoString())
		}
		return true
	}

	found, trained, trErrs, err := hxcore.TrainPcieGen3(func(format string, args ...any) {
		fmt.Printf(format, args...)
	})
	if found == 0 {
		msg := "No NVIDIA CMP 40HX found via nvlddmkm RM escapes"
		fmt.Println("[Gen3]", msg)
		for _, e := range trErrs {
			fmt.Println("  transport:", e)
		}
		_ = hxcore.WriteGen3Status("FAILED: " + msg)
		return false
	}
	if err != nil {
		fmt.Printf("[Gen3] FAILED: %v\n", err)
		status := "FAILED: " + err.Error()
		if rebootNeeded {
			status += " (RMPcieLinkSpeed=0x5 was just added: reboot once)"
		}
		_ = hxcore.WriteGen3Status(status)
		return false
	}
	summary := fmt.Sprintf("SUCCESS: %d/%d CMP 40HX GPU(s) trained to PCIe Gen3 (8.0 GT/s)", trained, found)
	fmt.Println("[Gen3]", summary)
	_ = hxcore.WriteGen3Status(summary)
	return true
}
