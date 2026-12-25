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
		espEFI = efiFileCurrent(esp + ":\\EFI\\40HX\\40HXUNLK.EFI")
		hxcore.UnmountESP(esp)
	}
	items = append(items, statusItem{tr("ESP unlock EFI", "EFI разблокировки на ESP", "ESP 解锁 EFI"), espEFI,
		map[bool]string{true: tr("current EFI deployed", "актуальный EFI установлен", "已部署当前 EFI"), false: tr("missing or outdated", "отсутствует или устарел", "缺失或已过期")}[espEFI]})

	bootOK := find40HXBootGUID() != ""
	items = append(items, statusItem{tr("Firmware boot entry", "Запись загрузки прошивки", "固件启动项"), bootOK,
		map[bool]string{true: tr("present", "присутствует", "已创建"), false: tr("not created", "не создана", "未创建")}[bootOK]})

	regVal, regOK := hxcore.PcieLinkSpeedRegistrySetting()
	gen3RegOK := regOK && (regVal&0x5 == 0x5)
	items = append(items, statusItem{"RMPcieLinkSpeed", gen3RegOK,
		map[bool]string{true: fmt.Sprintf("0x%x (OK)", regVal), false: tr("not set to 0x5", "не задан (0x5)", "未设为 0x5")}[gen3RegOK]})

	taskOK, _, _ := hxcore.TaskInfo(hxcore.Gen3TaskName)
	items = append(items, statusItem{tr("Gen3 login task", "Задача входа Gen3", "Gen3 登录任务"), taskOK,
		map[bool]string{true: tr("registered", "зарегистрирована", "已注册"), false: tr("not registered", "не зарегистрирована", "未注册")}[taskOK]})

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
	mw                           *walk.MainWindow
	log                          *guiLog
	teLog                        *walk.TextEdit
	tip                          *walk.Label
	langBox                      *walk.ComboBox
	langLabel                    *walk.Label
	gbInstall, gbGen3, gbLog     *walk.GroupBox
	lblGen3Info                  *walk.Label
	busyBy                       string
	lastScan                     []statusItem
	ckEfi, ckGen3, ckRebar       *walk.CheckBox
	ckDevid, ckDisplay           *walk.CheckBox
	pbDisplayCheck, pbDisplayOff *walk.PushButton
	ckGsp, ckFast, ckAspm        *walk.CheckBox
	ckPerf                       *walk.CheckBox
	pbInstall, pbFull            *walk.PushButton
	pbGen3Now, pbGen3Status      *walk.PushButton
	pbGen3Disable                *walk.PushButton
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
		st.gbGen3.SetTitle(tr("2. PCIe Gen3 activation (nvlddmkm RM, no third-party kernel drivers)", "2. Активация PCIe Gen3 (RM nvlddmkm, без сторонних драйверов ядра)", "② PCIe Gen3 激活 (通过 nvlddmkm RM，无第三方内核驱动)"))
	}
	if st.gbLog != nil {
		st.gbLog.SetTitle(tr("3. Operation log (live)", "3. Журнал операций (онлайн)", "③ 操作日志 (实时)"))
	}
	if st.lblGen3Info != nil {
		st.lblGen3Info.SetText(tr(
			"40HXUNLK.EFI unlocks compute + PCIe Gen3 by default. Windows uses RMPcieLinkSpeed=0x5 and NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED (no WinRing0 / ThrottleStop).",
			"40HXUNLK.EFI по умолчанию разблокирует вычисления и PCIe Gen3. Windows использует RMPcieLinkSpeed=0x5 и NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED (без WinRing0 / ThrottleStop).",
			"40HXUNLK.EFI 默认解锁算力与 PCIe Gen3。Windows 通过 RMPcieLinkSpeed=0x5 与 NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED 切换速率（无需 WinRing0 / ThrottleStop）。",
		))
	}
	if st.ckEfi != nil {
		st.ckEfi.SetText(tr("Compute + Gen3 EFI + firmware boot entry", "EFI разблокировки (вычисления + Gen3) + запись загрузки", "算力+Gen3 EFI + 固件启动项"))
		st.ckGen3.SetText(tr("PCIe Gen3 Windows setup (GEN3.CFG + RMPcieLinkSpeed=0x5 + logon task)", "Настройка PCIe Gen3 в Windows (GEN3.CFG + RMPcieLinkSpeed=0x5 + задача)", "Windows PCIe Gen3 配置 (GEN3.CFG + RMPcieLinkSpeed=0x5 + 登录任务)"))
		st.ckDevid.SetText(tr("Optional auto DEVID swap (36 SM -> RTX 2070, 34 SM -> RTX 2060 SUPER)", "Опциональный авто-свап DEVID (36 SM -> RTX 2070, 34 SM -> RTX 2060 SUPER)", "可选自动 DEVID 切换 (36 SM -> RTX 2070, 34 SM -> RTX 2060 SUPER)"))
		st.ckRebar.SetText(tr("Experimental ReBAR relocation (8 GB BAR1)", "Экспериментальное перемещение ReBAR (BAR1 8 ГБ)", "实验性 ReBAR 地址重分配 (8 GB BAR1)"))
		st.ckGsp.SetText(tr("Disable GSP (optional)", "Отключить GSP (необязательно)", "关闭 GSP（可选）"))
		st.ckDisplay.SetText(tr("Experimental ASUS video outputs (V19, GSP off)", "Видеовыходы ASUS (эксперимент, V19, GSP выкл.)", "实验性 ASUS 显示输出（V19，关闭 GSP）"))
		st.pbDisplayCheck.SetText(tr("Check display setup", "Проверить видеовыходы", "检查显示配置"))
		st.pbDisplayOff.SetText(tr("Restore display settings", "Вернуть настройки видеовыходов", "还原显示设置"))
		st.ckFast.SetText(tr("Power: disable Fast Startup", "Питание: отключить быстрый запуск", "电源: 关闭快速启动"))
		st.ckAspm.SetText(tr("Power: disable PCIe link power saving", "Питание: отключить энергосбережение PCIe", "电源: 关闭 PCIe 链路省电"))
		st.ckPerf.SetText(tr("Power: high-performance plan", "Питание: план высокой производительности", "电源: 高性能电源计划"))
	}
	if st.pbInstall != nil {
		st.pbInstall.SetText(tr("Install selected", "Установить выбранное", "安装所选组件"))
		st.pbFull.SetText(tr("Full installation", "Полная установка", "一键完整安装"))
		st.pbGen3Now.SetText(tr("Activate PCIe Gen3 now", "Включить PCIe Gen3 сейчас", "立即切换 PCIe Gen3"))
		st.pbGen3Status.SetText(tr("Check RM / PCIe status", "Проверить статус RM / PCIe", "查询 RM / PCIe 状态"))
		st.pbGen3Disable.SetText(tr("Disable Gen3 opt-in", "Отключить Gen3", "关闭 Gen3"))
	}
}

