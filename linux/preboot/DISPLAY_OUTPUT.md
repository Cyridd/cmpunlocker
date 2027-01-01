# Linux display output on ASUS CMP 40HX

This guide documents two **separate experimental Linux display profiles** for the proprietary NVIDIA driver on one ASUS CG161P REV. 2.00 / subsystem `1043:8804` board:

- **J1 native DisplayPort / V19:** stock CMP Device ID `10de:1f0b` and a V19 software Option-ROM override generated from a supported CMP 40HX stock dump. The confirmed desktop mode was 1920x1080.
- **J5 DVI-D / retail RTX 2070 / DEVID swap:** volatile `10de:1f0b` → `10de:1f07` swap, plus the retail ASUS RTX 2070 EVO V2 software Option-ROM override (`222744`) and a passive DVI-D-to-HDMI adapter. NVML reported GeForce RTX 2070 and the DRM HDMI connector reported connected.

Both results used Manjaro `6.18.44-1-MANJARO` and proprietary NVIDIA `620.85.02` with GSP disabled, but they are **different configurations**. Sections 2–12 retain the original stock-ID V19/J1 procedure. Section 13 documents the separate retail-ROM/DEVID/J5 path. Do not combine the V19 and retail RTX 2070 modprobe profiles.

This is not a universal compatibility guarantee or a one-click installer. The tests cover one board and do not establish every connector, display mode, adapter, kernel or NVIDIA driver combination.

## 1. Scope, prerequisites and recovery

### Confirmed configuration

| Item | Confirmed configuration |
|---|---|
| GPU | ASUS CMP 40HX / TU106, 8 GiB |
| PCI ID | `10de:1f0b` |
| Subsystem | `1043:8804` |
| PCB | ASUS CG161P REV. 2.00 |
| Connector | Native J1 DisplayPort |
| OS | Manjaro Linux x86_64 |
| Kernel | `6.18.44-1-MANJARO` |
| NVIDIA driver | Proprietary `620.85.02` |
| GSP | Disabled (`NVreg_EnableGpuFirmware=0`) |
| Desktop | KDE Plasma / KWin on Wayland |
| Confirmed mode | 1920x1080 |

### Separate confirmed configuration — retail RTX 2070 / J5 with DEVID swap

| Item | Tested configuration |
|---|---|
| GPU / board | ASUS CMP 40HX / TU106, 8 GiB; CG161P REV. 2.00 |
| Original PCI identity | `10de:1f0b`, subsystem `1043:8804` |
| Active SM count / XVE ID | 36 SM / `0x1f07` |
| NVIDIA identity (NVML) | `NVIDIA GeForce RTX 2070`, `pci.device_id=0x1F0710DE` |
| Software VBIOS | Retail ASUS `DUAL-RTX2070-O8G-EVO-V2-D2IS` Option ROM, `90.06.5A.00.37` |
| Connector | J5 DVI-D with a passive DVI-D-to-HDMI adapter |
| DRM connector | `card1-HDMI-A-2` reported `connected` |
| OS / kernel | Manjaro Linux x86_64 / `6.18.44-1-MANJARO` |
| NVIDIA driver | Proprietary `620.85.02` |
| Pre-driver module | `cmp40_preboot` 0.17.0; `cmp40.gen3 cmp40.display cmp40.devid_swap` |
| GSP | Disabled / CPU-RM (`NVreg_EnableGpuFirmware=0`) |
| NVML state | 8192 MiB; `Display Active: Enabled` |

On this Manjaro boot, `/sys/bus/pci/devices/0000:03:00.0/device` and `lspci` still showed the originally enumerated `0x1f0b`, while the pre-driver XVE log and NVIDIA NVML reflected `0x1f07`. This was observed on the tested host; verify the swap from the early `xve_id` marker and NVML rather than relying on the cached PCI identity alone.

![Manjaro Linux after the volatile DEVID swap: NVIDIA-SMI identifies GeForce RTX 2070, NVIDIA Settings reports PCI Device ID 0x1f07 and the desktop is running at 1920x1080. The left terminal also shows that lspci still displays the original 10de:1f0b identity.](../../docs/research/evidence/cmp40hx-linux-j5-devid-20270101/CMP40-RTX2070.png)

The NVIDIA Settings screenshot shows a desktop mode of 1920x1080 at approximately 74.97 Hz. Its PCIe Generation and maximum link-width/speed fields describe the reported capability, not a live negotiated `LnkSta` measurement.

The guide does **not** claim that the stock-ID V19 profile validates the retail RTX 2070 ROM, J5 output, 4K, high refresh, DSC, other subsystem IDs or other PCB revisions. The separate section 13 result is also limited to one board and one adapter.

### Required software

- x86-64 Linux.
- Matching kernel headers for every kernel you intend to boot.
- `git`, `make`, a C compiler and the kernel's configured compiler toolchain.
- `pciutils` (for `lspci` and `setpci`).
- Python 3.11 or newer.
- `zstd`.
- The proprietary NVIDIA kernel driver and matching userspace stack. The tested version was `620.85.02`; the software binary registry override requires a driver supporting `NVreg_RegistryBinaryFilePerDevice` (620+).
- Root access for installation and initramfs configuration.

Package names vary by distribution. On Debian/Ubuntu, the base build tools and common dependencies are typically installed with:

```bash
sudo apt install git build-essential python3 zstd pciutils dkms "linux-headers-$(uname -r)"
```

On Manjaro/Arch, install the common tools with pacman:

```bash
sudo pacman -S --needed git base-devel python zstd pciutils dkms
```

Also install the headers package that exactly matches the kernel selected for boot (for example, the matching `linux-headers` or `linux-lts-headers` package). DKMS is optional; omit it if you plan to use the manual per-kernel module copy only. Confirm that `python3 --version` reports 3.11 or newer.

Check the environment:

```bash
uname -m
uname -r
python3 --version
make --version
zstd --version
readlink -f "/lib/modules/$(uname -r)/build"
modinfo -F version nvidia
modinfo -F license nvidia
```

The NVIDIA module should identify itself as proprietary (`NVIDIA`). If the headers path is missing, install the headers package matching the kernel before building. If Secure Boot is enabled, sign `cmp40_preboot.ko` using a key trusted by the running kernel and your distribution's module-signing process, or disable Secure Boot for the test. The project does not enroll signing keys automatically.

### Recovery requirements

Before changing boot-time GPU initialization:

- Keep a second GPU, SSH access or another independent recovery route.
- Keep a boot entry that does not contain `cmp40.gen3` or `cmp40.display`.
- Keep the stock CMP 40HX VBIOS dump unchanged and backed up elsewhere.
- Keep the monitor's original GPU/port available so you can switch it back if the CMP output remains black.

The early unlock is volatile. It does not program OTP fuses and does not write the physical SPI ROM. **Never flash the generated V19 image to SPI.**

## 2. Obtain and identify the stock CMP 40HX VBIOS

