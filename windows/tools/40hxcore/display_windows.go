// SPDX-License-Identifier: MIT
package hxcore

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"40hxcore/display"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type displayStore struct{ key registry.Key }

// LockDisplayPolicy keeps the ESP checks and the registry transaction together
// across installer and uninstaller processes. Hold it until the ESP is unmounted.
func LockDisplayPolicy() (func(), error) {
	name, err := windows.UTF16PtrFromString("Global\\40HXDisplayV1")
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateMutex(nil, false, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		_ = windows.CloseHandle(h)
		return nil, errors.New(T("another process is updating the EFI boot policies", "другой процесс меняет параметры загрузки EFI", "其他进程正在更新 EFI 启动设置"))
	}
	if err != nil {
		return nil, err
	}
	return func() { _ = windows.CloseHandle(h) }, nil
}

func (s displayStore) Read(name string) ([]byte, error) {
	n, kind, err := s.key.GetValue(name, nil)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if name == display.Backup || name == "vbios" {
		if kind != registry.BINARY || n == 0 || n > display.MaxVbiosSize {
			return nil, registry.ErrUnexpectedType
		}
		value, _, err := s.key.GetBinaryValue(name)
		return value, err
	}
	if kind != registry.DWORD || n != 4 {
		return nil, registry.ErrUnexpectedType
	}
	value, kind, err := s.key.GetIntegerValue(name)
	if err != nil {
		return nil, err
	}
	if kind != registry.DWORD {
		return nil, registry.ErrUnexpectedType
	}
	return binary.LittleEndian.AppendUint32(nil, uint32(value)), nil
}

func (s displayStore) Write(name string, value []byte) error {
	if value == nil {
		err := s.key.DeleteValue(name)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	if name == display.Backup || name == "vbios" {
		return s.key.SetBinaryValue(name, value)
	}
	if len(value) != 4 {
		return registry.ErrUnexpectedType
	}
	return s.key.SetDWordValue(name, binary.LittleEndian.Uint32(value))
}

var classSlot = regexp.MustCompile("^[0-9]{4}$")

type DisplayTarget struct {
	Device display.Device
	slot   string
}

// Normal operations require a single present target with a running NVIDIA
// driver. Rollback also accepts a disconnected or failed device, but only
// when the recorded ID and the PCI owner of the saved class slot still agree.
func findDisplayTarget(rollbackSlot string) (DisplayTarget, error) {
	var target DisplayTarget
	flags := windows.DIGCF_ALLCLASSES | windows.DIGCF_PRESENT
	if rollbackSlot != "" {
		flags = windows.DIGCF_ALLCLASSES
	}
	devices, err := windows.SetupDiGetClassDevsEx(nil, "PCI", 0, flags, 0, "")
	if err != nil {
		return target, err
	}
	defer devices.Close()
	for i := 0; ; i++ {
		dev, err := devices.EnumDeviceInfo(i)
		if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
			break
		}
		if err != nil {
			return target, err
		}
		id, err := devices.DeviceInstanceID(dev)
		if err != nil {
			return target, err
		}
		candidate := display.Candidate(id)
		if rollbackSlot == "" && candidate == "" {
			continue
		}
		property, driverErr := devices.DeviceRegistryProperty(dev, windows.SPDRP_DRIVER)
		driver, _ := property.(string)
		if rollbackSlot != "" {
			if errors.Is(driverErr, windows.ERROR_INVALID_DATA) {
				continue
			}
			if driverErr != nil {
				return target, driverErr
			}
			if !strings.EqualFold(driver, GpuClassGUID+"\\"+rollbackSlot) {
				continue
			}
		}
		var hardware []string
		if candidate != display.Stock {
			ids, err := devices.DeviceRegistryProperty(dev, windows.SPDRP_HARDWAREID)
			if err != nil {
				return target, err
			}
			hardware, _ = ids.([]string)
		}
		device, err := display.Target(id, hardware)
		if err != nil {
			return target, err
		}
		if device == "" {
			if rollbackSlot != "" {
				return target, errors.New(T("display class slot now belongs to another PCI device", "запись драйвера теперь принадлежит другому устройству PCI", "该显示驱动项已被其他 PCI 设备使用"))
			}
			continue
		}
		if target.Device != "" {
			return target, errors.New(T("ambiguous display target, expected one ASUS CMP 40HX", "обнаружено несколько карт, требуется одна ASUS CMP 40HX", "检测到多个设备，只能使用一张 ASUS CMP 40HX"))
		}
		target.Device = device
		if rollbackSlot == "" {
			var status, problem uint32
			if err := windows.CM_Get_DevNode_Status(&status, &problem, dev.DevInst, 0); err != nil {
				return target, err
			}
			if status&windows.DN_STARTED == 0 || status&windows.DN_HAS_PROBLEM != 0 || problem != 0 {
				return target, fmt.Errorf(T("NVIDIA driver is not ready (PnP problem %d, status %#x)", "драйвер NVIDIA не готов (ошибка PnP %d, статус %#x)", "NVIDIA 驱动未就绪（PnP 问题 %d，状态 %#x）"), problem, status)
			}
			value, err := devices.DeviceRegistryProperty(dev, windows.SPDRP_SERVICE)
			service, _ := value.(string)
			if err != nil || !strings.EqualFold(service, "nvlddmkm") {
				return target, errors.New(T("install the NVIDIA driver for the active PCI ID first", "сначала установите драйвер NVIDIA для текущего PCI ID", "请先安装与当前 PCI ID 匹配的 NVIDIA 驱动"))
			}
		}
		class, sub, ok := strings.Cut(driver, "\\")
		if driverErr != nil || !ok || !strings.EqualFold(class, GpuClassGUID) || !classSlot.MatchString(sub) {
			return target, errors.New(T("unexpected display driver class", "неожиданный класс видеодрайвера", "显示驱动类别异常"))
		}
		target.slot = sub
	}
	if target.slot == "" {
		return target, errors.New(T("no matching ASUS CMP 40HX driver instance (swapped IDs require CC_0302)", "подходящая ASUS CMP 40HX не найдена (после смены ID требуется CC_0302)", "未找到匹配的 ASUS CMP 40HX（切换 ID 后须为 CC_0302）"))
	}
	return target, nil
}

