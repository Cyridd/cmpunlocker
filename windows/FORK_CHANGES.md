# Fork notes

The Windows/UEFI tree in `windows/` originates from
[`PZH1gdmu/CMP40HX-Unlock`](https://github.com/PZH1gdmu/CMP40HX-Unlock). It
retains the CMP 40HX EFI payload. The upstream `40HXUnlock_v3.2.0` package
and this fork's v3.2.0 release have separate version histories. The upstream
v3.0 source does not include the matching source for those newer Go binaries.
This fork builds its Windows tools from the Go source in `windows/tools/`.

## Changes in this fork

The current FULL EFI supports GSP OFF using the tested 960 KiB
temporary Booter heap and complete native Booter handoff. It keeps return-to-bootloader options and signed-image deployment.
ReBAR resource relocation now requires an explicit experimental opt-in.
The Rust EFI also passed a [Windows test with GSP enabled](https://github.com/Cyridd/cmpunlocker/blob/main/docs/results.md#gsp-enabled-on-linux-and-windows).
The installer preserves GSP by default. Selecting **Disable GSP** writes
`EnableGpuFirmware=0` after the EFI check. Upgrades remove the old Gen2 and Gen3 logon tasks and the obsolete GSP-ensure task. See [the report](https://github.com/Cyridd/cmpunlocker/blob/main/docs/research/CPU_RM_SMALL_WPR.md).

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

6. `40HXCheck.exe` reads BAR1 size through NVIDIA RM. A successful resize
   gives an 8 GiB BAR1 on the reference card, up from 64 MiB. On supported
   AMD ports, the EFI reserves MMIO through firmware and checks the bridge
   and BAR registers. Confirm the resulting size in Windows.

7. ReBAR resource relocation is experimental and off on a fresh installation.
   Upgrades preserve the saved policy. Selecting the ReBAR component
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
9. The Rust FULL EFI always runs the volatile Fuse stage
   (`windows/efi-rust/core/src/fuse.rs`). It configures compute, RT cores
   and PCIe Gen3 support before the driver loads. DEVID swap and ASUS display
   output are optional. The upgrade test in `tools/inst40hx/efi_upgrade_test.go`
   pins the SHA-256 of the embedded `40HXUNLK.EFI`.
10. The Windows tools load no third-party kernel driver. The WinRing0 and
    ThrottleStop binaries, the `windows/40HX_Gen2_Windows/` folder, the old
    Gen2 code (`tsdrv.go`, `regs.go`, `drvstate.go`, `defender.go`, `av.go`,
    `gen2_*.go`) and the `.sys` packaging step in the release workflow are gone.
    Upgrades and uninstallation remove old Gen2 tasks and project-specific
    drivers. They preserve shared WinRing0 and ThrottleStop services and files.
11. `tools/40hxcore` has a shared RM and CUDA PTX engine. It reads PCIe speed
    and width (`NV2080_CTRL_CMD_BUS_GET_INFO_V2`) and the BAR1 size
    (`NV2080_CTRL_CMD_BUS_GET_PCI_BAR_INFO`, `0x20801803`), and requests the speed
    change (`NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED`, Gen2 then Gen3) through
    `\\.\NvAdminDevice`, with `D3DKMTEscape` as a fallback. Built-in PTX 6.5
    (`sm_75`) micro-benchmarks run through the system `nvcuda.dll`: INT8 `dp4a`
    (threshold 5.0 TOPS) and Tensor Core FP16 WMMA (threshold 10.0 TFLOPS).
12. `40HXInstaller.exe` removes the old `40HX PCIe Gen3 Bring-up` task
    in both Gen2 and Gen3 modes and clears only the `RMPcieLinkSpeed=0x5`
    DWORD. `40HXCheck.exe` uses the installed NVIDIA driver for compute,
    PCIe and ReBAR diagnostics and writes JSON schema `40hxcheck/v2`.
    The dashboard shows the link before and during GPU work. **Run benchmarks**
    adds bidirectional CUDA transfers and a data integrity check.
13. Manual PCIe requests verify Gen2 before requesting Gen3. The installer
    pauses requests for a slot after a reset, lost GPU or interrupted
    change. The checker reports recovery steps.
14. The ASUS RTX 2070 software VBIOS defines PCIe speeds by power state
    (`P8 (Gen1) <-> P5 (Gen2) <-> P3/P0 (Gen3)`) independently of ASPM.
    The installer preserves GSP settings unless explicitly changed. CPU-RM
    is the default. Enable GSP only if CPU-RM causes errors.
    MSI Afterburner gains Temperature Limit, voltage monitoring
    and control, and the Curve Editor.
15. For legacy ASUS profiles, the installer prepares V19 in memory from
    the original dump. It accepts two stock ROM digests and the corresponding
    V19 images. The optional J1 DP++ profile supports passive DP to HDMI
    adapters. Both profiles disable GSP by default and can request GSP on
    after a swap to `1F06` or `1F07`. Switching between V19 and DP++ keeps
    the GSP setting and the original rollback record.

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

## Experimental HDA audio output

The Rust FULL EFI now contains an opt-in HDA audio step, enabled by
`\EFI\40HX\AUDIO.CFG` (`CMP40HX_AUDIO_V1=1`, default off, `--no-audio`
overrides). It writes `BAR0+0x8A15C=0x4000000F` once before the unlock and,
after the unlock, exposes function 1 (`10DE:10F9`) and assigns its BAR0 in a
1 MiB extension of the parent root port window. The change is volatile and
limited to one card. The installer adds `-audio`/`-noaudio` and the matching
GUI checkbox, and uninstall removes `AUDIO.CFG`. See
[HDA_AUDIO.md](HDA_AUDIO.md).
