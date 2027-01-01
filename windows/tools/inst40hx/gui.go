package main

import (
	"fmt"
	"strings"

	hxcore "40hxcore"
	"40hxcore/display"
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"golang.org/x/sys/windows"
)

type statusItem struct {
	name string
	ok   bool
	note string
}

// A nil field means unknown while scanning, or keep the existing policy when applying.
type efiSwitches struct {
	noLog, rebar, audio *bool
}

func readSwitch(root, name, on, off string) *bool {
	v, err := hxcore.ReadEFISwitch(root, name, on, off)
	if err != nil {
		fmt.Printf("[%s] %v\n", name, err)
		return nil
	}
	return &v
}

func scanStatus() ([]statusItem, efiSwitches) {
	var items []statusItem
	legacy := hxcore.FirmwareIsLegacy()
	items = append(items, statusItem{tr("Boot mode", "Режим загрузки", "引导模式"), !legacy,
		map[bool]string{true: "UEFI (OK)", false: tr("Legacy+MBR — convert to GPT with mbr2gpt", "Legacy+MBR — преобразуйте в GPT через mbr2gpt", "Legacy+MBR — 需 mbr2gpt 转 GPT")}[legacy]})
	sbOn := hxcore.SecureBootOn()
	items = append(items, statusItem{"Secure Boot", !sbOn,
		map[bool]string{true: tr("on (disable or sign EFI)", "включён (отключите или подпишите EFI)", "开启(关闭或签名 EFI)"), false: tr("off (OK)", "выключен (OK)", "关闭 (OK)")}[sbOn]})
	gpuOK := hxcore.FindGPU()
	items = append(items, statusItem{tr("40HX GPU", "Видеокарта 40HX", "40HX 显卡"), gpuOK,
		map[bool]string{true: tr("detected", "обнаружена", "已检测到"), false: tr("not detected", "не обнаружена", "未检测到")}[gpuOK]})

	espEFI := false
	var saved efiSwitches
	if esp := hxcore.MountESP(); esp != "" {
		espEFI = verifyInstalledFuse(esp) == nil
		root := esp + ":\\"
		saved.noLog = readSwitch(root, hxcore.NoLogPolicyFile, hxcore.NoLogPolicyEnabled, hxcore.NoLogPolicyDisabled)
		saved.audio = readSwitch(root, audioPolicyFile, audioPolicyEnabled, audioPolicyDisabled)
		saved.rebar = readSwitch(root, rebarPolicyFile, rebarPolicyEnabled, rebarPolicyDisabled)
		hxcore.UnmountESP(esp)
	}
	items = append(items, statusItem{tr("Unlock EFI file", "EFI-файл разблокировки", "解锁 EFI 文件"), espEFI,
		map[bool]string{true: tr("current EFI deployed", "актуальный EFI установлен", "已部署当前 EFI"), false: tr("missing or outdated", "отсутствует или устарел", "缺失或已过期")}[espEFI]})

	firmware, err := hxcore.RunOut("bcdedit.exe", "/enum", "firmware")
	bootOK := err == nil && find40HXBootGUIDInOutput(firmware) != ""
	if bootOK {
		saved.rebar = rebarBootSetting(firmware, saved.rebar)
	}
	items = append(items, statusItem{tr("BIOS boot entry", "Пункт загрузки в BIOS", "BIOS 启动项"), bootOK,
		map[bool]string{true: tr("present", "присутствует", "已创建"), false: tr("not created", "не создана", "未创建")}[bootOK]})

	fsOn := hxcore.FastStartupOn()
	items = append(items, statusItem{tr("Fast Startup", "Быстрый запуск", "快速启动"), !fsOn,
		map[bool]string{true: tr("on", "включён", "开启"), false: tr("off (OK)", "выключен (OK)", "关闭 (OK)")}[fsOn]})
	if ac, dc, aspmOK := hxcore.ASPMSavings(); aspmOK {
		off := ac == 0 && dc == 0
		items = append(items, statusItem{"PCIe ASPM", off,
			map[bool]string{true: tr("off (OK)", "выключен (OK)", "关闭 (OK)"), false: fmt.Sprintf(tr("on (AC=%d DC=%d)", "включён (AC=%d DC=%d)", "开启 (AC=%d DC=%d)"), ac, dc)}[off]})
	}
	return items, saved
}

type guiLog struct {
	mw *walk.MainWindow
	te *walk.TextEdit
}

func (g *guiLog) Write(p []byte) (int, error) {
	s := string(p)
	if g.mw != nil && g.te != nil {
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\r", "\n")
		s = strings.ReplaceAll(s, "\n", "\r\n")
		g.mw.Synchronize(func() { g.te.AppendText(s) })
	}
	return len(p), nil
}

type guiState struct {
	mw                           *walk.MainWindow
	log                          *guiLog
	teLog                        *walk.TextEdit
	tip                          *walk.Label
	langBox                      *walk.ComboBox
	langLabel                    *walk.Label
	lblUnlock, lblPower          *walk.Label
	lblDisplay                   *walk.Label
	gbInstall, gbGen3, gbLog     *walk.GroupBox
	lblGen3Info                  *walk.TextLabel
	busyBy                       string
	lastScan                     []statusItem
	lastPolicies, savedPolicies  efiSwitches
	ckEfi, ckDisplayGSP, ckRebar *walk.CheckBox
	ckDevid, ckDisplay           *walk.CheckBox
	pbDisplayCheck, pbDisplayOff *walk.PushButton
	ckGsp, ckFast, ckAspm        *walk.CheckBox
	ckPerf, ckAudio, ckNoLog     *walk.CheckBox
	pbInstall, pbFull            *walk.PushButton
	pbGen3Status, pbGen3Disable  *walk.PushButton
}

