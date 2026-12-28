# CMP 40HX Windows Unlock - Release Package

This package is for NVIDIA CMP 40HX (TU106, PCI ID `10de:1f0b`). It restores
compute, Tensor and RT cores. The FULL EFI enables PCIe Gen3 support,
and the Windows logon task requests Gen3 by default. It contains no third-party kernel driver.

## Quick Start

1. In BIOS, enable **Above 4G Decoding** and disable **Secure Boot**, **CSM**,
   and **Fast Boot** while testing. Use UEFI/GPT.
2. Extract the ZIP to a permanent folder writable only by administrators.
   Run `40HXInstaller.exe` as Administrator. On upgrade, select **Install EFI
   and boot entry** and **Configure PCIe logon task**. Keep **Experimental ReBAR
   relocation** selected only if you want to keep using it. Leave **Disable
   GSP** unchecked to preserve the current setting. For a Gen2 target, select
   **Gen2 only**. Click **Install selected**.
3. Shut down fully, power on and choose **40HX Unlock**.
4. After login, give the PCIe task about 15 seconds to run, then run
   `40HXCheck.exe` as Administrator.

The installer GUI and logs support `-lang en`, `-lang ru`, and `-lang zh`.
English is the default. The same choice can be made with
`CMP40HX_LANG=en|ru|zh`.

The package includes the Rust FULL EFI with a 960 KiB Booter heap.
The PCIe logon task runs `40HXInstaller.exe` as SYSTEM with `-gen3 -silent`
or `-gen2-only -silent`. Keep the executable in place. After moving it, run
`-gen3-enable` or `-gen2-enable` from the new folder as Administrator. The GUI flags outdated task paths.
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
and the current FULL EFI. Keep a backup GPU and a working recovery boot
entry. V19 changes HDCP settings and can cause a black screen.

