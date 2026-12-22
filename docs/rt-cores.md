# RT-core unlock

The CMP 40HX (TU106, `10de:1f0b`) reports no RT cores in stock form. The volatile
fuse-shadow stage that unlocks [PCIe Gen3](how-it-works.md#pcie-gen3-unlock)
also enables them.

## How it works

`OPT_SM_TTU_EN` (BAR0 `0x021168`) is the enable fuse for the RT cores (Tree
Traversal Unit). It reads `0` on the CMP 40HX and `1` on the sampled RTX 2060
Super / 2070 cards ([fuse comparison](research/PCIE_GEN3_CMP40HX_RESEARCH.md)).

Before the NVIDIA driver loads, the Gen3 stage clears `DISABLE_SW_OVERRIDE`, sets
`EN_SW_OVERRIDE = 1` and writes `1` to the `OPT_SM_TTU_EN` shadow, then verifies
it by readback. No fuse is programmed and the VBIOS is not flashed. The unlock
has to be applied again after a power cycle or full GPU reset.

The code is in [`core/src/gen3.rs`](../windows/efi-rust/core/src/gen3.rs)
(Windows EFI) and [`unlock.c`](../linux/preboot/kernel/unlock.c)
(`tu_unlock_gen3`, Linux).

## Enabling it

RT cores follow the Gen3 setting. There is no separate switch.

| Path | RT cores |
| --- | --- |
| Windows Rust EFI | On by default. `GEN3.CFG` set to `0`, `nogen3` or `--no-gen3` also turns RT off |
| Linux pre-driver module | Opt-in: `unlock.sh --gen3`, or `cmp40.gen3` on the kernel command line for initramfs hooks ([guide](../linux/preboot/README.md#opt-in-pcie-gen3-unlock-volatile-fuse-shadow-override)) |
| Linux open-module patches (`install.sh`) | Not included |
| Old C EFI | Not included |

## Verifying

- The EFI log line `GEN3_SHADOWS`, or the Linux kernel log line `GEN3: shadows`,
  should contain `ttu=1` (`ttu=0x1`).
- HWiNFO64 on Windows should report 34 RT cores (0 when stock), one per SM.
- Vulkan should list the ray tracing extensions below.

## Observed results

Reported from hardware testing of the unlocked card.

| Check | System | Result |
| --- | --- | --- |
| HWiNFO64 RT core count | Windows | `0` -> `34` |
| DirectX 12 Ultimate | Windows | Reported as supported |
| Previously missing Vulkan RT extensions | Windows and Linux | Present, including `VK_KHR_ray_query`, `VK_KHR_ray_tracing_position_fetch`, `VK_NV_cluster_acceleration_structure`, `VK_NV_partitioned_acceleration_structure` |
| Quake II RTX, Cyberpunk 2077 | Windows | RT performance roughly on par with RTX 2070 / 2060 Super at the same settings; within about 5%, with the GeForce cards ahead |
| 3DMark Port Royal 1.3 | Windows 11 | 5150 (23.85 FPS), [screenshot](#port-royal) |

### Port Royal

![3DMark Port Royal score of 5150 on an unlocked CMP 40HX, with GPU-Z showing device ID 10DE:1F0B](./img/port-royal-cmp40hx.png)

3DMark and GPU-Z show the card as "RTX 2060 SUPER" because of the driver used
for this test, patched with
[dartraiden/NVIDIA-patcher](https://github.com/dartraiden/NVIDIA-patcher). The
card is a CMP 40HX, as its device ID `10DE:1F0B` shows.

| Setting | Value |
| --- | --- |
| CPU | AMD Ryzen 5 5600G |
| Driver | NVIDIA 621.01 |
| PCIe link | Gen3 x16 |
| GPU boost clock | 1627 MHz (default 1650 MHz) |
| Memory clock | 1875 MHz (default 1750 MHz) |

The warning icon next to the score appears because the test system was offline.

