# CMP 40HX PCIe Gen3 research report

Status: **Volatile software PCIe Gen3 x16 unlock verified on Linux and Windows.** On the 
same system and ASUS CMP 40HX 8 GB (TU106, `10de:1f0b`, VBIOS `90.06.67.00.06`) tested with Linux
kernel `7.3.9` and proprietary NVIDIA `620.70.06`, and on Windows with NVIDIA driver `621.01`
pre-driver volatile fuse override (`cmp40_preboot` `gen3=1` on Linux and Rust FULL EFI on Windows) 
followed by RM speed selection (`NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED`, Gen2 then Gen3) reached an active
`8.0 GT/s x16` link in both CPU-RM (`NVreg_EnableGpuFirmware=0`) and GSP-ON
(`NVreg_EnableGpuFirmware=1`) modes without soldering or OTP programming.

## Software PCIe Gen3 x16 unlock (December 19, 2026)

### Mechanism

Three readable PLM gates are sufficient for the pre-driver step:
`DEBUGCTRL_PLM` (`0x0210e0`), `XVE_B_PLM` (`0x088ab4`), and `XP3G_PLM0`
(`0x08e1b0`). `FUSETIME_PLM` (`0x0210e4`) and `WDATA_PLM` (`0x0210f4`) stay
closed at L3, `FUSEWDATA` (`0x02100c`) stays `0`, and `FUSECTRL = CMD_WRITE`
(`2`) is never issued.

1. Snapshot the 960 fuse-shadow registers across `0x021100..0x021ffc`.
2. Set `NV_FUSE_DEBUGCTRL` (`0x021060`) bit 5 (`0x20`). On TU106 at stock read
   timings (`FUSETIME_RD1 = 0x00030303`, `FUSETIME_RD2 = 0x0000001e`), OTP
   reads with bit 5 set return `0x00000000`.
3. Issue `FUSECTRL = CMD_SENSE_CTRL` (`0x021000 = 3`) while `DEBUGCTRL = 0x20`,
   poll until `FUSECTRL` returns to `STATE_IDLE` (`0x40000`, about 60 us), and
   clear `DEBUGCTRL` back to `0`. This re-senses only Row 0 and Row 1 as zero,
   which clears the silicon `DISABLE_SW_OVERRIDE` latch while leaving the rest
   of the fuse array and fuseless-fuse shift chain untouched (`DEVIDA/B`,
   `GPC`, `FBP`, `TPC`).
4. Set `EN_SW_OVERRIDE = 1` (`0x021040 = 1`), restore every non-masked Row-0
   shadow register from the pre-sense snapshot, and write `0` to the three
   Gen3 disable shadows: `OPT_DISABLE_GEN3_SPEED` (`0x021250`),
   `OPT_PCIE_BOOT_GEN23_DISABLE` (`0x02157c`), and
   `OPT_PCIE_BOOT_GEN3_DISABLE` (`0x021580`).
5. Apply the Gen3 XVE, XP_PL, and XP3G policy (`0x088610`, `0x08841c`,
   `0x08e120 = 0`, `0x08e110 = 1`, `0x08c2c0`, `0x08c040`, `0x08c1c0`), set
   `LnkCtl2.TLS = 3`, and close the three PLM gates (`0x0210e0`, `0x088ab4`,
   `0x08e1b0`).

Both `EN_SW_OVERRIDE = 1` and `DISABLE_SW_OVERRIDE = 0` must stay active.
Clearing `EN_SW_OVERRIDE` back to `0` or running a normal `CMD_SENSE_CTRL`
immediately reverts `0x021250`, `0x02157c`, and `0x021580` to `1` and drops
`LnkCap` back to Gen1 (`0x00453d01`).

### Row-0 shadow restore and falcon production mode

Zeroing Row 0 (`0x001fd63d`) flips `SCP_CTL_STAT` bit 20 (`DEBUG_MODE`) from
`0` to `1` on SEC2 (`0x00840408`: `0x2` to `0x100002`) and GSP (`0x00110408`:
`0x0` to `0x100000`). Without restoring the Row-0 debug-disable shadows,
proprietary NVIDIA `620.70.06` fails `gpuStateLoad` with
`RmInitAdapter failed! (0x25:0xffff:1834)` and `SEC2_MAILBOX0 = 0x11`.

Scanning all 960 dwords in `0x021100..0x021ffc` before and after
`DEBUGCTRL = 0x20` plus `CMD_SENSE_CTRL` isolated 21 changed offsets:

- Eight security shadows that drop from `1` to `0` and restore cleanly under
  `EN_SW_OVERRIDE = 1`: `0x21410` (`SECURE_PRI_SRC_ISO_EN`), `0x21434`
  (`PRIV_SEC_EN`), `0x2163c` (`SECURE_SECENG_DEBUG_DIS`), `0x21640`
  (`SECURE_PMU_DEBUG_DIS`), `0x21644` (`SECURE_NVDEC_DEBUG_DIS`), `0x216fc`
  (`SECURE_MINION_DEBUG_DIS`), `0x2174c` (`SECURE_GSP_DEBUG_DIS`), and
  `0x21778`. Restoring these returns SEC2 (`0x2`) and GSP (`0x0`) to
  production mode (`DEBUG_MODE = 0`).
- Seven PLM read-blocked offsets (`0x21178`, `0x212d4`, `0x214a8`, `0x214ac`,
  `0x214b0`, `0x21578`, `0x21e08`) that read `0xbadf510c` when `PRIV_SEC_EN`
  is `1` and return to `0xbadf510c` once `PRIV_SEC_EN` is restored.
