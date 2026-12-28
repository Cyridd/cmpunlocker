package main

import (
	"fmt"
	"strings"

	hxcore "40hxcore"
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

type statusItem struct {
	name string
	ok   bool
	note string
}

func scanStatus() []statusItem {
	var items []statusItem
	legacy := hxcore.FirmwareIsLegacy()
	items = append(items, statusItem{tr("Boot mode", "Режим загрузки", "引导模式"), !legacy,
		map[bool]string{true: "UEFI (OK)", false: tr("Legacy+MBR — convert to GPT with mbr2gpt", "Legacy+MBR — преобразуйте в GPT через mbr2gpt", "Legacy+MBR — 需 mbr2gpt 转 GPT")}[legacy]})
	sbOn := hxcore.SecureBootOn()
	items = append(items, statusItem{"Secure Boot", !sbOn,
		map[bool]string{true: tr("on (disable or sign EFI)", "включён (отключите или подпишите EFI)", "开启(关闭或签名 EFI)"), false: tr("off (OK)", "выкл (OK)", "关闭 (OK)")}[sbOn]})
	gpuOK := hxcore.FindGPU()
	items = append(items, statusItem{tr("40HX GPU", "Видеокарта 40HX", "40HX 显卡"), gpuOK,
		map[bool]string{true: tr("detected", "обнаружена", "已检测到"), false: tr("not detected", "не обнаружена", "未检测到")}[gpuOK]})

	espEFI := false
	if esp := hxcore.MountESP(); esp != "" {
		espEFI = verifyInstalledFuse(esp) == nil
		hxcore.UnmountESP(esp)
	}
	items = append(items, statusItem{tr("ESP unlock EFI", "EFI разблокировки на ESP", "ESP 解锁 EFI"), espEFI,
		map[bool]string{true: tr("current EFI deployed", "актуальный EFI установлен", "已部署当前 EFI"), false: tr("missing or outdated", "отсутствует или устарел", "缺失或已过期")}[espEFI]})

	bootOK := find40HXBootGUID() != ""
	items = append(items, statusItem{tr("Firmware boot entry", "Запись загрузки прошивки", "固件启动项"), bootOK,
		map[bool]string{true: tr("present", "присутствует", "已创建"), false: tr("not created", "не создана", "未创建")}[bootOK]})

	gen2 := hxcore.ScheduledPCIeTarget("") == 2
	items = append(items, statusItem{"Gen2 only", gen2, ""})
	regVal, regOK := hxcore.PcieLinkSpeedRegistrySetting()
	gen3RegOK := gen2 && (!regOK || regVal != 0x5) || !gen2 && regOK && regVal&0x5 == 0x5
	items = append(items, statusItem{"RMPcieLinkSpeed", gen3RegOK,
		map[bool]string{true: fmt.Sprintf("0x%x (OK)", regVal), false: tr("not set to 0x5", "не задан (0x5)", "未设为 0x5")}[gen3RegOK]})

	taskOK := currentPCIeTask() != 0
	items = append(items, statusItem{tr("PCIe login task", "Задача входа PCIe", "PCIe 登录任务"), taskOK,
		map[bool]string{true: tr("registered", "зарегистрирована", "已注册"), false: tr("PCIe task missing or outdated", "задача PCIe отсутствует или устарела", "PCIe 任务缺失或过期")}[taskOK]})

	fsOn := hxcore.FastStartupOn()
	items = append(items, statusItem{tr("Fast Startup", "Быстрый запуск", "快速启动"), !fsOn,
		map[bool]string{true: tr("on", "включён", "开启"), false: tr("off (OK)", "выкл (OK)", "关闭 (OK)")}[fsOn]})
	if ac, dc, aspmOK := hxcore.ASPMSavings(); aspmOK {
		off := ac == 0 && dc == 0
		items = append(items, statusItem{"PCIe ASPM", off,
			map[bool]string{true: tr("off (OK)", "выкл (OK)", "关闭 (OK)"), false: fmt.Sprintf("on (AC=%d DC=%d)", ac, dc)}[off]})
	}
	return items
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
	mw                                       *walk.MainWindow
	log                                      *guiLog
	teLog                                    *walk.TextEdit
	tip                                      *walk.Label
	langBox                                  *walk.ComboBox
	langLabel                                *walk.Label
	gbInstall, gbGen3, gbLog                 *walk.GroupBox
	lblGen3Info                              *walk.Label
	busyBy                                   string
	lastScan                                 []statusItem
	ckEfi, ckGen3, ckRebar                   *walk.CheckBox
	ckDevid, ckDisplay, ckDisplayGSP, ckGen2 *walk.CheckBox
	ckDPPlus                                 *walk.CheckBox
	pbDisplayCheck, pbDisplayOff             *walk.PushButton
	ckGsp, ckFast, ckAspm                    *walk.CheckBox
	ckPerf                                   *walk.CheckBox
	pbInstall, pbFull                        *walk.PushButton
	pbGen3Now, pbGen3Status                  *walk.PushButton
	pbGen3Disable                            *walk.PushButton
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
		st.gbInstall.SetTitle(tr("1. Components and environment (missing items are preselected)", "1. Компоненты и окружение (недостающие пункты выбраны)", "① 组件安装与环境设置 (缺失项自动预勾)"))
	}
	if st.gbGen3 != nil {
		st.gbGen3.SetTitle(tr("2. PCIe activation (nvlddmkm RM, no third-party kernel drivers)", "2. Активация PCIe (RM nvlddmkm, без сторонних драйверов ядра)", "② PCIe 激活 (通过 nvlddmkm RM，无第三方内核驱动)"))
	}
	if st.gbLog != nil {
		st.gbLog.SetTitle(tr("3. Operation log (live)", "3. Журнал операций (онлайн)", "③ 操作日志 (实时)"))
	}
	if st.lblGen3Info != nil {
		st.lblGen3Info.SetText(tr(
			"Gen2 only limits the logon and manual requests. A faster active link stays unchanged.",
			"Режим Gen2 ограничивает запросы при входе и вручную. Уже достигнутая скорость не снижается.",
			"仅 Gen2 限制登录和手动请求，不会降低现有高速链路。"))
	}
	if st.ckEfi != nil {
		st.ckEfi.SetText(tr("Install EFI and boot entry (PCIe Gen3, RT cores, Compute)", "Установить EFI и запись загрузки (PCIe Gen3, RT-ядра, вычисления)", "安装 EFI 和启动项（PCIe Gen3、RT 核心、算力解锁）"))
		st.ckGen3.SetText(tr("Configure PCIe logon task", "Настроить задачу PCIe при входе", "配置 PCIe 登录任务"))
		st.ckGen2.SetText(tr("Gen2 only", "Только Gen2", "仅 Gen2"))
		st.ckDevid.SetText(tr("Optional auto DEVID swap (36 SM -> RTX 2070, 34 SM -> RTX 2060 SUPER)", "Опциональный авто-свап DEVID (36 SM -> RTX 2070, 34 SM -> RTX 2060 SUPER)", "可选自动 DEVID 切换 (36 SM -> RTX 2070, 34 SM -> RTX 2060 SUPER)"))
		st.ckRebar.SetText(tr("Experimental ReBAR relocation (8 GB BAR1)", "Экспериментальное перемещение ReBAR (BAR1 8 ГБ)", "实验性 ReBAR 地址重分配 (8 GB BAR1)"))
		st.ckGsp.SetText(tr("Disable GSP (optional)", "Отключить GSP (необязательно)", "关闭 GSP（可选）"))
		st.ckDisplay.SetText(tr("Experimental ASUS video outputs (V19)", "Видеовыходы ASUS (V19)", "实验性 ASUS 显示输出 (V19)"))
		st.ckDisplayGSP.SetText(tr("V19 with GSP on (1F06/1F07 only)", "V19 с GSP (только 1F06/1F07)", "V19 启用 GSP (仅 1F06/1F07)"))
		st.ckDPPlus.SetText(tr("J1 DP++ (passive DP to HDMI)", "J1 DP++ (пассивный DP → HDMI)", "J1 DP++（被动式 DP 转 HDMI）"))
		st.pbDisplayCheck.SetText(tr("Check display setup", "Проверить видеовыходы", "检查显示配置"))
		st.pbDisplayOff.SetText(tr("Restore display settings", "Вернуть настройки видеовыходов", "还原显示设置"))
		st.ckFast.SetText(tr("Power: disable Fast Startup", "Питание: отключить быстрый запуск", "电源: 关闭快速启动"))
		st.ckAspm.SetText(tr("Power: disable PCIe link power saving", "Питание: отключить энергосбережение PCIe", "电源: 关闭 PCIe 链路省电"))
		st.ckPerf.SetText(tr("Power: high-performance plan", "Питание: план высокой производительности", "电源: 高性能电源计划"))
	}
	if st.pbInstall != nil {
		st.pbInstall.SetText(tr("Install selected", "Установить выбранное", "安装所选组件"))
		st.pbFull.SetText(tr("Full installation", "Полная установка", "一键完整安装"))
		st.refreshPCIeTarget()
		st.pbGen3Status.SetText(tr("Check RM / PCIe status", "Проверить статус RM / PCIe", "查询 RM / PCIe 状态"))
		st.pbGen3Disable.SetText(tr("Remove PCIe task and setting", "Сбросить PCIe в Windows", "清除 Windows PCIe 设置"))
	}
}

