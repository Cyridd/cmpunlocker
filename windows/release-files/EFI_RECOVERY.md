# Restore Windows boot after a 40HX Unlock failure

## Try Windows Boot Manager first

1. Shut down fully. Remove any USB drive prepared with `make_usb_efi.bat`.
   That drive starts the unlock EFI again. Use separate Windows recovery
   or installation media for repairs.
2. Open the firmware's one-time boot menu and choose the original **Windows
   Boot Manager** entry for the system disk. If the 40HX display stays blank,
   use another GPU or the integrated graphics output if available.
3. If Windows starts, put **Windows Boot Manager** first in the firmware boot
   order. Keep that entry available while troubleshooting. If only ReBAR
   causes a hang, run `40HXInstaller.exe -norebar` as Administrator and check
   that the change succeeded before trying **40HX Unlock** again.

## Before uninstalling or repairing the boot files

Back up the EFI System Partition (ESP) to another drive. Save the numbered
logs in `EFI/40HX/LOGS/` if you plan to report the failure. The uninstaller
removes managed logs. Keep a separate copy of `EFI/Boot/bootx64.efi.40hx.bak`
if present. It may be the only copy of the previous fallback bootloader.

Check which disk and ESP the firmware actually uses. Drive letters can change
in recovery. If several disks have an ESP or another boot manager shares it,
identify the correct partition and loader before writing anything.

## Remove 40HX Unlock from Windows

Run `40HXUninstaller.exe` as Administrator after checking the fallback file
below. If another boot manager has replaced the fallback since installation,
**stop before running EFI cleanup**. The uninstaller checks for conflicting
files and refuses backups that it recognizes as a Rust unlock image. On a
normal restore it writes the original fallback, verifies the restored bytes
and only then removes the backup. Review any errors and test the original
Windows entry again with the USB drive disconnected.

## If Windows Boot Manager will not start

Boot Windows installation media in UEFI mode and choose the repair option.
Have the BitLocker recovery key available for an encrypted volume. After
backing up the ESP, try **Troubleshoot → Advanced options → Startup Repair**.
A failure of the 40HX entry alone does not require rebuilding the Windows
boot database or formatting the ESP.

### Check the fallback file

On the correct ESP, compare `EFI/Boot/bootx64.efi` byte for byte with
`EFI/40HX/40HXUNLK.EFI`. A matching pair identifies the installed unlock
copy. If either file is missing or the files differ, leave the fallback
alone until you can identify it.

- If the fallback matches and `bootx64.efi.40hx.bak` is a known good copy
  of the previous loader, prefer the uninstaller when Windows is available.
  For manual recovery, copy the backup over `EFI/Boot/bootx64.efi` and compare
  the restored file with the backup byte for byte. Keep the separate backup.
- If no fallback existed before installation, there may be no backup. With
  no backup, the uninstaller removes the fallback only if it matches the
  installed unlock image. Never substitute a loader from an unrelated disk.
- If the backup is empty, untrusted or contains the unlock image itself,
  keep it and use the original boot manager's recovery procedure. Older
  installers could save an earlier unlock EFI as the backup during an
  upgrade. Once you have verified that the backup itself is an unlock EFI,
  preserve a copy off the ESP and rename the backup to an unused name
  before trying the uninstaller again. Never do this with an unidentified
  backup.

Restoring the fallback does not change the firmware boot order. Select the
original Windows entry explicitly. If that still fails, keep the ESP backup
and seek help with the disk layout before changing boot entries or files.
