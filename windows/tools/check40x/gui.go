package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	hxcore "40hxcore"
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"github.com/lxn/win"
	"golang.org/x/sys/windows/registry"
)

type dashboard struct {
	ctx                                                  context.Context
	mw                                                   *walk.MainWindow
	status, hint                                         *walk.Label
	gpu                                                  *walk.ComboBox
	report                                               *walk.TextEdit
	refresh, bench, copy, save                           *walk.PushButton
	data                                                 diagnostics
	busy                                                 bool
	compute, int8, fp16, rt, bar, gsp                    *walk.Label
	before, loaded, maximum, upload, download, integrity *walk.Label
	profile, desktop, audio, efi                         *walk.Label
}

var (
	ink     = walk.RGB(23, 45, 64)
	muted   = walk.RGB(75, 95, 113)
	accent  = walk.RGB(0, 108, 109)
	warning = walk.RGB(151, 78, 6)
	strong  = Font{Family: "Segoe UI", PointSize: 10, Bold: true}
)

type metric struct {
	name  string
	value **walk.Label
}

func panel(title string, rows ...metric) Widget {
	// walk sizes a plain label to its measured text inside a VBox and ignores
	// MinSize.Width, so the last word could wrap out of sight. An ellipsis label
	// is shrinkable and gets the full panel width instead.
	children := []Widget{Label{Text: title, Font: strong, TextColor: accent, EllipsisMode: EllipsisEnd, MinSize: Size{Width: 240}}}
	for _, row := range rows {
		children = append(children, Composite{Layout: HBox{MarginsZero: true, Spacing: 6}, Children: []Widget{
			Label{Text: row.name, TextColor: muted, Alignment: AlignHNearVCenter},
			HSpacer{},
			Label{AssignTo: row.value, Text: "…", TextColor: ink, NoPrefix: true, TextAlignment: AlignFar, EllipsisMode: EllipsisEnd, MinSize: Size{Width: 145}, StretchFactor: 2},
		}})
	}
	return Composite{Background: SolidColorBrush{Color: walk.RGB(243, 247, 249)}, MinSize: Size{Width: 330},
		Layout: VBox{Spacing: 9, Margins: Margins{Left: 15, Right: 15, Top: 12, Bottom: 14}}, Children: children}
}