func (st *guiState) sync(f func()) {
	if st.mw != nil {
		st.mw.Synchronize(f)
	} else {
		f()
	}
}

func (st *guiState) refreshTexts() {
	if st.mw == nil {
		return
	}
	st.mw.SetTitle(tr("CMP 40HX Unlock Manager "+hxcore.Version, "Менеджер разблокировки CMP 40HX "+hxcore.Version, "CMP 40HX 解锁管理器 "+hxcore.Version))
	if st.langLabel != nil {
		st.langLabel.SetText(tr("Language:", "Язык:", "语言："))
	}
	if st.gbInstall != nil {
		st.gbInstall.SetTitle(tr("1. Install and set up (needed items are already ticked)", "1. Установка и настройка (нужное уже отмечено)", "① 安装与设置 (所需项已自动勾选)"))
	}
	if st.lblUnlock != nil {
		st.lblUnlock.SetText(tr("Unlock and driver", "Разблокировка и драйвер", "解锁与驱动"))
		st.lblPower.SetText(tr("Power", "Питание", "电源"))
		st.lblDisplay.SetText(tr("Video outputs and PCIe", "Видеовыходы и PCIe", "显示输出与 PCIe"))
	}
	if st.gbGen3 != nil {
		st.gbGen3.SetTitle(pcieTitle())
	}
	if st.gbLog != nil {
		st.gbLog.SetTitle(tr("3. Activity log", "3. Журнал действий", "③ 操作日志"))
	}
	if st.lblGen3Info != nil {
		st.lblGen3Info.SetText(hxcore.RTX2070PCIeHint())
	}
	if st.ckEfi != nil {
		st.ckEfi.SetText(tr("Install EFI and boot entry (unlock PCIe Gen3, RT cores, Compute)", "Установить EFI и запись загрузки (разблокировка PCIe Gen3, RT-ядер, вычислений)", "安装 EFI 和启动项（解锁 PCIe Gen3、RT 核心、算力）"))
		st.ckDisplayGSP.SetText(tr("Enable GSP (only if issues without it)", "Включить GSP (если без него проблемы)", "开启 GSP（仅当关闭时有问题）"))
		st.ckDevid.SetText(tr("Change DEVID (36 SM -> RTX 2070, 34 SM -> RTX 2060 SUPER)", "Сменить DEVID (36 SM -> RTX 2070, 34 SM -> RTX 2060 SUPER)", "更改 DEVID (36 SM -> RTX 2070, 34 SM -> RTX 2060 SUPER)"))
		st.ckRebar.SetText(tr("Experimental ReBAR relocation (8 GB BAR1)", "Экспериментальный ReBAR (BAR1 8 ГБ)", "实验性 ReBAR 重定位 (8 GB BAR1)"))
		st.ckAudio.SetText(tr("Experimental HDA audio output (10DE:10F9)", "Экспериментальный HDA-аудиовыход (10DE:10F9)", "实验性 HDA 音频输出 (10DE:10F9)"))
		st.ckGsp.SetText(tr("Disable GSP (restore standard mode)", "Отключить GSP (вернуть стандартный режим)", "关闭 GSP（恢复标准模式）"))
		st.ckDisplay.SetText(tr("ASUS RTX 2070 profile: PCIe Gen3, video outputs, 0 dB, tuning", "Профиль ASUS RTX 2070: PCIe Gen3, видеовыходы, 0 dB, разгон", "ASUS RTX 2070 配置：PCIe Gen3、显示输出、0 dB、超频"))
		st.pbDisplayCheck.SetText(tr("Check display setup", "Проверить видеовыходы", "检查显示配置"))
		st.pbDisplayOff.SetText(tr("Restore display settings", "Вернуть настройки видеовыходов", "还原显示设置"))
		st.ckFast.SetText(tr("Disable Fast Startup", "Отключить быстрый запуск", "关闭快速启动"))
		st.ckNoLog.SetText(tr("Disable EFI logs (S4)", "Отключить журналы EFI (S4)", "禁用 EFI 日志 (S4)"))
		st.ckNoLog.SetToolTipText(tr(
			"Use with hibernation to prevent EFI log writes to the ESP. Display checks need a fresh log.",
			"При гибернации предотвращает запись журналов EFI на ESP. Для проверки видеовыходов нужен свежий журнал.",
			"使用休眠时，防止 EFI 将日志写入 ESP。检查显示配置需要新日志。"))
		st.ckAspm.SetText(tr("Disable PCIe link power saving", "Отключить энергосбережение PCIe", "关闭 PCIe 链路省电"))
		st.ckPerf.SetText(tr("High-performance plan", "План высокой производительности", "高性能电源计划"))
	}
	if st.pbInstall != nil {
		st.pbInstall.SetText(tr("Install selected", "Установить выбранное", "安装所选组件"))
		st.pbFull.SetText(tr("Full installation", "Полная установка", "一键完整安装"))
		st.pbGen3Status.SetText(tr("Check RM / PCIe status", "Проверить статус RM / PCIe", "查询 RM / PCIe 状态"))
		st.pbGen3Disable.SetText(tr("Clean up old PCIe settings", "Удалить старые настройки PCIe", "清理旧 PCIe 设置"))
	}
}