func pcieTarget(gen2 bool) uint32 {
	if gen2 {
		return 2
	}
	return 3
}

func (st *guiState) refreshPCIeTarget() {
	target := pcieTarget(st.ckGen2.Checked())
	st.pbGen3Now.SetText(fmt.Sprintf(tr("Request Gen%d now", "Запросить Gen%d сейчас", "立即请求 Gen%d"), target))
}

func (st *guiState) displaySelection() {
	enabled := st.ckDisplay.Checked()
	if !enabled {
		st.ckDisplayGSP.SetChecked(false)
		st.ckDPPlus.SetChecked(false)
	}
	st.ckDisplayGSP.SetEnabled(enabled)
	st.ckDPPlus.SetEnabled(enabled)
	if enabled {
		st.ckGsp.SetChecked(false)
	}
	st.ckGsp.SetEnabled(!enabled)
}

func displayChoice(gsp, dpPlus bool) string {
	switch {
	case gsp && dpPlus:
		return displayDPPlusGSP
	case gsp:
		return displayGSP
	case dpPlus:
		return displayDPPlus
	default:
		return displayAuto
	}
}

// devidNotice explains the manual steps when the user ticks the DEVID swap box.
func (st *guiState) devidNotice() {
	if !st.ckDevid.Checked() {
		return
	}
	msgbox(tr("40HX Installer", "Установщик 40HX", "40HX 安装器"), tr(
		"The new PCI ID needs a matching NVIDIA driver. Until then, Windows may show a 3D Video Controller.\n\n1. Shut down fully and boot through 40HX Unlock.\n2. Remove the old driver with DDU and install the official NVIDIA driver for the new ID.\n3. Select Configure PCIe logon task and click Install selected.\n4. Shut down fully again, boot through 40HX Unlock and check RM / PCIe status.",
		"Новому PCI ID нужен соответствующий драйвер NVIDIA. До установки Windows может показывать карту как «3D-видеоконтроллер».\n\n1. Полностью выключите ПК и загрузитесь через 40HX Unlock.\n2. Удалите старый драйвер через DDU и установите официальный драйвер NVIDIA для нового ID.\n3. Отметьте «Настроить задачу PCIe при входе» и нажмите «Установить выбранное».\n4. Снова полностью выключите ПК, загрузитесь через 40HX Unlock и проверьте статус RM / PCIe.",
		"新的 PCI ID 需要对应的 NVIDIA 驱动。安装前 Windows 可能会将显卡显示为“3D 视频控制器”。\n\n1. 完全关机，通过 40HX Unlock 启动。\n2. 用 DDU 卸载旧驱动，再安装新 ID 对应的 NVIDIA 官方驱动。\n3. 勾选“配置 PCIe 登录任务”，点击“安装所选组件”。\n4. 再次完全关机，通过 40HX Unlock 启动，然后查询 RM / PCIe 状态。"), mbIconInfo)
}

