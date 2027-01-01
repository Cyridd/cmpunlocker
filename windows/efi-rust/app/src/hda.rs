// SPDX-License-Identifier: MIT
//! Opt-in HDA "expose + resource fix" step for the CMP 40HX audio function.
//!
//! Findings that drive this implementation (real hardware):
//!   * writing BAR0+0x8A15C = 0x4000000F (30HX hda30x.h reference) before the
//!     compute unlock makes function 1 visible after the unlock runs: Windows
//!     then enumerates `10DE:10F9` (High Definition Audio) at 01:00.1;
//!   * Windows reports Code 12 (resource conflict): the root port's non-prefetch
//!     memory window is exactly the GPU BAR0 (16 MiB), leaving no room for the
//!     HDA BAR (16 KiB) that firmware could not know about at POST.
//!
//! Enabled only when `\EFI\40HX\AUDIO.CFG` contains `CMP40HX_AUDIO_V1=1` (and
//! `--no-audio` is absent). All writes are volatile; a reboot restores them.
//!
//! Flow (inside the unlock transaction run):
//!   1. Same 7 gates + single write `0x8A15C = 0x4000000F` as the standalone
//!      experiment (write only if all gates pass and fn1 is still hidden).
//!   2. After the compute unlock transaction/fuse (and optional ReBAR) finish,
//!      re-check function 1.
//!   3. If visible (`10DE:10F9`, class 0x040300): extend the parent root port's
//!      non-prefetch memory window downward by 1 MiB (1 MiB is the bridge
//!      register granularity), assign fn1 BAR0 inside the new 1 MiB slot, and
//!      enable fn1 memory decode + bus master. No other BAR or window is touched.
//!      If fn1 is already visible without a write (ALREADY_VISIBLE), the same
//!      resource step runs.
//!   4. Append the observation to `\EFI\40HX\HDAEXP.TXT`.
use crate::hardware::{Mmio, Pci};
use crate::image::protocol;
use alloc::format;
use alloc::string::String;
use cmp40_efi_core::hda::{self, Outcome, CLASS};
use cmp40_efi_core::pci::{Bdf, Config};
use core::fmt::Write as _;
use uefi::boot;
use uefi::proto::loaded_image::LoadedImage;
use uefi::proto::media::file::{File, FileAttribute, FileInfo, FileMode};
use uefi::proto::media::fs::SimpleFileSystem;
use uefi::{cstr16, Handle, Status};

const EXPOSE_LOG_FILE: &str = "\\EFI\\40HX\\HDAEXP.TXT";
const EXPOSE_LOG_LIMIT: u64 = 128 * 1024;

const REG_PCFG1_ID: u32 = 0x0008_A000;
const REG_PCFG1_CLASS_REV: u32 = 0x0008_A008;
const REG_HDA_CTRL_488: u32 = 0x0008_8488;
const REG_XVE_HEADER_MIRROR: u32 = 0x0008_800C;
const REG_SOR_EXPOSED: u32 = 0x0008_A15C;
/// The single value written by the 30HX reference experiment.
const SOR_EXPOSED_WRITE_VALUE: u32 = 0x4000_000F;
/// Poll budget after the write while waiting for function 1 to show up.
const POLL_STEPS: u32 = 50;
const POLL_STEP: core::time::Duration = core::time::Duration::from_millis(1);
#[repr(align(8))]
struct EntryBuffer([u8; 4096]);

pub fn timestamp() -> String {
    match uefi::runtime::get_time() {
        Ok(t) => format!(
            "{:04}-{:02}-{:02} {:02}:{:02}:{:02}",
            t.year(),
            t.month(),
            t.day(),
            t.hour(),
            t.minute(),
            t.second()
        ),
        Err(_) => String::from("(RTC unavailable)"),
    }
}

fn boot_volume() -> Result<Handle, Status> {
    let image = protocol::<LoadedImage>(boot::image_handle())?;
    image.device().ok_or(Status::NOT_FOUND)
}