func pcieTitle() string {
	return tr("2. PCIe: status and cleanup", "2. PCIe: статус и очистка", "② PCIe：状态与清理")
}

func displayChoice(disableGSP bool) string {
	if disableGSP {
		return displayNoGSP
	}
	return displayAuto
}

// devidNotice explains the manual steps when the user ticks the DEVID swap box.
func (st *guiState) devidNotice() {
	if !st.ckDevid.Checked() {
		return
	}
	msgbox(tr("40HX Installer", "Установщик 40HX", "40HX 安装器"), tr(
		"The new PCI ID needs a matching NVIDIA driver. Until then, Windows may show a 3D Video Controller.\n\n1. Shut down fully and boot through 40HX Unlock.\n2. Remove the old driver with DDU and install the official NVIDIA driver for the new ID.\n3. Shut down fully again, boot through 40HX Unlock and check RM / PCIe status.",
		"Новому PCI ID нужен соответствующий драйвер NVIDIA. До установки Windows может показывать карту как «3D-видеоконтроллер».\n\n1. Полностью выключите ПК и загрузитесь через 40HX Unlock.\n2. Удалите старый драйвер через DDU и установите официальный драйвер NVIDIA для нового ID.\n3. Снова полностью выключите ПК, загрузитесь через 40HX Unlock и проверьте статус RM / PCIe.",
		"新的 PCI ID 需要对应的 NVIDIA 驱动。安装前 Windows 可能会将显卡显示为“3D 视频控制器”。\n\n1. 完全关机，通过 40HX Unlock 启动。\n2. 用 DDU 卸载旧驱动，再安装新 ID 对应的 NVIDIA 官方驱动。\n3. 再次完全关机，通过 40HX Unlock 启动，然后查询 RM / PCIe 状态。"), mbIconInfo)
}

const retailVBIOSPage = "https://www.techpowerup.com/vgabios/222744/222744"

func displayImagePrompt(title string, mode display.Mode) Dialog {
	var dlg *walk.Dialog
	var choose, cancel *walk.PushButton
	return Dialog{
		AssignTo: &dlg, Title: title, DefaultButton: &choose, CancelButton: &cancel,
		Layout: VBox{Spacing: 10},
		Children: []Widget{
			TextLabel{MinSize: Size{Width: 490}, Text: tr(
				"Use only on ASUS CG161P REV. 2.00 with a populated J1 or J5 port. Keep a backup GPU and a fallback way to boot ready.",
				"Только для ASUS CG161P REV. 2.00 с распаянным разъёмом J1 или J5. Подготовьте запасную видеокарту и запасной способ загрузки.",
				"仅适用于已焊接 J1 或 J5 接口的 ASUS CG161P REV. 2.00。请准备备用显卡和备用启动方式。")},
			TextLabel{MinSize: Size{Width: 490}, Text: tr(
				"This profile adds:\n• J1 DisplayPort, including DP++ (passive adapter to HDMI)\n• J5 HDMI-A (DVI-D → HDMI)\n• 0 dB fan stop\n• GPU PCIe Gen3 capability and automatic Gen1/Gen2/Gen3 switching (also needs the 40HX Unlock EFI, which removes the Gen3 fuse lock; without the profile: Gen2 capability, Gen1 live speed)\n• in MSI Afterburner: Temperature Limit, voltage monitoring and control, Curve Editor",
				"Что даёт профиль:\n• DisplayPort на J1, включая DP++ (пассивный переходник на HDMI)\n• J5 HDMI-A (DVI-D → HDMI)\n• остановку вентиляторов (режим 0 dB)\n• PCIe Gen3 capability видеокарты и автоматическое переключение Gen1/Gen2/Gen3 (нужен также EFI 40HX Unlock, который снимает fuse-блокировку Gen3; без профиля: Gen2 capability, реальная скорость Gen1)\n• в MSI Afterburner: лимит температуры (Temperature Limit), мониторинг и настройку напряжения, редактор кривой (Curve Editor)",
				"此配置提供：\n• J1 DisplayPort，支持 DP++（可用无源转接头接 HDMI）\n• J5 HDMI-A (DVI-D → HDMI)\n• 0 dB 风扇停转\n• 显卡 PCIe Gen3 能力及 Gen1/Gen2/Gen3 自动切换（还需要 40HX Unlock EFI 解除 Gen3 熔丝锁；不启用此配置：Gen2 能力，实际速度 Gen1）\n• 在 MSI Afterburner 中：温度限制 (Temperature Limit)、电压监控与调节、曲线编辑器 (Curve Editor)")},
			Label{Text: tr("Download 222744.rom from TechPowerUp (VGA BIOS #222744).",
				"Скачайте 222744.rom с TechPowerUp (VGA BIOS №222744).",
				"请从 TechPowerUp 下载 222744.rom（VGA BIOS #222744）。")},
			Label{Text: "ASUS DUAL-RTX2070-O8G-EVO-V2-D2IS"},
			LinkLabel{
				MaxSize: Size{Width: 490},
				Text:    "<a href=\"" + retailVBIOSPage + "\">" + retailVBIOSPage + "</a>",
				OnLinkActivated: func(*walk.LinkLabelLink) {
					url, err := windows.UTF16PtrFromString(retailVBIOSPage)
					if err == nil {
						err = windows.ShellExecute(windows.Handle(dlg.Handle()), nil, url, nil, nil, windows.SW_SHOWNORMAL)
					}
					if err != nil {
						msgbox(title, tr("Open this address in your browser:", "Откройте этот адрес в браузере:", "请在浏览器中打开此地址：")+"\n"+retailVBIOSPage, mbIconWarn)
					}
				},
			},
			TextLabel{MinSize: Size{Width: 490}, Text: tr(
				"Select the downloaded file. The installer checks its SHA-256 and uses a software override. Never flash this ROM to the card.",
				"Выберите скачанный файл. Установщик проверит SHA-256 и применит VBIOS программно. Никогда не прошивайте этот ROM в видеокарту.",
				"请选择已下载的文件。安装器将验证 SHA-256 并使用软件覆盖。切勿将此 ROM 刷入显卡。")},
			TextLabel{MinSize: Size{Width: 490}, Text: tr(
				"The installer backs up and applies 13 display settings, including HDCP and I²C options.",
				"Установщик сохранит прежние значения и применит 13 настроек видеовыходов, включая HDCP и I²C.",
				"安装器会备份并应用 13 项显示设置，包括 HDCP 和 I²C 选项。")},
			Label{Text: displayGSPNotice(mode)},
			Composite{Layout: HBox{MarginsZero: true}, Children: []Widget{
				HSpacer{},
				PushButton{AssignTo: &choose, Text: tr("Select ROM…", "Выбрать ROM…", "选择 ROM…"), OnClicked: func() { dlg.Accept() }},
				PushButton{AssignTo: &cancel, Text: tr("Cancel", "Отмена", "取消"), OnClicked: func() { dlg.Cancel() }},
			}},
		},
	}
}

