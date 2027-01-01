# CMP 40HX Windows Unlock - Release Package

This package is for NVIDIA CMP 40HX (TU106, PCI ID `10de:1f0b`). It restores
compute, Tensor and RT cores. The FULL EFI enables PCIe Gen3 support.
The package contains no third-party kernel driver.

## Quick Start

1. In BIOS, enable **Above 4G Decoding** and disable **Secure Boot**, **CSM**,
   and **Fast Boot** while testing. Use UEFI/GPT.
2. Extract the entire ZIP. Run `40HXInstaller.exe` as Administrator. On
   upgrade, select **Install EFI and boot entry**. Leave the saved ReBAR,
   HDA and EFI logging settings unchanged to keep them. Leave **Disable GSP**
   unchecked to preserve the current setting. Click **Install selected**.
3. Shut down fully, power on and choose **40HX Unlock**.
4. After login, run `40HXCheck.exe` as Administrator.

**High-performance plan** starts unchecked. Select it only if you want to
switch the active Windows power plan.

The installer GUI and logs support `-lang en`, `-lang ru`, and `-lang zh`.
English is the default. The same choice can be made with
`CMP40HX_LANG=en|ru|zh`.

If you use Windows hibernation (S4) or Fast Startup, select **Disable EFI
logs (S4)** under **Power** and click **Install selected**. This prevents
EFI log writes to the system partition on every boot, including resume.
Disk logging is on by default. See the
[hibernation notes](https://github.com/Cyridd/cmpunlocker/blob/main/windows/README.md#hibernation-and-efi-logs).

The package includes the Rust FULL EFI with a 960 KiB Booter heap.
Installation removes the old Gen2 and Gen3 logon tasks, the legacy
`RMPcieLinkSpeed=0x5` DWORD and project-specific driver services. It keeps
custom speed values and shared WinRing0 and ThrottleStop services and files.

## Files

- `40HXInstaller.exe` - install and configure the components.
- `40HXUninstaller.exe` - remove the components and restore the boot entry.
- `40HXCheck.exe` - check compute throughput, GSP, ReBAR and PCIe transfers.
- [HDA_AUDIO.md](HDA_AUDIO.md) - configure and troubleshoot HDMI/DP audio.
- `files/40HXUNLK.EFI` - UEFI unlock application.
- `display/` - software VBIOS generator, Windows diagnostics and MIT license.
- `make_usb_efi.bat` and `copy_efi_verified.ps1` - prepare a FAT32 unlock USB.
- [EFI_RECOVERY.md](EFI_RECOVERY.md) - restore Windows boot after an EFI failure.

For an independent compute check, use a third-party
tool such as [clpeak](https://github.com/krrishnarraj/clpeak) (CUDA backend) or
[OpenCL-Benchmark](https://github.com/ProjectPhysX/OpenCL-Benchmark).

The unlock is volatile. POST, a driver reset, FLR, or a power cycle can clear
it. No VBIOS flash is required or recommended.

## Experimental ASUS display output

Display output is off by default. The RTX 2070 profile requires one ASUS CG161P
REV. 2.00 (original `10de:1f0b`, `SUBSYS_88041043`) with J5 or J1 populated
and the current FULL EFI. Keep a backup GPU and a working recovery boot
entry in case of a black screen.

The installer backs up and applies 13 display settings shared with V19,
including HDCP, clock and I²C options. It leaves `EnableMsHybrid` and
`DevicesConnected` unchanged. To apply these settings to an older profile,
restore it first, cold-boot and install the RTX 2070 profile again.

The RTX 2070 software profile selects V19 signal levels for native J1
DisplayPort and keeps J1 DP++ for passive DP to HDMI adapters. It configures
J5 as HDMI-A for a passive DVI-D to HDMI adapter. The profile no longer
advertises dual-link DVI on J5. Physical output with these settings still
needs testing. The profile retains 0dB fan stop.
The ASUS RTX 2070 VBIOS defines the PCIe speed for each GPU
power state, with ASPM either on or off.

`P8 (Gen1) <-> P5 (Gen2) <-> P3/P0 (Gen3)`

MSI Afterburner also gains **Temperature Limit**, voltage monitoring and control, and the
voltage/frequency **Curve Editor**. [cmp-voltage](https://github.com/Cyridd/cmp-voltage)
is optional with this profile.

1. Install the current FULL EFI, disable Fast Startup and boot through
   **40HX Unlock**. Confirm the NVIDIA driver starts. If using DEVID swap,
   [finish the swap](#after-enabling-devid-swap) first.
2. Download `222744.rom` for ASUS `DUAL-RTX2070-O8G-EVO-V2-D2IS` from
   [TechPowerUp VGA BIOS #222744](https://www.techpowerup.com/vgabios/222744/222744).
   Save it outside the package folder. **Never flash this image.**
3. If a display profile is already active, click **Restore display settings**
   before upgrading it. Select **ASUS RTX 2070 profile** and leave DEVID clear.
   CPU-RM is the default, with GSP off. Leave both boxes unchecked to keep
   the current policy. Select **Enable GSP only for CPU-RM errors** on the
   right if CPU-RM fails. **Disable GSP (off by default)** overrides a
   previous GSP setting.
   Click **Install selected**, then **Select ROM…** and choose `222744.rom`.
   The installer verifies the source and the prepared J1/J5 image in memory.
4. Wait for **Status rescan complete** and check the log for errors.
   Shut down fully. Connect one monitor to J1 (DisplayPort) or J5 (passive
   DVI-D to HDMI adapter), select that input and boot through **40HX Unlock**.
   Start at 1080p60.
5. Click **Check display setup** or run `.\40HXInstaller.exe -display-status`
   to check EFI, the NVIDIA driver and the software VBIOS. Confirm the picture
   on the monitor separately.

For the same default setup in elevated PowerShell, run
`.\40HXInstaller.exe -display-enable .\222744.rom`. Use `-display-enable-gsp`
to enable GSP or `-display-enable-nogsp` to disable it. Only explicit GSP
choices save and restore GSP values with this profile.

Legacy V19 and DP++ profiles use a stock CMP dump and change GSP and HDCP
settings. See the [command-line setup](https://github.com/Cyridd/cmpunlocker/blob/main/windows/README.md#command-line-setup)
for supported combinations. Physical output on `1F06` remains unverified.

Before switching profiles, device IDs or drivers, click **Restore display
settings** or run `.\40HXInstaller.exe -display-disable` as Administrator
and cold-boot. For an EFI-only update, leave DEVID and display clear. Keep the saved
ReBAR, HDA and logging settings.

If the screen stays black, use the backup GPU and original Windows entry
to restore the profile. The [setup and recovery guide](https://github.com/Cyridd/cmpunlocker/blob/main/windows/README.md#experimental-asus-display-output)
covers EFI logs and optional Python diagnostics.

The display tools and EFI sequence adapt [cat3399's work](https://github.com/cat3399/cmp40hx-display-unlock/tree/4312b98896bf1a982a5256d29884c97b0601764b)
and the J1 DP++ edits come from [caot60002's DP++ profile](https://github.com/caot60002/cmp40hx-dpplus/blob/v1.2.1/dpplus.patch).
Both MIT notices are in `display/LICENSE`.

## Experimental HDMI and DisplayPort audio

With one card and a working display, select **Experimental HDA audio output
(10DE:10F9)** and click **Install selected**. Boot through **40HX Unlock**.
Check the controller in `40HXCheck.exe`, select the monitor in Windows
sound settings and play a test sound. Clear the checkbox and apply the
change to turn audio off. The CLI commands are `40HXInstaller.exe -audio`
and `40HXInstaller.exe -noaudio`. See [HDA_AUDIO.md](HDA_AUDIO.md) for limits.

## After enabling DEVID swap

The optional swap changes the PCI Device ID (36 SM: `1f07`, RTX 2070; 34 SM: `1f06`, RTX 2060 SUPER). The driver installed for CMP 40HX (`1f0b`) does not attach to the new ID, and the card shows up as "3D Video Controller".

1. Enable the swap in `40HXInstaller.exe`. Shut down completely, then power on and select **40HX Unlock**.
2. Remove the NVIDIA driver with DDU.
3. Install the official, unmodified NVIDIA driver. With the DEVID swap enabled, the card identifies itself as an RTX 2070 (`1f07`) or RTX 2060 SUPER (`1f06`), so the standard NVIDIA driver can recognize it. RainCandy/dartraiden-modified drivers, previously used for CMP 40HX (`1f0b`), are no longer required.
4. Shut down fully, boot through **40HX Unlock** and run `40HXCheck.exe`.
   Once the driver starts, you can [set up ASUS video outputs](#experimental-asus-display-output).
   If necessary, use **Disable GSP (off by default)** to restore CPU-RM.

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

Open `40HXCheck.exe` as Administrator. **Refresh** checks compute and the
PCIe link. **Run benchmarks** adds transfers in both directions and checks
the data returned by the GPU. The checker reports median GB/s over three
256 MiB batches per direction and checks 32 MiB after each round trip,
including the warm-up. It never requests a speed change. Use **Full report**
to inspect errors, then **Export report** to save the text.

Run `40HXCheck.exe -json -benchmark` from an elevated shell for JSON.
Omit `-benchmark` to skip transfers. **Desktop** shows the Windows display
mode on the selected GPU. **RT cores** reads the count from the NVIDIA
driver through NVAPI, even when EFI logs are disabled. If the count is
unavailable, **Enabled in EFI** means the boot log confirms the TTU flag.
Confirm ray tracing and audio playback separately.

Check the `dp4a` and WMMA FP16 measurements in `40HXCheck.exe`.
With `NOLOG.CFG` active, the checker skips EFI log export. For a display
check or a fresh diagnostic log, clear **Disable EFI logs (S4)**, click
**Install selected**, remove any `--no-log` EFI option and cold-boot through
**40HX Unlock**. Restore the setting before hibernating again.

The EFI reports `ss_or=0` and `ttu=1` in `FUSE_SHADOWS` on success. By default, the Rust EFI writes numbered logs under `EFI/40HX/LOGS/` on
its boot volume. On the mounted ESP, the checker selects the newest matching
record, even if that run was interrupted. It looks for the old C EFI log
`40hx_log.txt` only when no matching Rust log exists. For a failure report,
include `diagnose.txt` and the EFI log it names from
`%LOCALAPPDATA%\40HXUnlock\logs\`.

### PCIe troubleshooting

Run `40HXInstaller.exe -gen3-status` to read the link and saved
pauses. Read `%TEMP%\40HX_installer.log` before the next command or add
`-log .\pcie-status.txt` for a separate file.

- For a driver crash, a missing GPU or a paused slot (`0x0f`, `0x10`,
  `0x40` or an interrupted request), stop retries. Boot the original Windows
  entry, run `-gen3-disable` as Administrator and save the last PCIe result and
  `nvlddmkm` events. Power off the GPU, including the external PSU on an
  OcuLink setup. Resolve Code 43 or boot crashes first.
- Once the card is stable, use the exact `-pcie-resume` command printed
  by `-gen3-status` to clear that slot's pause. It sends no speed request.
  `-gen2-only` requests up to Gen2 once and leaves faster links alone.
- On a stable Gen3 setup, check the speed under load first. A `0x56` refusal
  can occur even when the link reaches Gen3. See the
  [correction to #50](https://github.com/Cyridd/cmpunlocker/issues/50#issuecomment-8084055720).
  If RM reports only Gen1 or Gen2 capability, check the newest EFI log,
  `gpu_tls` and `port_tls` after a full shutdown and
  power-on through **40HX Unlock**.

The FULL EFI always runs Fuse. `-gen3-disable` removes the legacy PCIe
logon task and the `RMPcieLinkSpeed=0x5` DWORD. It preserves display
settings, other speed values and saved pauses.
Older `GEN3.CFG` files have no effect. Issue reports reviewed on 2026-12-27.

For full BIOS, recovery, boot-manager handoff, build, and limitation
documentation, see the
[Windows guide](https://github.com/Cyridd/cmpunlocker/blob/main/windows/README.md).

The PCIe Gen3 unlock depends on the platform and the NVIDIA driver.
Do not use this package on another GPU family without independent hardware validation.