func CurrentDisplayTarget() (DisplayTarget, error) { return findDisplayTarget("") }

// DriverKey identifies this display adapter in EnumDisplayDevicesW.
func (target DisplayTarget) DriverKey() string {
	return GpuClassGUID + "\\" + target.slot
}

func (target DisplayTarget) open(access uint32) (registry.Key, error) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, GpuClassPath+"\\"+target.slot, registry.QUERY_VALUE|access)
	if err != nil {
		return 0, err
	}
	id, _, err := key.GetStringValue("MatchingDeviceId")
	if err != nil || !target.Device.MatchesDriver(id) {
		key.Close()
		return 0, errors.New(T("display class slot no longer matches the selected CMP 40HX", "запись драйвера больше не соответствует выбранной CMP 40HX", "显示驱动项与所选 CMP 40HX 不再匹配"))
	}
	return key, nil
}

func (target DisplayTarget) openForUpdate() (registry.Key, error) {
	current, err := CurrentDisplayTarget()
	if err != nil {
		return 0, err
	}
	if current != target {
		return 0, errors.New(T("display device changed during setup", "видеокарта сменилась во время установки", "安装过程中显示设备发生了变化"))
	}
	return target.open(registry.SET_VALUE)
}

func (target DisplayTarget) Enable(image []byte, mode display.Mode, setPolicy func(bool) error) error {
	key, err := target.openForUpdate()
	if err != nil {
		return err
	}
	defer key.Close()
	return target.Device.Install(displayStore{key}, image, mode, setPolicy)
}

func (target DisplayTarget) SwitchDPPlus(image []byte, mode display.Mode) error {
	key, err := target.openForUpdate()
	if err != nil {
		return err
	}
	defer key.Close()
	return target.Device.SwitchDPPlus(displayStore{key}, image, mode)
}

