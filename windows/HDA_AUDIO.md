# Experimental HDA audio output (`AUDIO.CFG`)

The CMP 40HX has a High Definition Audio function (PCI function 1,
`10DE:10F9`) that firmware does not expose at POST. Windows therefore never
binds the HDA controller and HDMI/DP audio has no output device, even after
the display outputs are unlocked (see issue #59).

The Rust FULL EFI skips audio by default. It runs the audio step when
`\EFI\40HX\AUDIO.CFG` contains `CMP40HX_AUDIO_V1=1`. The setting persists
across reboots. The hardware changes last for one boot and leave the VBIOS
and NVIDIA driver intact.

## How it works

1. Before the compute unlock transaction, the EFI checks the same seven
   conditions as the standalone HDA experiment (PCFG1 ID and class, function 1 hidden,
   header type 0, XVE header mirror, `0x88488 == 0x02000000`,
   `0x8A15C == 0`). If they all pass, `BAR0 + 0x8A15C` is written once with
   `0x4000000F`.
2. After the unlock transaction, Fuse stage and optional ReBAR, the EFI
   checks function 1 again (`10DE:10F9`, class `0x040300`). If its 32-bit
   BAR0 is unassigned, the EFI checks the 1 MiB immediately below the root
   port's non-prefetchable window and asks DXE to reserve it. This also
   applies if function 1 was already visible. The EFI disables memory decode
   and bus mastering while sizing BAR0. It then lowers the window base by
   one bridge step (for example, `0xDE000000 -> 0xDDF00000`) and assigns
   BAR0. Both writes must read back correctly before the EFI enables
   memory decode and bus mastering.

The console reports `CMPUNLOCKER-AUDIO: RESULT <tag>`. The expected result
is `EXPOSED_AND_ASSIGNED`. With EFI disk logging enabled, the EFI replaces
`\EFI\40HX\HDAEXP.TXT` on the ESP with the new report.
[Disabling EFI logs](https://github.com/Cyridd/cmpunlocker/blob/main/windows/README.md#hibernation-and-efi-logs) leaves any previous
report untouched and keeps the audio step enabled if requested.

If the unlock scan finds multiple CMP targets, the audio step writes
nothing and reports `SKIPPED_TARGETS`. Failed preconditions skip the
register write (`SKIPPED_GATE`, `SKIPPED_NO_BAR`).

## Enable and disable

Run the installer as Administrator.

```text
40HXInstaller.exe -audio      # write CMP40HX_AUDIO_V1=1 to \EFI\40HX\AUDIO.CFG
40HXInstaller.exe -noaudio    # write CMP40HX_AUDIO_V1=0
```

Both commands work with an active ASUS RTX 2070 or V19 profile. They leave
`DISPLAY.CFG`, `DEVID.CFG` and the registry backup intact. Enabling audio
requires both installed EFI copies to match the selected FULL image with
audio support. Disabling audio works even if the copies differ.

The **Experimental HDA audio output (10DE:10F9)** checkbox shows the
saved setting. Select it to enable audio or clear it to disable audio.
Click **Install selected** and reboot. If the installer cannot read the
setting, leaving the box clear preserves the existing file. The EFI entry
load option `--no-audio` also overrides an enabling
file.

After enabling, reboot through the 40HX Unlock entry. In Device Manager
Windows should list **High Definition Audio Controller** (`10DE:10F9`) under
the GPU, and an HDMI/DP audio output appears once the display output itself is
active. HDMI/DP sound still requires the display output to be unlocked (V19
or another working display path); HDA enumeration and display output are
independent layers.

## Requirements and limits

- The unlock scan must find exactly one CMP 40HX.
- Assignment requires one PCI root and a direct connection to the root port.
  The EFI leaves an existing BAR0 assignment in place. Unsupported layouts
  report `VISIBLE_RESOURCE_SKIPPED`.
- The EFI scans buses 0 through 255 for memory BARs, expansion ROMs and
  bridge windows. It bounds each assigned BAR's possible size by its base
  alignment, so it can refuse a free slot without probing a live device.
  A possible overlap, a conflict with the EFI memory map or a failed DXE
  reservation results in `VISIBLE_NO_ROOM`. The EFI never extends the window
  across an occupied slot to reach a lower address.
- `VISIBLE_ROLLED_BACK` means the EFI restored and checked the original PCI
  settings after a failed resource change. This leaves the earlier exposure
  of function 1 in effect until reboot. If restoration cannot be verified,
  the EFI reports `VISIBLE_ROLLBACK_FAILED` and stops before OS handoff.
  Power off the machine before retrying.
- The step is experimental. Keep a recovery path before testing.

## Verification

The original hardware test used a single CMP 40HX with display output
unlocked on Windows 11. With audio enabled in `AUDIO.CFG`, Windows
enumerated `10DE:10F9` and HDMI/DP audio worked after the driver loaded.
The log ended with
`EXPOSE_SUMMARY targets=1 unlock_state=ok result=EXPOSED_AND_ASSIGNED`.

The [host tests](https://github.com/Cyridd/cmpunlocker/blob/main/windows/efi-rust/core/tests/hda.rs) model PCI configuration reads
and writes, including overlapping resources and failed writes. They do not
exercise the firmware's DXE allocator or audio playback.

To reproduce the installer's FULL image, run the build script from
`windows/efi-rust/` with the pinned toolchain.

```bash
RUSTUP_TOOLCHAIN=1.101.0 bash build_installer_efi.sh
```

Without `AUDIO.CFG`, the audio step leaves `0x8A15C` and the bridge window
untouched.
