# CMP 40HX Windows / UEFI Unlock

UEFI and Windows tools for NVIDIA CMP 40HX (TU106, PCI ID `10de:1f0b`). This is
the Windows half of [`cmpunlocker`](../README.md); the Linux kernel-module
patches live at the repository root.

The FULL EFI enables compute, Tensor and RT cores and PCIe Gen3 support.
The [ASUS RTX 2070 VBIOS](#experimental-asus-display-output) sets the target
PCIe speed for each GPU power state. Check the negotiated speed and width
under load. Both depend on the slot, platform and driver.

This is a volatile boot-time unlock. It does not flash the VBIOS and must be
applied again after a power cycle.

## Results

| Area | Observed result |
| --- | --- |
| Compute | `SS0=0x88888888`, `SS1=0x00000008`; Tensor Core FP16 from about 1.1 to about 72 TFLOPS (clpeak WMMA) and INT8 `dp4a` from about 1 to about 34 TOPS on the reference card; see [`docs/results.md`](../docs/results.md) |
| PCIe | Gen3 x16 (`8.0 GT/s`) after the EFI unlock and the driver's RM speed request; tested on NVIDIA `621.01` |
| ReBAR | BAR1 enlarged from 64 MiB to 8 GiB; confirmed on hardware in GPU-Z and `40HXCheck.exe` with the ESP-policy build |
| NVIDIA driver | FULL compute unlock tested with GSP on and off. The GSP-on test used the Rust EFI |

The Fuse stage enables RT cores (see
[RT-core unlock](../docs/rt-cores.md)). This tree targets CMP 40HX only.

## ReBAR / 8 GiB BAR1

The default EFI path keeps the firmware-assigned BARs and bridge windows.
Compute unlock does not require ReBAR relocation.

ReBAR starts off on a clean installation. The installer reads the saved
ESP policy and the 40HX boot entry. An EFI upgrade or full installation
preserves those settings unless you change **Experimental ReBAR relocation
(8 GB BAR1)**. Select the box to enable relocation or clear it to disable
it, then click **Install selected**. Deploy the current FULL EFI before
enabling ReBAR or select both together. The equivalent commands are
`40HXInstaller.exe -rebar` and `40HXInstaller.exe -norebar`.

The installer verifies the BCD loadoptions and writes an explicit policy to
`\EFI\40HX\REBAR.CFG` on the ESP. Firmware may pass binary Windows
OptionalData to a copied boot entry, so BCD readback alone is insufficient.
Both the primary and fallback images must match the selected policy-aware EFI
before enabling.

The EFI reads and caches the policy before GPU mutation, including when
launched through the fallback path on that ESP. Missing or invalid policy
files provide no opt-in. `-norebar` clears the file opt-in and saves the BCD
opt-out. For another boot manager, a literal `--experimental-rebar` remains
supported; a literal `norebar` overrides both sources. The installer reports
saved configuration. Confirm activation through the EFI allocator result and
the actual Windows BAR1 size after a cold boot.

If an earlier build hangs or reports `NoWindow` on an AMD board like the ones
in [issue #25](https://github.com/Cyridd/cmpunlocker/issues/25), redeploy
the updated FULL EFI before enabling ReBAR. Keep a separate Windows boot
entry for recovery. Enabling the option alone leaves the old EFI in place.

On supported AMD ports, the EFI requests free MMIO from the firmware and
moves the prefetchable window on each bridge between the root and the GPU.
`RESULT Configured` means the BARs and bridge registers read back correctly.
The EFI skips VRAM reads on this path. After a cold boot, check for an
8 GiB BAR1 in `40HXCheck.exe` or GPU-Z and confirm that the driver starts.
If the firmware refuses the reservation, compute can still work with
stock BARs. See [ReBAR placement and logs](efi-rust/tests/REBAR_HARDWARE.md#refusal-rollback-and-logs).

Other systems use the existing bridge and memory map checks followed by
BAR readback and VRAM probes. These checks
do **not** establish an ACPI `_CRS` resource grant, root-complex routing or safe
resource allocation for every topology. Failed checks attempt to restore the
original registers, but rollback cannot guarantee recovery from a stalled
firmware/MMIO transaction. This is why relocation requires explicit opt-in.
See [the disk/PCI audit](../docs/research/WINDOWS_DISK_PCI_AUDIT.md).

## Package Contents

The release workflow builds the Go executables from source. Download
`CMP40HX-Windows-vX.Y.Z.zip` from the GitHub Releases page, verify it against the
attached `SHA256SUMS.txt`, and extract the entire ZIP. The `SHA256SUMS.txt`
inside the ZIP verifies the individual package files. `tools/build_release.bat` builds the tools and
assembles a package into `release-fork/` from the following inputs:

- `tools/inst40hx/` - GUI and command-line installer (`40HXInstaller.exe`).
- `tools/uninstall40x/` - component-level cleanup and restore (`40HXUninstaller.exe`).
- `tools/check40x/` - read-mostly status and diagnostic tool (`40HXCheck.exe`).
- `tools/inst40hx/embed/40HXUNLK.EFI` - the UEFI unlock application.
- [`display/`](display/) - VBIOS preparation, Windows display diagnostics and the MIT notices for V19 and DP++.
- [`release-files/`](release-files/) - documents and helpers that ship alongside
  the binaries, including `make_usb_efi.bat` for a FAT32 unlock USB,
  [EFI_RECOVERY.md](release-files/EFI_RECOVERY.md) and the package README.
  For an independent compute check, use a third-party tool such as
  [clpeak](https://github.com/krrishnarraj/clpeak) (CUDA backend) or
  [OpenCL-Benchmark](https://github.com/ProjectPhysX/OpenCL-Benchmark).

The installer embeds only Rust FULL from [`efi-rust/`](efi-rust/README.md), with
the mandatory Fuse stage. It embeds and loads no kernel driver.
The old C implementation in [`tools/unlock40x/`](tools/unlock40x/) supplies
firmware inputs and reference functions for the Rust tests.
Fork-specific changes and research boundaries are documented in
[`FORK_CHANGES.md`](FORK_CHANGES.md).

## Before Installing

Use a UEFI/GPT installation and keep a Windows installer USB or another boot
entry available for recovery. In firmware setup:

1. Enable **Above 4G Decoding**.
2. Disable **Secure Boot** and **CSM**. Secure Boot can stay on if you sign the
   EFI application with your own key — see [Secure Boot](#secure-boot).
3. Disable **Fast Boot** while testing.
4. Prefer the CPU-connected PCIe x16 slot for the CMP 40HX.
5. Leave Resizable BAR on Auto or Enabled when available.
6. If the EFI aborts at FWSEC (`FAILURE_PARKED NOT_READY` or `IOMMU_ERROR`),
   disable **Intel VT-d** / **IOMMU** and **Pre-Boot DMA Protection** (or
   **DMA Control Guarantee**) in firmware setup. The Rust EFI maps its DMA
   buffers through `EDKII_IOMMU_PROTOCOL` when firmware exposes that protocol,
   but boards with non-standard pre-boot DMA protection can still block
   unmapped GPU transfers.

The installer checks the boot mode and reports when an MBR/Legacy conversion
is required. Do not flash the VBIOS as part of this project.
If you use hibernation or Fast Startup, review the
[EFI log setting](#hibernation-and-efi-logs) before the first boot.

## Secure Boot

`40HXUNLK.EFI` is registered as a **firmware boot entry**, so the firmware
itself validates it against the platform's signature database (`db`) before
executing it. No shim is involved, which means **MOK enrollment does not apply
here** — `mokutil`/`MokManager` only matter when the firmware loads shim and
shim loads the next stage. The key has to be in `db`.

The shipped `40HXUNLK.EFI` is deliberately **unsigned**. A signature is bound to
one person's private key, so signing it upstream would break the reproducible
build (the SHA-256 in `SHA256SUMS.txt` could no longer be reproduced from
source) and would be unverifiable for everyone else anyway. So there are two
supported configurations:

| | Secure Boot | EFI |
| --- | --- | --- |
| Default | off | shipped, unsigned |
| Coexistence | on | signed by you, your key enrolled in `db` |

With Secure Boot on and an unsigned EFI, most firmware silently skips the entry:
Windows boots normally, the unlock never runs, and nothing reports an error.
`40HXCheck.exe` names this case explicitly instead of reporting a plain
"not unlocked" — see [Verify the Unlock](#verify-the-unlock).

### Signing the EFI with your own key

On Linux, `windows/tools/unlock40x/sign_efi.sh` signs the current unsigned Rust
FULL image by default: it picks a freshly built
`windows/efi-rust/target/x86_64-unknown-uefi/release/cmp40-unlock-full.efi` if
present, otherwise the installer's embedded `windows/tools/inst40hx/embed/40HXUNLK.EFI`.
Set `IN=<path>` to sign a specific unsigned file (such as `files/40HXUNLK.EFI`
from a release ZIP).

```bash
sudo sbctl create-keys                       # once, if you have no keys yet
sudo sbctl enroll-keys --microsoft           # once; see the warning below
cd windows/tools/unlock40x
sudo ./sign_efi.sh                           # signs Rust FULL -> 40HXUNLK.signed.efi
```

To rebuild the unsigned Rust FULL image from source before signing, run
`RUSTUP_TOOLCHAIN=1.101.0 bash build_installer_efi.sh` in `windows/efi-rust/`
first (see [EFI Build](#efi-build) below).

`sign_efi.sh` never overwrites the unsigned build, refuses an already-signed
input, verifies that the output carries a certificate table, and prints
the signer's subject so you can confirm it is your key. It works with `sbsign`
too if `sbctl` is not installed (`SBSIGN=`, `KEY=`, `CERT=`).

> **`--microsoft` is not optional in practice.** Enrolling your keys without
> the Microsoft certificates removes them from `db`, which stops Windows' own
> boot manager — and on many boards the discrete GPU's option ROM — from
> validating. Keep them unless you know exactly why you don't want them.

On Windows you can sign with the SDK's `signtool` instead, using the same key
pair exported as a PFX:

```bat
signtool sign /f db.pfx /fd sha256 /p <password> 40HXUNLK.signed.efi
```

Then install with the signed image:

```text
40HXInstaller.exe -efi C:\path\to\40HXUNLK.signed.efi
```

A file named `40HXUNLK.signed.efi` placed next to `40HXInstaller.exe` is picked
up automatically, including when the GUI is used. Sign the current FULL EFI
when upgrading. The installer rejects ZERO and older signed images that lack
the FULL Fuse marker before writing either EFI copy. It prints which
image it deployed, its SHA-256, and its signature state; a signed image's hash
intentionally differs from the one in `SHA256SUMS.txt`, because the signature is
part of the file. Keep signed copies local — `.gitignore` excludes
`*.signed.efi` for that reason.

Note that the installer also writes the same image to the standard fallback path
`\EFI\Boot\bootx64.efi` (backing up the original as `bootx64.efi.40hx.bak`), so
an unsigned image breaks that path under Secure Boot as well. The uninstaller
restores the backup after checking the current fallback. If an upgrade or
removal reports a conflicting bootloader or an invalid backup, follow the
[recovery guide](release-files/EFI_RECOVERY.md) before retrying.

### Firmware quirks worth knowing

- `sbctl status` reports known firmware quirks. **FQ0001 — "Defaults to
  executing on Secure Boot policy violation"** means the board runs a binary
  that fails validation instead of refusing it. If your firmware has this quirk,
  an unsigned EFI may appear to work with Secure Boot on. Do not rely on it:
  it is a firmware bug, it can be fixed by a BIOS update, and it also means
  Secure Boot is not protecting you.
- Setup Mode must be enabled in firmware setup before `sbctl enroll-keys` can
  write `PK`/`KEK`/`db`.
- Some boards clear custom keys on a CMOS reset. After one, re-enroll before
  expecting the signed entry to boot.

### Confirming it works

Reboot with Secure Boot enabled, then from Windows:

```text
40HXCheck.exe -json
```

`firmware.unlock_efi_state` must read `"signed"`, and `verdict.status` must not
be `"secure_boot_blocks_unsigned_efi"`. `firmware.unlock_efi_signer` shows the
certificate's Common Name, which should be the key you enrolled.

## Installation

Run `40HXInstaller.exe` as Administrator. The GUI scans the current state and
preselects missing or outdated components. A complete installation preserves
the configured GSP policy and leaves the optional display profile alone.
**High-performance plan** starts unchecked. To switch power plans, select
it and click **Install selected**.

- Deploys `40HXUNLK.EFI` and registers the **40HX Unlock** boot entry
  for PCIe Gen3 support, RT cores and compute.
- Removes the old `40HX PCIe Gen3 Bring-up` logon task in either speed mode
  and clears `RMPcieLinkSpeed` only if it is a DWORD equal to `0x5`. A fresh
  installation creates neither the task nor the value.
- Removes the old Gen2 tasks (`40HXGen2`, `40HX PCIe Gen2 Bring-up`,
  `40HXGen2Retry`), the obsolete `40HXGspEnsure` task, the old Run key and
  the `40hx_bridge`, `40hx_early` and `40hx_early-d` driver services and files.
- Disables Windows Fast Startup and PCIe ASPM.

Earlier installer builds were tested with an explicit GSP-OFF upgrade. With
`EnableGpuFirmware=1` set first, **Disable GSP** changed it to `0`, and the old
Gen2 login task left it at `0`.

When upgrading, install the new EFI and the new installer together. The GUI
recognizes an outdated ESP image and preselects **Install EFI and boot entry**.
If you use Secure Boot, sign the new EFI and select it with `-efi` or the
signed sidecar described above.

The CMP 40HX uses CPU-RM by default on Windows, with GSP off. Leave both
GSP boxes unchecked to preserve the current setting. If an earlier installation
enabled GSP, **Disable GSP (off by default)** writes `EnableGpuFirmware=0`.
A stale EFI blocks that change. A standalone GSP choice survives uninstallation.
The [display profile](#experimental-asus-display-output) saves GSP settings
for rollback only when it manages them.

In checker JSON, `gpu.gsp` describes the registry policy. Values are
`enabled`, `disabled`, `default` (no override), and `unknown` (unreadable or
unrecognized). To check the running firmware, use `nvidia-smi -q`.

After installation, shut down fully, power on and select **40HX Unlock**. The EFI screen should appear briefly before
Windows starts. Run `40HXCheck.exe` after signing in.

The installer and checker support English, Russian and Chinese. The checker uses the installer’s saved language unless you pass `-lang`.

```text
40HXInstaller.exe -lang en   # English (default)
40HXInstaller.exe -lang ru   # Russian
40HXInstaller.exe -lang zh   # Chinese
```

`CMP40HX_LANG=en|ru|zh` can be used instead of the command-line option. The
selection applies to the GUI and translated legacy log messages.

## Hibernation and EFI logs

EFI disk logging is on by default. If you use Windows hibernation (S4) or
Fast Startup, select **Disable EFI logs (S4)** under **Power** in
`40HXInstaller.exe` and click **Install selected**. On upgrade, keep
**Install EFI and boot entry** selected too. Both EFI copies must match
the selected FULL image and support `NOLOG.CFG`.

The checkbox shows the saved setting when the installer can read the ESP.
If the scan fails, the installer logs a warning and leaves the box clear.
Leave it clear to preserve the existing setting, or select it to request
console-only logging. Saving the change requires access to the ESP.

The setting applies to every boot, including cold boots.
FULL and ZERO still print console checkpoints and read the other
policies. They leave `\EFI\40HX\LOGS` and `\EFI\40HX\HDAEXP.TXT` untouched,
even on failure. The Windows installer keeps its own activity log.

The installer writes `CMP40HX_NOLOG_V1=1` followed by a single LF to
`\EFI\40HX\NOLOG.CFG` on the EFI System Partition (ESP). Clearing the box
and clicking **Install selected** writes `CMP40HX_NOLOG_V1=0` with the same
line ending. A boot manager can pass `--no-log` directly to the EFI.
Either opt-out takes precedence over `--trace`. See the
[logging policy](efi-rust/LOGGING_POLICY.md#console-only-mode) for details.

[Issue #66](https://github.com/Cyridd/cmpunlocker/issues/66) (reviewed
2027-01-01) reports cross-linked files and invalid FAT32 allocation records
on the ESP after S4 resume with Fast Startup off. Windows may restore cached
FAT metadata from before hibernation and later reuse clusters the EFI
allocated during resume. Disabling EFI logs avoids those writes. It cannot
repair existing filesystem damage.

The same report describes a separate resume failure, `0xC0000411`
(Kernel-Boot event 158, `BL_LOG_ERROR_RES_INVALID_HBBOOT_MEM_MAP`).
The [DMA allocator](efi-rust/app/src/dma.rs) retains `MemoryType::RESERVED`
pages because the GPU may still hold DMA pointers. Different page placement
between boots is one possible cause of the memory map mismatch. The cause
remains unconfirmed, and the log setting leaves DMA allocation unchanged.

## Experimental HDA audio output

The CMP 40HX HDA function (`10DE:10F9`) is hidden at POST, so HDMI/DP audio has
no output device. The FULL EFI contains an opt-in audio step that exposes
function 1 and assigns its BAR0 inside a 1 MiB extension of the parent root
port window. It is disabled by default and enabled only by
`\EFI\40HX\AUDIO.CFG` (`CMP40HX_AUDIO_V1=1`). Use `40HXInstaller.exe -audio`
or select **Experimental HDA audio output (10DE:10F9)**. Clear the box
or use `-noaudio` to disable it. Click **Install selected** after changing
the checkbox. The installer preserves the setting across upgrades. The
EFI applies it on each boot with a single card. See [HDA_AUDIO.md](HDA_AUDIO.md) for the mechanism, limits and log
format.

## Experimental ASUS display output

The optional profile targets one ASUS CG161P REV. 2.00 with original ID
`10de:1f0b`, `SUBSYS_88041043` and a populated J5 (DVI-D with a passive HDMI
adapter) or J1 (DisplayPort). Check the board and connector first. The PCI ID
cannot identify missing components or a damaged port. Black screens, a failed
driver start and firmware hangs are possible. Keep another GPU or remote
access and a working recovery boot entry available.

### Get a picture on one monitor

The default display profile uses a software copy of the ASUS
`DUAL-RTX2070-O8G-EVO-V2-D2IS` Option ROM (same CG161P Rev. 2.00 PCB).
Download the original VBIOS from
[TechPowerUp VGA BIOS #222744](https://www.techpowerup.com/vgabios/222744/222744)
([direct `.rom` download](https://www.techpowerup.com/vgabios/222744/222744.rom)).
For native DisplayPort on J1, the installer selects DP level table 0, as in
V19 and V19 DP++. The RTX 2070 DP++ entry for passive DP to HDMI adapters
stays intact. J5 uses single-link HDMI-A signaling through the physical
DVI-D socket. Use a passive DVI-D to HDMI adapter. Do not rely on dual-link
DVI modes with this profile.

The profile retains the RTX 2070 settings for 0dB fan stop and automatic
PCIe Gen1/Gen2/Gen3 switching. It also
unlocks **Temperature Limit**, voltage monitoring and control, and the
voltage/frequency **Curve Editor** in MSI Afterburner. These controls work
without [cmp-voltage](https://github.com/Cyridd/cmp-voltage).

**Never flash this image to SPI.** The installer applies it in software.

1. Install the current FULL EFI, disable Fast Startup and boot through
   **40HX Unlock**. Check that the NVIDIA driver starts without Code 43.
   If using a swapped ID (`1F07` / `1F06`),
   [finish the swap and driver setup first](#after-enabling-devid-swap).
2. Download `222744.rom` (ASUS `DUAL-RTX2070-O8G-EVO-V2-D2IS`, SHA-256
   `ad8495fd3b7589627e8a16d4308381ef3f9b045314cf6e2007db419ec1e24e3b`) and keep
   it outside the package folder.
3. Run **40HXInstaller** as Administrator. To upgrade an existing display
   profile, [restore it first](#roll-back-the-display-profile). Select
   **ASUS RTX 2070 profile**. Leave DEVID clear, even after a swap. Leave both GSP boxes
   unchecked to keep the current setting. If the default CPU-RM mode fails,
   select **Enable GSP only for CPU-RM errors** to the right of the ASUS option.
   Click **Install selected**, then **Select ROM…** and choose `222744.rom`.
4. Wait for the result and **Status rescan complete**. Resolve any errors
   before restarting. Shut down fully. Connect one monitor to J1 (native DP or
   passive DP to HDMI) or J5 (passive DVI-D to HDMI). Select that input on the
   monitor, then power on through **40HX Unlock**.
5. Start at 1080p60. Check for a stable picture in Windows. If the screen
   stays black, use the backup GPU to [check the setup](#check-the-setup-without-a-monitor)
   or [restore the previous settings](#roll-back-the-display-profile).

The installer verifies `222744.rom` (1,047,040 bytes) or its extracted
328,192-byte Option ROM, prepares the override in memory and checks the
result against SHA-256
`4be920583b1e8b65fb6221968c264bc7458341a24dd65b9a50bf0a561107ee74`.
It also accepts this exact prepared image. The source file stays unchanged.
The earlier Linux test on a 36-SM card swapped to `1F07` used the unmodified
retail image. Physical output with the new J1 and J5 settings still needs
testing.

The GUI also accepts a supported original ASUS CMP 40HX dump or V19 image
as a fallback. It asks for separate confirmation because legacy V19 disables
GSP and changes HDCP settings. Use the CLI for other legacy modes.

### Command-line setup

From the extracted folder, use one command in elevated PowerShell. Replace
`.\222744.rom` with the path to the downloaded RTX 2070 EVO V2 ROM (or
`.\original.rom` for the legacy stock-ROM V19/DP++ fallback).

| Desired profile | Command |
| --- | --- |
| Retail RTX 2070 VBIOS, keep GSP unchanged (default for `1F0B`/`1F06`/`1F07`) | `.\40HXInstaller.exe -display-enable .\222744.rom` |
| Retail RTX 2070 VBIOS, enable GSP only for CPU-RM errors | `.\40HXInstaller.exe -display-enable-gsp .\222744.rom` |
| Retail RTX 2070 VBIOS, disable GSP | `.\40HXInstaller.exe -display-enable-nogsp .\222744.rom` |
| Legacy V19 on `1F0B`, GSP off | `.\40HXInstaller.exe -display-enable .\original.rom` |
| Legacy V19 on swapped `1F06`/`1F07`, GSP off | `.\40HXInstaller.exe -display-enable-swap .\original.rom` |
| Legacy V19 on swapped `1F06`/`1F07`, GSP on | `.\40HXInstaller.exe -display-enable-swap-gsp .\original.rom` |
| Legacy V19 J1 DP++ on `1F0B`/`1F06`/`1F07`, GSP off | `.\40HXInstaller.exe -display-enable-dpplus .\original.rom` |
| Legacy V19 J1 DP++ on `1F06`/`1F07`, GSP on | `.\40HXInstaller.exe -display-enable-dpplus-gsp .\original.rom` |

A swapped card needs an enabled `DEVID.CFG` and 3D controller class
`CC_0302`. Windows assigns the new ID a different driver instance. Both EFI
copies must match the selected image. For a signed image, supply the same
`-efi` argument or sidecar used at installation.

The RTX 2070 profile backs up the previous values, applies the 13 display
DWORDs below, writes the verified 328,192-byte RTX 2070 `vbios` override
and writes `DISPLAY.CFG` last. These display settings also apply when
you select a GSP mode explicitly.

| DWORD value | Registry entries |
| --- | --- |
| `1` | `AdapterType`, `RmDisableHdcp22`, `RMDisableDispNotifyCfgCmd`, `RMDisableOptimalPowerForPadlinkPll`, `RMDisableDispClkDisablement`, `RMI2cRevalidateDdcPortWAR` |
| `0` | `RmDpuHdcpOffload`, `RMHdcpOffload`, `RMEnableIMP`, `RmDispLowPowerFeatures`, `RmDispInitLatencyDispclkOptimization` |
| `17` | `RmDisableDisplayMux` |
| `0x3ff` | `RMI2cValidatedPortMask` |

The RTX 2070 profile leaves `EnableMsHybrid` and `DevicesConnected` alone.
By default, installation, display checks and rollback also leave
`EnableGpuFirmware` and `RmDisableGspLoad` untouched, even if either value
is missing or changes later.

The fallback option `-display-enable-gsp` sets `EnableGpuFirmware=1` and
removes `RmDisableGspLoad`. To force CPU-RM, `-display-enable-nogsp` sets
`EnableGpuFirmware=0` and `RmDisableGspLoad=1`.
Both choices save the previous values for rollback. To switch modes or
upgrade an existing profile, [restore it first](#roll-back-the-display-profile).
Legacy V19 and DP++ profiles also manage display and HDCP settings. The
optional standalone generator still works with Python 3.9+ and a new output
filename outside the package.

```powershell
python .\display\patch_vbios.py --profile rtx2070 --input ..\222744.rom --output ..\rtx2070-evo-v2-optrom.bin
python .\display\patch_vbios.py --profile v19 --input ..\original.rom --output ..\v19.bin
python .\display\patch_vbios.py --profile dpplus --input ..\original.rom --output ..\dpplus.bin
```

### Check the setup without a monitor

This check needs a fresh FULL log. Clear [Disable EFI logs (S4)](#hibernation-and-efi-logs),
apply the change and remove any `--no-log` boot option before the diagnostic boot.
Restore the opt-out before hibernating again.

Cold-boot through **40HX Unlock**. Keep the desktop on a second GPU. Click
**Check display setup** or run `.\40HXInstaller.exe -display-status` as
Administrator. The check reads the PCI ID, driver status, EFI policies,
registry settings, the software VBIOS hash and the latest EFI log. It accepts a complete
FULL log only if the checksum, display initialization record, device ID,
SM count and Windows handoff agree. A missing EDID is expected with no cable.

If the check reports a clock mismatch, look for `UTC_RTC`, `log-boot` and
`DISPLAY.CFG-boot` in the installer log. The installer reads the Windows
`RealTimeIsUniversal` setting to interpret the firmware timestamp. It leaves
the Windows timestamp on `DISPLAY.CFG` unchanged. A stale log can explain
what happened during an earlier boot. It cannot pass the current boot check.

If PDISP initialized but J5 remains unconfirmed, check `FUSE_DISPLAY_J5_IO`
in the EFI log. Older builds only recorded `ready=false`. To update the EFI
with V19 already enabled, select **Install EFI and boot entry (PCIe Gen3, RT cores, Compute)**
and leave the ReBAR, audio and log settings unchanged. Click **Install selected**, then cold-boot
through **40HX Unlock**. The saved V19 settings and backup stay in place.

A pass cannot establish that the driver used the override or that a
connector delivers a signal.

For a separate driver check, run `python .\display\verify_display_state.py --headless`.
It asks NVAPI for the number of possible display IDs on each GPU, including
disconnected outputs. Compare the CMP entry before and after enabling the
profile. A zero count means the query returned no outputs. An NVAPI error
means the count is unknown. If two adapters have the same name, this list
alone cannot tell them apart.

### Check a physical output

For a monitor with DisplayPort input, connect J1 directly with a DisplayPort
cable. For HDMI, the reference setup used J5 with a passive DVI-D to HDMI
adapter. For optional diagnostics with 64-bit Python 3.9+, run
`python .\display\verify_display_state.py` and check the active path, EDID,
signal timing and scanline samples for the monitor attached to the CMP.
The script also lists other GPUs. Confirm the picture on the actual monitor
and check link stability. See the [board results and limits](../docs/research/CMP40_DISPLAY_OUTPUT_PROBE.md).

### Roll back the display profile

Click **Restore display settings** or run `.\40HXInstaller.exe -display-disable`
as Administrator before switching profiles, device IDs or drivers. Cold-boot
again. The command clears the ESP opt-in and restores only settings managed
by the profile. Removing the EFI component also attempts this cleanup.

An older RTX 2070 backup restores only the entries that version managed.
Profiles with explicit GSP choices and legacy V19/DP++ profiles restore the
previous GSP values, including their absence. Restore those
profiles before manually changing GSP. If a managed value has changed
independently, the installer reports the conflict and retains the backup.
Keep the backup intact until the restore succeeds.

If EFI hangs, boot the original Windows entry or a recovery USB and rename
`\EFI\40HX\DISPLAY.CFG` on the ESP. Remove any `--experimental-display`
load option. Use the backup GPU and Windows Safe Mode if needed to run
`-display-disable`. Skipping the EFI stage alone leaves the registry override
in place.

### Linux proprietary-driver result (separate configuration)

A separate Linux test confirmed a working `1920x1080` desktop through the CMP 40HX's native DisplayPort output on one ASUS CG161P REV. 2.00 board (`10de:1f0b`, `SUBSYS_88041043`). It used Manjaro `6.18.44-1-MANJARO` with the proprietary NVIDIA `620.85.02` driver and GSP disabled.

**This Linux result did not use the retail RTX 2070 VBIOS `222744` profile described above.** It used a V19 software Option-ROM override generated from the tested CMP 40HX stock dump, supplied through NVIDIA's per-device binary registry mechanism. No physical SPI flash or OTP/fuse programming was performed.

The same boot reached PCIe Gen3 **x8** (not x16) and passed a 256 MiB pinned CUDA DMA integrity test: H2D `5.802 GB/s`, D2H `6.329 GB/s`, with all `268435456` bytes verified. This is one-board research evidence, not a Linux installation procedure or a compatibility guarantee for other PCB revisions.

See the [full Linux test report](../docs/research/CMP40_LINUX_PROPRIETARY_DP.md) and the [redacted RM, PCIe and CUDA evidence](../docs/research/evidence/cmp40hx-linux-dp-20270101/).

## After enabling DEVID swap

The optional swap changes the PCI Device ID (36 SM: `1f07`, RTX 2070; 34 SM: `1f06`, RTX 2060 SUPER). The driver installed for CMP 40HX (`1f0b`) does not attach to the new ID, and the card shows up as "3D Video Controller".

1. Enable the swap in `40HXInstaller.exe`. Shut down completely, then power on and select **40HX Unlock**.
2. Remove the NVIDIA driver with DDU.
3. Install the official, unmodified NVIDIA driver. With the DEVID swap enabled, the card identifies itself as an RTX 2070 (`1f07`) or RTX 2060 SUPER (`1f06`), so the standard NVIDIA driver can recognize it. RainCandy/dartraiden-modified drivers, previously used for CMP 40HX (`1f0b`), are no longer required.
4. Shut down completely, boot through **40HX Unlock** and run `40HXCheck.exe`.
   Once the new driver starts, you can [set up ASUS video outputs](#experimental-asus-display-output).
   If a driver override enables GSP, use **Disable GSP (off by default)** to restore CPU-RM.

## Windows PCIe Gen3 settings

The FULL EFI always runs Fuse before Windows starts. It ignores old
`GEN3.CFG` files and the boot options `nogen3`, `--no-gen3` and
`--experimental-gen3`. Use the original Windows boot entry to skip the EFI.

The [`LPWR_PCIE` table in the ASUS RTX 2070 VBIOS](../docs/research/CMP40_DISPLAY_OUTPUT_PROBE.md#retail-asus-rtx-2070-evo-v2-software-vbios-override)
defines the target speed for each GPU power state. The NVIDIA driver reads
this mapping from the VBIOS. PCIe ASPM controls link power saving separately.
Turning ASPM on or off leaves the speed mapping unchanged.

`P8 (Gen1) <-> P5 (Gen2) <-> P3/P0 (Gen3)`

Gen1 at idle is normal. Check **Bus Interface** during the GPU-Z Render Test
to see the negotiated speed under load. This profile needs no logon task or
manual speed request.

Full installation, **Install selected** (except a log setting change alone)
and the display installation commands
remove the old `40HX PCIe Gen3 Bring-up` task, including its Gen2-only variant.
They delete only the old `RMPcieLinkSpeed=0x5` DWORD. To run just this cleanup,
click **Clean up old PCIe settings** or run `40HXInstaller.exe -gen3-disable`
as Administrator. Cleanup preserves custom values, EFI policies, display
settings and saved PCIe pauses.

For diagnostics, the CLI still accepts one-time `-gen2-only` and `-gen3`
requests. Neither lowers a faster active link or changes the registry speed
setting.

## Command Line

Use one action per invocation. Unknown switches, missing arguments and
multiple actions return exit code 2 before elevation. `-lang ru` alone opens
the GUI. With no other action, `-y` or `-efi <path>` starts a full install
that preserves the existing ReBAR, audio and logging settings. Run from an elevated shell when scripting so the exit code
comes from the installer process that performs the work. The GUI executable
writes command output to `%TEMP%\40HX_installer.log`. For a separate log,
run `.\40HXInstaller.exe -gen3-status -log .\pcie-status.txt` and open
`pcie-status.txt`. The default log is replaced on each invocation.

```text
40HXInstaller.exe                 # open the management GUI
40HXInstaller.exe -y              # full installation and legacy cleanup
40HXInstaller.exe -gen2-only      # one request up to Gen2
40HXInstaller.exe -gen3 -gen3-delay-ms 1000  # manual Gen2 settling delay
40HXInstaller.exe -pcie-resume <dddd:bb:ss.0> # clear a pause after recovery
40HXInstaller.exe -gen3           # ask the driver for Gen3 now
40HXInstaller.exe -gen3-status    # print link speed, width and BAR1 size (read-only)
40HXInstaller.exe -gen3-disable   # remove the legacy task and RMPcieLinkSpeed=0x5
40HXInstaller.exe -display-enable <222744.rom>          # RTX 2070 VBIOS, preserve GSP (legacy stock ROM/V19 disables GSP)
40HXInstaller.exe -display-enable-gsp <222744.rom>      # RTX 2070 VBIOS, GSP fallback for CPU-RM errors
40HXInstaller.exe -display-enable-nogsp <222744.rom>    # RTX 2070 VBIOS, GSP off
40HXInstaller.exe -display-enable-swap <rom|v19>        # swapped ID (RTX 2070 VBIOS or legacy V19)
40HXInstaller.exe -display-enable-swap-gsp <rom|v19>    # legacy V19 on swapped ID, GSP on
40HXInstaller.exe -display-enable-dpplus <rom|v19>      # legacy V19 J1 DP++, 1F0B/1F06/1F07, GSP off
40HXInstaller.exe -display-enable-dpplus-gsp <rom|v19>  # legacy V19 J1 DP++, 1F06/1F07, GSP on
40HXInstaller.exe -display-status                       # check EFI, driver and VBIOS override without a monitor
40HXInstaller.exe -display-disable                      # restore saved display settings
40HXInstaller.exe -devid-swap     # enable automatic PCI Device ID swap
40HXInstaller.exe -nodevid-swap   # disable the swap
40HXInstaller.exe -rebar          # opt in to experimental ReBAR
40HXInstaller.exe -norebar        # clear the ReBAR opt-in
40HXInstaller.exe -status         # print unlock, PCIe and CUDA compute status
40HXInstaller.exe -uninstall      # uninstall the components
40HXInstaller.exe -efi <path>     # deploy your own signed EFI (see Secure Boot)
```

`-gen3` reaches the driver through `\\.\NvAdminDevice` and falls back to
`D3DKMTEscape`. It requests `NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED` (`0x20801805`)
for Gen2, waits 200 ms and verifies negotiated speed and link width before
requesting Gen3. A link already at Gen2 skips the first step. At Gen3 or
higher the installer skips both requests, even if the RM `gpu` field says
Gen1. For a manual timing test, `-gen3 -gen3-delay-ms 1000` changes the wait
after a Gen2 request. The range is 200 to 60,000 ms.

If `SET_PCIE_SPEED` returns `0x56` (`NV_ERR_NOT_SUPPORTED`), save the
`40HXInstaller.exe -gen3-status` output and the last PCIe request result from
`40HXCheck.exe`. The `genInfo` fields show the capability, current generation
and GPU generation reported by RM. A Gen3 capability alone does not guarantee
that the driver will accept a speed change. When RM reports
`speedChangesDisabled=true`, the installer stops after the first `0x56`.
Otherwise it allows up to 15 retries at one-second intervals during startup.
For a stable system with a modified driver, compare the results with a stock driver on the same
slot after a cold boot. Keep the EFI and adapter unchanged.

The `HKLM\SOFTWARE\40HXUnlock` policy values from earlier releases
(`DriverStrategy`, `Gen2AutoHard` and the other Gen2 settings) no longer do
anything. The uninstaller removes that key.

## Verify the Unlock

After signing in, run `40HXCheck.exe` as Administrator. **Overview** shows
the selected GPU. The summary describes all detected cards. **Refresh**
repeats the compute and link checks. **Full report** includes per-card
measurements, driver errors and recovery advice. **Copy report** and
**Export report** copy or save that text on request. Review it before
sharing it.

**Desktop** shows the first active Windows desktop on the selected GPU.
The checker matches the CUDA adapter LUID to an active Windows display
path. If that fails, it asks NVAPI which physical GPU owns each active
display. The full report includes the source of the mode. On a single
ASUS card the checker also verifies the display profile against the
registry backup and software image. Test audio playback separately.

**RT cores** shows the count reported by
[`NvAPI_GPU_GetGPUInfo`](https://github.com/NVIDIA/nvapi/blob/51e5aae4bc40c3ccd3fb7d4dfd94256e7bfc496e/nvapi.h#L4468-L4508),
including zero. This works with EFI logging disabled. If NVAPI returns
an error or a count above the TU106 limit, the report includes the reason.
With one card, a complete FULL log from the current boot can still confirm
that EFI enabled TTU. The checker never derives a core count from that flag
or the number of active SMs. Test ray tracing with a
[separate workload](../docs/rt-cores.md#verifying).

Check the following results after a cold boot.

- INT8 `dp4a` and Tensor Core FP16 WMMA exceed their thresholds.
- The negotiated speed and width under load match the slot.
- GSP and BAR1 match the expected settings.
- The full report identifies the EFI signature state and the signer when available.

The checker uses the installed NVIDIA driver. It runs two small PTX 6.5 (`sm_75`) kernels
through the system `nvcuda.dll`. The INT8 `dp4a` test passes at `5.0 TOPS` or
more (stock is about 1, unlocked cards measured about 25 to 34). The Tensor Core
FP16 WMMA test passes at `10.0 TFLOPS` or more (stock is about 1.1, unlocked
cards about 41 to 72). The checker first warms the GPU from P8 to P0, and both
tests together take about 0.45 s. PCIe speed, width and BAR1 size come from the
NVIDIA RM through `NV2080_CTRL_CMD_BUS_GET_INFO_V2` and
`NV2080_CTRL_CMD_BUS_GET_PCI_BAR_INFO`. For the pre-OS state, look for `ttu=1` and `ss_or=0`
in `FUSE_SHADOWS` and a successful `CMPUNLOCKER-FUSE: RESULT`. The native
FECS selector values alone cannot establish Windows throughput.

### PCIe benchmark

The checker samples the link before the CUDA probes and again during GPU
work. The first sample may already reflect other activity. The reported
speed and width come from the same sample at the highest observed
generation under load. If that read fails, the summary uses the initial
link and **Under load** stays unavailable.

Click **Run benchmarks** or start `40HXCheck.exe -benchmark` to include
pinned-memory transfers on each detected card. Close other GPU workloads
for comparable results. The test uses 64 MiB of pinned host memory and
32 MiB of GPU memory per card, one card at a time. It never requests a
link speed change.

After one warm-up, each direction runs three timed batches of eight 32 MiB
copies. The checker reports median throughput in decimal GB/s. It compares
the final 32 MiB buffer after every round trip, including the warm-up,
for 128 MiB checked in total. A mismatch or CUDA error invalidates both
rates. A 60-second timeout on the GPU worker lets the checker report a
stalled driver.

### JSON and logs

`40HXCheck.exe -json -benchmark` runs the same test without opening the
dashboard. Each `gpus[].pcie` record can include `before_load` and
`under_load` with `gen` and `width`. The optional `benchmark` object
contains `h2d_gb_per_s`, `d2h_gb_per_s` and `verified_bytes` on success
or `error` on failure. A requested benchmark that cannot complete on all
cards returns exit code 2. Run from an elevated shell to capture stdout.

`40HXCheck.exe -json` prints schema `40hxcheck/v2`. `verdict.status` is
`unlock_ok` when compute is unlocked and the link reached Gen3, and
`compute_only` when compute is unlocked but the link is below Gen3. The other
values are `not_unlocked`, `driver_not_ready`, `legacy_boot_no_efi`,
`secure_boot_blocks_unsigned_efi` and `inconclusive`. Each GPU can report `rt_cores`, `nvapi_error`, `desktop` and
`desktop_source`. A missing `rt_cores` field means the count is unknown.
The per-GPU field `pcie.rm_cap_gen` gives the RM capability when available. The top-level
`pcie.logon_target_gen` appears only if an active legacy task is recognized.
The `notes` array includes cleanup advice and saved PCIe pauses, including
slots missing from the RM query. Like
`-gen3-status`, it can also suggest a display check when the last Gen3
attempt returned `0x56` at the same PCI address.

The checker saves its report and any available EFI log in
`%LOCALAPPDATA%\40HXUnlock\logs\`. With `NOLOG.CFG` active, the checker
skips export and explains why in `diagnose.txt`. A one-boot `--no-log`
option leaves no policy record in Windows, so the newest file may be from
an earlier boot. With logging enabled and the unlock EFI present, the checker copies the
highest numbered record with a matching header from `EFI/40HX/LOGS/` on the
mounted ESP, including an interrupted run. If it finds no managed record, it
looks for the C EFI's `40hx_log.txt` in the ESP root. When reporting a failure,
include `diagnose.txt` and the EFI log named in that report.

With the RTX 2070 VBIOS, an idle GPU in P8 can report Gen1 even when ASPM
is off. Compare the maximum link speed with the speed under sustained load.

If the link stays below Gen3, run `40HXInstaller.exe -gen3-status`.
If a pause or a driver failure appears, follow the [recovery steps](#driver-reset-missing-gpu-or-interrupted-request)
first. The suggestions below assume a stable card configured for Gen3.

- If both `max` and `cap` are below Gen3, shut down completely. Power on,
  select **40HX Unlock** and check again under load. A full
  shutdown helped in [issue #45](https://github.com/Cyridd/cmpunlocker/issues/45).
  Repeating `-gen3` cannot add a capability missing from RM.
- If the limit persists, check the newest numbered EFI log. Include `FUSE_SHADOWS`, `gpu_tls` and
  `port_tls` from the Fuse result, plus the `-gen3-status` output in a report.
  After a DEVID swap, check that the new ID matches the driver. Earlier EFI
  builds could miss the upstream port after a swap
  ([issue #47](https://github.com/Cyridd/cmpunlocker/issues/47#issuecomment-8064417144)).
- Without the ASUS RTX 2070 VBIOS, a manual speed request can help if RM
  advertises Gen3 but the link stays slower under load. If RM has not
  previously refused the request, run `40HXInstaller.exe -gen3` as Administrator.
  The `-gen3-status` command only reads the current link and saved result.

### Driver reset, missing GPU or interrupted request

Stop retries after a crash or a lost adapter. The installer records a
pending request before calling RM. An interrupted request, a transport
failure, an unreadable link after the request or any of these
[NVIDIA statuses](https://github.com/NVIDIA/open-gpu-kernel-modules/blob/620.70.06/src/common/sdk/nvidia/inc/nvstatuscodes.h)
pauses further installer requests for that PCI address.

| Status | Meaning |
| --- | --- |
| `0x0f` | RM reported the GPU lost from the bus |
| `0x10` | GPU in full-chip reset |
| `0x40` | Invalid state. This code alone cannot establish a lost GPU or the cause of a crash. |

1. Boot via Windows Boot Manager using a second GPU if needed. Run
   `40HXInstaller.exe -gen3-disable` as Administrator. Save `-gen3-status`,
   `%ProgramData%\40HXUnlock\gen3_status.txt`, the EFI log and matching
   `nvlddmkm` and WHEA events. The original pause record survives cleanup
   in `HKLM\SOFTWARE\CMP40HX\PCIePaused`.
2. Shut down and remove power from the GPU, including any external PSU.
   Check that the card and driver are stable before enabling requests.
   A pause follows the slot address. Moving the card can change that address.
3. If the card has recovered, copy the exact `-pcie-resume` command printed
   by `-gen3-status`. It clears only that slot's pause. It sends no speed
   request. Use `-gen2-only` for a one-time request up to Gen2 if needed.

[Issue #46](https://github.com/Cyridd/cmpunlocker/issues/46) describes a
driver failure after Gen2 succeeded. The cause remains open. A longer delay
is a diagnostic option only. Avoid another Gen3 request on an unstable card.

### Gen3 request returns `0x56` while the 40HX drives a monitor

Check **Bus Interface** during the GPU-Z Render Test first. If the link
reaches Gen3 under load, leave it alone. In the
[correction to #50](https://github.com/Cyridd/cmpunlocker/issues/50#issuecomment-8084055720),
GPU-Z reported Gen3 x16 under load while NVML still reported Gen1.
RM refused the manual request in P3/P0 and accepted it in P8 on that system.
This does not establish a general P8 or monitor sleep requirement.

If the link stays below Gen3, the driver is stable, `cap=Gen3` and
`speedChangesDisabled=false`, try moving the monitor to another GPU.
Stop workloads and try `-gen3` at idle. The installer leaves the display on.

### OcuLink and external power

[Issue #52](https://github.com/Cyridd/cmpunlocker/issues/52) describes
Code 43 and a `0x113` crash on one driver and `0x56` on another. Resolve
driver startup failures first. Remove any legacy task with `-gen3-disable`
and compare with the original Windows boot entry. Shut down the host and turn off the
external GPU supply before changing cables. Record the dock, cable, slot
width, power sequence, active device ID, driver version and EFI log for
each test. A driver refusal alone cannot identify a faulty cable.

The issue reports and NVIDIA status definitions above were reviewed on 2026-12-27.

## Optional: power and voltage tuning

With **ASUS video outputs (RTX 2070 VBIOS)**, MSI Afterburner provides
**Temperature Limit**, voltage readout and adjustment, and the **Curve Editor**
for the voltage/frequency curve. `cmp-voltage` is optional for this setup.

[cmp-voltage](https://github.com/Cyridd/cmp-voltage) is a separate tool for the
power limit, clock offsets and V/F lock of the CMP 40HX. It works through the
installed NVIDIA driver and does not depend on the EFI unlock.

## Recovery

If the unlock hangs, choose the original **Windows Boot Manager** from the
firmware boot menu. Follow the [EFI recovery guide](release-files/EFI_RECOVERY.md)
before changing the EFI System Partition. Save the original fallback backup
and the EFI logs first. A USB drive made with `make_usb_efi.bat` runs the
unlock EFI. Use separate Windows recovery media for repairs.

## Returning to a boot manager (grub / Limine / rEFInd)

The normal EFI build chainloads Windows directly so firmware does not perform a
second POST and clear the volatile unlock. If you boot through your own EFI boot
manager instead (grub, Limine, rEFInd, …), add the `--return-to-bootloader` load
option to the entry that launches `40HXUNLK.EFI`. The application then applies
the unlock (and ReBAR relocation only if explicitly requested) and returns `EFI_SUCCESS` to the parent boot
manager instead of chainloading Windows itself, so your menu resumes normally.

```
# example Limine entry (limine.conf)
/40HX Unlock
    protocol: efi
    path: boot():/EFI/40HX/40HXUNLK.EFI
    cmdline: --return-to-bootloader
```

`--return-to-grub` and `--return-to-limine` are accepted as aliases. This
replaces the old experimental `NO_AUTO_CHAINLOAD` build — no separate EFI binary
is needed; the single shipped `40HXUNLK.EFI` honours the load option at runtime.
Note the unlock is still volatile: if the boot manager triggers a warm reset
after the application returns, the unlock state is lost.

## Source Layout

| Path | Purpose |
| --- | --- |
| `tools/inst40hx` | Installer GUI and command-line entry point |
| `tools/check40x` | Status and diagnostic utility |
| `tools/uninstall40x` | Component-level uninstaller |
| `tools/40hxcore` | Shared Windows operations: NVIDIA RM calls, CUDA PTX probes, task and ESP handling |
| `efi-rust` | Current Rust EFI and its tests |
| `tools/unlock40x` | Old C EFI, its build script and shared firmware inputs |
| `tools/unlock40x/sign_efi.sh` | Signs the built EFI with your own Secure Boot key |
| `tools/winres_gen` | Generates Windows version resources for the Go tools |
| `tools/build_release.bat` | Packages `release-fork/` with a SHA-256 manifest |
| `tools/verify_source.ps1` | Checks source inputs in a checkout or file hashes in an extracted package |
| `release-files` | Documents and helpers packaged with the binaries |

## Build the Go Tools

Use Go 1.26.5 or newer. On Windows:

```bat
cd tools\inst40hx
go build -trimpath -ldflags="-H=windowsgui -s -w" -o 40HXInstaller.exe .
cd ..\uninstall40x
go build -trimpath -ldflags="-H=windowsgui -s -w" -o 40HXUninstaller.exe .
cd ..\check40x
go build -trimpath -ldflags="-H=windowsgui -s -w" -o 40HXCheck.exe .
```

The same tools cross-compile from Linux, which is useful for a quick check that
the tree is complete:

```bash
cd tools/inst40hx
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-H=windowsgui -s -w" -o 40HXInstaller.exe .
cd ../uninstall40x
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-H=windowsgui -s -w" -o 40HXUninstaller.exe .
cd ../check40x
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-H=windowsgui -s -w" -o 40HXCheck.exe .
```

`tools/inst40hx` embeds `embed/40HXUNLK.EFI` with `//go:embed`, so that file
must be present for the installer to build.

Run `tools/build_release.bat` on Windows to create a package with a SHA-256
manifest in `release-fork/`. Move any previous package out of that directory
first so old files cannot enter the new manifest. The script checks the
embedded Rust FULL image before building. From the extracted package, run `.\verify_source.ps1` in
PowerShell to check each file listed in `SHA256SUMS.txt`.

### Publishing a Windows release

The [Release workflow](../.github/workflows/release.yml) runs when a `v*` tag
is pushed. It runs the CI workflow on the tagged commit, including the Go check
of the complete embedded image and the comparison with a fresh Rust FULL
build. Packaging and draft creation require that workflow to pass.

For v3.3.0 the Go tools report `v3.3.0`, Windows file properties show
`3.3.0.0` and the Rust EFI workspace uses `3.3.0`. Run
`python3 windows/tools/check_versions.py --tag v3.3.0` from the repository
root with Python 3.11 or newer. CI checks the workspace, lockfile, Go version,
Windows resources and USB helper. Release packaging also checks the tag.
The installer uses a Go table generated from the Python V19 edits. After
changing the edits, run `python3 windows/display/generate_v19.py` and
`python3 -m unittest discover -s windows/display -v`. The tests check the
table against the generator without a ROM.

Regenerate all four Windows resource objects from the repository root.

```sh
for module in inst40hx check40x uninstall40x winres_gen; do
  go -C windows/tools/winres_gen run . -tool "$module" "../$module/rsrc_windows_amd64.syso"
done
```

After CI passes, the workflow attaches `CMP40HX-Windows-v3.3.0.zip` and its
archive checksum in `SHA256SUMS.txt` to the release draft. Review the notes
and assets before publishing the release on GitHub.

## EFI Build

The [Rust EFI guide](efi-rust/README.md) covers the current builds and tests.
The installer embeds FULL. ZERO is a separate diagnostic control. The
[FULL/ZERO hardware results](efi-rust/tests/evidence/stage3e/README.md)
include a Windows compute test after handoff.

### Old C implementation

`tools/unlock40x/build_v70.sh` builds the old `unlock40x_v70.efi` using gcc,
binutils, gnu-efi and the firmware blobs in that directory. Rust CI still
compiles individual C functions for comparison with the Rust implementation.
The following options apply to the C build.

The normal build chainloads Windows after the unlock; add the
`--return-to-bootloader` load option instead to hand control back to a parent
EFI boot manager (see *Returning to a boot manager* above) — no separate build
is required. The optional VBIOS capture is disabled in the normal build; enable
it with `VBIOS_DUMP=1`. The host-side `FEAT_OVR` write probe is diagnostic only
and is disabled by default; enable it explicitly with `DIRECT_WRITE_PROBE=1`
when testing a board that is known to tolerate those MMIO transactions.
The Falcon preload probe is also disabled by default; use `PRELOAD_PROBE=1`
only for a dedicated diagnostic run.
Linux/gnu-efi builds use a SysV-ABI internal logger; EFI service callbacks
remain Microsoft-ABI. This avoids corrupted `%s` diagnostics in the EFI log.

The default build is **FULL compute unlock**, with the tested 960 KiB Booter heap
and exact 8 GiB layout checks. It preserves the published firmware/payload
and lets the native Booter complete without the old post-Booter cleanup.
The build verifies the payload hash and compiles the actual metadata builder
on the host to check all 256 metadata bytes. Python 3 is required in addition
to the C toolchain. Rebuild with `CPU_RM_CONTROL=zero` to produce a diagnostic
ZERO control; that image deliberately keeps compute locked and is not the
installer payload. See [the report](../docs/research/CPU_RM_SMALL_WPR.md).

The production path is CMP 40HX/TU106. Legacy GA102 helpers remain in the
source only as historical research code and are not a claim of support for
another CMP model. The old C EFI has no PCIe Gen3 unlock (it lives in the Rust
FULL image) and therefore no RT-core unlock.

The EFI also contains the optional experimental ReBAR allocator described
above. It is disabled by default and is not required for Compute.

## Scope and Safety

- This tree is for CMP 40HX hardware and the tested TU106 firmware path.
- The override is volatile. After a driver reset, check throughput and
  link speed again. A power cycle requires a fresh EFI boot.
- The installer and checker load no third-party kernel driver. Earlier releases
  bundled WinRing0 and ThrottleStop for the Gen2 helper. Upgrades and
  uninstallation leave those shared services and files alone. This project does not disable
  Secure Boot, HVCI, Defender, anti-cheat, or the vulnerable-driver blocklist.
- The Fuse stage updates volatile shadow registers before the NVIDIA
  driver loads. It is volatile: no fuse write is ever issued and no fuse is
  programmed.
- Do not use the installer on another GPU family without a separate port and
  hardware validation.

Use the code for hardware research and comply with local law, vendor terms,
and the licensing terms described in the
[licensing notes](../docs/licensing.md).
