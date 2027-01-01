// SPDX-License-Identifier: MIT
//! The C EFI's opt-in 8 GiB BAR1 relocation, driven by a caller's PCI/MMIO IO.
//! Placement checks are not an ACPI resource grant or proof of root routing.
//! AMD ports with a private BAR window can use a DXE reservation instead.
use crate::{options::has_load_option, pci::Bdf};

mod amd;
pub use amd::{amd_placement, GcdDescriptor};

pub const BAR1_BYTES: u64 = 0x200000000;
pub const CYA: u32 = 0x88724;
pub const CAP: u32 = 0x88bbc;
pub const CFG: u32 = 0x88dcc;
pub const CONTROL: u32 = 0x88bc0;
const SELECTOR: u32 = 7;
const ENABLE: u32 = 0x80000000;
const HIGH_MMIO: u64 = 0x100000000;
const MIN_BAR3_BYTES: u64 = 0x1000;
const MAX_APERTURES: usize = 8;

pub fn file_policy(bytes: &[u8]) -> Option<bool> {
    match bytes {
        b"CMP40HX_REBAR_V1=1\n" => Some(true),
        b"CMP40HX_REBAR_V1=0\n" => Some(false),
        _ => None,
    }
}

pub fn requested(options: &[u8], file_enabled: bool) -> bool {
    !has_load_option(options, "norebar")
        && (has_load_option(options, "--experimental-rebar") || file_enabled)
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub struct Range {
    pub min: u64,
    pub max: u64,
}
impl Range {
    pub fn overlaps(self, base: u64, bytes: u64) -> bool {
        bytes
            .checked_sub(1)
            .and_then(|n| base.checked_add(n))
            .is_none_or(|end| base <= self.max && end >= self.min)
    }
}

/// ACPI resource-template descriptor; length always bounds the slice reads.
/// The returned size also advances past descriptors that are not memory.
pub fn parse_range(bytes: &[u8]) -> (Option<Range>, usize) {
    if bytes.len() < 3 {
        return (None, 0);
    }
    if bytes[0] == 0x79 {
        return (None, 2);
    }
    if bytes[0] & 0x80 == 0 {
        return (None, usize::from(bytes[0] & 7) + 1);
    }
    let len = usize::from(u16::from_le_bytes([bytes[1], bytes[2]]));
    let size = len + 3;
    if size > bytes.len() {
        return (None, size);
    }
    let read = |offset: usize, width: usize| {
        bytes[offset..offset + width]
            .iter()
            .enumerate()
            .fold(0, |v, (i, &b)| v | (u64::from(b) << (i * 8)))
    };
    let (min, mut max, span) = match bytes[0] & 0x7f {
        0x0a if len >= 0x2b => (read(14, 8), read(22, 8), read(38, 8)),
        0x07 if len >= 0x1b => (read(10, 4), read(14, 4), read(22, 4)),
        _ => return (None, size),
    };
    if max < min && span != 0 {
        if let Some(end) = min.checked_add(span - 1) {
            max = end;
        }
    }
    if bytes[3] != 0 || min > max {
        return (None, size);
    }
    (Some(Range { min, max }), size)
}

pub fn root_range(bytes: &[u8]) -> Option<Range> {
    let mut remaining = bytes;
    let mut best: Option<Range> = None;
    for _ in 0..128 {
        if remaining.first() == Some(&0x79) {
            break;
        }
        let (range, size) = parse_range(remaining);
        if let Some(cur) = range {
            if best.is_none_or(|old| {
                let high = cur.max >= 0x100000000;
                let old_high = old.max >= 0x100000000;
                (high && !old_high) || (high == old_high && cur.max - cur.min > old.max - old.min)
            }) {
                best = Some(cur);
            }
        }
        if size == 0 || size > remaining.len() {
            break;
        }
        remaining = &remaining[size..];
    }
    best
}

/// Memory apertures and bus numbers from one root bridge's ACPI template.
/// The default value has no bus range, so it never permits a placement.
#[derive(Clone, Copy, Debug, Default)]
pub struct RootResources {
    memory: [Option<Range>; MAX_APERTURES],
    buses: Option<Range>,
    /// A descriptor was translated, malformed or did not fit.
    unusable: bool,
}

impl RootResources {
    /// Records one address space descriptor (QWORD, DWORD or WORD).
    pub fn observe(&mut self, bytes: &[u8]) {
        // Field width, then the offsets of min, max, translation and length.
        let (width, fields) = match bytes.first() {
            Some(0x8a) => (8, [14, 22, 30, 38]),
            Some(0x87) => (4, [10, 14, 18, 22]),
            Some(0x88) => (2, [8, 10, 12, 14]),
            _ => return,
        };
        if bytes.len() < fields[3] + width {
            self.unusable = true;
            return;
        }
        let [min, max, translation, length] = fields.map(|offset| {
            bytes[offset..offset + width]
                .iter()
                .rev()
                .fold(0, |v, &b| (v << 8) | u64::from(b))
        });
        let kind = bytes[3]; // 0 memory, 1 I/O, 2 bus numbers
        if (kind != 0 && kind != 2) || length == 0 {
            return;
        }
        let max = if max < min {
            min.checked_add(length - 1)
        } else {
            Some(max)
        };
        let Some(range) = max.map(|max| Range { min, max }) else {
            self.unusable = true;
            return;
        };
        if kind == 2 {
            self.unusable |= self.buses.replace(range).is_some();
        } else if translation != 0 {
            self.unusable = true;
        } else if let Some(slot) = self.memory.iter_mut().find(|slot| slot.is_none()) {
            *slot = Some(range);
        } else {
            self.unusable = true;
        }
    }

    fn has_bus(&self, bus: u8) -> bool {
        self.buses
            .is_some_and(|range| (range.min..=range.max).contains(&u64::from(bus)))
    }

    pub fn bus_range(&self) -> Option<(u8, u8)> {
        if self.unusable {
            return None;
        }
        let range = self.buses?;
        (range.min <= range.max && range.max <= u64::from(u8::MAX))
            .then_some((range.min as u8, range.max as u8))
    }
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum Placement {
    /// No aperture can be tied to the GPU's bridge: do not touch the BARs.
    Unavailable,
    /// The whole new window must lie inside this root bridge aperture.
    Bounded(Range),
    /// A single AMD root's current footprint. Require a separate DXE grant.
    AmdFootprint(Range),
    /// The C EFI's search above the top of the memory map.
    Legacy,
}

impl Placement {
    /// Arithmetic check made before any write; BAR3's size is not known yet.
    fn may_fit(self) -> bool {
        match self {
            Self::Unavailable | Self::AmdFootprint(_) => false,
            Self::Legacy => true,
            Self::Bounded(range) => align_up(range.min.max(HIGH_MMIO), BAR1_BYTES)
                .and_then(|base| base.checked_add(BAR1_BYTES + MIN_BAR3_BYTES - 1))
                .is_some_and(|end| end <= range.max),
        }
    }
}

/// `roots` must list every root bridge of the GPU's PCI segment. The root is
/// identified by bus number and original window, not by handle order.
pub fn placement_for_roots(
    roots: &[RootResources],
    bridge_bus: u8,
    target_bus: u8,
    old: Range,
) -> Placement {
    // Some firmware lists only the current footprint, or no root at all. With
    // nowhere else to route from bus 0, keep the C search.
    if bridge_bus == 0 && roots.len() <= 1 {
        return Placement::Legacy;
    }
    let mut owners = roots
        .iter()
        .enumerate()
        .filter(|(_, root)| root.has_bus(bridge_bus));
    let Some((index, owner)) = owners.next() else {
        return Placement::Unavailable;
    };
    if owners.next().is_some() || !owner.has_bus(target_bus) {
        return Placement::Unavailable;
    }
    let Some(aperture) = owner
        .memory
        .iter()
        .flatten()
        .find(|range| range.min <= old.min && old.max <= range.max)
    else {
        return Placement::Unavailable;
    };
    let ambiguous = roots.iter().enumerate().any(|(other, root)| {
        root.unusable
            || root.buses.is_none()
            || (other != index
                && root
                    .memory
                    .iter()
                    .flatten()
                    .any(|range| range.min <= aperture.max && range.max >= aperture.min))
    });
    if ambiguous {
        Placement::Unavailable
    } else {
        Placement::Bounded(*aperture)
    }
}

pub fn align_up(value: u64, alignment: u64) -> Option<u64> {
    if !alignment.is_power_of_two() {
        return None;
    }
    value
        .checked_add(alignment - 1)
        .map(|v| v & !(alignment - 1))
        .filter(|&v| v != 0)
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub struct Bridge {
    pub root: usize,
    pub bdf: Bdf,
}

pub trait Io {
    fn gpu_read(&mut self, offset: u8) -> u32;
    fn gpu_write(&mut self, offset: u8, value: u32);
    fn root_count(&self) -> usize;
    fn bridge_read(&mut self, bridge: Bridge, offset: u8) -> u32;
    fn bridge_write(&mut self, bridge: Bridge, offset: u8, value: u32);
    fn mmio_read(&mut self, offset: u32) -> u32;
    fn mmio_write(&mut self, offset: u32, value: u32);
    // Fresh snapshots like C; failure returns zero/top or true/overlap.
    fn memory_top(&mut self) -> u64;
    fn memory_conflict(&mut self, base: u64, bytes: u64) -> bool;
    fn vram_read(&mut self, address: u64) -> u32;
    /// Claim existing free MMIO through the end of the transaction. Retain
    /// only on Configured, release on verified rollback.
    fn reserve_mmio(&mut self, _range: Range) -> bool {
        false
    }
    /// Where the new window may go. The default keeps the C EFI's search.
    fn placement(&mut self, _bridge: Bridge, _old: Range) -> Placement {
        Placement::Legacy
    }
}

fn bridges(
    io: &mut impl Io,
    target_bus: u8,
    mut visit: impl FnMut(&mut dyn Io, Bridge) -> bool,
) -> bool {
    for root in 0..io.root_count() {
        for bus in 0..target_bus {
            for device in 0..32 {
                let mut multi = true;
                for function in 0..8 {
                    if !multi {
                        break;
                    }
                    let bridge = Bridge {
                        root,
                        bdf: Bdf {
                            bus,
                            device,
                            function,
                        },
                    };
                    let id = io.bridge_read(bridge, 0);
                    if id == u32::MAX || id == 0 {
                        if function == 0 {
                            break;
                        }
                        continue;
                    }
                    let header = io.bridge_read(bridge, 0x0c);
                    if function == 0 && header & 0x00800000 == 0 {
                        multi = false;
                    }
                    if (header >> 16) & 0x7f == 1 && visit(io, bridge) {
                        return true;
                    }
                }
            }
        }
    }
    false
}

pub fn find_bridge(io: &mut impl Io, target_bus: u8) -> Option<Bridge> {
    let mut found = None;
    bridges(io, target_bus, |io, bridge| {
        if (io.bridge_read(bridge, 0x18) >> 8) & 0xff == u32::from(target_bus) {
            found = Some(bridge);
            true
        } else {
            false
        }
    });
    found
}

fn window(registers: [u32; 3]) -> Option<Range> {
    let [low, base_hi, limit_hi] = registers;
    if registers.contains(&u32::MAX) {
        return None;
    }
    let min = (u64::from((low >> 4) & 0xfff) << 20) | (u64::from(base_hi) << 32);
    let max = (u64::from((low >> 20) & 0xfff) << 20) | (u64::from(limit_hi) << 32) | 0xfffff;
    (min <= max).then_some(Range { min, max })
}

pub fn window_conflicts(
    io: &mut impl Io,
    target_bus: u8,
    selected: Bridge,
    base: u64,
    bytes: u64,
) -> bool {
    if bytes
        .checked_sub(1)
        .and_then(|n| base.checked_add(n))
        .is_none()
    {
        return true;
    }
    bridges(io, target_bus, |io, bridge| {
        if bridge == selected {
            return false;
        }
        let command = io.bridge_read(bridge, 4);
        if command == u32::MAX || command & 2 == 0 {
            return false;
        }
        let registers = [
            io.bridge_read(bridge, 0x24),
            io.bridge_read(bridge, 0x28),
            io.bridge_read(bridge, 0x2c),
        ];
        if registers[0] == 0 || registers[0] == 0xffff {
            return false;
        }
        window(registers).is_some_and(|range| range.overlaps(base, bytes))
    })
}

pub fn choose_window(
    io: &mut impl Io,
    target_bus: u8,
    bridge: Bridge,
    placement: Placement,
    required: u64,
    alignment: u64,
) -> Option<(u64, u8)> {
    if required == 0 {
        return None;
    }
    let (anchor, limit) = match placement {
        Placement::Unavailable | Placement::AmdFootprint(_) => return None,
        Placement::Legacy => (io.memory_top().max(HIGH_MMIO), u64::MAX),
        Placement::Bounded(range) => (range.min.max(HIGH_MMIO), range.max),
    };
    let step = align_up(required, alignment).unwrap_or(alignment);
    let first = align_up(anchor, alignment)?;
    for attempt in 0..12 {
        // Legacy gaps grow as in C. An aperture is finite: walk every slot.
        let gap = match placement {
            Placement::Bounded(_) => alignment.checked_mul(u64::from(attempt))?,
            _ if attempt == 0 => 0,
            _ => step.checked_mul(1 << attempt)?,
        };
        let candidate = first.checked_add(gap)?;
        if candidate.checked_add(required - 1)? > limit {
            break;
        }
        if window_conflicts(io, target_bus, bridge, candidate, required)
            || io.memory_conflict(candidate, required)
        {
            continue;
        }
        return Some((candidate, attempt));
    }
    None
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub struct Saved {
    pub xve: [u32; 4], // CYA, CFG, CAP, Control
    pub command: u32,
    pub bars: [u32; 4],
    pub bridge: Bridge,
    pub bridge_command: u32,
    pub window: [u32; 3],
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum Outcome {
    NotPrefetchable,
    NoBridge,
    XveRejected,
    Bar1SizeRejected,
    Bar3SizeRejected,
    NoWindow,
    ApertureRejected,
    RouteRejected,
    ReservationRejected,
    RollbackFailed,
    /// PCI configuration verified without reading the relocated aperture.
    Configured,
    Active,
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub struct Report {
    pub outcome: Outcome,
    pub saved: Option<Saved>,
    pub bar1_probe: [u32; 2],
    pub bar3_bytes: u64,
    pub base: u64,
    pub bar3_base: u64,
    pub limit: u64,
    pub attempt: u8,
    pub readback: [u32; 2],
    pub vram: [u32; 2],
}

fn revert(io: &mut impl Io, saved: Saved) {
    io.bridge_write(saved.bridge, 4, saved.bridge_command & !2);
    for (offset, value) in [0x24, 0x28, 0x2c].into_iter().zip(saved.window) {
        io.bridge_write(saved.bridge, offset, value);
    }
    for (offset, value) in [0x14, 0x18, 0x1c, 0x20].into_iter().zip(saved.bars) {
        io.gpu_write(offset, value);
    }
    io.gpu_write(4, saved.command);
    io.bridge_write(saved.bridge, 4, saved.bridge_command);
    io.mmio_write(CONTROL, saved.xve[3]);
    io.mmio_write(CFG, saved.xve[1]);
    io.mmio_write(CYA, saved.xve[0]);
    io.mmio_read(CYA);
}

/// Call only after native compute unlock completion and effective opt-in. Outcomes
/// after mutation attempt the C rollback and permit its best-effort handoff.
pub fn relocate(io: &mut impl Io, target_bus: u8) -> Report {
    let mut report = Report {
        outcome: Outcome::NotPrefetchable,
        saved: None,
        bar1_probe: [0; 2],
        bar3_bytes: 0,
        base: 0,
        bar3_base: 0,
        limit: 0,
        attempt: 0,
        readback: [0; 2],
        vram: [0; 2],
    };
    let xve = [
        io.mmio_read(CYA),
        io.mmio_read(CFG),
        io.mmio_read(CAP),
        io.mmio_read(CONTROL),
    ];
    let command = io.gpu_read(4);
    let bars = [
        io.gpu_read(0x14),
        io.gpu_read(0x18),
        io.gpu_read(0x1c),
        io.gpu_read(0x20),
    ];
    if bars[0] & 15 != 12 {
        return report;
    }
    report.outcome = Outcome::NoBridge;
    let Some(bridge) = find_bridge(io, target_bus) else {
        return report;
    };
    let saved = Saved {
        xve,
        command,
        bars,
        bridge,
        bridge_command: io.bridge_read(bridge, 4),
        window: [
            io.bridge_read(bridge, 0x24),
            io.bridge_read(bridge, 0x28),
            io.bridge_read(bridge, 0x2c),
        ],
    };
    report.saved = Some(saved);
    // Decide the route while nothing has been written. An unreadable original
    // window is refused by resize(), with the same accesses as C.
    let placement = window(saved.window).map_or(Placement::Legacy, |old| io.placement(bridge, old));
    if let Placement::AmdFootprint(footprint) = placement {
        report.outcome = amd::relocate(io, target_bus, saved, footprint, &mut report);
        return report;
    }
    if !placement.may_fit() {
        report.outcome = Outcome::NoWindow;
        return report;
    }
    io.mmio_write(CYA, 0x30);
    io.mmio_write(CFG, (xve[1] & !15) | ENABLE | SELECTOR);
    if io.mmio_read(CFG) & (ENABLE | 15) != ENABLE | SELECTOR {
        io.mmio_read(CFG); // C's failure diagnostic read.
        io.mmio_write(CFG, xve[1]);
        io.mmio_write(CYA, xve[0]);
        report.outcome = Outcome::XveRejected;
        return report;
    }
    io.mmio_write(CONTROL, (xve[3] & !0x3f00) | (13 << 8));
    for offset in [CYA, CFG, CAP, CONTROL] {
        io.mmio_read(offset);
    }
    io.gpu_write(4, command & !2);
    io.bridge_write(bridge, 4, saved.bridge_command & !2);
    io.gpu_write(0x14, u32::MAX);
    io.gpu_write(0x18, u32::MAX);
    report.bar1_probe = [io.gpu_read(0x14), io.gpu_read(0x18)];
    let failure = resize(io, target_bus, saved, placement, &mut report);
    if let Some(outcome) = failure {
        report.outcome = outcome;
        revert(io, saved);
    } else {
        report.outcome = Outcome::Active;
    }
    report
}

fn resize(
    io: &mut impl Io,
    target_bus: u8,
    saved: Saved,
    placement: Placement,
    report: &mut Report,
) -> Option<Outcome> {
    if report.bar1_probe[0] & !15 != 0 || report.bar1_probe[1] != 0xfffffffe {
        return Some(Outcome::Bar1SizeRejected);
    }
    io.gpu_write(0x1c, u32::MAX);
    io.gpu_write(0x20, u32::MAX);
    let mask = u64::from(io.gpu_read(0x1c) & !15) | (u64::from(io.gpu_read(0x20)) << 32);
    let size = if mask == 0 {
        0x2000000
    } else {
        (!mask).wrapping_add(1)
    };
    report.bar3_bytes = size;
    if !size.is_power_of_two() || size < 0x1000 || BAR1_BYTES.checked_add(size).is_none() {
        return Some(Outcome::Bar3SizeRejected);
    }
    let Some(required) = align_up(BAR1_BYTES, size).and_then(|n| n.checked_add(size)) else {
        return Some(Outcome::NoWindow);
    };
    if window(saved.window).is_none_or(|old| old.max == u64::MAX) {
        return Some(Outcome::NoWindow);
    }
    let Some((base, attempt)) = choose_window(
        io,
        target_bus,
        saved.bridge,
        placement,
        required,
        BAR1_BYTES,
    ) else {
        return Some(Outcome::NoWindow);
    };
    report.base = base;
    report.attempt = attempt;
    // The chosen window has already been checked for this complete span.
    report.bar3_base = (base + BAR1_BYTES + size - 1) & !(size - 1);
    report.limit = report.bar3_base + size - 1;
    for (offset, value) in [
        (0x14, base as u32 | 12),
        (0x18, (base >> 32) as u32),
        (0x1c, report.bar3_base as u32 | 12),
        (0x20, (report.bar3_base >> 32) as u32),
    ] {
        io.gpu_write(offset, value);
    }
    let low = 0x00010001
        | (((base >> 20) & 0xfff) << 4) as u32
        | (((report.limit >> 20) & 0xfff) << 20) as u32;
    io.bridge_write(saved.bridge, 0x24, low);
    io.bridge_write(saved.bridge, 0x28, (base >> 32) as u32);
    io.bridge_write(saved.bridge, 0x2c, (report.limit >> 32) as u32);
    io.bridge_write(saved.bridge, 4, saved.bridge_command);
    io.gpu_write(4, saved.command);
    report.readback = [io.gpu_read(0x14), io.gpu_read(0x18)];
    // Legacy keeps C's accesses. A bounded move must also read back every
    // decode register before touching the new addresses.
    if matches!(placement, Placement::Bounded(_))
        && !decodes(
            io,
            saved,
            report,
            [low, (base >> 32) as u32, (report.limit >> 32) as u32],
        )
    {
        return Some(Outcome::ApertureRejected);
    }
    report.vram = [io.vram_read(base), io.vram_read(base + BAR1_BYTES / 2)];
    let assigned = u64::from(report.readback[0] & !15) | (u64::from(report.readback[1]) << 32);
    (assigned != base || report.vram == [u32::MAX; 2]).then_some(Outcome::ApertureRejected)
}

fn decodes(io: &mut impl Io, saved: Saved, report: &Report, window: [u32; 3]) -> bool {
    let address = |low: u32, high: u32| u64::from(low & !15) | (u64::from(high) << 32);
    address(report.readback[0], report.readback[1]) == report.base
        && address(io.gpu_read(0x1c), io.gpu_read(0x20)) == report.bar3_base
        // Bits 0..3 and 16..19 of the base/limit register are capabilities.
        && io.bridge_read(saved.bridge, 0x24) & 0xfff0fff0 == window[0] & 0xfff0fff0
        && io.bridge_read(saved.bridge, 0x28) == window[1]
        && io.bridge_read(saved.bridge, 0x2c) == window[2]
        // I/O, memory and bus master enables; status bits may change.
        && io.bridge_read(saved.bridge, 4) & 7 == saved.bridge_command & 7
        && io.gpu_read(4) & 7 == saved.command & 7
}
