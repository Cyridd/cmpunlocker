# How it works

Technical background for the unlocks. For measured numbers see
[`results.md`](results.md); for installation see [`linux-install.md`](linux-install.md)
and [`../windows/README.md`](../windows/README.md).

## What the compute unlock does and does not change

**Correction.** Earlier versions of this documentation listed FP32 compute at
`~0.39 TFLOPS` before the unlock and `7.0 TFLOPS` after it, and described the
CMP 40HX as having a global FP16/FP32 lock. That was wrong, and the figures have
been withdrawn. Measured values are in [`results.md`](results.md).

- **There is no global FP32/FP16 lock.** On the stock card, FP32 already reaches
  about 8.3 to 9 TFLOPS through cuBLASLt GEMM, OpenCL, Vulkan and CUDA's
  mixed-precision test, and FP16 shader math about 17.5 TFLOPS through Vulkan. These
  are unchanged after the unlock.
- **What the unlock restores** is the protected SM/security initialization state
  behind: the Tensor Core paths (WMMA fp16 `1.1 -> 72 TFLOPS`, cuBLASLt fp16
  `1.1 -> 56.5 TFLOPS`), INT8 `dp4a` throughput (`1 -> 34 TOPS`) and, in clpeak's
  CUDA tests, the plain FP32/FP16 FMA loops (`2.8 -> 8.5` and `5.7 -> 17.9 TFLOPS`).
  PCIe Gen2 (`3.4 -> 6.8 GB/s`) and ReBAR come from the other unlocks.
- Ordinary raster games already ran at normal performance before the compute
  patch, so their regular graphics-shader execution was never limited.
- The severe Vulkan gaming slowdown investigated by this project was a separate
  classic pipeline-bind throttle triggered by an RM policy query (`0x20810107`)
  with GSP either enabled or disabled. It is removed by the optional
  `--pipeline-unlock` kernel patch, the `linux/rm_pipeline_shim/` `LD_PRELOAD`
  shim, or the legacy `cmp_glcore_patch` binary patcher, rather than by the
  compute unlock.

## Compute unlock

The tested CMP 40HX exposes a restricted SM/security configuration during
GSP/SEC2 initialization. The patch injects a payload into the standard SEC2
Booter flow and, during its privileged execution phase, restores the state used
by the validated compute workloads:

- `SS0 = 0x88888888`
- `SS1 = 0x00000008`
- `FECS_PLM = 0xFFFFFF8F`
- required `WPR2` / `SEC2 RESET_PLM` state

These writes cannot be reliably replaced with normal `setpci` or `devmem` writes
because the relevant registers are protected during the secure initialization
path.

Expected driver log:

`CMP40_COMPUTE_UNLOCK_V525: ... SS0=0x88888888 SS1=0x00000008 FECS_PLM=0xffffff8f`

### Pre-driver compute unlock

The independent [`linux/preboot/`](../linux/preboot/README.md) module runs the
signed 610.43.03 Booter and the same published stock-relock selector payload
before the proprietary driver probes the GPU. A 1 MiB temporary WPR heap
moves WPR start to `0x1fe000000`, above the observed native CPU-RM ACR code
PA `0x1fdf97000`. After firmware completion, it verifies the selectors,
stock FECS permissions and WPR teardown, clears stopped SEC2 DMEM and restores
staging state. The proprietary driver then initializes with its configured GSP policy. The
pre-driver transaction finishes before the driver chooses its runtime mode. Firmware hashes and the exact 8 GiB layout
are checked before the privileged load.

The Windows EFI uses the same placement strategy with a **960 KiB** heap:
its different boot/image alignment makes literal 1 MiB insufficient. It lets
the native Booter finish and hands off without the old post-Booter reset or
cleanup. See [CPU_RM_SMALL_WPR.md](research/CPU_RM_SMALL_WPR.md) for the
geometry, control experiments and numerical/performance validation.

## PCIe Gen2 unlock

