# CMP 40HX Windows Unlock - Release Package

This package is for NVIDIA CMP 40HX (TU106, PCI ID `10de:1f0b`). It restores
compute, Tensor and RT cores. The FULL EFI enables PCIe Gen3 support,
and the Windows logon task requests Gen3 after the NVIDIA driver loads. It contains no third-party kernel driver.

## Quick Start

1. In BIOS, enable **Above 4G Decoding** and disable **Secure Boot**, **CSM**,
   and **Fast Boot** while testing. Use UEFI/GPT.
2. Extract the ZIP to a permanent folder writable only by administrators.
   Run `40HXInstaller.exe` as Administrator. On upgrade, select **Install EFI
   and boot entry** and **PCIe Gen3 Windows setup**. Keep **Experimental ReBAR
   relocation** selected only if you want to keep using it. Leave **Disable
   GSP** unchecked to preserve the current setting.
3. Shut down fully, power on and choose **40HX Unlock**.
4. After login, give the Gen3 task about 15 seconds to run, then run
   `40HXCheck.exe` as Administrator.

The installer GUI and logs support `-lang en`, `-lang ru`, and `-lang zh`.
English is the default. The same choice can be made with
`CMP40HX_LANG=en|ru|zh`.

The package includes the Rust FULL EFI with a 960 KiB Booter heap.
The Gen3 logon task runs `40HXInstaller.exe -gen3 -silent` as SYSTEM. Keep
that executable in place. If you move it, run `40HXInstaller.exe -gen3-enable`
from its new folder as Administrator. The GUI flags outdated task paths.
Upgrades remove old Gen2 tasks and project-specific drivers. Shared WinRing0
and ThrottleStop services and files stay in place.

## Files

- `40HXInstaller.exe` - install and configure the components.
- `40HXUninstaller.exe` - remove the components and restore the boot entry.
- `40HXCheck.exe` - verify compute throughput, GSP, ReBAR, and PCIe status.
- `files/40HXUNLK.EFI` - UEFI unlock application.
- `display/` - software VBIOS generator, Windows diagnostics and MIT license.
- `make_usb_efi.bat` and `copy_efi_verified.ps1` - prepare a FAT32 unlock USB.
- [EFI_RECOVERY.md](EFI_RECOVERY.md) - restore Windows boot after an EFI failure.

