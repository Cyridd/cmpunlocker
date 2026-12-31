// SPDX-License-Identifier: MIT
// Package display manages the ASUS display profile from cat3399/cmp40hx-display-unlock
// (4312b98, see windows/display/LICENSE). It never writes to flash.
package display

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
)

const (
	Backup            = "CMP40HXDisplayBackupV1"
	Policy            = "DISPLAY.CFG"
	Enabled           = "CMP40HX_DISPLAY_V1=1\n"
	Disabled          = "CMP40HX_DISPLAY_V1=0\n"
	V19Size           = 327168
	RTX2070Size       = 328192
	MaxVbiosSize      = RTX2070Size
	v19SHA256         = "dfe7ed94af32ba160c79ca43cbbfd66d9cb77dbb5741d1772b27299b0f838e84"
	v19Issue51SHA256  = "b295b4acd7bfca82d3da5f86e55f896d4733e609009b1d0aa371d856c5355aec"
	rtx2070FullSHA256 = "ad8495fd3b7589627e8a16d4308381ef3f9b045314cf6e2007db419ec1e24e3b"
	rtx2070SHA256     = "a8285770f7596da6aa0aa517580e2ed4a563fa44024852f6d24dbe468741ca8a"
	stockID           = "PCI\\VEN_10DE&DEV_1F0B"
	boardID           = stockID + "&SUBSYS_88041043"
)

func IsStock(id string) bool {
	id = strings.ToUpper(id)
	return id == stockID || strings.HasPrefix(id, stockID+"&")
}

func IsASUS(id string) bool {
	return isASUSDevice(id, Stock)
}

func isASUSDevice(id string, device Device) bool {
	id = strings.ToUpper(id)
	board := "PCI\\VEN_10DE&DEV_" + string(device) + "&SUBSYS_88041043"
	return id == board || strings.HasPrefix(id, board+"&") || strings.HasPrefix(id, board+"\\")
}

func imageDigest(image []byte) string {
	if len(image) != V19Size {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(image))
}

func rtx2070ImageDigest(image []byte) string {
	if len(image) != RTX2070Size {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(image))
}

func knownV19(digest string) bool {
	return digest == v19SHA256 || digest == v19Issue51SHA256
}

func ValidImage(image []byte) bool {
	return knownV19(imageDigest(image))
}

func ValidRTX2070Image(image []byte) bool {
	return rtx2070ImageDigest(image) == rtx2070SHA256
}

// The backup identifies the base V19, including when the standalone DP++
// utility has switched only the vbios value. The two ROM families never mix.
func baseV19(digest string) (base string, plus bool) {
	if knownV19(digest) {
		return digest, false
	}
	for v19, dpPlus := range dpPlusByV19 {
		if digest == dpPlus {
			return v19, true
		}
	}
	return "", false
}

type Mode uint8

var (
	ErrRestoreRequired = errors.New("restore the previous display profile first")
	ErrROMMismatch     = errors.New("the selected ROM does not match the installed V19")
)

// The software image and the driver's GSP policy are independent.
const (
	V19            Mode = 0
	V19GSP         Mode = 1
	DPPlus         Mode = 2
	DPPlusGSP           = DPPlus | V19GSP
	RTX2070Minimal Mode = 4
	RTX2070GSP          = RTX2070Minimal | V19GSP
)

func (m Mode) IsDPPlus() bool   { return m&DPPlus != 0 }
func (m Mode) IsRTX2070() bool  { return m&RTX2070Minimal != 0 }
func (m Mode) GSPEnabled() bool { return m&V19GSP != 0 }

func (d Device) validateImage(image []byte, mode Mode) (string, error) {
	if d.Policy() == "" {
		return "", errors.New("unsupported display device")
	}
	if mode > RTX2070GSP || (mode.IsRTX2070() && mode.IsDPPlus()) {
		return "", errors.New("unsupported display profile")
	}
	if mode.IsRTX2070() {
		if !ValidRTX2070Image(image) {
			return "", errors.New("expected the verified 328192-byte ASUS RTX 2070 EVO V2 Option ROM")
		}
		return rtx2070SHA256, nil
	}
	base, plus := baseV19(imageDigest(image))
	if mode.IsDPPlus() && !plus {
		return "", errors.New("J1 DP++ requires a verified DP++ image")
	}
	if !mode.IsDPPlus() && (plus || base == "") {
		return "", errors.New("expected the 327168-byte ASUS V19 software image")
	}
	return base, nil
}

