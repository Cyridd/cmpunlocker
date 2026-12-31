package hxcore

import (
	"errors"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// FindGpuClassKey: 定位 40HX 的显示适配器 Class 子键 (0000/0001/...)
// 返回子键完整路径; 找不到返回 ""。
//
// v2.4.2 重写 — 不再依赖 AdapterString 名字匹配!
// 伪装驱动(社区魔改把 40HX 显示成 RTX 2070/2060S 等)只能改
// AdapterString/FriendlyName/DeviceDesc, 改不了 PCI 硬件 ID 与 Enum 节点
// 的 Driver 值。正解 = 从 Enum\PCI\VEN_10DE&DEV_1F0B\*\* 的 Driver 值
// (形如 "{4d36e968-...}\0001") 反查 Class 子键, 与卡名无关。
// 名字匹配(AdapterString 含 CMP 40HX / 2070 / 2060S)仅作 Enum 缺失兜底。
func FindGpuClassKey() string {
	if key := findGpuClassKeyByEnum(); key != "" {
		return key
	}
	return findGpuClassKeyByName()
}

// findGpuClassKeyByEnum: 遍历 Enum\PCI 下 VEN_10DE&DEV_1F0B 各实例,
// 读 Driver 值 "{classGUID}\000x" → 拼接成 Class 路径返回。
// 伪装驱动(2070/2060S)不影响此路径。
func findGpuClassKeyByEnum() string {
	if keys := findGpuClassKeysByEnum(); len(keys) > 0 {
		return keys[0]
	}
	return ""
}

// findGpuClassKeysByEnum returns the class keys of every CMP 40HX PnP instance,
// stock and DEVID-swapped. Windows keeps both after a swap.
func findGpuClassKeysByEnum() (keys []string) {
	base, err := registry.OpenKey(registry.LOCAL_MACHINE, GpuEnumBase,
		registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer base.Close()
	devs, err := base.ReadSubKeyNames(-1)
	if err != nil {
		return nil
	}
	for _, d := range devs {
		stock, swapped := isCmp40EnumDevice(d)
		if !stock && !swapped {
			continue
		}
		dk, err := registry.OpenKey(registry.LOCAL_MACHINE, GpuEnumBase+`\`+d,
			registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		insts, _ := dk.ReadSubKeyNames(-1)
		dk.Close()
		for _, inst := range insts {
			ik, err := registry.OpenKey(registry.LOCAL_MACHINE,
				GpuEnumBase+`\`+d+`\`+inst, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			if swapped && !isSwappedCmp40Instance(ik) {
				ik.Close()
				continue
			}
			drv, _, _ := ik.GetStringValue("Driver")
			ik.Close()
			// Driver = "{4d36e968-e325-11ce-bfc1-08002be10318}\0001"
			if strings.Contains(drv, GpuClassGUID) {
				sub := drv[strings.LastIndex(drv, `\`)+1:]
				keys = append(keys, GpuClassPath+`\`+sub)
			}
		}
	}
	return keys
}

// gpuClassKeys lists the keys that per-adapter settings must be written to.
// A stale PnP instance can point at a class slot that another adapter has
// since taken, so each key's MatchingDeviceId is checked.
func gpuClassKeys() (keys []string) {
	for _, key := range findGpuClassKeysByEnum() {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, key, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		id, _, _ := k.GetStringValue("MatchingDeviceId")
		k.Close()
		id = strings.ToUpper(id)
		for _, want := range []string{GpuVenDev, GpuVenDev2060S, GpuVenDev2070} {
			if strings.Contains(id, want) {
				keys = append(keys, key)
				break
			}
		}
	}
	if len(keys) == 0 {
		// Do not reuse an Enum slot that failed the MatchingDeviceId check.
		if key := findGpuClassKeyByName(); key != "" {
			keys = []string{key}
		}
	}
	return keys
}

// findGpuClassKeyByName: 仅在 Enum 反查失败时使用的安全兜底。
//
// 旧版只按 AdapterString/DriverDesc 匹配 "2070"/"2060"。多卡机器上这
// 可能把真实 RTX 2060/2070 的 Class 键当成 CMP 40HX，随后错误修改
// EnableGpuFirmware。MatchingDeviceId 是硬件关联字段，因此名称只能作
// 人类可读的别名过滤，不能替代 PCI ID 校验。
func findGpuClassKeyByName() string {
	alias := []string{GpuAdapter40, "2070", "2060", "2060 SUPER", "2060 super"}
	base, err := registry.OpenKey(registry.LOCAL_MACHINE, GpuClassPath,
		registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return ""
	}
	defer base.Close()
	names, err := base.ReadSubKeyNames(-1)
	if err != nil {
		return ""
	}
	for _, n := range names {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, GpuClassPath+`\`+n,
			registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		matchingID, _, _ := k.GetStringValue("MatchingDeviceId")
		if !strings.Contains(strings.ToUpper(matchingID), strings.ToUpper(GpuMatchID)) {
			k.Close()
			continue
		}
		adapter, _, _ := k.GetStringValue(GpuAdapterStr)
		desc, _, _ := k.GetStringValue("DriverDesc")
		// 伪装驱动可能只改 DriverDesc(设备管理器显示名)
		hay := adapter + " " + desc
		k.Close()
		for _, a := range alias {
			if strings.Contains(hay, a) {
				return GpuClassPath + `\` + n
			}
		}
	}
	return ""
}

// GspRegistrySetting reports configured policy, independently of the running firmware.
func GspRegistrySetting() string {
	key := FindGpuClassKey()
	if key == "" {
		return "unknown"
	}
	return gspRegistrySettingAt(registry.LOCAL_MACHINE, key)
}

func gspRegistrySettingAt(root registry.Key, key string) string {
	k, err := registry.OpenKey(root, key, registry.QUERY_VALUE)
	if err != nil {
		return "unknown"
	}
	defer k.Close()
	value, kind, err := k.GetIntegerValue(GpuEnableFw)
	if errors.Is(err, registry.ErrNotExist) {
		return "default"
	}
	if err != nil || kind != registry.DWORD {
		return "unknown"
	}
	switch value {
	case 0:
		return "disabled"
	case 1:
		return "enabled"
	default:
		return "unknown"
	}
}

func GspSettingText(setting string) string {
	switch setting {
	case "enabled":
		return T("enabled", "включён", "已启用")
	case "disabled":
		return T("disabled", "отключён", "已关闭")
	case "default":
		return T("driver default", "по умолчанию драйвера", "驱动默认值")
	default:
		return T("unknown", "неизвестно", "未知")
	}
}

// GspEnabled: 读当前 EnableGpuFirmware (1=开, 0/缺省=关)
func GspEnabled() bool {
	key := FindGpuClassKey()
	if key == "" {
		return false
	}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, key, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(GpuEnableFw)
	return err == nil && v == 1
}

// GspDisabled requires an explicit zero on the target adapter.
func GspDisabled() bool {
	key := FindGpuClassKey()
	if key == "" {
		return false
	}
	return gspDisabledAt(registry.LOCAL_MACHINE, key)
}

func gspDisabledAt(root registry.Key, key string) bool {
	k, err := registry.OpenKey(root, key, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(GpuEnableFw)
	return err == nil && v == 0
}

// DisableGsp explicitly replaces old GSP=1 installs on the hardware-bound key.
func DisableGsp() error {
	key := FindGpuClassKey()
	if key == "" {
		return errors.New(T("cannot find the 40HX device registry key", "не найден раздел реестра устройства 40HX", "找不到 40HX 的设备注册表键"))
	}
	return disableGspAt(registry.LOCAL_MACHINE, key)
}

func disableGspAt(root registry.Key, key string) error {
	k, err := registry.OpenKey(root, key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetDWordValue(GpuEnableFw, 0)
}

// GspDiag: 诊断 — 返回 (匹配到的子键短名, 该键 AdapterString/DriverDesc,
// EnableGpuFirmware 值)。找不到时 sub="" 且第二返回值是"全部子键列表"诊断串。
// 伪装/魔改驱动(识别成 2070 等)不影响 Enum 反查; 此函数便于展示真实键位。
func GspDiag() (string, string, int64) {
	key := findGpuClassKeyByEnum()
	if key == "" {
		key = findGpuClassKeyByName()
	}
	if key == "" {
		var sb strings.Builder
		base, err := registry.OpenKey(registry.LOCAL_MACHINE, GpuClassPath,
			registry.ENUMERATE_SUB_KEYS)
		if err == nil {
			defer base.Close()
			names, _ := base.ReadSubKeyNames(-1)
			for _, n := range names {
				k, err := registry.OpenKey(registry.LOCAL_MACHINE, GpuClassPath+`\`+n,
					registry.QUERY_VALUE)
				if err != nil {
					continue
				}
				adapter, _, _ := k.GetStringValue(GpuAdapterStr)
				desc, _, _ := k.GetStringValue("DriverDesc")
				k.Close()
				if adapter != "" || desc != "" {
					sb.WriteString(n + "=" + adapter + "/" + desc + " | ")
				}
			}
		}
		return "", T("(no 40HX match! subkeys actually present: ", "(совпадений с 40HX нет! фактические подключи: ", "(无 40HX 匹配! 实际子键: ") + sb.String() + ")", -1
	}
	sub := key[strings.LastIndex(key, `\`)+1:]
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, key, registry.QUERY_VALUE)
	if err != nil {
		return sub, T("(read failed)", "(ошибка чтения)", "(读取失败)"), -1
	}
	defer k.Close()
	adapter, _, _ := k.GetStringValue(GpuAdapterStr)
	if adapter == "" {
		adapter, _, _ = k.GetStringValue("DriverDesc")
	}
	fw, _, fwErr := k.GetIntegerValue(GpuEnableFw)
	v := int64(-1)
	if fwErr == nil {
		v = int64(fw)
	}
	return sub, adapter, v
}