func (ui *dashboard) window() MainWindow {
	family, reportFamily := dashboardFonts()
	strong.Family = family
	height := 580
	if hxcore.CurrentLanguage() == hxcore.LanguageChinese {
		height = 645
	}
	overview := []Widget{
		Composite{Layout: HBox{MarginsZero: true, Spacing: 12}, Children: []Widget{
			panel(tr("Compute and memory", "Вычисления и память", "计算和显存"),
				metric{tr("Compute", "Вычисления", "算力"), &ui.compute},
				metric{"INT8 · dp4a", &ui.int8}, metric{"FP16 · WMMA", &ui.fp16},
				metric{tr("RT cores", "RT-ядра", "RT 核心"), &ui.rt}, metric{"ReBAR · BAR1", &ui.bar}, metric{tr("GSP policy", "Режим GSP", "GSP 设置"), &ui.gsp}),
			panel("PCI Express",
				metric{tr("Maximum", "Максимум", "最大值"), &ui.maximum},
				metric{tr("Before load", "До нагрузки", "负载前"), &ui.before},
				metric{tr("Under load", "Под нагрузкой", "负载时"), &ui.loaded},
				metric{tr("Host → GPU", "ОЗУ → GPU", "主机 → GPU"), &ui.upload},
				metric{tr("GPU → Host", "GPU → ОЗУ", "GPU → 主机"), &ui.download},
				metric{tr("Integrity", "Целостность", "完整性"), &ui.integrity}),
		}},
		Composite{Layout: HBox{MarginsZero: true, Spacing: 12}, Children: []Widget{
			panel(tr("Display", "Видеовыходы", "显示"),
				metric{tr("Profile", "Профиль", "配置"), &ui.profile}, metric{tr("Desktop", "Рабочий стол", "桌面"), &ui.desktop}),
			panel(tr("System", "Система", "系统"),
				metric{tr("HDA controller", "Контроллер HDA", "HDA 控制器"), &ui.audio}, metric{"40HXUNLK.EFI", &ui.efi}),
		}},
		Label{AssignTo: &ui.hint, TextColor: muted, EllipsisMode: EllipsisEnd, NoPrefix: true, Text: " "},
		VSpacer{},
	}
	return MainWindow{AssignTo: &ui.mw, Title: appTitle() + "  " + hxcore.Version,
		MinSize: Size{Width: 784, Height: height - 16}, Size: Size{Width: 850, Height: height},
		Font: Font{Family: family, PointSize: 10}, Background: SolidColorBrush{Color: walk.RGB(255, 255, 255)},
		Layout: VBox{Margins: Margins{Left: 18, Right: 18, Top: 14, Bottom: 15}, Spacing: 12},
		Children: []Widget{
			Composite{Layout: HBox{MarginsZero: true}, Children: []Widget{
				Label{Text: "CMP 40HX", Font: Font{Family: family, PointSize: 18, Bold: true}, TextColor: ink, Alignment: AlignHNearVCenter},
				Label{Text: hxcore.Version, TextColor: muted, Alignment: AlignHNearVCenter},
				HSpacer{},
				ComboBox{AssignTo: &ui.gpu, MinSize: Size{Width: 292}, OnCurrentIndexChanged: ui.selectGPU},
			}},
			Label{AssignTo: &ui.status, Font: strong, NoPrefix: true, TextColor: accent, EllipsisMode: EllipsisEnd, Text: "…"},
			TabWidget{Pages: []TabPage{
				{Title: tr("Overview", "Обзор", "概览"), Layout: VBox{Spacing: 12}, Children: overview},
				{Title: tr("Full report", "Полный отчёт", "完整报告"), Layout: VBox{MarginsZero: true}, Children: []Widget{
					TextEdit{AssignTo: &ui.report, ReadOnly: true, HScroll: true, VScroll: true, Font: Font{Family: reportFamily, PointSize: 10}},
				}},
			}},
			Composite{Layout: HBox{MarginsZero: true, Spacing: 8}, Children: []Widget{
				PushButton{AssignTo: &ui.bench, Text: tr("Run benchmarks", "Запустить тесты", "运行基准测试"), MinSize: Size{Height: 34, Width: 164}, Font: strong, OnClicked: func() { ui.start(true) }},
				PushButton{AssignTo: &ui.refresh, Text: tr("Refresh", "Обновить", "刷新"), MinSize: Size{Height: 34, Width: 105}, OnClicked: func() { ui.start(false) }},
				HSpacer{},
				PushButton{AssignTo: &ui.copy, Text: tr("Copy report", "Копировать отчёт", "复制报告"), MinSize: Size{Height: 34, Width: 150}, OnClicked: func() {
					if err := walk.Clipboard().SetText(ui.report.Text()); err != nil {
						msgbox(err.Error(), 0x30)
						return
					}
					setValue(ui.hint, tr("Report copied to the clipboard.", "Отчёт скопирован в буфер обмена.", "报告已复制到剪贴板。"))
				}},
				PushButton{AssignTo: &ui.save, Text: tr("Export report…", "Сохранить отчёт…", "导出报告…"), MinSize: Size{Height: 34, Width: 150}, OnClicked: ui.export},
			}},
		}}
}

func (ui *dashboard) export() {
	dlg := walk.FileDialog{FilePath: "40HXCheck.txt", Filter: "Text (*.txt)|*.txt", Flags: win.OFN_OVERWRITEPROMPT}
	ok, err := dlg.ShowSave(ui.mw)
	if ok && err == nil {
		err = os.WriteFile(dlg.FilePath, []byte(ui.report.Text()), 0600)
	}
	if err != nil {
		msgbox(err.Error(), 0x30)
	}
}