// devidNotice explains the manual steps when the user ticks the DEVID swap box.
func (st *guiState) devidNotice() {
	if !st.ckDevid.Checked() {
		return
	}
	msgbox(tr("40HX Installer", "Установщик 40HX", "40HX 安装器"), tr(
		"The card will get a new PCI Device ID, and the CMP 40HX driver will not attach to it (it shows up as \"3D Video Controller\").\n\nAfter installing:\n1. Cold-reboot through '40HX Unlock'.\n2. Remove the NVIDIA driver with DDU.\n3. Install the official NVIDIA driver (621.01 was tested with RTX 2070); RainCandy/dartraiden drivers are no longer needed).\n4. Run this program and press 'Activate PCIe Gen3 now'.\n5. Reboot once more.",
		"Карта получит новый PCI Device ID, и драйвер для CMP 40HX к ней не подключится (она будет видна как «3D-видеоконтроллер»).\n\nПосле установки:\n1. Холодная перезагрузка через '40HX Unlock'.\n2. Удалите драйвер NVIDIA через DDU.\n3. Установите официальный драйвер NVIDIA (621.01 проверен с RTX 2070); драйверы RainCandy/dartraiden больше не нужны).\n4. Запустите эту программу и нажмите «Включить PCIe Gen3 сейчас».\n5. Перезагрузитесь ещё раз.",
		"显卡将获得新的 PCI Device ID，CMP 40HX 驱动不会再识别它（显示为“3D 视频控制器”）。\n\n安装后：\n1. 通过 '40HX Unlock' 冷重启。\n2. 用 DDU 卸载 NVIDIA 驱动。\n3. 安装 NVIDIA 官方驱动（621.01 已在 RTX 2070 上测试；不再需要 RainCandy/dartraiden 修改版驱动））。\n4. 运行本程序并点击“立即切换 PCIe Gen3”。\n5. 再重启一次。"), mbIconInfo)
}