fn append_log(volume: Handle, text: &str) -> Result<(), Status> {
    let mut fs = protocol::<SimpleFileSystem>(volume)?;
    let mut root = fs.open_volume().map_err(|e| e.status())?;
    for path in [cstr16!("\\EFI"), cstr16!("\\EFI\\40HX")] {
        root.open(path, FileMode::CreateReadWrite, FileAttribute::DIRECTORY)
            .map_err(|e| e.status())?;
    }
    let mut dir = root
        .open(
            cstr16!("\\EFI\\40HX"),
            FileMode::ReadWrite,
            FileAttribute::DIRECTORY,
        )
        .map_err(|e| e.status())?
        .into_directory()
        .ok_or(Status::UNSUPPORTED)?;
    let mut info_buffer = EntryBuffer([0; 4096]);
    let mut regular = dir
        .open(
            cstr16!("HDAEXP.TXT"),
            FileMode::CreateReadWrite,
            FileAttribute::empty(),
        )
        .map_err(|e| e.status())?
        .into_regular_file()
        .ok_or(Status::UNSUPPORTED)?;
    let size = {
        let info = regular
            .get_info::<FileInfo>(&mut info_buffer.0)
            .map_err(|_| Status::DEVICE_ERROR)?;
        info.file_size()
    };
    if size > EXPOSE_LOG_LIMIT {
        regular.delete().map_err(|e| e.status())?;
        let mut fresh = dir
            .open(
                cstr16!("HDAEXP.TXT"),
                FileMode::CreateReadWrite,
                FileAttribute::empty(),
            )
            .map_err(|e| e.status())?
            .into_regular_file()
            .ok_or(Status::UNSUPPORTED)?;
        fresh.set_position(0).map_err(|e| e.status())?;
        fresh
            .write(text.as_bytes())
            .map_err(|_| Status::DEVICE_ERROR)?;
        fresh.flush().map_err(|e| e.status())?;
        return Ok(());
    }
    regular.set_position(size).map_err(|e| e.status())?;
    regular
        .write(text.as_bytes())
        .map_err(|_| Status::DEVICE_ERROR)?;
    regular.flush().map_err(|e| e.status())?;
    Ok(())
}

fn fn1_state(pci: &mut Pci, bdf: Bdf) -> (u32, u32, u32, u32, u32) {
    let f1 = Bdf {
        bus: bdf.bus,
        device: bdf.device,
        function: 1,
    };
    let id = pci.read32(f1, 0x00);
    let cmd = pci.read32(f1, 0x04);
    let class = pci.read32(f1, 0x08);
    let bar0 = pci.read32(f1, 0x10);
    let bar1 = pci.read32(f1, 0x14);
    (id, cmd, class, bar0, bar1)
}

fn fn1_visible(id: u32) -> bool {
    id != u32::MAX && id != 0 && (id & 0xFFFF) != 0xFFFF
}

