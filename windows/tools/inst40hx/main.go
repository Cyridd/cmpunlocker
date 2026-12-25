// CMP 40HX Windows Unlock Installer (driverless: Rust EFI + nvlddmkm RM Gen3).
//
// Embeds only 40HXUNLK.EFI — no third-party BYOVD kernel drivers (WinRing0 /
// ThrottleStop) are shipped, deployed, or loaded.
//
// Default installation:
//  1. Deploys 40HXUNLK.EFI to \EFI\40HX\40HXUNLK.EFI and \EFI\Boot\bootx64.efi
//     (with verified backup of any existing bootx64.efi). Volatile PCIe Gen3
//     unlock is enabled by default in 40HXUNLK.EFI.
//  2. Registers the "40HX Unlock" firmware boot entry.
//  3. Sets RMPcieLinkSpeed = 0x5 (DWORD) on the hardware-bound CMP 40HX key
//     and registers the SYSTEM logon task "40HX PCIe Gen3 Bring-up" calling
//     `40HXInstaller.exe -gen3 -silent` (NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED).
//  4. Cleans up any legacy BYOVD Gen2 tasks/drivers from older installs.
package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unsafe"

	hxcore "40hxcore"
	"golang.org/x/sys/windows"
)

//go:embed embed/*
var embedded embed.FS

const (
	gpuVenDev         = "VEN_10DE&DEV_1F0B"
	efiDir            = "\\EFI\\40HX"
	efiFile           = "40HXUNLK.EFI"
	bootDesc          = "40HX Unlock"
	rebarPolicyFile   = "REBAR.CFG"
	efiStdDir         = "\\EFI\\Boot"
	efiStdF           = "bootx64.efi"
	efiBakExt         = ".40hx.bak"
	efiPayloadFlag    = "-efi"
	signedSidecarName = "40HXUNLK.signed.efi"
)

func main() {
	initLanguage()
	setupLog("40HX_installer.log")
	normalizeEFIArg()
	if len(os.Args) > 2 && (os.Args[1] == displayStock || os.Args[1] == displaySwap) && !strings.HasPrefix(os.Args[2], "-") {
		if path, err := filepath.Abs(os.Args[2]); err == nil {
			os.Args[2] = path
		}
	}

	if len(os.Args) <= 1 || (len(os.Args) == 2 && os.Args[1] == "-elevated") {
		runGUI()
		return
	}

	needAdmin := true
	switch os.Args[1] {
	case "-gen3-status", "-status", "-h", "-help", "--help":
		needAdmin = false
	}

	if needAdmin && !isAdmin() {
		if hasArg("-elevated") {
			msgbox(tr("40HX Installer", "Установщик 40HX", "40HX 安装器"),
				tr("Elevation failed: this account cannot obtain administrator rights.\nRight-click this program -> Run as administrator.",
					"Не удалось повысить права: у этой учётной записи нет прав администратора.\nЩёлкните программу правой кнопкой -> Запуск от имени администратора.",
					"提权失败：当前账户无法获得管理员权限。\n请右键本程序 -> 以管理员身份运行。"),
				mbIconError)
			return
		}
		selfElevate()
		return
	}

	switch os.Args[1] {
	case "-gen3":
		if !gen3Main(false) {
			os.Exit(1)
		}
		return
	case "-gen3-status":
		if !gen3Main(true) {
			os.Exit(1)
		}
		return
	case "-gen3-enable":
		if !applyGen3BootOption(true) {
			os.Exit(1)
		}
		return
	case "-gen3-disable":
		if !applyGen3BootOption(false) {
			os.Exit(1)
		}
		return
	case displayStock, displaySwap, displayOff, displayStatus:
		var image []byte
		if os.Args[1] == displayStock || os.Args[1] == displaySwap {
			path := ""
			if len(os.Args) > 2 && !strings.HasPrefix(os.Args[2], "-") {
				path = os.Args[2]
			}
			var err error
			image, err = readDisplayImage(path)
			if err != nil {
				reportDisplay("", err)
				os.Exit(1)
			}
		}
		if !reportDisplay(displayOption(os.Args[1], image)) {
			os.Exit(1)
		}
		return
	case "-devid-swap":
		if !applyDevidSwapOption(true) {
			os.Exit(1)
		}
		return
	case "-nodevid-swap":
		if !applyDevidSwapOption(false) {
			os.Exit(1)
		}
		return
	case "-task":
		regTaskOnly()
		return
	case "-rebar":
		if !applyRebarLoadOption(true) {
			os.Exit(1)
		}
		return
	case "-norebar":
		if !applyRebarLoadOption(false) {
			os.Exit(1)
		}
		return
	case "-uninstall":
		uninstall()
		return
	case "-status":
		status()
		return
	case "-h", "-help", "--help":
		printHelp()
		return
	}

	install()
}

func regTaskOnly() {
	if !isAdmin() {
		fmt.Println(tr("[!] Registering the scheduled task requires administrator rights.", "[!] Для регистрации задачи планировщика нужны права администратора.", "[!] 注册计划任务需要管理员权限。"))
		os.Exit(1)
	}
	if err := hxcore.EnablePcieGen3Registry(); err != nil {
		fmt.Println("[!] RMPcieLinkSpeed=0x5:", err)
	}
	if err := setupGen3Task(); err != nil {
		fmt.Println("[!]", err)
		msgbox(tr("40HX Installer", "Установщик 40HX", "40HX 安装器"),
			tr("Gen3 logon-autostart task registration failed:\n", "Не удалось зарегистрировать задачу автозапуска Gen3 при входе:\n", "Gen3 登录自启任务注册失败:\n")+err.Error(),
			mbIconError)
		os.Exit(1)
	}
	msgbox(tr("40HX Installer", "Установщик 40HX", "40HX 安装器"),
		tr("The PCIe Gen3 logon task is registered and RMPcieLinkSpeed=0x5 is set.", "Задача автозапуска PCIe Gen3 зарегистрирована, RMPcieLinkSpeed=0x5 установлен.", "PCIe Gen3 登录任务已注册，已写入 RMPcieLinkSpeed=0x5。"),
		mbIconInfo)
}

