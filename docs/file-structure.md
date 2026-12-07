# File structure

## Linux (repository root)

| File | Description |
|---|---|
| `patches/580.173.02/` | Patch set for NVIDIA `580.173.02`: compute unlock, PCIe Gen2, ReBAR (no diagnostic PCIe variant) |
| `patches/610.57.04/` | Patch set for NVIDIA `610.57.04`: `0001` compute / SM unlock, `0002` PCIe Gen2 unlock, `0002-cmp40hx-pcie2-diagnostic.patch` verbose replacement, `0003` 8 GiB ReBAR unlock |
| `patches/615.71.09/` | The 615.78.08 series for Ubuntu's `nvidia-*-615-server-open` driver, which still ships the 610 TU102 Booter |
| `patches/615.78.08/` | Patch set with signed 610 TU102 Booter compatibility for compute unlock and restored GSP-ready PCIe policy setup |
| `patches/620.70.06/` | Default patch set: native KernelVbios FWSEC/FRTS commands, normal/diagnostic Gen2, ReBAR and optional profiling; manual runtime checks passed, with first-boot Gen2 validation pending |
| `docs/research/PCIE_GEN2_DIAGNOSTIC.md` | Diagnostic installation, collection and interpretation guide |
| `patches/{615.71.09,615.78.08,620.70.06}/0004-cmp40hx-profiling-unlock.patch` | Optional CMP SKU profiling query mask, selected by `--profiling` |
| `patches/*/0005-cmp40hx-pipeline-unlock.patch` | Optional RM `0x20810107` pipeline-throttle override in `binapiControl_IMPL`, selected by `--pipeline-unlock` |
| `linux/rm_pipeline_shim/` | Userspace `LD_PRELOAD` RM `0x20810107` pipeline-throttle shim (x86-64 and optional 32-bit), build script and offline tests |
| `tools/check-cmp40-booters.py` | Verifies the signed 610 Booter embedded by the 615/620 compute patches, header reproducibility, native Booter preservation and stock signature cleanup; used by CI |
| `tools/cmp40-profiling-support.cpp` | CUPTI range-profiling support query for before/after hardware validation |
| `docs/research/CMP40_PROFILING.md` | Profiling patch, CUPTI support validation and counter-collection checks |
| `docs/research/PCIE_GEN3_CMP40HX_RESEARCH.md` | Gen3 capability/policy investigation and negative results |
| `docs/research/PCIE_LINK_DISABLE_AUDIT.md` | Evidence and limitations of the Link Disable experiment |
| `tools/cmp40hx-alder-lake-link-disable-test.sh` | Manual, explicitly-confirmed research reproducer |
| `tools/check-linux-patches.sh` | Verifies that each version's patch set still applies to its pinned NVIDIA source, in both PCIe modes where available; used by CI and runnable locally |
| `tools/cmp40hx-driver-reprobe-gen2.sh` | Optional driver unbind/bind recovery for cold-boot Gen1 capability state |
| `tools/cmp40hx-driver-reprobe-gen2.service` | Disabled-by-default experimental systemd boot unit for the reprobe helper |
| `cmp_glcore_patch/` | Userspace Vulkan pipeline/MME throttle unlock: version-selecting build helper, signature-checked x86-64 patcher, rejection-path tests and usage guide (610/615/620 runtime-confirmed, 580 offline-checked) |
| `docs/research/CMP40_GSP_PIPELINE_THROTTLE_FINDINGS.md` | Reproducible evidence and reverse-engineering notes for the pipeline throttle |
| `install.sh` | Build and installation script |
| `README.md` | Project overview |
| `docs/` | Detailed guides: install, how it works, results, compatibility, licensing |

## Windows / UEFI (`windows/`)

The separate proprietary Linux path is [`linux/preboot/`](../linux/preboot/README.md):
`kernel/` contains the pre-driver module and `dkms.conf`, `firmware/` prepares
pinned assets, `unlock.sh` and `gen2.sh` handle manual unlock and runtime Gen2,
`mkinitcpio/`, `dracut/`, `initramfs-tools/`, and `systemd/` provide optional
boot-time hooks and the `cmp40-gen2.service` unit, and `test_offline.c` plus
`tests/` verify the firmware parsers, WPR layout, Gen2 engine, and packaging
helpers. `build/` and compiled modules are local outputs and are not committed.

| Path | Description |
|---|---|
| `windows/README.md` | Windows user guide: prerequisites, installation, verification, recovery |
| `windows/FORK_CHANGES.md` | Fork-specific changes, the boot-manager handoff, and research boundaries |
| `windows/tools/unlock40x/` | Old C EFI implementation, its build script, and the firmware blobs used by Rust |
| `windows/efi-rust/` | Current EFI implementation, including the installer’s Rust FULL image, the ZERO control and QEMU tests |
| `docs/research/RUST_EFI_PORT.md` | Rust port baseline, completed stage and remaining validation |
| `windows/tools/inst40hx/` | Installer GUI/CLI (`40HXInstaller.exe`) and its embedded EFI/drivers |
| `windows/tools/check40x/` | Status and diagnostic utility (`40HXCheck.exe`) |
| `windows/tools/uninstall40x/` | Component-level uninstaller (`40HXUninstaller.exe`) |
| `windows/tools/40hxcore/` | Shared Windows operations and Gen2 link logic |
| `windows/tools/build_release.bat` | Packages a release with a SHA-256 manifest |
| `windows/tools/verify_source.ps1` | Checks source inputs in a checkout or verifies the SHA-256 manifest in a package |
| `windows/release-files/` | Recovery guide, FAT32 USB helper, and other packaged documents |
| `windows/40HX_Gen2_Windows/` | Legacy standalone Gen2 scripts, helper drivers, and WinRing0 source |

## Build outputs that are not committed

Prebuilt Windows executables (`40HXInstaller.exe`, `40HXUninstaller.exe`,
`40HXCheck.exe`) are built by `windows/tools/build_release.bat` and by CI.
GitHub Releases publishes the complete Windows ZIP together with
`SHA256SUMS.txt` for the archive; the ZIP also includes a per-file checksum
manifest.
The patched `libnvidia-glcore.so`, the compiled `patch_glcore`, and
`linux/rm_pipeline_shim/build/` are generated locally (see
[`linux/rm_pipeline_shim/README.md`](../linux/rm_pipeline_shim/README.md) and
[`cmp_glcore_patch/README.md`](../cmp_glcore_patch/README.md)).
None of these are tracked in git.
