# Fork notes

The Windows/UEFI tree in `windows/` originates as a fork of
[`PZH1gdmu/CMP40HX-Unlock`](https://github.com/PZH1gdmu/CMP40HX-Unlock). It
keeps the experimentally validated CMP 40HX EFI payload and adds small,
auditable changes around it. The `40HXUnlock_v3.2.0` package available
locally contains newer Windows Go binaries, but their matching source is not
published in the upstream repository. This tree therefore does not claim that
those binaries are reproducible from the v3.0 source.

## Changes in this fork

The current FULL EFI supports GSP OFF using the tested 960 KiB
temporary Booter heap and complete native Booter handoff. It keeps return-to-bootloader options and signed-image deployment.
ReBAR resource relocation now requires an explicit experimental opt-in.
The Rust EFI also passed a [Windows test with GSP enabled](https://github.com/Cyridd/cmpunlocker/blob/main/docs/results.md#gsp-enabled-on-linux-and-windows).
The installer preserves GSP by default. Selecting **Disable GSP** writes
`EnableGpuFirmware=0` after the EFI check. Upgrades remove the old Gen2 login entries and the obsolete GSP-ensure task. See [the report](https://github.com/Cyridd/cmpunlocker/blob/main/docs/research/CPU_RM_SMALL_WPR.md).

An earlier build of the integrated installer and its upgrade path were tested: Disable GSP replaced
an existing `EnableGpuFirmware=1` with `0`, and the old Gen2 task left it at `0`.
The notice asking for manual boot-order setup uses an information icon.

1. GSP registry fallback is hardware-bound. A display name such as `RTX 2060`
   or `RTX 2070` is no longer enough to select a class key; `MatchingDeviceId`
   must also contain `PCI\\VEN_10DE&DEV_1F0B`. This prevents a multi-GPU system
   from changing GSP settings for the wrong NVIDIA adapter.
2. UAC elevation preserves arguments correctly. Paths containing spaces,
   quotes, or trailing backslashes are encoded with the Windows command-line
   rules instead of being concatenated with `strings.Join`.
3. The shipped EFI honours a `--return-to-bootloader` load option at runtime.
   The normal path chainloads Windows after unlock; when the boot entry carries
   `--return-to-bootloader` (aliases `--return-to-grub` / `--return-to-limine`)
   the application applies the unlock and returns `EFI_SUCCESS` to the parent
   EFI boot manager (grub/Limine/rEFInd) instead. This is a single-binary
   runtime toggle — it replaces the earlier build-time `NO_AUTO_CHAINLOAD`
   experiment, which was removed because it required a separate EFI image and
   never worked reliably.
4. A source verification script and a reproducible Windows packaging script
   are included. The package manifest records hashes so a tester can distinguish
   the EFI and Go components actually used.
   Tagged releases contain a complete ZIP with the package directories and
   per-file checksums, plus a separate checksum for the archive.
5. The EFI source was cleaned up for the CMP 40HX release path: helper symbols,
   PCI discovery names, multi-card NVRAM keys, and user-visible messages now
   use `CMP40`/`CMP40HX` terminology. Historical GA102 blobs and their numeric
   geometry remain explicitly marked as legacy data rather than being relabeled
   as unverified TU106 constants.

6. `40HXCheck.exe` reports Resizable BAR (ReBAR) state directly. NVIDIA APP and
   the NVIDIA Control Panel never show ReBAR for this card, so the checker reads
   the XVE Resizable BAR control register (like GPU-Z) and prints whether it is
   enabled and the current BAR1 size (8 GB when the unlock resize is in effect,
   64 MB stock).
7. ReBAR resource relocation is experimental and disabled by default, including
   full installation and USB/fallback boot. The unchecked installer component
   or `-rebar` adds `--experimental-rebar` to the EFI entry; `-norebar` disables
   it. Compute unlock does not require relocation. See the
   [disk/PCI audit](https://github.com/Cyridd/cmpunlocker/blob/main/docs/research/WINDOWS_DISK_PCI_AUDIT.md).
8. Secure Boot can stay enabled. `tools/unlock40x/sign_efi.sh` signs the built
   EFI with the operator's own `db` key (`sbctl`, or `sbsign`), and the installer
   deploys a user-supplied image via `-efi <path>` or a `40HXUNLK.signed.efi`
   sitting next to the executable. The shipped image stays unsigned on purpose so
   that its hash keeps reproducing from source; signing is a local step whose
   output is gitignored. `40HXCheck.exe` reads the ESP image's Authenticode
   certificate table directly (`tools/40hxcore/pesign.go`) and reports
   "Secure Boot is on and the deployed EFI is unsigned" as its own verdict,
   because that combination otherwise looks identical to a silent failure to
   unlock. See the *Secure Boot* section of the [Windows guide](https://github.com/Cyridd/cmpunlocker/blob/main/windows/README.md#secure-boot).
9. The Rust FULL EFI runs a volatile PCIe Gen3 x16 unlock by default
   (`windows/efi-rust/core/src/gen3.rs`, `windows/efi-rust/app/src/policy.rs`). It
   clears the three Gen3 disable fuse shadows before the driver loads and never
   writes a fuse. `\EFI\40HX\GEN3.CFG` containing `CMP40HX_GEN3_V1=0`, or the
   `nogen3` / `--no-gen3` load option, turns it off. The rebuilt embedded
   `40HXUNLK.EFI` has SHA-256
   `8f61dff8ce0b6af534cbc57d48e146e8f4f22625ccdb25b3ed5cdf16970c45f6`, and the
   upgrade test in `tools/inst40hx/efi_upgrade_test.go` pins it.
10. The Windows tools load no third-party kernel driver. The WinRing0 and
    ThrottleStop binaries, the `windows/40HX_Gen2_Windows/` folder, the old
    Gen2 code (`tsdrv.go`, `regs.go`, `drvstate.go`, `defender.go`, `av.go`,
    `gen2_*.go`) and the `.sys` packaging step in the release workflow are gone.
    `tools/40hxcore/uninstall_ops.go` still removes the old services, files and
    Gen2 tasks when you upgrade or uninstall.
11. `tools/40hxcore` has a shared RM and CUDA PTX engine. It reads PCIe speed
    and width (`NV2080_CTRL_CMD_BUS_GET_INFO_V2`) and the BAR1 size
    (`NV2080_CTRL_CMD_BUS_GET_PCI_BAR_INFO`, `0x20801803`), and requests the speed
    change (`NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED`, Gen2 then Gen3) through
    `\\.\NvAdminDevice`, with `D3DKMTEscape` as a fallback. Built-in PTX 6.5
    (`sm_75`) micro-benchmarks run through the system `nvcuda.dll`: INT8 `dp4a`
    (threshold 5.0 TOPS) and Tensor Core FP16 WMMA (threshold 10.0 TFLOPS).
12. `40HXInstaller.exe` and `40HXCheck.exe` were updated to use that engine.
    The installer deploys the EFI, writes `GEN3.CFG`, sets
    `RMPcieLinkSpeed = 0x5` and registers the `40HX PCIe Gen3 Bring-up` SYSTEM
    task. Its GUI no longer offers driver-loading strategies or Defender
    handling. The checker reports compute, PCIe and ReBAR without any driver and
    writes JSON schema `40hxcheck/v2`.

## Returning to a boot manager (grub / Limine / rEFInd)

Add the `--return-to-bootloader` load option to the EFI entry that launches
`40HXUNLK.EFI` (for example, a Limine `cmdline:` or a grub `chainloader`
argument). The application applies the unlock (ReBAR relocation requires its own opt-in), then returns
`EFI_SUCCESS` to the parent boot manager instead of chainloading Windows itself,
so your menu resumes normally. `--return-to-grub` and `--return-to-limine` are
accepted as aliases.

The standard `40HXUNLK.EFI` without the option remains the recommended path
because it chainloads Windows without returning through firmware and triggering
a new POST. Returning to a boot manager is still subject to the volatile-unlock
caveat: if the manager performs a reset after the EFI application returns, the
unlock state is lost.

## Research boundaries

- The PCIe Gen3 unlock is volatile and was verified on one card, one VBIOS and
  NVIDIA `621.01` on Windows. Permanent fuse programming is not possible on
  stock boards, because the `FP_FUSE_GPU` supply circuit is unpopulated. See the
  [Gen3 report](https://github.com/Cyridd/cmpunlocker/blob/main/docs/research/PCIE_GEN3_CMP40HX_RESEARCH.md).
- This fork no longer ships or loads WinRing0, ThrottleStop or any other
  third-party kernel driver.
- EFI, driver, and firmware changes are volatile hardware experiments. Keep a
  recovery path (Windows installer USB or a second boot entry) before testing.

## Build and verification

On Windows, run `windows/tools/build_release.bat`. It builds the three Go
utilities with the GUI subsystem, packages the embedded EFI,
and writes `SHA256SUMS.txt` to `windows/release-fork/` (a build output, not
tracked in git). `windows/tools/verify_source.ps1` checks that the expected
source inputs are present and prints the embedded image hash. In an extracted
package, the same script checks the files listed in `SHA256SUMS.txt`.

## Removed Gen2 helper

The Gen2 PL0 helper (`tools/inst40hx/gen2_pl0_v2.go`) tracked upstream v3.2.0
by PZH1gdmu. It went away with the other driver-based code, and the PCIe Gen3
path replaces it.