// Keep modal dialogs on the GUI thread and validate V19 before any installation.
func (st *guiState) selectDisplayImage(changeID bool) []byte {
	title := tr("40HX Display", "Видеовыходы 40HX", "40HX 显示输出")
	if changeID {
		msgbox(title, tr(
			"Install DEVID swap separately. Cold-boot through 40HX Unlock and install the matching NVIDIA driver. Then select video outputs with the DEVID box unchecked.",
			"Сначала отдельно включите смену DEVID. Выключите компьютер, загрузитесь через 40HX Unlock и установите подходящий драйвер NVIDIA. Затем выберите видеовыходы без галочки смены DEVID.",
			"请先单独启用 DEVID 切换。关机后通过 40HX Unlock 启动并安装相应的 NVIDIA 驱动。然后勾选显示输出，保持 DEVID 选项未勾选。"), mbIconWarn)
		return nil
	}
	if !msgboxYesNo(title, tr(
		"Only for ASUS CG161P REV. 2.00 with populated ports. Choose the V19 .bin generated by display/patch_vbios.py. This disables GSP and changes HDCP settings.\n\nThe installer uses the active PCI ID. A picture with DEVID swap remains unverified. Keep a second GPU and a recovery boot entry available in case of a black screen. Continue?",
		"Только для ASUS CG161P REV. 2.00 с распаянными разъёмами. Выберите файл V19 .bin, созданный display/patch_vbios.py. GSP будет отключён, настройки HDCP изменятся.\n\nПрограмма использует текущий PCI ID. Вывод изображения после смены DEVID пока не подтверждён. На случай чёрного экрана подготовьте вторую видеокарту и резервную запись загрузки. Продолжить?",
		"仅适用于已焊接视频接口的 ASUS CG161P REV. 2.00。请选择由 display/patch_vbios.py 生成的 V19 .bin 文件。此操作会关闭 GSP 并更改 HDCP 设置。\n\n程序将使用当前 PCI ID。切换 DEVID 后能否实际显示画面尚未确认。请准备备用显卡和恢复启动项，以防黑屏。是否继续？")) {
		return nil
	}
	dialog := walk.FileDialog{Title: tr("Select ASUS V19", "Выберите образ ASUS V19", "选择 ASUS V19 映像"), Filter: "V19 (*.bin)|*.bin|*.*|*.*"}
	accepted, err := dialog.ShowOpen(st.mw)
	if err != nil {
		reportDisplay("", err)
		return nil
	}
	if !accepted {
		return nil
	}
	image, err := readDisplayImage(dialog.FilePath)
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
		warns = append(warns, "RMPcieLinkSpeed != 0x5")
	}
	if it, ok := m[tr("Gen3 login task", "Задача входа Gen3", "Gen3 登录任务")]; ok && !it.ok {
		warns = append(warns, tr("Gen3 logon task not registered", "задача входа Gen3 не зарегистрирована", "Gen3 登录任务未注册"))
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
			for _, ck := range []*walk.CheckBox{st.ckEfi, st.ckGen3, st.ckDevid, st.ckRebar, st.ckGsp, st.ckFast, st.ckAspm, st.ckPerf, st.ckDisplay} {
				ck.SetChecked(false)
			}
		})
		return
	}
	needEfi := flags[tr("Boot mode", "Режим загрузки", "引导模式")] &&
		(!flags[tr("ESP unlock EFI", "EFI разблокировки на ESP", "ESP 解锁 EFI")] || !flags[tr("Firmware boot entry", "Запись загрузки прошивки", "固件启动项")])
	needGen3 := !flags["RMPcieLinkSpeed"] || !flags[tr("Gen3 login task", "Задача входа Gen3", "Gen3 登录任务")]
	needFast := !flags[tr("Fast Startup", "Быстрый запуск", "快速启动")]
	needAspm := false
	if v, ok := flags["PCIe ASPM"]; ok {
		needAspm = !v
	}
	needPerf := !hxcore.HighPerfPlanActive()
	st.sync(func() {
		st.ckEfi.SetChecked(needEfi)
		st.ckGen3.SetChecked(needGen3)
		st.ckDevid.SetChecked(false)
		st.ckDisplay.SetChecked(false)
		st.ckRebar.SetChecked(false)
		st.ckGsp.SetChecked(false)
		st.ckFast.SetChecked(needFast)
		st.ckAspm.SetChecked(needAspm)
		st.ckPerf.SetChecked(needPerf)
	})
}