func selfElevate() {
	exe, _ := os.Executable()
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString(exe)
	args := append([]string{}, os.Args[1:]...)
	args = append(args, "-elevated")
	params, _ := syscall.UTF16PtrFromString(hxcore.JoinWindowsArgs(args))
	r, _, _ := procShellExecuteW.Call(0,
		uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)),
		uintptr(unsafe.Pointer(params)), 0, 1)
	if r <= 32 {
		msgbox(tr("40HX Installer", "Установщик 40HX", "40HX 安装器"),
			fmt.Sprintf(tr("Elevation failed (error code %d).\nRight-click this program -> Run as administrator.",
				"Не удалось повысить права (код ошибки %d).\nЩёлкните программу правой кнопкой -> Запуск от имени администратора.",
				"提权失败(错误码 %d)。\n请右键本程序 -> 以管理员身份运行。"), r),
			mbIconError)
	}
	os.Exit(0)
}

var (
	procShellExecuteW = syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")
	procMsgBoxW       = syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")
	procCreateMutex   = syscall.NewLazyDLL("kernel32.dll").NewProc("CreateMutexW")
)

const (
	mbIconInfo  = 0x40
	mbIconError = 0x10
	mbIconWarn  = 0x30
	mbYesNo     = 0x04
)

func msgbox(title, text string, icon uint) {
	if hasArg("-y") || hasArg("-silent") {
		return
	}
	t, _ := syscall.UTF16PtrFromString(title)
	b, _ := syscall.UTF16PtrFromString(text)
	procMsgBoxW.Call(0, uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(t)), uintptr(icon))
}

func msgboxYesNo(title, text string) bool {
	if hasArg("-y") {
		return true
	}
	if hasArg("-silent") {
		return false
	}
	t, _ := syscall.UTF16PtrFromString(title)
	b, _ := syscall.UTF16PtrFromString(text)
	r, _, _ := procMsgBoxW.Call(0, uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(t)), uintptr(mbYesNo|mbIconInfo))
	return r == 6
}

func setupLog(defName string) {
	p := filepath.Join(os.TempDir(), defName)
	if i := argIndex("-log"); i >= 0 && i+1 < len(os.Args) {
		p = os.Args[i+1]
	}
	if f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC|os.O_SYNC, 0o644); err == nil {
		os.Stdout = f
		os.Stderr = f
		fmt.Fprintf(f, "==== 40HX tool %s ====\n", time.Now().Format("2006-01-02 15:04:05"))
	}
}

func AttachLogSink(w io.Writer) {
	r, pw, err := os.Pipe()
	if err != nil {
		return
	}
	orig := os.Stdout
	os.Stdout = pw
	os.Stderr = pw
	go func() {
		defer r.Close()
		br := bufio.NewReader(r)
		for {
			line, rerr := br.ReadString('\n')
			if len(line) > 0 {
				b := []byte(line)
				_, _ = orig.Write(b)
				_, _ = w.Write(b)
			}
			if rerr != nil {
				return
			}
		}
	}()
}

func lockOnce(name string) func() {
	n, _ := syscall.UTF16PtrFromString(name)
	h, _, e := procCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(n)))
	if h == 0 {
		return nil
	}
	if e == syscall.ERROR_ALREADY_EXISTS {
		_ = syscall.CloseHandle(syscall.Handle(h))
		return nil
	}
	return func() { _ = syscall.CloseHandle(syscall.Handle(h)) }
}

func hasArg(name string) bool {
	for _, a := range os.Args {
		if a == name {
			return true
		}
	}
	return false
}

func argIndex(name string) int {
	for i, a := range os.Args {
		if a == name {
			return i
		}
	}
	return -1
}

