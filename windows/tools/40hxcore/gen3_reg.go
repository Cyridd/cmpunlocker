package hxcore

import (
	"errors"

	"golang.org/x/sys/windows/registry"
)

const (
	// GpuPcieLinkSpeed is the NVIDIA RM registry DWORD controlling allowed PCIe
	// link speeds on the hardware-bound adapter class key.
	GpuPcieLinkSpeed = "RMPcieLinkSpeed"
	// GpuPcieLinkSpeedGen3 enables Gen2 (bits 1:0 = 1) and Gen3 (bits 3:2 = 1).
	GpuPcieLinkSpeedGen3 uint32 = 0x5
	// Gen3TaskName identifies the retired logon task in both Gen2 and Gen3 mode.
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

// DisablePcieGen3Registry removes RMPcieLinkSpeed from the CMP 40HX Class key when it
// holds the installer-managed value 0x5. Custom user values are preserved.
func DisablePcieGen3Registry() error {
	var result error
	for _, key := range gpuClassKeys() {
		result = errors.Join(result, disablePcieGen3RegistryAt(registry.LOCAL_MACHINE, key))
	}
	return result
}

func disablePcieGen3RegistryAt(root registry.Key, key string) error {
	k, err := registry.OpenKey(root, key, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	v, kind, err := k.GetIntegerValue(GpuPcieLinkSpeed)
	if errors.Is(err, registry.ErrNotExist) || errors.Is(err, registry.ErrUnexpectedType) {
		return nil
	}
	if err != nil {
		return err
	}
	if kind != registry.DWORD || v != uint64(GpuPcieLinkSpeedGen3) {
		return nil
	}
	return k.DeleteValue(GpuPcieLinkSpeed)
}
