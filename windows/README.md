# CMP 40HX Windows / UEFI Unlock

UEFI and Windows tools for NVIDIA CMP 40HX (TU106, PCI ID `10de:1f0b`). This is
the Windows half of [`cmpunlocker`](../README.md); the Linux kernel-module
patches live at the repository root.

The project restores the compute/Tensor path and raises the PCIe link to Gen3
x16 when the platform and driver allow it.

This is a volatile boot-time unlock. It does not flash the VBIOS and must be
applied again after a full GPU reset or power cycle.

## Results

| Area | Observed result |
| --- | --- |
| Compute | `SS0=0x88888888`, `SS1=0x00000008`; Tensor Core FP16 from about 1.1 to about 72 TFLOPS (clpeak WMMA) and INT8 `dp4a` from about 1 to about 34 TOPS on the reference card; see [`docs/results.md`](../docs/results.md) |
| PCIe | Gen3 x16 (`8.0 GT/s`) after the EFI unlock and the driver's RM speed request; tested on NVIDIA `621.01` |
| ReBAR | BAR1 enlarged from 64 MiB to 8 GiB; confirmed on hardware in GPU-Z and `40HXCheck.exe` with the ESP-policy build |
| NVIDIA driver | FULL compute unlock tested with GSP on and off. The GSP-on test used the Rust EFI |

The RT cores are enabled by the same EFI step as Gen3 (see
[RT-core unlock](../docs/rt-cores.md)). This tree targets CMP 40HX only.

## ReBAR / 8 GiB BAR1

The default EFI path keeps the firmware-assigned BARs and bridge windows.
Compute unlock does not require ReBAR relocation.

The **Experimental ReBAR relocation (8 GB BAR1)** checkbox is unchecked by
default; full installation also leaves it disabled. To opt in after testing
your platform, deploy the current Compute EFI and select Experimental ReBAR
together. Later, `40HXInstaller.exe -rebar` can enable it as Administrator.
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

