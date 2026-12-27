package hxcore

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Keep the stop condition independent of the mutable task log, the driver
// class key (which can change on reinstall) and the display backup.
const pciePausePath = `SOFTWARE\CMP40HX\PCIePaused`

var pciSlot = regexp.MustCompile("^[0-9a-fA-F]{4}:[0-9a-fA-F]{2}:[01][0-9a-fA-F][.]0$")

func ValidPCIeSlot(bdf string) bool { return pciSlot.MatchString(bdf) }

var flushPCIeKey = windows.NewLazySystemDLL("advapi32.dll").NewProc("RegFlushKey")

type slotGuard struct {
	key registry.Key
	bdf string
}

func (g slotGuard) read() (string, error) {
	value, _, err := g.key.GetStringValue(g.bdf)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	if err == nil && value == "" {
		return "", errors.New("empty PCIe pause record")
	}
	return value, err
}

func (g slotGuard) save(reason string) error {
	if reason == "" {
		return g.key.DeleteValue(g.bdf)
	}
	if err := g.key.SetStringValue(g.bdf, time.Now().UTC().Format(time.RFC3339)+" "+reason); err != nil {
		return err
	}
	// Registry writes are normally lazy. Persist the stop condition before
	// invoking the driver, since a reset can take down the OS as well.
	if status, _, _ := flushPCIeKey.Call(uintptr(g.key)); status != 0 {
		return windows.Errno(status)
	}
	return nil
}

func ResumePCIe(bdf string) error {
	if !ValidPCIeSlot(bdf) {
		return errors.New("invalid PCI slot")
	}
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, pciePausePath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	return key.DeleteValue(bdf)
}

// Include missing GPUs. A lost adapter may no longer appear in an RM query.
func PCIePauses() []string {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, pciePausePath, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return []string{"Cannot read PCIe pauses: " + err.Error()}
	}
	defer key.Close()
	names, err := key.ReadValueNames(-1)
	if err != nil {
		return []string{"Cannot enumerate PCIe pauses: " + err.Error()}
	}
	slices.Sort(names)
	var result []string
	for _, bdf := range names {
		if !ValidPCIeSlot(bdf) {
			continue
		}
		value, err := (slotGuard{key, bdf}).read()
		if err != nil {
			value = err.Error()
		} else if value == "" {
			continue
		}
		result = append(result, fmt.Sprintf(T(
			"PCIe paused for %[1]s. %[2]s. Power off the GPU. After recovery, use 40HXInstaller.exe -pcie-resume %[1]s to permit requests.",
			"Запросы PCIe для %[1]s приостановлены. %[2]s. Обесточьте GPU. После восстановления разрешите запросы командой 40HXInstaller.exe -pcie-resume %[1]s.",
			"已暂停 %[1]s 的 PCIe 请求。%[2]s。请先彻底断开显卡电源，恢复后执行 40HXInstaller.exe -pcie-resume %[1]s 以允许请求。"), strings.ToLower(bdf), value))
	}
	return result
}