- Four registers (`0x21210`, `0x21214`, `0x2121c`, `0x21238`) that read
  `0xffffffff` under stock `PRIVKEY_ACC_DIS` (`0x21324 = 0x4`) and
  `SFK_ACC_DIS` (`0x215a8 = 0x1`), then expose their hardware values once
  Row 0 is zeroed. Writing `0xffffffff` back to those four registers under
  `EN_SW_OVERRIDE = 1` corrupts them and causes `RmInitAdapter` to fail with
  `SEC2_MAILBOX0 = 0x31`. Skipping `pre[i] == 0xffffffff` and `0xbadf*` leaves
  them intact and allows `nvidia` to initialize cleanly.
- Two non-overridable Row-0 shadows (`0x21324` and `0x215a8`) that stay `0`
  while Row 0 is zeroed.

### Live driver and bandwidth verification

After the pre-driver sequence closes all three PLM gates, the endpoint
advertises `LCAP = 0x00453d03` (`8.0 GT/s x16`), `LCAP2 = 0x0000000e`
(`2.5-8 GT/s`), and `VSEC_DEVICE = 0x00001801` (`NV_GEN3_PCIE` bit 12 and
`NV_GEN2_PCIE` bit 0 both set).

Loading proprietary NVIDIA `620.70.06` without Gen3 registry flags caused RM
to clamp `LnkCap` back to `5.0 GT/s`. Loading `nvidia` with
`NVreg_EnablePCIeGen3=1` and `NVreg_RegistryDwords="RMPcieLinkSpeed=0x5"`
preserved `LnkCap = 8GT/s` and `LnkCap2 = 2.5-8GT/s`, with the link idling at
Gen1 (`2.5 GT/s`, `nvidia-smi` reporting `Max: 3`, `Current: 1`). External
upstream `Retrain Link` remained at Gen1 (`0x1101`).

Issuing `NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED` (`0x20801805`) through
`/dev/nvidiactl` with speed `2` (5.0 GT/s) followed by speed `3` (8.0 GT/s)
returned `NV_OK` (`0x0`) on both calls and trained the link to Gen3 x16 with
hardware equalization (`LnkSta: Speed 8GT/s, Width x16`,
`LnkSta2: Current De-emphasis Level: -3.5dB, EqualizationComplete+ EqualizationPhase1+`).

| Driver mode (`620.70.06`) | Active link | Pinned H2D (256 MiB x 20) | Pinned D2H (256 MiB x 20) | 256 MiB integrity | Replays / AER / Xid |
| --- | --- | --- | --- | --- | --- |
| Baseline Gen1 (before `SET_PCIE_SPEED`) | `2.5 GT/s x16` | `3.45 GB/s` | `3.39 GB/s` | PASS | `0 / 0 / 0` |
| CPU-RM (`NVreg_EnableGpuFirmware=0`) | `8.0 GT/s x16` | `12.47 GB/s` | `13.17 GB/s` | PASS | `0 / 0 / 0` |
| GSP-ON (`NVreg_EnableGpuFirmware=1`) | `8.0 GT/s x16` | `11.62 GB/s` | `13.18 GB/s` | PASS | `0 / 0 / 0` |

In both modes the link stayed at Gen3 (`Current: 3`, `Device Current: 3`)
after returning from P0 to P8 idle. No runtime `cmp40_preboot` policy rewrite
was required after driver load.

## Extended volatile fuse-shadow unlocks (December 24, 2026)

Adding a fourth PLM gate, `NV_FUSE_FLOORSWEEP_PRIV_LEVEL_MASK` (`0x0210dc`,
closed at `0xffffff8f`), to the same Booter L3 payload (`4-gate` SHA-256
`a5d1baafc80287aa6ec13ea3fe8cf8a76b1b5b7d0fc504909cf7791426c70878`) opens the
floorsweep shadow registers while `EN_SW_OVERRIDE = 1` is active. All tests
below ran on the same ASUS CMP 40HX (`10de:1f0b`, VBIOS `90.06.67.00.06`) with
Linux `7.3.9` and proprietary NVIDIA `620.70.06`, with `FUSE_WDATA = 0` and no
OTP writes.

### Non-defective +2 SM unlock (34 SM to 36 SM / 2304 CUDA cores)

