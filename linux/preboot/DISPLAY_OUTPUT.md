# Linux DisplayPort output on ASUS CMP 40HX

This guide describes the experimental **native J1 DisplayPort** path on Linux with the proprietary NVIDIA driver. It covers the stock CMP 40HX device ID (`10de:1f0b`) and the V19 software Option-ROM profile generated from a supported CMP 40HX stock dump.

**Hardware validation is limited to one ASUS CG161P REV. 2.00 / subsystem `1043:8804` board.** The confirmed result was KDE Plasma Wayland at 1920x1080 on Manjaro `6.18.44-1-MANJARO`, proprietary NVIDIA `620.85.02`, GSP disabled. This is not a compatibility guarantee or a generic one-click installer.

This is a separate Linux procedure from the Windows EFI display profile. Do not copy the Windows installation steps or assume that the retail RTX 2070 Option ROM profile has been validated on stock ID `1F0B`.

## Scope and safety

- Target: ASUS CMP 40HX, PCI ID `10de:1f0b`, subsystem `1043:8804`, CG161P REV. 2.00.
- Connector: native J1 DisplayPort. This guide does not validate J5 HDMI/DVI-D or passive J1 DP++ adapters on Linux.
- Driver: proprietary NVIDIA `620+` with `NVreg_RegistryBinaryFilePerDevice`; the documented desktop test used `620.85.02`.
- VBIOS: V19 software override generated from a supported stock CMP 40HX dump. It is supplied to the driver from `/lib/firmware`; it is **never flashed**.
- The pre-driver display unlock is volatile. It does not program OTP fuses or write the physical SPI ROM.
- Keep a second GPU, SSH access or another recovery route, and a working boot entry that does not request the display unlock. A failed display initialization can leave the CMP without a usable output.

Do not proceed on another subsystem ID or PCB revision based on PCI ID alone. The pre-driver display mode is restricted to subsystem `1043:8804`, and other board layouts remain unvalidated.

## 1. Install the Linux pre-driver module

First follow the build instructions in [`README.md`](README.md) from the repository root. Use the same repository revision for the module and generated firmware assets. Install the module and assets as described there; the relevant firmware directory is `/lib/firmware/cmp40-preboot/610.43.03/`.

The display mode requires the seven-gate display payload:

`v67-tu106-display-610.43.03.bin`

Its expected SHA-256 is:

`15e72e1acb212e7cab73b1dbaa681fe7f86197d6eb93df9a1cf34208e1dab3d1`

Before rebuilding the initramfs, confirm that this exact file is installed and its digest matches:

```bash
sha256sum /lib/firmware/cmp40-preboot/610.43.03/v67-tu106-display-610.43.03.bin
```

For mkinitcpio, dracut or initramfs-tools, use the corresponding automatic-unlock section in the pre-driver README. The initramfs must run the pre-driver hook before NVIDIA or nouveau binds to the CMP. Do not include NVIDIA kernel modules in the initramfs image for this procedure. Rebuild the initramfs with the tool used by your distribution (for example, `sudo mkinitcpio -P`, `sudo dracut --regenerate-all --force`, or `sudo update-initramfs -u -k all`) and inspect the actual image selected by the boot entry.

## 2. Identify the GPU and check the board

Find the full PCI BDF:

```bash
lspci -Dnn -d 10de:1f0b
```

Set it below to the address shown by your system. The example is the address used in the published test; yours may differ.