func (target DisplayTarget) CheckRegistry() (display.Mode, error) {
	key, err := target.open(0)
	if err != nil {
		return 0, err
	}
	defer key.Close()
	return target.Device.RegistryMode(displayStore{key})
}

func utcHardwareClock() (bool, error) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, "SYSTEM\\CurrentControlSet\\Control\\TimeZoneInformation", registry.QUERY_VALUE)
	if err != nil {
		return false, err
	}
	defer key.Close()
	value, kind, err := key.GetIntegerValue("RealTimeIsUniversal")
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if (kind != registry.DWORD && kind != registry.QWORD) || value > 1 {
		return false, errors.New("invalid RealTimeIsUniversal")
	}
	return value == 1, nil
}

func (target DisplayTarget) CheckLog(root string) error {
	policy, err := os.Stat(filepath.Join(root, "EFI", "40HX", display.Policy))
	if err != nil {
		return err
	}
	log, err := readEfiLogMode(root, inspectDisplayLog)
	if err != nil {
		return err
	}
	body, ok := log.verifiedBody()
	if !ok || log.control != "full" || log.prefix != "CMPUNLOCKER" {
		return errors.New(T("missing or incomplete FULL EFI log", "журнал FULL EFI отсутствует или повреждён", "FULL EFI 日志缺失或不完整"))
	}
	// Report what the verified file contains even when it cannot be tied to
	// this boot. Neither a stale log nor an incomplete J5 check can pass.
	evidence := target.Device.CheckLog(body)
	var j5 display.J5Failure
	if errors.As(evidence, &j5) {
		if j5 == "ready=false" {
			evidence = errors.New(T("The log confirms PDISP. This EFI reported J5 ready=false without register values. Update the EFI for details.", "Журнал подтверждает запуск PDISP. Эта версия EFI записала J5 ready=false без значений регистров. Обновите EFI для подробной проверки.", "日志确认 PDISP 已启动。此版 EFI 仅记录了 J5 ready=false，没有寄存器值。请更新 EFI 后再检查。"))
		} else {
			marker := "FUSE_DISPLAY_J5_IO"
			if strings.Contains(string(body), "GEN3_DISPLAY_J5_IO ") {
				marker = "GEN3_DISPLAY_J5_IO"
			}
			evidence = fmt.Errorf(T("The log confirms PDISP. J5 readback failed (%s). Check %s in the EFI log.", "Журнал подтверждает запуск PDISP. Проверка регистров J5 не прошла (%s). См. %s в журнале EFI.", "日志确认 PDISP 已启动，但 J5 寄存器回读失败（%s）。请查看 EFI 日志中的 %s。"), string(j5), marker)
		}
	}
	utc, err := utcHardwareClock()
	if err != nil {
		return errors.Join(fmt.Errorf("RealTimeIsUniversal: %w", err), evidence)
	}
	boot := time.Now().Add(-windows.DurationSinceBoot())
	modified := display.FirmwareLogTime(log.modified.Local(), utc)
	timing := fmt.Sprintf("%s UTC_RTC=%t FAT=%s log-boot=%s DISPLAY.CFG-boot=%s", log.name, utc, log.modified.Local().Format(time.RFC3339), modified.Sub(boot).Round(time.Second), policy.ModTime().Sub(boot).Round(time.Second))
	fmt.Println("[Display]", timing)
	if !display.RecentBoot(modified, policy.ModTime(), boot) {
		if evidence == nil {
			evidence = errors.New(T("The file records PDISP and J5 ready. The current boot is unconfirmed.", "Файл подтверждает запуск PDISP и настройку J5. Текущая загрузка не подтверждена.", "文件记录 PDISP 和 J5 已就绪，无法确认本次启动。"))
		}
		stale := fmt.Errorf(T("Cannot match the log to this Windows boot. Check the firmware clock and cold-boot through 40HX Unlock.\n%s", "Не удалось связать журнал с текущей загрузкой Windows. Проверьте часы UEFI и выполните холодную загрузку через 40HX Unlock.\n%s", "无法确认日志属于本次 Windows 启动。请检查固件时钟，关机后通过 40HX Unlock 启动。\n%s"), timing)
		return errors.Join(stale, evidence)
	}
	return evidence
}

