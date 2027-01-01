# Experimental display output on the ASUS CMP 40HX

The Windows installer offers a separate V19 display profile for a single
ASUS CG161P REV. 2.00 with populated connectors. Follow the
[Windows setup and rollback guide](../../windows/README.md#experimental-asus-display-output).
Display output is off by default. Keep another GPU and a recovery boot path.

## Hardware evidence

[cat3399's reference project](https://github.com/cat3399/cmp40hx-display-unlock/tree/4312b98896bf1a982a5256d29884c97b0601764b)
and [issue #44](https://github.com/Cyridd/cmpunlocker/issues/44) describe tests
on one board. The reference patch targets `cmpunlocker` v3.0.0 (`00051c8`).
The connector results below come from that project with the stock device ID.

| Connector | Reported result | Limitation |
| --- | --- | --- |
| J5 DVI-D with a passive HDMI adapter | Windows detected a 256-byte EDID and displayed 3840×2160 at 60 Hz (594 MHz), 2560×1440 at 120 Hz and 1920×1080 at 120 Hz | The V19 profile treats the connector as HDMI. |
| J1 native DisplayPort | Windows displayed uncompressed 4K at 60 and 95 Hz. Linux `nouveau` trained four HBR3 lanes and displayed a 1080p60 test pattern. | 4K at 120 and 144 Hz with DSC still showed dropouts or mode fallback. |

The [J1 investigation](https://github.com/cat3399/cmp40hx-display-unlock/blob/4312b98896bf1a982a5256d29884c97b0601764b/docs/06-displayport-j1-forensics.md)
traces the earlier failure to oxidation on pin 15 (AUX+). The original
C42 circuit diagnosis was withdrawn. Check the connector before drawing
conclusions from a failed AUX transfer.

## Community reports with 1F07

The following reports were reviewed on 2026-12-27. Both used a 36-SM ASUS
card, V19, `1F07`, GSP enabled and NVIDIA 621.01.

- [Issue #55](https://github.com/Cyridd/cmpunlocker/issues/55) reports
  2560×1440 at 75 Hz over DVI-D to HDMI, a 256-byte EDID and Gen3 using
  the official v3.2.0 package. The monitor was connected before the successful
  cold boot. The earlier test with GSP disabled used a different connection
  sequence, so the effect of GSP alone remains unknown.
- [Issue #50](https://github.com/Cyridd/cmpunlocker/issues/50#issuecomment-8084055720)
  reports native DisplayPort at 2560×1440 and 165 Hz with a modified v3.1.5
  EFI. Under load, GPU-Z showed Gen3 x16 while NVML reported Gen1. A manual
  speed request returned `0x56` in P3/P0 and succeeded in P8.

These reports cover specific systems. They do not establish physical output
on `1F06` or a general requirement to disable the monitor while changing speed.

## Missing signal in issue #51

The sources in this section were inspected on 2026-12-29.
[Discussion #60](https://github.com/Cyridd/cmpunlocker/discussions/60)
reports working output at 2K/120 Hz. Its GPU-Z screenshot shows
`90.06.67.00.04`, `1F07`, 36 SMs and driver 621.47. The version suffix
alone therefore cannot explain the failures in
[issue #51](https://github.com/Cyridd/cmpunlocker/issues/51).
The discussion does not include an override digest or GSP status, so those
settings cannot be compared with the failed tests.

Offline inspection of the attached
[L0000017.LOG](https://github.com/user-attachments/files/36886783/L0000017.LOG),
[L0000007.LOG](https://github.com/user-attachments/files/36892910/L0000007.LOG)
and [L0000008.LOG](https://github.com/user-attachments/files/36890621/L0000008.LOG)
confirmed valid managed-log checksums, live PDISP classes, clock readiness,
J5 register readback and Windows handoff. Each file also records AUX3 status
`0x00000100` with zero DPCD words. The
[nouveau AUX implementation](https://github.com/torvalds/linux/blob/master/drivers/gpu/drm/nouveau/nvkm/subdev/i2c/auxg94.c#L139-L147)
treats status bit `0x100` as a timeout. This localizes a failed native-DP
probe before Windows, but does not identify its cause. A disconnected sink,
monitor startup timing, HPD routing, cable or connector faults remain possible.
For J5, the relevant EDID path is DDC/I2C3; an AUX3 timeout does not diagnose
the DVI-D connection.

The reports need separate comparisons:

| Observation | Next controlled check |
| --- | --- |
| Native J1 DP: AUX3 timeout before Windows | Use standard V19 with DP++ off, a direct DP cable and a powered monitor set to DP before a cold boot. Compare GPIO17 and AUX3 with the cable connected and disconnected. Try another cable or monitor. |
| J5 DVI-D: no connected output | Test a passive DVI-D to HDMI connection separately from J1. J5 register readiness checks routing and bus setup, not an EDID reply. |
| Only active DP/DVI to VGA adapters tested | First establish output using direct DP or passive DVI-D to HDMI. Active-converter power and compatibility remain additional variables; these reports do not show that every active converter fails. |
| Another NVIDIA adapter drives the desktop | Compare one monitor on the CMP after a cold boot. One participant reported recovery after changing the other NVIDIA adapter's connection and rebooting; the report does not isolate which change mattered. |
| Working report uses 621.47; failed native-DP report uses 621.61 | If the pre-OS connection works, compare those drivers with the same ROM override, GSP setting, device ID and cable. A driver regression is a hypothesis, not an established version boundary. |

A native-DP timeout has a relevant precedent: the reference
[J1 investigation](https://github.com/cat3399/cmp40hx-display-unlock/blob/4312b98896bf1a982a5256d29884c97b0601764b/docs/06-displayport-j1-forensics.md)
reports an open AUX+ contact at connector pin 15 caused by oxidation.
That finding concerns one card. Surface cleaning alone does not establish
electrical continuity, and the same diagnosis has not been verified for #51.

In Windows, match each QDC target LUID to the NVAPI GPU inventory before
attributing its EDID, timings or scanline activity to the CMP. The diagnostic
script prints that ownership, keeps failed NVAPI masks as unknown and
explains EDID status `-121` as `NVAPI_DATA_NOT_FOUND`. The status means
no EDID data was returned; it does not prove connector damage. The
[NVAPI header](https://github.com/NVIDIA/nvapi/blob/main/nvapi.h)
defines the logical-GPU adapter mapping, and the
[status header](https://github.com/NVIDIA/nvapi/blob/main/nvapi_lite_common.h)
defines the EDID error code. Keep the original ROM-based override during
these comparisons; switching to another VBIOS adds a variable without
establishing a cause.

## Headless boot with DEVID swap

On 2026-12-25, all display setup checks in 40HXInstaller passed on a repeat
boot with `1F07` and 36 SMs. The V19 profile was configured for both boots,
with no monitor attached to the CMP. PDISP changed from `0xbadf1301` to
`0xc5700400` and retained that class after gate closure. All seven gates
reported `RestoredPartial`. The L0 write bit cleared on each gate, although
the full register values differed from the initial snapshots. Final
`FUSE_WDATA` was zero.

On the earlier boot, NVAPI on driver 621.01 returned four possible display
IDs and zero connected or active outputs. The installer rejected the log
timestamp. The EFI recorded `GEN3_DISPLAY_J5 ready=false` without a final
register sample, so the cause of that result remains unknown.

On the repeat boot, the EFI initialized the display clocks and recorded
`GEN3_DISPLAY_V2 READY devid=1F07 sms=36 swap=true`. The final J5 readback
was HPD `0x30e`, PADCTL `0xe3a1`, SPARE `0` and I2C3 `0x33`. Both low I2C3
bits were set. With the firmware clock interpreted as UTC, the log timestamp
was one second before the estimated Windows boot time. The installer
accepted the log and confirmed the ESP policies, NVIDIA driver and PnP
status, V19 image hash and RM registry settings. On the same boot,
`40HXCheck` reported PCIe Gen3 x16, an 8 GiB BAR1, 26.1 TOPS for INT8
`dp4a` and 53.0 TFLOPS for FP16 WMMA.

These checks cannot establish whether the driver used the V19 override.
EDID reads, TMDS output on J5, DisplayPort link training on J1 and a visible
picture on either port still need a monitor. The `1F06` display profile
has no hardware test result yet.

## EFI selection and scope

FULL uses the four-gate Fuse profile by default. Display requires an explicit
request and one `10de:1f0b` target with subsystem `0x88041043`
before any ID change. The EFI reads `\EFI\40HX\DISPLAY.CFG` from its own
volume before GPU writes. Each file contains one ASCII line ending in LF.

| File contents | Required device at display initialization |
| --- | --- |
| `CMP40HX_DISPLAY_V1=1` | Stock `1F0B` with DEVID swap off |
| `CMP40HX_DISPLAY_V2=1F06` | Active swap to `1F06` with 34 SM |
| `CMP40HX_DISPLAY_V2=1F07` | Active swap to `1F07` with 36 SM |

The load option `--experimental-display` applies only to the stock ID.
`--no-display` takes precedence. A mismatched swap policy falls back to the
standard Fuse profile. If the automatic swap selects a different ID or SM
count after the gates open, the EFI skips PDISP and closes all seven gates.
It checks the PCI configuration ID against XVE before display initialization
and again after gate closure. The subsystem ID cannot confirm the PCB
revision, connector population or VBIOS version.

The [DEVID tests](PCIE_GEN3_CMP40HX_RESEARCH.md) used the stock VBIOS.
The reference display tests used `1F0B`. The installer uses the same V19
image for all three IDs and leaves its PCI identifiers unchanged.

The [Fuse core](../../windows/efi-rust/core/src/fuse.rs) selects the same
profile for the payload, initial snapshot, checks, recovery and logging.
The display profile uses these gates in the order shown.

| Gate | MMIO address | Default restore value |
|---|---:|---:|
| `DEBUGCTRL_PLM` | `0x000210e0` | `0xffffff8f` |
| `XVE_B_PLM` | `0x00088ab4` | `0xffffff8f` |
| `XP3G_PLM0` | `0x0008e1b0` | `0xffffff8f` |
| `FLOORSWEEP_PLM` | `0x000210dc` | `0xffffff8f` |
| `PMGR_E5C4_PLM` | `0x0000e5c4` | `0xffffffcf` |
| `PMGR_E2B0_PLM` | `0x0000e2b0` | `0xffffffcc` |
| `PMGR_E2B4_PLM` | `0x0000e2b4` | `0xffffffcf` |

The payload SHA-256 is pinned to
`15e72e1acb212e7cab73b1dbaa681fe7f86197d6eb93df9a1cf34208e1dab3d1`.
The source payload in `windows/tools/unlock40x/v67_payload.bin` remains unchanged.
The EFI prepares the validated gate blocks in memory before DMA staging.

The display stage starts after fuse-shadow verification.

1. Capture display-related fuse shadows and PDISP capability/status registers.
   Stop before changing display settings if the UPHY shadow is unreadable.
2. Clear the tested display-defective/disable shadows and display control shadows.
3. Temporarily clear `OPT_SEC_UPHY_WR_SECURE` and check the readback. If it
   fails, attempt to restore the original value and stop before resetting
   PDISP. Otherwise, collect selected PMGR/SCI state and reset PDISP.
4. When PDISP classes are reported, apply the measured ASUS RTX 2070 DispPLL,
   SW_SYS_CAP mirroring and 66-write UPHY calibration sequence.
5. Restore and check the original `OPT_SEC_UPHY_WR_SECURE` shadow. With
   live PDISP classes, route HPD for GPIO27/17/18 and attempt DPCD reads on
   readable AUX ports that grant the semaphore. J1 uses GPIO17 and AUX3.
6. Finish PCIe policy setup, restore the gates, record a post-gate snapshot
   and check `FUSE_WDATA`. Once the native and link checks pass, route GPIO14
   to J5 and return pad 0 to I2C mode for EDID on I2C3.

The EFI log adds `FUSE_DISPLAY*` records for the fuse transitions, PDISP/UPHY
state, GPIO mapping, selected PMGR registers and per-port AUX/DPCD observations.
The complete MMIO trace remains available through the existing diagnostic log
path. The installer looks for `FUSE_DISPLAY_V2 READY` in the newest FULL
log. This record requires a successful Fuse result, PDISP class `0xc5700400`
before and after gate closure, clock initialization, J5 register readback
and zero final `FUSE_WDATA`. It does not require a monitor.

`FUSE_DISPLAY_GPIO in_post` precedes J5 setup. Use `FUSE_DISPLAY_J5_IO` for
the HPD, PADCTL, SPARE and I2C3 samples taken around the final writes.
`Unreadable` with `skipped=true` means the initial sample failed and the
EFI skipped the writes. Other failure codes identify the first mismatch.

| Status | Expected readback |
| --- | --- |
| `HpdRoute` | GPIO14 inverted, `0x10e` or `0x30e` |
| `PadMode` | PADCTL equals `0xe3a1` |
| `PadPower` | SPARE bit 0 is clear |
| `I2cRelease` | Both low I2C3 override bits are set |

The HPD comparison ignores only bit 9. On the repeat boot J5 read back
`0x30e` after a write of `0x10e`. The three adjacent HPD routes also had
bit 9 set, returning `0x31b`, `0x311` and `0x312` after writes of `0x11b`,
`0x111` and `0x112`. The NVIDIA LR10 and LS10 PMGR headers label bit 9 at
the same offset as a read-only input. Its meaning on TU106 remains an
inference from those headers and the observed readbacks.

## Software image and Windows settings

[`patch_vbios.py`](../../windows/display/patch_vbios.py) checks the stock
image, applies the reference edits, checks all five segment sums and pins
the output digest for each stock ROM. A full dump must contain identical 327,168-byte copies
at `0x28600` and `0xa1600`. Only the extracted image is patched. No ROM is
included. Keep the original dump and never flash the output.

| Image | SHA-256 |
| --- | --- |
| Reference stock | `980b52f4220b63acab1f8d34ef018157c16a293402711a6a98cebf215ea9a7b4` |
| Reference V19 | `dfe7ed94af32ba160c79ca43cbbfd66d9cb77dbb5741d1772b27299b0f838e84` |
| Reference V19 DP++ | `8664544fdca8c0f7212a1a8a8cbef1bbb3e93b5a46b99ae410ea3ca595e6e4d9` |
| #51 stock | `da1bf8b337ccf3a45228dd22b2e6576adf3940f598bf2c9acf191c53acfb5981` |
| #51 V19 | `b295b4acd7bfca82d3da5f86e55f896d4733e609009b1d0aa371d856c5355aec` |
| #51 V19 DP++ | `468425115652b02dbedd3ffeee053b74351da4e2fd4f9ec3e709f058946e2ad7` |

The two public dumps in issue #51 were checked offline on Linux on
2026-12-27. For both [90.06.67.00.06](https://github.com/Cyridd/cmpunlocker/issues/51#issuecomment-8086295545)
and [90.06.67.00.04](https://github.com/Cyridd/cmpunlocker/issues/51#issuecomment-8087719708),
the installer’s [Go implementation](../../windows/tools/40hxcore/display/v19.go)
and Python produced byte-identical V19 images from the full dump and the
extracted Option ROM. The installer selects the pair by the Option ROM
digest. A version string alone cannot identify the image.

The [failed monitor test](https://github.com/Cyridd/cmpunlocker/issues/51#issuecomment-8084451937)
also illustrates the limits of J5 register readback. The working `.04`
report above does not supply a digest that would identify its exact override.

V19 restores connector and HPD tables, display clock curves, TMDS drive
settings and the J1 DisplayPort calibration tables. The generator also
retains V16 and V17 for offline comparisons on the reference ROM only.
The installer accepts the original dump or V19. The DP++ option also
accepts a matching prebuilt DP++ image.
Its [edit table](../../windows/tools/40hxcore/display/v19_generated.go)
comes from the Python generator. Python is optional at installation time.

The [Windows profile](../../windows/tools/40hxcore/display/profile.go) stores
previous DWORDs and absent values in `CMP40HXDisplayBackupV1` in the adapter's
class key. Status checks and rollback accept either the recorded V19 or
its exact DP++ counterpart under the recorded GSP policy.
Backups without a digest refer to the reference V19. For swapped IDs the
backup also records the active device ID.
Rollback checks that ID against the saved slot and its PCI device, even if
the driver failed to start. A fresh installation refuses a pre-existing `vbios`, backup, `RmDisableGsp`,
`RmDisableDisplay` or `EdidLock`. By default it sets `RmDisableGspLoad=1` and
`EnableGpuFirmware=0`. For a swapped ID the GSP-on option removes
`RmDisableGspLoad` and sets `EnableGpuFirmware=1`. The backup records this
choice so that rollback can detect independent changes. An older backup
without the GSP flag refers to the default profile.
All profiles adjust HDCP offload, display power management
and I2C validation, and clear a forced `DevicesConnected` value while active.
The reference project reports a crash with `RmDisableGsp=1` on driver 616.56.
The installer never writes that key. The registry override persists until
rollback, even after a cold boot.

### J1 with a passive DisplayPort to HDMI adapter

The [DP++ edits from caot60002](https://github.com/caot60002/cmp40hx-dpplus/blob/7a82b6917e5a48879bca77121524109fd5830eae/dpplus.patch)
add a TMDS entry at DCB slot 4 and change seven blocks between `0x5929`
and `0x59B7`. The generator recomputes the first segment checksum and
checks all five segments. Offline testing on Linux on 2026-12-28 produced
the same SHA-256 in Go and Python for each ROM variant. Each DP++ image
differs from its base V19 at 24 byte positions, including the checksum.

The [standalone utility](https://github.com/caot60002/cmp40hx-dpplus/blob/7a82b6917e5a48879bca77121524109fd5830eae/DPPlus.cs#L50-L64)
changes only the software `vbios` value when switching profiles. The
installer preserves that layout so an existing backup remains usable.
The upstream [hardware results](https://github.com/caot60002/cmp40hx-dpplus/releases/tag/v1.1.0)
cover `1F0B` and `1F07`. Sources consulted on 2026-12-28.

A separate Windows test with the standalone utility on `1F07` and the
reference `.06` ROM produced stable output through J1 for about 12 hours.
That test predates the installer integration. A later report also confirmed
output with GSP enabled on `1F07`. The installer uses the same DP++ image
for both GSP settings. Switching between V19 and DP++ preserves the GSP
setting recorded in the backup. Physical DP++ output on `1F06` and on
the `.04` ROM variant still needs confirmation.

### Retail ASUS RTX 2070 EVO V2 software VBIOS override

The ASUS CMP 40HX (`1043:8804`) and the retail ASUS
`DUAL-RTX2070-O8G-EVO-V2-D2IS` (`10de:1f07`, VBIOS `90.06.5A.00.37` /
`90.06.5A.00.AS01`, [TechPowerUp #222744](https://www.techpowerup.com/vgabios/222744/222744))
share the ASUS CG161P Rev. 2.00 PCB. Offline byte comparison of the extracted
328,192-byte (`0x50200`) retail Option ROM against the stock CMP 40HX ROM and
patched `dpplus` image shows:

- **DCB / connectors:** `DCB[0]` (J1 Native DP), `DCB[1]` (J1 DP++ TMDS
  `0x02000f62` / `0x04620020`, byte-identical to `dpplus` `DCB[4]`), and
  `DCB[7]` (J5 Dual-Link DVI-D) are present natively.
- **GPIO / I2C / memory:** All 25 non-display/power/fan/VRM GPIO entries, all
  4 HPD pins (`14`, `17`, `18`, `27`), all 15 I2C port definitions, and the
  BIT `M` memory tables (`MemInfo`, `MemPart`, `MemClk`) match the stock CMP
  40HX ROM.
- **`LPWR_PCIE`:** All five 12-byte entries match except `byte8`, which is
  `0xfb` on CMP 40HX and `0xf8` on the retail RTX 2070 ROM. This enables native
  `Device Max: 3` and automatic `P8 (Gen1) <-> P5 (Gen2) <-> P3/P0 (Gen3)`
  scaling without `NVreg_EnablePCIeGen3=1`, `RMPcieLinkSpeed=0x5`, or manual
  `SET_PCIE_SPEED` retraining.
- **Hashes:**
  - Full ROM (`222744.rom`, `1,047,040` bytes):
    `ad8495fd3b7589627e8a16d4308381ef3f9b045314cf6e2007db419ec1e24e3b`
  - Unmodified Option ROM (`328,192` bytes, copies at `0x28600` and `0xA1600`):
    `a8285770f7596da6aa0aa517580e2ed4a563fa44024852f6d24dbe468741ca8a`

Hardware verification on 2026-12-31 (ASUS CMP 40HX CG161P Rev. 2.00, 36 SM,
`cmp40_preboot` with `gen3=1 devid_swap=1 display=1` -> `0x1f07`, Linux
`7.4.0-3-cachyos`, proprietary NVIDIA driver `620.85.02`, minimal
`/etc/modprobe.d/` with only `NVreg_EnableGpuFirmware=1`,
`NVreg_RegistryBinaryFilePerDevice="pci=<bdf>;vbios=cmp40hx/rtx2070-evo-v2-optrom.bin"`,
and `nvidia_drm modeset=1`):

- Cold boot with GSP enabled (`GSP Firmware Version: 620.85.02`) and CPU-RM
  (`NVreg_EnableGpuFirmware=0`) both initialize cleanly with J1 DP++ display
  output (`Display Attached: Yes`, `Display Active: Enabled`,
  `VBIOS Version: 90.06.5A.00.37`, `Default Power Limit: 185 W`, range
  `125–222 W`).
- `nvidia-smi -q` reports `Device Max: 3` and `Replays Since Reset: 0`.
- FurMark confirmed dynamic PCIe scaling (`P8 Gen1 <-> P5 Gen2 <-> P3/P0 Gen3`,
  `180–186 W`), ASUS 0dB fan stop (`0%` idle, ramp under load, return to `0%`),
  and no Xid, NVRM, or PCIe AER errors.
- Removing the legacy display `RegistryDwords` reduced idle power from ~21 W to
  14.35–16.5 W.
- `OpenCL-Benchmark` v2.1 (36 CUs at 1710 MHz) measured `8.854 TFLOPs/s` FP32,
  `17.651 TFLOPs/s` FP16, `32.992 TIOPs/s` INT8 (`dp4a`), `388.28 GB/s` /
  `414.99 GB/s` coalesced VRAM read/write, and `13.15 GB/s` send / `13.08 GB/s`
  receive / `12.59 GB/s` bidirectional PCIe Gen3 x16 bandwidth without manual
  retraining.
- Separate fuse probing confirmed `OPT_FUSE_UCODE_ROM_FLASH_REV` (`0x0212a0`)
  and `OPT_FUSE_UCODE_SEC2_REV` (`0x021184`) are writable at L0 under
  `EN_SW_OVERRIDE = 1`, but overriding them is not required for software VBIOS
  override in either CPU-RM or GSP-ON mode because GSP/FWSEC boot from the
  physical PROM while RM/GSP consumes the software image via
  `vbiosOverrideArgs`.
- Hardware verification on 34-SM (`0x1f06`), stock `0x1f0b`, and Windows with
  this retail Option ROM remains pending.

### Display unlock on Linux

The 7-gate PDISP/UPHY/PMGR unlock from the Windows EFI is ported to
`linux/preboot` (`display=1` alongside `gen3=1`, using
`v67-tu106-display-610.43.03.bin`, restricted to subsystem `1043:8804`).
`linux/preboot/display_vbios.py` prepares the default retail RTX 2070 Option
ROM override (or legacy `v19`/`dpplus` from a stock CMP 40HX dump) and writes
the corresponding `/etc/modprobe.d/` configuration for proprietary NVIDIA 620+
drivers. See [`linux/preboot/README.md`](../../linux/preboot/README.md#software-vbios-override-on-linux-nvidia-620).

#### Confirmed proprietary-driver DisplayPort desktop (2027-01-01)

One ASUS `161P REV. 2.00` sample completed a Linux desktop session with the proprietary NVIDIA `620.85.02` driver on Manjaro `6.18.44-1-MANJARO`. The CMP 40HX itself drove the monitor: DRM reported `DP-4` connected, KWin reported `1920x1080`, and `nvidia-smi` reported display active. The RX 570 was not used for display output.

The same test reached PCIe Gen3 x8 (not x16) and passed a 256 MiB pinned CUDA DMA integrity test. H2D/D2H throughput was `5.802/6.329 GB/s`; all `268435456` bytes passed readback comparison. One DRM flip-event timeout occurred during the greeter-to-session transition, with no later GPU/PCIe fault in the checked kernel log.

This confirms a Linux desktop at `1920x1080` on one board using the stock-ID V19/J1 path. It does not describe the separate retail-ROM/DEVID/J5 test below, and it does not confirm 4K, high refresh, DSC, other PCB revisions or a general installation procedure. The greeter's visible mode was not independently captured. See [the full Linux test report](CMP40_LINUX_PROPRIETARY_DP.md).

#### Confirmed proprietary-driver J5 DVI-D result with DEVID swap (2027-01-01)

A separate cold boot on the same ASUS CG161P REV. 2.00 / subsystem `1043:8804` board validated the retail RTX 2070 Option-ROM profile with the Linux volatile DEVID swap and the J5 physical output path.

| Item | Tested result |
|---|---|
| OS / kernel | Manjaro Linux x86_64 / `6.18.44-1-MANJARO` |
| GPU / BDF | ASUS CMP 40HX / TU106 / `0000:03:00.0` |
| Pre-driver module | `cmp40_preboot` 0.17.0 |
| Kernel flags | `cmp40.gen3 cmp40.display cmp40.devid_swap` |
| Swap result | 36 SM; XVE ID `0x1f07` |
| NVIDIA driver | Proprietary `620.85.02`, CPU-RM / GSP disabled |
| Software Option ROM | ASUS `DUAL-RTX2070-O8G-EVO-V2-D2IS` #222744; extracted image SHA-256 `4be920583b1e8b65fb6221968c264bc7458341a24dd65b9a50bf0a561107ee74` |
| NVIDIA identity | `NVIDIA GeForce RTX 2070`; NVML `pci.device_id=0x1F0710DE` |
| VBIOS / memory | `90.06.5A.00.37` / 8192 MiB |
| Physical output | J5 DVI-D through a passive DVI-D-to-HDMI adapter |
| DRM / NVML output | `card1-HDMI-A-2: connected`; `Display Active: Enabled` |

The early journal recorded:

```text
CMPUNLOCKER: GEN3: ... sms=36 devid_swap=1 xve_id=0x1f0710de ... wdata=0x0
CMPUNLOCKER: DISPLAY: READY devid=0x1f07 sms=36 swap=1
cmp40-unlock: one-shot helper unloaded before NVIDIA probe
```

The boot command line included `nvidia.NVreg_EnableGpuFirmware=0`; NVML reported GSP firmware as unavailable, consistent with the CPU-RM run. The NVIDIA query returned `NVIDIA GeForce RTX 2070`, `0x1F0710DE`, `90.06.5A.00.37`, `620.85.02`, `8192 MiB` and `Display Active: Enabled`.

![Manjaro Linux after the volatile DEVID swap: NVIDIA-SMI identifies GeForce RTX 2070, NVIDIA Settings reports PCI Device ID 0x1f07 and the desktop is running at 1920x1080. The left terminal also shows that lspci still displays the original 10de:1f0b identity.](evidence/cmp40hx-linux-j5-devid-20270101/CMP40-RTX2070.png)

The screenshot shows NVIDIA Settings identifying the GPU as GeForce RTX 2070 with PCI Device ID `0x1f07`, and the Wayland desktop output at 1920x1080 / approximately 74.97 Hz. It also shows `lspci` still reporting the original `10de:1f0b` PCI identity. On this Manjaro host, `/sys/bus/pci/devices/0000:03:00.0/device` likewise reported the originally enumerated `0x1f0b`, while the early XVE marker and NVIDIA NVML reported `0x1f07`. This observed PCI-core/NVML distinction should be retained when diagnosing the swap; the sysfs value alone did not reflect the driver-facing ID in this run.

NVIDIA Settings listed PCIe Generation Gen3 and maximum link width x16 / maximum speed 8.0 GT/s. These are maximum capability fields, not a live negotiated `LnkSta` result. PCIe negotiated speed/width and CUDA performance were not measured in this J5 boot.

One `Flip event timeout on head 0` was recorded during startup. The driver still reported display active, but this single run does not establish long-duration stability. The result is limited to one board, one Manjaro kernel/driver combination, CPU-RM and this passive adapter; it does not establish operation on `1F06`, stock `1F0B` with the retail ROM, other boards or other display modes.

The J5 connection had also been used on this card before the DEVID change; this result records that the monitor path remained available with the retail RTX 2070 software Option ROM and the `1F07` swap enabled. It does not claim that the DEVID change alone created the physical output.

## Safety and limitations

- The code never writes `FUSE_WDATA` and never issues the fuse controller's
  `CMD_WRITE`. No permanent OTP fuses are programmed.
- The EFI writes MMIO registers and resets PDISP. A failure can hang the system.
- Only `OPT_SEC_UPHY_WR_SECURE` is explicitly restored by the probe. PDISP,
  DispPLL/SW_SYS_CAP, PMGR AUX/pad and GPIO input-control changes are not rolled
  back in this stage. They are volatile and may be reinitialized
  by subsequent firmware/OS drivers.
- The DisplayPort/AUX mapping and calibration values come from the measured
  ASUS RTX 2070/TU106 configuration. Other CMP 40HX board layouts may differ.
- An AUX port is considered probeable only when its status, pad-control and
  spare registers are readable. `dpcd_probed` means the transaction was
  attempted. A monitor may still be absent.
- `FUSE_DISPLAY_J5 ready=true` records register readback only. Verify a real
  EDID, link training, stable modes and a visible picture separately. Retest
  Gen3, compute and recovery on the same board.
- Host tests exercise the stock and swapped profiles, simulated display registers, failure
  recovery and registry rollback. QEMU tests exercise EFI policy selection
  without a physical GPU.

## Sources

The [MIT notice](../../windows/display/LICENSE) covers the adapted display code.
The reference project at `4312b98` and issue #44 were consulted on 2026-12-25.
The register comparison uses NVIDIA open-gpu-kernel-modules 620.70.06,
`src/common/inc/swref/published/nvswitch/{lr10,ls10}/dev_pmgr.h`,
`NV_PMGR_GPIO_INPUT_CNTL_1_READ` (consulted 2026-12-25).
See the [EFI notes](https://github.com/cat3399/cmp40hx-display-unlock/blob/4312b98896bf1a982a5256d29884c97b0601764b/poc/uefi/README.md),
[VBIOS script](https://github.com/cat3399/cmp40hx-display-unlock/blob/4312b98896bf1a982a5256d29884c97b0601764b/poc/vbios/patch_vbios.py)
and [driver findings](https://github.com/cat3399/cmp40hx-display-unlock/blob/4312b98896bf1a982a5256d29884c97b0601764b/docs/04-windows-driver-forensics.md).