// Keep modal dialogs on the GUI thread and validate V19 before any installation.
func (st *guiState) selectDisplayImage(changeID bool, action string) []byte {
	title := tr("40HX Display", "Видеовыходы 40HX", "40HX 显示输出")
	if changeID {
		msgbox(title, tr(
			"Install DEVID swap separately. Cold-boot through 40HX Unlock and install the matching NVIDIA driver. Then select video outputs with the DEVID box unchecked.",
			"Сначала отдельно включите смену DEVID. Выключите компьютер, загрузитесь через 40HX Unlock и установите подходящий драйвер NVIDIA. Затем выберите видеовыходы без галочки смены DEVID.",
			"请先单独启用 DEVID 切换。关机后通过 40HX Unlock 启动并安装相应的 NVIDIA 驱动。然后勾选显示输出，保持 DEVID 选项未勾选。"), mbIconWarn)
		return nil
	}
	gsp := tr("GSP will be disabled.", "GSP будет отключён.", "将关闭 GSP。")
	if action == displayGSP || action == displayDPPlusGSP {
		gsp = tr("GSP will be enabled. Requires active 1F06 or 1F07. Physical output on 1F06 is unverified.",
			"GSP будет включён. Нужен активный 1F06 или 1F07. Изображение на 1F06 пока не проверено.",
			"将开启 GSP，需要已启用的 1F06 或 1F07。尚未验证 1F06 的实际显示输出。")
	} else if action == displayDPPlus {
		gsp = tr("GSP will be disabled. Physical output on 1F06 is unverified.",
			"GSP будет отключён. Изображение на 1F06 пока не проверено.",
			"将关闭 GSP。尚未验证 1F06 的实际显示输出。")
	}
	if action == displayDPPlus || action == displayDPPlusGSP {
		gsp = tr("J1 DP++ requires a passive DP to HDMI adapter. ", "Для J1 DP++ нужен пассивный переходник DP → HDMI. ", "J1 DP++ 需要被动式 DP 转 HDMI 适配器。") + gsp
	}
	if !msgboxYesNo(title, fmt.Sprintf(tr(
		"Only for ASUS CG161P REV. 2.00 with populated ports. Select your original dump or a V19 image. The installer prepares V19 in memory and changes HDCP settings. %s\n\nKeep another GPU and a recovery boot entry available. Continue?",
		"Только ASUS CG161P REV. 2.00 с распаянными разъёмами. Выберите оригинальный дамп или V19. Установщик подготовит V19 в памяти и изменит настройки HDCP. %s\n\nДля восстановления нужны вторая видеокарта и резервная загрузочная запись. Продолжить?",
		"仅适用于已焊接接口的 ASUS CG161P REV. 2.00。请选择原始转储或 V19 映像。安装器会在内存中生成 V19 并修改 HDCP 设置。%s\n\n请准备备用显卡和恢复启动项。继续？"), gsp)) {
		return nil
	}
	dialog := walk.FileDialog{Title: tr("Select original ASUS dump or V19", "Выберите дамп ASUS или V19", "选择原始 ASUS 转储或 V19"), Filter: "ASUS VBIOS / V19 (*.rom, *.bin)|*.rom;*.bin|All files (*.*)|*.*"}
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
		fmt.Println("[!] Busy:", st.busyBy, "— skipped", what)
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
		for _, b := range []*walk.PushButton{st.pbInstall, st.pbFull, st.pbGen3Now, st.pbGen3Status, st.pbGen3Disable, st.pbDisplayCheck, st.pbDisplayOff} {
			if b != nil {
				b.SetEnabled(on)
			}
		}
	})
}

