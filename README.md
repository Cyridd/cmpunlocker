# CMP 40HX - Compute, RT Core, PCIe, ReBAR & Vulkan Pipeline Unlocks (Linux + Windows)

Hardware-research project for the NVIDIA CMP 40HX (TU106, PCI device ID `10de:1f0b`), covering both Linux and Windows.

- **Linux** — open-kernel-module patches for NVIDIA `580.173.02`, `610.57.04`, `615.71.09`, `615.78.08` and `620.70.06` (default), installed by `install.sh` (with optional `--profiling` and `--pipeline-unlock`); a separate [pre-driver compute unlock](linux/preboot/README.md) validated on `610.43.03`, `615.78.08` and `620.70.06`; and a version-independent [`LD_PRELOAD` RM pipeline shim](linux/rm_pipeline_shim/README.md).
- **Windows / UEFI** ([`windows/`](windows/)): a Rust UEFI unlock application and Go installer, checker and uninstaller tools. None of them loads a third-party kernel driver. See [`windows/README.md`](windows/README.md).

## Which path to choose

| Use case | Recommended path | Included features |
| --- | --- | --- |
| Linux gaming, Vulkan, 8 GiB ReBAR, or CUPTI profiling | Open kernel modules ([`docs/linux-install.md`](docs/linux-install.md)) | Compute, PCIe Gen2, 8 GiB ReBAR, optional `--pipeline-unlock` and `--profiling` (GSP ON) |
| Proprietary Linux driver, CUDA/AI, or Proxmox/GRID hosts | Pre-driver module ([`linux/preboot/README.md`](linux/preboot/README.md)) | Compute unlock before NVIDIA loads (GSP ON or OFF), DKMS, initramfs hooks, runtime Gen2 helper/`systemd` unit, plus optional [`linux/rm_pipeline_shim/`](linux/rm_pipeline_shim/README.md) |
| Windows 10 / 11 (UEFI/GPT) | Windows installer and Rust EFI ([`windows/README.md`](windows/README.md)) | Boot-time compute unlock (CPU-RM by default, existing GSP settings preserved), RT cores and PCIe Gen3 support in FULL, optional ASUS RTX 2070 VBIOS with automatic PCIe speed changes, opt-in experimental 8 GiB ReBAR, no third-party drivers |
| Power limit, clock offsets, voltage readout, V/F curve | Separate tool: [cmp-voltage](https://github.com/Cyridd/cmp-voltage) | Independent GUI/CLI tuner for Linux and Windows x64 |

The Linux pre-driver module and Windows Rust EFI share the published CMP40HX selector payload and small-WPR strategy.

## What it unlocks

- **Compute / SM configuration unlock** — changes the protected GSP/SEC2 initialization state used by the tested compute paths.
- **PCIe Gen2 x16 unlock** (Linux) — raises the link from the stock PCIe Gen1 x16 (2.5 GT/s) to Gen2 x16 (5 GT/s) using the GSP/RM policy path plus a real link retrain.
- **PCIe Gen3 x16 unlock** (Windows FULL EFI, Linux pre-driver module on request): clears the Gen3 disable fuse shadows before the NVIDIA driver loads, allowing the link to reach Gen3 (8 GT/s). The override is volatile and no fuse is programmed. See [`docs/research/PCIE_GEN3_CMP40HX_RESEARCH.md`](docs/research/PCIE_GEN3_CMP40HX_RESEARCH.md).
- **Optional Linux PCI Device ID swap** — the pre-driver module can expose a 36-SM die as `10de:1f07` (GeForce RTX 2070) or a 34-SM die as `10de:1f06` (GeForce RTX 2060 SUPER). It is a volatile fuse-shadow override, requires the Gen3 path and does not program OTP. The Linux display guide documents the tested RTX 2070/J5 configuration.
- **RT-core unlock** (Windows FULL EFI, Linux pre-driver module with Gen3): enables the RT cores through the same volatile fuse-shadow stage as Gen3. See [`docs/rt-cores.md`](docs/rt-cores.md).
- **Resizable BAR unlock** — enables an 8 GiB BAR1 aperture.
- **Pipeline bind / MME throttle unlock** (Linux, optional) — removes the artificial delay executed on classic `vkCmdBindPipeline` paths by clearing RM `0x20810107` response byte 1 (either in the open kernel module with `install.sh --pipeline-unlock`, or via the [`linux/rm_pipeline_shim/`](linux/rm_pipeline_shim/README.md) `LD_PRELOAD` shim for proprietary drivers). The older local `libnvidia-glcore.so` binary patcher remains in [`cmp_glcore_patch/`](cmp_glcore_patch/README.md).

None of these modifications flashes the VBIOS. Compute can be unlocked by
patched open modules, the Linux pre-driver module, or the Windows EFI.
The proprietary Linux path covers compute, an optional runtime Gen2
helper and an opt-in Gen3 mode. The Windows FULL EFI runs Fuse for compute, RT cores and PCIe Gen3 support. ASUS display output is optional. ReBAR and the profiling patch require the open-module path on Linux.
The optional pipeline unlock clears RM `0x20810107` response byte 1 in the open
kernel module or through an `LD_PRELOAD` shim, while the older `cmp_glcore_patch`
tool patches a local copy of `libnvidia-glcore.so`. Hardware unlocks are
volatile and must be reapplied after a full GPU reset or power cycle.

## Results

I tested the proprietary Linux driver and the Windows Rust EFI with GSP enabled.
Both retained compute unlock. [GSP test results](docs/results.md#gsp-enabled-on-linux-and-windows).

With GSP disabled, proprietary Linux 615.78.08 at a verified 150 W
reached FP16 WMMA `1.0440 → 66.1629 TFLOPS` and INT8 WMMA
`2.0724 → 131.0379 TOPS`; a numerical WMMA check matched 163,840 outputs
with zero error. Successful Windows ZERO/FULL initialization, FULL unlock,
and the installer's GSP-OFF upgrade are confirmed. See
[Small-WPR results](docs/research/CPU_RM_SMALL_WPR.md).
The screenshots below describe the earlier Windows GSP-ON setup.

The Gen3 unlock reached `8.0 GT/s x16` on Linux (proprietary `620.70.06`) and
Windows (NVIDIA `621.01`). On Linux, a pinned 256 MiB host-to-device copy went
from `3.45 GB/s` at Gen1 to `12.47 GB/s` in CPU-RM mode and `11.62 GB/s` with
GSP on. Windows reached `12.80 GB/s` send and `12.59 GB/s` receive in
OpenCL-Benchmark. See the
[Gen3 report](docs/research/PCIE_GEN3_CMP40HX_RESEARCH.md) and the
[Rust EFI guide](windows/efi-rust/README.md#fuse-stage).

Measured with the independent [clpeak](https://github.com/krrishnarraj/clpeak) (CUDA backend) on one Windows system, NVIDIA driver `617.14`:

<table>
  <tr>
    <td><b>Before unlock</b></td>
  </tr>
  <tr>
    <td><a href="docs/img/clpeak-cuda-before.png"><img alt="clpeak CUDA backend, stock CMP 40HX" src="docs/img/clpeak-cuda-before.png" width="100%" style="max-width: 900px;" /></a></td>
  </tr>
</table>

<table>
  <tr>
    <td><b>After unlock</b></td>
  </tr>
  <tr>
    <td><a href="docs/img/clpeak-cuda-after.png"><img alt="clpeak CUDA backend, unlocked CMP 40HX" src="docs/img/clpeak-cuda-after.png" width="100%" style="max-width: 900px;" /></a></td>
  </tr>
</table>

> The unlock restores Tensor Core throughput (about 63x), INT8 `dp4a` (about 33x) and PCIe Gen2 (2x), plus clpeak's plain CUDA FP32/FP16 loops (about 3x). It is **not** a global FP32 lock removal: FP32 through cuBLASLt, OpenCL and Vulkan runs at about 8.3 to 9 TFLOPS before and after. Earlier versions of this README claimed a `~0.39 TFLOPS` FP32 figure; that was wrong. Details in [`docs/how-it-works.md`](docs/how-it-works.md).

The full tables (including OpenCL and Vulkan), PCIe Gen2, ReBAR and pipeline measurements, and how to reproduce the screenshots are in [`docs/results.md`](docs/results.md).

## Quick start

### Linux

For the **proprietary driver**, follow
[`linux/preboot/README.md`](linux/preboot/README.md). Compute unlock runs before
NVIDIA loads; the optional [runtime Gen2 helper](linux/preboot/gen2.sh) runs after
native initialization and was validated with 615.78.08 and 620.70.06. The commands below are
for the **open kernel modules**.

Requires the NVIDIA open kernel module stack and matching userspace/firmware for one of the supported patch versions (`580.173.02`, `610.57.04`, `615.71.09`, `615.78.08`, `620.70.06` default), a matching kernel headers package, and a C toolchain. Select the version with `--driver-version=VER`; per-distribution package lists and all installer options are in the [Linux installation guide](docs/linux-install.md).

```bash
lspci -nn | grep -i nvidia   # expected: 10de:1f0b
sudo ./install.sh            # download -> SHA256 check -> patch -> build -> install
sudo shutdown -h now         # full cold power-off, not a warm reboot
sudo dmesg | grep CMP40      # expect SS0=0x88888888 SS1=0x00000008 FECS_PLM=0xffffff8f
```

The optional pipeline-bind throttle unlock works at the RM `0x20810107`
boundary without patching `libnvidia-glcore.so`: pass `--pipeline-unlock` to
`install.sh` on open kernel modules (`0005-cmp40hx-pipeline-unlock.patch`,
fuzz-0 checked on all five releases and confirmed on `620.70.06` with response
`01 00`), or preload [`linux/rm_pipeline_shim/`](linux/rm_pipeline_shim/README.md)
on the proprietary driver (confirmed on proprietary and open `620.70.06`,
reducing 1000 pipeline binds from `138.73 ms` to `0.0000 ms` and 200
`bind_draw` calls from `28.61 ms` to `0.57 ms`, with `--32bit` builds also
confirmed). The older binary glcore patcher remains in
[`cmp_glcore_patch/README.md`](cmp_glcore_patch/README.md).

An optional profiling unlock for 615.71.09, 615.78.08 and 620.70.06 is available with
`sudo ./install.sh --profiling`. It ports CMP170HX's CMP SKU query mask.
CUPTI support and a range-profiling hardware counter were confirmed on 620;
other metrics and Nsight Compute still need validation. See
[`CMP40_PROFILING.md`](docs/research/CMP40_PROFILING.md).

### Windows

Download the Windows ZIP from the [Releases page](https://github.com/Cyridd/cmpunlocker/releases), verify its checksum against the attached `SHA256SUMS.txt`, and extract the entire archive. Then follow [`windows/README.md`](windows/README.md) for firmware prerequisites, installation, verification and recovery. The EFI application is unsigned, so Secure Boot must be off or you must sign it yourself. The FULL EFI always runs Fuse. With the ASUS RTX 2070 profile, PCIe speed adjusts automatically under load.

Hosting links use the `Cyridd/cmpunlocker` repository.

## Related project: cmp-voltage

[cmp-voltage](https://github.com/Cyridd/cmp-voltage) is a standalone
GUI and CLI tool for tuning the CMP 40HX on Linux and Windows x64. It reads
core voltage, sets the power limit and global clock offsets, and edits or locks
the graphics V/F curve through the installed NVIDIA driver. With the stock
CMP 40HX configuration, voltage controls are greyed out and voltage reads
0 mV in MSI Afterburner, the NVIDIA App and NVIDIA Inspector. The Windows
[ASUS RTX 2070 profile](#experimental-asus-display-output) unlocks **Temperature
Limit**, voltage monitoring and control, and the **Curve Editor** in MSI
Afterburner. `cmp-voltage` is optional with this profile.

It does not require anything from this repository and does not apply or
change the unlock. It has its own license (GPL-3.0-or-later) and its own
validation notes: [driver support and hardware validation](https://github.com/Cyridd/cmp-voltage/blob/main/docs/hardware.md).

## Downstream research on Turing GPUs

My [CMP 40HX tests](docs/research/PCIE_GEN3_CMP40HX_RESEARCH.md#extended-volatile-fuse-shadow-unlocks-december-24-2026)
showed that a card with 34 active SMs could be unlocked to run CUDA workloads on all 36.
physicsdolphin's [nv-uefi-unlocker](https://github.com/physicsdolphin/nv-uefi-unlocker)
[credits my cmpunlocker](https://github.com/physicsdolphin/nv-uefi-unlocker/blob/8b528958149ffa090df59bb74e07084ff2cfde00/docs/cmp-fuse-shadow.md?plain=1#L1018-L1022)
for the method of distinguishing disabled units from those marked as defective.
Its independent Rust implementation extends this work to other Turing GPUs.

In a [community test on one RTX 2070 SUPER](https://github.com/physicsdolphin/nv-uefi-unlocker/blob/8b528958149ffa090df59bb74e07084ff2cfde00/docs/evidence/d358-1e84-2070s-tpc/Phase-2-46SM.md),
CUDA used 46 SMs, up from 40. With the compute unlock enabled in both runs,
the six extra SMs raised median PyTorch throughput for 4096 × 4096 matrix
multiplication by 5.8% in FP16 and 11.2% in FP32.

In [another community test, on one RTX 2060 Mobile](https://github.com/physicsdolphin/nv-uefi-unlocker/issues/342),
CUDA used 36 SMs, up from 30, matching the SM count of an RTX 2070. An INT/FP32
kernel gave identical results on all 36 SMs, and 3.6 million FP16 256 × 256
matrix products were bit-identical.

At the same power limit of about 88 W, with the tensor unlock enabled in both
configurations, FP16 transformer block training was 7–8% faster and 4096 × 4096
FP32 matrix multiplication about 12% faster. FP16 matrix multiplication gained
13–17% with FP16 accumulation but lost 3–5% with FP32 accumulation, where the
clock dropped from about 920 to 750 MHz. These results include only one 36 SM
run so far.

## Experimental ASUS display output

The [Windows display profile](windows/README.md#experimental-asus-display-output)
combines an optional Rust EFI stage with a software VBIOS override and NVIDIA
driver settings. It requires one ASUS CG161P REV. 2.00 with populated connectors,
the current FULL EFI and the ASUS `DUAL-RTX2070-O8G-EVO-V2-D2IS` VBIOS from
[TechPowerUp #222744](https://www.techpowerup.com/vgabios/222744/222744).
Keep a second GPU and a recovery boot entry available.

In **40HXInstaller**, select **ASUS RTX 2070 profile**, click **Install
selected** and choose `222744.rom`. The Windows and Linux tools prepare a
software copy with V19 signal levels for native DisplayPort on J1. They keep
J1 DP++ for passive DP to HDMI adapters and configure J5 as HDMI-A for a
passive DVI-D to HDMI adapter. These changes still need hardware testing.
Never flash the image. The RTX 2070 VBIOS defines the PCIe speed for each
GPU power state independently of ASPM.

`P8 (Gen1) <-> P5 (Gen2) <-> P3/P0 (Gen3)`

CPU-RM is the default on Windows. Leave both GSP options unchecked to
preserve the current setting. Enable GSP only if CPU-RM causes errors.

Legacy V19 and DP++ profiles use a stock dump and disable GSP by default.
[Community tests](docs/research/CMP40_DISPLAY_OUTPUT_PROBE.md#community-reports-with-1f07)
report a picture on `1F07` with GSP enabled. Physical output on `1F06`
still needs testing.

[cat3399's research](https://github.com/cat3399/cmp40hx-display-unlock/tree/4312b98896bf1a982a5256d29884c97b0601764b)
reports HDMI through J5 with a passive DVI-D adapter and native DisplayPort
through J1. The reported Windows modes include 4K at 60 Hz on both ports and
4K at 95 Hz on J1. The DisplayPort tests at 120 and 144 Hz with DSC remain
inconclusive.

### Linux proprietary-driver result (2027-01-01)

A separate Linux configuration has now produced a working desktop through the CMP 40HX's native J1 DisplayPort output on one ASUS CG161P REV. 2.00 board (`10de:1f0b`, `SUBSYS_88041043`). The confirmed mode was `1920x1080` in KDE Plasma Wayland on Manjaro `6.18.44-1-MANJARO`, using the proprietary NVIDIA `620.85.02` driver with GSP disabled.

**This Linux test did not use the retail RTX 2070 VBIOS `222744` profile described above.** It used a V19 software Option-ROM override generated from the tested CMP 40HX stock dump and supplied through NVIDIA's per-device binary registry mechanism. No physical SPI VBIOS flash or OTP/fuse programming was performed.

The same boot reached PCIe Gen3 **x8** (not x16) and passed a 256 MiB pinned CUDA DMA integrity test: H2D `5.802 GB/s`, D2H `6.329 GB/s`, with all `268435456` bytes verified. This is a one-board result; it does not establish 4K, high refresh, DSC, J5 output on Linux, compatibility with other PCB revisions, or a generic Linux installation procedure.

See the [full Linux test report](docs/research/CMP40_LINUX_PROPRIETARY_DP.md) and the [redacted RM, PCIe and CUDA evidence](docs/research/evidence/cmp40hx-linux-dp-20270101/).
For the step-by-step Linux native DisplayPort procedure, see the [Linux DisplayPort setup guide](linux/preboot/DISPLAY_OUTPUT.md).
See [issue #44](https://github.com/Cyridd/cmpunlocker/issues/44) and the
[display notes](docs/research/CMP40_DISPLAY_OUTPUT_PROBE.md) for evidence and limits.

### Linux RTX 2070 identity and J5 DVI-D output (2027-01-01)

A separate Manjaro boot on the same ASUS CG161P REV. 2.00 / subsystem `1043:8804` board used `cmp40_preboot` 0.17.0 with `cmp40.gen3 cmp40.display cmp40.devid_swap`, the retail ASUS RTX 2070 EVO V2 software Option-ROM override (`222744`, generated Option-ROM SHA-256 `4be920583b1e8b65fb6221968c264bc7458341a24dd65b9a50bf0a561107ee74`) and proprietary NVIDIA `620.85.02` in CPU-RM mode. The early log reported `sms=36`, `devid_swap=1`, `xve_id=0x1f0710de` and `DISPLAY: READY devid=0x1f07`; NVML reported **NVIDIA GeForce RTX 2070**, `pci.device_id=0x1F0710DE`, VBIOS `90.06.5A.00.37`, 8192 MiB and `Display Active: Enabled`.

The physical output tested was J5 DVI-D through a passive DVI-D-to-HDMI adapter; DRM reported `card1-HDMI-A-2` connected. The accompanying [Manjaro/NVIDIA Settings screenshot](docs/research/evidence/cmp40hx-linux-j5-devid-20270101/CMP40-RTX2070.png) shows the GeForce RTX 2070 identity and a 1920x1080 desktop at 74.97 Hz. On this Manjaro boot the PCI sysfs `device` attribute and `lspci` still showed the originally enumerated `0x1f0b`; use the pre-driver XVE marker and NVML rather than that cached PCI identity to verify the driver-facing ID.

The screenshot's NVIDIA Settings page reports PCIe Generation Gen3 and *maximum* link width x16 / *maximum* speed 8.0 GT/s. Those are capability values, not a measured live `LnkSta` result. This J5 run did not measure negotiated PCIe speed/width or run a CUDA benchmark. One `Flip event timeout on head 0` was logged during startup. This is a one-board identity/display result, not a general compatibility claim.

See the [Linux display-output research notes](docs/research/CMP40_DISPLAY_OUTPUT_PROBE.md#confirmed-proprietary-driver-j5-dvi-d-result-with-devid-swap-2027-01-01) and [Linux display setup guide](linux/preboot/DISPLAY_OUTPUT.md#13-alternate-tested-profile-retail-rtx-2070-option-rom--devid-swap--j5).

## Compatibility at a glance

- **Linux:** open-gpu-kernel-modules `580.173.02`, `610.57.04`, `615.71.09` (Ubuntu `nvidia-*-615-server-open`), `615.78.08` and `620.70.06` (default); 620 compute, ReBAR and CUPTI counters passed runtime tests. Other versions need porting and revalidation. Secure Boot must be disabled or the modules signed. Rebuild after a kernel update.
- **Proprietary Linux, earlier GSP-OFF tests:** `610.43.03`, `615.78.08` and `620.70.06`, GSP OFF, 8 GiB TU106. The 620 tests confirmed compute, numerical WMMA and runtime Gen2 after driver unload.
- **Windows:** UEFI/GPT, Above 4G Decoding on, Secure Boot and CSM off. The installer and checker load no third-party kernel drivers.
- **Windows GSP setting:** GSP is off by default. The ASUS RTX 2070 profile offers GSP as a fallback for CPU-RM errors.
- **PCIe Gen3 x16 is verified on the Windows Rust EFI and in the Linux pre-driver module. PCIe Gen2 x16 is verified on the Linux paths. The Windows Fuse stage and the Linux pre-driver module’s Gen3 option enable RT cores ([details](docs/rt-cores.md)).**
- Plan for headless operation, a second GPU or remote access unless the experimental ASUS profile has been tested on the target board.

Full list: [`docs/compatibility.md`](docs/compatibility.md).

## Documentation

| Document | Contents |
|---|---|
| [`docs/linux-install.md`](docs/linux-install.md) | Linux prerequisites, installer options, verification, removal |
| [`linux/preboot/README.md`](linux/preboot/README.md) | Proprietary Linux driver: firmware, pre-driver module, guarded handoff |
| [`linux/preboot/DISPLAY_OUTPUT.md`](linux/preboot/DISPLAY_OUTPUT.md) | Experimental Linux J1 DisplayPort and J5 DVI-D profiles, DEVID swap, verification, recovery and limits |
| [`windows/README.md`](windows/README.md) | Windows/UEFI guide: prerequisites, installation, Secure Boot, recovery |
| [`docs/how-it-works.md`](docs/how-it-works.md) | Technical description of the unlocks |
| [`docs/rt-cores.md`](docs/rt-cores.md) | RT-core unlock: mechanism, enabling, verification, observed results |
| [`docs/results.md`](docs/results.md) | Benchmark screenshots and measured results |
| [`docs/compatibility.md`](docs/compatibility.md) | Supported versions, platform notes, known issues |
| [`docs/file-structure.md`](docs/file-structure.md) | What each file and directory is |
| [`docs/licensing.md`](docs/licensing.md) | Per-component licenses and attribution |
| [`linux/rm_pipeline_shim/README.md`](linux/rm_pipeline_shim/README.md) | `LD_PRELOAD` RM `0x20810107` pipeline-throttle shim (x86-64 and optional 32-bit) |
| [`cmp_glcore_patch/README.md`](cmp_glcore_patch/README.md) | Legacy userspace `libnvidia-glcore.so` binary patcher and rollback |
| [`docs/research/`](docs/research/README.md) | Research conclusions and validation: Booter compatibility, PCIe Gen2/Gen3, profiling and pipeline throttle |
| [`ROADMAP.md`](ROADMAP.md) | Research directions and plans |
| [cmp-voltage](https://github.com/Cyridd/cmp-voltage) | Separate tool: power limit, offsets, voltage readout and V/F curve (independent of the unlock) |

**Origin and attribution.** This tree is derived from, and has since been largely rewritten
[`PZH1gdmu/CMP40HX-Unlock`](https://github.com/PZH1gdmu/CMP40HX-Unlock), whose
UEFI unlock is in turn built on the Windows CMP90HX codebase from
[`WildFlash1st/cmp90hx-unlock-for-windows`](https://github.com/WildFlash1st/cmp90hx-unlock-for-windows),
while its CMP40HX-specific boot flow, register state, and cleanup logic
substantially build on the CMP40HX research and implementation published in
this repository. Changes made in this fork include hardware-bound GSP matching,
correct Windows command-line quoting under UAC elevation, the runtime
`--return-to-bootloader` EFI handoff, the 8 GiB ReBAR path with a GPU-Z-style
ReBAR readout in the checker, PCIe Gen3 support in FULL EFI, and a reproducible packaging/verification flow. They are documented in
[`windows/FORK_CHANGES.md`](windows/FORK_CHANGES.md). See
[Licensing](#licensing) and [`docs/licensing.md`](docs/licensing.md) for the third-party components it redistributes.

## Disclaimer

- This project is intended for hardware research and experimentation.
- Use it at your own risk.
- Modified kernel modules or NVIDIA userspace libraries may cause driver initialization failures, application crashes, or system instability.
- The legacy `cmp_glcore_patch` tool creates a modified local copy of the matching `libnvidia-glcore.so.<version>`; never overwrite the original system library, so rollback stays trivial.
- NVIDIA licensing, warranty, and support terms may be affected.
- Keep a way to boot without the patched modules so the official driver can be restored.
- On Windows, the unlock runs from a UEFI application. Keep a Windows installer
  or recovery USB available before installing the EFI entry, and read the
  Secure Boot and recovery notes in [`windows/README.md`](windows/README.md).
  Earlier releases shipped vulnerable signed drivers for the Gen2 helper; the
  current installer ships and loads none.

## Licensing

The repository's own license is the MIT License in [`LICENSE`](LICENSE). The repository also contains code derived from other projects (including GPL-2.0-only pre-driver module code) and redistributes NVIDIA firmware images that keep their original terms, so the repository as a whole is not distributable under MIT alone. See [`docs/licensing.md`](docs/licensing.md) for the per-component list.