/// Phase 1: 30HX-style gates + the single volatile write. Returns the tag and
/// the PCFG1 HDA id read (0 when unknown).
pub fn expose_phase1(pci: &mut Pci, out: &mut String) -> (&'static str, u32) {
    let bdf = pci.bdf;
    let id = pci.read32(bdf, 0x00);
    let cmd = pci.read32(bdf, 0x04);
    let bar0 = pci.read32(bdf, 0x10);
    let bar1 = pci.read32(bdf, 0x14);
    let subsys = pci.read32(bdf, 0x2C);
    let hdr = pci.read32(bdf, 0x0C);
    let class = pci.read32(bdf, 0x08);
    let _ = writeln!(
        out,
        "\n--- GPU[0] {:04x}:{:02x}:{:02x}.0 ---",
        pci.segment, bdf.bus, bdf.device
    );
    let _ = writeln!(
        out,
        "PCIE_ID    {:04x}:{:04x}  class={:06x} rev={:02x}  subsystem={:04x}:{:04x}  hdr0c={hdr:08x}",
        id & 0xFFFF,
        id >> 16,
        class >> 8,
        class & 0xFF,
        subsys & 0xFFFF,
        subsys >> 16
    );

    let (fn1_id0, fn1_cmd0, fn1_class0, fn1_bar0_0, fn1_bar1_0) = fn1_state(pci, bdf);
    let visible0 = fn1_visible(fn1_id0);
    let _ = writeln!(
        out,
        "FN1_BEFORE id={fn1_id0:08x} cmd={fn1_cmd0:08x} class={fn1_class0:08x} bar0={fn1_bar0_0:08x} bar1={fn1_bar1_0:08x} visible={visible0}"
    );

    // BAR0 sanity (same constraints as the read-only probe).
    if bar0 == 0xFFFF_FFFF || bar0 == 0 {
        let _ = writeln!(
            out,
            "BAR0       unreadable or unassigned (0x{bar0:08x}); no write"
        );
        let _ = writeln!(out, "PHASE1_RESULT: SKIPPED_NO_BAR");
        return ("SKIPPED_NO_BAR", 0);
    }
    if bar0 & 1 != 0 {
        let _ = writeln!(out, "BAR0       is an I/O BAR (0x{bar0:08x}); no write");
        let _ = writeln!(out, "PHASE1_RESULT: SKIPPED_NO_BAR");
        return ("SKIPPED_NO_BAR", 0);
    }
    let bar_type = (bar0 >> 1) & 3;
    if bar_type == 2 && bar1 != 0 {
        let _ = writeln!(
            out,
            "BAR0       is a 64-bit BAR above 4 GiB (lo=0x{bar0:08x} hi=0x{bar1:08x}); no write"
        );
        let _ = writeln!(out, "PHASE1_RESULT: SKIPPED_NO_BAR");
        return ("SKIPPED_NO_BAR", 0);
    }
    let base = bar0 & !0xF;
    if base == 0 || u64::from(base) + 0x900000 > 0x1_0000_0000 {
        let _ = writeln!(
            out,
            "BAR0       base 0x{base:08x} outside the 32-bit window; no write"
        );
        let _ = writeln!(out, "PHASE1_RESULT: SKIPPED_NO_BAR");
        return ("SKIPPED_NO_BAR", 0);
    }
    let mut mem_on = (cmd & 2) != 0;
    if !mem_on {
        // Only the PCI Command Memory Space bit is enabled so BAR0 can be accessed.
        // Status (W1C) bits are written as zero; bus master and I/O are untouched.
        let value = (cmd & 0xFFFF) | 0x2;
        pci.write32(bdf, 0x04, value);
        mem_on = (pci.read32(bdf, 0x04) & 2) != 0;
        let _ = writeln!(
            out,
            "BAR0_PCI_CMD was_off -> memory_space_enabled={mem_on} (PCI config bit only; no bus-master)"
        );
    } else {
        let _ = writeln!(out, "BAR0_PCI_CMD memory_space already enabled");
    }
    if !mem_on {
        let _ = writeln!(out, "BAR0       memory decode still off; no write");
        let _ = writeln!(out, "PHASE1_RESULT: SKIPPED_NO_BAR");
        return ("SKIPPED_NO_BAR", 0);
    }
    let Ok(mut mmio) = (unsafe { Mmio::new(base) }) else {
        let _ = writeln!(
            out,
            "BAR0       Mmio::new rejected base 0x{base:08x}; no write"
        );
        let _ = writeln!(out, "PHASE1_RESULT: SKIPPED_NO_BAR");
        return ("SKIPPED_NO_BAR", 0);
    };
    let _ = writeln!(out, "BAR0       base=0x{base:08x}");

    // ---- Preconditions (identical to TuringUnlock hda30x.h) ----
    let pcfg1_id = mmio.read32(REG_PCFG1_ID);
    let pcfg1_class = mmio.read32(REG_PCFG1_CLASS_REV);
    let ctrl488 = mmio.read32(REG_HDA_CTRL_488);
    let xve_hdr = mmio.read32(REG_XVE_HEADER_MIRROR);
    let sor_before = mmio.read32(REG_SOR_EXPOSED);
    let pcfg_vendor = pcfg1_id & 0xFFFF;
    let pcfg_device = (pcfg1_id >> 16) & 0xFFFF;
    let c_distinct = pcfg_vendor == 0x10DE && pcfg_device != 0 && pcfg1_id != id;
    let c_hda_class = (pcfg1_class >> 8) == CLASS;
    let fn1_hidden = !visible0;
    let c_header = hdr != 0xFFFF_FFFF && (hdr & 0x00FF_0000) == 0;
    let c_xve_hdr = xve_hdr == hdr;
    let c_ctrl488 = ctrl488 == 0x0200_0000;
    let c_sor_zero = sor_before == 0;
    let gate_ok =
        c_distinct && c_hda_class && fn1_hidden && c_header && c_xve_hdr && c_ctrl488 && c_sor_zero;
    let _ = writeln!(
        out,
        "MMIO_BEFORE 0x8A000={pcfg1_id:08X} 0x8A008={pcfg1_class:08X} 0x88488={ctrl488:08X} 0x8A15C={sor_before:08X} 0x8800C={xve_hdr:08X} cfg0c={hdr:08X}"
    );
    let _ = writeln!(
        out,
        "GATE distinct={c_distinct} hda_class={c_hda_class} fn1_hidden={fn1_hidden} header_type_0={c_header} xve_hdr_match={c_xve_hdr} ctrl488_02000000={c_ctrl488} sor_exposed_zero={c_sor_zero} => gate_pass={gate_ok}"
    );

    // fn1 already exposed before we touched anything?
    if visible0 && fn1_class0 >> 8 == CLASS && fn1_id0 == pcfg1_id {
        let _ = writeln!(
            out,
            "ACTION: ALREADY_VISIBLE fn1 is already {pcfg1_id:08X} class 0x{:06X}; no write performed.",
            fn1_class0 >> 8
        );
        let _ = writeln!(out, "PHASE1_RESULT: ALREADY_VISIBLE");
        return ("ALREADY_VISIBLE", pcfg1_id);
    }
    if !gate_ok {
        let _ = writeln!(
            out,
            "ACTION: SKIPPED_GATE preconditions not met; no write performed."
        );
        let _ = writeln!(out, "PHASE1_RESULT: SKIPPED_GATE");
        return ("SKIPPED_GATE", pcfg1_id);
    }

    // ---- The single volatile write from the 30HX reference ----
    mmio.write32(REG_SOR_EXPOSED, SOR_EXPOSED_WRITE_VALUE);
    let readback = mmio.read32(REG_SOR_EXPOSED);
    let _ = writeln!(
        out,
        "HDA_WRITE  0x8A15C: 0x{sor_before:08X} -> wrote 0x{SOR_EXPOSED_WRITE_VALUE:08X}  readback=0x{readback:08X}  match={}",
        readback == SOR_EXPOSED_WRITE_VALUE
    );

    let mut polls = 0u32;
    let mut fn1 = fn1_state(pci, bdf);
    let mut hdr_after = pci.read32(bdf, 0x0C);
    let mut full = fn1_visible(fn1.0)
        && fn1.0 == pcfg1_id
        && (fn1.2 >> 8) == CLASS
        && (hdr_after & 0x0080_0000) != 0;
    let _ = writeln!(
        out,
        "FN1_AFTER  id={:08x} cmd={:08x} class={:08x} bar0={:08x} bar1={:08x} visible={}",
        fn1.0,
        fn1.1,
        fn1.2,
        fn1.3,
        fn1.4,
        fn1_visible(fn1.0)
    );
    let _ = writeln!(
        out,
        "HDR_AFTER  raw_0c={hdr_after:08x} header_type=0x{:02x} multifunction={}",
        (hdr_after >> 16) & 0xFF,
        (hdr_after & 0x0080_0000) != 0
    );
    while !full && polls < POLL_STEPS {
        boot::stall(POLL_STEP);
        polls += 1;
        fn1 = fn1_state(pci, bdf);
        hdr_after = pci.read32(bdf, 0x0C);
        full = fn1_visible(fn1.0)
            && fn1.0 == pcfg1_id
            && (fn1.2 >> 8) == CLASS
            && (hdr_after & 0x0080_0000) != 0;
    }
    if polls > 0 {
        let _ = writeln!(
            out,
            "POLL       waited_ms={} fn1_id={:08x} fn1_class={:08x} visible={} multifunction={}",
            polls,
            fn1.0,
            fn1.2,
            fn1_visible(fn1.0),
            (hdr_after & 0x0080_0000) != 0
        );
    }
    let _ = writeln!(
        out,
        "MMIO_AFTER 0x8A15C={:08X} (read after polling)",
        mmio.read32(REG_SOR_EXPOSED)
    );
    let _ = writeln!(
        out,
        "PHASE1_RESULT: WROTE immediate_visible={} (re-checked after the unlock EFI returns)",
        fn1_visible(fn1.0)
    );
    ("WROTE", pcfg1_id)
}

