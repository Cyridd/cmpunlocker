# Linux installation guide

This guide covers the Linux half of the project: open-kernel-module patch
sets for NVIDIA `580.173.02`, `610.57.04`, `615.71.09`, `615.78.08` and `620.70.06` (default), installed
by [`install.sh`](../install.sh), plus the optional userspace pipeline patch in
[`cmp_glcore_patch/`](../cmp_glcore_patch/README.md).

The earlier 620.70.06 patch series passed build/offline checks and manual
runtime tests for compute, Gen2 x16, 8 GiB BAR1 and a CUPTI hardware counter.
The Gen2 engine updated on 2026-11-08 passed hardware validation. Its
[shared implementation](research/CPU_RM_PCIE_GEN2.md#shared-gen2-engine-0170)
is used by all five open patch sets and the pre-driver module.
The first normal Gen2 pass failed in that session; subsequent initializations
passed. Automatic cold-boot startup remains unverified. See
[the Booter report](research/615_BOOTER_COMPATIBILITY.md).

For the Windows/UEFI procedure, see [`windows/README.md`](../windows/README.md) instead.

For the **proprietary Linux driver**, use the separate
[`linux/preboot/README.md`](../linux/preboot/README.md). That pre-driver module
is validated with 610.43.03, 615.78.08 and 620.70.06 and does not patch NVIDIA's
driver. The 620 tests confirmed native initialization, compute and runtime
Gen2 after driver unload. A later cold-boot control confirmed the mkinitcpio
hook before the first NVIDIA load and runtime Gen2 with the previous engine.
Keep the pinned 610.43.03 pre-driver assets.
`install.sh` below continues to target the open kernel modules.

## 1. Prepare the environment

The installer is distribution-agnostic: it does not install packages or
require a specific package manager. Install the prerequisites with the package
manager used by your distribution, then run the same `install.sh` command.
You need a matching kernel headers/devel package, a C toolchain, `make`, GNU
`patch`, `tar`, `sha256sum`, `pciutils`, `kmod`/`depmod`, and `curl` or `wget`
if the NVIDIA source is downloaded automatically. The installed NVIDIA
userspace and firmware must match the selected driver version: `580.173.02`,
`610.57.04`, `615.71.09`, `615.78.08` or `620.70.06`.
On Ubuntu, the `nvidia-*-615-server-open` packages ship `615.71.09`.
The distribution's NVIDIA installation must provide a compatible open kernel
module stack; this project does not install the NVIDIA driver or firmware.

The open modules require GSP ON. When switching from the pre-driver module, remove any `NVreg_EnableGpuFirmware=0` override from modprobe configuration or the
kernel command line and disable the `cmp40-unlock` initramfs hook before
installation. `install.sh` rebuilds the initramfs but does not change those
settings. Confirm GSP firmware 620.70.06 after boot when selecting that release.

### Arch Linux / CachyOS

```bash
sudo pacman -S --needed base-devel pciutils patch curl \
  ca-certificates tar gzip xz bzip2 kmod bc flex bison libelf openssl

# Standard Arch kernel:
# sudo pacman -S linux-headers
# For CachyOS, install the headers matching the running kernel instead:
# sudo pacman -S linux-cachyos-headers
# sudo pacman -S linux-cachyos-bore-headers
# sudo pacman -S linux-cachyos-lto-headers
```

### Ubuntu / Debian

```bash
sudo apt update
sudo apt install build-essential linux-headers-$(uname -r) pciutils patch \
  curl ca-certificates tar gzip xz-utils bzip2 kmod \
  bc flex bison libelf-dev libssl-dev
```

Ubuntu builds the NVIDIA open modules with its own kernel-specific fixes, kept
as `PATCH`/`PATCH_MATCH` entries in the `dkms.conf` of `nvidia-dkms-*-open`.
Ubuntu 26.04 `7.0.0` kernels need them for `615.71.09`. Pass that DKMS source
with `--dkms-source`: the installer applies the entries matching the target
kernel to `kernel-open/` before the CMP 40HX patches, as DKMS would. The package
version must match the installed driver; the package does not have to be
installed:

```bash
apt-get download nvidia-dkms-615-server-open
dpkg-deb -x nvidia-dkms-615-server-open_*.deb ubuntu-dkms
sudo ./install.sh --driver-version=615.71.09 \
  --dkms-source="$PWD/ubuntu-dkms/usr/src/nvidia-615.71.09"
```

### Fedora / RHEL / Rocky / AlmaLinux

```bash
sudo dnf group install "Development Tools"
sudo dnf install kernel-devel-$(uname -r) kernel-headers \
  pciutils patch curl ca-certificates tar gzip xz bzip2 kmod dracut \
  bc flex bison elfutils-libelf-devel openssl-devel
```

### openSUSE

```bash
sudo zypper install -t pattern devel_basis pciutils patch curl \
  ca-certificates tar gzip xz bzip2 kmod dracut bc flex bison \
  libelf-devel libopenssl-devel
# Also install the -devel package matching the running kernel flavor,
# for example kernel-default-devel.
```

Other Linux distributions need the equivalent packages. The installer only
requires the standard Linux module build layout and accepts a non-standard
kernel build directory through `KERNEL_HDRS`.
The unlock itself is hardware- and driver-version-specific; the commands
above cover common packaging layouts, but distro kernels and NVIDIA packages
still need to be tested on the target system.

Verify that the 40HX is detected:

```bash
lspci -nn | grep -i nvidia   # expected: 10de:1f0b
```

## 2. Obtain the source code

**Option A — automatic download (recommended):**

`install.sh` downloads `open-gpu-kernel-modules` for the selected driver version
(`620.70.06` by default) from GitHub and verifies its SHA256.

Select another supported version with `--driver-version=VER` or the
`NVIDIA_VERSION` environment variable:

```bash
sudo ./install.sh --driver-version=610.57.04
sudo env NVIDIA_VERSION=580.173.02 ./install.sh
```

**Option B — place a local archive:**

If you do not want the script to download the source automatically, place one of the following archives next to `install.sh` (replace `620.70.06` with the selected version):

- `open-gpu-kernel-modules-620.70.06.tar.gz`
- `NVIDIA-620.70.06.tar.xz`
- `NVIDIA-kernel-module-source-620.70.06.tar.xz`
- `NVIDIA-kernel-module-source-620.70.06.tar.bz2`

The official GitHub `.tar.gz` archives are verified automatically:

| Version | SHA256 |
|---|---|
| `580.173.02` | `a2cd41cf100a81d90de9d5ca192b828ed8a63408330acef7931df00487acd82f` |
| `610.57.04` | `619d7b5ce1f79c3211afdbf87d02b2174d268b10d005c5b8f994be22299be681` |
| `615.71.09` | `caf48cda7d5fe7374d1d24ca4a90efb4dc783eefabfad5fa4b64fdc24213b62a` |
| `615.78.08` | `eac0ecd52facab28ad2963cf7e03ae8d2289d596ad590c703b5f72d65899e2bf` |
| `620.70.06` | `bc9fa156dcdc5e0ed19c3c9ea70cfe2b8c9a0fdc415426af1ba5c3a1f9a7238d` |

For a differently named or compressed local archive, provide its own digest
explicitly; the installer will not silently accept an unverified archive:

```bash
sudo env SOURCE_SHA256=<sha256-of-your-archive> ./install.sh --no-download
```

## 3. Install

```bash
chmod +x install.sh
sudo ./install.sh
```

The installer performs:

`download → SHA256 verification → patch application → kernel module build → installation`

Patches are applied with GNU `patch -p1`; the NVIDIA source is treated as a
source tree, not as a Git checkout. This also works when the source directory
is located inside another Git repository.

The patched modules are installed under:

`/lib/modules/$(uname -r)/updates/cmpunlocker/`

The installer applies the patch set for the selected version from
`patches/<version>/`:

- `0001-cmp40hx-unlock.patch`
- `0002-cmp40hx-pcie2-unlock.patch` (or `0002-cmp40hx-pcie2-diagnostic.patch` with `--pcie-diagnostic`)
- `0003-cmp40hx-rebar-unlock.patch`
- Optional `0004-cmp40hx-profiling-unlock.patch` with `--profiling` (615.71.09,
  615.78.08 and 620.70.06; CUPTI support was confirmed on both, and a range-profiling
  hardware counter was verified on 620).
- Optional `0005-cmp40hx-pipeline-unlock.patch` with `--pipeline-unlock` (all
  five supported versions; clears RM `0x20810107` response byte 1 for CMP 40HX
  in `binapiControl_IMPL`, confirmed on `620.70.06` with response `01 00`).

The diagnostic PCIe patch is available for `610.57.04`, `615.71.09`, `615.78.08` and `620.70.06`; the
`580.173.02` set has no diagnostic variant.

This installs only the kernel-module patches. With `--pipeline-unlock`, no
userspace `LD_PRELOAD` shim or `cmp_glcore_patch` copy is needed on open
modules. Without `--pipeline-unlock` (or on the proprietary driver), use
[`linux/rm_pipeline_shim/`](../linux/rm_pipeline_shim/README.md) or the legacy
[`cmp_glcore_patch/`](../cmp_glcore_patch/README.md).
For the optional profiling patch and CUPTI checks, see
[`CMP40_PROFILING.md`](research/CMP40_PROFILING.md).
It also does not install or replace the NVIDIA userspace driver or firmware;
install a matching NVIDIA stack through your distribution first.

Useful options and environment overrides:

```bash
sudo ./install.sh --driver-version=620.70.06
sudo ./install.sh --pcie-diagnostic
sudo ./install.sh --profiling
sudo ./install.sh --pipeline-unlock
sudo ./install.sh --source-dir=/absolute/path/to/open-gpu-kernel-modules-620.70.06
sudo ./install.sh --no-download
sudo env KERNEL_UNAME=6.12.1-custom KERNEL_HDRS=/path/to/kernel/build ./install.sh
sudo env JOBS=4 INITRAMFS_TOOL=dracut ./install.sh
```

`KERNEL_HDRS` defaults to `/lib/modules/$(uname -r)/build` and then
`/usr/lib/modules/$(uname -r)/build`. `INITRAMFS_TOOL=auto` follows the
distribution configuration: it uses `mkinitcpio` when its configuration is
present, `update-initramfs` on Debian-style systems, and otherwise `dracut`
when available (or `mkinitrd` on systems that provide only that command).
Use `INITRAMFS_TOOL=none` only when you will rebuild the initramfs yourself.
`JOBS` controls parallel compilation and must be a positive integer.
`--no-download` uses an existing source directory next to the installer or a
local source archive; the archive is still SHA256-verified.

## 4. Cold reboot (required)

```bash
sudo shutdown -h now
```

A full power-off is recommended. Do not rely on a simple warm reboot when validating the unlock. If an earlier experimental build containing the Link Disable sequence was installed, reinstall the current patch and perform a full cold power-off before testing again.

## 5. Verify

```bash
sudo dmesg | grep CMP40
```

For the compute unlock, expect messages containing:

```text
SS0=0x88888888
SS1=0x00000008
FECS_PLM=0xffffff8f
```

For the PCIe unlock, the log records `post_booter`, `gsp_ready` and
`post_rm_init`. A successful final result has `result=0 device_ok=1`, and
the GPU and upstream link must agree on speed and retain their original width.
`CAP2=00000006` alone does not show that the link trained to Gen2.

The default early stage applies policy and sets both TLS fields. The later
stages restore policy after GSP initialization and request normal upstream
retraining after `rm_init_adapter`, with at most two attempts. For a controlled
comparison, the NVIDIA module parameter `cmp40_gen2_early` selects:

| Value | Post-Booter operation |
|---|---|
| `0` | Policy only |
| `1` (default) | Policy and TLS=2 on both ends |
| `2` | Policy, both TLS fields and one early retrain |

Value `2` is based on the CMP50HX X99 report. Its early poll lasts at most
200 ms. A healthy Gen1 timeout retains TLS=2 for the later stage; other
failures restore the saved targets. The
GSP-ready stage only restores policy. Neither RM callback sleeps or allocates
memory. CCC/ASPM and `0x88610` remain unchanged.

Check the actual link:

```bash
sudo lspci -vvv -s 10:00.0 | grep -iE 'LnkCap|LnkSta|LnkCtl2'
```

Expected:

```text
LnkSta: Speed 5GT/s, Width x16
LnkCtl2: Target Link Speed: 5GT/s
```

Also verify the GPU is usable:

```bash
nvidia-smi
```

If the diagnostic log shows `CAP2=00000002` after cold boot and the GPU is
otherwise healthy, the optional `.04` recovery experiment can be run from a
root shell after stopping GPU clients:

```bash
sudo ./tools/cmp40hx-driver-reprobe-gen2.sh --confirm-driver-reprobe
```

This resets the NVIDIA driver for the selected GPU. A disabled-by-default
experimental systemd unit is provided separately; neither the helper nor the
unit is installed by `install.sh`. Review the warnings and full procedure in
[`research/PCIE_GEN2_DIAGNOSTIC.md`](research/PCIE_GEN2_DIAGNOSTIC.md) before use.

## Optional: pipeline throttle unlock

For open kernel modules, pass `--pipeline-unlock` when running `install.sh`:

```bash
sudo ./install.sh --pipeline-unlock
```

That applies `0005-cmp40hx-pipeline-unlock.patch` in `binapiControl_IMPL` and
clears CMP 40HX RM `0x20810107` response byte 1 in the kernel driver, so no
`LD_PRELOAD` wrapper or modified `libnvidia-glcore.so` is required.

If you installed the open modules without `--pipeline-unlock` (or run the
proprietary Linux driver), build and preload the version-independent RM shim in
[`linux/rm_pipeline_shim/README.md`](../linux/rm_pipeline_shim/README.md):

```bash
./linux/rm_pipeline_shim/build.sh
LD_PRELOAD="$PWD/linux/rm_pipeline_shim/build/libcmp40_rm_pipeline_shim.so" program args...
```

The older local `libnvidia-glcore.so` binary patcher remains available in
[`cmp_glcore_patch/README.md`](../cmp_glcore_patch/README.md) for offline
comparisons and older workflows.

## Optional: power and voltage tuning

Tuning is not part of the unlock. The separate project
[cmp-voltage](https://github.com/Cyridd/cmp-voltage) can set the power limit,
clock offsets and V/F lock on the CMP 40HX on the proprietary driver. It works
with or without the unlock and is not installed by `install.sh`. It uses
private NVIDIA driver interfaces, so check its
[hardware notes](https://github.com/Cyridd/cmp-voltage/blob/main/docs/hardware.md)
for the driver versions it was tested with.

## Removing the patched modules

```bash
sudo ./install.sh --uninstall
```

The installer records what it installed (module names and SHA-256 hashes, the
driver version, and the patch hashes) in
`/var/lib/cmp40hx/install-<kernel>.manifest`. `--uninstall` removes exactly
those files, then runs `depmod` and rebuilds the initramfs. Installs made by
older versions have no manifest; for those the installer lists the files it
found and refuses to delete anything unless you pass `--force`, so it cannot
remove modules that another tool put next to them.

To check an installation without changing anything:

```bash
sudo ./install.sh --verify
```

This compares the installed modules against the manifest and reports any file
that is missing or does not match.

Then reinstall the official NVIDIA driver package if necessary.
