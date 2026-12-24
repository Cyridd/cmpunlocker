# CMP 40HX Windows Unlock - Release Package

This package is for NVIDIA CMP 40HX (TU106, PCI ID `10de:1f0b`). It restores
the compute/Tensor path and raises the PCIe link to Gen3 x16 after Windows
loads the NVIDIA driver. It contains no third-party kernel driver.

## Quick Start

1. In BIOS, enable **Above 4G Decoding** and disable **Secure Boot**, **CSM**,
   and **Fast Boot** while testing. Use UEFI/GPT.
2. Run `40HXInstaller.exe` as Administrator.
   Select **Compute EFI** when upgrading. Select **Disable GSP** only if you
   want to switch the driver to GSP OFF.
3. Reboot and allow the `40HXUNLK.EFI` entry to run before Windows.
4. After login, give the Gen3 task about 15 seconds to run, then run
   `40HXCheck.exe` as Administrator.

The installer GUI and logs support `-lang en`, `-lang ru`, and `-lang zh`.
English is the default. The same choice can be made with
`CMP40HX_LANG=en|ru|zh`.

This package uses the Rust FULL EFI with a 960 KiB Booter heap. Installation preserves
the CMP40HX registry setting by default and updates existing login
entries to use this installer. The installer also removes old Gen2 tasks and
any WinRing0 or ThrottleStop leftovers.

## Files

- `40HXInstaller.exe` - install and configure the components.
- `40HXUninstaller.exe` - remove the components and restore the boot entry.
- `40HXCheck.exe` - verify compute throughput, GSP, ReBAR, and PCIe status.
- `files/40HXUNLK.EFI` - UEFI unlock application.
- `make_usb_efi.bat` and `copy_efi_verified.ps1` - prepare a FAT32 USB fallback.

No benchmark is bundled. For an independent compute check, use a third-party
tool such as [clpeak](https://github.com/krrishnarraj/clpeak) (CUDA backend) or
[OpenCL-Benchmark](https://github.com/ProjectPhysX/OpenCL-Benchmark).

The unlock is volatile. POST, a driver reset, FLR, or a power cycle can clear
it. No VBIOS flash is required or recommended.

## After enabling DEVID swap

The optional swap changes the PCI Device ID (36 SM: `1f07`, RTX 2070; 34 SM: `1f06`, RTX 2060 SUPER). The driver installed for CMP 40HX (`1f0b`) does not attach to the new ID, and the card shows up as "3D Video Controller".

1. Enable the swap in `40HXInstaller.exe` and cold-reboot through `40HX Unlock`.
2. Remove the NVIDIA driver with DDU.
3. Install the official, unmodified NVIDIA driver. With the DEVID swap enabled, the card identifies itself as an RTX 2070 (`1f07`) or RTX 2060 SUPER (`1f06`), so the standard NVIDIA driver can recognize it. RainCandy/dartraiden-modified drivers, previously used for CMP 40HX (`1f0b`), are no longer required.
4. Run `40HXInstaller.exe` as Administrator and press **Activate PCIe Gen3 now**. This adds `RMPcieLinkSpeed=0x5` for the new device; an error on this first attempt is expected.
5. Reboot. The logon task then switches the link to Gen3. Check with `40HXCheck.exe` or GPU-Z.

If you skip step 4, the logon task adds the value itself and one more reboot is needed. If you had selected **Disable GSP**, apply it again after the driver install.

## ReBAR

ReBAR relocation is **experimental and disabled by default**. Compute unlock
keeps working with the firmware-assigned BARs. Boots without an
explicit command-line or ESP-policy opt-in retain stock BARs.

Deploy the current Compute EFI and select **Experimental ReBAR relocation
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

The experimental allocator's memory-map, bridge and VRAM checks do not prove
that every chosen address is routable or granted by ACPI `_CRS`. It remains
platform-dependent and requires separate hardware testing. Verify Windows'
actual BAR1 size using `40HXCheck.exe` or GPU-Z.

## Verification and Logs

Verify the ZIP against the SHA-256 published with the release. After extraction,
run `.\verify_source.ps1` in PowerShell to check the files listed in the
package's own `SHA256SUMS.txt`.

Successful compute unlock normally reports `SS0=0x88888888` and
`SS1=0x00000008`. Rust EFI writes numbered logs under `EFI/40HX/LOGS/` on
its boot volume. On the mounted ESP, the checker selects the newest matching
record, even if that run was interrupted. It looks for the old C EFI log
`40hx_log.txt` only when no matching Rust log exists. For a failure report,
include `diagnose.txt` and the EFI log it names from
`%LOCALAPPDATA%\40HXUnlock\logs\`.

If the link does not reach Gen3, run `40HXInstaller.exe -gen3-status` to see what
the driver reports, then `40HXInstaller.exe -gen3` to request Gen3 again.

The EFI runs the Gen3 unlock by default. To turn it off, run
`40HXInstaller.exe -gen3-disable`, write `CMP40HX_GEN3_V1=0` and a newline to
`\EFI\40HX\GEN3.CFG`, or pass `nogen3` or `--no-gen3` as a load option.

For full BIOS, recovery, boot-manager handoff, build, and limitation
documentation, see the
[Windows guide](https://github.com/Cyridd/cmpunlocker/blob/main/windows/README.md).

The PCIe Gen3 unlock depends on the platform and the NVIDIA driver. RT cores
are enabled by the same EFI step, so turning Gen3 off also turns RT off. Do not use this package on another GPU
family without independent hardware validation.
