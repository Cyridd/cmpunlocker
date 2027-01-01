# Experimental HDA audio output (`AUDIO.CFG`)

The CMP 40HX has a High Definition Audio function (PCI function 1,
`10DE:10F9`) that firmware does not expose at POST. Windows therefore never
binds the HDA controller and HDMI/DP audio has no output device, even after
the display outputs are unlocked (see issue #59).

This tree includes an opt-in audio step in the Rust FULL EFI. It is disabled
by default and only runs when `\EFI\40HX\AUDIO.CFG` contains
`CMP40HX_AUDIO_V1=1`. All changes are volatile and disappear on reboot; the
VBIOS and the NVIDIA driver are not modified.

## How it works

The step runs inside the normal FULL unlock run, in two phases:

1. **Before the compute unlock transaction**: the same seven gates as the
   standalone HDA experiment are checked (PCFG1 id/class, function 1 hidden,
   header type 0, XVE header mirror, `0x88488 == 0x02000000`,
   `0x8A15C == 0`). If they all pass, `BAR0 + 0x8A15C` is written once with
   `0x4000000F`.
2. **After the unlock transaction, Fuse stage and optional ReBAR**:
   function 1 is checked again. When it is visible (`10DE:10F9`,
   class `0x040300`), the parent root port's non-prefetch memory window is
   extended downward by 1 MiB (the bridge register granularity, for example
   `0xDE000000 -> 0xDDF00000`), function 1 BAR0 is assigned inside the new
   slot, and memory decode plus bus-master are enabled. If function 1 was
   already visible before the write, the same resource step runs.

The result is appended to `\EFI\40HX\HDAEXP.TXT` on the ESP (a file larger
than 128 KiB is replaced) and reported on the console as
`CMPUNLOCKER-AUDIO: RESULT <tag>`. `EXPOSED_AND_ASSIGNED` is the expected
successful tag.

Only one NVIDIA display target is handled. With more than one target the step
writes nothing and reports `SKIPPED_TARGETS`. Gates that do not match skip
the register write (`SKIPPED_GATE`, `SKIPPED_NO_BAR`).

## Enable and disable

Use the installer as Administrator:

```text
40HXInstaller.exe -audio      # write CMP40HX_AUDIO_V1=1 to \EFI\40HX\AUDIO.CFG
40HXInstaller.exe -noaudio    # write CMP40HX_AUDIO_V1=0
```

The GUI has the matching **Experimental HDA audio output (10DE:10F9)**
checkbox. The EFI entry load option `--no-audio` also overrides an enabling
file.

After enabling, reboot through the 40HX Unlock entry. In Device Manager
Windows should list **High Definition Audio Controller** (`10DE:10F9`) under
the GPU, and an HDMI/DP audio output appears once the display output itself is
active. HDMI/DP sound still requires the display output to be unlocked (V19
or another working display path); HDA enumeration and display output are
independent layers.

## Requirements and limits

- One CMP 40HX only; multi-GPU systems are skipped.
- The step relies on the parent root port having a non-prefetch memory window
  that can be extended downward by 1 MiB and on firmware leaving that window
  free. Unusual BIOS/PCIe topologies may report `VISIBLE_NO_ROOM` or
  `VISIBLE_RESOURCE_SKIPPED`; nothing else is modified in that case.
- The HDA BAR is placed inside the extended window. The next boot restores
  the firmware-assigned windows; this is not a permanent change.
- The step is experimental. Keep a recovery path before testing.

## Verification

On the reference CMP 40HX (single card, Windows 11, display output unlocked),
enabling `AUDIO.CFG` made Windows enumerate `10DE:10F9` and HDMI/DP audio
worked after the driver loaded. The log ended with
`EXPOSE_SUMMARY targets=1 unlock_state=ok result=EXPOSED_AND_ASSIGNED`.

Build the FULL image from source with the pinned toolchain:

```bash
cargo build --locked --offline --release --target x86_64-unknown-uefi \
    -p cmp40-efi --bin cmp40-unlock-full --features unlock
```

The audio code is part of the default FULL image; without `AUDIO.CFG` the EFI
behaves like the normal unlock and does not touch `0x8A15C` or the bridge
window.