func printHelp() {
	fmt.Println(tr("CMP 40HX Windows Unlock Installer (driverless)", "Установщик разблокировки CMP 40HX для Windows (без сторонних драйверов)", "CMP 40HX Windows 解锁安装工具 (无第三方内核驱动)"))
	fmt.Println(tr("  Usage: 40HXInstaller.exe              # open GUI (or install)", "  Использование: 40HXInstaller.exe              # открыть GUI", "  用法: 40HXInstaller.exe              # 打开 GUI"))
	fmt.Println(tr("         40HXInstaller.exe -y           # unattended install (EFI + Gen3 + task)", "         40HXInstaller.exe -y           # автоматическая установка (EFI + Gen3 + задача)", "        40HXInstaller.exe -y           # 静默安装 (EFI + Gen3 + 任务)"))
	fmt.Println(tr("         40HXInstaller.exe -gen3        # activate PCIe Gen3 via nvlddmkm RM", "         40HXInstaller.exe -gen3        # переключить PCIe на Gen3 через RM nvlddmkm", "        40HXInstaller.exe -gen3        # 通过 nvlddmkm RM 切换至 PCIe Gen3"))
	fmt.Println(tr("         40HXInstaller.exe -gen3-status # read-only PCIe link status via RM", "         40HXInstaller.exe -gen3-status # статус PCIe через RM (только чтение)", "        40HXInstaller.exe -gen3-status # 通过 RM 只读查询 PCIe 状态"))
	fmt.Println(tr("         40HXInstaller.exe -gen3-enable # enable GEN3.CFG + RMPcieLinkSpeed=0x5 + logon task", "         40HXInstaller.exe -gen3-enable # включить GEN3.CFG + RMPcieLinkSpeed=0x5 + задачу", "        40HXInstaller.exe -gen3-enable # 启用 GEN3.CFG + RMPcieLinkSpeed=0x5 + 登录任务"))
	fmt.Println(tr("         40HXInstaller.exe -gen3-disable# disable Gen3 opt-in and clean task/registry", "         40HXInstaller.exe -gen3-disable# отключить Gen3 и очистить реестр/задачу", "        40HXInstaller.exe -gen3-disable# 关闭 Gen3 并清理注册表/任务"))
	fmt.Println("         40HXInstaller.exe -display-enable <v19.bin>       #", tr("experimental ASUS display, GSP off", "экспериментальные видеовыходы ASUS, GSP выкл.", "实验性 ASUS 显示输出，关闭 GSP"))
	fmt.Println("         40HXInstaller.exe -display-enable-swap <v19.bin>  #", tr("active 1F06/1F07 driver only", "только с работающим драйвером 1F06/1F07", "仅适用于已启动的 1F06/1F07 驱动"))
	fmt.Println("         40HXInstaller.exe -display-status                 #", tr("check EFI, driver and V19 without a monitor", "проверить EFI, драйвер и V19 без монитора", "无需显示器即可检查 EFI、驱动和 V19"))
	fmt.Println("         40HXInstaller.exe -display-disable                #", tr("restore display settings", "вернуть настройки видеовыходов", "还原显示设置"))
	fmt.Println(tr("         40HXInstaller.exe -devid-swap  # enable auto DEVID swap (36 SM->RTX 2070, 34 SM->RTX 2060S)", "         40HXInstaller.exe -devid-swap  # включить авто-свап DEVID (36 SM->RTX 2070, 34 SM->RTX 2060S)", "        40HXInstaller.exe -devid-swap  # 启用自动 DEVID 切换 (36 SM->RTX 2070, 34 SM->RTX 2060S)"))
	fmt.Println(tr("         40HXInstaller.exe -nodevid-swap# disable DEVID swap (keep stock 10de:1f0b)", "         40HXInstaller.exe -nodevid-swap# отключить свап DEVID (оставить стоковый 10de:1f0b)", "        40HXInstaller.exe -nodevid-swap# 关闭 DEVID 切换 (保持原生 10de:1f0b)"))
	fmt.Println(tr("         40HXInstaller.exe -rebar       # opt into experimental ReBAR (8 GB BAR1)", "         40HXInstaller.exe -rebar       # включить экспериментальный ReBAR (BAR1 8 ГБ)", "        40HXInstaller.exe -rebar       # 启用实验性 ReBAR (8 GB BAR1)"))
	fmt.Println(tr("         40HXInstaller.exe -norebar     # disable ReBAR", "         40HXInstaller.exe -norebar     # отключить ReBAR", "        40HXInstaller.exe -norebar     # 关闭 ReBAR"))
	fmt.Println(tr("         40HXInstaller.exe -status      # show unlock, PCIe and CUDA compute status", "         40HXInstaller.exe -status      # показать статус разблокировки, PCIe и CUDA", "        40HXInstaller.exe -status      # 显示解锁、PCIe 与 CUDA 算力状态"))
	fmt.Println(tr("         40HXInstaller.exe -uninstall   # uninstall all components (including legacy Gen2)", "         40HXInstaller.exe -uninstall   # удалить все компоненты (включая старый Gen2)", "        40HXInstaller.exe -uninstall   # 卸载全部组件(含旧版 Gen2 残留)"))
	fmt.Println(tr("         40HXInstaller.exe -efi <path>  # deploy a custom signed 40HXUNLK.EFI (Secure Boot)", "         40HXInstaller.exe -efi <путь>  # установить подписанный 40HXUNLK.EFI (Secure Boot)", "        40HXInstaller.exe -efi <路径>  # 部署自定义签名的 40HXUNLK.EFI (Secure Boot)"))
	fmt.Println(tr("         40HXInstaller.exe -lang en|ru|zh", "         40HXInstaller.exe -lang en|ru|zh", "        40HXInstaller.exe -lang en|ru|zh"))
}

func isAdmin() bool {
	var t windows.Token
	err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &t)
	if err == nil {
		defer t.Close()
		var e uint32
		var n uint32
		if err = windows.GetTokenInformation(t, windows.TokenElevation,
			(*byte)(unsafe.Pointer(&e)), uint32(unsafe.Sizeof(e)), &n); err == nil && e != 0 {
			return true
		}
	}
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_ALL_ACCESS)
	if err == nil {
		windows.CloseServiceHandle(scm)
		return true
	}
	return false
}

