package hxcore

import (
	"bytes"
	"fmt"
	"os"
)

// Check for a previous Rust unlock image in a backup created by an older
// installer. These markers are shared by the pre-Fuse and Fuse builds.
func unlockFallback(data []byte) bool {
	return bytes.Contains(data, []byte("CMPUNLOCKER: BEGIN control=")) &&
		bytes.Contains(data, []byte("CMPUNLOCKER: TRANSACTION "))
}

// A later OS or boot manager update may have replaced the fallback. Do
// not overwrite that file while an older backup occupies the backup slot.
func checkBootBackup(backup, current, installed []byte) error {
	if len(backup) == 0 || unlockFallback(backup) {
		return fmt.Errorf("bootx64.efi.40hx.bak is empty or contains the unlock EFI. Check EFI_RECOVERY.md")
	}
	if current != nil && !bytes.Equal(current, backup) && (len(installed) == 0 || !bytes.Equal(current, installed)) {
		return fmt.Errorf("bootx64.efi changed since installation. Keep both files and check EFI_RECOVERY.md")
	}
	return nil
}

// PrepareBootFallback must run before writing either EFI copy. On systems
// originally lacking a fallback, the old unlock image is not a backup.
func PrepareBootFallback(primary, fallback, backup string, selected []byte) (bool, error) {
	current, err := os.ReadFile(fallback)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	installed, err := os.ReadFile(primary)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	saved, err := os.ReadFile(backup)
	if err == nil {
		if bytes.Equal(current, selected) {
			installed = selected
		}
		return false, checkBootBackup(saved, current, installed)
	}
	if !os.IsNotExist(err) {
		return false, err
	}
	if current == nil || bytes.Equal(current, selected) || (len(installed) != 0 && bytes.Equal(current, installed)) {
		return false, nil
	}
	if unlockFallback(current) {
		return false, fmt.Errorf("unmatched unlock EFI at bootx64.efi. Check EFI_RECOVERY.md before upgrading")
	}
	if err := BackupFileVerified(fallback, backup); err != nil {
		return false, fmt.Errorf("back up bootx64.efi: %w", err)
	}
	return true, nil
}

func restoreBootFallback(fallback, backup string, installed []byte) error {
	current, err := os.ReadFile(fallback)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	saved, err := os.ReadFile(backup)
	if err != nil {
		return err
	}
	if err := checkBootBackup(saved, current, installed); err != nil {
		return err
	}
	return RestoreFileBackupVerified(fallback, backup)
}