func (ui *dashboard) start(benchmark bool) {
	if ui.busy {
		return
	}
	ui.busy = true
	for _, button := range []*walk.PushButton{ui.refresh, ui.bench, ui.copy, ui.save} {
		button.SetEnabled(false)
	}
	last := ui.gpu.Text()
	ui.gpu.SetEnabled(false)
	ui.status.SetTextColor(accent)
	progress := tr("Checking the driver and compute performance…", "Проверка драйвера и вычислений…", "正在检查驱动程序与算力…")
	if benchmark {
		progress = tr("Testing compute, PCIe transfers and data integrity…", "Проверка вычислений, скорости PCIe и целостности данных…", "正在测试算力、PCIe 传输及数据完整性…")
	}
	setValue(ui.status, progress)
	go func() {
		data := check(ui.ctx, benchmark)
		ui.mw.Synchronize(func() {
			if ui.ctx.Err() != nil {
				walk.App().Exit(0)
				return
			}
			ui.data = data
			names := []string{}
			selected := 0
			for _, g := range data.state.GPUs {
				label := fmt.Sprintf("GPU  ·  %04x:%s", g.Domain, hxcore.FormatBDF(g.BDF))
				if g.SMCount > 0 {
					label += fmt.Sprintf("  ·  %d SM", g.SMCount)
				}
				if g.MemoryMiB > 0 {
					label += fmt.Sprintf("  ·  %d MiB", g.MemoryMiB)
				}
				if label == last {
					selected = len(names)
				}
				names = append(names, label)
			}
			ui.gpu.SetEnabled(len(names) > 1)
			if len(names) == 0 {
				names = append(names, tr("No GPU data", "Нет данных GPU", "无 GPU 数据"))
			}
			ui.gpu.SetModel(names)
			ui.gpu.SetCurrentIndex(selected)
			ui.busy = false
			ui.selectGPU()
			ui.report.SetText(strings.ReplaceAll(strings.ReplaceAll(data.report, "\r\n", "\n"), "\n", "\r\n"))
			color := accent
			if data.attention || !data.state.Unlocked || benchmark && !benchmarkComplete(data.state.GPUs) {
				color = warning
			}
			ui.status.SetTextColor(color)
			summary := data.summary
			if !data.state.RmOK {
				summary = tr("No CMP 40HX detected by the NVIDIA driver", "Драйвер NVIDIA не обнаружил CMP 40HX", "NVIDIA 驱动程序未检测到 CMP 40HX")
			} else if benchmark && !benchmarkComplete(data.state.GPUs) {
				summary = tr("PCIe test incomplete. Check the full report.", "Тест PCIe не пройден. Откройте полный отчёт.", "PCIe 测试未完成。请查看完整报告。")
			}
			setValue(ui.status, capitalize(summary))
			for _, button := range []*walk.PushButton{ui.refresh, ui.bench, ui.copy, ui.save} {
				button.SetEnabled(true)
			}
		})
	}()
}

// capitalize adapts report phrases, which start in lower case, for standalone display.
func capitalize(text string) string {
	first, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return text
	}
	return string(unicode.ToUpper(first)) + text[size:]
}

func setValue(label *walk.Label, value string) {
	label.SetText(value)
	label.SetToolTipText(value)
}