func runGUI() {
	if !isAdmin() {
		selfElevate()
		return
	}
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
						Layout: HBox{Spacing: 6},
						Children: []Widget{
							CheckBox{AssignTo: &st.ckDisplay},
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
									"devid": st.ckDevid.Checked(),
									"rebar": st.ckRebar.Checked(),
									"gsp":   st.ckGsp.Checked(),
									"fast":  st.ckFast.Checked(),
									"aspm":  st.ckAspm.Checked(),
									"perf":  st.ckPerf.Checked(),
								}
								var image []byte
								if st.ckDisplay.Checked() {
									image = st.selectDisplayImage(sel["devid"])
									if image == nil {
										st.end()
										return
									}
								}
								go st.installSelected(sel, image)
							}},
							PushButton{AssignTo: &st.pbFull, OnClicked: func() {
								if !st.begin("install") {
									return
								}
								go func() {
									defer st.end()
									st.setActionsEnabled(false)
									defer st.setActionsEnabled(true)
									install()
									st.scanOnce()
									st.applySmartDefaults()
								}()
							}},
						},
					},
				},
			},
			GroupBox{
				AssignTo: &st.gbGen3,
				Title:    tr("2. PCIe Gen3 activation", "2. Активация PCIe Gen3", "② PCIe Gen3 激活"),
				Layout:   VBox{Spacing: 4},
				Children: []Widget{
					Label{AssignTo: &st.lblGen3Info},
					Composite{
						Layout: HBox{},
						Children: []Widget{
							PushButton{AssignTo: &st.pbGen3Now, OnClicked: func() {
								if !st.begin("gen3") {
									return
								}
								go func() {
									defer st.end()
									st.setActionsEnabled(false)
									defer st.setActionsEnabled(true)
									gen3Main(false)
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
									gen3Main(true)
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
									applyGen3BootOption(false)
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

func (st *guiState) installSelected(sel map[string]bool, displayImage []byte) {
	defer st.end()
	st.setActionsEnabled(false)
	defer st.setActionsEnabled(true)

	if displayImage == nil || sel["efi"] || sel["gen3"] {
		removeLegacyGen2Artifacts()
	}
	efiOK := true
	if sel["efi"] {
		efiOK = installEFI()
		if efiOK && !sel["rebar"] {
			applyRebarLoadOption(false)
		}
	}
	gen3OK := true
	if sel["gen3"] {
		if efiOK {
			gen3OK = applyGen3BootOption(true)
		} else {
			_ = hxcore.EnablePcieGen3Registry()
			_ = setupGen3Task()
		}
	}
	if sel["devid"] && efiOK {
		applyDevidSwapOption(true)
	}
	if sel["rebar"] && efiOK {
		applyRebarLoadOption(true)
	}
	if displayImage != nil {
		if efiOK && gen3OK && !sel["devid"] {
			message, err := displayOption(displayAuto, displayImage)
			st.sync(func() { reportDisplay(message, err) })
		} else {
			fmt.Println(tr("[Display] Skipped. Complete EFI, Gen3 and any DEVID change first.", "[Display] Пропущено. Сначала завершите настройку EFI, Gen3 и смену DEVID, если она выбрана.", "[Display] 已跳过。请先完成 EFI、Gen3 和所需的 DEVID 切换。"))
		}
	} else if sel["gsp"] {
		if err := setGspDisabled(); err != nil {
			fmt.Println("  [GSP] Failed:", err)
		} else {
			fmt.Println("  [GSP] EnableGpuFirmware=0 set (reboot required)")
		}
	}
	if sel["fast"] && hxcore.FastStartupOn() {
		if err := hxcore.SetFastStartupOff(); err != nil {
			fmt.Println("  [Power] Fast Startup:", err)
		} else {
			fmt.Println("  [Power] Fast Startup disabled")
		}
	}
	if sel["aspm"] {
		if err := hxcore.SetASPMOff(); err != nil {
			fmt.Println("  [Power] ASPM:", err)
		} else {
			fmt.Println("  [Power] PCIe ASPM disabled")
		}
	}
	if sel["perf"] && !hxcore.HighPerfPlanActive() {
		if err := hxcore.SetHighPerfPlan(); err != nil {
			fmt.Println("  [Power] High-performance plan:", err)
		} else {
			fmt.Println("  [Power] High-performance power plan enabled")
		}
	}
	fmt.Println(tr("== Done; rescanning status ==", "== Готово; повторное сканирование ==", "== 完成，正在重扫 =="))
	st.scanOnce()
	st.applySmartDefaults()
}
