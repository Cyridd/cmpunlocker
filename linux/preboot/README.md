# CMP 40HX pre-driver compute unlock

This path unlocks compute on an **8 GiB CMP 40HX / TU106 (`10de:1f0b`)**
before the proprietary NVIDIA driver loads. Compute unlock works with GSP
enabled or disabled on the tested card. See the [GSP-enabled results](../../docs/results.md#gsp-enabled-on-linux-and-windows). It does not
modify or install NVIDIA's proprietary driver. Native initialization and CUDA
throughput were validated with **610.43.03, 615.78.08 and 620.70.06**; see
[the research report](../../docs/research/CPU_RM_SMALL_WPR.md).

For NVIDIA **620.70.06**, the module builds on `7.3.3-1-cachyos` with
Clang/LLD `23.1.4`; firmware preparation and offline checks passed. Hardware
tests on 2026-11-08 confirmed the stock-handoff unlock, native GSP-OFF
initialization, numerical WMMA and runtime Gen2 x16. A separate
[cold-boot control](../../docs/research/CPU_RM_PCIE_GEN2.md#cold-boot-with-the-mkinitcpio-hook)
confirmed the installed mkinitcpio hook completing before the first NVIDIA
module load, followed by a single successful runtime Gen2 test, pinned DMA
and numerical WMMA. The core NVIDIA driver stayed loaded during that control.
The firmware inputs remain pinned to 610.43.03 because the unlock precedes
the next native driver initialization.

The existing [open-module installer](../../docs/linux-install.md) remains a
separate choice. Its PCIe/ReBAR/profiling patches are not applied by this tool.
Validation covers the driver releases and configurations listed here.
An experimental LTS build passed unlock completion, native NVIDIA-SMI
initialization and one runtime Gen2 x16 test with GRID 580.178.05 on B550.
That test used the previous 0.16.0 Gen2 implementation.
The [GRID 19.6 community report](../../docs/research/GRID_CPU_RM_REPORT.md)
documents compute unlock on one 580.178.05 host, Linux guest CUDA/Tensor Core
benchmarks and Windows guest OpenCL benchmarks without additional guest-driver
changes. About half an hour of repeated clpeak runs reportedly produced no
noticed instability or driver errors. Gen2 remains unresolved there (Gen1 x8).

## Prepare and build

Requirements: x86-64 Linux, matching kernel headers and compiler, Make,
Python **3.11+**, `zstd`, and a separately installed matching proprietary NVIDIA
driver/userspace stack. Secure Boot requires signing `cmp40_preboot.ko` using
your distribution's trusted module-signing process, or disabling Secure Boot.
The module builds on Linux 6.12 LTS (`6.12.69-2-cachyos-lts-lto`) and current
7.x kernels (`7.2.9-2-cachyos`, `7.3.3-1-cachyos`, `7.3.6-3-cachyos`); CI also
builds against Ubuntu's distribution headers. Rebuild and reinstall after
kernel updates, or register the module with DKMS below.

From the repository root, as a normal user:

```bash
python3 linux/preboot/firmware/prepare.py
make -C linux/preboot/kernel
make -C linux/preboot offline-test
python3 -m unittest discover -s linux/preboot/firmware -p 'test_*.py'
```

For a kernel built with Clang/LTO, such as CachyOS, use
`make -C linux/preboot/kernel LLVM=1`. For a different kernel, specify
`KDIR=/lib/modules/<kernel-version>/build`.

Firmware preparation downloads the pinned NVIDIA 610.43.03 source archive and
a pinned official `NVIDIA-Linux-x86_64-610.43.03.run` into `build/inputs`, checks
their SHA-256 values, then extracts only the required firmware into
`build/assets`. The helper reads the zstd-compressed tar payload inside the
`.run`; its shell header, embedded decompressor and installer are never
executed. A system `zstd` is required. The helper uses the same published MIT
selector payload as the Windows EFI; a ZERO control changes only its two
selector operands. NVIDIA firmware keeps its own terms; the extracted license
is included alongside the assets. The 610 Booter is an unlock input even when
the separately installed driver is 615 or 620; do not replace the driver's own
firmware or userspace with these assets.

An existing cache can be used with
`--cache /path/to/inputs --offline`; `--output /path/to/assets` selects the
output folder. Downloads and generated files are ignored by Git.

The official `.run` contains the same GSP firmware and license bytes as the
previously pinned CachyOS package. If a cache contains that exact
`nvidia-utils-610.43.03-1-x86_64_v3.pkg.tar.zst` and no official `.run`, the
helper uses it after checking its original SHA-256. Its CachyOS archive URL
returns 404, so new caches download from NVIDIA. Prepared firmware and
selector payload hashes are unchanged.

Install only the pre-driver module and its firmware:

```bash
sudo install -d /lib/firmware/cmp40-preboot/610.43.03
sudo install -m 0644 linux/preboot/build/assets/*.bin \
  linux/preboot/build/assets/NVIDIA-FIRMWARE-LICENSE.txt /lib/firmware/cmp40-preboot/610.43.03/
sudo install -d /lib/modules/"$(uname -r)"/extra
sudo install -m 0644 linux/preboot/kernel/cmp40_preboot.ko /lib/modules/"$(uname -r)"/extra/
sudo depmod -a
```

### Automatic rebuilds with DKMS

`linux/preboot/kernel/dkms.conf` lets DKMS rebuild `cmp40_preboot.ko`
automatically when a new kernel is installed. Keep the firmware files under
`/lib/firmware/cmp40-preboot/610.43.03/` as shown above, then register the
module source:

```bash
sudo install -d /usr/src/cmp40-preboot-0.17.0
sudo cp -a linux/preboot/kernel/. /usr/src/cmp40-preboot-0.17.0/
sudo dkms add -m cmp40-preboot -v 0.17.0
sudo dkms build -m cmp40-preboot -v 0.17.0
sudo dkms install -m cmp40-preboot -v 0.17.0
```

To remove it later, run `sudo dkms remove -m cmp40-preboot -v 0.17.0 --all` and
delete `/usr/src/cmp40-preboot-0.17.0`. Isolated `dkms build` checks passed on
`6.12.69-2-cachyos-lts-lto` and `7.3.6-3-cachyos`.

## Run before NVIDIA loads

Use a cold boot where the CMP is **unbound**, and use another GPU or a text
console for the host. A temporary boot entry can blacklist `nvidia`,
`nvidia_drm`, `nvidia_modeset`, `nvidia_uvm` and `nouveau` using your
distribution's module-blacklist mechanism. On GRID/vGPU hosts, also blacklist
`nvidia_vgpu_vfio`: its matching PCI alias and `softdep pre: nvidia` can load
NVIDIA despite a blacklist on `nvidia` alone. For dracut, both
`rd.driver.blacklist=...` and `modprobe.blacklist=...` may be needed. If NVIDIA
is explicitly included in your initramfs, adjust that image as well. Verify
the state before continuing; the helper will refuse a driver-owned device.

Find the full PCI address with `lspci -Dnn -d 10de:1f0b`, then substitute it
for the example below:

```bash
readlink /sys/bus/pci/devices/0000:01:00.0/driver  # must have no driver link
sudo bash linux/preboot/unlock.sh --gpu 0000:01:00.0 --load-nvidia
nvidia-smi
sudo dmesg | rg 'CMPUNLOCKER|cmp40_preboot|NVRM'
```

The helper does not detach/reset an initialized GPU. It loads `cmp40_preboot`
in `mode=unlock`, explicitly selects the tested stock handoff and 1 MiB WPR
heap, checks `unlock_error=0` and `resources_retained=N`, then loads the
proprietary `nvidia` module using the system modprobe configuration. Omit
`--load-nvidia` to stop after the pre-driver unlock. If `cmp40_preboot` is
already loaded, inspect its parameters and logs before another operation.

For a GRID host, keep the vGPU manager and guests stopped through this sequence.
After native health and GSP OFF are confirmed, explicitly load the separate
vGPU module before starting the manager and guests:

```bash
sudo modprobe nvidia_vgpu_vfio
```

This ordering addresses the reported early-driver-load problem. GRID and
vgpu-unlock must be installed separately; the scope of the reported guest
benchmarks is recorded in [the GRID report](../../docs/research/GRID_CPU_RM_REPORT.md#guest-benchmarks-and-stability).

Expected pre-driver markers:

```text
CMPUNLOCKER: handoff verified: FECS_PLM=0xffffff8f ... DMEM=zero WPR2=0:0x1ffffe00
PRE_DRIVER_UNLOCK_PASS
```

These markers establish firmware completion. Confirm native driver operation
with `nvidia-smi -q` and an independent CUDA benchmark such
as clpeak (WMMA FP16/INT8). Successful `insmod` alone is insufficient:
if firmware still owns DMA buffers, the module deliberately stays resident
while reporting a nonzero `unlock_error` and `resources_retained=Y`.
**In that state, power off before loading a GPU driver.** The helper checks
this condition and stops.

For a read-only inspection on an active GPU, with no existing preboot module:

```bash
sudo modprobe cmp40_preboot target=0000:01:00.0 mode=inspect
sudo dmesg | rg 'CMPUNLOCKER|cmp40_preboot'
sudo modprobe -r cmp40_preboot
```

`inspect` never performs the unlock or wakes a suspended GPU. Experimental
SEC2/loader controls remain in the source for reproducing the research;
they are not part of the installation procedure.

### Read-only L3 fuse and link audit

`mode=l3_audit` is an experimental read-only audit for an unbound CMP 40HX on a
cold boot. It runs the stock-handoff Booter flow with a hash-pinned payload
that opens the fuse-controller, XVE and XP3G privilege masks, reads the RIR
rows with `FUSECTRL=CMD_READ`, checks the protected fuse status registers and
reads the XVE/XP3G link registers. The module never writes `FUSEWDATA` and
never issues `FUSECTRL=CMD_WRITE`. Opened masks are restored before driver
handoff, and every value is logged with the `L3_AUDIT:` prefix. The mode
requires the default `stock_handoff=1`, `driver_handoff=1` and
`small_wpr_heap=1`.

```bash
sudo modprobe cmp40_preboot target=0000:01:00.0 mode=l3_audit
sudo dmesg | rg 'L3_AUDIT'
```

A `GATE_RESTORE_FAILED` line means at least one mask stayed open; power off
before loading a GPU driver. The extended ROP chain and register reads await
hardware validation; the offline checks cover payload generation, hash
pinning and module build.

## Automatic unlock with mkinitcpio

The optional [cmp40-unlock install hook](mkinitcpio/cmp40-unlock) runs compute
unlock inside a systemd-based initramfs, before module loading and udev. It
selects exactly one unbound `10de:1f0b`, uses the stock handoff and 1 MiB WPR
heap, and leaves `gen2=off`. NVIDIA loads later through the normal boot path.

This hook was tested on CachyOS with proprietary NVIDIA 615.78.08
and GSP OFF. Automatic compute unlock worked after boot.

Install the module and prepared firmware as described above for every kernel
you boot. Keep `base`, `systemd` and `modconf` in `HOOKS`, and place
`cmp40-unlock` immediately after `modconf`, after `autodetect` when present.
Do not put `cmp40_preboot` in `MODULES`: the service must load it with explicit
unlock parameters. Keep NVIDIA modules out of this initramfs as well.

The hook leaves the NVIDIA GSP policy to the system configuration.
Existing initramfs images can still pass the legacy module parameter
`cpu_rm_handoff`. New hooks use `driver_handoff` for the same setting.

From the repository root:

```bash
sudo install -Dm644 linux/preboot/mkinitcpio/cmp40-unlock /etc/initcpio/install/cmp40-unlock
echo 'HOOKS=(${HOOKS[@]/modconf/modconf cmp40-unlock})' | sudo tee /etc/mkinitcpio.conf.d/20-cmp40-unlock.conf
sudo mkinitcpio -P
```

The drop-in inserts the hook after an existing `modconf` entry. If you already
added it directly to `HOOKS`, use that entry instead of the drop-in. Preserve
any hooks your storage or encryption setup needs.

Inspect each generated image before rebooting. Use the image path printed by
mkinitcpio or configured by your bootloader, rather than assuming
`/boot/initramfs-*.img`. A Limine setup can use
`/boot/<machine-id>/<kernel-name>/initramfs`.
If a bootloader tool maintains a separate copy, use its normal update command
and inspect the image selected by the boot entry.

```bash
lsinitcpio /path/to/initramfs | rg 'cmp40|nvidia'
```

The output should include `cmp40_preboot.ko` (possibly compressed), the
`cmp40-preboot/610.43.03/` firmware files, `cmp40-initrd-unlock` and
`cmp40-unlock.service`. It should contain no `nvidia*.ko` files. If NVIDIA
modules appear, remove their entries from `MODULES` or custom hooks and
check whether `kms` includes them, then rebuild and inspect the image again.
The install hook includes `cmp40_preboot` and its module dependencies without
adding it to the automatic module-load list.

After a cold boot:

```bash
journalctl -k -b | rg 'CMPUNLOCKER|cmp40|NVRM'
cat /sys/module/cmp40_preboot/parameters/{unlock_error,resources_retained}
nvidia-smi
```

The log should show `PRE_DRIVER_UNLOCK_PASS` and
`pre-driver unlock completed on <GPU>; verify with nvidia-smi after boot`
before NVIDIA's module-load message. The two parameter files must print `0`
and `N`. Check the GSP firmware version with `nvidia-smi -q` and run a CUDA workload
to check native operation; the firmware completion markers alone do not prove
workload stability.

### Skips, failures and removal

A missing per-kernel module or a missing or empty firmware file produces a
build warning and omits the unlock from that image. Rebuild and reinstall the
module after kernel updates, then regenerate the initramfs.

Both versions of `v67-tu106-l3-audit-610.43.03.bin` are 64,000 bytes long.
On a Gen3 boot, the current module rejects the old file with
`asset SHA-256 check` and `error=-74`. The hook checks the digest during
image creation. If it fails, the hook warns and omits the unlock service
for all boot modes.

To refresh the file and hook, run these commands from the same checkout
used to build the module. Then rebuild and inspect the image selected by
the bootloader.

```bash
python3 linux/preboot/firmware/prepare.py
asset=v67-tu106-l3-audit-610.43.03.bin
sudo install -m 0644 "linux/preboot/build/assets/$asset" /usr/lib/firmware/cmp40-preboot/610.43.03/
sudo install -Dm644 linux/preboot/mkinitcpio/cmp40-unlock /etc/initcpio/install/cmp40-unlock
```

At boot, the wrapper skips an absent or ambiguous CMP, a driver-owned card,
or an already loaded NVIDIA/preboot module without attempting unlock.

Before an attempt, the wrapper creates
`/run/modprobe.d/cmp40-block-nvidia.conf` to block normal modprobe loads of
NVIDIA, the vGPU module and nouveau. It removes that guard only after reading
`unlock_error=0` and `resources_retained=N`. A failed or interrupted attempt
leaves the guard installed. Power off completely before retrying; do not
remove the guard or force a GPU driver to load during that boot.

For a one-boot bypass, add `cmp40.skip` to the kernel command line. To remove
the integration, remove the `cmp40-unlock` HOOKS entry or its
`20-cmp40-unlock.conf` drop-in and `/etc/initcpio/install/cmp40-unlock`, then
regenerate the initramfs.

### Automatic unlock with dracut

Systems using a systemd-based `dracut` initramfs (Fedora, openSUSE, RHEL,
dracut-based Arch/CachyOS) can install the opt-in module in
[`dracut/90cmp40-unlock/`](dracut/90cmp40-unlock/):

```bash
sudo install -d /usr/lib/dracut/modules.d/90cmp40-unlock
sudo install -m 0755 linux/preboot/dracut/90cmp40-unlock/module-setup.sh \
  linux/preboot/dracut/90cmp40-unlock/cmp40-initrd-unlock \
  /usr/lib/dracut/modules.d/90cmp40-unlock/
sudo install -m 0644 linux/preboot/dracut/90cmp40-unlock/cmp40-unlock.service \
  /usr/lib/dracut/modules.d/90cmp40-unlock/
echo 'add_dracutmodules+=" cmp40-unlock "' | sudo tee /etc/dracut.conf.d/20-cmp40-unlock.conf
sudo dracut --regenerate-all --force
```

This module enforces the same guards as the `mkinitcpio` hook: it skips missing
modules or firmware with a build warning, supports `cmp40.skip`, and leaves
`/run/modprobe.d/cmp40-block-nvidia.conf` in place if unlock fails. Offline
build and runtime tests cover these paths; live boot on a dracut host still
needs validation.

### Automatic unlock with initramfs-tools

Debian, Ubuntu, and Proxmox hosts using `initramfs-tools` can install the hook
and `init-top` script from [`initramfs-tools/`](initramfs-tools/):

```bash
sudo install -Dm755 linux/preboot/initramfs-tools/hooks/cmp40-unlock \
  /etc/initramfs-tools/hooks/cmp40-unlock
sudo install -Dm755 linux/preboot/initramfs-tools/scripts/init-top/cmp40-unlock \
  /etc/initramfs-tools/scripts/init-top/cmp40-unlock
sudo update-initramfs -u -k all
```

The `init-top` script runs before `udev` using POSIX `sh`, honors `cmp40.skip`
on `/proc/cmdline`, and persists `/run/modprobe.d/cmp40-block-nvidia.conf` into
the booted system on failure. Keep NVIDIA modules out of the initramfs image.
Offline build and runtime tests cover these paths; live boot on an
`initramfs-tools` host still needs validation.

## PCIe Gen2 with the proprietary driver

Module **0.17.0** updates the Gen2 policy and training logic from the current
CMP50HX approach. It shares its C implementation with the open-driver patches.
The hardware results below used the previous implementation. The new engine
passed hardware validation; see
[the implementation and validation results](../../docs/research/CPU_RM_PCIE_GEN2.md#shared-gen2-engine-0170).

Gen2 can be applied entirely **after native NVIDIA initialization**. An isolated
615.78.08 cold-boot control with no preliminary Gen2 writes reached Gen2 x16
using the runtime Gen2 helper. The helper also passed the manual 620.70.06 tests
after driver unload. Both used CMP40HX VBIOS `90.06.67.00.06` and MSI B550; see
[the hardware report](../../docs/research/CPU_RM_PCIE_GEN2.md).

After installing the rebuilt module and firmware, start from an unbound cold
boot and run this order, replacing the example PCI address:

```bash
sudo bash linux/preboot/unlock.sh --gpu 0000:01:00.0 --load-nvidia
sudo modprobe -r cmp40_preboot
sudo bash linux/preboot/gen2.sh --gpu 0000:01:00.0
```

After a successful mkinitcpio unlock, verify `unlock_error=0` and
`resources_retained=N`, then start at `sudo modprobe -r cmp40_preboot` in this
sequence. The compute unlock has already run; do not invoke `unlock.sh` again.

The first helper verifies compute unlock and firmware/DMA cleanup. Unload its
completed one-shot module before using it again for runtime Gen2. The Gen2 helper checks that the proprietary driver responds to `nvidia-smi`
and reads the link speed. If retraining is needed, it checks for open GPU
clients, then holds a temporary NVML client while the module sets the GPU-side
policy and requests ordinary upstream retraining. It allows one further
attempt only if the link remains healthy at Gen1 with its original width;
before that attempt it restores policy without another adoption write.
Before retraining, the kernel module checks the compute selectors, GSP halt
register and link state. Its runtime mode
uses existing PCI decoding and leaves the native driver's PCI enable count
unchanged.

`--module /path/cmp40_preboot.ko` on the Gen2 helper selects a local matching
build instead of the installed module. An already active Gen2 link completes
with reads only. Check live `LnkCap/LnkCap2/LnkSta`, native health and a DMA or
compute workload afterward. Maximum-speed reports can remain stale after the
capability changes: the test retained a sysfs `max_link_speed` of 2.5 GT/s even
while actual transfers used Gen2 x16 at about 6.8 GB/s.

The helper is explicit and one-shot; no automatic service is installed or
enabled by default. Other cards, driver versions, NVIDIA reinitialization and
suspend/resume need separate validation. Automatic integration must apply
Gen2 after the first native NVIDIA initialization, before GPU clients start.

An optional systemd unit and boot wrapper live in [`systemd/`](systemd/). The
wrapper checks that no failure guard exists, unloads `cmp40_preboot` only when
it is already loaded in `mode=unlock` with `unlock_error=0` and
`resources_retained=N`, loads `nvidia` (udev may bind it only after the unit
starts) and runs `gen2.sh` before display managers,
`nvidia-persistenced`, container runtimes, and `pve-guests`. Add `cmp40.nogen2`
or `cmp40.skip` to the kernel command line to skip it for one boot. To install
and enable it after confirming manual `gen2.sh` works on your system:

```bash
sudo install -Dm755 linux/preboot/gen2.sh /usr/lib/cmp40-unlock/gen2.sh
sudo install -Dm755 linux/preboot/systemd/cmp40-gen2-boot.sh /usr/lib/cmp40-unlock/cmp40-gen2-boot.sh
sudo install -Dm644 linux/preboot/systemd/cmp40-gen2.service /etc/systemd/system/cmp40-gen2.service
sudo systemctl daemon-reload
sudo systemctl enable cmp40-gen2.service
```

If more than one `10de:1f0b` GPU is present, set `CMP40_GPU=0000:xx:xx.0` in
`/etc/default/cmp40-gen2`. Offline wrapper tests pass, and live boot with
`cmp40_preboot` and proprietary NVIDIA `620.70.06` confirmed
`cmp40-gen2.service`.

### Pre-driver research controls

`unlock.sh` accepts three optional cold-boot controls:

- `--gen2 prepare`: apply policy and verify live Gen2 capability.
- `--gen2 targets`: also set TLS=2 on the GPU and its upstream port.
- `--gen2 retrain`: also request ordinary upstream retraining.

The default remains `gen2=off`, including in the mkinitcpio hook. The masked
policy updates MISC, CYA, CFG and PL. When XP3G PLM is `ffffffff` and the
registers are readable, it also sets VAL0 `0x8e120=0` and OVR0 `0x8e110=1`.
Other PLM states use the established CMP40 subset. Adoption (`0x8872c=6`)
comes last and is skipped when live capability already supports Gen2, while
policy restoration still runs. The explicit `--gen2-policy windows` variant
retains the Windows full MISC/CYA values.

With the earlier implementation, pre-driver training reached Gen2, but native
CPU-RM reset the policy to Gen1.
The subsequent cold control established that late Gen2 works from the stock
Gen1 capability state without preliminary PCIe preparation.

Early preparation remains an optional comparison for other platforms,
including the Gen2 training reports in
[discussion #10](https://github.com/Cyridd/cmpunlocker/discussions/10) and the
[Alder Lake audit](../../docs/research/PCIE_LINK_DISABLE_AUDIT.md). An early
policy setup could affect native initialization or capability sampling;
neither report has yet been fixed by this experiment. The
[hardware report](../../docs/research/CPU_RM_PCIE_GEN2.md#early-preparation-on-other-platforms)
describes the cold-boot controls. The reported open/GSP path is a separate
comparison with the proprietary driver.

Gen2 outcomes are recorded separately in `gen2_error`, `gen2_device_ok` and
`gen2_link_status`; compute unlock has its own `unlock_error`. A Gen2 timeout
never enters the Booter FLR error path. Failed training restores the original
TLS fields on both ends; GPU-side policy remains available for diagnosis.
Both link ends must report the same speed and the original width. Raw PCI
access uses the discovered capability offset, so a cached v1 flag does not
hide a live v2 capability. TLS writes still require live v2 and Gen2 support;
the code never changes Linux's PCI cache. CCC, ASPM, HASD/HAWD and `0x88610`
are preserved. All Gen2 modes use the actual upstream port and ordinary
Retrain Link, without Link Disable or driver reprobe. The existing
`tools/cmp40hx-driver-reprobe-gen2.sh` depends on the patched open driver's
Gen2 setup running again at probe time, so use the runtime Gen2 helper for this path.

## Opt-in PCIe Gen3 unlock (volatile fuse-shadow override)

An explicit opt-in PCIe Gen3 x16 path is available for TU106 CMP 40HX without
soldering or OTP programming. The default compute unlock (`gen3=0`) and the
Gen2 helper remain unchanged.

The Gen3 path uses the 4-gate `v67-tu106-l3-audit-610.43.03.bin` asset
(`DEBUGCTRL_PLM`, `FLOORSWEEP_PLM`, `XVE_B_PLM`, `XP3G_PLM0`); `WDATA_PLM` and
`FUSETIME_PLM` stay closed at L3 and `FUSEWDATA` is never written. During
`mode=unlock gen3=1`, `cmp40_preboot` snapshots `0x021100..0x021ffc`, clears
the silicon `DISABLE_SW_OVERRIDE` latch by resensing Row 0/1 with `DEBUGCTRL`
bit 5 set, enables `EN_SW_OVERRIDE = 1`, restores all non-masked Row-0 security
shadows (returning SEC2 and GSP `SCP_CTL_STAT` to production mode), clears the
three Gen3 disable fuse shadows (`0x021250`, `0x02157c`, `0x021580`), enables
`OPT_SM_TTU_EN` (`0x021168`), clears all seven `OPT_SM_SPEED_SELECT_*` shadows
(`0x0217d4..0x0217ec`), clears only non-defective/non-CP TPC disables across
`GPC0..2` (`0x021760..0x021768`, unlocking 36 SMs / 2304 CUDA cores on healthy
dies while keeping defective TPCs disabled), applies Gen3 XVE/XP/XP3G policy,
and closes all four PLM gates before driver handoff.

Adding `devid_swap=1` (`unlock.sh --gen3 --devid-swap`, or `cmp40.devid_swap`
alongside `cmp40.gen3` on the kernel command line) also clears
`OPT_DEVID_SW_OVERRIDE_DIS` (`0x021584 = 0`) and swaps `OPT_PCIE_DEVIDA/B`
automatically based on the active SM count (`36 SM -> 0x1f07/0x1f47` RTX 2070;
`34 SM -> 0x1f06/0x1f46` RTX 2060 SUPER). Active SM count and PCI Device ID are
exported via `/sys/module/cmp40_preboot/parameters/active_sms` and
`active_devid`.

Adding `display=1` (`unlock.sh --gen3 --display`, or `cmp40.display` alongside
`cmp40.gen3` on the kernel command line) selects the 7-gate
`v67-tu106-display-610.43.03.bin` payload (`DEBUGCTRL_PLM`, `XVE_B_PLM`,
`XP3G_PLM0`, `FLOORSWEEP_PLM`, `PMGR_E5C4_PLM`, `PMGR_E2B0_PLM`,
`PMGR_E2B4_PLM`) and runs the experimental volatile PDISP/UPHY/PMGR
display-output unlock ported from the Windows EFI. This option is restricted to
ASUS CMP 40HX cards with subsystem `1043:8804`; other boards are rejected with
`-EOPNOTSUPP` before any GPU writes. It never writes `FUSE_WDATA` or programs
OTP fuses. After closing all seven gates, it restores J5 I2C3 routing and
exports readiness via `/sys/module/cmp40_preboot/parameters/display_ready`.

### Software VBIOS override on Linux (NVIDIA 620+)

For complete, end-to-end Linux display setup and recovery steps, use the [Linux display-output guide](DISPLAY_OUTPUT.md). The two Manjaro hardware results are separate profiles:

| Profile | Software Option ROM / Device ID | Physical output tested | Confirmed desktop | Driver mode |
|---|---|---|---|---|
| **V19 / J1** | V19 generated from a verified CMP 40HX stock dump; original `10de:1f0b` retained | Native J1 DisplayPort | 1920x1080 | CPU-RM / GSP disabled |
| **Retail RTX 2070 / J5** | ASUS #222744 retail Option ROM plus volatile `10de:1f0b` → `10de:1f07` swap on a 36-SM board | J5 DVI-D through a passive DVI-D-to-HDMI adapter | 1920x1080 at approximately 74.97 Hz | CPU-RM / GSP disabled |

Do not mix the generated Option ROMs or their NVIDIA modprobe configurations. The retail image is not validated on an unswapped `1F0B` device, and the J5 result does not establish J5 output for the V19 profile. For the retail/J5 boot sequence, the initramfs flags perform the early unlock, but the generic initramfs wrapper does not unload `cmp40_preboot`; the completed helper must be unloaded and verified absent before NVIDIA's first probe. The exact sequence is in [section 13 of the display guide](DISPLAY_OUTPUT.md#13-alternate-tested-profile-retail-rtx-2070-option-rom--devid-swap--j5).


Unlocking the display hardware alone leaves connectors unconfigured because the
stock ASUS CMP 40HX VBIOS removes the display connector, GPIO, and DisplayPort
tables. Proprietary NVIDIA Linux drivers with `NVreg_RegistryBinaryFilePerDevice`
(such as `620.85.02`) load per-device binary registry keys from
`/lib/firmware/nvidia/` during PCI probe and apply the `vbios` key before
reading the ROM image.

The default `rtx2070` profile in `linux/preboot/display_vbios.py` extracts and
verifies the unmodified 328,192-byte Option ROM from the retail ASUS
`DUAL-RTX2070-O8G-EVO-V2-D2IS` VBIOS (same ASUS CG161P Rev. 2.00 PCB), which is
downloaded separately from
[TechPowerUp VGA BIOS #222744](https://www.techpowerup.com/vgabios/222744/222744)
([direct `.rom` download](https://www.techpowerup.com/vgabios/222744/222744.rom)):

- Full ROM SHA-256 (`1,047,040` bytes):
  `ad8495fd3b7589627e8a16d4308381ef3f9b045314cf6e2007db419ec1e24e3b`
- Extracted Option ROM SHA-256 (`328,192` bytes):
  `a8285770f7596da6aa0aa517580e2ed4a563fa44024852f6d24dbe468741ca8a`
- Generated software override SHA-256 (`328,192` bytes):
  `4be920583b1e8b65fb6221968c264bc7458341a24dd65b9a50bf0a561107ee74`

The generator selects DP level table 0 for native J1 DisplayPort, as in V19
and V19 DP++. It keeps J1 DP++ and configures J5 as single-link HDMI-A for
a passive DVI-D to HDMI adapter. It recalculates the first segment checksum
and verifies the software copy. The source file, 0dB fan policy and
`LPWR_PCIE` Gen3 table (`byte8 = 0xf8`) stay unchanged.

Without `--no-gsp`, the generated configuration enables GSP
(`NVreg_EnableGpuFirmware=1`) and omits the extra display
`RegistryDwords`, `NVreg_EnablePCIeGen3=1` and `RMPcieLinkSpeed=0x5`.
The retail PCIe table handles link speed changes without a manual
`gen3.sh` retrain. The confirmed Manjaro J5 test used CPU-RM, so the
reproduction command below explicitly passes `--no-gsp`. **Never flash this
image to SPI.**

```bash
python3 linux/preboot/display_vbios.py \
  -i /path/to/222744.rom \
  -o linux/preboot/build/rtx2070-evo-v2-optrom.bin \
  --gpu 0000:10:00.0 \
  --profile rtx2070 \
  --no-gsp \
  --modprobe-out linux/preboot/build/99-cmp40hx-display.conf
```

The resulting `/etc/modprobe.d/99-cmp40hx-display.conf` contains only:

```text
options nvidia NVreg_EnableGpuFirmware=0
options nvidia NVreg_RegistryBinaryFilePerDevice="pci=0000:10:00.0;vbios=cmp40hx/rtx2070-evo-v2-optrom.bin"
options nvidia_drm modeset=1
```

Pass `--no-gsp` to select CPU-RM (`NVreg_EnableGpuFirmware=0`), or
`--extra-dword Key=Val` if a per-device RM dword is needed. Legacy stock-ROM
profiles (`--profile v19` for native J1 DP / J5 HDMI and `--profile dpplus` for
passive J1 DP++ using a stock CMP 40HX dump) remain available as a fallback.
Note that kernel command line parameters override `/etc/modprobe.d/` for the
same module parameter. Install the firmware file under
`/lib/firmware/nvidia/cmp40hx/` and the modprobe file under `/etc/modprobe.d/`
(rebuild the initramfs if `nvidia` is loaded from it). The retail Option ROM
has now been tested on one 36-SM ASUS CG161P Rev. 2.00 with a volatile `0x1f07`
swap: J1 DP++ was tested on CachyOS, and J5 DVI-D through a passive
DVI-D-to-HDMI adapter was tested on Manjaro `6.18.44-1-MANJARO` with NVIDIA
`620.85.02`. These are separate configurations; they do not establish
unswapped `1F0B`, `1F06`, other PCB revisions or universal connector
compatibility. The Manjaro J5 run used CPU-RM and
`cmp40.gen3 cmp40.display cmp40.devid_swap`. See
[`docs/research/CMP40_DISPLAY_OUTPUT_PROBE.md`](../../docs/research/CMP40_DISPLAY_OUTPUT_PROBE.md)
for board details and measurements.

The same step sets `OPT_SM_TTU_EN` (`0x021168`), which enables the RT cores.
With `gen3=0` they stay disabled. See
[RT-core unlock](../../docs/rt-cores.md).

Build the module and the standalone RM speed helper (`build/cmp40_pcie_speed`):

```bash
make -C linux/preboot
```

Run the three-step sequence from a cold boot with no GPU driver bound:

```bash
sudo ./linux/preboot/unlock.sh --gpu 0000:10:00.0 --gen3
sudo modprobe -r cmp40_preboot
sudo modprobe nvidia NVreg_EnablePCIeGen3=1 NVreg_RegistryDwords="RMPcieLinkSpeed=0x5"
sudo ./linux/preboot/gen3.sh --gpu 0000:10:00.0
```

Passing `--load-nvidia` together with `--gen3` to `unlock.sh` loads `nvidia`
with `NVreg_EnablePCIeGen3=1` and `NVreg_RegistryDwords="RMPcieLinkSpeed=0x5"`
automatically. `gen3.sh` checks driver health and live Gen3 capability, then
calls `build/cmp40_pcie_speed` to request Gen2 followed by Gen3 via
`NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED` (`0x20801805`). Immediately after
`modprobe nvidia`, RM can briefly return `0x56` (`NV_ERR_NOT_SUPPORTED`) while
PCIe link management settles; `cmp40_pcie_speed` retries transient statuses
(`0x56`, `0x53`, `0x0c`, `0x5e`) up to 15 times at 1 s intervals by default
(configurable via `--retries` and `--retry-delay-ms`).

### Automatic boot-time Gen3 (initramfs and systemd)

The `mkinitcpio`, `dracut`, and `initramfs-tools` hooks keep `gen3=0` by
default. To run the volatile Gen3 fuse-shadow unlock automatically at boot:

1. Install `cmp40_preboot` and the 4-gate `v67-tu106-l3-audit-610.43.03.bin`
   from the same revision, then rebuild the initramfs.
2. Add `cmp40.gen3` to the kernel command line. The initramfs wrapper passes
   `gen3=1` and checks `gen3_ready=Y` before removing the driver failure guard.
3. Configure NVIDIA Gen3 registry parameters in `/etc/modprobe.d/`:

```text
options nvidia NVreg_EnablePCIeGen3=1 NVreg_RegistryDwords="RMPcieLinkSpeed=0x5"
```

4. Install and enable the optional systemd unit in [`systemd/`](systemd/)
   (disable `cmp40-gen2.service` if it was previously enabled):

```bash
sudo install -Dm755 linux/preboot/gen3.sh /usr/lib/cmp40-unlock/gen3.sh
sudo install -Dm755 linux/preboot/build/cmp40_pcie_speed /usr/lib/cmp40-unlock/cmp40_pcie_speed
sudo install -Dm755 linux/preboot/systemd/cmp40-gen3-boot.sh /usr/lib/cmp40-unlock/cmp40-gen3-boot.sh
sudo install -Dm644 linux/preboot/systemd/cmp40-gen3.service /etc/systemd/system/cmp40-gen3.service
sudo systemctl daemon-reload
sudo systemctl enable cmp40-gen3.service
```

Add `cmp40.nogen3` or `cmp40.skip` to the kernel command line to bypass
`cmp40-gen3.service` for one boot. Set `CMP40_GPU=0000:xx:xx.0` in
`/etc/default/cmp40-gen3` if more than one `10de:1f0b` GPU is present.

Validated on one ASUS CMP 40HX 8 GB (VBIOS `90.06.67.00.06`) with Linux kernel
`7.3.9` and proprietary NVIDIA `620.70.06` in both CPU-RM
(`NVreg_EnableGpuFirmware=0`: 12.47 GB/s H2D, 13.17 GB/s D2H) and GSP-ON
(`NVreg_EnableGpuFirmware=1`: 11.62 GB/s H2D, 13.18 GB/s D2H) modes, with
hardware Gen3 equalization (`LnkSta2: EqualizationComplete+`), zero PCIe
replays, and zero AER/NVRM errors. See
[`docs/research/PCIE_GEN3_CMP40HX_RESEARCH.md`](../../docs/research/PCIE_GEN3_CMP40HX_RESEARCH.md)
for the hardware measurements and caveats.

## Boot ordering and removal

To reproduce the earlier GSP-OFF tests, select the driver mode in modprobe configuration:

```text
options nvidia NVreg_EnableGpuFirmware=0
```

Automatic unlock must run **before the first NVIDIA probe**, with this module,
its firmware and any SHA-256 crypto dependency available. A
`softdep nvidia pre: cmp40_preboot` alone does not check `unlock_error` and
does not guarantee ordering when NVIDIA is loaded from an initramfs. Use
the [mkinitcpio hook](#automatic-unlock-with-mkinitcpio) for the supported
systemd initramfs setup. Other initramfs implementations need their own guarded
early-boot integration, including the shell, modprobe/modinfo, firmware and
crypto dependencies. No automatic setup is enabled by default.

The Windows EFI's `--return-to-bootloader` option is retained as another
pre-OS route, but native Linux acceptance here was measured with this Linux
module. Do not apply both paths in the same boot.

To stop using the unlock, boot without the helper, remove its module from
`/lib/modules/<kernel-version>/extra/`, remove only
`/lib/firmware/cmp40-preboot/610.43.03/`, undo your boot/modprobe configuration,
run `depmod -a`, and rebuild any affected initramfs. A power cycle clears
the hardware unlock. Leave the installed NVIDIA driver files intact.

## Attribution

The GPL-2.0-only pre-driver module and firmware tooling derive from
[nlzy/turing-unlock](https://github.com/nlzy/turing-unlock), commit
`417f333263ff169e8f449c931b70db9dfd7b8ef4`, with CMP40HX-specific parsing,
asset verification, handoff and small-WPR changes. The selector
payload is MIT; NVIDIA source assets and binary firmware keep their respective
terms. License copies are in [licenses/](licenses/), and the extracted NVIDIA
firmware notice accompanies the prepared assets.