fn assign_resources(pci: &mut Pci, pcfg1_id: u32, out: &mut String) -> Outcome {
    if !pci.single_root() {
        let _ = writeln!(out, "RESOURCE: cannot isolate a single PCI root");
        return Outcome::Skipped;
    }
    let plan = match hda::plan(pci, pci.bdf, pcfg1_id) {
        Ok(plan) => plan,
        Err(reason) => {
            let _ = writeln!(out, "RESOURCE: preflight {reason:?}");
            return reason;
        }
    };
    let slot = plan.slot();
    let _ = writeln!(out, "RESOURCE: {plan:08x?}");
    if crate::rebar::memory_conflict(slot.min, u64::from(hda::STEP)) {
        let _ = writeln!(out, "RESOURCE: EFI memory map conflict or unavailable");
        return Outcome::NoRoom;
    }
    let reservation = match crate::rebar::gcd::Reservation::claim_hda(slot) {
        Ok(reservation) => reservation,
        Err(error) => {
            let _ = writeln!(out, "RESOURCE: DXE reservation refused {error:?}");
            return Outcome::NoRoom;
        }
    };
    let outcome = plan.assign(pci);
    if matches!(outcome, Outcome::Assigned | Outcome::RollbackFailed) {
        // A live or unverified decode must not be handed to another driver.
        core::mem::forget(reservation);
    }
    let (_, cmd, _, bar, _) = fn1_state(pci, pci.bdf);
    let _ = writeln!(
        out,
        "RESOURCE: {outcome:?} FN1_BAR0={bar:08x} FN1_CMD={cmd:08x}"
    );
    outcome
}