func (ui *dashboard) selectGPU() {
	if ui.busy || ui.data.state == nil {
		return
	}
	d := ui.data
	var g hxcore.GPUUnlockState
	if i := ui.gpu.CurrentIndex(); i >= 0 && i < len(d.state.GPUs) {
		g = d.state.GPUs[i]
	}
	for _, label := range []*walk.Label{ui.compute, ui.fp16, ui.int8, ui.bar} {
		setValue(label, unknown())
	}
	if g.ComputeMeasured {
		result := tr("Locked", "Заблокировано", "未解锁")
		if g.Unlocked {
			result = tr("Unlocked", "Разблокировано", "已解锁")
		}
		setValue(ui.compute, result)
	}
	if g.Dp4aOK {
		setValue(ui.int8, fmt.Sprintf("%.2f TOPS", g.Dp4aTOPS))
	}
	if g.WmmaFP16OK {
		setValue(ui.fp16, fmt.Sprintf("%.2f TFLOPS", g.WmmaFP16TFLOPS))
	}
	if g.RebarOK {
		state := tr("Off", "Выкл.", "关")
		if g.RebarOn {
			state = tr("On", "Вкл.", "开")
		}
		setValue(ui.bar, state+" · "+rebarSizeStr(g.RebarSizeMB))
	}
	setValue(ui.rt, d.rtStatus(g))
	setValue(ui.gsp, capitalize(d.gsp))
	setValue(ui.profile, d.profile)
	setValue(ui.desktop, desktopStatus(g))
	setValue(ui.audio, d.audio)
	switch d.efi.state() {
	case "signed":
		ui.efi.SetText(tr("Signed", "Подписан", "已签名"))
	case "unsigned":
		ui.efi.SetText(tr("Unsigned", "Без подписи", "未签名"))
	case "not_deployed":
		ui.efi.SetText(tr("Not installed", "Не установлен", "未安装"))
	default:
		ui.efi.SetText(unknown())
	}
	ui.efi.SetToolTipText(d.efi.Line)
	setValue(ui.maximum, linkText(g.MaxSpeed, g.MaxWidth))
	setValue(ui.before, linkText(g.BeforeLoad.CurSpeed, g.BeforeLoad.CurWidth))
	setValue(ui.loaded, linkText(g.UnderLoad.CurSpeed, g.UnderLoad.CurWidth))
	idle := tr("Not run", "Нет замера", "未测试")
	if d.benchmark {
		idle = unknown()
	}
	for _, label := range []*walk.Label{ui.upload, ui.download, ui.integrity} {
		setValue(label, idle)
	}
	hint := tr("Run benchmarks to measure transfers in both directions.", "Запустите тесты для замера скорости передачи в обе стороны.", "运行基准测试以测量双向传输速率。")
	if d.attention {
		hint = tr("See the full report for recommendations.", "Рекомендации приведены в полном отчёте.", "请在完整报告中查看建议。")
	}
	if b := g.Benchmark; b != nil {
		if b.Error != "" {
			hint = b.Error
			setValue(ui.integrity, tr("Test failed", "Сбой теста", "测试失败"))
		} else {
			setValue(ui.upload, fmt.Sprintf("%.2f GB/s", b.HostToDevice))
			setValue(ui.download, fmt.Sprintf("%.2f GB/s", b.DeviceToHost))
			setValue(ui.integrity, fmt.Sprintf("PASS · %d MiB", b.VerifiedBytes>>20))
			if !d.attention {
				hint = tr("Median of three 256 MiB transfers per direction.", "Медиана трёх замеров по 256 МиБ в каждом направлении.", "每个方向取三次 256 MiB 传输的中位数。")
			}
		}
	} else if d.state.CudaErr != "" {
		hint = d.state.CudaErr
	} else if g.ComputeErr != "" {
		hint = g.ComputeErr
	}
	setValue(ui.hint, hint)
}

func dashboardFonts() (string, string) {
	if hxcore.CurrentLanguage() != hxcore.LanguageChinese {
		return "Segoe UI", "Consolas"
	}
	// Wine may expose CJK fonts without providing the Windows fallback chain.
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, "SOFTWARE\\Microsoft\\Windows NT\\CurrentVersion\\Fonts", registry.QUERY_VALUE)
	if err == nil {
		defer key.Close()
		if _, _, err := key.GetStringValue("Noto Sans CJK SC (TrueType)"); err == nil {
			return "Noto Sans CJK SC", "Noto Sans CJK SC"
		}
	}
	return "Microsoft YaHei UI", "Microsoft YaHei UI"
}

func showDiagnostics(benchmark bool) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	ui := &dashboard{ctx: ctx}
	if err := ui.window().Create(); err != nil {
		msgbox(err.Error(), 0x10)
		return
	}
	// A session-wide WM_CLOSE can destroy Walk's hidden tooltip before
	// the main window. End this single-window message loop in one step.
	ui.mw.Closing().Attach(func(cancel *bool, _ walk.CloseReason) {
		*cancel = true
		stop()
		if ui.busy {
			// Give the scan time to reap the worker and unmount the ESP.
			ui.mw.Hide()
			return
		}
		walk.App().Exit(0)
	})
	ui.start(benchmark)
	ui.mw.Run()
}