The CMP 40HX is restricted to PCIe Gen1 x16 (2.5 GT/s) by default.

The PCIe patch:

1. opens the required GSP/RM PCIe policy;
2. requests a 5 GT/s link;
3. retrains the endpoint/upstream bridge;
4. verifies the resulting `LnkSta`.

It uses a protected GSP/RM policy path to enable the higher PCIe link rate, then
performs an actual PCIe link retrain: it sets the Gen2 target on both ends and
asserts Retrain Link on the upstream bridge. This normal retrain is the supported
kernel path in this repository. A separate Link Disable experiment is documented
in [`PCIE_LINK_DISABLE_AUDIT.md`](research/PCIE_LINK_DISABLE_AUDIT.md); it is not
integrated because it can detach GSP/RM after the driver has initialized. The
resulting hardware state is:

```text
LnkSta: Speed 5GT/s, Width x16
LnkCap2: Supported Link Speeds: 2.5-5GT/s
LnkCtl2: Target Link Speed: 5GT/s
```

This is a genuine PCIe Gen2 x16 link, not just a spoofed capability value.

The normal sequence is verified on the tested AMD root port. On Intel
Alder Lake, a manual Link Disable experiment can train the physical link to
Gen2 x16 but can also leave `nvidia-smi` unable to access the GPU; that
platform-specific experiment is intentionally excluded from the kernel patch.

Repeated community testing on VBIOS `90.06.67.00.04` confirmed that a
cold-boot Gen2 failure (`CAP2=0x02`, retrain status `1101`) recovers after an
NVIDIA driver unbind/bind cycle. On the second bootstrap, `before_ovr` already
reports `CAP2=0x06`, showing that the reprobe materializes the Gen2 capability
before the host retrain phase. The optional helper
[`tools/cmp40hx-driver-reprobe-gen2.sh`](../tools/cmp40hx-driver-reprobe-gen2.sh)
performs this recovery only when the endpoint is a CMP 40HX and does not
advertise Gen2. Stop GPU workloads first; the helper does not use Link Disable
and is not installed or enabled automatically. A disabled-by-default
experimental systemd unit is also available for testing before the display
manager starts. The full evidence, safeguards and installation procedure are in
[`PCIE_GEN2_DIAGNOSTIC.md`](research/PCIE_GEN2_DIAGNOSTIC.md).

## PCIe Gen3 unlock

The CMP 40HX endpoint advertises only Gen1 before the stock Booter runs, and
runtime capability writes are canonicalized to Gen2. The cause is three fuse
shadows that read `1` on the CMP card and `0` on GeForce TU106 cards:
`OPT_DISABLE_GEN3_SPEED` (`0x021250`), `OPT_PCIE_BOOT_GEN23_DISABLE`
(`0x02157c`) and `OPT_PCIE_BOOT_GEN3_DISABLE` (`0x021580`). The silicon
`DISABLE_SW_OVERRIDE` latch stops the host from overriding them directly.

The unlock runs before the NVIDIA driver loads:

1. Open the three PCIe PLM gates (`0x0210e0`, `0x088ab4`, `0x08e1b0`) plus
   `FLOORSWEEP_PLM` (`0x0210dc`) and snapshot the 960 fuse-shadow registers.
   The Windows Rust EFI adds three PMGR gates only for the optional ASUS
   display profile.
2. Re-sense fuse Row 0 and Row 1 as zero with `DEBUGCTRL` bit 5 set. This clears
   the `DISABLE_SW_OVERRIDE` latch.
3. Set `EN_SW_OVERRIDE`, restore the shadows that must keep their values so SEC2
   and GSP stay in production mode, and write `0` to the three Gen3 disable
   shadows.
4. Apply the Gen3 XVE, XP_PL and XP3G policy, set `LnkCtl2.TLS = 3` and close
   all four gates (seven with the ASUS display profile).

