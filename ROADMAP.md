# Roadmap

The former items 1 to 3 are completed for the tested proprietary Linux and Windows paths.

| Completed direction | Result |
| --- | --- |
| 1. Proprietary Linux driver | Pre-driver compute unlock with GSP OFF; native 610.43.03 and 615.78.08 initialization and CUDA workloads pass. [Guide](linux/preboot/README.md). Resolves the proprietary-driver feature requested in [issue #8](https://github.com/Cyridd/cmpunlocker/issues/8). |
| 2. Windows without GSP | ZERO/FULL 960 KiB EFI initialization and FULL unlock tested on hardware. Installer installation and GSP-OFF upgrade also pass. [Report](docs/research/CPU_RM_SMALL_WPR.md). |
| 3. PCIe Gen3 | Volatile unlock: the Gen3 disable fuse shadows are cleared before the NVIDIA driver loads, then the RM moves the link from Gen2 to Gen3 (`8.0 GT/s x16`). It runs by default in the Windows Rust EFI and as an opt-in mode of the Linux pre-driver module. The result is specific to the tested VBIOS, board and drivers, and permanent fuse programming is not possible on stock boards. [Report](docs/research/PCIE_GEN3_CMP40HX_RESEARCH.md). |

Later [GSP-enabled tests](docs/results.md#gsp-enabled-on-linux-and-windows)
also confirmed compute unlock with the Linux module and the Windows Rust EFI.

GRID/vGPU was part of the original Linux request but has not been independently
validated. [A community report on GRID 19.6 / 580.178.05](docs/research/GRID_CPU_RM_REPORT.md)
now confirms compute unlock and healthy native/vGPU-manager initialization on
one Proxmox host. Gen2 remains unresolved, and guest throughput, numerical
correctness and lifecycle tests are still needed.

Remaining directions are feasibility studies, with no promised schedule.
Open an issue or discussion if you have hardware or results to contribute.

## 4. RT cores

**Status.** Unlocked by the volatile Gen3 fuse-shadow stage (Windows EFI and
Linux pre-driver module). See [`docs/rt-cores.md`](docs/rt-cores.md).

**Remaining.** Recorded game benchmarks with settings and driver versions, Linux
game testing, and sleep/resume testing.

## 5. Hardware validation and recovery

- **PCIe.** Compare Gen2 stability and Gen3 failures on the systems in
  [#46](https://github.com/Cyridd/cmpunlocker/issues/46). For OcuLink, track
  driver startup, external power and negotiated width separately from RM
  speed requests ([#52](https://github.com/Cyridd/cmpunlocker/issues/52)).
- **ASUS video outputs.** The [Windows guide](windows/README.md#experimental-asus-display-output)
  covers J1 DisplayPort and J5 DVI-D to HDMI. Test `1F06` and the second
  ROM from #51 with a monitor. Compare GSP settings with the same cable,
  input and boot sequence. Check DSC, sleep, resume and rollback.
- **Linux.** The [pre-driver display stage](linux/preboot/DISPLAY_OUTPUT.md)
  produced a 1920×1080 Wayland desktop on one ASUS CG161P REV. 2.00 using
  native J1 DisplayPort, stock `1F0B`, V19 and proprietary NVIDIA
  `620.85.02` with GSP off. Test the RTX 2070 profile, J1 DP++, J5 and
  higher refresh rates separately. Investigate the [Gen3 x8 result](docs/research/CMP40_LINUX_PROPRIETARY_DP.md#pcie-link-and-dma-validation).
  GRID guest tests remain open.

See the [hardware reports](docs/research/CMP40_DISPLAY_OUTPUT_PROBE.md#community-reports-with-1f07)
and [PCIe recovery guide](windows/README.md#driver-reset-missing-gpu-or-interrupted-request).
Issue reports reviewed on 2026-12-27.