func setGspDisabled() error {
	if !hxcore.FirmwareIsLegacy() {
		esp := hxcore.MountESP()
		if esp == "" {
			return errors.New(tr("Cannot check the deployed EFI before disabling GSP", "Не удалось проверить установленный EFI перед отключением GSP", "关闭 GSP 前无法检查已部署的 EFI"))
		}
		defer hxcore.UnmountESP(esp)
		path := esp + ":" + efiDir + "\\" + efiFile
		if _, err := os.Stat(path); err == nil && !efiFileCurrent(path) {
			return errors.New(tr("Update Compute EFI before selecting Disable GSP", "Обновите compute EFI перед отключением GSP", "请先更新算力 EFI，再关闭 GSP"))
		} else if err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return hxcore.DisableGsp()
}

func efiFileCurrent(path string) bool {
	want, _, err := resolveEFIPayload()
	if err != nil || len(want) == 0 {
		return false
	}
	got, err := os.ReadFile(path)
	return err == nil && bytes.Equal(got, want)
}

func resolveEFIPayload() (data []byte, source string, err error) {
	if i := argIndex(efiPayloadFlag); i >= 0 {
		if i+1 >= len(os.Args) {
			return nil, "", errors.New(tr("-efi requires a path to a signed 40HXUNLK.EFI", "-efi требует путь к подписанному 40HXUNLK.EFI", "-efi 需要给出已签名 40HXUNLK.EFI 的路径"))
		}
		p := os.Args[i+1]
		d, rerr := os.ReadFile(p)
		if rerr != nil {
			return nil, "", fmt.Errorf(tr("cannot read the EFI given with -efi (%s): %v", "не удалось прочитать EFI, указанный через -efi (%s): %v", "无法读取 -efi 指定的 EFI (%s): %v"), p, rerr)
		}
		return d, p, nil
	}
	if exe, eerr := os.Executable(); eerr == nil {
		p := filepath.Join(filepath.Dir(exe), signedSidecarName)
		if d, rerr := os.ReadFile(p); rerr == nil {
			return d, p, nil
		}
	}
	d, rerr := embedded.ReadFile("embed/" + efiFile)
	if rerr != nil {
		return nil, "", rerr
	}
	return d, tr("embedded copy (unsigned)", "встроенная копия (без подписи)", "内嵌副本(未签名)"), nil
}

func normalizeEFIArg() {
	i := argIndex(efiPayloadFlag)
	if i < 0 || i+1 >= len(os.Args) {
		return
	}
	if abs, err := filepath.Abs(os.Args[i+1]); err == nil {
		os.Args[i+1] = abs
	}
}

func deployEspEfi(esp string) (backedUp bool, err error) {
	data, source, rerr := resolveEFIPayload()
	if rerr != nil {
		return false, rerr
	}
	if len(data) < 0x2000 {
		return false, fmt.Errorf(tr("the EFI payload from %s is abnormal (%d bytes)", "образ EFI из %s повреждён (%d байт)", "来自 %s 的 EFI 数据异常 (%d bytes)"), source, len(data))
	}
	if !bytes.HasPrefix(data, []byte("MZ")) {
		return false, fmt.Errorf(tr("the EFI payload from %s is not a valid PE image (missing MZ header)", "образ EFI из %s не является корректным PE (нет заголовка MZ)", "来自 %s 的 EFI 不是有效 PE 镜像(缺 MZ 头)"), source)
	}
	fmt.Printf(tr("    payload: %s\n", "    образ: %s\n", "    使用的 EFI: %s\n"), source)
	fmt.Printf("    sha256: %x\n", sha256.Sum256(data))
	if sig, perr := hxcore.ReadPESignature(data); perr == nil {
		fmt.Printf("    %s\n", hxcore.FormatSignatureState(sig))
		if !sig.Present && hxcore.SecureBootOn() {
			fmt.Println(tr("    WARNING: Secure Boot is enabled and this image is unsigned — the firmware will silently refuse to run it.",
				"    ВНИМАНИЕ: Secure Boot включён, а образ без подписи — прошивка молча откажется его запускать.",
				"    警告: Secure Boot 已开启而该镜像未签名 — 固件会静默拒绝执行。"))
		}
	}

	dirA := esp + ":" + efiDir
	if merr := os.MkdirAll(dirA, 0o644); merr != nil {
		return false, merr
	}
	pA := filepath.Join(dirA, efiFile)
	if werr := writeVerified(pA, data); werr != nil {
		return false, werr
	}
	fmt.Printf(tr("    [A] %s  (%d bytes, verify OK)\n", "    [A] %s  (%d байт, проверка OK)\n", "    [A] %s  (%d bytes, 校验 OK)\n"), "\\EFI\\40HX\\"+efiFile, len(data))

	dirB := esp + ":" + efiStdDir
	if merr := os.MkdirAll(dirB, 0o644); merr != nil {
		return false, merr
	}
	pB := filepath.Join(dirB, efiStdF)
	pBak := pB + efiBakExt
	if _, berr := os.Stat(pBak); os.IsNotExist(berr) {
		if old, oerr := os.ReadFile(pB); oerr == nil && !bytes.Equal(old, data) {
			if cerr := hxcore.BackupFileVerified(pB, pBak); cerr != nil {
				return false, fmt.Errorf(tr("failed to back up the original %s: %v", "не удалось создать резервную копию исходного %s: %v", "备份原 %s 失败: %v"), pB, cerr)
			}
			fmt.Printf(tr("    [B] original %s backed up as %s\n", "    [B] исходный %s сохранён как %s\n", "    [B] 原 %s 已备份为 %s\n"), efiStdF, efiStdF+efiBakExt)
			backedUp = true
		} else if oerr != nil && !os.IsNotExist(oerr) {
			return false, oerr
		}
	} else if berr != nil {
		return false, berr
	} else if backup, berr := os.ReadFile(pBak); berr != nil || len(backup) == 0 {
		return false, fmt.Errorf("existing bootx64.efi backup is unreadable or empty: %v", berr)
	}
	if werr := writeVerified(pB, data); werr != nil {
		return backedUp, werr
	}
	fmt.Printf(tr("    [B] %s  (%d bytes, verify OK)\n", "    [B] %s  (%d байт, проверка OK)\n", "    [B] %s  (%d bytes, 校验 OK)\n"), "\\EFI\\Boot\\"+efiStdF, len(data))
	return backedUp, nil
}

func writeVerified(path string, data []byte) error {
	return hxcore.WriteFileVerified(path, data, 0o644)
}

func alreadyInstalled() bool {
	if out, _ := hxcore.RunOut("bcdedit.exe", "/enum", "firmware"); strings.Contains(out, bootDesc) {
		return true
	}
	esp := hxcore.MountESP()
	if esp == "" {
		return false
	}
	defer hxcore.UnmountESP(esp)
	_, err := os.Stat(esp + ":" + efiDir + "\\" + efiFile)
	return err == nil
}

func applyPowerSettings() []string {
	var notes []string
	if hxcore.FastStartupOn() {
		if err := hxcore.SetFastStartupOff(); err != nil {
			notes = append(notes, fmt.Sprintf(tr("Failed to disable Fast Startup: %v", "Не удалось отключить быстрый запуск: %v", "快速启动关闭失败: %v"), err))
		} else {
			notes = append(notes, tr("Fast Startup disabled (full UEFI boot on shutdown/power-on)", "Быстрый запуск отключён (полная загрузка UEFI при включении)", "快速启动已关闭(关机再开走完整 UEFI 引导)"))
		}
	} else {
		notes = append(notes, tr("Fast Startup: already off (OK)", "Быстрый запуск: уже отключён (OK)", "快速启动: 原本已关(OK)"))
	}
	if ac, dc, ok := hxcore.ASPMSavings(); !ok {
		notes = append(notes, tr("PCIe ASPM: not exposed, skipped", "PCIe ASPM: недоступно, пропущено", "PCIe ASPM: 本机未公开, 跳过"))
	} else if ac == 0 && dc == 0 {
		notes = append(notes, tr("PCIe ASPM: already off (OK)", "PCIe ASPM: уже отключён (OK)", "PCIe ASPM: 原本已关(OK)"))
	} else {
		if err := hxcore.SetASPMOff(); err != nil {
			notes = append(notes, fmt.Sprintf(tr("Failed to disable ASPM: %v", "Не удалось отключить ASPM: %v", "ASPM 关闭失败: %v"), err))
		} else {
			notes = append(notes, fmt.Sprintf(tr("PCIe ASPM disabled (was AC=%d/DC=%d)", "PCIe ASPM отключён (было AC=%d/DC=%d)", "PCIe ASPM 已关闭(原 AC=%d/DC=%d)"), ac, dc))
		}
	}
	return notes
}

func installEFI() bool {
	unlock, err := hxcore.LockDisplayPolicy()
	if err != nil {
		fmt.Println("  [EFI]", err)
		return false
	}
	defer unlock()
	fmt.Println(tr("    · Deploying the unlock EFI to the system EFI partition (dual-path)...", "    · Развёртывание разблокировочного EFI в системный раздел EFI (два пути)...", "    · 部署解锁 EFI 到系统 EFI 分区(双路)..."))
	esp := hxcore.MountESP()
	if esp == "" {
		if hxcore.FirmwareIsLegacy() {
			fmt.Println(tr("[!] Legacy BIOS+MBR detected — no EFI partition. Convert to GPT/UEFI with mbr2gpt first.", "[!] Обнаружен Legacy BIOS+MBR — нет раздела EFI. Сначала выполните преобразование в GPT/UEFI через mbr2gpt.", "[!] 检测到 Legacy BIOS+MBR — 无 EFI 分区，请先用 mbr2gpt 转换为 GPT/UEFI。"))
			msgbox(tr("40HX Installer (UEFI required)", "Установщик 40HX (требуется UEFI)", "40HX 安装器 (需要 UEFI)"),
				tr("Legacy BIOS+MBR boot has no EFI partition; convert to UEFI+GPT with mbr2gpt and re-run.",
					"В режиме Legacy BIOS+MBR нет раздела EFI; преобразуйте диск в UEFI+GPT через mbr2gpt и повторите.",
					"Legacy BIOS+MBR 无 EFI 分区；请先用 mbr2gpt 转换为 UEFI+GPT 后重试。"),
				mbIconWarn)
		} else {
			fmt.Println(tr("[!] Cannot mount the EFI partition (mountvol /S failed).", "[!] Не удалось смонтировать раздел EFI (mountvol /S).", "[!] 无法挂载 EFI 分区 (mountvol /S 失败)。"))
			msgbox(tr("40HX Installer (EFI mount failed)", "Установщик 40HX (сбой монтирования ESP)", "40HX 安装器 (ESP 挂载失败)"),
				tr("Cannot mount the EFI partition (mountvol /S failed). Suspend BitLocker or check ESP health.",
					"Не удалось смонтировать раздел EFI (mountvol /S). Приостановите BitLocker или проверьте ESP.",
					"无法挂载 EFI 分区 (mountvol /S 失败)。请检查 BitLocker 或 ESP 状态。"),
				mbIconWarn)
		}
		return false
	}
	fmt.Printf(tr("    ESP mounted at %s:\\\n", "    ESP смонтирован в %s:\\\n", "    ESP 挂载于 %s:\\\n"), esp)
	fb, err := deployEspEfi(esp)
	hxcore.UnmountESP(esp)
	if err != nil {
		fmt.Println(tr("[!] Failed to copy the EFI:", "[!] Не удалось скопировать EFI:", "[!] 复制 EFI 失败:"), err)
		msgbox(tr("40HX Installer (EFI write failed)", "Установщик 40HX (сбой записи EFI)", "40HX 安装器 (EFI 写入失败)"), err.Error(), mbIconWarn)
		return false
	}
	if fb {
		fmt.Println(tr("    [!] Backed up existing bootx64.efi as bootx64.efi.40hx.bak", "    [!] Исходный bootx64.efi сохранён как bootx64.efi.40hx.bak", "    [!] 原 bootx64.efi 已备份为 bootx64.efi.40hx.bak"))
	}

	fmt.Println(tr("    · Registering the firmware boot entry (40HX Unlock)...", "    · Регистрация записи загрузки прошивки (40HX Unlock)...", "    · 注册固件启动项 (40HX Unlock)..."))
	if err := setupBootEntry(); err != nil {
		fmt.Println(tr("[!] Failed to register the boot entry:", "[!] Не удалось зарегистрировать запись загрузки:", "[!] 注册启动项失败:"), err)
	}
	bootReminder := tr(
		"Set '40HX Unlock' as the first boot entry in BIOS, or select it manually from the BIOS boot menu before Windows starts.",
		"Установите '40HX Unlock' первым в порядке загрузки BIOS или выбирайте его вручную в меню загрузки BIOS перед запуском Windows.",
		"请在 BIOS 中将 '40HX Unlock' 设为第一启动项，或在启动 Windows 前从 BIOS 启动菜单手动选择它。",
	)
	fmt.Println("    " + bootReminder)
	return true
}

func setupBootEntry() error {
	return setupBootEntryWithRunner(hxcore.RunOut, hxcore.MountESP, hxcore.UnmountESP)
}

func setupBootEntryWithRunner(run bcdCommandFunc, mountESP func() string, unmountESP func(string)) error {
	out, err := run("bcdedit.exe", "/enum", "firmware")
	if err != nil {
		return fmt.Errorf("bcdedit firmware enumeration: %w\n%s", err, strings.TrimSpace(out))
	}
	if guid := find40HXBootGUIDInOutput(out); guid != "" {
		fmt.Printf(tr("    Reused boot entry {%s}\n", "    Использована существующая запись загрузки {%s}\n", "    使用现有启动项 {%s}\n"), guid)
		return nil
	}
	out, err = run("bcdedit.exe", "/copy", "{bootmgr}", "/d", bootDesc)
	if err != nil {
		return fmt.Errorf("bcdedit copy: %v", err)
	}
	re := regexp.MustCompile(`\{([0-9a-fA-F-]{36})\}`)
	m := re.FindStringSubmatch(out)
	if len(m) < 2 {
		return errors.New(tr("Failed to parse bcdedit output: ", "Не удалось разобрать вывод bcdedit: ", "无法解析 bcdedit 输出: ") + out)
	}
	guid := m[1]
	cleanup := func() { run("bcdedit.exe", "/delete", "{"+guid+"}", "/f") }

	esp := mountESP()
	if esp == "" {
		cleanup()
		return errors.New(tr("Failed to mount the ESP", "Не удалось смонтировать ESP", "无法挂载 ESP"))
	}
	defer unmountESP(esp)

	if _, err := run("bcdedit.exe", "/set", "{"+guid+"}", "device", "partition="+esp+":"); err != nil {
		cleanup()
		return err
	}
	path := efiDir + "\\" + efiFile
	if _, err := run("bcdedit.exe", "/set", "{"+guid+"}", "path", path); err != nil {
		cleanup()
		return err
	}
	if _, err := run("bcdedit.exe", "/set", "{fwbootmgr}", "displayorder", "{"+guid+"}", "/addlast"); err != nil {
		cleanup()
		return err
	}
	fmt.Printf(tr("    Registered boot entry {%s} at the end of the boot list\n", "    Запись загрузки {%s} зарегистрирована в конце списка загрузки\n", "    已在启动列表末尾注册启动项 {%s}\n"), guid)
	return nil
}

func find40HXBootGUID() string {
	out, err := hxcore.RunOut("bcdedit.exe", "/enum", "firmware")
	if err != nil {
		return ""
	}
	return find40HXBootGUIDInOutput(out)
}

func find40HXBootGUIDInOutput(out string) string {
	re := regexp.MustCompile(`\{([0-9a-fA-F-]{36})\}`)
	for _, blk := range regexp.MustCompile(`\r?\n\r?\n`).Split(out, -1) {
		if strings.Contains(blk, bootDesc) {
			if m := re.FindStringSubmatch(blk); len(m) >= 2 {
				return m[1]
			}
		}
	}
	return ""
}

func applyRebarLoadOption(enable bool) bool {
	guid := find40HXBootGUID()
	if guid == "" {
		fmt.Println(tr("  [ReBAR] no '40HX Unlock' boot entry found — deploy the compute EFI first",
			"  [ReBAR] запись загрузки '40HX Unlock' не найдена — сначала разверните compute EFI",
			"  [ReBAR] 未找到 '40HX Unlock' 启动项 — 请先部署算力 EFI"))
		return false
	}
	esp := hxcore.MountESP()
	if esp == "" {
		fmt.Println("  [ReBAR] cannot mount the ESP to save the EFI policy; no setting changed")
		return false
	}
	defer hxcore.UnmountESP(esp)
	if enable {
		selected, _, err := resolveEFIPayload()
		if err == nil {
			err = verifyRebarImages(selected, esp+":"+efiDir+"\\"+efiFile, esp+":"+efiStdDir+"\\"+efiStdF)
		}
		if err != nil {
			fmt.Println("  [ReBAR]", err)
			return false
		}
	}
	if err := setRebarBootOption(hxcore.RunOut, guid, enable); err != nil {
		fmt.Println(tr("  [ReBAR] boot option update failed:", "  [ReBAR] сбой изменения параметра загрузки:", "  [ReBAR] 启动参数更新失败:"), err)
		return false
	}
	fmt.Printf("  [ReBAR] boot entry {%s}: loadoptions readback verified\n", guid)
	policy := rebarPolicyDisabled
	if enable {
		policy = rebarPolicyEnabled
	}
	policyPath := esp + ":" + efiDir + "\\" + rebarPolicyFile
	if err := writeVerified(policyPath, []byte(policy)); err != nil {
		fmt.Printf("  [ReBAR] BCD updated, but EFI policy write/readback failed: %v\n", err)
		return false
	}
	fmt.Printf("  [ReBAR] EFI policy %s\\%s: write/readback verified\n", efiDir, rebarPolicyFile)
	return true
}

func install() {
	fmt.Println("==============================================")
	fmt.Println("  CMP 40HX Windows Unlock Installer " + hxcore.Version)
	fmt.Println(tr("  Compute + PCIe Gen3 x16 (EFI + nvlddmkm RM, no BYOVD drivers)",
		"  Вычисления + PCIe Gen3 x16 (EFI + RM nvlddmkm, без BYOVD-драйверов)",
		"  算力 + PCIe Gen3 x16 解锁 (EFI + nvlddmkm RM，无 BYOVD 驱动)"))
	fmt.Println("==============================================")

	if !isAdmin() {
		fmt.Println(tr("[!] Administrator rights are required.", "[!] Требуются права администратора.", "[!] 需要管理员权限。"))
		return
	}
	if lockOnce(`Local\40HXInstaller_v1`) == nil {
		msgbox(tr("40HX Installer", "Установщик 40HX", "40HX 安装器"), tr("The installer is already running.", "Установщик уже запущен.", "安装器已在运行。"), mbIconInfo)
		return
	}

	if alreadyInstalled() {
		if !msgboxYesNo(tr("40HX Installer", "Установщик 40HX", "40HX 安装器"),
			tr("An existing 40HX unlock install was detected. Update/reinstall it?",
				"Обнаружена существующая установка 40HX Unlock. Обновить/переустановить?",
				"检测到已有 40HX 解锁安装。是否覆盖更新？")) {
			fmt.Println(tr("Cancelled.", "Отменено.", "已取消。"))
			return
		}
	}

	fmt.Print(tr("[1/6] Detecting GPU ... ", "[1/6] Поиск GPU ... ", "[1/6] 检测 GPU ... "))
	if !hxcore.FindGPU() {
		fmt.Println(tr("not found ", "не найдено ", "未找到 ") + gpuVenDev)
		msgbox(tr("40HX Installer", "Установщик 40HX", "40HX 安装器"), tr("CMP 40HX not detected (VEN_10DE&DEV_1F0B).", "CMP 40HX не обнаружена (VEN_10DE&DEV_1F0B).", "未检测到 CMP 40HX (VEN_10DE&DEV_1F0B)。"), mbIconError)
		return
	}
	fmt.Println(tr("CMP 40HX found", "CMP 40HX найдена", "CMP 40HX 已找到"))

	fmt.Print(tr("[2/6] Secure Boot check ... ", "[2/6] Проверка Secure Boot ... ", "[2/6] Secure Boot 检查 ... "))
	if hxcore.SecureBootOn() {
		data, _, rerr := resolveEFIPayload()
		signed := false
		if rerr == nil {
			if sig, perr := hxcore.ReadPESignature(data); perr == nil && sig.Present {
				signed = true
			}
		}
		if !signed {
			fmt.Println(tr("on (unsigned EFI)!", "включён (неподписанный EFI)!", "开启(未签名 EFI)!"))
			msgbox(tr("40HX Installer (disable Secure Boot)", "Установщик 40HX (отключите Secure Boot)", "40HX 安装器 (请关闭 Secure Boot)"),
				tr("Secure Boot is on and the selected EFI is unsigned. Disable Secure Boot in BIOS or provide a signed EFI with -efi.",
					"Secure Boot включён, а выбранный EFI не подписан. Отключите Secure Boot в BIOS или передайте подписанный EFI через -efi.",
					"Secure Boot 已开启且所选 EFI 未签名。请在 BIOS 关闭 Secure Boot 或使用 -efi 指定已签名 EFI。"),
				mbIconError)
			return
		}
		fmt.Println(tr("on (signed EFI provided, OK)", "включён (предоставлен подписанный EFI, OK)", "开启(已提供签名 EFI, OK)"))
	} else {
		fmt.Println(tr("off/unavailable (OK)", "выключен/недоступен (OK)", "关闭/不可用(OK)"))
	}

	fmt.Print(tr("[3/6] Power settings (Fast Startup + PCIe ASPM) ... ", "[3/6] Настройки питания (быстрый запуск + PCIe ASPM) ... ", "[3/6] 电源设置 (快速启动 + PCIe ASPM) ... "))
	pwrNotes := applyPowerSettings()
	fmt.Println(tr("Done", "Готово", "完成"))
	for _, n := range pwrNotes {
		fmt.Println("    - " + n)
	}

	fmt.Println(tr("[4/6] Cleaning up legacy Gen2 tasks/drivers (if present)...", "[4/6] Очистка устаревших задач/драйверов Gen2 (если были)...", "[4/6] 清理旧版 Gen2 任务与驱动残留(如有)..."))
	removeLegacyGen2Artifacts()

	fmt.Println(tr("[5/6] Deploying 40HXUNLK.EFI (compute + PCIe Gen3 default) and boot entry...", "[5/6] Развёртывание 40HXUNLK.EFI (вычисления + PCIe Gen3 по умолчанию) и записи загрузки...", "[5/6] 部署 40HXUNLK.EFI (默认含算力 + PCIe Gen3) 并注册启动项..."))
	efiOK := installEFI()
	if efiOK {
		applyRebarLoadOption(false)
	}

	fmt.Println(tr("[6/6] Enabling PCIe Gen3 Windows policy (GEN3.CFG + RMPcieLinkSpeed=0x5 + SYSTEM logon task)...", "[6/6] Включение политики PCIe Gen3 в Windows (GEN3.CFG + RMPcieLinkSpeed=0x5 + задача входа SYSTEM)...", "[6/6] 配置 Windows PCIe Gen3 策略 (GEN3.CFG + RMPcieLinkSpeed=0x5 + SYSTEM 登录任务)..."))
	gen3OK := false
	if efiOK {
		gen3OK = applyGen3BootOption(true)
	} else {
		if err := hxcore.EnablePcieGen3Registry(); err != nil {
			fmt.Println("  [Gen3] RMPcieLinkSpeed:", err)
		}
		if err := setupGen3Task(); err != nil {
			fmt.Println("  [Gen3] task:", err)
		}
	}

	fmt.Println()
	fmt.Println(tr("Installation complete! Cold-reboot through '40HX Unlock' and run 40HXCheck.exe to verify.",
		"Установка завершена! Выполните холодную перезагрузку через '40HX Unlock' и запустите 40HXCheck.exe для проверки.",
		"安装完成！请通过 '40HX Unlock' 冷重启，然后运行 40HXCheck.exe 验证。"))

	summary := tr("Installation complete.\n\n", "Установка завершена.\n\n", "安装完成。\n\n")
	if efiOK && gen3OK {
		summary += tr(
			"1. Cold-reboot and boot via '40HX Unlock' (set it first in BIOS or pick it from the boot menu).\n2. After Windows logs in, the '40HX PCIe Gen3 Bring-up' task switches the GPU to PCIe Gen3 x16 via nvlddmkm RM (no third-party drivers).\n3. Run 40HXCheck.exe to verify dp4a / WMMA FP16 compute and PCIe Gen3 x16.",
			"1. Выполните холодную перезагрузку и загрузитесь через '40HX Unlock' (выставьте первым в BIOS или выберите в меню загрузки).\n2. После входа в Windows задача '40HX PCIe Gen3 Bring-up' переключит GPU на PCIe Gen3 x16 через RM nvlddmkm (без сторонних драйверов).\n3. Запустите 40HXCheck.exe для проверки dp4a / WMMA FP16 и PCIe Gen3 x16.",
			"1. 冷重启并通过 '40HX Unlock' 启动（在 BIOS 设为第一启动项或从启动菜单选择）。\n2. 进入 Windows 登录后，'40HX PCIe Gen3 Bring-up' 任务会通过 nvlddmkm RM 切换至 PCIe Gen3 x16（无第三方驱动）。\n3. 运行 40HXCheck.exe 验证 dp4a / WMMA FP16 算力与 PCIe Gen3 x16。",
		)
	} else {
		summary += tr("One or more steps reported warnings; inspect the log at ", "Некоторые шаги завершились с предупреждениями; см. журнал ", "部分步骤有警告，请查看日志 ") + filepath.Join(os.TempDir(), "40HX_installer.log")
	}
	msgbox(tr("40HX Installer", "Установщик 40HX", "40HX 安装器"), summary, mbIconInfo)
}

func uninstall() {
	if !isAdmin() {
		fmt.Println(tr("[!] Administrator rights are required.", "[!] Требуются права администратора.", "[!] 需要管理员权限。"))
		return
	}
	if lockOnce(`Local\40HXUninstaller_v1`) == nil {
		msgbox(tr("40HX Installer", "Установщик 40HX", "40HX 安装器"), tr("The uninstaller is already running.", "Деинсталлятор уже запущен.", "卸载程序已在运行。"), mbIconInfo)
		return
	}
	fmt.Println(tr("=== Uninstall 40HX Unlock ("+hxcore.Version+") ===", "=== Удаление разблокировки 40HX ("+hxcore.Version+") ===", "=== 卸载 40HX 解锁 ("+hxcore.Version+") ==="))
	hxcore.UninstallTasks()
	hxcore.UninstallRunKey()
	hxcore.UninstallBootEntry()
	hxcore.UninstallEspEfi()
	hxcore.UninstallDriverServices()
	hxcore.UninstallDriverFiles()
	hxcore.UninstallProgramData()
	left := hxcore.CheckLeftover()

	icon := uint(mbIconInfo)
	txt := tr("Uninstall complete. A reboot is recommended.", "Удаление завершено. Рекомендуется перезагрузка.", "卸载完成。建议重启电脑。")
	if len(left) > 0 {
		icon = mbIconError
		txt += "\n\n" + tr("Leftovers remain:\n", "Остались следы:\n", "仍有残留:\n") + strings.Join(left, "\n")
	}
	txt += "\n\n" + tr("Detailed log: ", "Подробный журнал: ", "详细日志: ") + filepath.Join(os.TempDir(), "40HX_installer.log")
	msgbox(tr("40HX Installer", "Установщик 40HX", "40HX 安装器"), txt, icon)
}

func status() {
	if managed, err := hxcore.DisplayManaged(); err == nil {
		fmt.Printf(tr("[Display] Managed V19 registry backup present=%t\n", "[Display] Резервная копия настроек V19 в реестре=%t\n", "[Display] V19 注册表备份存在=%t\n"), managed)
	} else {
		fmt.Println(tr("[Display] Cannot check V19 registry backup", "[Display] Не удалось проверить резервную копию настроек V19", "[Display] 无法检查 V19 注册表备份"), err)
	}
	fmt.Println(tr("=== 40HX unlock status ===", "=== Статус разблокировки 40HX ===", "=== 40HX 解锁状态 ==="))
	gpuOK := hxcore.FindGPU()
	sb := hxcore.SecureBootOn()
	gs := hxcore.GspSettingText(hxcore.GspRegistrySetting())
	fmt.Printf("GPU 40HX detected: %v\n", gpuOK)
	fmt.Printf("Secure Boot: %v\n", sb)
	fmt.Printf("GSP (EnableGpuFirmware): %s\n", gs)
	if v, ok := hxcore.PcieLinkSpeedRegistrySetting(); ok {
		fmt.Printf("RMPcieLinkSpeed: 0x%x\n", v)
	} else {
		fmt.Println("RMPcieLinkSpeed: absent")
	}
	taskOK, taskState, taskRes := hxcore.TaskInfo(hxcore.Gen3TaskName)
	fmt.Printf("Gen3 task (%s): registered=%v (%s, last=%s)\n", hxcore.Gen3TaskName, taskOK, taskState, taskRes)

	st := hxcore.ProbeUnlockState(true)
	if len(st.GPUs) == 0 {
		fmt.Println("RM probe: no CMP 40HX reached via nvlddmkm")
	}
	for _, g := range st.GPUs {
		fmt.Printf("GPU %s: PCIe Gen%d x%d (max Gen%d) | BAR1 %d MiB | dp4a=%.1f TOPS WMMA_FP16=%.1f TFLOPS unlocked=%v\n",
			hxcore.FormatBDF(g.BDF), g.Speed, g.Width, g.MaxSpeed, g.RebarSizeMB,
			g.Dp4aTOPS, g.WmmaFP16TFLOPS, g.Unlocked)
	}
}
