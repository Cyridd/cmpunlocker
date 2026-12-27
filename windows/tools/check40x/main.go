// 40HXCheck — CMP 40HX Unlock Diagnostics (driverless: nvlddmkm RM + nvcuda.dll PTX).
//
// Checks:
//  1. Compute unlock via lightweight nvcuda.dll PTX benchmarks (INT8 dp4a + FP16 WMMA).
//  2. PCIe link speed/width/capability and BAR1 (ReBAR) via nvlddmkm RM escapes.
//  3. EFI deployment/signature, RMPcieLinkSpeed registry, Gen3 logon task, firmware & power state.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	hxcore "40hxcore"
	"golang.org/x/sys/windows"
)

const logsDirName = "40HXUnlock"

func tr(en, ru, zh string) string { return hxcore.T(en, ru, zh) }

func appTitle() string {
	return tr("CMP 40HX Unlock Diagnostics", "Диагностика разблокировки CMP 40HX", "CMP 40HX 解锁诊断")
}

var procMsgBoxW = syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")

func msgbox(text string, icon uint) {
	t, _ := syscall.UTF16PtrFromString(appTitle())
	b, _ := syscall.UTF16PtrFromString(text)
	procMsgBoxW.Call(0, uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(t)), uintptr(icon))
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

func selfElevate() {
	exe, _ := os.Executable()
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString(exe)
	args := append([]string{}, os.Args[1:]...)
	args = append(args, "-elevated")
	params, _ := syscall.UTF16PtrFromString(hxcore.JoinWindowsArgs(args))
	proc := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")
	r, _, _ := proc.Call(0,
		uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)),
		uintptr(unsafe.Pointer(params)), 0, 1)
	if r <= 32 {
		msgbox(tr("Administrator rights are required to read the EFI unlock log.\nRight-click this program -> Run as administrator.", "Для чтения журнала разблокировки EFI нужны права администратора.\nЩелкните программу правой кнопкой -> Запуск от имени администратора.", "需要管理员权限才能读取 EFI 解锁日志。\n请右键本程序 -> 以管理员身份运行。"), 0x30)
	}
	os.Exit(0)
}

func logsDir() string {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	d := filepath.Join(base, logsDirName, "logs")
	_ = os.MkdirAll(d, 0o755)
	return d
}