// The adapter binds each name to its expected registry type. Nil means absent.
type Store interface {
	Read(name string) ([]byte, error)
	Write(name string, data []byte) error
}

func dword(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }

var profile = map[string][]byte{
	"AdapterType":                          dword(1),
	"EnableMsHybrid":                       dword(0),
	"EnableGpuFirmware":                    dword(0),
	"RmDisableGspLoad":                     dword(1),
	"RmDpuHdcpOffload":                     dword(0),
	"RmDisableHdcp22":                      dword(1),
	"RMHdcpOffload":                        dword(0),
	"RMDisableDispNotifyCfgCmd":            dword(1),
	"RMEnableIMP":                          dword(0),
	"RmDisableDisplayMux":                  dword(17),
	"RMDisableOptimalPowerForPadlinkPll":   dword(1),
	"RMDisableDispClkDisablement":          dword(1),
	"RmDispLowPowerFeatures":               dword(0),
	"RmDispInitLatencyDispclkOptimization": dword(0),
	"RMI2cValidatedPortMask":               dword(0x3ff),
	"RMI2cRevalidateDdcPortWAR":            dword(1),
	"DevicesConnected":                     nil,
}

func settings(gsp bool) map[string][]byte {
	if !gsp {
		return profile
	}
	values := maps.Clone(profile)
	values["EnableGpuFirmware"] = dword(1)
	values["RmDisableGspLoad"] = nil
	return values
}

func minimalSettings(gsp bool) map[string][]byte {
	if gsp {
		return map[string][]byte{
			"EnableGpuFirmware": dword(1),
			"RmDisableGspLoad":  nil,
		}
	}
	return map[string][]byte{
		"EnableGpuFirmware": dword(0),
		"RmDisableGspLoad":  dword(1),
	}
}

func writeVerified(store Store, name string, data []byte) error {
	if err := store.Write(name, data); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	got, err := store.Read(name)
	if err != nil {
		return fmt.Errorf("read %s: %w", name, err)
	}
	if (got == nil) != (data == nil) || !bytes.Equal(got, data) {
		return fmt.Errorf("%s readback mismatch", name)
	}
	return nil
}

// Enable commits the ESP opt-in last. Keep the recovery record until every
// registry value has been restored, including after an interrupted operation.
func Enable(store Store, image []byte, setPolicy func(bool) error) error {
	return Stock.Enable(store, image, setPolicy)
}

func (d Device) Enable(store Store, image []byte, setPolicy func(bool) error) error {
	return d.EnableProfile(store, image, false, setPolicy)
}

func (d Device) EnableProfile(store Store, image []byte, gsp bool, setPolicy func(bool) error) error {
	mode := V19
	if gsp {
		mode = V19GSP
	}
	return d.Install(store, image, mode, setPolicy)
}

func (d Device) Install(store Store, image []byte, mode Mode, setPolicy func(bool) error) error {
	if _, err := d.validateImage(image, mode); err != nil {
		return err
	}
	if mode.IsRTX2070() {
		return d.applyMinimal(store, image, mode.GSPEnabled(), setPolicy)
	}
	return d.applyProfile(store, image, mode.GSPEnabled(), setPolicy)
}

// SwitchDPPlus changes one registry value under the display lock. Retain the
// initial backup so either recognized image can be removed after interruption.
func (d Device) SwitchDPPlus(store Store, image []byte, mode Mode) error {
	base, err := d.validateImage(image, mode)
	if err != nil {
		return err
	}
	current, saved, err := d.inspectRegistry(store)
	if err != nil {
		return err
	}
	if mode.IsRTX2070() || current.IsRTX2070() {
		return ErrRestoreRequired
	}
	if mode.GSPEnabled() != current.GSPEnabled() || (!current.IsDPPlus() && !mode.IsDPPlus()) {
		return ErrRestoreRequired
	}
	if base != saved {
		return ErrROMMismatch
	}
	if current == mode {
		return nil
	}
	return writeVerified(store, "vbios", image)
}