1. Install the current FULL EFI, disable Fast Startup and boot through
   **40HX Unlock**. Confirm the NVIDIA driver starts. If using DEVID swap,
   [finish the swap](#after-enabling-devid-swap) first.
2. In GPU-Z, select the ASUS card and save its original BIOS outside the
   package folder. **Never flash the generated image.**
3. Run **40HXInstaller** as Administrator. Select **Experimental ASUS video
   outputs (V19)** and leave DEVID clear. For a passive DP to HDMI adapter
   on J1, also select **J1 DP++ (passive DP to HDMI)**. Leave DP++ clear for
   native DisplayPort, active converters and J5. Click **Install selected** and choose
   the original `.rom` or `.bin`. The installer checks the ROM hash and
   builds V19 in memory. No Python installation is needed. An existing
   supported V19 also works.
4. Wait for **Status rescan complete** and check the log for errors.
   Shut down fully. Connect one monitor to J1 (DisplayPort) or J5 (passive
   DVI-D to HDMI adapter), select that input and boot through **40HX Unlock**.
   Start at 1080p60.
5. Click **Check display setup** or run `.\40HXInstaller.exe -display-status`
   to check EFI, the NVIDIA driver and the V19 settings. Confirm the picture
   on the monitor separately.

V19 switches GSP off by default. For an active `1F06` or `1F07`, **V19 with
GSP on** is optional. A [community report](https://github.com/Cyridd/cmpunlocker/issues/55)
describes output on `1F07` with GSP enabled. The monitor connection sequence
also changed. Physical output on `1F06` remains unverified.

For J1 DP++ with GSP off on `1F0B`, `1F06` or `1F07`, run
`.\40HXInstaller.exe -display-enable-dpplus .\original.rom`. On `1F06` or
`1F07`, select both **J1 DP++** and **V19 with GSP on** or run
`.\40HXInstaller.exe -display-enable-dpplus-gsp .\original.rom` to request GSP.
To switch back to standard V19, clear DP++, keep video outputs selected
and use the same GSP setting and original dump. Both modes share the backup.
If the standalone DP++ utility already enabled the adapter and **Check
display setup** reports J1 DP++, no reinstall is needed.

For command-line setup, pass the original dump to `-display-enable` on
`1F0B`. Use `-display-enable-swap` or `-display-enable-swap-gsp` on an
already swapped card. Before changing GSP, IDs or drivers, click **Restore
display settings** or run `.\40HXInstaller.exe -display-disable` as
Administrator and cold-boot. For an EFI-only update, leave DEVID and
display clear and keep ReBAR checked if already in use.

If the screen stays black, use the backup GPU and original Windows entry
to restore the profile. The [setup and recovery guide](https://github.com/Cyridd/cmpunlocker/blob/main/windows/README.md#experimental-asus-display-output)
covers EFI logs and optional Python diagnostics.

The display tools and EFI sequence adapt [cat3399's work](https://github.com/cat3399/cmp40hx-display-unlock/tree/4312b98896bf1a982a5256d29884c97b0601764b)
and the J1 DP++ edits come from [caot60002's DP++ profile](https://github.com/caot60002/cmp40hx-dpplus/blob/v1.2.1/dpplus.patch).
Both MIT notices are in `display/LICENSE`.

## After enabling DEVID swap

The optional swap changes the PCI Device ID (36 SM: `1f07`, RTX 2070; 34 SM: `1f06`, RTX 2060 SUPER). The driver installed for CMP 40HX (`1f0b`) does not attach to the new ID, and the card shows up as "3D Video Controller".

1. Enable the swap in `40HXInstaller.exe`. Shut down completely, then power on and select **40HX Unlock**.
2. Remove the NVIDIA driver with DDU.
3. Install the official, unmodified NVIDIA driver. With the DEVID swap enabled, the card identifies itself as an RTX 2070 (`1f07`) or RTX 2060 SUPER (`1f06`), so the standard NVIDIA driver can recognize it. RainCandy/dartraiden-modified drivers, previously used for CMP 40HX (`1f0b`), are no longer required.
4. Run `40HXInstaller.exe -gen3-enable` as Administrator to set
   `RMPcieLinkSpeed=0x5` for the new device and register the logon task.
   To keep Gen2 at logon, use `-gen2-enable` instead. In the GUI, select
   **Configure PCIe logon task**, choose the target and click **Install selected**.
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

### PCIe troubleshooting

Run `40HXInstaller.exe -gen3-status` to read the link, task target and saved
pauses. Read `%TEMP%\40HX_installer.log` before the next command or add
`-log .\pcie-status.txt` for a separate file. The task name includes Gen3
in both modes.

- For a driver crash, a missing GPU or a paused slot (`0x0f`, `0x10`,
  `0x40` or an interrupted request), stop retries. Boot the original Windows
  entry, run `-gen3-disable` as Administrator and save the task log and
  `nvlddmkm` events. Power off the GPU, including the external PSU on an
  OcuLink setup. Resolve Code 43 or boot crashes first.
- Once the card is stable, use the exact `-pcie-resume` command printed
  by `-gen3-status` to clear that slot's pause. It sends no speed request.
  `-gen2-only` requests up to Gen2 once. `-gen2-enable` replaces the logon
  task and removes the installer value `RMPcieLinkSpeed=0x5`. Neither
  forces a faster link down.
- On a stable Gen3 setup, check the speed under load first. A `0x56` refusal
  can occur even when the link reaches Gen3. See the
  [correction to #50](https://github.com/Cyridd/cmpunlocker/issues/50#issuecomment-8084055720).
  If RM reports only Gen1 or Gen2 capability, check the newest EFI log,
  `gpu_tls`, `port_tls` and `RMPcieLinkSpeed=0x5` after a full shutdown and
  power-on through **40HX Unlock**.

The FULL EFI always runs Fuse. `-gen3-disable` removes either PCIe task and
the installer-managed `0x5` setting. It preserves display settings and
saved pauses. `-gen3-enable` restores the Gen3 task and `0x5` setting.
Older `GEN3.CFG` files have no effect. Issue reports reviewed on 2026-12-27.

For full BIOS, recovery, boot-manager handoff, build, and limitation
documentation, see the
[Windows guide](https://github.com/Cyridd/cmpunlocker/blob/main/windows/README.md).

The PCIe Gen3 unlock depends on the platform and the NVIDIA driver.
Do not use this package on another GPU family without independent hardware validation.
