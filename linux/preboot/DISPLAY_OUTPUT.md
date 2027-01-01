# Linux DisplayPort output on ASUS CMP 40HX

This guide documents the experimental **native J1 DisplayPort** path on Linux with the proprietary NVIDIA driver. It uses the stock CMP 40HX device ID (`10de:1f0b`) and a V19 software Option-ROM override generated from a supported CMP 40HX stock dump.

**Hardware validation is limited to one ASUS CG161P REV. 2.00 / subsystem `1043:8804` board.** The confirmed result was a KDE Plasma Wayland desktop at 1920x1080 on Manjaro `6.18.44-1-MANJARO`, proprietary NVIDIA `620.85.02`, GSP disabled.

This is not a universal compatibility guarantee and not a one-click installer. The steps below separate the confirmed J1 DP configuration from optional PCIe Gen3 link-speed activation.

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

The guide does **not** claim Linux validation for J5 HDMI/DVI-D, passive J1 DP++ adapters, 4K, high refresh, DSC, other subsystem IDs or other PCB revisions.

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

The repository includes early initramfs wrappers for mkinitcpio, dracut and initramfs-tools. They consume the `cmp40.gen3` and `cmp40.display` kernel flags and run the unlock before the normal driver loading sequence.

**Important limitation:** the current generic wrappers leave `cmp40_preboot` loaded after a successful return. The published end-to-end display test unloaded the one-shot helper before NVIDIA's first probe. Therefore the stock hooks document the early integration mechanism, but they are not yet a complete drop-in reproduction of that exact driver handoff. Do not treat automatic display activation as hardware-validated on every distribution.

Only configure these hooks when testing the automatic path separately. Do not combine the hook and `cmp40.gen3 cmp40.display` flags with the manual first-test procedure above.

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

For systemd-boot, append them to the existing `options` line. The one-boot bypass is `cmp40.skip`.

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
- Both `cmp40.gen3` and `cmp40.display` are present in the active kernel command line.

Rebuild the correct initramfs after correcting any missing module or firmware file.

### `unlock_error` is not zero or `resources_retained` is `Y`

Do not load NVIDIA or nouveau during that boot. The helper may deliberately remain resident because firmware/DMA resources were not safely released. Read the kernel log, power the machine off completely, and use the recovery GPU/boot entry. Do not force-remove the module or remove the failure guard.

### `display_ready=Y`, but the monitor stays black

`display_ready=Y` means the pre-driver PDISP/display-register checks passed. It does not prove EDID, AUX link training or a visible monitor image.

Confirm the cable is connected to native J1 DP, the monitor is on the correct input, and the first attempt is at 1920x1080/60. Inspect the DRM connector state, NVIDIA display status and kernel log. Switch back to the recovery GPU if the CMP output remains unavailable. Do not assume J5, DP++ or other modes work because J1 DP succeeded.

### NVIDIA fails to initialize or the binary override is rejected

Check that the driver is proprietary NVIDIA 620+ and supports `NVreg_RegistryBinaryFilePerDevice`. Confirm that:

- `/lib/firmware/nvidia/cmp40hx/cmp40hx-v19.bin` exists and has the expected hash.
- `/etc/modprobe.d/99-cmp40hx-display.conf` references the correct BDF and relative firmware path.
- The generated configuration was installed without truncation.
- No kernel command-line option or older `.conf` file overrides the same NVIDIA parameters.
- The stock input and generated V19 digest match one of the pairs in section 2.

Inspect `journalctl -k -b` for `NVRM`, `vbios`, `RegistryBinaryFilePerDevice` and firmware-file messages.

## 11. Recovery and complete removal

If the automatic early unlock fails, the initramfs wrapper deliberately leaves a temporary driver guard at:

`/run/modprobe.d/cmp40-block-nvidia.conf`

Do not remove that guard and do not force a GPU driver to load during the failed boot. Power the machine off completely. On the next boot, use the recovery entry without the unlock flags, or add `cmp40.skip` for one boot.

To remove the display configuration cleanly:

1. Boot through the recovery GPU/entry.
2. Remove `cmp40.gen3` and `cmp40.display` from the bootloader's kernel command line. Regenerate the bootloader configuration using its normal command.
3. Disable any optional CMP Gen3/Gen2 systemd unit that you separately enabled for your system. This guide itself does not enable a post-driver service.
4. Remove the software VBIOS override configuration and generated file:

```bash
sudo rm -f /etc/modprobe.d/99-cmp40hx-display.conf
sudo rm -f /lib/firmware/nvidia/cmp40hx/cmp40hx-v19.bin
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

- One ASUS CG161P REV. 2.00, subsystem `1043:8804`, stock ID `1F0B` sample is documented.
- Only native J1 DisplayPort at 1920x1080 is confirmed on Linux with the proprietary driver.
- The tested stack was Manjaro `6.18.44-1-MANJARO` with NVIDIA `620.85.02`, GSP disabled.
- J5 HDMI/DVI-D, passive J1 DP++ adapters, 4K, high refresh, DSC, other PCB revisions and other subsystem IDs are not validated by this procedure.
- PCIe Gen3 reached x8 in the published test; lane-width negotiation to x16 remains unresolved.
- One DRM `Flip event timeout on head 0` occurred during the greeter-to-session transition. The desktop initialized afterwards; the greeter's visible mode was not independently captured.
- The stock ROM dumper is not included in this repository. The procedure starts from a verified external read-only dump.
- The initramfs integration scripts support mkinitcpio, dracut and initramfs-tools, but live boot validation on all distributions is not established.

For measured configuration, raw logs and original evidence boundaries, see the [Linux proprietary-driver DisplayPort report](../../docs/research/CMP40_LINUX_PROPRIETARY_DP.md) and [display-output research notes](../../docs/research/CMP40_DISPLAY_OUTPUT_PROBE.md). The pre-driver build and boot-order reference is [linux/preboot/README.md](README.md).