func (st *guiState) summaryText(items []statusItem) string {
	m := map[string]statusItem{}
	for _, it := range items {
		m[it.name] = it
	}
	if it, ok := m[tr("40HX GPU", "Видеокарта 40HX", "40HX 显卡")]; ok && !it.ok {
		return tr("WARNING: CMP 40HX not detected — check card and driver first", "ВНИМАНИЕ: CMP 40HX не обнаружена — проверьте карту и драйвер", "⚠ 未检测到 CMP 40HX — 请先确认显卡和驱动")
	}
	var warns []string
	if it, ok := m["Secure Boot"]; ok && !it.ok {
		warns = append(warns, tr("Secure Boot enabled", "Secure Boot включён", "Secure Boot 已开启"))
	}
	if it, ok := m[tr("Boot mode", "Режим загрузки", "引导模式")]; ok && !it.ok {
		warns = append(warns, tr("Legacy+MBR (convert with mbr2gpt)", "Legacy+MBR (конвертируйте через mbr2gpt)", "Legacy+MBR (需 mbr2gpt)"))
	}
	if it, ok := m[tr("ESP unlock EFI", "EFI разблокировки на ESP", "ESP 解锁 EFI")]; ok && !it.ok {
		warns = append(warns, tr("EFI missing/outdated", "EFI отсутствует/устарел", "EFI 缺失/过期"))
	}
	if it, ok := m["RMPcieLinkSpeed"]; ok && !it.ok {
		if m["Gen2 only"].ok {
			warns = append(warns, tr("Gen2 task still has the Gen3 registry setting", "Для задачи Gen2 остался параметр Gen3 в реестре", "Gen2 任务仍有 Gen3 注册表设置"))
		} else {
			warns = append(warns, "RMPcieLinkSpeed != 0x5")
		}
	}
	if it, ok := m[tr("PCIe login task", "Задача входа PCIe", "PCIe 登录任务")]; ok && !it.ok {
		warns = append(warns, it.note)
	}
	if len(warns) == 0 {
		return tr("Environment ready (no third-party kernel drivers required).", "Окружение готово (сторонние драйверы ядра не требуются).", "✓ 环境就绪（无需第三方内核驱动）。")
	}
	return "⚠ " + strings.Join(warns, "; ")
}