```bash
GPU=0000:03:00.0
DEV=/sys/bus/pci/devices/$GPU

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

Also confirm the physical PCB marking is CG161P REV. 2.00 and that the native J1 DisplayPort connector is populated. A matching PCI identity does not prove the connector is physically present or functional.

The GPU must be unbound before the pre-driver unlock. A driver link here means stop and arrange a cold boot in which NVIDIA and nouveau do not bind to this device:

```bash
readlink "$DEV/driver"
```

No output is expected.

## 3. Generate the V19 software Option-ROM override

Use a supported **stock CMP 40HX** dump from this card. The V19 generator accepts a 327,168-byte CMP 40HX Option ROM or a 1,047,040-byte full dump containing two identical Option-ROM copies. It validates the input identity, known image digest, edits and segment checksums. It intentionally rejects unknown stock images.

Do not use the retail RTX 2070 `222744.rom` file with the `v19` profile. That is a different profile.

From the repository root:

```bash
python3 linux/preboot/display_vbios.py \
  --input /path/to/cmp40hx-stock-dump.rom \
  --output linux/preboot/build/cmp40hx-v19.bin \
  --gpu "$GPU" \
  --profile v19 \
  --no-gsp \
  --modprobe-out linux/preboot/build/99-cmp40hx-display.conf
```

For the stock image used in the published test, the generated V19 image SHA-256 was:

```text
dfe7ed94af32ba160c79ca43cbbfd66d9cb77dbb5741d1772b27299b0f838e84
```

If the tool reports an unsupported input or a digest mismatch, stop. Do not bypass the check or patch the ROM manually. Keep the original dump unchanged.

Install the generated image and module configuration:

```bash
sudo install -Dm0644 linux/preboot/build/cmp40hx-v19.bin \
  /lib/firmware/nvidia/cmp40hx/cmp40hx-v19.bin
sudo install -Dm0644 linux/preboot/build/99-cmp40hx-display.conf \
  /etc/modprobe.d/99-cmp40hx-display.conf
```

The generated modprobe file supplies the per-device VBIOS override, the V19 display compatibility dwords, GSP-OFF policy, PCIe Gen3 request parameters and DRM modesetting. **Use the generated file as a unit.** Before rebooting, remove conflicting old CMP display profiles and check that no kernel command-line parameter overrides the same NVIDIA module parameters. The NVIDIA module reads the software image during PCI probe.

## 4. Enable the pre-driver display unlock

The display unlock must run before the proprietary NVIDIA driver initializes the GPU. It requires both flags:

- `cmp40.gen3` enables the pre-driver Gen3 fuse-shadow path.
- `cmp40.display` enables the additional seven-gate PDISP/UPHY/PMGR display path. It is ignored unless `cmp40.gen3` is also present.

The automatic initramfs wrappers already understand these flags. Add both to the kernel command line used by the boot entry. Preserve the options already present.

For GRUB, edit `/etc/default/grub` and append both tokens inside the existing `GRUB_CMDLINE_LINUX_DEFAULT` value. For example, keep your current options and add `cmp40.gen3 cmp40.display`:

```bash
GRUB_CMDLINE_LINUX_DEFAULT="quiet splash cmp40.gen3 cmp40.display"
sudo grub-mkconfig -o /boot/grub/grub.cfg
```

Do not replace your existing kernel options with the example line; retain your storage, encryption, resume and console parameters.

For systemd-boot or another boot manager, add the same two tokens to the active Linux entry using that boot manager's normal configuration method.

Rebuild the initramfs after installing or changing the pre-driver module, firmware assets or hook. Inspect the exact image selected by the boot entry. For mkinitcpio:

```bash
lsinitcpio /path/to/the/selected/initramfs | rg 'cmp40|nvidia'
```

The image must contain `cmp40_preboot.ko`, the `cmp40-preboot/610.43.03/` firmware assets (including `v67-tu106-display-610.43.03.bin`), and the `cmp40-unlock` initramfs service. It must not contain `nvidia*.ko` or `nouveau.ko` that could bind the GPU before the unlock. If the expected display payload is absent, do not boot with the flags enabled; fix the firmware installation and rebuild the image first.

### Manual one-boot alternative

For a controlled test without the automatic initramfs hook, boot to a text console or use another GPU, with the CMP unbound and NVIDIA not loaded. From the repository root:

```bash
sudo ./linux/preboot/unlock.sh --gpu "$GPU" --gen3 --display
cat /sys/module/cmp40_preboot/parameters/{unlock_error,resources_retained,gen3_ready,display_ready}
```

Expected values, in order:

```text
0
N
Y
Y
```

Only after all four values match, unload the completed helper and load the proprietary driver using the generated configuration:

```bash
sudo modprobe -r cmp40_preboot
sudo modprobe nvidia
```

Do not use `--load-nvidia` for this sequence: verify the pre-driver status and remove the one-shot helper before loading NVIDIA.

## 5. Boot and verify

Make a cold boot with the monitor connected directly to the CMP 40HX J1 DisplayPort connector. Start at 1920x1080 and 60 Hz. Do not assume that the monitor will show firmware/bootloader output; the validated result is the Linux desktop.

After boot, inspect the kernel log and exported pre-driver state:

```bash
journalctl -k -b | rg 'cmp40-unlock|CMPUNLOCKER|cmp40|NVRM|PDISP|DISPLAY'
cat /sys/module/cmp40_preboot/parameters/{unlock_error,resources_retained,gen3_ready,display_ready}
nvidia-smi -q -d DISPLAY
```

For the automatic path, expect the pre-driver unlock to complete before NVIDIA's driver messages. The exported values should be `0`, `N`, `Y`, `Y`. In the NVIDIA query, check that display is active.

Check the DRM connector:

```bash
for f in /sys/class/drm/card*-DP-*/status; do
    [ -r "$f" ] || continue
    printf '%s: ' "$f"
    cat "$f"
