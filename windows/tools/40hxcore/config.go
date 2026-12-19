package hxcore

import (
	"golang.org/x/sys/windows/registry"
)

// ConfigKeyPath stores installer preferences such as the persisted UI language.
const ConfigKeyPath = `SOFTWARE\40HXUnlock`

// ConfigInt reads a DWORD preference from HKLM\SOFTWARE\40HXUnlock.
func ConfigInt(name string, def int) int {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, ConfigKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return def
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(name)
	if err != nil {
		return def
	}
	return int(v)
}

// SetConfigInt writes a DWORD preference under HKLM\SOFTWARE\40HXUnlock.
func SetConfigInt(name string, val int) error {
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, ConfigKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetDWordValue(name, uint32(val))
}

// DeleteConfig removes HKLM\SOFTWARE\40HXUnlock during uninstall.
func DeleteConfig() {
	_ = registry.DeleteKey(registry.LOCAL_MACHINE, ConfigKeyPath)
}