Across the 16 sampled CMP 40HX dumps in
[bkfuc1234/tu106-and-tu116-fuse-map](https://github.com/bkfuc1234/tu106-and-tu116-fuse-map)
(accessed 2026-12-24), 14 dies disable `GPC0.TPC0` (`0x021760 = 0x1`) with
`OPT_TPC_GPC0..2_DEFECTIVE = 0` and `OPT_TPC_GPC0..2_DISABLE_CP = 0` (SKU
binning rather than hardware defects). Two dies (#03 `GPC2.TPC4`, #05
`GPC0.TPC1`) set the matching `DEFECTIVE` and `DISABLE_CP` bits.

With `0x0210dc` open and `EN_SW_OVERRIDE = 1`, masking each GPC disable shadow
to `safe = opt_dis & (defective | disable_cp)` preserves defective TPCs and
clears only binned TPCs (`0x021760`, `0x021764`, `0x021768`, plus `CTRL_OPT`
at `0x021838..0x021840`). On the test card:

- `OPT_TPC_GPC0_DISABLE` (`0x021760`), `STATUS_OPT_TPC_GPC0` (`0x021c38`), and
  `PTOP_FS_STATUS` (`0x022470`) all transitioned from `0x1` to `0x0` and stayed
  `0x0` after closing `0x0210dc` (`0xffffffef`).
- Proprietary NVIDIA `620.70.06` initialized cleanly in both CPU-RM and GSP-ON
  modes with PCIe Gen3 x16 active and reported 36 SMs (2304 CUDA cores).
- A CUDA FP32 FMA verification kernel (`3600` blocks x `256` threads, `2000`
  iterations per thread) recording `%smid` executed 99 to 101 blocks on every
  SM from `SM 0` through `SM 35` (`active_sms=36/36`, `mismatches=0`, zero Xid
  and zero AER errors).

### Optional automatic PCI Device ID swap (`0x1f07` / `0x1f06`)

`OPT_PCIE_DEVIDA` (`0x0214d8`), `OPT_PCIE_DEVIDB` (`0x02156c`), and
`OPT_DEVID_SW_OVERRIDE_DIS` (`0x021584`) sit under `NV_FUSE_OPT_PRIV_LEVEL_MASK`
(`0x0210fc = 0xffffffff`) and are writable at L0 once `EN_SW_OVERRIDE = 1`:

- Writing `0x0214d8` immediately updates hardware `NV_XVE_ID` (`0x088000`) and
  PCI configuration space offset `0x00`.
- Leaving `OPT_DEVID_SW_OVERRIDE_DIS` (`0x021584`) at `1` while changing
  `DEVIDA/B` causes NVIDIA `620.70.06` to fail initialization with
  `RmInitAdapter failed! (0x31:0x40:3071)`. Clearing `0x021584 = 0` before
  writing `DEVIDA/B` resolves the failure.
- Both `0x1f06`/`0x1f46` (RTX 2060 SUPER, for 34 SM dies) and `0x1f07`/`0x1f47`
  (RTX 2070, for unlocked 36 SM dies) initialized cleanly with stock VBIOS
  `90.06.67.00.06` in CPU-RM and GSP-ON modes, passing PCIe Gen3 x16, CUDA
  36-SM verification, Vulkan (`deviceID = 0x1f06` / `0x1f07`), and `ffmpeg`
  NVENC (`h264_nvenc`, `hevc_nvenc`) with zero Xid or AER errors.
- PCI class code `NV_XVE_REV_ID` (`0x088008`) remains `0x030200a1` (3D
  controller, `CC_0302`), which allows Windows tooling to distinguish a
  DEVID-swapped CMP 40HX from a retail VGA GeForce card (`CC_0300`).

### Negative probes: Display Engine and L0 feature fuses

- **Display Engine (`0x02137c`, `0x02124c`, `0x0215d8`, `0x021804`):** With
  `0x0210dc` open and `EN_SW_OVERRIDE = 1`, zeroing all four registers clears
  `STATUS_OPT_DISPLAY` (`0x021c04`: `1` to `0`) and `STATUS_OPT_DISP_HEAD`
  (`0x021c08`: `0xf` to `0x0`). Loading NVIDIA `620.70.06` with the stock
  displayless CMP 40HX VBIOS (`90.06.67.00.06`) then fails with
  `RmInitAdapter failed! (0x22:0x40:1129)`. Display Engine enable is therefore
  excluded from production unlock paths.
- **L0 feature fuses (`OPT_VGX_EN` `0x021510`, `OPT_OPENGL_EN` `0x021200`,
  `OPT_ECC_EN` `0x021228`):** All three accept writes of `1` at L0 under
  `EN_SW_OVERRIDE = 1` without breaking `nvidia` initialization, but had no
  visible effect under consumer driver `620.70.06` with `0x1f07` (`nvidia-smi`
  continued to report `Virtualization Mode: None` and `ECC features not
  supported`).

### Negative probes ruled out before the Row-0 sense bypass

Earlier reversible L3 tests on the same TU106 card confirmed that these
alternatives do not unlock Gen3:

- Writing `0x021250`, `0x02157c`, or `0x021580` from Booter L3 while
  `DISABLE_SW_OVERRIDE = 1` leaves the shadows at `1`.
- Sweeping all 16 values of `NV_XVE_FUSE_OVERRIDE[3:0]` (`0x08872c`) with
  `XVE_B_PLM` and `XP3G_PLM0` open and `XP3G_OVR0..3 = 0xf` caps capability at
  Gen2 (`0x2, 0x6, 0xa, 0xe` give `0x00453d02`; all other values give Gen1).
- Scanning `0x088000..0x088ffc`, `0x08c000..0x08cffc`, and
  `0x08e000..0x08effc` found zero additional closed PCIe PLM gates.
- Setting `DEBUGCTRL.SKIP_RECORDS` (`0x80`) with `PRIV2INTFC = 1` skips the
  FF shift phase (`shift_low = 0`), but shift-chain flip-flops keep their
  previous values.
- Setting `DEBUGCTRL.RWL` (`0x02`) during `CMD_SENSE_CTRL` or `PRIV2INTFC`
  does not redirect hardware control-row resensing.
- Shortening `FUSETIME_RD1` and `FUSETIME_RD2` to non-zero values (with
  `MARGIN_READ` and `PMARGIN0/1`) produced zero Row 0/1 bit drops; setting
  `FUSETIME_RD2 = 0` wrapped the 16-bit read counter and timed out.

## Fuse array, RIR, VBIOS and driver findings (December 18, 2026)

A full read-only 256-row fuse dump (`FUSECTRL = CMD_READ`, two passes with
`pass_diff = 0`, `PMC_BOOT_0 = 0x166000a1`) on the test CMP 40HX was compared
against 16 CMP 40HX (`10de:1f0b`), 3 RTX 2060 Super (`10de:1f06`), 5 RTX 2070
(`10de:1f02`, `10de:1f07`) and 1 CMP 30HX (`10de:2189`, TU116) dumps from
[bkfuc1234/tu106-and-tu116-fuse-map](https://github.com/bkfuc1234/tu106-and-tu116-fuse-map) (accessed 2026-12-18).
Register names follow the `-0x7FF000` shift from the GA102 map in [Aubrey3281/90hx-vfi/artifacts/maps/ga102_fuse_map.json](https://github.com/Aubrey3281/90hx-vfi/blob/332fac4c6931f512113b477a8d4821c473d61c21/artifacts/maps/ga102_fuse_map.json),
(accessed 2026-12-18).

### TU106 fuse-array comparison (24 TU106 dies and 1 TU116 die)

| BAR0 offset | Register name (`-0x7FF000` map) | CMP 40HX (16/16) | RTX 2060S/2070 (8/8) | CMP 30HX (TU116) | Fuse-array location |
| --- | --- | --- | --- | --- | --- |
| `0x021250` | `OPT_DISABLE_GEN3_SPEED` | `1` | `0` | `1` | FF `chain=2, block=29, bit 0` (`0x0001`, bit 464; `-3` bits on TU116) |
| `0x02157c` | `OPT_PCIE_BOOT_GEN23_DISABLE` | `1` | `0` | `1` | FF `chain=2, block=61, bits 1:0` (`0x0003`, bits 976..977; `-3` bits on TU116) |
| `0x021580` | `OPT_PCIE_BOOT_GEN3_DISABLE` | `1` | `0` | `1` | Same FF record as `0x02157c` (`chain=2, block=61, bits 1:0`) |
| `0x0214d8` / `0x02156c` | `OPT_PCIE_DEVIDA` / `DEVIDB` | `0x1f0b` / `0x1f4b` | `0x1f02/06/07` (+`0x40`) | `0x2189` / `0x21c9` | FF `chain=2, blocks 26..28` (bits 425..456; `-3` bits on TU116) |
| `0x0217d4..ec` | `OPT_SM_SPEED_SELECT_*` (7 fields) | `6` on all 7 | `0` or `1` | `6` on all 7 | FF `chain=2, blocks 78[15], 79, 80[2:0]` |
| `0x0212a0` | `OPT_FUSE_UCODE_ROM_FLASH_REV` | `5` | `4` (2060S) / `2` (2070) | `5` | FF `chain=2, block=81, bits 7:4` |
| `0x02137c` | `OPT_DISPLAY_DISABLE` | `1` | `0` | `1` | FF `chain=1, block=2, bit 8` (`0x0100`) |
| `0x02124c` | `OPT_DISPLAY_DISABLE_CP` | `1` (12 dies), `0` (4 dies) | `0` | `1` | FF `chain=2, block=23, bit 1` (`0x0002`, exact 16/16 match) |
| `0x0215d8` | `OPT_DISPLAY_DEFECTIVE` | `1` | `0` | `1` | OTP `row 26/27, bit 18` (`0x00040000`) |
| `0x021168` | `OPT_SM_TTU_EN` | `0` | `1` | `0` | OTP `row 2/3, bit 21` (`0x00200000`) |
| `0x021184` | `OPT_FUSE_UCODE_SEC2_REV` | `3` | `2` | `2` | OTP `row 4/5, bit 1` (`0x00000002`) |

> `OPT_SM_TTU_EN` is the RT-core enable fuse (Tree Traversal Unit).
 
All three PCIe Gen3 disable fuses (`0x021250`, `0x02157c`, `0x021580`) are
stored only in the appendable fuseless-fuse (FF) pool (`chain=2, block=29` and
`block=61`). No OTP `*_DEFECTIVE` fuse applies to PCIe speed, and the IFF pool
(rows `177..255`, `0x021050 = 0x00ff00b1`) has zero differences across all 16
CMP 40HX and 8 GeForce TU106 cards. Every sampled CMP 40HX has 41 to 44 blank
spare rows in the FF pool (42 blank rows, `135..176`, on the test card). In
Turing's 16-bit FF encoding, later records replace an earlier `(chain, block)`
value ([physicsdolphin/nv-uefi-unlocker/docs/fuserow-ff-grammar](https://github.com/physicsdolphin/nv-uefi-unlocker/blob/main/docs/fuserow-ff-grammar.md), accessed 2026-12-18).

### Reversible L0 register tests

Live BAR0 tests on the test CMP 40HX (every modified register restored and
verified by readback) established four host-level limits:

- Writing `1` to `0x021040` (`EN_SW_OVERRIDE`) latched, but writing `0` to
  `0x021250` and `0x021580` left both registers at `1`. The silicon
  `DISABLE_SW_OVERRIDE` fuse blocks host shadow overrides.
- `NV_XVE_FUSE_OVERRIDE` (`0x08872c`) has four writable bits (`[3:0]`).
  Setting bit 1 raised `LNKCAP` (`0x088084`) to Gen2 (`0x00453d02`), `LNKCAP2`
  (`0x0880a4`) to `0x06`, and `0x08860c[0]` (`NV_GEN2_PCIE`) to `1`, while
  `0x08860c[12]` (`NV_GEN3_PCIE`) stayed `0` across every tested value.
- Combining `0x08872c` with `NV_XVE_PRIV_MISC_1` (`0x08841c = 0x60b4ad00`,
  enabling Gen2 and Gen3 protocol and 8.0 GT/s speed overrides) and the RTX
  2060 Super devinit PCIe register set (`0x88610`, `0x88708`, `0x88dcc`,
  `0x8c040`, `0x8c1c0`, `0x8c2c0`, `0x8c300`) left `LNKCAP` capped at Gen2.
- `0x088050` (`0x00000002`) mirrors PCI configuration space offset `0x50`
  (verified with `lspci -xxx`), and `0x088610` (`0x00000001`) mirrors extended
  configuration space offset `0x610` (`NV_XVE_VSEC_HIERARCHY`, verified with
  `setpci 610.l`). Neither offset is a Gen3 speed lock.

### Read-only L3 audit (`mode=l3_audit`), fuse PLMs and RIR state

Read-only BAR0 inspection on the test CMP 40HX identified all 11 visible fuse
PLMs (`0x0210d4..0x0210fc`): `0x0210d4/e8/ec/f0 = 0xfffffffc`,
`0x0210d8/dc/e0/e4/f4 = 0xffffff8f`, and `0x0210f8/fc = 0xffffffff`.
`0x0210e0` is `DEBUGCTRL_PLM` and `0x0210f4` is `WDATA_PLM`.

Running `cmp40_preboot` in `mode=l3_audit` on a cold-booted, unbound CMP 40HX
produced these observations:

- Opening three readable gates (`0x0210e0`, `0x088ab4`, `0x08e1b0`) completed
  Booter execution cleanly (`halted=1`, `mailbox=0x0:0x0`). An earlier 11-gate
  attempt that wrote `0x00088fe8` (an Ampere/Ada XVE PLM offset) aborted
  Booter with `mailbox0=0x15` after opening only the first two gates; those
  non-Turing PLM addresses are unsafe on TU106.
- With `0x0210e0` open, `DEBUGCTRL.RWL` (`0x021060 = 0x2`) latched from L0.
  Reading all 8 RIR rows twice (rows `0..7` ascending, then `7..0` descending)
  returned `0x00000000` for every row with `pass_diff = 0`. `FUSEWDATA` stayed
  `0`, `DEBUGCTRL` and `FUSEADDR` were restored, and L0 write permission
  (`0x10`) was cleared in all three masks (`0x0210e0` and `0x088ab4` restored
  to `0xffffffef`; `0x08e1b0` read back `0xffffffef` after writing
  `0xffffff8f`).
- Even with `0x0210e0` open and `0x0210f8`/`0x0210fc` at `0xffffffff`, the
  entire range `0x021070..0x0210d0` returned `0xbadf5040`. The GA10x status
  registers (`0x021078..0x021088`) do not decode as L0-readable words on TU106.
- Security and burn-gate shadows on the test card read `0x021314 = 0` (GA102
  SBFE offset), `0x022108 = 0xbadf1100` (GA100 SBFE offset), `0x0213f0 = 0`
  (`OPT_FEATURE_FUSES_OVERRIDE_DISABLE`), `0x0215b4 = 0`
  (`OPT_SECURE_FUSE_CTRL_WR_SECURE`), and `0x02148c = 1`
  (`OPT_SECURE_FUSE_WDATA_WR_SECURE`, matching `0x0210f4 = 0xffffff8f`).
- Row 0 and Row 1 read `0x001fd63d` across all 25 inspected Turing cards.
  Because `DISABLE_SW_OVERRIDE` is at Row 0 bit 5 on GA100 (`0x53557c3d`) and
  at bit 2 on GA102 (`0x09aabd17`), and both bits are set in `0x001fd63d`, the
  exact Turing bit coordinate and the Turing RIR record encoding remain
  unverified without a non-zero factory Turing RIR dump.

### VBIOS GPIO, devinit, `LPWR_PCIE` and driver 620.70.06 audit

Comparing the CMP 40HX VBIOS (`90.06.67.00.06`) against an ASUS RTX 2060 Super
VBIOS (`90.06.44.00.C1`) and checking driver `620.70.06` narrowed the
remaining software and board questions:

- Both VBIOS DCB 4.1 GPIO tables define `GPIO26` identically (`func = 0xd0`,
  `info = 0x0000d01a`, `ext = 0x014f`). On the live CMP 40HX,
  `NV_PMGR_GPIO_OUTPUT_CNTL[26]` (`0x00d678`) reads `0x00000070`. The ASUS
  CG161P boardview netlist in
  [tinhnguyenxuan/ASUS-CMP40HX-TU106-Reverse-Engineering](https://github.com/tinhnguyenxuan/ASUS-CMP40HX-TU106-Reverse-Engineering/blob/main/evidence/original/CMP40HX_INDEPENDENT_REVIEW/input/ASTRA_CMP40HX_HANDOFF/01_BOARDVIEW/d3_pcb_chains.json), accessed 2026-12-18) connects GPU ball `BE7` to
  `GPIO26_FP_FUSE` (`R274` to `GND`) and ball `BD14` to `FP_FUSE_GPU` (`C181`
  to `GND`). On a reference TU106 netlist
  ([Lightiam/tapeout_07/08_fab_release/netlist/msi_reference/msi_rtx2070_netlist.csv](https://github.com/Lightiam/tapeout_07/08_fab_release/netlist/msi_reference/msi_rtx2070_netlist.csv]), accessed
  2026-12-18), a 6-pin load switch (`U518`) gates `1V8_AON` onto `FP_FUSE_GPU`
  when `GPIO26_FP_FUSE` is asserted. Physical inspection of the test ASUS CMP
  40HX PCB (and six additional ASUS CMP 40HX boards shown in public teardowns)
  found both `C181` and `R274` unpopulated (`DNP`/`NO_STUFF`). The external
  `FP_FUSE_GPU` (`VQPS`) programming supply circuit is omitted on stock retail
  boards, which blocks software-only fuse programming without a hardware
  modification. All other functional GPIO differences between the two ROMs are the five display HPD lines (`14, 17, 18, 24, 27`).
- The VBIOS PCIe devinit script (`BIT 'I'`) and its `SUB_DIRECT` subroutine
  contain identical `0x0008c040` Gen2 and Gen3 speed-selection branches and
  identical condition checks on `0x00001404`, `0x00088088` and `0x0008c040` in
  both ROMs (condition indices differ by 4 because the CMP condition table has
  four extra earlier entries). The only write difference in the script is
  `0x00088610` (`0x1` vs `0x1001`).
- In `BIT 'P'`, `LPWR_IDX (+0x74)` and `LPWR_PCIE_PLAT (+0x7c)` match
  byte-for-byte between the two ROMs. In `LPWR_PCIE (+0x78, 5 entries of 12
  bytes)`, every entry matches except byte 8: `0xFB` on CMP 40HX versus `0xF8`
  on RTX 2060 Super (bits `1:0` set vs cleared). No public schema documents
  byte 8 of the 12-byte `LPWR_PCIE` entry. It cannot cause the pre-driver Gen1
  `LNKCAP` clamp, but it remains a candidate to check if the driver ever caps
  P-state link speed after the fuses are cleared.
- Upstream [open-gpu-kernel-modules-620.70.06](https://github.com/NVIDIA/open-gpu-kernel-modules/tree/620.70.06) contains no `0x1f0b` PCIe speed
  cap and exposes `NVreg_EnablePCIeGen3=1` (`RMPcieLinkSpeed`). In proprietary
  `nv-kernel.o_binary` (`620.70.06`), the 1521-entry SKU-flags table at
  `0x055c3220..0x055cc0b8` assigns `0x00000440` to `0x1e09` (CMP 50HX),
  `0x1f0b` (CMP 40HX) and `0x2189` (CMP 30HX), matching the headless feature
  set in `supported-gpus.json`. Closed-source RM and GSP-RM binaries were not
  exhaustively traced, so an undocumented runtime check cannot be ruled out
  from static tables alone.

## Fuse, VBIOS and GC6 findings (October 19–23, 2026)

Offline analysis of the 615.78.08 GSP and host RM identifies these TU106
read-side conditions:

| BAR0 offset | Observed RM use |
| --- | --- |
| `0x21250[0]` | BIF Gen3 veto when set |
| `0x2157c[0]` | CMP SKU classification and a conditional BIF full-word write request |
| `0x21580[0]` | CMP SKU classification together with `0x2157c[0]` |

The corresponding GA100 Gen3/CMP pair is `0x820250/0x820580`, but a shared
read-side role does not establish a portable write sequence. The recovered
software filter is `bIsFmodel`, a simulation-mode field. It does not identify
the hardware override-enable gate. Several GA100 writer callbacks instead
select zero-return stubs or different functions on TU106. The cached CMP
classification is exported through NVKV branding key `0x1000`, bit 8;
changing a host query alone does not rewrite that firmware state.

During the October 21 test on the B550 host with driver 615.78.08, a read-only
diagnostic add-on recorded all three words as `0x00000001` at each of four
bootstrap points: before local FWSEC, after FWSEC, after compute unlock and
after GSP initialization. All 12 reads were valid. The boot log contained
no NVIDIA Xid, PCIe AER or GPU-loss errors, and a later snapshot retained
Gen2 x16, 8192 MiB FB/BAR1 and zero PCIe replay counters. These host reads
support the Gen3-veto interpretation but do not trace GSP logical reads or
prove fuse-shadow writability. The first phase was after earlier driver/POST
actions, rather than immediately after hardware reset.


The reviewed CMP and RTX 2060 Super BIT V tables share 15 register records
and 16 fields; CMP adds ID 23 at `0x214ac[11:0]`. They contain none of the
three offsets above. Both devinit streams include a guarded zero-write to
`0x21040`, conditional on bit 0 already being zero. TU106's address-remapping
callback keeps that address unchanged. The devinit pre-write list uses
`(word & mask) | value`; the distinct Graphics override list uses tagged
addresses and `(old & ~mask) | value`. Its discovery did not recover the
producer of the devinit preserve masks or an override-enable sequence.

The GC6 investigation connects register/value stream capture to MemorySystem,
conversion into record 10, preparation/upload through the PGC6 aperture and
PMU firmware loading. TU106 and GA100 select different capture callbacks.
BIT `p` application `0x82` supplies preparation payloads, while application
`0x83` reaches PMU bootstrap/STARTCPU and completion. The primary ROM IFR
loader selects FWSEC images; shared CMP/RTX loader bytes do not identify the
secure record-10 interpreter. Hardware execution, live ownership/order,
override acceptance and preservation of the `_CP` fuse-shadow values remain
unverified. The selector, filter and stream audits were offline observations,
without a GC6 transition or a demonstrated Gen3 unlock.

The CMP170HX method remains a research lead: it changes fuse-visible values
before RM/GSP consumes them, then requests Gen1 → Gen2 → Gen3 through
`NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED` (`0x20801805`). The public 610/615 SDK
uses generation codes `1/2/3` for that request. `RMPcieLinkSpeed=5` enables
both Gen2 and Gen3 fields, whereas the earlier value `4` selected only Gen3.
Neither difference resolves TU106's override gate, protected-shadow retention
or sampling time. GA100 fuse addresses and permanent RIR repair procedures
cannot be assumed valid for TU106.


## Scope and test systems

The target was an ASUS CMP 40HX 8 GB (`10de:1f0b`, subsystem `1043:8804`)
with VBIOS `90.06.67.00.06` and NVIDIA open kernel modules `610.57.04`.
The compute unlock, 8 GiB ReBAR unlock and ordinary Gen2 retrain were already
working before this investigation.

Two host configurations were relevant:

- AMD Ryzen 5 5600G / MSI MPG B550 Gaming Plus: the normal Gen2 path is
  healthy; an experimental Link Disable sequence left the card with POST-like
  fan speed and made `nvidia-smi` lose the GPU.
- Intel Core i3-12100F / MSI MAG B660M MORTAR MAX DDR4 (Alder Lake): the
  upstream port accepted a Gen2 target, and a manual Link Disable sequence
  reached a real Gen2 x16 link, but the live GSP/RM device detached afterward.

The Alder Lake result is important because it separates root-port behavior
from the endpoint capability problem. The upstream port can accept the
requested speed; the CMP endpoint is the side that refuses to advertise Gen3.

## PCIe status values used in this report

The low speed field in the PCIe link status values is the negotiated speed:

| Value | Meaning |
|---|---|
| `0x1` (`LnkSta` shown as `1101`) | Gen1, x16 |
| `0x2` (`LnkSta` shown as `1102`) | Gen2, x16 |
| `0x3` | Gen3 target/status code |

Therefore `status=1102` is a successful Gen2 x16 link status. It is not a
generic retrain handshake code and does not by itself prove that RM/GSP stayed
healthy after a link-disconnect experiment.

## Experimental path

The experiments were kept opt-in through the NVIDIA `RMPcieLinkSpeed`
registry value. The Gen3 candidate path was entered only when the value's
Gen3 selector was requested; the default path remained the known-good Gen2
policy and normal upstream `Retrain Link` operation.

The source-level experiments progressed in this order:

1. Add Gen3/Gen2 automatic selection and a Gen2 fallback.
2. Gate the probe on both endpoint and upstream `LnkCap`/`LnkCap2`.
3. Add readback of the GSP policy registers and the PCI capability mirrors.
4. Match the stock write ordering (`LC2`, physical-link rate, CYA, link
   configuration).
5. Test the endpoint capability shadow and several XVE policy/gate registers.
6. Correct the `LnkCap2` speed-vector mask.
7. Trace writes immediately before the stock Booter and test the earliest
   writable-looking gate.

The corrected PCIe speed vector is important. The individual capability bits
are `0x02` (Gen1), `0x04` (Gen2), and `0x08` (Gen3). A continuous Gen1+Gen2+
Gen3 vector is therefore `0x0e`; the earlier diagnostic request `0x0a`
accidentally omitted Gen2 and was discarded. Fixing that mask did not change
the endpoint's final behavior.

## Earliest observed endpoint state

The pre-Booter trace was taken before the stock GSP Booter load, while the
compute unlock was active:

```text
CMP40_PCIE_AUTO_V1: PRE_BOOTER_CAP
  LCAP=00453d01 LCAP2=00000002 LC2=00000001 LNKSTA=11010140
  XVE2241C=00000081 XVE88708=0987e0ed XVE88050=00000002
  XVE88DCC=80000007 CFG=80045800 PL=00120036
  CYA=068711b3 LTSSM=00000000
```

At this point the endpoint already advertises only Gen1:

- `LCAP=...01`: maximum link speed Gen1;
- `LCAP2=...02`: only the Gen1 speed bit;
- `LC2=...01`: Gen1 target;
- `LNKSTA=...1101`: current Gen1 x16 state.

This is earlier than the host-side retrain and earlier than the final RM/GSP
policy callback. It rules out a simple retrain delay as the cause of the
missing Gen3 capability.

## Capability-shadow write tests

The runtime diagnostic attempted to create the Gen3 capability state expected
by a normal Turing endpoint. The trace immediately after the writes was:

```text
CAP_TRACE phase=after_xve_writes
  LCAP=00453d01 LCAP2=00000002 LC2=00000001
CAP_TRACE phase=after_lcap_write
  LCAP=00453d01 LCAP2=00000002 LC2=00000001
CAP_TRACE phase=after_lcap2_write
  LCAP=00453d01 LCAP2=00000002 LC2=00000001
```

The internal mirrors are at these BAR0 offsets:

| Register | BAR0 offset | Observed behavior |
|---|---:|---|
| `LCAP` (Link Capabilities) | `0x88084` | Read-only in this path |
| `LNKSTA` / control-status mirror | `0x88088` | Status/control related |
| `LCAP2` (supported speed vector) | `0x880a4` | Read-only in this path |
| `LC2` (Link Control 2 / target) | `0x880a8` | Writable target field |

Direct writes to `LCAP` and `LCAP2` were ignored. `LC2` could be changed,
but changing the target field did not create a Gen3 capability or train a
Gen3 link.

## Policy mismatch evidence

With the corrected `0x0e` Gen3 vector, the policy callback still reported a
canonicalized Gen2 endpoint. The two values separated by `/` are the observed
value and the requested value:

```text
POLICY_MISMATCH phase=post-booter mode=Gen3
  OVR=00000001/00000004 VAL=00000000/00200000 HIER=00000001
  PRIV=20340500/20340500 CYA=060711b2/060711b2
  CFG=800c5800/800c5800 PL=00130036/00130036
  XVE2241C=00000081/00000081 XVE88708=0987e1ed/0987e1ed
  XVE88050=00000002/00000000 XVE88DCC=00000007/00000007
  LCAP=00453d02/00453d03 LCAP2=00000006/0000000e
  LC2=00000002/00000003 LTSSM=00000006
```

The same mismatch occurred again at `gsp-ready`. The endpoint accepted the
policy changes that are writable, but canonicalized the capability state to:

- `LCAP=...02`: Gen2 maximum;
- `LCAP2=...06`: Gen1+Gen2 only;
- `LC2=...02`: Gen2 target.

The normal fallback then retrained successfully:

```text
CMP40_PCIE_AUTO_V1: RETRAIN_PASS mode=Gen2 status=1102 attempt=1
```

The final system state was healthy (`nvidia-smi` worked) and showed a real
5.0 GT/s x16 link.

On the AMD test host the upstream bridge reported Gen3 support while the CMP
endpoint reported only Gen2 (`GPU=2GT/s cap2=06`, `UP=3GT/s cap2=0e`). The
automatic policy correctly treated this as Gen2-only instead of issuing an
unsafe Gen3 request.

The Alder Lake userspace experiments also ruled out several lower-level
training hypotheses. For both tested de-emphasis settings (`-3.5 dB` and
`-6.0 dB`), the endpoint stayed at Gen1 and immediately restored
`LnkCtl2.Target Link Speed` to 2.5 GT/s. No AER, `RxErr`, `BadDLLP` or Replay
errors appeared. These tests do not prove that every reference-clock issue is
impossible, but they do show that de-emphasis or ordinary link-training
timing was not the limiting factor in this card.

## XVE gate tests

The diagnostic path tested the private values most strongly suggested by the
CMP initialization sequence:

| BAR0 register | Test result |
|---|---|
| `0x2241c` | Requested policy bit read back correctly |
| `0x88708` | Requested Gen3-related value read back correctly |
| `0x88050` | CMP value remained `0x00000002`; a pre-Booter write of `0` was rejected |
| `0x88dcc` | Requested value read back correctly |

The decisive pre-Booter test was:

```text
PRE_BOOTER_88050 BEFORE=00000002 AFTER=00000002
```

This shows that `0x88050` is already locked by the time the stock Booter path
begins, so it is not a missing host delay or an ordinary PCI
configuration-space permission issue. It is not itself a Gen3 speed lock (see
the `0x088050` mirror test above); the Gen3 gate is the fuse shadows.

## VBIOS comparison

The supplied CMP VBIOS devinit stream contains these PCIe-related operations:

```text
R[0x0880a8] |= 0x00000002
R[0x088050] = 0x00000002
R[0x088708] ... |= 0x08000000
R[0x08c2c0] ... |= 0x00800002
R[0x088dcc] = 0x80000000
R[0x08c040] ... |= 0x00040000
R[0x08c1c0] ... |= 0x00020000
```

The available RTX 2060 Super ROM has the same speed-selection branches; the
only write difference in its devinit script is `0x88610` (`0x1` vs `0x1001`).
This is a useful hypothesis source, but it is not proof that a ROM diff
explains the Gen1 clamp or that copying values between ROMs would be safe or
sufficient: the boards have different board/SKU straps and
firmware assumptions, and a ROM diff does not reveal the live sampled state.

## What this does not prove

This result is specific to the tested CMP 40HX VBIOS, board and driver. It
does not prove that every CMP model has the same endpoint gate, nor that a
future NVIDIA driver or a real RTX reference card could not expose a useful
difference. It does show that a runtime patch must first demonstrate a
writable capability source before attempting link training.

## Conclusions

The following are established on the tested CMP 40HX:

1. The Alder Lake root port accepts Gen2; the endpoint is the limiting side.
2. The endpoint advertises Gen1 before the stock Booter and no higher than
   Gen2 after the runtime policy path.
3. `LCAP` and `LCAP2` are effectively read-only at the available host/GSP
   access level. `LC2` alone is not enough to unlock a speed that the endpoint
   does not advertise.
4. Correcting the Gen3 speed vector, changing write order, opening the tested
   XVE policy bits and extending delays do not alter this boundary.
5. A Link Disable cycle can make the physical link train on Alder Lake, but it
   can detach the live GSP/RM device. It is not a production unlock sequence.

The December 2026 fuse-array and VBIOS comparison narrows the primary Gen3
blocker on TU106 to three bits in the appendable FF pool (`chain=2, block=29
bit 0` for `0x021250` and `chain=2, block=61 bits 1:0` for `0x02157c` and
`0x021580`), with no IFF lock, no PCIe OTP defective bit, 42 blank FF rows,
and 8 blank RIR rows on the test card. Remaining hardware barriers for any
permanent fuse-programming route are the `WDATA_WR_SECURE` / `FUSEWDATA_PLM` gate (`0x02148c =
1`, `0x0210f4 = 0xffffff8f`), the unpopulated (`DNP`/`NO_STUFF`) `FP_FUSE_GPU`
(`VQPS`) supply circuit on stock ASUS CMP 40HX boards (confirmed at `C181` and
`R274`), and the unverified Turing Row 0 bit layout and RIR record encoding.
Runtime kernel, GSP and MMIO overrides applied after driver load do not
provide a Gen3 unlock; only the pre-driver volatile fuse-shadow override
described at the top of this report does.