The experimental allocator resizes BAR1 to 8 GiB and relocates BAR1, BAR3 and
the immediate upstream bridge's prefetchable window. On systems with multiple
PCI roots or a parent bridge outside bus 0, the EFI requires a matching
UEFI root bus range and a 64-bit MMIO range that contains the original
bridge window. Both BARs must fit in that range. If the firmware reports
only a small allocation, the EFI can return `NoWindow` even with Above 4G
Decoding enabled. See [ReBAR placement and logs](efi-rust/tests/REBAR_HARDWARE.md#refusal-rollback-and-logs)
for the single-root fallback and diagnostic fields.

The EFI checks the memory map, some other bridge windows, BAR readback
and VRAM responses. These checks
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
- [`display/`](display/) - VBIOS preparation, Windows display diagnostics and the MIT notice from cat3399's project.
- [`release-files/`](release-files/) - documents and helpers that ship alongside
  the binaries: `make_usb_efi.bat` (FAT32 recovery USB),
  `EFI应急修复指南.md` (recovery guide), `README.md` (release readme).
  No benchmark is bundled; for an independent compute
  check use a third-party tool such as
  [clpeak](https://github.com/krrishnarraj/clpeak) (CUDA backend) or
  [OpenCL-Benchmark](https://github.com/ProjectPhysX/OpenCL-Benchmark).

The installer embeds only Rust FULL from [`efi-rust/`](efi-rust/README.md), with
the Gen3 unlock on by default. It embeds and loads no kernel driver.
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
`RUSTUP_TOOLCHAIN=1.100.1 bash build_installer_efi.sh` in `windows/efi-rust/`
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
up automatically, including when the GUI is used. The installer prints which
image it deployed, its SHA-256, and its signature state; a signed image's hash
intentionally differs from the one in `SHA256SUMS.txt`, because the signature is
part of the file. Keep signed copies local — `.gitignore` excludes
`*.signed.efi` for that reason.

Note that the installer also writes the same image to the standard fallback path
`\EFI\Boot\bootx64.efi` (backing up the original as `bootx64.efi.40hx.bak`), so
an unsigned image breaks that path under Secure Boot as well. The uninstaller
restores the backup.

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
the configured GSP policy and does the following:

- deploys `40HXUNLK.EFI` and registers the firmware boot entry, with the
  volatile Gen3 unlock on by default;
- writes `\EFI\40HX\GEN3.CFG` to enable Gen3 and sets
  `RMPcieLinkSpeed = 0x5` (DWORD) on the CMP 40HX display class key, so
  `nvlddmkm` keeps its Gen3 link capability at driver load;
- registers the `40HX PCIe Gen3 Bring-up` SYSTEM logon task, which runs
  `40HXInstaller.exe -gen3 -silent` 15 seconds after logon;
- removes the old Gen2 tasks (`40HXGen2`, `40HX PCIe Gen2 Bring-up`,
  `40HXGen2Retry`), the obsolete `40HXGspEnsure` task, the old Run key, and any
  ThrottleStop or WinRing0 services and files left by an earlier release;
- disables Windows Fast Startup and PCIe ASPM.

Earlier installer builds were tested with an explicit GSP-OFF upgrade. With
`EnableGpuFirmware=1` set first, **Disable GSP** changed it to `0`, and the old
Gen2 login task left it at `0`.

When upgrading, install the new EFI and the new installer together. The GUI
recognizes an outdated ESP image and preselects Compute EFI. The **Disable GSP**
checkbox writes `EnableGpuFirmware=0` on the CMP40HX adapter. A stale EFI
blocks that change. The optional display profile also disables GSP and saves
the previous value for rollback. Ordinary uninstall preserves the GSP choice. If
you use Secure Boot, sign the new EFI and select it with `-efi` or the signed
sidecar described above.

In checker JSON, `gpu.gsp` describes the registry policy. Values are
`enabled`, `disabled`, `default` (no override), and `unknown` (unreadable or
unrecognized). To check the running firmware, use `nvidia-smi -q`.

After installation, reboot. The EFI screen should appear briefly before
Windows starts. About 15 seconds after login, the Gen3 task asks the NVIDIA
driver to move the link to Gen3. It loads no helper driver.

The installer UI and log support three languages:

```text
40HXInstaller.exe -lang en   # English (default)
40HXInstaller.exe -lang ru   # Russian
40HXInstaller.exe -lang zh   # Chinese
```

`CMP40HX_LANG=en|ru|zh` can be used instead of the command-line option. The
selection applies to the GUI and translated legacy log messages.

## Experimental ASUS display output

The optional profile targets one ASUS CG161P REV. 2.00 with original ID
`10de:1f0b`, `SUBSYS_88041043` and a populated J5 (DVI-D with a passive HDMI
adapter) or J1 (DisplayPort). Check the board and connector first. The PCI ID
cannot identify missing components or a damaged port. Black screens, a failed
driver start and firmware hangs are possible. Keep another GPU or remote
access and a working recovery boot entry available.

1. Install the current Compute EFI with Gen3 enabled and disable Fast Startup.
   Start with the stock PCI ID if possible. To test a swapped ID, first
   [complete the swap and driver installation](#after-enabling-devid-swap).
   The reference board displayed a picture with `1F0B`. The installer's
   [headless checks](../docs/research/CMP40_DISPLAY_OUTPUT_PROBE.md#headless-boot-with-devid-swap)
   passed with `1F07` (36 SMs). A picture remains unverified with either
   swapped ID.
2. Export the card's original VBIOS. Keep the original and the generated file
   outside the release directory. Use 64-bit Python 3.9 or newer. The helper
   accepts the reference 327,168-byte image or a 1,047,040-byte dump with
   two identical copies. It refuses unknown hashes and existing output files.
   **Never flash the generated image.**
3. From the extracted ZIP, run the following in an elevated PowerShell window.
   Set `$stock` and `$v19` to the source and new output filenames first.

```powershell
python .\display\patch_vbios.py --input $stock --output $v19
```

After the generator succeeds, open **40HXInstaller**. Select **Experimental
ASUS video outputs**, click **Install selected** and choose the generated
`.bin` file. Leave the DEVID checkbox clear even if a swap is already active.
The installer detects the current ID and checks that the NVIDIA driver has
started. Changing IDs and enabling display require separate installation
passes because Windows assigns a different driver instance to the new ID.

For command-line setup, choose one command based on the current ID.

| Active device | Elevated PowerShell command |
| --- | --- |
| Stock `1F0B` | `.\40HXInstaller.exe -display-enable $v19` |
| Swapped `1F06` (34 SM) or `1F07` (36 SM) | `.\40HXInstaller.exe -display-enable-swap $v19` |

The swapped profile requires an enabled `DEVID.CFG` and a 3D controller
(`CC_0302`). The same V19 file serves all three IDs. Leave its headers intact.
Wait for the installer result. Both deployed EFI copies must match the
selected image. With a custom signed image, use the same `-efi` argument or
sidecar used at installation. The installer accepts V19 only. It saves the
previous driver settings, writes the software `vbios` value and applies the
reference RM settings, including GSP off and HDCP offload changes. Protected
playback may be unavailable. It writes `DISPLAY.CFG` last. Full installation
and the Gen3 logon task never opt in to display output.

### Check the setup without a monitor

Cold-boot through **40HX Unlock**. Keep the desktop on a second GPU. Click
**Check display setup** or run `.\40HXInstaller.exe -display-status` as
Administrator. The check reads the PCI ID, driver status, EFI policies,
registry settings, V19 hash and the latest EFI log. It accepts a complete
FULL log only if the checksum, display initialization record, device ID,
SM count and Windows handoff agree. A missing EDID is expected with no cable.

If the check reports a clock mismatch, look for `UTC_RTC`, `log-boot` and
`DISPLAY.CFG-boot` in the installer log. The installer reads the Windows
`RealTimeIsUniversal` setting to interpret the firmware timestamp. It leaves
the Windows timestamp on `DISPLAY.CFG` unchanged. A stale log can explain
what happened during an earlier boot. It cannot pass the current boot check.

If PDISP initialized but J5 remains unconfirmed, check `GEN3_DISPLAY_J5_IO`
in the EFI log. Older builds only recorded `ready=false`. To update the EFI
with V19 already enabled, select **Compute + Gen3 EFI + firmware boot entry**
and keep **Experimental ReBAR relocation** checked if ReBAR is in use.
Leave the other boxes clear. Click **Install selected**, then cold-boot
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
adapter. Start at 1080p60 with one monitor. Run
`python .\display\verify_display_state.py` and check the active path, EDID,
signal timing and scanline samples for the monitor attached to the CMP.
The script also lists other GPUs. Confirm the picture on the actual monitor
and check link stability. See the [board results and limits](../docs/research/CMP40_DISPLAY_OUTPUT_PROBE.md).

### Roll back the display profile

Click **Restore display settings** or run `.\40HXInstaller.exe -display-disable`
as Administrator before disabling Gen3, switching the device ID or replacing
the driver. Cold-boot again. The
command clears the ESP opt-in and restores the saved values, including an
absent GSP setting. Removing the EFI component also attempts this cleanup.
If a setting changed independently, the installer keeps the backup and
reports the conflict. Resolve it before retrying rollback.

If EFI hangs, boot the original Windows entry or a recovery USB and rename
`\EFI\40HX\DISPLAY.CFG` on the ESP. Remove any `--experimental-display`
load option. Use the backup GPU and Windows Safe Mode if needed to run
`-display-disable`. Skipping the EFI stage alone leaves the registry override
in place.

## After enabling DEVID swap

The optional swap changes the PCI Device ID (36 SM: `1f07`, RTX 2070; 34 SM: `1f06`, RTX 2060 SUPER). The driver installed for CMP 40HX (`1f0b`) does not attach to the new ID, and the card shows up as "3D Video Controller".

1. Enable the swap in `40HXInstaller.exe` and cold-reboot through `40HX Unlock`.
2. Remove the NVIDIA driver with DDU.
3. Install the official, unmodified NVIDIA driver. With the DEVID swap enabled, the card identifies itself as an RTX 2070 (`1f07`) or RTX 2060 SUPER (`1f06`), so the standard NVIDIA driver can recognize it. RainCandy/dartraiden-modified drivers, previously used for CMP 40HX (`1f0b`), are no longer required.
4. Run `40HXInstaller.exe` as Administrator and press **Activate PCIe Gen3 now**. This adds `RMPcieLinkSpeed=0x5` for the new device; an error on this first attempt is expected.
5. Reboot. The logon task then switches the link to Gen3. Check with `40HXCheck.exe` or GPU-Z.

If you skip step 4, the logon task adds the value itself and one more reboot is needed. If you had selected **Disable GSP**, apply it again after the driver install.

## Turning PCIe Gen3 off

**This also turns off the RT cores**, which are enabled by the same step.

The EFI skips the Gen3 step when `\EFI\40HX\GEN3.CFG` on its own volume
contains `CMP40HX_GEN3_V1=0` followed by a newline, or when the load options
contain `nogen3` or `--no-gen3`. `--experimental-gen3` forces the unlock on when
`GEN3.CFG` holds `0`, unless `nogen3` or `--no-gen3` is also present. The ZERO
image and the Gen2 experiment images ignore all of these options.

`40HXInstaller.exe -gen3-disable` writes the `0` file, removes the
`RMPcieLinkSpeed = 0x5` value the installer set, and deletes the logon task.
`-gen3-enable` reverses all three.

## Command Line

```text
40HXInstaller.exe                 # open the management GUI
40HXInstaller.exe -y              # unattended installation (EFI, Gen3 setting, logon task)
40HXInstaller.exe -gen3           # ask the driver for Gen3 now
40HXInstaller.exe -gen3-status    # print link speed, width and BAR1 size (read-only)
40HXInstaller.exe -gen3-enable    # write GEN3.CFG, set RMPcieLinkSpeed, register the task
40HXInstaller.exe -gen3-disable   # undo the three steps above
40HXInstaller.exe -display-enable <v19.bin>       # configure the stock 1F0B display profile
40HXInstaller.exe -display-enable-swap <v19.bin>  # use an existing 1F06 or 1F07 swap
40HXInstaller.exe -display-status                 # check EFI, driver and V19 without a monitor
40HXInstaller.exe -display-disable           # restore saved display settings
40HXInstaller.exe -task           # set RMPcieLinkSpeed and register the Gen3 logon task
40HXInstaller.exe -rebar          # opt in to experimental ReBAR
40HXInstaller.exe -norebar        # clear the ReBAR opt-in
40HXInstaller.exe -status         # print unlock, PCIe and CUDA compute status
40HXInstaller.exe -uninstall      # uninstall the components
40HXInstaller.exe -efi <path>     # deploy your own signed EFI (see Secure Boot)
```

`-gen3` reaches the driver through `\\.\NvAdminDevice` and falls back to
`D3DKMTEscape`. It requests `NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED` (`0x20801805`)
for Gen2 and then Gen3. A link already at Gen2 goes straight to the Gen3
request. The logon task runs the same command with `-silent`.

If `SET_PCIE_SPEED` returns `0x56` (`NV_ERR_NOT_SUPPORTED`), save the
`40HXInstaller.exe -gen3-status` output and the Gen3 task log from
`40HXCheck.exe`. The `genInfo` fields show the capability, current generation
and GPU generation reported by RM. A Gen3 capability alone does not guarantee
that the driver will accept a speed change. When RM reports
`speedChangesDisabled=true`, the installer stops after the first `0x56`.
Otherwise it allows up to 15 retries at one-second intervals during startup.
For a modified driver, compare the results with a stock driver on the same
slot after a cold boot. Keep the EFI and adapter unchanged.

The `HKLM\SOFTWARE\40HXUnlock` policy values from earlier releases
(`DriverStrategy`, `Gen2AutoHard` and the other Gen2 settings) no longer do
anything. The uninstaller removes that key.

## Verify the Unlock

After Windows login, run `40HXCheck.exe` as Administrator. A healthy result
shows:

- INT8 `dp4a` and Tensor Core FP16 WMMA measurements above their thresholds;
- a Gen3 x16 link (`8.0 GT/s`) once the logon task has run;
- GSP and ReBAR status without Code 43;
- an `Unlock EFI:` line reporting whether the image deployed on the ESP is
  signed, and by which certificate. With Secure Boot on and an unsigned image,
  the verdict says so directly rather than reporting a generic "not unlocked".

The checker loads no driver. It runs two small PTX 6.5 (`sm_75`) kernels
through the system `nvcuda.dll`. The INT8 `dp4a` test passes at `5.0 TOPS` or
more (stock is about 1, unlocked cards measured about 25 to 34). The Tensor Core
FP16 WMMA test passes at `10.0 TFLOPS` or more (stock is about 1.1, unlocked
cards about 41 to 72). The checker first warms the GPU from P8 to P0, and both
tests together take about 0.45 s. PCIe speed, width and BAR1 size come from the
NVIDIA RM through `NV2080_CTRL_CMD_BUS_GET_INFO_V2` and
`NV2080_CTRL_CMD_BUS_GET_PCI_BAR_INFO`. The EFI log also records the compute
selectors (`SS0=0x88888888` and `SS1=0x00000008` on success).

`40HXCheck.exe -json` prints schema `40hxcheck/v2`. `verdict.status` is
`unlock_ok` when compute is unlocked and the link reached Gen3, and
`compute_only` when compute is unlocked but the link is below Gen3. The other
values are `not_unlocked`, `driver_not_ready`, `legacy_boot_no_efi`,
`secure_boot_blocks_unsigned_efi` and `inconclusive`.

The checker saves its report and EFI log in
`%LOCALAPPDATA%\40HXUnlock\logs\`. When the unlock EFI is present, the checker copies the
highest numbered record with a matching header from `EFI/40HX/LOGS/` on the
mounted ESP, including an interrupted run. If it finds no managed record, it
looks for the C EFI's `40hx_log.txt` in the ESP root. When reporting a failure,
include `diagnose.txt` and the EFI log named in that report.

An idle GPU can report a lower link speed because of link power management.
The maximum link speed and a measurement under sustained load are more useful
than one idle snapshot.

If the link stays below Gen3, run `40HXInstaller.exe -gen3-status` to see what
the driver reports, then run `40HXInstaller.exe -gen3` again. Include the
`-gen3-status` output and the EFI log in a bug report.

## Optional: power and voltage tuning

[cmp-voltage](https://github.com/Cyridd/cmp-voltage) is a separate tool for the
power limit, clock offsets and V/F lock of the CMP 40HX. It works through the
installed NVIDIA driver and does not depend on the EFI unlock.

## Recovery

If the firmware entry hangs, boot a Windows installer or recovery USB, mount
the EFI System Partition, and remove `EFI\40HX`. Rebuild the Windows boot
entry with the normal Microsoft recovery tools.
[`release-files/EFI应急修复指南.md`](release-files/) contains a step-by-step
recovery procedure, and `release-files/make_usb_efi.bat` prepares a FAT32 USB
for a one-time EFI launch.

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

Use Go 1.26 or newer. On Windows:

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
manifest in `release-fork/`. The script checks the embedded Rust FULL image
before building. From the extracted package, run `.\verify_source.ps1` in
PowerShell to check each file listed in `SHA256SUMS.txt`.

### Publishing a Windows release

The [Release workflow](../.github/workflows/release.yml) runs when a `v*` tag
is pushed. It runs the CI workflow on the tagged commit, including the Go check
of the complete embedded image and the comparison with a fresh Rust FULL
build. Packaging and draft creation require that workflow to pass.

For v3.0.0, the Go tools report `v3.0.0`, Windows file properties show
`3.0.0.0`, and the Rust EFI workspace version is `3.0.0`. The version sources
are `tools/40hxcore/i18n.go`, `tools/winres_gen/main.go`, and
`efi-rust/Cargo.toml`. The Windows CI checks the generated resource objects.
Run the following loop from the repository root to regenerate them.

```sh
for module in inst40hx check40x uninstall40x winres_gen; do
  go -C windows/tools/winres_gen run . -tool "$module" "../$module/rsrc_windows_amd64.syso"
done
```

After CI passes, the workflow attaches `CMP40HX-Windows-v3.0.0.zip` and its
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
- The unlock is not permanent and can be cleared by POST, FLR, driver reset,
  or a power cycle.
- The installer and checker load no third-party kernel driver. Earlier releases
  bundled WinRing0 and ThrottleStop for the Gen2 helper; upgrading or
  uninstalling removes any leftovers of both. This project does not disable
  Secure Boot, HVCI, Defender, anti-cheat, or the vulnerable-driver blocklist.
- The Gen3 unlock overrides protected fuse-shadow registers before the NVIDIA
  driver loads. It is volatile: no fuse write is ever issued and no fuse is
  programmed.
- Do not use the installer on another GPU family without a separate port and
  hardware validation.

Use the code for hardware research and comply with local law, vendor terms,
and the licensing terms described in the
[licensing notes](../docs/licensing.md).