func (st *guiState) confirmDisplayImage(title, action string) bool {
	mode, err := retailMode(action, display.Stock)
	if err != nil {
		reportDisplay("", err)
		return false
	}
	result, err := displayImagePrompt(title, mode).Run(st.mw)
	if err != nil {
		reportDisplay("", err)
		return false
	}
	return result == walk.DlgCmdOK
}

// Keep modal dialogs on the GUI thread and validate the image before installation.
func (st *guiState) selectDisplayImage(changeID bool, action string) []byte {
	title := tr("40HX Display", "Видеовыходы 40HX", "40HX 显示输出")
	if changeID {
		msgbox(title, tr(
			"Install DEVID swap separately. Cold-boot through 40HX Unlock and install the matching NVIDIA driver. Then tick “ASUS RTX 2070 profile” and leave “Change DEVID” unticked.",
			"Сначала отдельно включите смену DEVID. Выключите компьютер, загрузитесь через 40HX Unlock и установите подходящий драйвер NVIDIA. Затем отметьте «Профиль ASUS RTX 2070», а «Сменить DEVID» не отмечайте.",
			"请先单独启用 DEVID 切换。关机后通过 40HX Unlock 启动并安装相应的 NVIDIA 驱动。然后勾选“ASUS RTX 2070 配置”，不要勾选“更改 DEVID”。"), mbIconWarn)
		return nil
	}
	if !st.confirmDisplayImage(title, action) {
		return nil
	}
	dialog := walk.FileDialog{Title: tr("Select ASUS RTX 2070 EVO V2 (222744.rom)", "Выберите ASUS RTX 2070 EVO V2 (222744.rom)", "选择 ASUS RTX 2070 EVO V2 (222744.rom)"), Filter: "VBIOS ROM (*.rom, *.bin)|*.rom;*.bin|All files (*.*)|*.*"}
	accepted, err := dialog.ShowOpen(st.mw)
	if err != nil {
		reportDisplay("", err)
		return nil
	}
	if !accepted {
		return nil
	}
	image, err := readDisplayProfile(dialog.FilePath, action)
	if err != nil {
		reportDisplay("", err)
		return nil
	}
	if !display.ValidRTX2070Image(image) && !msgboxYesNo(title, tr(
		"This file does not fit the RTX 2070 profile. The old V19 profile will be installed: it disables GSP and changes HDCP settings. Continue?",
		"Этот файл не подходит для профиля RTX 2070. Будет установлен старый V19: он отключает GSP и меняет настройки HDCP. Продолжить?",
		"此文件不适用于 RTX 2070 配置。将安装旧版 V19：它会关闭 GSP 并更改 HDCP 设置。是否继续？")) {
		return nil
	}
	return image
}

func (st *guiState) displayAction(action string) {
	if !st.begin(action) {
		return
	}
	if action == displayOff && !msgboxYesNo(tr("40HX Display", "Видеовыходы 40HX", "40HX 显示输出"), tr(
		"Disable the experimental display profile and restore saved driver settings?",
		"Отключить экспериментальный профиль видеовыходов и вернуть сохранённые настройки драйвера?",
		"要关闭实验性显示配置并还原已保存的驱动设置吗？")) {
		st.end()
		return
	}
	go func() {
		defer st.end()
		st.setActionsEnabled(false)
		defer st.setActionsEnabled(true)
		message, err := displayOption(action, nil)
		st.sync(func() { reportDisplay(message, err) })
	}()
}