func (st *guiState) scanOnce() {
	items := scanStatus()
	st.lastScan = items
	tip := st.summaryText(items)
	if reasons := hxcore.PCIePauses(); len(reasons) > 0 {
		tip = tr("PCIe requests paused. See the log for recovery instructions.", "Запросы PCIe приостановлены. Инструкции по восстановлению в журнале.", "PCIe 请求已暂停。请查看日志中的恢复说明。")
		for _, reason := range reasons {
			fmt.Println(reason)
		}
	}
	st.sync(func() {
		if st.tip != nil {
			st.tip.SetText(tip)
		}
	})
}

func (st *guiState) applySmartDefaults() {
	items := st.lastScan
	if len(items) == 0 {
		items = scanStatus()
		st.lastScan = items
	}
	flags := map[string]bool{}
	for _, it := range items {
		flags[it.name] = it.ok
	}
	if !flags[tr("40HX GPU", "Видеокарта 40HX", "40HX 显卡")] {
		st.sync(func() {
			for _, ck := range []*walk.CheckBox{st.ckEfi, st.ckGen3, st.ckDevid, st.ckRebar, st.ckGsp, st.ckFast, st.ckAspm, st.ckPerf, st.ckDisplay, st.ckDisplayGSP, st.ckGen2} {
				ck.SetChecked(false)
			}
			st.ckGen2.SetChecked(flags["Gen2 only"])
			st.refreshPCIeTarget()
			st.displaySelection()
		})
		return
	}
	needEfi := flags[tr("Boot mode", "Режим загрузки", "引导模式")] &&
		(!flags[tr("ESP unlock EFI", "EFI разблокировки на ESP", "ESP 解锁 EFI")] || !flags[tr("Firmware boot entry", "Запись загрузки прошивки", "固件启动项")])
	needGen3 := !flags["RMPcieLinkSpeed"] || !flags[tr("PCIe login task", "Задача входа PCIe", "PCIe 登录任务")]
	needFast := !flags[tr("Fast Startup", "Быстрый запуск", "快速启动")]
	needAspm := false
	if v, ok := flags["PCIe ASPM"]; ok {
		needAspm = !v
	}
	needPerf := !hxcore.HighPerfPlanActive()
	st.sync(func() {
		st.ckEfi.SetChecked(needEfi)
		st.ckGen3.SetChecked(needGen3)
		st.ckGen2.SetChecked(flags["Gen2 only"])
		st.refreshPCIeTarget()
		st.ckDevid.SetChecked(false)
		st.ckDisplay.SetChecked(false)
		st.displaySelection()
		st.ckRebar.SetChecked(false)
		st.ckGsp.SetChecked(false)
		st.ckFast.SetChecked(needFast)
		st.ckAspm.SetChecked(needAspm)
		st.ckPerf.SetChecked(needPerf)
	})
}