The [`LPWR_PCIE` table in the ASUS RTX 2070 VBIOS](research/CMP40_DISPLAY_OUTPUT_PROBE.md#retail-asus-rtx-2070-evo-v2-software-vbios-override)
defines the link speed for each GPU power state. The NVIDIA driver uses
the same mapping with ASPM enabled or disabled.

`P8 (Gen1) <-> P5 (Gen2) <-> P3/P0 (Gen3)`

The installer also supports a manual RM request
(`NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED`, Gen2 and then Gen3). It removes the
old logon task and the `RMPcieLinkSpeed=0x5` DWORD on upgrade.
The Linux pre-driver path uses `NVreg_EnablePCIeGen3=1` and
`NVreg_RegistryDwords="RMPcieLinkSpeed=0x5"`.
The sequence never writes `FUSEWDATA` and never issues `CMD_WRITE`, so the
unlock is volatile and no fuse is programmed. Programming the fuses permanently
would need a supply circuit (`FP_FUSE_GPU`) that stock ASUS CMP 40HX boards leave
unpopulated.

The Windows FULL EFI always runs Fuse. Its standard profile uses four gates. The
[ASUS display profile](research/CMP40_DISPLAY_OUTPUT_PROBE.md) adds PDISP,
clock setup and connector routing for a single matching board.
The Linux pre-driver module retains its separate four-gate implementation and
runs it with `gen3=1`. The open-module patches do not include it. The evidence,
including the negative PCIe probes, is in
[`PCIE_GEN3_CMP40HX_RESEARCH.md`](research/PCIE_GEN3_CMP40HX_RESEARCH.md).

## RT-core unlock

The fuse-shadow stage also writes `1` to `OPT_SM_TTU_EN` (`0x021168`),
which enables the RT cores. Windows configures PCIe link speed separately. See [`rt-cores.md`](rt-cores.md).

## Resizable BAR unlock

The patch configures the required XVE registers and BAR1 size selector, then lets
the NVIDIA driver perform its normal PCI BAR resizing.

The current configuration uses selector 7, corresponding to an 8 GiB BAR1
aperture. The resulting hardware and driver state is:

```text
BAR 1: current size: 8GB
BAR1 Memory Usage
    Total : 8192 MiB
```

## Pipeline bind / MME throttle unlock

The CMP 40HX also has a separate performance restriction affecting classic
Vulkan pipeline binding. It occurs with GSP enabled and with GSP disabled on
the proprietary CPU-RM stack.

The reproduced trigger is the classic pipeline path. The shader-object binding
diagnostic did not reproduce the same delay, so this project does not claim a
global shader-execution throttle.

During initialization, NVIDIA's proprietary `libnvidia-glcore.so` queries RM
control command `0x20810107` (`NV2081_BINAPI`), which returns a two-byte policy
response (`01 01` on a stock CMP 40HX). When response byte 1 is nonzero, each
classic `vkCmdBindPipeline` path emits:

```text
NVC597_CALL_MME_MACRO(52), argument 0xf0
```

Driver `580.173.02` uses macro slot 51 for the same delay program. The selected
MME macro executes 240 iterations of:

```text
NVC597_PIPE_NOP
NVC597_WAIT_FOR_IDLE
```

The slowdown comes from repeating those two operations together inside the MME
macro; neither operation causes a comparable delay on its own. For command-level
and RM-query evidence, see
[`CMP40_GSP_PIPELINE_THROTTLE_FINDINGS.md`](research/CMP40_GSP_PIPELINE_THROTTLE_FINDINGS.md)
and
[`CMP40_NVIDIA_PATCHER_PIPELINE_CORRELATION.md`](research/CMP40_NVIDIA_PATCHER_PIPELINE_CORRELATION.md).

### Supported bypasses

Clearing response byte 1 of command `0x20810107` stops `libnvidia-glcore.so`
from emitting the delay macro at all, with no driver-specific byte offsets or
binary edits to `libnvidia-glcore.so`:

1. **Open kernel modules (`install.sh --pipeline-unlock`).** Applies
   `0005-cmp40hx-pipeline-unlock.patch` to `binapiControl_IMPL` in
   `src/nvidia/src/kernel/rmapi/binary_api.c`. For `10de:1f0b` only, it clears
   response byte 1 to `0` on successful two-byte `0x20810107` calls while
   leaving byte 0 and other GPUs untouched. Available on all five supported
   driver releases and confirmed on `620.70.06` (`01 00` response). No
   `LD_PRELOAD` or userspace wrapper is required, so 32-bit, Proton, and
   containerized applications work automatically.
2. **Proprietary Linux driver or unpatched open modules (`linux/rm_pipeline_shim/`).**
   A small `LD_PRELOAD` library intercepts `ioctl` on NVIDIA character devices
   (major `195`) and clears response byte 1 when a CMP 40HX is present and RM
   returns `01 01`. It compiles without NVIDIA kernel headers, supports both
   x86-64 and `--32bit` builds, and is confirmed on open and proprietary
   `620.70.06`. See [`linux/rm_pipeline_shim/README.md`](../linux/rm_pipeline_shim/README.md).
3. **Legacy binary patcher (`cmp_glcore_patch/`).** Modifies a local copy of
   64-bit `libnvidia-glcore.so` to replace the emitted `0xf0` loop argument with
   `0`, keeping the macro call shape intact. The patched library is never
   distributed and is loaded per process via `LD_LIBRARY_PATH` without touching
   `/usr/lib`. Runtime performance is confirmed on `610.57.04`, `615.78.08`, and
   `620.70.06`, with offline validation on `580.173.02`. See
   [`cmp_glcore_patch/README.md`](../cmp_glcore_patch/README.md).

### Limitations

- The kernel-module unlocks (`0001`-`0003`) and profiling unlock (`0004`) are
  independent of the pipeline unlock.
- The `LD_PRELOAD` shim targets Linux `x86_64` and `i386` processes and relies
  on the direct 32-byte `NV_ESC_RM_CONTROL` ioctl layout.
- The legacy `cmp_glcore_patch` binary patcher recognizes only verified 64-bit
  emitter signatures and rejects unknown layouts or 32-bit libraries. Never
  overwrite the system `/usr/lib/libnvidia-glcore.so.*`.

## Windows / UEFI implementation

The Windows path lives in [`windows/`](../windows/). Instead of patching a
kernel module, it runs an independently implemented Rust UEFI application
([`windows/efi-rust/`](../windows/efi-rust/README.md)) before Windows boots and
chainloads the OS (or returns to a parent boot manager with
`--return-to-bootloader`). Go utilities handle installation, status checks,
manual PCIe speed requests and cleanup. None of them loads a
third-party kernel driver:

- compute/Tensor unlock through the Rust FULL UEFI image (`40HXUNLK.EFI`),
  using the 960 KiB small-WPR layout tested with GSP enabled and disabled;
- opt-in experimental 8 GiB Resizable BAR relocation in the same EFI image
  (disabled by default, controlled via `\EFI\40HX\REBAR.CFG` and boot options);
- a mandatory [Fuse stage](../windows/efi-rust/README.md#fuse-stage) that
  clears the seven `OPT_SM_SPEED_SELECT_*` shadows and enables RT cores and
  PCIe Gen3 support. The ASUS RTX 2070 profile supports automatic speed
  changes. Manual requests can stop at Gen2.
- GUI, command-line, status-check, and uninstall tools in English, Russian, and
  Chinese. Windows defaults to CPU-RM on the CMP 40HX. Installation
  preserves existing GSP settings. The ASUS RTX 2070 profile offers GSP
  as a fallback for CPU-RM errors.

Like the Linux paths, this is a volatile unlock: it does not flash the VBIOS and
must be reapplied after a power cycle. Read
[`windows/README.md`](../windows/README.md) for firmware prerequisites, Secure
Boot signing, recovery, and current limitations before installing.