func (st *guiState) begin(what string) bool {
	if st.busyBy != "" {
		fmt.Println(tr("[!] Wait for the current operation to finish.", "[!] Дождитесь окончания текущей операции.", "[!] 请等待当前操作完成。"))
		return false
	}
	st.busyBy = what
	return true
}

func (st *guiState) end() {
	st.sync(func() { st.busyBy = "" })
}

func (st *guiState) setActionsEnabled(on bool) {
	st.sync(func() {
		for _, b := range []*walk.PushButton{st.pbInstall, st.pbFull, st.pbGen3Status, st.pbGen3Disable, st.pbDisplayCheck, st.pbDisplayOff} {
			if b != nil {
				b.SetEnabled(on)
			}
		}
	})
}

func (st *guiState) summaryText(items []statusItem) (string, bool) {
	m := map[string]statusItem{}
	for _, it := range items {
		m[it.name] = it
	}
	if it, ok := m[tr("40HX GPU", "Видеокарта 40HX", "40HX 显卡")]; ok && !it.ok {
		return tr("CMP 40HX not detected — check card and driver first", "CMP 40HX не обнаружена — проверьте карту и драйвер", "⚠ 未检测到 CMP 40HX — 请先确认显卡和驱动"), false
	}
	var warns []string
	if it, ok := m["Secure Boot"]; ok && !it.ok {
		warns = append(warns, tr("Secure Boot enabled", "Secure Boot включён", "Secure Boot 已开启"))
	}
	if it, ok := m[tr("Boot mode", "Режим загрузки", "引导模式")]; ok && !it.ok {
		warns = append(warns, tr("Legacy+MBR (convert with mbr2gpt)", "Legacy+MBR (конвертируйте через mbr2gpt)", "Legacy+MBR (需 mbr2gpt)"))
	}
	if it, ok := m[tr("Unlock EFI file", "EFI-файл разблокировки", "解锁 EFI 文件")]; ok && !it.ok {
		warns = append(warns, tr("EFI missing/outdated", "EFI отсутствует/устарел", "EFI 缺失/过期"))
	}
	if len(warns) == 0 {
		return tr("All good. No third-party drivers needed.", "Всё в порядке. Сторонние драйверы не нужны.", "✓ 一切正常，无需第三方驱动。"), true
	}
	return "⚠ " + strings.Join(warns, "; "), false
}

func (st *guiState) scanOnce() {
	items, saved := scanStatus()
	st.lastScan = items
	st.lastPolicies = saved
	tip, good := st.summaryText(items)
	if reasons := hxcore.PCIePauses(); len(reasons) > 0 {
		good = false
		tip = tr("PCIe requests paused. See the log for recovery instructions.", "Запросы PCIe приостановлены. Инструкции по восстановлению в журнале.", "PCIe 请求已暂停。请查看日志中的恢复说明。")
		for _, reason := range reasons {
			fmt.Println(reason)
		}
	}
	st.sync(func() {
		if st.tip != nil {
			color := walk.RGB(176, 82, 0) // amber: needs attention
			if good {
				color = walk.RGB(16, 124, 16)
			}
			st.tip.SetTextColor(color)
			st.tip.SetText(tip)
			st.tip.Invalidate()
		}
	})
}

func (st *guiState) applySmartDefaults() {
	items := st.lastScan
	if len(items) == 0 {
		items, st.lastPolicies = scanStatus()
		st.lastScan = items
	}
	saved := st.lastPolicies
	if saved.noLog == nil || saved.audio == nil || saved.rebar == nil {
		fmt.Println(tr(
			"[EFI] Some settings could not be read. Leave unchecked to keep unknown settings.",
			"[EFI] Часть настроек недоступна. Оставьте флажки снятыми, чтобы сохранить неизвестные значения.",
			"[EFI] 部分设置无法读取。请勿勾选以保留未知设置。"))
	}
	st.sync(func() {
		st.savedPolicies = saved
		st.ckNoLog.SetChecked(saved.noLog != nil && *saved.noLog)
		st.ckNoLog.SetEnabled(true)
		st.ckAudio.SetChecked(saved.audio != nil && *saved.audio)
		st.ckRebar.SetChecked(saved.rebar != nil && *saved.rebar)
	})
	flags := map[string]bool{}
	for _, it := range items {
		flags[it.name] = it.ok
	}
	if !flags[tr("40HX GPU", "Видеокарта 40HX", "40HX 显卡")] {
		st.sync(func() {
			for _, ck := range []*walk.CheckBox{st.ckEfi, st.ckDisplayGSP, st.ckDevid, st.ckGsp, st.ckFast, st.ckAspm, st.ckPerf, st.ckDisplay} {
				ck.SetChecked(false)
			}
		})
		return
	}
	needEfi := flags[tr("Boot mode", "Режим загрузки", "引导模式")] &&
		(!flags[tr("Unlock EFI file", "EFI-файл разблокировки", "解锁 EFI 文件")] || !flags[tr("BIOS boot entry", "Пункт загрузки в BIOS", "BIOS 启动项")])
	needFast := !flags[tr("Fast Startup", "Быстрый запуск", "快速启动")]
	needAspm := false
	if v, ok := flags["PCIe ASPM"]; ok {
		needAspm = !v
	}
	st.sync(func() {
		st.ckEfi.SetChecked(needEfi)
		st.ckDisplayGSP.SetChecked(false)
		st.ckDevid.SetChecked(false)
		st.ckDisplay.SetChecked(false)
		st.ckGsp.SetChecked(false)
		st.ckFast.SetChecked(needFast)
		st.ckAspm.SetChecked(needAspm)
		st.ckPerf.SetChecked(false)
	})
}

