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
- `make`, a C compiler and the kernel's configured compiler toolchain.
- Python 3.11 or newer.
- `zstd`.
- The proprietary NVIDIA kernel driver and matching userspace stack. The tested version was `620.85.02`; the software binary registry override requires a driver supporting `NVreg_RegistryBinaryFilePerDevice` (620+).
- Root access for installation and initramfs configuration.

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

Install the module and generated firmware assets for the running kernel:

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