func runGUI() {
	st := &guiState{log: &guiLog{}}

	createErr := MainWindow{
		AssignTo: &st.mw,
		Title:    tr("CMP 40HX Unlock Manager "+hxcore.Version, "Менеджер разблокировки CMP 40HX "+hxcore.Version, "CMP 40HX 解锁管理器 "+hxcore.Version),
		MinSize:  Size{Width: 760, Height: 600},
		Size:     Size{Width: 840, Height: 720},
		Layout:   VBox{Spacing: 6},
		Children: []Widget{
			Composite{
				Layout: HBox{Spacing: 6},
				Children: []Widget{
					Label{AssignTo: &st.langLabel, Text: tr("Language:", "Язык:", "语言：")},
					ComboBox{AssignTo: &st.langBox, Model: []string{"English", "Русский", "中文"}, CurrentIndex: languageIndex(), OnCurrentIndexChanged: func() {
						if st.langBox == nil || !setLanguage(st.langBox.CurrentIndex()) {
							return
						}
						st.refreshTexts()
						fmt.Println(tr("[i] Language changed.", "[i] Язык изменен.", "[i] 语言已切换。"))
					}},
				},
			},
			GroupBox{
				AssignTo: &st.gbInstall,
				Title:    tr("1. Components and environment", "1. Компоненты и окружение", "① 组件安装与环境设置"),
				Layout:   VBox{Spacing: 4},
				Children: []Widget{
					Label{AssignTo: &st.tip, Text: tr("Scanning environment...", "Проверка окружения...", "正在扫描环境…")},
					Composite{
						Layout: Grid{Columns: 2},
						Children: []Widget{
							CheckBox{AssignTo: &st.ckEfi},
							CheckBox{AssignTo: &st.ckGen3},
							CheckBox{AssignTo: &st.ckDevid, OnClicked: st.devidNotice},
							CheckBox{AssignTo: &st.ckRebar},
							CheckBox{AssignTo: &st.ckGsp},
							CheckBox{AssignTo: &st.ckFast},
							CheckBox{AssignTo: &st.ckAspm},
							CheckBox{AssignTo: &st.ckPerf},
						},
					},
					Composite{
						Layout: Grid{Columns: 2},
						Children: []Widget{
							CheckBox{AssignTo: &st.ckDisplay, OnClicked: st.displaySelection},
							CheckBox{AssignTo: &st.ckDisplayGSP, Enabled: false, OnClicked: st.displaySelection},
							CheckBox{AssignTo: &st.ckDPPlus, Enabled: false, OnClicked: st.displaySelection},
							HSpacer{},
							PushButton{AssignTo: &st.pbDisplayCheck, OnClicked: func() { st.displayAction(displayStatus) }},
							PushButton{AssignTo: &st.pbDisplayOff, OnClicked: func() { st.displayAction(displayOff) }},
						},
					},
					Composite{
						Layout: HBox{},
						Children: []Widget{
							PushButton{AssignTo: &st.pbInstall, OnClicked: func() {
								if !st.begin("installSelected") {
									return
								}
								sel := map[string]bool{
									"efi":   st.ckEfi.Checked(),
									"gen3":  st.ckGen3.Checked(),
									"gen2":  st.ckGen2.Checked(),
									"devid": st.ckDevid.Checked(),
									"rebar": st.ckRebar.Checked(),
									"gsp":   st.ckGsp.Checked(),
									"fast":  st.ckFast.Checked(),
									"aspm":  st.ckAspm.Checked(),
									"perf":  st.ckPerf.Checked(),
								}
								var image []byte
								var action string
								if st.ckDisplay.Checked() {
									action = displayChoice(st.ckDisplayGSP.Checked(), st.ckDPPlus.Checked())
									image = st.selectDisplayImage(sel["devid"], action)
									if image == nil {
										st.end()
										return
									}
								}
								go st.installSelected(sel, action, image)
							}},
							PushButton{AssignTo: &st.pbFull, OnClicked: func() {
								target := pcieTarget(st.ckGen2.Checked())
								if !st.begin("install") {
									return
								}
								go func() {
									defer st.end()
									st.setActionsEnabled(false)
									defer st.setActionsEnabled(true)
									ok, partial := install(target)
									st.finishInstall(ok, partial)
								}()
							}},
						},
					},
				},
			},
			GroupBox{
				AssignTo: &st.gbGen3,
				Title:    tr("2. PCIe activation", "2. Активация PCIe", "② PCIe 激活"),
				Layout:   VBox{Spacing: 4},
				Children: []Widget{
					Label{AssignTo: &st.lblGen3Info},
					Composite{
						Layout: HBox{},
						Children: []Widget{
							CheckBox{AssignTo: &st.ckGen2, OnClicked: func() {
								st.ckGen3.SetChecked(true)
								st.refreshPCIeTarget()
							}},
							PushButton{AssignTo: &st.pbGen3Now, OnClicked: func() {
								target := pcieTarget(st.ckGen2.Checked())
								if !st.begin("gen3") {
									return
								}
								go func() {
									defer st.end()
									st.setActionsEnabled(false)
									defer st.setActionsEnabled(true)
									pcieMain(target, hxcore.DefaultGen3Delay)
									st.scanOnce()
								}()
							}},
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
									configureWindowsPCIe(0)
									st.scanOnce()
									st.applySmartDefaults()
								}()
							}},
						},
					},
				},
			},
			GroupBox{
				AssignTo: &st.gbLog,
				Title:    tr("3. Operation log (live)", "3. Журнал операций (онлайн)", "③ 操作日志 (实时)"),
				Layout:   VBox{},
				Children: []Widget{
					TextEdit{AssignTo: &st.teLog, ReadOnly: true, VScroll: true, MinSize: Size{Height: 160}, StretchFactor: 2},
				},
			},
		},
	}.Create()
	if createErr != nil {
		msgbox(tr("40HX Installer", "Установщик 40HX", "40HX 安装器"), "GUI init failed: "+createErr.Error(), mbIconError)
		return
	}
	st.log.mw = st.mw
	st.log.te = st.teLog
	AttachLogSink(st.log)
	st.refreshTexts()

	fmt.Println("CMP 40HX Unlock Manager " + hxcore.Version + " started (driverless mode).")
	go func() {
		st.setActionsEnabled(false)
		defer st.setActionsEnabled(true)
		st.scanOnce()
		st.applySmartDefaults()
	}()
	st.mw.Run()
}