func apply(store Store, image []byte, setPolicy func(bool) error) error {
	return Stock.apply(store, image, setPolicy)
}

func (d Device) apply(store Store, image []byte, setPolicy func(bool) error) error {
	return d.applyProfile(store, image, false, setPolicy)
}

func (d Device) applyProfile(store Store, image []byte, gsp bool, setPolicy func(bool) error) error {
	if gsp && d != RTX2060S && d != RTX2070 {
		return errors.New("GSP on requires an active 1F06 or 1F07 display profile")
	}
	installed := settings(gsp)
	for _, name := range []string{Backup, "vbios", "RmDisableGsp", "RmDisableDisplay", "EdidLock"} {
		value, err := store.Read(name)
		if err != nil {
			return fmt.Errorf("check %s: %w", name, err)
		}
		if value != nil {
			return fmt.Errorf("refusing to overwrite existing %s", name)
		}
	}
	previous := make(map[string][]byte, len(profile))
	for name := range profile {
		old, err := store.Read(name)
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		previous[name] = old
	}
	// Legacy backups omit the digest for the reference V19.
	if digest, _ := baseV19(imageDigest(image)); digest != "" && digest != v19SHA256 {
		previous["$vbios"] = []byte(digest)
	}
	if gsp {
		previous["$gsp"] = dword(1)
	}
	if d != Stock {
		previous["$device"] = []byte(d)
	}
	backup, err := json.Marshal(previous)
	if err != nil {
		return err
	}
	if err := writeVerified(store, Backup, backup); err != nil {
		return err
	}
	for name, value := range installed {
		if err := writeVerified(store, name, value); err != nil {
			return errors.Join(err, restore(store, previous, image, installed))
		}
	}
	if err := writeVerified(store, "vbios", image); err != nil {
		return errors.Join(err, restore(store, previous, image, installed))
	}
	if err := setPolicy(true); err != nil {
		return errors.Join(err, setPolicy(false), restore(store, previous, image, installed))
	}
	return nil
}

func (d Device) applyMinimal(store Store, image []byte, gsp bool, setPolicy func(bool) error) error {
	installed := minimalSettings(gsp)
	for _, name := range []string{Backup, "vbios", "RmDisableGsp", "RmDisableDisplay", "EdidLock"} {
		value, err := store.Read(name)
		if err != nil {
			return fmt.Errorf("check %s: %w", name, err)
		}
		if value != nil {
			return fmt.Errorf("refusing to overwrite existing %s", name)
		}
	}
	previous := make(map[string][]byte, len(installed))
	for name := range installed {
		old, err := store.Read(name)
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		previous[name] = old
	}
	previous["$profile"] = []byte("rtx2070")
	previous["$vbios"] = []byte(rtx2070SHA256)
	if gsp {
		previous["$gsp"] = dword(1)
	}
	if d != Stock {
		previous["$device"] = []byte(d)
	}
	backup, err := json.Marshal(previous)
	if err != nil {
		return err
	}
	if err := writeVerified(store, Backup, backup); err != nil {
		return err
	}
	for name, value := range installed {
		if err := writeVerified(store, name, value); err != nil {
			return errors.Join(err, restore(store, previous, image, installed))
		}
	}
	if err := writeVerified(store, "vbios", image); err != nil {
		return errors.Join(err, restore(store, previous, image, installed))
	}
	if err := setPolicy(true); err != nil {
		return errors.Join(err, setPolicy(false), restore(store, previous, image, installed))
	}
	return nil
}

type displayBackup struct {
	previous map[string][]byte
	device   Device
	digest   string
	gsp      bool
	rtx2070  bool
}

func (record *displayBackup) matchesImage(digest string) bool {
	if record.rtx2070 {
		return digest != "" && digest == record.digest
	}
	base, _ := baseV19(digest)
	return base != "" && base == record.digest
}