func switchChange(saved *bool, checked bool) *bool {
	if checked == (saved != nil && *saved) {
		return nil
	}
	return &checked
}

func (st *guiState) policyChanges() efiSwitches {
	return efiSwitches{
		noLog: switchChange(st.savedPolicies.noLog, st.ckNoLog.Checked()),
		rebar: switchChange(st.savedPolicies.rebar, st.ckRebar.Checked()),
		audio: switchChange(st.savedPolicies.audio, st.ckAudio.Checked()),
	}
}

func (changes efiSwitches) apply() bool {
	ok := applyNoLogOption(changes.noLog)
	if changes.rebar != nil && !applyRebarLoadOption(*changes.rebar) {
		ok = false
	}
	if changes.audio != nil && !applyAudioOption(*changes.audio) {
		ok = false
	}
	return ok
}

func (st *guiState) window() MainWindow {
	bold := Font{Family: "Segoe UI", PointSize: 9, Bold: true}
	left := AlignHNearVCenter
	return MainWindow{
		AssignTo: &st.mw,
		Title:    tr("CMP 40HX Unlock Manager "+hxcore.Version, "Менеджер разблокировки CMP 40HX "+hxcore.Version, "CMP 40HX 解锁管理器 "+hxcore.Version),
		MinSize:  Size{Width: 780, Height: 640},
		Size:     Size{Width: 860, Height: 740},
		Font:     Font{Family: "Segoe UI", PointSize: 9},
		Layout:   VBox{Margins: Margins{Left: 14, Top: 12, Right: 14, Bottom: 12}, Spacing: 10},
		Children: []Widget{
			Composite{
				Layout: HBox{MarginsZero: true, Spacing: 8},
				Children: []Widget{
					Label{AssignTo: &st.tip, Font: Font{Family: "Segoe UI", PointSize: 11, Bold: true}, Text: tr("Scanning environment...", "Проверка окружения...", "正在扫描环境…")},
					HSpacer{},
					Label{AssignTo: &st.langLabel, Text: tr("Language:", "Язык:", "语言：")},
					ComboBox{AssignTo: &st.langBox, MinSize: Size{Width: 110}, MaxSize: Size{Width: 130}, Model: []string{"English", "Русский", "中文"}, CurrentIndex: languageIndex(), OnCurrentIndexChanged: func() {
						if st.langBox == nil || !setLanguage(st.langBox.CurrentIndex()) {
							return
						}
						st.refreshTexts()
						if st.busyBy == "" && st.begin("rescan") {
							go func() {
								defer st.end()
								st.scanOnce()
							}()
						}
						fmt.Println(tr("[i] Language changed.", "[i] Язык изменён.", "[i] 语言已切换。"))
					}},
				},
			},
			GroupBox{
				AssignTo: &st.gbInstall,
				Title:    tr("1. Install and set up", "1. Установка и настройка", "① 安装与设置"),
				Layout:   VBox{Spacing: 8},
				Children: []Widget{
					Composite{
						Layout: HBox{MarginsZero: true, Spacing: 32},
						Children: []Widget{
							Composite{
								Layout:    VBox{MarginsZero: true, Spacing: 6},
								Alignment: AlignHNearVNear,
								Children: []Widget{
									Label{AssignTo: &st.lblUnlock, Font: bold, Alignment: left},
									CheckBox{AssignTo: &st.ckEfi, Alignment: left},
									CheckBox{AssignTo: &st.ckRebar, Alignment: left},
									CheckBox{AssignTo: &st.ckDevid, Alignment: left, OnClicked: st.devidNotice},
									CheckBox{AssignTo: &st.ckGsp, Alignment: left, OnClicked: func() {
										if st.ckGsp.Checked() {
											st.ckDisplayGSP.SetChecked(false)
										}
									}},
									CheckBox{AssignTo: &st.ckAudio, Alignment: left},
								},
							},
							Composite{
								Layout:    VBox{MarginsZero: true, Spacing: 6},
								Alignment: AlignHNearVNear,
								Children: []Widget{
									Label{AssignTo: &st.lblPower, Font: bold, Alignment: left},
									CheckBox{AssignTo: &st.ckFast, Alignment: left},
									CheckBox{AssignTo: &st.ckNoLog, Alignment: left, Enabled: false},
									CheckBox{AssignTo: &st.ckAspm, Alignment: left},
									CheckBox{AssignTo: &st.ckPerf, Alignment: left},
								},
							},
							HSpacer{},
						},
					},
					VSeparator{},
					Label{AssignTo: &st.lblDisplay, Font: bold, Alignment: left},
					Composite{
						Layout: HBox{MarginsZero: true, Spacing: 24},
						Children: []Widget{
							CheckBox{AssignTo: &st.ckDisplay, OnCheckedChanged: func() {
								enabled := st.ckDisplay.Checked()
								st.ckDisplayGSP.SetEnabled(enabled)
								if !enabled {
									st.ckDisplayGSP.SetChecked(false)
								}
							}},
							CheckBox{AssignTo: &st.ckDisplayGSP, Enabled: false, OnClicked: func() {
								if st.ckDisplayGSP.Checked() {
									st.ckGsp.SetChecked(false)
								}
							}},
							HSpacer{},
						},
					},
					Composite{
						Layout: HBox{MarginsZero: true, Spacing: 8},
						Children: []Widget{
							PushButton{AssignTo: &st.pbDisplayCheck, OnClicked: func() { st.displayAction(displayStatus) }},
							PushButton{AssignTo: &st.pbDisplayOff, OnClicked: func() { st.displayAction(displayOff) }},
							HSpacer{},
						},
					},
					VSeparator{},
					Composite{
						Layout: HBox{MarginsZero: true, Spacing: 8},
						Children: []Widget{
							HSpacer{},
							PushButton{AssignTo: &st.pbInstall, MinSize: Size{Width: 190, Height: 32}, OnClicked: func() {
								if !st.begin("installSelected") {
									return
								}
								sel := map[string]bool{
									"efi":   st.ckEfi.Checked(),
									"devid": st.ckDevid.Checked(),
									"gsp":   st.ckGsp.Checked(),
									"fast":  st.ckFast.Checked(),
									"aspm":  st.ckAspm.Checked(),
									"perf":  st.ckPerf.Checked(),
								}
								var image []byte
								var action string
								if st.ckDisplay.Checked() {
									action = displayChoice(sel["gsp"])
									if st.ckDisplayGSP.Checked() {
										action = displayEnableGSP
									}
									image = st.selectDisplayImage(sel["devid"], action)
									if image == nil {
										st.end()
										return
									}
								}
								go st.installSelected(sel, action, image, st.policyChanges())
							}},
							PushButton{AssignTo: &st.pbFull, MinSize: Size{Width: 190, Height: 32}, Font: bold, OnClicked: func() {
								if !st.begin("install") {
									return
								}
								changes := st.policyChanges()
								go func() {
									defer st.end()
									st.setActionsEnabled(false)
									defer st.setActionsEnabled(true)
									ok, partial := install(changes)
									st.finishInstall(ok, partial)
								}()
							}},
						},
					},
				},
			},
			GroupBox{
				AssignTo: &st.gbGen3,
				Title:    pcieTitle(),
				Layout:   VBox{Spacing: 4},
				Children: []Widget{
					TextLabel{AssignTo: &st.lblGen3Info, MinSize: Size{Width: 440}},
					Composite{
						Layout: HBox{},
						Children: []Widget{
							PushButton{AssignTo: &st.pbGen3Status, OnClicked: func() {
								if !st.begin("gen3-status") {
									return
								}
								go func() {
									defer st.end()
									st.setActionsEnabled(false)
									defer st.setActionsEnabled(true)
									pcieMain(0, 0)
								}()
							}},
							PushButton{AssignTo: &st.pbGen3Disable, OnClicked: func() {
								if !st.begin("gen3-disable") {
									return
								}
								go func() {
									defer st.end()
									st.setActionsEnabled(false)
									defer st.setActionsEnabled(true)
									if err := removeLegacyPCIe(); err != nil {
										fmt.Println("[PCIe]", err)
										st.sync(func() { msgbox("40HX Installer", err.Error(), mbIconWarn) })
									}
									st.scanOnce()
									st.applySmartDefaults()
								}()
							}},
							HSpacer{},
						},
					},
				},
			},
			GroupBox{
				AssignTo: &st.gbLog,
				Title:    tr("3. Activity log", "3. Журнал действий", "③ 操作日志"),
				Layout:   VBox{},
				Children: []Widget{
					TextEdit{AssignTo: &st.teLog, ReadOnly: true, VScroll: true, Font: Font{Family: "Consolas", PointSize: 9}, MinSize: Size{Height: 120}, StretchFactor: 2},
				},
			},
		},
	}
}