func (st *guiState) installSelected(sel map[string]bool, action string, displayImage []byte) {
	defer st.end()
	st.setActionsEnabled(false)
	defer st.setActionsEnabled(true)

	if displayImage == nil || sel["efi"] || sel["gen3"] {
		removeLegacyGen2Artifacts()
	}
	efiOK := !sel["efi"] || installEFI()
	ok := efiOK
	partial := false
	onlyDisplay := displayImage != nil && !sel["efi"] && !sel["gen3"] && !sel["rebar"] && !sel["fast"] && !sel["aspm"] && !sel["perf"]
	if efiOK && sel["efi"] && !sel["rebar"] && !applyRebarLoadOption(false) {
		ok = false
	}
	if sel["gen3"] && efiOK && !configureWindowsPCIe(pcieTarget(sel["gen2"])) {
		ok = false
	}
	if sel["devid"] && efiOK && !applyDevidSwapOption(true) {
		ok = false
	}
	if sel["rebar"] && efiOK && !applyRebarLoadOption(true) {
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
			fmt.Println("  [GSP] Failed:", err)
		} else {
			fmt.Println("  [GSP] EnableGpuFirmware=0 set (reboot required)")
		}
	}
	if sel["fast"] && hxcore.FastStartupOn() {
		if err := hxcore.SetFastStartupOff(); err != nil {
			partial = true
			fmt.Println("  [Power] Fast Startup:", err)
		} else {
			fmt.Println("  [Power] Fast Startup disabled")
		}
	}
	if sel["aspm"] {
		if err := hxcore.SetASPMOff(); err != nil {
			partial = true
			fmt.Println("  [Power] ASPM:", err)
		} else {
			fmt.Println("  [Power] PCIe ASPM disabled")
		}
	}
	if sel["perf"] && !hxcore.HighPerfPlanActive() {
		if err := hxcore.SetHighPerfPlan(); err != nil {
			partial = true
			fmt.Println("  [Power] High-performance plan:", err)
		} else {
			fmt.Println("  [Power] High-performance power plan enabled")
		}
	}
	if !ok {
		warning := tr("EFI or PCIe setup failed. Check the installation log before rebooting.", "Ошибка настройки EFI или PCIe. Перед перезагрузкой проверьте журнал установки.", "EFI 或 PCIe 设置失败。请在重启前检查安装日志。")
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