func collectLogs(diagSnapshot string) (string, string) {
	dir := logsDir()
	if b, err := os.ReadFile(filepath.Join(os.TempDir(), "40HX_installer.log")); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "installer.log"), b, 0o644)
	}
	if esp := hxcore.MountESP(); esp != "" {
		name, err := hxcore.CollectEfiLog(esp+`:\`, dir)
		hxcore.UnmountESP(esp)
		if err != nil {
			diagSnapshot += "\n" + tr("EFI log export: ", "Экспорт журнала EFI: ", "EFI 日志导出: ") + err.Error() + "\n"
		} else {
			diagSnapshot += "\n" + tr("Exported EFI log: ", "Экспортирован журнал EFI: ", "已导出的 EFI 日志: ") + name + "\n"
		}
	} else {
		diagSnapshot += "\n" + tr("EFI log export: could not mount the ESP.", "Экспорт журнала EFI: не удалось подключить ESP.", "EFI 日志导出: 无法挂载 ESP。") + "\n"
	}
	_ = os.WriteFile(filepath.Join(dir, "diagnose.txt"), []byte(diagSnapshot), 0o644)
	ts := time.Now().Format("20060102_150405")
	_ = os.WriteFile(filepath.Join(dir, "diagnose_"+ts+".txt"), []byte(diagSnapshot), 0o644)
	return dir, diagSnapshot
}

func copyToClipboard(s string) bool {
	f, err := os.CreateTemp("", "40hx_clip_*.txt")
	if err != nil {
		return false
	}
	p := f.Name()
	_, _ = f.WriteString(s)
	_ = f.Close()
	defer os.Remove(p)
	out, err := hxcore.RunOut("powershell.exe", "-NoProfile", "-Command",
		"Get-Content -LiteralPath '"+p+"' -Raw -Encoding UTF8 | Set-Clipboard")
	return err == nil && !strings.Contains(out, "denied")
}

func osVersion() string {
	out, _ := hxcore.RunOut("cmd.exe", "/c", "ver")
	out = strings.TrimSpace(out)
	if out == "" {
		out = tr("unknown", "неизвестно", "未知")
	}
	arch := os.Getenv("PROCESSOR_ARCHITECTURE")
	if arch == "" {
		arch = "?"
	}
	return fmt.Sprintf("%s [%s]", out, arch)
}

func spdName(s uint32) string {
	names := []string{"?", "Gen1 (2.5 GT/s)", "Gen2 (5.0 GT/s)", "Gen3 (8.0 GT/s)", "Gen4 (16 GT/s)", "Gen5 (32 GT/s)"}
	if s >= uint32(len(names)) {
		return fmt.Sprintf("Gen%d", s)
	}
	return names[s]
}

func rebarSizeStr(mb uint32) string {
	if mb == 0 {
		return "?"
	}
	if mb >= 1024 && mb%1024 == 0 {
		return fmt.Sprintf("%d GB", mb/1024)
	}
	return fmt.Sprintf("%d MB", mb)
}

func formatComputeLine(measured, unlocked, dp4aOK bool, dp4aTOPS float64, wmmaOK bool, wmmaTFLOPS float64, cudaErr string) string {
	if !measured {
		if cudaErr != "" {
			return tr("unmeasured (", "не измерено (", "未测得 (") + cudaErr + ")"
		}
		return tr("unmeasured (nvcuda.dll unavailable)", "не измерено (nvcuda.dll недоступна)", "未测得 (nvcuda.dll 不可用)")
	}
	tag := tr("✗ locked", "✗ заблокировано", "✗ 锁定")
	if unlocked {
		tag = tr("✓ full", "✓ полная", "✓ 满血")
	}
	var parts []string
	if dp4aOK {
		parts = append(parts, fmt.Sprintf("dp4a=%.1f TOPS", dp4aTOPS))
	}
	if wmmaOK {
		parts = append(parts, fmt.Sprintf("WMMA FP16=%.1f TFLOPS", wmmaTFLOPS))
	}
	if len(parts) == 0 {
		return tag
	}
	return fmt.Sprintf("%s (%s)", tag, strings.Join(parts, ", "))
}

// Check each live link separately. Aggregate minima can come from different GPUs.
func missingGen3(gpus []hxcore.GPUUnlockState) bool {
	for _, gpu := range gpus {
		if gpu.Link.MissingGen3() {
			return true
		}
	}
	return false
}

// A saved error belongs to the last task run. Match its PCI address and
// ignore it once the affected GPU reaches Gen3.
func gen3Refused(gpus []hxcore.GPUUnlockState, status string) bool {
	for _, gpu := range gpus {
		if gpu.Speed == 0 || hxcore.Gen3Reached(gpu.Speed) {
			continue
		}
		if gpu.Link.SpeedChangesDisabled {
			return true
		}
		bdf := fmt.Sprintf("%04x:%s", gpu.Domain, hxcore.FormatBDF(gpu.BDF))
		if hxcore.LastGen3Unsupported(status, bdf) {
			return true
		}
	}
	return false
}

func gen3DisplayHints(gpus []hxcore.GPUUnlockState, status string) []string {
	var hints []string
	for _, gpu := range gpus {
		bdf := fmt.Sprintf("%04x:%s", gpu.Domain, hxcore.FormatBDF(gpu.BDF))
		if hint := gpu.Link.Gen3DisplayHint(status, bdf); hint != "" {
			hints = append(hints, hint)
		}
	}
	return hints
}

// Use the same recovery advice in the GUI and in machine-readable reports.
// A paused card may no longer be in the driver's adapter list.
func pcieNotes(gpus []hxcore.GPUUnlockState, status string, target uint32, pauses []string) []string {
	notes := append([]string(nil), pauses...)
	if target == 2 {
		notes = append(notes, tr("Gen2 only. The logon task never requests Gen3.", "Только Gen2. Задача при входе не запрашивает Gen3.", "仅 Gen2。登录任务不会请求 Gen3。"))
	}
	if len(notes) != 0 {
		return notes
	}
	if missingGen3(gpus) {
		notes = append(notes, hxcore.Gen3PowerOffHint())
	}
	return append(notes, gen3DisplayHints(gpus, status)...)
}

func check() {
	var sb strings.Builder
	w := func(format string, a ...any) { sb.WriteString(fmt.Sprintf(format, a...)) }

	w("==============================================\n")
	w(tr("  CMP 40HX Unlock Diagnostics  "+hxcore.Version+"   %s\n", "  Диагностика разблокировки CMP 40HX  "+hxcore.Version+"   %s\n", "  CMP 40HX 解锁诊断  "+hxcore.Version+"   %s\n"), time.Now().Format("2006-01-02 15:04:05"))
	w("==============================================\n")

	gpuOK := hxcore.FindGPU()
	sbOn := hxcore.SecureBootOn()
	tsOn := hxcore.TestSigningOn()
	st := hxcore.ProbeUnlockState(true)
	gen3Status := hxcore.ReadGen3Status()
	target, pauses := hxcore.ScheduledPCIeTarget(""), hxcore.PCIePauses()
	adviseGen3 := target != 2 && len(pauses) == 0
	refused := adviseGen3 && gen3Refused(st.GPUs, gen3Status)
	missing := adviseGen3 && missingGen3(st.GPUs)
	tips := pcieNotes(st.GPUs, gen3Status, target, pauses)

	bar := strings.Repeat("=", 46)
	w("\n%s\n", bar)
	state := tr("cannot measure (NVIDIA driver / CUDA unavailable)", "нельзя измерить (драйвер NVIDIA / CUDA недоступны)", "无法实测 (NVIDIA 驱动 / CUDA 不可用)")
	switch {
	case st.ComputeMeasured && st.Unlocked && hxcore.Gen3Reached(st.Speed):
		state = tr("full compute + PCIe Gen3 reached", "полная вычислит. мощность + PCIe Gen3 достигнут", "算力满血 + PCIe Gen3 达成")
	case st.ComputeMeasured && st.Unlocked && missing:
		state = tr("full compute, RM does not report Gen3 support", "вычисления разблокированы, RM не видит поддержку Gen3", "算力满血，RM 未报告 Gen3 支持")
	case st.ComputeMeasured && st.Unlocked && st.Speed == 0:
		state = tr("full compute, PCIe status unavailable", "вычисления разблокированы, статус PCIe недоступен", "算力满血，无法读取 PCIe 状态")
	case st.ComputeMeasured && st.Unlocked && hxcore.Gen2Reached(st.Speed):
		state = tr("full compute + PCIe Gen2 reached", "полная вычислит. мощность + PCIe Gen2 достигнут", "算力满血 + PCIe Gen2 达成")
	case st.ComputeMeasured && st.Unlocked && refused:
		state = tr("full compute, check RM speed policy and last Gen3 result", "полная мощность, проверьте политику RM и последний результат Gen3", "算力满血，请检查 RM 速率策略和上次 Gen3 结果")
	case st.ComputeMeasured && st.Unlocked && adviseGen3 && hxcore.Gen3Reached(st.MaxSpeed):
		state = tr("full compute + Gen3 capable (currently Gen1)", "полная мощность + Gen3 доступен (сейчас Gen1)", "算力满血 + 支持 Gen3 (当前 Gen1)")
	case st.ComputeMeasured && st.Unlocked:
		state = tr("full compute, PCIe Gen1", "полная мощность, PCIe Gen1", "算力满血，PCIe Gen1")
	case st.ComputeMeasured:
		state = tr("not unlocked (stock compute throughput)", "не разблокировано (стоковая производительность)", "未解锁 (原生算力限制)")
	}
	w(tr("  Unlock status : %s\n", "  Статус разблокировки : %s\n", "  解锁状态 : %s\n"), state)
	w(tr("  Compute  : %s\n", "  Вычисления : %s\n", "  算力     : %s\n"),
		formatComputeLine(st.ComputeMeasured, st.Unlocked, st.Dp4aOK, st.Dp4aTOPS, st.WmmaFP16OK, st.WmmaFP16TFLOPS, st.CudaErr))

	spd := tr("unreadable (nvlddmkm RM unavailable)", "нечитаемо (RM nvlddmkm недоступен)", "不可读 (nvlddmkm RM 不可用)")
	if st.Speed >= 1 {
		spd = spdName(st.Speed)
		if st.Width >= 1 {
			spd += fmt.Sprintf(" x%d", st.Width)
		}
		if st.MaxSpeed >= 1 {
			spd += fmt.Sprintf(" (max %s", spdName(st.MaxSpeed))
			if st.MaxWidth >= 1 {
				spd += fmt.Sprintf(" x%d", st.MaxWidth)
			}
			spd += ")"
		}
	}
	w("  PCIe     : %s\n", spd)
	for _, g := range st.GPUs {
		w("  RM %04x:%s %s\n", g.Domain, hxcore.FormatBDF(g.BDF), g.Link.GenInfoString())
	}

	rebar := tr("unreadable", "нечитаемо", "不可读")
	if st.RebarOK {
		if st.RebarOn {
			rebar = fmt.Sprintf(tr("✓ enabled (BAR1 %s)", "✓ включён (BAR1 %s)", "✓ 已启用 (BAR1 %s)"), rebarSizeStr(st.RebarSizeMB))
		} else {
			rebar = fmt.Sprintf(tr("✗ not enabled (BAR1 %s; stock 64 MB)", "✗ не включён (BAR1 %s; сток 64 MB)", "✗ 未启用 (BAR1 %s; 原生 64 MB)"), rebarSizeStr(st.RebarSizeMB))
		}
	}
	w("  ReBAR    : %s\n", rebar)

	if len(st.GPUs) > 1 {
		w("  GPUs (%d):\n", len(st.GPUs))
		for _, g := range st.GPUs {
			w("    %s : Gen%d x%d (max Gen%d) | %s | BAR1 %s\n",
				hxcore.FormatBDF(g.BDF), g.Speed, g.Width, g.MaxSpeed,
				formatComputeLine(g.ComputeMeasured, g.Unlocked, g.Dp4aOK, g.Dp4aTOPS, g.WmmaFP16OK, g.WmmaFP16TFLOPS, g.ComputeErr),
				rebarSizeStr(g.RebarSizeMB))
		}
	}
	w("%s\n", bar)

	gspTxt := hxcore.GspSettingText(hxcore.GspRegistrySetting())
	w("GPU 40HX: %s   Secure Boot: %s   GSP: %s\n",
		map[bool]string{true: "✓", false: "✗"}[gpuOK],
		map[bool]string{true: tr("on (must disable or sign EFI)", "вкл (нужно отключить или подписать EFI)", "开启(需关闭或签名 EFI)"), false: tr("off (OK)", "выкл (OK)", "关闭(OK)")}[sbOn],
		gspTxt)

	if regVal, ok := hxcore.PcieLinkSpeedRegistrySetting(); ok {
		w("RMPcieLinkSpeed: 0x%x\n", regVal)
	} else {
		w("%s", tr("RMPcieLinkSpeed: absent\n", "RMPcieLinkSpeed: отсутствует\n", "RMPcieLinkSpeed: 未设置\n"))
	}

	efi := collectEFIFacts()
	w(tr("Unlock EFI: %s\n", "Разблокировочный EFI: %s\n", "解锁 EFI: %s\n"), efi.Line)

	bootMode := "UEFI (OK)"
	if hxcore.FirmwareIsLegacy() {
		bootMode = tr("Legacy BIOS+MBR (no EFI partition, unlock unavailable!)", "Legacy BIOS+MBR (нет раздела EFI, разблокировка недоступна!)", "Legacy BIOS+MBR (无 EFI 分区，无法解锁!)")
	}
	fsOn := hxcore.FastStartupOn()
	ac, dc, aspmOK := hxcore.ASPMSavings()
	aspmStr := tr("not detectable (skipped)", "не определяется (пропуск)", "不可检测(跳过)")
	if aspmOK {
		if ac == 0 && dc == 0 {
			aspmStr = tr("off (OK)", "выкл (OK)", "关闭(OK)")
		} else {
			aspmStr = fmt.Sprintf(tr("on (AC=%d DC=%d)", "вкл (AC=%d DC=%d)", "开启(AC=%d DC=%d)"), ac, dc)
		}
	}
	w(tr("Boot mode: %s   Test signing: %s\n", "Режим загрузки: %s   Тестовая подпись: %s\n", "引导模式: %s   测试签名: %s\n"),
		bootMode, map[bool]string{true: tr("on", "вкл", "开启"), false: tr("off", "выкл", "关闭")}[tsOn])
	w(tr("Fast Startup: %s   PCIe ASPM: %s\n", "Быстрый запуск: %s   PCIe ASPM: %s\n", "快速启动: %s   PCIe ASPM: %s\n"),
		map[bool]string{true: tr("on (recommend disabling)", "вкл (рекомендуется отключить)", "开启(建议关闭)"), false: tr("off (OK)", "выкл (OK)", "关闭(OK)")}[fsOn],
		aspmStr)

	taskOK, taskStatus, taskResult := hxcore.TaskInfo(hxcore.Gen3TaskName)
	w(tr("PCIe task: %s\n", "Задача PCIe: %s\n", "PCIe 任务: %s\n"),
		map[bool]string{
			true:  tr("registered (", "зарегистрирована (", "已注册 (") + taskStatus + tr(", last result: ", ", последний результат: ", ", 上次结果: ") + taskResult + ")",
			false: tr("not registered", "не зарегистрирована", "未注册"),
		}[taskOK])

	if target != 0 {
		w(tr("Logon target: Gen%d\n", "Цель при входе: Gen%d\n", "登录目标: Gen%d\n"), target)
	}

	var verdict string
	switch {
	case st.Unlocked && hxcore.Gen3Reached(st.Speed):
		verdict = tr(">>> Unlock succeeded: full compute + PCIe Gen3", ">>> Разблокировка удалась: полные вычисления + PCIe Gen3", ">>> 解锁成功: 算力满血 + PCIe Gen3")
		if st.Width >= 1 {
			verdict += fmt.Sprintf(" x%d", st.Width)
		}
	case st.Unlocked && (!adviseGen3 || missing):
		verdict = tr(">>> Full compute unlocked. See PCIe guidance below.", ">>> Вычисления разблокированы. См. рекомендации по PCIe ниже.", ">>> 算力已解锁。请参阅下面的 PCIe 建议。")
	case st.Unlocked && (st.Speed == 0 || st.MaxSpeed == 0):
		verdict = tr(">>> Full compute unlocked. Check PCIe status with 40HXInstaller.exe -gen3-status.",
			">>> Вычисления разблокированы. Проверьте PCIe через 40HXInstaller.exe -gen3-status.",
			">>> 算力已解锁。请运行 40HXInstaller.exe -gen3-status 检查 PCIe 状态。")
	case st.Unlocked && hxcore.Gen2Reached(st.Speed):
		verdict = tr(">>> Unlock succeeded: full compute + PCIe Gen2", ">>> Разблокировка удалась: полные вычисления + PCIe Gen2", ">>> 解锁成功: 算力满血 + PCIe Gen2")
		if st.Width >= 1 {
			verdict += fmt.Sprintf(" x%d", st.Width)
		}
	case st.Unlocked && refused:
		verdict = tr(">>> Full compute unlocked. Check RM speed policy and the Gen3 task log below.",
			">>> Вычисления разблокированы. Проверьте политику RM и журнал задачи Gen3 ниже.",
			">>> 算力已解锁。请检查 RM 速率策略和下方的 Gen3 任务日志。")
	case st.Unlocked:
		verdict = tr(">>> Full compute unlocked; PCIe link is not at Gen3 yet — run 40HXInstaller.exe -gen3", ">>> Вычисления разблокированы; PCIe ещё не на Gen3 — запустите 40HXInstaller.exe -gen3", ">>> 算力已解锁；PCIe 尚未达到 Gen3 — 请运行 40HXInstaller.exe -gen3")
	case st.ComputeMeasured:
		verdict = tr(">>> Not unlocked this boot (dp4a / WMMA at stock rate)", ">>> В этой загрузке не разблокировано (dp4a / WMMA на стоковом уровне)", ">>> 本次开机未解锁 (dp4a / WMMA 为原生限速)")
	default:
		verdict = tr(">>> Cannot complete unlock verdict (check NVIDIA driver and CUDA availability)", ">>> Не удалось вынести заключение (проверьте драйвер NVIDIA и доступность CUDA)", ">>> 无法完成解锁判定 (请检查 NVIDIA 驱动与 CUDA 是否可用)")
	}
	w("\n%s\n", verdict)
	if st.ComputeMeasured && !st.Unlocked {
		if reason := hxcore.AnalyzeEfiLog(); reason != "" {
			w("%s\n", reason)
		}
	}

	guiHead := sb.String()

	if !gpuOK {
		tips = append(tips, tr("· 40HX not detected: make sure the card is seated and the NVIDIA driver is installed", "· 40HX не обнаружена: убедитесь, что карта установлена и драйвер NVIDIA стоит", "· 未检测到 40HX: 确认显卡已插且 NVIDIA 驱动已安装"))
	}
	if sbOn && !efi.Signed {
		tips = append(tips, tr("· Secure Boot is on and the deployed EFI is unsigned: disable Secure Boot in BIOS or sign the EFI with an enrolled db key", "· Secure Boot включён, а EFI не подписан: отключите Secure Boot в BIOS или подпишите EFI ключом из db", "· Secure Boot 已开启且 EFI 未签名: 请在 BIOS 关闭 Secure Boot 或使用已登记密钥签名 EFI"))
	}
	if hxcore.FirmwareIsLegacy() {
		tips = append(tips, tr("· Legacy BIOS+MBR detected: convert to GPT/UEFI (mbr2gpt) to use 40HXUNLK.EFI", "· Обнаружен Legacy BIOS+MBR: преобразуйте в GPT/UEFI (mbr2gpt) для работы 40HXUNLK.EFI", "· 检测到 Legacy BIOS+MBR: 需转换为 GPT/UEFI (mbr2gpt) 才能运行 40HXUNLK.EFI"))
	}
	if fsOn {
		tips = append(tips, tr("· Fast Startup is on: cold-boot or disable Fast Startup so the EFI runs at every boot", "· Быстрый запуск включён: отключите его, чтобы EFI выполнялся при каждом включении", "· 快速启动已开启: 建议关闭以确保每次开机都执行 EFI"))
	}
	if adviseGen3 && st.Unlocked && !hxcore.Gen3Reached(st.Speed) {
		if regVal, ok := hxcore.PcieLinkSpeedRegistrySetting(); !ok || regVal&0x5 != 0x5 {
			tips = append(tips, tr("· RMPcieLinkSpeed=0x5 is missing: run 40HXInstaller.exe -gen3-enable and shut down fully before starting through 40HX Unlock", "· Отсутствует RMPcieLinkSpeed=0x5: запустите 40HXInstaller.exe -gen3-enable и полностью выключите ПК перед загрузкой через 40HX Unlock", "· 缺少 RMPcieLinkSpeed=0x5: 请运行 40HXInstaller.exe -gen3-enable 并完全关机，再通过 40HX Unlock 启动"))
		} else if !missing && refused {
			tips = append(tips, tr("· Collect 40HXInstaller.exe -gen3-status and compare with the stock driver in the same slot",
				"· Сохраните вывод 40HXInstaller.exe -gen3-status и сравните со штатным драйвером в том же слоте",
				"· 保存 40HXInstaller.exe -gen3-status 的输出并在同一插槽上与原版驱动进行比较"))
		} else if !missing && st.Speed != 0 && hxcore.Gen3Reached(st.MaxSpeed) {
			tips = append(tips, tr("· Run 40HXInstaller.exe -gen3 as administrator to switch the PCIe link to Gen3", "· Запустите 40HXInstaller.exe -gen3 от имени администратора для переключения PCIe на Gen3", "· 请以管理员运行 40HXInstaller.exe -gen3 以将 PCIe 切换至 Gen3"))
		}
	}
	if adviseGen3 && !taskOK {
		tips = append(tips, tr("· Gen3 logon task is not registered: run 40HXInstaller.exe -gen3-enable", "· Задача автозапуска Gen3 не зарегистрирована: запустите 40HXInstaller.exe -gen3-enable", "· Gen3 登录任务未注册: 请运行 40HXInstaller.exe -gen3-enable"))
	}

	if len(tips) > 0 {
		w(tr("\nSuggestions:\n%s\n", "\nРекомендации:\n%s\n", "\n建议:\n%s\n"), strings.Join(tips, "\n"))
	}
	popupTip := ""
	if len(tips) > 0 {
		popupTip = tr("\n\n▶ Next step: ", "\n\n▶ Следующий шаг: ", "\n\n▶ 下一步: ") + strings.SplitN(tips[0], "\n", 2)[0]
	}

	w("%s", tr("\n========== Environment ==========\n", "\n========== Окружение ==========\n", "\n========== 环境 ==========\n"))
	w("  OS      : %s\n", osVersion())
	w(tr("  Administrator : %s   Tool version: "+hxcore.Version+"\n", "  Администратор : %s   Версия инструмента: "+hxcore.Version+"\n", "  管理员   : %s   工具版本: "+hxcore.Version+"\n"),
		map[bool]string{true: tr("yes", "да", "是"), false: tr("no", "нет", "否")}[isAdmin()])
	w("  RM escape OK  : %v   CUDA probe OK: %v\n", st.RmOK, st.CudaOK)
	w("  Thresholds    : dp4a >= %.1f TOPS, WMMA FP16 >= %.1f TFLOPS\n",
		hxcore.Dp4aUnlockThresholdTOPS, hxcore.WmmaFP16UnlockThresholdTFLOP)
	if len(st.TransportErrs) > 0 {
		w("  RM notes      : %s\n", strings.Join(st.TransportErrs, "; "))
	}
	if st.CudaErr != "" {
		w("  CUDA note     : %s\n", st.CudaErr)
	}
	if gen3Status != "" {
		w("\n========== PCIe task log ==========\n%s\n", gen3Status)
	}

	out := sb.String()
	dir, out := collectLogs(out)
	fmt.Println(out)
	copied := copyToClipboard(out)
	note := ""
	if copied {
		note = tr("\n\nThe full diagnostics were copied to the clipboard.", "\n\nПолная диагностика скопирована в буфер обмена.", "\n\n完整诊断已复制到剪贴板。")
	}
	ok := st.Unlocked && len(pauses) == 0 && (hxcore.Gen3Reached(st.Speed) || target == 2 && hxcore.Gen2Reached(st.Speed))
	msgbox(guiHead+popupTip+tr("\n\nThe full diagnostics were written to:\n", "\n\nПолная диагностика записана в:\n", "\n\n完整诊断已写入:\n")+filepath.Join(dir, "diagnose.txt")+note,
		map[bool]uint{true: 0x40, false: 0x30}[ok])
}

func main() {
	hxcore.InitLanguage(os.Args)
	jsonMode := hasArg("-json")
	if len(os.Args) < 2 || (os.Args[1] != "-elevated" && !hasArg("-elevated")) {
		if !isAdmin() {
			selfElevate()
			return
		}
	}
	dir := logsDir()
	if !jsonMode {
		if f, err := os.Create(filepath.Join(dir, "40HXCheck.log")); err == nil {
			os.Stdout = f
			os.Stderr = f
			fmt.Fprintf(f, "==== 40HXCheck %s ====\n", time.Now().Format("2006-01-02 15:04:05"))
		}
	}
	if jsonMode {
		runJSON()
		return
	}
	check()
}

func hasArg(name string) bool {
	for _, a := range os.Args {
		if a == name {
			return true
		}
	}
	return false
}

func runJSON() {
	st := hxcore.ProbeUnlockState(true)
	efi := collectEFIFacts()
	aspm := "unknown"
	var ac, dc uint32
	if a, d, ok := hxcore.ASPMSavings(); ok {
		ac, dc = a, d
		if a == 0 && d == 0 {
			aspm = "off"
		} else {
			aspm = "on"
		}
	}
	os.Exit(writeJSONReport(*st, efi, aspm, ac, dc))
}