func (record *displayBackup) matchesImageBytes(image []byte) bool {
	if record.rtx2070 {
		return record.matchesImage(rtx2070ImageDigest(image))
	}
	return record.matchesImage(imageDigest(image))
}

func readBackup(store Store) (*displayBackup, error) {
	backup, err := store.Read(Backup)
	if err != nil || backup == nil {
		return nil, err
	}
	var previous map[string][]byte
	if err := json.Unmarshal(backup, &previous); err != nil {
		return nil, fmt.Errorf("invalid display backup: %w", err)
	}
	record := &displayBackup{previous: previous, device: Stock, digest: v19SHA256}
	if value, ok := previous["$profile"]; ok {
		if string(value) != "rtx2070" {
			return nil, errors.New("invalid display backup profile")
		}
		record.rtx2070 = true
		delete(previous, "$profile")
	}
	if value, ok := previous["$vbios"]; ok {
		record.digest = string(value)
		if record.rtx2070 {
			if record.digest != rtx2070SHA256 {
				return nil, errors.New("invalid display backup image digest")
			}
		} else if !knownV19(record.digest) {
			return nil, errors.New("invalid display backup image digest")
		}
		delete(previous, "$vbios")
	} else if record.rtx2070 {
		return nil, errors.New("missing display backup image digest")
	}
	if value, ok := previous["$device"]; ok {
		record.device = Device(value)
		if record.device != RTX2060S && record.device != RTX2070 {
			return nil, errors.New("invalid display backup device")
		}
		delete(previous, "$device")
	}
	if value, ok := previous["$gsp"]; ok {
		if (!record.rtx2070 && record.device == Stock) || !bytes.Equal(value, dword(1)) {
			return nil, errors.New("invalid display backup GSP policy")
		}
		record.gsp = true
		delete(previous, "$gsp")
	}
	expected := profile
	if record.rtx2070 {
		expected = minimalSettings(record.gsp)
	}
	if len(previous) != len(expected) {
		return nil, errors.New("invalid display backup fields")
	}
	for name := range expected {
		value, ok := previous[name]
		if !ok || (value != nil && len(value) != 4) {
			return nil, fmt.Errorf("invalid display backup for %s", name)
		}
	}
	return record, nil
}

func BackupDevice(store Store) (Device, error) {
	record, err := readBackup(store)
	if err != nil || record == nil {
		return "", err
	}
	return record.device, nil
}

func Restore(store Store) error {
	return Stock.Restore(store)
}

func (d Device) Restore(store Store) error {
	record, err := readBackup(store)
	if err != nil || record == nil {
		return err
	}
	if record.device != d {
		return errors.New("display backup belongs to a different device ID")
	}
	image, err := store.Read("vbios")
	if err != nil {
		return err
	}
	if image != nil && !record.matchesImageBytes(image) {
		return errors.New("vbios changed since installation, preserving the image and backup")
	}
	applied := settings(record.gsp)
	if record.rtx2070 {
		applied = minimalSettings(record.gsp)
	}
	return restore(store, record.previous, image, applied)
}

func restore(store Store, previous map[string][]byte, image []byte, applied map[string][]byte) error {
	current, err := store.Read("vbios")
	if err != nil {
		return err
	}
	if current != nil {
		if !bytes.Equal(current, image) {
			return errors.New("cannot restore a changed vbios")
		}
		if err := writeVerified(store, "vbios", nil); err != nil {
			return err
		}
	}
	var result error
	for name, installed := range applied {
		current, err := store.Read(name)
		switch {
		case err != nil:
			result = errors.Join(result, fmt.Errorf("read %s: %w", name, err))
		case bytes.Equal(current, previous[name]):
			continue
		case !bytes.Equal(current, installed):
			result = errors.Join(result, fmt.Errorf("%s changed since installation, preserving it", name))
		default:
			result = errors.Join(result, writeVerified(store, name, previous[name]))
		}
	}
	if result != nil {
		return result
	}
	return writeVerified(store, Backup, nil)
}