The V19 path starts with a **stock VBIOS dump from the target CMP 40HX**. The project repository does not include a VBIOS dumping utility. Obtain a read-only backup using a trusted tool appropriate for your card, and keep the original file unchanged. Do not use any flashing operation. A retail RTX 2070 ROM downloaded from a BIOS database is not a substitute for the stock CMP 40HX dump used by the V19 profile.

### Read-only backup with NVIDIA NVFlash on Linux

The [TechPowerUp NVIDIA NVFlash page](https://www.techpowerup.com/download/nvidia-nvflash/) publishes a Linux build as well as Windows binaries. Use the x86-64 Linux binary on an x86-64 host. The save operation is `--save`; verify the available options in the `--help` output bundled with the exact release you download, because option syntax can vary between versions. The Linux adapter-list, module-unload and save sequence is also described in this [community Linux NVFlash guide](https://github.com/cyclone-github/nvidia_vbios/blob/main/nvflash_how_to_linux.txt); this is community documentation, not an official NVIDIA procedure.

Extract the archive, enter the Linux x64 directory and make the executable runnable:

```bash
chmod +x ./nvflash
sudo ./nvflash --list
```

Check the adapter list and identify the CMP 40HX. Do not assume index 0 is the CMP. If more than one NVIDIA adapter is listed, record the index that NVFlash assigns to the CMP.

NVFlash may require the NVIDIA kernel modules to be unloaded before it can read the ROM. Only do this while the CMP is **not** driving your active desktop, and keep a recovery GPU that uses a different driver (for example an AMD Radeon), a text console or SSH session available. Unloading the NVIDIA modules also removes NVIDIA display output from any other NVIDIA card. Close GPU workloads first. After noting the adapter index, unload the driver modules:

```bash
sudo rmmod nvidia_drm nvidia_modeset nvidia_uvm nvidia
```

If any module reports that it is in use, stop and identify the process or use a recovery boot; do not force-remove modules.

For a system with one NVIDIA adapter:

```bash
sudo ./nvflash --save cmp40hx-stock.rom
```

For a system with more than one adapter, replace `0` with the actual CMP index from `--list`. This commonly used Linux form is:

```bash
sudo ./nvflash -i0 --save cmp40hx-stock.rom
```

If the specific NVFlash build's help instead documents a long option, use the spelling shown by that build (for example, `--index=0`). Match the index to the CMP shown by `--list`; never assume adapter 0 is the card you intend to save.

The save command is intended to read the current ROM into a file. Verify that the command succeeds and that the file is non-empty:

```bash
stat -c '%n: %s bytes' cmp40hx-stock.rom
sha256sum cmp40hx-stock.rom
```

If NVFlash cannot identify the card, reports an error, or produces an empty/truncated file, stop. Do not try to solve a read failure by running write-enable or flashing commands. In particular, this guide never uses `--protectoff`, `-6` or `nvflash image.rom`. The CMP40HX stock dump must pass the size, duplicate-copy and digest checks below before the V19 patcher will accept it.


The generator accepts either:

- A 327,168-byte Option ROM; or
- A 1,047,040-byte full dump containing two identical 327,168-byte Option-ROM copies at offsets `0x28600` and `0xA1600`.

For a full dump, the two copies must be byte-identical. The generator checks this itself.

Set the path to your own dump and inspect its size:

```bash
ROM=/path/to/your-cmp40hx-stock-dump.rom
stat -c '%n: %s bytes' "$ROM"
sha256sum "$ROM"
```

The V19 patcher deliberately accepts only two known stock Option-ROM digests:

| Extracted stock Option-ROM SHA-256 | Generated V19 SHA-256 |
|---|---|
| `980b52f4220b63acab1f8d34ef018157c16a293402711a6a98cebf215ea9a7b4` | `dfe7ed94af32ba160c79ca43cbbfd66d9cb77dbb5741d1772b27299b0f838e84` |
| `da1bf8b337ccf3a45228dd22b2e6576adf3940f598bf2c9acf191c53acfb5981` | `b295b4acd7bfca82d3da5f86e55f896d4733e609009b1d0aa371d856c5355aec` |

The first V19 image is the one used in the published Linux DisplayPort hardware test. The second digest is accepted by the generator, but that does not establish a successful Linux display test for that ROM.

You can inspect the digest the patcher will use without modifying the dump:

```bash
python3 - "$ROM" <<'PY'
from pathlib import Path
import hashlib
import sys

data = Path(sys.argv[1]).read_bytes()
option_rom_size = 327_168
full_dump_size = 1_047_040

if len(data) == option_rom_size:
    option_rom = data
elif len(data) == full_dump_size:
    first = data[0x28600:0x28600 + option_rom_size]
    second = data[0xA1600:0xA1600 + option_rom_size]
    if len(first) != option_rom_size or first != second:
        raise SystemExit("ERROR: the two Option-ROM copies are missing or differ")
    option_rom = first
else:
    raise SystemExit(
        f"ERROR: unexpected dump size {len(data)}; expected "
        f"{option_rom_size} or {full_dump_size} bytes"
    )

print(f"Option-ROM size: {len(option_rom)} bytes")
print(f"Option-ROM SHA-256: {hashlib.sha256(option_rom).hexdigest()}")
PY
```

If the digest is not in the table, stop. The generator will reject the image intentionally. Do not edit the allowlist or patch an unknown ROM by hand.

## 3. Build the pre-driver module and firmware

Clone the upstream repository and work from its root:

```bash
git clone https://github.com/Cyridd/cmpunlocker.git
cd cmpunlocker
```

Prepare the pinned pre-driver firmware and selector assets:

```bash
python3 linux/preboot/firmware/prepare.py
```

This downloads the pinned NVIDIA 610.43.03 inputs, verifies their SHA-256 values, and extracts only the required assets. The helper reads the compressed archive inside the official `.run` file; it does not execute the NVIDIA installer. A system `zstd` is required. If you already have the exact verified inputs cached, the preparation script also supports `--cache /path/to/inputs --offline`.

Build the module and the standalone PCIe speed helper:

```bash
make -C linux/preboot
```

For a kernel built with Clang/LTO, use:

```bash
make -C linux/preboot LLVM=1
```

Run the project's offline checks before installing:

```bash
make -C linux/preboot offline-test
```

If your running kernel is not the kernel you are building for, set `KDIR` to that kernel's build directory. The kernel module Makefile accepts `KDIR=/lib/modules/<kernel-version>/build`.

Choose **one** module installation method: manual installation or DKMS. Do not combine both for the same kernel.

For manual installation, install the module and generated firmware assets for the running kernel:

```bash
sudo install -d /lib/firmware/cmp40-preboot/610.43.03
sudo install -m 0644 linux/preboot/build/assets/*.bin \
  linux/preboot/build/assets/NVIDIA-FIRMWARE-LICENSE.txt \
  /lib/firmware/cmp40-preboot/610.43.03/

sudo install -d "/lib/modules/$(uname -r)/extra"
sudo install -m 0644 linux/preboot/kernel/cmp40_preboot.ko \
  "/lib/modules/$(uname -r)/extra/"
sudo depmod -a
```

For DKMS, skip the manual `/lib/modules/.../extra/` copy and use the DKMS commands below instead. In either case, keep the generated firmware assets in `/lib/firmware/cmp40-preboot/610.43.03/`.

Verify the display payload:

```bash
sha256sum /lib/firmware/cmp40-preboot/610.43.03/v67-tu106-display-610.43.03.bin
```

Expected digest:

`15e72e1acb212e7cab73b1dbaa681fe7f86197d6eb93df9a1cf34208e1dab3d1`

The DKMS configuration is optional. To rebuild the module automatically for new kernels, install the `dkms` package, then from the repository root:

```bash
sudo install -d /usr/src/cmp40-preboot-0.17.0
sudo cp -a linux/preboot/kernel/. /usr/src/cmp40-preboot-0.17.0/
sudo dkms add -m cmp40-preboot -v 0.17.0
sudo dkms build -m cmp40-preboot -v 0.17.0
sudo dkms install -m cmp40-preboot -v 0.17.0
```

Keep the firmware under `/lib/firmware/cmp40-preboot/610.43.03/` even when using DKMS. If you do not use DKMS, rebuild and reinstall the module after every kernel update. Do not install two different copies of the same module through both manual and DKMS paths.

## 4. Identify the GPU and board

Find the full PCI BDF:

```bash
lspci -Dnn -d 10de:1f0b
```

Set `GPU` to the address shown on your system. The example below is the BDF from the published test; your address can differ.

```bash
export GPU=0000:03:00.0
DEV="/sys/bus/pci/devices/$GPU"

for f in vendor device subsystem_vendor subsystem_device; do
    printf '%s: ' "$f"
    cat "$DEV/$f"
done
```

Expected values:

```text
vendor:           0x10de
device:           0x1f0b
subsystem_vendor:  0x1043
subsystem_device:  0x8804
```

Also inspect the PCI function:

```bash
lspci -nn -s "$GPU" -vv
```

Confirm the physical PCB marking is CG161P REV. 2.00 and that the native J1 DisplayPort connector is populated. A PCI ID or subsystem ID alone cannot prove connector population or board revision.

The CMP must be unbound from any GPU driver before the pre-driver unlock. This command should print no driver path:

```bash
readlink "$DEV/driver"
```

If it prints a path, stop. The helper refuses to operate on a driver-owned GPU and does not detach or reset an initialized card.

The early initramfs hook is restricted to ASUS subsystem `1043:8804`. Do not use this display procedure on another board based only on the matching GPU device ID.

## 5. Generate and install the V19 software VBIOS override

Use the stock dump from section 2. From the repository root, generate the V19 Option ROM and NVIDIA configuration:

```bash
python3 linux/preboot/display_vbios.py \
  --input "$ROM" \
  --output linux/preboot/build/cmp40hx-v19.bin \
  --gpu "$GPU" \
  --profile v19 \
  --no-gsp \
  --modprobe-out linux/preboot/build/99-cmp40hx-display.conf
```

The generator:

- Extracts and checks the stock `10de:1f0b` Option ROM.
- Refuses unknown input digests and mismatched full-dump copies.
- Applies the V19 edits and validates all five ROM segment checksums.
- Checks the final V19 SHA-256 before writing the file.
- Produces the per-device NVIDIA configuration for the selected PCI BDF.

For the stock image used in the published hardware test, the generated file must be 327,168 bytes and have this SHA-256:

```text
dfe7ed94af32ba160c79ca43cbbfd66d9cb77dbb5741d1772b27299b0f838e84
```

Check the output before installing:

```bash
stat -c '%n: %s bytes' linux/preboot/build/cmp40hx-v19.bin
sha256sum linux/preboot/build/cmp40hx-v19.bin
cat linux/preboot/build/99-cmp40hx-display.conf
```

The generated configuration for the V19 profile contains the GSP-OFF setting, PCIe Gen3 RM request, the per-device display compatibility dwords, the per-device `vbios` file reference and NVIDIA DRM modesetting. Keep this generated configuration as a unit; do not copy only selected lines from another profile.

The generator refuses to overwrite existing output files by default. If you deliberately need to regenerate them, first move the previous outputs out of the way or use `--force` after confirming the destination paths.

Install the generated binary image and configuration:

```bash
sudo install -Dm0644 linux/preboot/build/cmp40hx-v19.bin \
  /lib/firmware/nvidia/cmp40hx/cmp40hx-v19.bin
sudo install -Dm0644 linux/preboot/build/99-cmp40hx-display.conf \
  /etc/modprobe.d/99-cmp40hx-display.conf
```

The `vbios` path in `NVreg_RegistryBinaryFilePerDevice` is relative to `/lib/firmware/nvidia/`; therefore the file must exist at:

`/lib/firmware/nvidia/cmp40hx/cmp40hx-v19.bin`

The driver must support `NVreg_RegistryBinaryFilePerDevice` (620+). The tested driver was NVIDIA `620.85.02`. The binary override is passed to the proprietary driver's RM during PCI probe; no SPI write occurs.

Before rebooting, inspect other NVIDIA module configuration and kernel command-line options for conflicting values of `NVreg_EnableGpuFirmware`, `NVreg_EnablePCIeGen3`, `NVreg_RegistryDwords`, `NVreg_RegistryDwordsPerDevice` or `NVreg_RegistryBinaryFilePerDevice`. Kernel command-line module parameters can override `/etc/modprobe.d/` settings. Remove stale display profiles that target the same GPU. Keep a backup of any configuration you remove.


## 6. Choose the boot integration method

For the **first hardware validation**, use the manual one-shot path in section 7. This is the closest reproducible sequence to the published hardware test: the CMP stays unbound, the helper runs, its status is checked, the helper is unloaded, and only then is the proprietary NVIDIA driver loaded.

Do **not** install or enable the automatic initramfs hook for the first manual test. Do not add `cmp40.gen3` or `cmp40.display` to the kernel command line when following the manual path; those flags are consumed by the automatic initramfs wrappers.

### Temporary boot entry for the manual test

Keep your ordinary boot entry unchanged. Create or edit a temporary boot entry so that the CMP is not claimed by NVIDIA or nouveau before you can run the helper.

For a systemd-based boot, add these temporary kernel parameters:

```text
modprobe.blacklist=nvidia,nvidia_drm,nvidia_modeset,nvidia_uvm,nouveau
systemd.unit=multi-user.target
```

For dracut-based initramfs, also use its early-driver blacklist parameter as required by the distribution:

```text
rd.driver.blacklist=nvidia,nvidia_drm,nvidia_modeset,nvidia_uvm,nouveau
```

If NVIDIA kernel modules are explicitly included in the initramfs, remove them from that image as well. The pre-driver README specifically warns that blacklisting `nvidia` alone may be insufficient on GRID/vGPU hosts; include `nvidia_vgpu_vfio` where that component is installed, and keep the vGPU manager and guests stopped.

Boot the temporary entry using the recovery GPU or text console. Re-identify the GPU and set its BDF for this shell; variables from the previous boot do not persist:

```bash
lspci -Dnn -d 10de:1f0b
export GPU=0000:03:00.0
DEV="/sys/bus/pci/devices/$GPU"

cat /proc/cmdline
readlink "$DEV/driver"
test ! -d /sys/module/nvidia && echo "NVIDIA module is not loaded"
test ! -L "$DEV/driver" && echo "CMP is unbound"
```

Replace the example BDF with the CMP address shown by your system. Both `test` checks must pass. If a driver path is printed, or NVIDIA is already loaded, stop. The helper does not detach or reset an initialized GPU.

### Optional automatic initramfs integration

The repository includes early initramfs wrappers for mkinitcpio, dracut and initramfs-tools. They consume the `cmp40.gen3`, `cmp40.display` and optional `cmp40.devid_swap` kernel flags, load `cmp40_preboot`, and check the unlock/readiness values before allowing normal boot to continue.

**Important handoff limitation:** these generic wrappers do not unload `cmp40_preboot` after a successful return. They complete the early hardware operation, but a separate handoff step must unload the completed helper before the proprietary NVIDIA driver probes the GPU. The J5/DEVID test used the kernel flags below and a separate one-shot unload before NVIDIA's first probe. Do not mistake the initramfs success marker for proof that the module has already been unloaded.

For the V19/J1 manual first test, use section 7. For the retail/J5 profile, use the initramfs-plus-manual-handoff sequence in section 13. Do not let NVIDIA or nouveau bind the CMP between the early unlock and the verified helper unload.

#### mkinitcpio

The hook requires `base`, `systemd` and `modconf` in the `HOOKS` array.

```bash
sudo install -Dm644 linux/preboot/mkinitcpio/cmp40-unlock \
  /etc/initcpio/install/cmp40-unlock
sudo install -d /etc/mkinitcpio.conf.d
echo 'HOOKS=(${HOOKS[@]/modconf/modconf cmp40-unlock})' | \
  sudo tee /etc/mkinitcpio.conf.d/20-cmp40-unlock.conf
sudo mkinitcpio -P
```

Preserve existing storage, encryption, keyboard and filesystem hooks. Do not put `cmp40_preboot` in `MODULES`, and keep NVIDIA/nouveau kernel modules out of the initramfs. Inspect the exact image selected by the bootloader:

```bash
lsinitcpio /path/to/the/selected/initramfs | rg 'cmp40|nvidia'
```

It must contain `cmp40_preboot.ko` (possibly compressed), the `cmp40-preboot/610.43.03/` firmware assets including `v67-tu106-display-610.43.03.bin`, `cmp40-initrd-unlock` and `cmp40-unlock.service`. It must not contain `nvidia*.ko` or `nouveau.ko` that could bind the CMP before the unlock.

#### dracut

For a systemd-based dracut initramfs:

```bash
sudo install -d /usr/lib/dracut/modules.d/90cmp40-unlock
sudo install -m 0755 linux/preboot/dracut/90cmp40-unlock/module-setup.sh \
  linux/preboot/dracut/90cmp40-unlock/cmp40-initrd-unlock \
  /usr/lib/dracut/modules.d/90cmp40-unlock/
sudo install -m 0644 linux/preboot/dracut/90cmp40-unlock/cmp40-unlock.service \
  /usr/lib/dracut/modules.d/90cmp40-unlock/
echo 'add_dracutmodules+=" cmp40-unlock "' | \
  sudo tee /etc/dracut.conf.d/20-cmp40-unlock.conf
sudo dracut --regenerate-all --force
```

Keep NVIDIA and nouveau modules out of the initramfs and inspect the generated image using your distribution's dracut inspection tool. Live boot validation on all dracut distributions is not established.

#### initramfs-tools (Debian / Ubuntu / Proxmox)

```bash
sudo install -Dm755 linux/preboot/initramfs-tools/hooks/cmp40-unlock \
  /etc/initramfs-tools/hooks/cmp40-unlock
sudo install -Dm755 linux/preboot/initramfs-tools/scripts/init-top/cmp40-unlock \
  /etc/initramfs-tools/scripts/init-top/cmp40-unlock
sudo update-initramfs -u -k all
```

Keep NVIDIA and nouveau out of the initramfs. Live boot validation on all initramfs-tools systems is not established.

#### Automatic-path kernel parameters

Only for the optional automatic hook, add both tokens to the Linux boot entry:

`cmp40.gen3 cmp40.display`

For GRUB, append both tokens to the existing `GRUB_CMDLINE_LINUX_DEFAULT` value and preserve all current parameters:

```bash
GRUB_CMDLINE_LINUX_DEFAULT="quiet splash cmp40.gen3 cmp40.display"
sudo grub-mkconfig -o /boot/grub/grub.cfg
```

For systemd-boot, append them to the existing `options` line. The one-boot bypass is `cmp40.skip`. For the separate section 13 retail RTX 2070/J5 profile, add `cmp40.devid_swap` as a third token (`cmp40.gen3 cmp40.display cmp40.devid_swap`). Do not add the DEVID token when reproducing the stock-ID V19/J1 path.

## 7. Run the manual pre-driver unlock and hand off to NVIDIA

This is the recommended first-test procedure. Boot the temporary entry prepared in section 6, using the recovery GPU or a text console. Do not boot the automatic initramfs hook for this first manual validation.

After logging in, re-identify the GPU and set its BDF again. Shell variables from a previous login do not survive a reboot:

```bash
lspci -Dnn -d 10de:1f0b
export GPU=0000:03:00.0
DEV="/sys/bus/pci/devices/$GPU"

cat /proc/cmdline
readlink "$DEV/driver"
test ! -d /sys/module/nvidia && echo "NVIDIA module is not loaded"
test ! -L "$DEV/driver" && echo "CMP is unbound"
```

Replace the example BDF with the CMP address shown by your system. Both tests must pass: the NVIDIA module must not be loaded and the CMP must have no driver link. If either check fails, stop and return to the recovery entry.

From the repository root, run the pre-driver unlock. Do **not** add `--load-nvidia`:

```bash
sudo bash linux/preboot/unlock.sh --gpu "$GPU" --gen3 --display
```

The helper refuses a driver-owned target and checks `unlock_error`, `resources_retained`, `gen3_ready` and `display_ready`. Inspect the values immediately:

```bash
cat /sys/module/cmp40_preboot/parameters/{unlock_error,resources_retained,gen3_ready,display_ready}
```

Expected values, in order:

```text
0
N
Y
Y
```

Also inspect the kernel log for the completion markers:

```bash
sudo dmesg | rg 'CMPUNLOCKER|PRE_DRIVER_UNLOCK_PASS|DISPLAY: READY|FUSE_WDATA'
```

The successful test recorded `PRE_DRIVER_UNLOCK_PASS` and `CMPUNLOCKER: DISPLAY: READY devid=0x1f0b`; `FUSE_WDATA` remained zero. These markers establish completion of the pre-driver operation and its readiness checks. They do **not** prove that the monitor has produced a visible image.

**Do not continue unless all four sysfs values match exactly.** If `unlock_error` is nonzero, `resources_retained` is `Y`, either readiness value is not `Y`, or the helper returned an error, do not load NVIDIA. Read the log, power the machine off completely, and use the recovery entry. Do not force-remove the module or remove any failure guard.

When all four values match, unload the completed one-shot helper before NVIDIA's first probe:

```bash
sudo modprobe -r cmp40_preboot
test ! -d /sys/module/cmp40_preboot && echo "pre-driver helper unloaded"
```

Only after the helper has disappeared, load the proprietary driver:

```bash
sudo modprobe nvidia
nvidia-smi
nvidia-smi -q -d DISPLAY
```

Because the temporary entry boots to `systemd.unit=multi-user.target`, start the normal graphical session only after NVIDIA has initialized. On a system that provides the standard systemd display-manager alias:

```bash
sudo systemctl start display-manager.service
```

The generated `/etc/modprobe.d/99-cmp40hx-display.conf` supplies the V19 software override, GSP-OFF policy, per-device display compatibility dwords and DRM modesetting. The published test reported `Display Active: Enabled`.

This ordering matches the important handoff in the published hardware report: the helper completes the pre-driver operation and is unloaded before the proprietary NVIDIA driver probes the GPU. The helper does not detach or reset an initialized GPU. Do not use `unlock.sh --load-nvidia` for this report-style sequence: that option loads the NVIDIA driver without first unloading `cmp40_preboot`.

## 8. Verify actual DisplayPort output

Check which DRM DP connector is present and whether it sees the monitor:

```bash
for f in /sys/class/drm/card*-DP-*/status; do
    [ -r "$f" ] || continue
    printf '%s: ' "$f"
    cat "$f"
done
```

A `connected` status is not, by itself, proof of a visible image. Check the desktop output and mode.

For KDE Plasma Wayland:

```bash
kscreen-doctor -o
```

For X11:

```bash
xrandr --query
```

The published Linux test showed:

- DRM connector `DP-4` connected.
- KWin output `DP-4` at `1920x1080`.
- `nvidia-smi` reported display active.
- KWin's OpenGL renderer was `NVIDIA CMP 40HX/PCIe/SSE2`.
- The desktop remained usable with the monitor connected directly to the CMP 40HX, without a second GPU driving the display.

The confirmed desktop mode is 1920x1080. The greeter's visible mode was not independently captured.

## 9. Optional: request PCIe Gen3 link speed after driver initialization

The pre-driver `cmp40.gen3` flag exposes Gen3 capability through the volatile fuse-shadow path. The NVIDIA driver configuration also includes Gen3 RM request parameters. **The negotiated PCIe link speed is a separate, post-driver operation.** Enabling the pre-driver flags alone does not prove that the live link reached 8.0 GT/s.

The project includes a one-shot helper for the post-driver speed request. It requires the standalone speed binary built in section 3, `nvidia-smi` and `setpci`. Once NVIDIA is loaded and healthy, run:

```bash
sudo ./linux/preboot/gen3.sh --gpu "$GPU"
```

The helper checks the live NVIDIA driver, Gen3 capability and current link state, then requests Gen2 followed by Gen3 through NVIDIA RM. If the link is already Gen3, it reports that no writes are needed. Verify the resulting link at both the GPU endpoint and upstream root port:

```bash
sudo lspci -vv -s "$GPU" | rg 'LnkCap:|LnkSta:|LnkSta2:'
```

Use the upstream PCI address shown by `lspci -t` for the root-port check as well. The published test reached Gen3 x8, not x16. Do not use NVIDIA-SMI's `gpumax` field alone as proof of the negotiated live speed; the test's independent endpoint/root-port PCI configuration reads showed 8.0 GT/s x8.

The published test used a machine-specific one-shot systemd service for this post-driver speed transition. The report does not publish that service as a generic drop-in. The `gen3.sh` command above is the repository's generic manual helper; this guide does not enable an automatic post-driver service.

The optional Gen3 speed request is not required to claim that J1 DisplayPort is active. If it fails, do not infer that the display path also failed; inspect the link helper's error and retain the actual negotiated speed in your report.

## 10. Troubleshooting

### The initramfs reports that the unlock was skipped

Check that:

- Exactly one `10de:1f0b` CMP 40HX is present.
- The board subsystem is `1043:8804`.
- The device is not already owned by `nvidia` or `nouveau`.
- `cmp40_preboot.ko` exists for the kernel selected by the boot entry.
- `v67-tu106-display-610.43.03.bin` exists in the initramfs and matches the SHA-256 above.
- Both `cmp40.gen3` and `cmp40.display` are present in the active kernel command line; for the retail/J5 profile, `cmp40.devid_swap` must also be present.

Rebuild the correct initramfs after correcting any missing module or firmware file.

### DEVID swap is missing or NVIDIA still identifies the card as CMP 40HX

For the retail RTX 2070 profile, confirm that the selected path actually enabled DEVID swap: the automatic initramfs path must receive `cmp40.devid_swap` together with `cmp40.gen3`, while the separate manual `unlock.sh` path uses `--devid-swap`. Inspect the early log for `devid_swap=1` and `xve_id=0x1f0710de` on a 36-SM card (or `0x1f0610de` on a 34-SM card), followed by `DISPLAY: READY`. Check the NVIDIA identity after probe with:

```bash
nvidia-smi --query-gpu=name,pci.device_id,pci.sub_device_id --format=csv
```

On the tested Manjaro boot, `lspci` and the PCI sysfs `device` attribute retained the original `0x1f0b`; that alone does not disprove the XVE/NVML swap. If the early marker is absent, check the selected initramfs, kernel command line and matching `cmp40_preboot` version. If the early marker is correct but NVIDIA initialization fails, inspect the driver log, generated retail Option-ROM hash, BDF in `NVreg_RegistryBinaryFilePerDevice`, CPU-RM setting and conflicting NVIDIA registry-binary files.

### J5 reports disconnected or the monitor remains black

Check the physical J5 DVI-D connection, passive DVI-D-to-HDMI adapter and selected monitor input. Inspect all DRM connector states:

```bash
for f in /sys/class/drm/card*-*/status; do
    [ -r "$f" ] || continue
    printf '%s: ' "$f"
    cat "$f"
done
```

The tested connector was reported as `card1-HDMI-A-2`; card numbering can differ. `display_ready=Y` is a pre-driver register/readiness result, not proof of EDID detection or a visible image. Do not switch between the V19 and retail profiles as a first troubleshooting step; they require different software Option-ROM files and NVIDIA configuration.

### The initramfs hook reports success, but the one-shot helper is still loaded

This is currently expected from the generic mkinitcpio, dracut and initramfs-tools wrappers: they do not unload `cmp40_preboot` after the unlock. Their success marker is not equivalent to the manual test's “helper unloaded before NVIDIA probe” sequence. Do not assume the automatic hook reproduces that tested handoff. Use section 7 for the V19/J1 procedure or section 13 for the retail/J5 procedure. Both document the manual one-shot handoff; automatic hooks are a separate path.

### `unlock_error` is not zero or `resources_retained` is `Y`

Do not load NVIDIA or nouveau during that boot. The helper may deliberately remain resident because firmware/DMA resources were not safely released. Read the kernel log, power the machine off completely, and use the recovery GPU/boot entry. Do not force-remove the module or remove the failure guard.

### `display_ready=Y`, but the monitor stays black

`display_ready=Y` means the pre-driver PDISP/display-register checks passed. It does not prove EDID, AUX link training or a visible monitor image.

Check the connector for the profile you selected: native J1 DisplayPort for V19, or J5 DVI-D through a passive DVI-D-to-HDMI adapter for the retail RTX 2070 profile. Confirm the adapter/cable, monitor input and a supported 1920x1080 mode. Inspect the DRM connector state, NVIDIA display status and kernel log. Switch back to the recovery GPU if the CMP output remains unavailable. Do not assume that J1 success proves J5 works, or that the retail/J5 result proves V19/J1 works.

### NVIDIA fails to initialize or the binary override is rejected

Check that the driver is proprietary NVIDIA 620+ and supports `NVreg_RegistryBinaryFilePerDevice`. Then check the files for the profile you selected:

- **V19/J1:** `/lib/firmware/nvidia/cmp40hx/cmp40hx-v19.bin` must exist and match the V19 digest in section 5.
- **Retail/J5:** `/lib/firmware/nvidia/cmp40hx/rtx2070-evo-v2-optrom.bin` must exist and match the generated digest in section 13.
- `/etc/modprobe.d/99-cmp40hx-display.conf` must reference the correct BDF and the matching relative firmware path for that profile.
- The generated configuration must be installed intact. No kernel command-line option or older `.conf` file may override the same NVIDIA parameters.
- The source ROM and generated Option ROM must match the corresponding profile's size and SHA-256 values. Do not use the V19 input/hash checks to validate the retail image, or vice versa.

Inspect `journalctl -k -b` for `NVRM`, `vbios`, `RegistryBinaryFilePerDevice` and firmware-file messages.

## 11. Recovery and complete removal

If the automatic early unlock fails, the initramfs wrapper deliberately leaves a temporary driver guard at:

`/run/modprobe.d/cmp40-block-nvidia.conf`

Do not remove that guard and do not force a GPU driver to load during the failed boot. Power the machine off completely. On the next boot, use the recovery entry without the unlock flags, or add `cmp40.skip` for one boot.

To remove the display configuration cleanly:

1. Boot through the recovery GPU/entry.
2. Remove `cmp40.gen3`, `cmp40.display` and `cmp40.devid_swap` from the bootloader's kernel command line, if present. Regenerate the bootloader configuration using its normal command.
3. Disable any optional CMP Gen3/Gen2 systemd unit that you separately enabled for your system. This guide itself does not enable a post-driver service.
4. Remove the software VBIOS override configuration and generated file:

```bash
sudo rm -f /etc/modprobe.d/99-cmp40hx-display.conf
sudo rm -f /lib/firmware/nvidia/cmp40hx/cmp40hx-v19.bin
sudo rm -f /lib/firmware/nvidia/cmp40hx/rtx2070-evo-v2-optrom.bin
```

5. Remove the initramfs hook and the drop-in if you installed them:

```bash
sudo rm -f /etc/initcpio/install/cmp40-unlock
sudo rm -f /etc/mkinitcpio.conf.d/20-cmp40-unlock.conf
```

For dracut, remove the `90cmp40-unlock` module directory and `/etc/dracut.conf.d/20-cmp40-unlock.conf`. For initramfs-tools, remove the `cmp40-unlock` files from `/etc/initramfs-tools/hooks/` and `/etc/initramfs-tools/scripts/init-top/`. Do not remove unrelated hooks.

6. Remove the manually installed module and pre-driver firmware only if you no longer use this pre-driver unlock for another purpose:

```bash
sudo rm -f "/lib/modules/$(uname -r)/extra/cmp40_preboot.ko"
sudo rm -rf /lib/firmware/cmp40-preboot/610.43.03
sudo depmod -a
```

If you installed it with DKMS, remove it with:

```bash
sudo dkms remove -m cmp40-preboot -v 0.17.0 --all
sudo rm -rf /usr/src/cmp40-preboot-0.17.0
```

7. Rebuild the affected initramfs images (`mkinitcpio -P`, `dracut --regenerate-all --force` or `update-initramfs -u -k all`) and inspect the bootloader entry.
8. Perform a full power-off. The volatile hardware shadow state is cleared by a power cycle.

Do not uninstall or delete the proprietary NVIDIA driver as part of this rollback. Do not flash either the stock dump or generated V19 image to the GPU.

## 12. Known limits and validation status

- Both display profiles were tested on one ASUS CG161P REV. 2.00 / subsystem `1043:8804` board; this is not a multi-board compatibility result.
- Native J1 DisplayPort at 1920x1080 was confirmed with the stock-ID V19 profile. The separate retail-ROM/DEVID-swap test used J5 DVI-D with a passive DVI-D-to-HDMI adapter.
- Both Manjaro display tests used kernel `6.18.44-1-MANJARO` and proprietary NVIDIA `620.85.02` with GSP disabled; the J5 test additionally required `cmp40.devid_swap` and the retail RTX 2070 Option ROM.
- The J5 test recorded `card1-HDMI-A-2` as connected and NVML `Display Active: Enabled`. It does not establish 4K, high refresh, DSC, other adapters, other PCB revisions or other subsystem IDs.
- The V19/J1 test reached PCIe Gen3 x8. The J5/DEVID test did not record negotiated PCIe speed or width; do not infer a live Gen3 link from the boot flags or NVIDIA Settings capability fields alone.
- One `Flip event timeout on head 0` was recorded during startup in the checked Manjaro boots. The display driver initialized, but long-duration desktop stability has not been established by these tests.
- The stock CMP ROM dumper is not included in this repository. The V19 procedure starts from a verified external read-only dump; the retail RTX 2070 procedure starts from the separately downloaded and hash-checked `222744.rom`.
- The initramfs integration scripts support mkinitcpio, dracut and initramfs-tools, but live boot validation on all distributions is not established.

For measured configuration, raw logs and original evidence boundaries, see the [Linux proprietary-driver DisplayPort report](../../docs/research/CMP40_LINUX_PROPRIETARY_DP.md) and [display-output research notes](../../docs/research/CMP40_DISPLAY_OUTPUT_PROBE.md). The pre-driver build and boot-order reference is [linux/preboot/README.md](README.md).

### Profile comparison: V19 versus retail RTX 2070

| Property | Stock CMP V19 profile | Retail RTX 2070 profile |
|---|---|---|
| Software Option ROM source | Read-only dump from the target CMP 40HX | ASUS DUAL-RTX2070-O8G-EVO-V2-D2IS, TechPowerUp #222744 |
| Active Device ID | Original `10de:1f0b` | Volatile XVE DEVID swap to `10de:1f07` on the tested 36-SM card |
| NVIDIA software profile | Generated V19 override | Generated `rtx2070` override |
| Tested connector | J1 native DisplayPort | J5 DVI-D through passive DVI-D-to-HDMI adapter |
| Tested desktop result | 1920x1080 | 1920x1080 at approximately 74.97 Hz |
| Tested host/driver | Manjaro `6.18.44-1-MANJARO`, NVIDIA `620.85.02`, GSP disabled | Same |
| PCIe result in this display test | Gen3 x8 was measured in the separate V19 test | Negotiated speed/width not measured in the J5 test |

These are separate, board-specific profiles. The J5 result does not show that the V19 profile supports J5, and the V19/J1 result does not show that the retail ROM works without DEVID swap. Do not mix their generated Option-ROM files or modprobe configuration. The retail path is documented for the tested 36-SM / `1f07` case; the 34-SM / `1f06` path has no corresponding J5 hardware result here.

## 13. Alternate tested profile: retail RTX 2070 Option ROM + DEVID swap + J5

This is a separate profile from the stock-ID V19/J1 procedure above. It uses the retail ASUS `DUAL-RTX2070-O8G-EVO-V2-D2IS` full ROM (`222744.rom`), the generator's `rtx2070` profile and the early `cmp40.devid_swap` option. It was tested on one 36-SM ASUS CG161P REV. 2.00 board with Manjaro `6.18.44-1-MANJARO` and NVIDIA `620.85.02` in CPU-RM mode. Do not use the V19 generated image or its modprobe file for this profile.

### Generate the retail RTX 2070 software Option ROM

Download the full retail ROM from [TechPowerUp VGA BIOS #222744](https://www.techpowerup.com/vgabios/222744/222744) and verify its full-file SHA-256:

```bash
sha256sum /path/to/222744.rom
```

Expected full-file SHA-256 (`1,047,040` bytes):

```text
ad8495fd3b7589627e8a16d4308381ef3f9b045314cf6e2007db419ec1e24e3b
```

Set `GPU` to the CMP's actual PCI BDF, then generate the profile. The `--no-gsp` option matches the Manjaro test; GSP-on is not claimed for this particular J5 run.

```bash
export GPU=0000:03:00.0

python3 linux/preboot/display_vbios.py \
  --input /path/to/222744.rom \
  --output linux/preboot/build/rtx2070-evo-v2-optrom.bin \
  --gpu "$GPU" \
  --profile rtx2070 \
  --no-gsp \
  --modprobe-out linux/preboot/build/99-cmp40hx-display.conf
```

The generated 328,192-byte Option ROM must have SHA-256:

```text
4be920583b1e8b65fb6221968c264bc7458341a24dd65b9a50bf0a561107ee74
```

Install the generated software image and matching NVIDIA configuration:

```bash
sudo install -Dm0644 linux/preboot/build/rtx2070-evo-v2-optrom.bin \
  /lib/firmware/nvidia/cmp40hx/rtx2070-evo-v2-optrom.bin
sudo install -Dm0644 linux/preboot/build/99-cmp40hx-display.conf \
  /etc/modprobe.d/99-cmp40hx-display.conf
```

The generated configuration targets the specified BDF through `NVreg_RegistryBinaryFilePerDevice`. Preserve it as a unit and remove/disable conflicting display profiles for the same GPU. The expected CPU-RM line is `NVreg_EnableGpuFirmware=0`. The firmware is supplied to NVIDIA in software; do not flash `222744.rom` or the extracted Option ROM to the physical SPI device.

### Complete the early DEVID swap and one-shot handoff

This is the boot sequence used for the reported J5 result. It has two distinct stages:

1. The initramfs wrapper reads the kernel flags and runs the pre-driver unlock, including the DEVID swap.
2. After boot reaches a text console, the completed `cmp40_preboot` helper is manually unloaded. Only then is the proprietary NVIDIA driver loaded.

The generic initramfs wrapper does **not** perform stage 2 itself. Keep NVIDIA and nouveau from binding the CMP between the two stages.

Keep a recovery entry without any `cmp40.*` flags. In the temporary test entry from section 6, add these three kernel parameters:

```text
cmp40.gen3 cmp40.display cmp40.devid_swap
```

Also keep the early and normal driver blacklists from section 6, and boot to `systemd.unit=multi-user.target`. For dracut, include `rd.driver.blacklist=nvidia,nvidia_drm,nvidia_modeset,nvidia_uvm,nouveau` as well as the normal `modprobe.blacklist=...` parameter. Do not use this test entry to start the graphical desktop before the helper handoff is complete.

Rebuild and inspect the selected initramfs after installing the matching hook. For mkinitcpio, follow the commands in section 6 and confirm that the image contains `cmp40_preboot.ko`, the Gen3/display firmware and the `cmp40-unlock.service`, but no NVIDIA or nouveau modules. Keep the retail profile's `99-cmp40hx-display.conf` and software Option ROM installed as described above.

After a cold boot, identify the CMP again and set its actual BDF:

```bash
lspci -Dnn -d 10de:1f0b
export GPU=0000:03:00.0
DEV="/sys/bus/pci/devices/$GPU"

cat /proc/cmdline
test -d /sys/module/cmp40_preboot && echo "pre-driver helper is loaded"
test ! -d /sys/module/nvidia && echo "NVIDIA module is not loaded"
test ! -L "$DEV/driver" && echo "CMP is unbound"
```

All three checks must pass. If the helper is absent, NVIDIA is loaded, or the CMP has a driver link, stop and use the recovery entry. Do not run a second unlock against an already loaded module, and do not try to detach or reset a driver-owned GPU.

Check the early unlock status in this exact order:

```bash
cat /sys/module/cmp40_preboot/parameters/{unlock_error,resources_retained,gen3_ready,display_ready}
```

Expected values:

```text
0
N
Y
Y
```

Then inspect the early XVE and display markers:

```bash
sudo dmesg | rg 'GEN3:|DISPLAY: READY|FUSE_WDATA|PRE_DRIVER_UNLOCK'
```

On the tested 36-SM board, the relevant lines included:

```text
CMPUNLOCKER: GEN3: ... sms=36 devid_swap=1 xve_id=0x1f0710de ... wdata=0x0
CMPUNLOCKER: DISPLAY: READY devid=0x1f07 sms=36 swap=1
```

The early `xve_id=0x1f0710de` value is the pre-driver evidence for the 36-SM `1f07` swap. The `wdata=0x0` value was observed in this run; the procedure does not program OTP. The initramfs readiness values do not by themselves prove that a monitor displays an image.

**Do not continue unless all four status values match and the expected XVE marker is present.** If the helper reports an error, `resources_retained` is not `N`, either readiness value is not `Y`, or the XVE marker is absent, do not load NVIDIA. Read the log, power off completely and use the recovery entry. Never force-remove the module or remove a failure guard.

After all checks pass, unload the completed one-shot helper and verify that it has disappeared:

```bash
sudo modprobe -r cmp40_preboot
test ! -d /sys/module/cmp40_preboot && echo "pre-driver helper unloaded"
```

If the unload fails or the module remains present, stop and investigate; do not force it out. Only after the helper is absent, load the proprietary driver using the retail profile configuration installed above:

```bash
sudo modprobe nvidia
nvidia-smi
```

After `nvidia-smi` confirms healthy initialization, start the normal graphical session. On a system that provides the standard systemd display-manager alias:

```bash
sudo systemctl start display-manager.service
```

The reported log marker `cmp40-unlock: one-shot helper unloaded before NVIDIA probe` refers to this second-stage handoff, not to the generic initramfs wrapper. Do not use `unlock.sh --load-nvidia` in this sequence: the initramfs has already run the unlock, and the handoff requires an explicit verified unload before NVIDIA is loaded.

### Verify NVIDIA identity and J5 output

After the NVIDIA driver loads, run:

```bash
nvidia-smi --query-gpu=name,pci.bus_id,pci.device_id,pci.sub_device_id,vbios_version,driver_version,memory.total,display_active --format=csv

for f in /sys/class/drm/card*-*/status; do
    [ -r "$f" ] || continue
    printf '%s: ' "$f"
    cat "$f"
done
```

The tested result was `NVIDIA GeForce RTX 2070`, NVML `pci.device_id=0x1F0710DE`, subsystem `0x88041043`, VBIOS `90.06.5A.00.37`, driver `620.85.02`, 8192 MiB and `Display Active: Enabled`. The J5 DVI-D connection through a passive DVI-D-to-HDMI adapter appeared as `card1-HDMI-A-2` and was reported `connected`.

**PCI identity caveat:** on the tested Manjaro boot, `/sys/bus/pci/devices/$GPU/device` and `lspci` continued to report the original `0x1f0b` value, although the early XVE marker and NVML reported `0x1f07`. Do not use the sysfs PCI identity or `lspci` alone to decide whether this early XVE/NVML swap succeeded; check both the `xve_id` log and the NVIDIA product/`pci.device_id` fields.

The screenshot records a desktop mode of 1920x1080 at approximately 74.97 Hz. NVIDIA Settings lists PCIe Generation Gen3 and maximum width x16 / maximum speed 8.0 GT/s; these are capability fields, not a live negotiated link measurement. One `Flip event timeout on head 0` appeared in the kernel journal during startup. The driver still reported display active, but this test does not establish long-duration stability. This J5 run did not record negotiated PCIe speed/width or run a CUDA benchmark. Do not claim Gen3 x16 or performance results from the boot flags alone.

## 14. Final verification checklist

Complete this checklist after the NVIDIA driver has loaded and the desktop session has started. A successful pre-driver unlock alone is not sufficient to declare the display setup working.

### Common checks

Verify NVIDIA initialization:

```bash
nvidia-smi
nvidia-smi -q -d DISPLAY
```

Inspect the DRM connector state:

```bash
for f in /sys/class/drm/card*-*/status; do
    [ -r "$f" ] || continue
    printf '%s: ' "$f"
    cat "$f"
done
```

Verify the actual desktop mode:

```bash
# KDE Plasma Wayland
kscreen-doctor -o

# X11
xrandr --query
```

Also confirm visually that the monitor connected to the CMP 40HX is displaying the desktop. A DRM `connected` status or `Display Active: Enabled` alone does not prove that the expected desktop is visible on the intended physical connector.

Review kernel messages for driver or display errors:

```bash
sudo journalctl -k -b --no-pager | rg 'CMPUNLOCKER|NVRM|Xid|Flip event timeout'
```

### V19 / native J1 DisplayPort — expected result

- No DEVID swap is requested; the original CMP 40HX identity is `10de:1f0b`.
- NVIDIA initializes using the generated V19 software Option-ROM override.
- The native J1 DisplayPort connector detects the monitor.
- The desktop is visibly running through the CMP 40HX at 1920x1080.
- NVIDIA reports an active display.

The separately measured PCIe result for this profile was Gen3 x8. Do not use the J5 test as evidence for V19 PCIe performance.

### Retail RTX 2070 / J5 DVI-D — expected result

- The early log reports `devid_swap=1`, `sms=36` and `xve_id=0x1f0710de`.
- NVIDIA NVML identifies the GPU as `NVIDIA GeForce RTX 2070` with `pci.device_id=0x1F0710DE`.
- NVIDIA reports 8192 MiB and `Display Active: Enabled`.
- The J5 DVI-D connector, using a passive DVI-D-to-HDMI adapter, is reported as connected.
- The visible desktop is running at 1920x1080, approximately 74.97 Hz.

On the tested Manjaro system, `lspci` and PCI sysfs continued to show the original `0x1f0b`. This does not invalidate the result when the early XVE marker and NVML report `0x1f07`.

### What is not established by these tests

Do not interpret a successful display test as proof of:

- PCIe Gen3 x16 operation in the J5 configuration.
- 4K, DSC or other high-refresh modes.
- CUDA performance improvements in the J5 configuration.
- Compatibility with other PCB revisions or subsystem IDs.
- Long-term stability, suspend/resume or operation with GSP enabled.

For any PCIe claim, record the live `LnkSta` values from both the GPU endpoint and its upstream root port. Maximum capability fields in NVIDIA Settings or `nvidia-smi` are not a substitute.

### Reporting a result

When publishing another hardware test, include:

- Exact GPU model, PCB revision and subsystem ID.
- Linux distribution, kernel and NVIDIA driver versions.
- Pre-driver module version and enabled kernel flags.
- Boot integration method and handoff sequence; state whether `cmp40_preboot` was verified absent before NVIDIA's first probe.
- Software Option-ROM profile and SHA-256.
- GSP state.
- Early unlock and DEVID log markers.
- NVML identity and display status.
- DRM connector state and actual desktop resolution/refresh rate.
- PCIe negotiated speed and width, if measured.
- Kernel errors or timeouts observed during startup.

Keep the original logs and screenshots. Clearly separate directly measured results from capability reports and untested assumptions.

A result on one board confirms that particular configuration only; it is not a universal compatibility guarantee.