/// Phase 2: everything observed after the unlock EFI returned.
pub fn phase2_after_unlock(
    pci: &mut Pci,
    pcfg1_id: u32,
    out: &mut String,
) -> Result<&'static str, Status> {
    let bdf = pci.bdf;
    let hdr = pci.read32(bdf, 0x0C);
    let (id, cmd, class, bar0, bar1) = fn1_state(pci, bdf);
    let _ = writeln!(
        out,
        "\nPHASE2_AFTER_UNLOCK fn0_hdr0c={hdr:08x} fn0_multifunction={}",
        (hdr & 0x0080_0000) != 0
    );
    let _ = writeln!(
        out,
        "PHASE2_FN1 id={id:08x} cmd={cmd:08x} class={class:08x} bar0={bar0:08x} bar1={bar1:08x} visible={}",
        fn1_visible(id)
    );
    let gbar = pci.read32(bdf, 0x10);
    if gbar != 0 && gbar != 0xFFFF_FFFF && gbar & 1 == 0 {
        let base = gbar & !0xF;
        if let Ok(mut mmio) = unsafe { Mmio::new(base) } {
            let _ = writeln!(
                out,
                "PHASE2_MMIO base=0x{base:08x} 0x8A000={:08X} 0x88488={:08X} 0x8A15C={:08X}",
                mmio.read32(REG_PCFG1_ID),
                mmio.read32(REG_HDA_CTRL_488),
                mmio.read32(REG_SOR_EXPOSED)
            );
        }
    }
    if !fn1_visible(id) {
        let _ = writeln!(out, "RESULT: NOT_VISIBLE_AFTER_UNLOCK fn1=0x{id:08x}");
        return Ok("NOT_VISIBLE_AFTER_UNLOCK");
    }
    let tag = match assign_resources(pci, pcfg1_id, out) {
        Outcome::Unexpected => "VISIBLE_UNEXPECTED",
        Outcome::Skipped => "VISIBLE_RESOURCE_SKIPPED",
        Outcome::NoRoom => "VISIBLE_NO_ROOM",
        Outcome::Assigned => "EXPOSED_AND_ASSIGNED",
        Outcome::RolledBack => "VISIBLE_ROLLED_BACK",
        Outcome::RollbackFailed => {
            let _ = writeln!(out, "RESULT: VISIBLE_ROLLBACK_FAILED");
            commit_log(out);
            crate::cprintln!("CMPUNLOCKER-AUDIO: RESULT VISIBLE_ROLLBACK_FAILED");
            return Err(Status::DEVICE_ERROR);
        }
    };
    let _ = writeln!(out, "RESULT: {tag}");
    Ok(tag)
}

/// Header block for the merged FULL EFI (AUDIO.CFG=1) appended to HDAEXP.TXT.
pub fn merged_header() -> String {
    let mut out = String::new();
    let _ = writeln!(
        out,
        "\n================================================================================"
    );
    let _ = writeln!(
        out,
        "CMPUNLOCKER-HDA-CHAIN version={}  time={}  GPU_REGISTER_WRITES=at_most_1",
        env!("CARGO_PKG_VERSION"),
        timestamp()
    );
    let _ = writeln!(
        out,
        "Flow: merged audio step (AUDIO.CFG=1): gates -> optional single write BAR0+0x8A15C=0x4000000F -> compute unlock transaction/fuse -> post-unlock fn1 check -> if visible: bridge window +1MiB slot, fn1 BAR0, memory/bus-master."
    );
    let _ = writeln!(
        out,
        "Log file: {EXPOSE_LOG_FILE}  (appended on every audio-enabled boot)"
    );
    let _ = writeln!(
        out,
        "================================================================================"
    );
    out
}

/// Append the audio section to \EFI\40HX\HDAEXP.TXT and report on console.
pub fn commit_log(text: &str) {
    match boot_volume() {
        Ok(volume) => match append_log(volume, text) {
            Ok(()) => crate::cprintln!("CMPUNLOCKER-AUDIO: LOG_WRITTEN {EXPOSE_LOG_FILE}"),
            Err(status) => crate::cprintln!("CMPUNLOCKER-AUDIO: LOG_FAILED {:?}", status),
        },
        Err(status) => crate::cprintln!("CMPUNLOCKER-AUDIO: NO_VOLUME {:?}", status),
    }
}
