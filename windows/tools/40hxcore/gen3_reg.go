package hxcore

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows/registry"
)

const (
	// GpuPcieLinkSpeed is the NVIDIA RM registry DWORD controlling allowed PCIe
	// link speeds on the hardware-bound adapter class key.
	GpuPcieLinkSpeed = "RMPcieLinkSpeed"
	// GpuPcieLinkSpeedGen3 enables Gen2 (bits 1:0 = 1) and Gen3 (bits 3:2 = 1).
	GpuPcieLinkSpeedGen3 uint32 = 0x5
	// Gen3TaskName is the SYSTEM scheduled task registered for post-boot Gen3 activation.
	Gen3TaskName = "40HX PCIe Gen3 Bring-up"
)

// PcieLinkSpeedRegistrySetting reads RMPcieLinkSpeed from the CMP 40HX Class key.
func PcieLinkSpeedRegistrySetting() (uint32, bool) {
	var value uint32
	found := false
	for _, key := range gpuClassKeys() {
		v, ok := pcieLinkSpeedRegistryAt(registry.LOCAL_MACHINE, key)
		if !ok {
			return 0, false
		}
		// Report a non-default value if any key has one.
		if !found || v != GpuPcieLinkSpeedGen3 {
			value, found = v, true
		}
	}
	return value, found
}

// AddMissingPcieGen3Registry writes RMPcieLinkSpeed=0x5 to CMP 40HX class keys
// that lack it, such as the one Windows creates after a DEVID swap. Existing
// values are left alone. It reports whether anything was written.
func AddMissingPcieGen3Registry() (bool, error) {
	added := false
	for _, key := range gpuClassKeys() {
		if _, ok := pcieLinkSpeedRegistryAt(registry.LOCAL_MACHINE, key); ok {
			continue
		}
		if err := enablePcieGen3RegistryAt(registry.LOCAL_MACHINE, key); err != nil {
			return added, err
		}
		added = true
	}
	return added, nil
}

func pcieLinkSpeedRegistryAt(root registry.Key, key string) (uint32, bool) {
	k, err := registry.OpenKey(root, key, registry.QUERY_VALUE)
	if err != nil {
		return 0, false
	}
	defer k.Close()
	v, kind, err := k.GetIntegerValue(GpuPcieLinkSpeed)
	if err != nil || kind != registry.DWORD {
		return 0, false
	}
	return uint32(v), true
}

// EnablePcieGen3Registry writes RMPcieLinkSpeed=0x5 (DWORD) on the CMP 40HX Class key
// and verifies readback so nvlddmkm preserves Gen3 link capabilities at driver load.
func EnablePcieGen3Registry() error {
	keys := gpuClassKeys()
	if len(keys) == 0 {
		return errors.New(T("cannot find the 40HX device registry key", "не найден раздел реестра устройства 40HX", "找不到 40HX 的设备注册表键"))
	}
	for _, key := range keys {
		if err := enablePcieGen3RegistryAt(registry.LOCAL_MACHINE, key); err != nil {
			return err
		}
	}
	return nil
}

func enablePcieGen3RegistryAt(root registry.Key, key string) error {
	k, err := registry.OpenKey(root, key, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetDWordValue(GpuPcieLinkSpeed, GpuPcieLinkSpeedGen3); err != nil {
		return err
	}
	got, kind, err := k.GetIntegerValue(GpuPcieLinkSpeed)
	if err != nil || kind != registry.DWORD || uint32(got) != GpuPcieLinkSpeedGen3 {
		return fmt.Errorf("RMPcieLinkSpeed readback mismatch: got %#x (kind=%d, err=%v), want 0x5", got, kind, err)
	}
	return nil
}

// DisablePcieGen3Registry removes RMPcieLinkSpeed from the CMP 40HX Class key when it
// holds the installer-managed value 0x5. Custom user values are preserved.
func DisablePcieGen3Registry() error {
	for _, key := range gpuClassKeys() {
		if err := disablePcieGen3RegistryAt(registry.LOCAL_MACHINE, key); err != nil {
			return err
		}
	}
	return nil
}

func disablePcieGen3RegistryAt(root registry.Key, key string) error {
	k, err := registry.OpenKey(root, key, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	v, kind, err := k.GetIntegerValue(GpuPcieLinkSpeed)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil || kind != registry.DWORD || uint32(v) != GpuPcieLinkSpeedGen3 {
		return nil
	}
	return k.DeleteValue(GpuPcieLinkSpeed)
}
