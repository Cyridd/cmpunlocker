# Compatibility and known issues

## Linux

The Gen2 engine updated on 2026-11-08 is shared by pre-driver module 0.17.0 and all five
open patch sets. Hardware validation passed. The Gen2 measurements below
were taken with the earlier implementation. See
[the Gen2 report](research/CPU_RM_PCIE_GEN2.md#shared-gen2-engine-0170).

- **Proprietary pre-driver compute unlock:** native initialization and CUDA
  throughput validated on `610.43.03`, `615.78.08` and `620.70.06` with GSP OFF, on an
  8 GiB CMP40HX/TU106. A subsequent [GSP-enabled test](results.md#gsp-enabled-on-linux-and-windows) also retained compute unlock. Use [the separate guide](../linux/preboot/README.md).
  For `620.70.06`, the module build/offline checks and manual native
  initialization, numerical WMMA and runtime Gen2 tests passed on
  `7.3.3-1-cachyos`. A separate
  [cold-boot control](research/CPU_RM_PCIE_GEN2.md#cold-boot-with-the-mkinitcpio-hook)
  verified the mkinitcpio hook before the first NVIDIA module load, followed
  by runtime Gen2 x16, pinned DMA and numerical WMMA on the native driver.
  Keep the pinned 610.43.03 pre-driver assets with this release.
  A local GRID `580.178.05` control also passed unlock completion, native
  NVIDIA-SMI initialization and runtime Gen2 x16 on `6.12.69-2-cachyos-lts-lto`,
  using an experimental LTS module copy with the previous 0.16.0 Gen2 code.
  `cmp40_preboot` now builds cleanly on both `6.12.69-2-cachyos-lts-lto` and
  `7.3.6-3-cachyos` (including isolated DKMS builds). Live boot with
  `cmp40_preboot` and `cmp40-gen2.service` is confirmed on proprietary
  `620.70.06`; `dracut` and `initramfs-tools` integrations pass offline tests
  and still need live boot validation on target distributions.
  Validation covers the driver releases and configurations listed here.
  This path does not apply the open-module PCIe/ReBAR/profiling patches.
  A [community GRID 19.6 / 580.178.05 report](research/GRID_CPU_RM_REPORT.md)
  documents compute unlock and healthy host initialization on one Proxmox
  system, Linux guest CUDA/Tensor Core throughput and Windows guest OpenCL
  throughput. The reporter also ran clpeak repeatedly for about half an hour
  without noticed instability or driver errors. These guest results have not
  been independently reproduced; the physical link remains Gen1 x8.

- **NVIDIA open-gpu-kernel-modules `580.173.02`, `610.57.04`, `615.71.09`, `615.78.08` and `620.70.06` (default).** Select one with `--driver-version=VER`; other driver versions require porting and revalidation. The userspace/firmware version must match the selected kernel-module version.

The `620.70.06` port uses the native `KernelVbios` FWSEC/FRTS commands and
common boot-argument cleanup. Its signed `610.57.04` unlock Booter matches the
official archive, and the native 620 Booter is unchanged. Patch application
passes with fuzz 0 in normal and diagnostic PCIe modes. Manual runtime tests
confirmed compute, Gen2 x16, 8 GiB BAR1 and CUPTI counter collection. See the 620 follow-up in
[the Booter report](research/615_BOOTER_COMPATIBILITY.md).

Before the Gen2 refresh, both PCIe variants with optional profiling built
all five open modules on
`7.3.3-1-cachyos` with Clang/LLD `23.1.4`. NVIDIA's compiler check printed a
version-mismatch warning despite matching Clang versions: its probe compares
`__GNUC__` and `__GNUC_MINOR__` with the kernel compiler version. The builds
completed with exit 0 and also emitted warnings in upstream code.

Hardware tests on 2026-10-18 confirmed successful GPU initialization, compute
unlock and PCIe Gen2 x16 with the corrected `615.78.08` patches. The compute
patch uses the signed `610.57.04` TU102 Booter for the unlock transaction
and the native `615.78.08` Booter for GSP
initialization. Its PCIe patches also restore the policy setup omitted during
the original port; the boot log records `RETRAIN_PASS` on the first attempt
and `LnkSta: Speed 5GT/s, Width x16`. See
[`615_BOOTER_COMPATIBILITY.md`](research/615_BOOTER_COMPATIBILITY.md) for the
failure analysis and validation procedure.

- The optional `--pipeline-unlock` patch (`0005-cmp40hx-pipeline-unlock.patch`)
  is available for all five open-module versions (`580.173.02` through
  `620.70.06`). It clears CMP 40HX RM `0x20810107` response byte 1 in
  `binapiControl_IMPL` and was confirmed on `620.70.06` (`01 00` response).
- The userspace [`linux/rm_pipeline_shim/`](../linux/rm_pipeline_shim/README.md)
  `LD_PRELOAD` shim applies the same `0x20810107` override without modifying
  `libnvidia-glcore.so`. It is confirmed on both open and proprietary
  `620.70.06`, and both 64-bit and `--32bit` builds succeed.
- The legacy glcore binary pipeline patch has runtime confirmation on `610.57.04`,
  `615.78.08` and `620.70.06`, plus offline signature validation on `580.173.02`. The
  620 comparison used nvidia-open with GSP ON and original versus patched glcore.
  Its helper selects the matching version automatically; unknown binary layouts
  are rejected.
- The optional `--profiling` patch is available for `615.71.09`, `615.78.08` and `620.70.06` and masks the
  CMP SKU query for 40HX. CUPTI gate support is hardware-confirmed on both
  versions; a range-profiling hardware counter was verified on 620. Other
  metrics and Nsight Compute remain untested. See
  [`CMP40_PROFILING.md`](research/CMP40_PROFILING.md).
- The project has been tested on CachyOS system with 7.2.0-1-cachyos kernel.
- The compute unlock changes the GSP/SEC2 boot payload. The VBIOS and VRAM are not modified.
- The PCIe patch changes the GSP/RM PCIe policy and retrains the link. It does not modify the VBIOS.
- **PCIe Gen2 x16 is verified.**
- The open-module patches do not unlock Gen3. The opt-in `gen3=1` mode of the pre-driver module does; see [the pre-driver guide](../linux/preboot/README.md#opt-in-pcie-gen3-unlock-volatile-fuse-shadow-override).
- Secure Boot must be disabled or the custom kernel modules must be signed with a trusted key.
- After a kernel update, rebuild and reinstall the patched modules.

For example, from the repository root:

```bash
sudo ./install.sh --no-download
```

## Windows

- Requires a UEFI/GPT installation with **Above 4G Decoding** enabled and
  **Secure Boot** and **CSM** disabled, because the EFI application is unsigned.
- The EFI reapplies the volatile override at each boot. After a driver reset,
  check compute throughput and link speed separately.
- The Windows Rust EFI also passed the [GSP-enabled test](results.md#gsp-enabled-on-linux-and-windows).
  CPU-RM is the default on Windows for the CMP 40HX. The Go installer
  preserves existing GSP settings. **Disable GSP (off by default)** writes
  `EnableGpuFirmware=0` after checking the deployed EFI. ZERO/FULL initialization, FULL
  unlock, and the installer's GSP-OFF upgrade were tested; results are recorded in
  [the report](research/CPU_RM_SMALL_WPR.md);
  the exact final Windows driver version was not recorded.
- Earlier GSP-ON measurements reported about 8024 MB CUDA VRAM instead of
  8191 MB stock. Those are historical measurements, not a GSP requirement.
- The mandatory Fuse stage in the Rust FULL EFI enables PCIe Gen3 support.
  The negotiated link reached `8.0 GT/s x16` on NVIDIA `621.01`. The [ASUS RTX 2070 VBIOS](../windows/README.md#windows-pcie-gen3-settings)
  sets the target speed by GPU power state independently of ASPM. See [the Gen3 report](research/PCIE_GEN3_CMP40HX_RESEARCH.md).
- The 8 GiB ReBAR path needs a free 8 GiB-aligned 64-bit MMIO span in the
  root-complex topology. It fails closed and rolls back.
- The installer and checker load no third-party kernel driver, so HVCI and the
  vulnerable-driver blocklist no longer affect them.
- Fuse also enables [RT cores](rt-cores.md). The Windows installer supports
  [one-time speed requests](../windows/README.md#windows-pcie-gen3-settings).
  It pauses requests for a slot after an interrupted speed change, a GPU
  reset or a lost link. [Recovery steps](../windows/README.md#driver-reset-missing-gpu-or-interrupted-request)
  cover external power and OcuLink.

## Both platforms

- The [experimental Windows display profile](../windows/README.md#experimental-asus-display-output)
  requires a single ASUS CG161P REV. 2.00 (`10de:1f0b`, `SUBSYS_88041043`),
  the current FULL EFI and a populated J5 or J1. The ASUS RTX 2070 VBIOS
  (`222744.rom`) leaves GSP unchanged unless explicitly enabled or disabled.
  Enable GSP only if CPU-RM causes errors.
  Legacy V19 and DP++ profiles use a matching stock dump. They disable GSP
  by default and can request GSP on for an active `1F06` or `1F07` swap
  with `CC_0302` and a working NVIDIA driver.
  The [hardware reports](research/CMP40_DISPLAY_OUTPUT_PROBE.md#community-reports-with-1f07)
  describe output on `1F07` (36 SMs). The `1F06` profile (34 SMs) and
  physical output on the second ROM from #51 still need confirmation.
  Keep a second GPU or remote access available. The Linux pre-driver module
  has no display stage.