done
```

A connected status is not by itself proof of a visible image. On KDE Plasma Wayland, confirm the active output and mode with:

```bash
kscreen-doctor -o
```

On X11, use `xrandr --query`. The published Linux result was `DP-4`, 1920x1080, with KWin using the `NVIDIA CMP 40HX` renderer.

The PCIe Gen3 *capability unlock* and the later negotiated link speed are separate checks. The published test reached Gen3 x8, not x16. Do not describe this guide as proving Gen3 x16.

## 6. Recovery and rollback

If the automatic pre-driver unlock fails, the initramfs wrapper deliberately leaves the NVIDIA/nouveau modprobe guard at:

`/run/modprobe.d/cmp40-block-nvidia.conf`

Do not remove this guard and do not force a GPU driver to load during that boot. Power the machine off completely and use the recovery GPU/boot entry.

To bypass the automatic operation for one boot, add `cmp40.skip` to the kernel command line. To disable it permanently, remove `cmp40.gen3` and `cmp40.display` from the boot entry and regenerate the bootloader configuration.

To roll back the software VBIOS override, remove `/etc/modprobe.d/99-cmp40hx-display.conf` and `/lib/firmware/nvidia/cmp40hx/cmp40hx-v19.bin`, then rebuild the initramfs if your distribution embeds the modprobe configuration or firmware file. Keep a recovery display path available while changing driver settings.

Never flash the generated V19 image to the physical SPI ROM. This procedure does not require SPI flashing or OTP/fuse programming.

## Known limits

- One ASUS CG161P REV. 2.00, subsystem `1043:8804`, stock ID `1F0B` sample is documented.
- Only native J1 DisplayPort at 1920x1080 is confirmed on Linux with the proprietary driver.
- J5 HDMI/DVI-D, passive J1 DP++ adapters, 4K, high refresh, DSC, other PCB revisions and other subsystem IDs are not validated by this procedure.
- The tested stack was Manjaro `6.18.44-1-MANJARO` with NVIDIA `620.85.02`, GSP disabled. Other kernels and driver versions need separate validation.
- One DRM flip-event timeout occurred during the greeter-to-session transition. The desktop initialized afterwards; the greeter's visible mode was not independently captured.
- PCIe Gen3 reached x8 in the published test; lane-width negotiation to x16 remains unresolved.

For the measured configuration and raw logs, see the [Linux proprietary-driver DisplayPort report](../../docs/research/CMP40_LINUX_PROPRIETARY_DP.md) and the [display-output research notes](../../docs/research/CMP40_DISPLAY_OUTPUT_PROBE.md).