func runGUI() {
	st := &guiState{log: &guiLog{}}
	if createErr := st.window().Create(); createErr != nil {
		msgbox(tr("40HX Installer", "Установщик 40HX", "40HX 安装器"), tr("Could not open the window: ", "Не удалось открыть окно: ", "无法打开窗口：")+createErr.Error(), mbIconError)
		return
	}
	st.log.mw = st.mw
	st.log.te = st.teLog
	AttachLogSink(st.log)
	st.refreshTexts()

	fmt.Println("CMP 40HX Unlock Manager " + hxcore.Version + tr(" started (no drivers needed).", " запущен (драйверы не нужны).", " 已启动（无需驱动）。"))
	go func() {
		st.setActionsEnabled(false)
		defer st.setActionsEnabled(true)
		st.scanOnce()
		st.applySmartDefaults()
	}()
	st.mw.Run()
}

func (changes efiSwitches) onlyPolicies(sel map[string]bool, displayImage []byte) bool {
	if changes == (efiSwitches{}) || displayImage != nil {
		return false
	}
	for _, checked := range sel {
		if checked {
			return false
		}
	}
	return true
}

func (st *guiState) installSelected(sel map[string]bool, action string, displayImage []byte, changes efiSwitches) {
	defer st.end()
	st.setActionsEnabled(false)
	defer st.setActionsEnabled(true)

	// A policy-only edit must leave PCIe tasks and drivers alone.
	if changes.onlyPolicies(sel, displayImage) {
		st.finishInstall(changes.apply(), false)
		return
	}
	if displayImage == nil || sel["efi"] {
		removeLegacyGen2Artifacts()
	}
	cleanupErr := removeLegacyPCIe()
	if cleanupErr != nil {
		fmt.Println("[PCIe]", cleanupErr)
		st.sync(func() { msgbox("40HX Installer", cleanupErr.Error(), mbIconWarn) })
	}
	efiOK := !sel["efi"] || installEFI(changes.noLog)
	ok := efiOK && changes.apply()
	partial := cleanupErr != nil
	onlyDisplay := displayImage != nil && !sel["efi"] && changes.rebar == nil && changes.audio == nil && !sel["fast"] && !sel["aspm"] && !sel["perf"]
	if sel["devid"] && efiOK && !applyDevidSwapOption(true) {
		ok = false
	}
	if displayImage != nil {
		if efiOK && !sel["devid"] {
			message, err := displayOption(action, displayImage)
			if err != nil {
				if onlyDisplay {
					st.sync(func() { reportDisplay(message, err) })
					st.finishInstall(false, false)
					return
				}
				partial = true
			}
			st.sync(func() { reportDisplay(message, err) })
		} else {
			partial = true
			fmt.Println(tr("[Display] Skipped. Complete EFI and any DEVID change first.", "[Display] Пропущено. Сначала завершите настройку EFI и смену DEVID, если она выбрана.", "[Display] 已跳过。请先完成 EFI 和所需的 DEVID 切换。"))
		}
	} else if sel["gsp"] {
		if err := setGspDisabled(); err != nil {
			partial = true
			fmt.Println(tr("  [GSP] Could not disable:", "  [GSP] Не удалось отключить:", "  [GSP] 关闭失败："), err)
		} else {
			fmt.Println(tr("  [GSP] Disabled (EnableGpuFirmware=0). Restart the computer.", "  [GSP] Отключён (EnableGpuFirmware=0). Перезагрузите компьютер.", "  [GSP] 已关闭 (EnableGpuFirmware=0)。请重启电脑。"))
		}
	}
	if sel["fast"] && hxcore.FastStartupOn() {
		if err := hxcore.SetFastStartupOff(); err != nil {
			partial = true
			fmt.Println(tr("  [Power] Could not disable Fast Startup:", "  [Питание] Не удалось отключить быстрый запуск:", "  [电源] 无法关闭快速启动："), err)
		} else {
			fmt.Println(tr("  [Power] Fast Startup disabled", "  [Питание] Быстрый запуск отключён", "  [电源] 已关闭快速启动"))
		}
	}
	if sel["aspm"] {
		if err := hxcore.SetASPMOff(); err != nil {
			partial = true
			fmt.Println(tr("  [Power] Could not disable PCIe power saving:", "  [Питание] Не удалось отключить энергосбережение PCIe:", "  [电源] 无法关闭 PCIe 省电："), err)
		} else {
			fmt.Println(tr("  [Power] PCIe power saving disabled", "  [Питание] Энергосбережение PCIe отключено", "  [电源] 已关闭 PCIe 省电"))
		}
	}
	if sel["perf"] && !hxcore.HighPerfPlanActive() {
		if err := hxcore.SetHighPerfPlan(); err != nil {
			partial = true
			fmt.Println(tr("  [Power] Could not enable the high-performance plan:", "  [Питание] Не удалось включить план высокой производительности:", "  [电源] 无法启用高性能计划："), err)
		} else {
			fmt.Println(tr("  [Power] High-performance plan enabled", "  [Питание] Включён план высокой производительности", "  [电源] 已启用高性能计划"))
		}
	}
	if !ok {
		warning := tr("EFI setup failed. Check the installation log before rebooting.", "Ошибка настройки EFI. Перед перезагрузкой проверьте журнал установки.", "EFI 设置失败。请在重启前检查安装日志。")
		fmt.Println(warning)
		st.sync(func() { msgbox("40HX Installer", warning, mbIconError) })
	}
	st.finishInstall(ok, partial)
}

func (st *guiState) finishInstall(ok, partial bool) {
	fmt.Println(tr("Rescanning status", "Повторная проверка состояния", "正在重新检查状态"))
	st.scanOnce()
	st.applySmartDefaults()
	switch {
	case !ok:
		fmt.Println(tr("Status rescan complete. Installation did not finish. Check the errors above before restarting.", "Проверка завершена. Установка не завершена. Перед перезагрузкой проверьте ошибки выше.", "状态检查完成。安装未完成，请先查看上面的错误再重启。"))
	case partial:
		fmt.Println(tr("Status rescan complete. Some settings were skipped or failed. Review the log above.", "Проверка завершена. Часть настроек пропущена или не применена. Проверьте журнал выше.", "状态检查完成。部分设置已跳过或失败，请查看上方日志。"))
	default:
		fmt.Println(tr("Status rescan complete. Review the results above. You can now close the installer.", "Проверка завершена. Посмотрите результаты выше. Установщик можно закрыть.", "状态检查完成。请查看上方操作结果。现在可以关闭安装程序。"))
	}
}