// Rollback must also work with a disconnected GPU or a failed driver start.
// Only slots carrying our backup are ever opened for writing.
func displayBackupSlot() (string, error) {
	base, err := registry.OpenKey(registry.LOCAL_MACHINE, GpuClassPath, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return "", err
	}
	defer base.Close()
	slots, err := base.ReadSubKeyNames(-1)
	if err != nil {
		return "", err
	}
	var found string
	for _, slot := range slots {
		if !classSlot.MatchString(slot) {
			continue
		}
		key, err := registry.OpenKey(registry.LOCAL_MACHINE, GpuClassPath+"\\"+slot, registry.QUERY_VALUE)
		if err != nil {
			return "", err
		}
		_, _, err = key.GetValue(display.Backup, nil)
		key.Close()
		if errors.Is(err, registry.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if found != "" {
			return "", errors.New(T("multiple display backups found, refusing ambiguous rollback", "обнаружено несколько резервных копий настроек видеовыходов, откат прерван", "检测到多个显示设置备份，已中止还原"))
		}
		found = slot
	}
	return found, nil
}

func DisplayManaged() (bool, error) {
	slot, err := displayBackupSlot()
	return slot != "", err
}

func RestoreDisplayRegistry() error {
	slot, err := displayBackupSlot()
	if err != nil || slot == "" {
		return err
	}
	record, err := registry.OpenKey(registry.LOCAL_MACHINE, GpuClassPath+"\\"+slot, registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	device, err := display.BackupDevice(displayStore{record})
	record.Close()
	if err != nil || device == "" {
		return err
	}
	target := DisplayTarget{Device: device, slot: slot}
	if device != display.Stock {
		owner, err := findDisplayTarget(slot)
		if err != nil {
			return err
		}
		if owner != target {
			return errors.New(T("display backup belongs to another PCI device", "резервная копия относится к другому устройству PCI", "显示设置备份属于其他 PCI 设备"))
		}
	}
	key, err := target.open(registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if err := device.Restore(displayStore{key}); err != nil {
		return fmt.Errorf(T("display rollback incomplete, backup retained: %w", "откат не завершён, резервная копия сохранена. %w", "还原未完成，已保留备份。%w"), err)
	}
	return nil
}

// RTEnabledAtBoot reports the TTU flag recorded at boot. This is not a
// ray-tracing benchmark. Ignore stale, disabled, ambiguous or partial logs.
func RTEnabledAtBoot(root string) bool {
	log, err := readEfiLogMode(root, inspectDisplayLog)
	if err != nil || log.control != "full" || log.prefix != "CMPUNLOCKER" {
		return false
	}
	utc, err := utcHardwareClock()
	if err != nil {
		return false
	}
	boot := time.Now().Add(-windows.DurationSinceBoot())
	if !display.RecentBoot(display.FirmwareLogTime(log.modified.Local(), utc), time.Time{}, boot) {
		return false
	}
	body, ok := log.verifiedBody()
	return ok && rtBootEvidence(string(body))
}

func rtBootEvidence(body string) bool {
	var enabled, success bool
	for line := range strings.SplitSeq(body, "\n") {
		switch {
		case strings.HasPrefix(line, "FUSE_SHADOWS "):
			if enabled || !strings.Contains(" "+line+" ", " ttu=1 ") {
				return false
			}
			enabled = true
		case strings.HasPrefix(line, "CMPUNLOCKER-FUSE: RESULT "):
			if !enabled || success || !strings.HasPrefix(line, "CMPUNLOCKER-FUSE: RESULT Ok(()) ") {
				return false
			}
			success = true
		case line == "CMPUNLOCKER: HANDOFF_READY Full":
			return success
		}
	}
	return false
}