No benchmark is bundled. For an independent compute check, use a third-party
tool such as [clpeak](https://github.com/krrishnarraj/clpeak) (CUDA backend) or
[OpenCL-Benchmark](https://github.com/ProjectPhysX/OpenCL-Benchmark).

The unlock is volatile. POST, a driver reset, FLR, or a power cycle can clear
it. No VBIOS flash is required or recommended.

## Experimental ASUS display output

Display output is off by default. The V19 profile requires one ASUS CG161P
REV. 2.00 (original `10de:1f0b`, `SUBSYS_88041043`) with J5 or J1 populated
and the current FULL EFI. It disables GSP and changes HDCP settings. Keep a second GPU and
a recovery boot entry available. Read the
[setup and recovery guide](https://github.com/Cyridd/cmpunlocker/blob/main/windows/README.md#experimental-asus-display-output)
before enabling it.

After installing the current EFI, use 64-bit Python 3.9+ and an elevated
PowerShell window. Set `$stock` to your original VBIOS dump and `$v19` to a
new file outside this folder. The generator checks the SHA-256 of the
extracted Option ROM. If it rejects the hash, keep the original dump and
report the hash with the board revision. **Never flash the output.**

```powershell
python .\display\patch_vbios.py --input $stock --output $v19
```

After successful generation, select **Experimental ASUS video outputs** in
40HXInstaller, click **Install selected** and choose the V19 file. Leave the
DEVID checkbox clear. For stock `1F0B` the equivalent command is
`.\40HXInstaller.exe -display-enable $v19`. For `1F06` or `1F07`, finish the
swap and driver setup first, then use `-display-enable-swap $v19`. The
installer's headless checks passed with `1F07` (36 SMs). Physical output
with a swapped ID remains unverified.

Cold-boot through **40HX Unlock**. Click **Check display setup** or run
`.\40HXInstaller.exe -display-status` to check EFI, the driver and V19 without
a monitor. Run `python .\display\verify_display_state.py --headless` to count
the display IDs that the driver exposes for each GPU.
If the installer confirms PDISP but cannot verify J5, inspect the
`FUSE_DISPLAY_J5_IO` line in the newest EFI log. When updating only the
EFI, keep ReBAR selected if in use and leave the display and DEVID boxes
clear. The existing V19 profile and backup stay in place.
To check a real signal, connect a monitor, confirm the picture
and run `python .\display\verify_display_state.py`. Before changing the ID
or driver, click **Restore display settings** or run
`.\40HXInstaller.exe -display-disable` as Administrator and cold-boot.
If necessary, boot the original Windows entry from another GPU for recovery.
The display tools and EFI sequence adapt [cat3399's work](https://github.com/cat3399/cmp40hx-display-unlock/tree/4312b98896bf1a982a5256d29884c97b0601764b)
under the MIT license included in `display/LICENSE`.

## After enabling DEVID swap

The optional swap changes the PCI Device ID (36 SM: `1f07`, RTX 2070; 34 SM: `1f06`, RTX 2060 SUPER). The driver installed for CMP 40HX (`1f0b`) does not attach to the new ID, and the card shows up as "3D Video Controller".

1. Enable the swap in `40HXInstaller.exe`. Shut down completely, then power on and select **40HX Unlock**.
2. Remove the NVIDIA driver with DDU.
3. Install the official, unmodified NVIDIA driver. With the DEVID swap enabled, the card identifies itself as an RTX 2070 (`1f07`) or RTX 2060 SUPER (`1f06`), so the standard NVIDIA driver can recognize it. RainCandy/dartraiden-modified drivers, previously used for CMP 40HX (`1f0b`), are no longer required.
4. Run `40HXInstaller.exe -gen3-enable` as Administrator to set
   `RMPcieLinkSpeed=0x5` for the new device and register the logon task.
   In the GUI, select **PCIe Gen3 Windows setup** and click **Install selected**.
5. Shut down completely. Power on, choose **40HX Unlock**, and run
   `40HXCheck.exe` about 15 seconds after signing in.

If the task adds a missing registry value at logon, the driver picks it up
on the next boot. Reapply **Disable GSP** after installing the driver if needed.

## ReBAR

ReBAR relocation is **experimental and disabled by default**. Compute unlock
keeps working with the firmware-assigned BARs. Boots without an
explicit command-line or ESP-policy opt-in retain stock BARs.

Deploy the current FULL EFI and select **Experimental ReBAR relocation
(8 GB BAR1)** together. Later, `40HXInstaller.exe -rebar` can enable it as
Administrator. The installer verifies BCD loadoptions and writes
`\EFI\40HX\REBAR.CFG` on the ESP; the EFI reads and caches this policy before
GPU mutation. This also covers fallback launches on the same ESP, where BCD
loadoptions may not reach the image. Both deployed EFI images must match the
selected policy-aware build before enabling.

`40HXInstaller.exe -norebar` clears the file opt-in and saves the BCD opt-out.
Another boot manager can still pass `--experimental-rebar` explicitly;
literal `norebar` overrides both opt-in sources. Installer success confirms
saved configuration. Confirm activation through the EFI resize result and
actual Windows BAR1 size after a cold boot.

For AMD systems affected by [issue #25](https://github.com/Cyridd/cmpunlocker/issues/25),
install the new FULL EFI before enabling ReBAR. On supported AMD bridges,
the EFI asks the firmware to reserve MMIO space. `RESULT Configured` with
`VRAM_PROBE=skipped` confirms register readback only. Check that the driver
starts and that `40HXCheck.exe` or GPU-Z shows an 8 GiB BAR1 after a cold boot.
If the firmware refuses the reservation, compute can still work with stock BARs.
Memory map and VRAM checks on other platforms cannot guarantee that the
root complex routes the chosen address or that ACPI grants the range. Keep a separate Windows boot
entry available because relocation can still fail or hang on some systems.

## Verification and Logs

Verify the ZIP against the SHA-256 published with the release. After extraction,
run `.\verify_source.ps1` in PowerShell to check the files listed in the
package's own `SHA256SUMS.txt`.

Check the `dp4a` and WMMA FP16 measurements in `40HXCheck.exe`.
The EFI reports `ss_or=0` and `ttu=1` in `FUSE_SHADOWS` on success. Rust EFI writes numbered logs under `EFI/40HX/LOGS/` on
its boot volume. On the mounted ESP, the checker selects the newest matching
record, even if that run was interrupted. It looks for the old C EFI log
`40hx_log.txt` only when no matching Rust log exists. For a failure report,
include `diagnose.txt` and the EFI log it names from
`%LOCALAPPDATA%\40HXUnlock\logs\`.

If the link stays below Gen3, run `40HXInstaller.exe -gen3-status`. If RM
reports only Gen1 or Gen2 support, shut down completely and power on through
**40HX Unlock**. If the problem persists, check `RMPcieLinkSpeed=0x5` and
include `gpu_tls` and `port_tls` from `CMPUNLOCKER-FUSE: RESULT` in the report.

- If Gen3 is available but the request returns `0x56` while the 40HX drives
  a monitor, move the display to another GPU, stop GPU workloads and try
  `-gen3` at idle. One [report](https://github.com/Cyridd/cmpunlocker/issues/50)
  describes success in P8. There is no established P8 requirement.
- If `0x40` is followed by a driver crash as in
  [issue #46](https://github.com/Cyridd/cmpunlocker/issues/46), stop retrying.
  Use the original Windows boot entry, run `-gen3-disable` as Administrator
  and save the Gen3 log and matching `nvlddmkm` events.

The FULL EFI always runs Fuse. `40HXInstaller.exe -gen3-disable` removes
only the Windows logon task and the installer-managed registry setting.
`-gen3-enable` restores both. Older `GEN3.CFG` files have no effect.

For full BIOS, recovery, boot-manager handoff, build, and limitation
documentation, see the
[Windows guide](https://github.com/Cyridd/cmpunlocker/blob/main/windows/README.md).

The PCIe Gen3 unlock depends on the platform and the NVIDIA driver.
Do not use this package on another GPU family without independent hardware validation.
