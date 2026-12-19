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

**Goal.** Enable the RT cores (hardware ray tracing).

**Why this is different.** The GPU reports zero RT cores. Unlike the Tensor Cores,
which are present in full number and were only throttled before the unlock, the RT
cores are completely disabled, probably by a fuse.

**Status.** Not implemented. Feasibility is unknown: if the cores are fused off in
hardware, this may not be achievable in software at all.
