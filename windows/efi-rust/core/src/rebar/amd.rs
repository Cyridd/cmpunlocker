// SPDX-License-Identifier: MIT
//! AMD single-root systems in issue #25. A chipset slot can sit behind
//! several ports forwarding exactly the same pair of GPU resources.
use super::{
    bridges, window, Bridge, Io, Outcome, Placement, Range, Report, RootResources, Saved,
    BAR1_BYTES, CAP, CFG, CONTROL, CYA, ENABLE, HIGH_MMIO, SELECTOR,
};
use crate::pci::Bdf;

const ROOT_PORT: u32 = 0x14db1022;
const DOWNSTREAM: u32 = 0x43f51022;
const STOCK_BAR1: u64 = 64 << 20;
const BAR3: u64 = 32 << 20;
const SPAN: u64 = BAR1_BYTES + BAR3;
const BAR_REGS: [u8; 4] = [0x14, 0x18, 0x1c, 0x20];
const WINDOW_REGS: [u8; 3] = [0x24, 0x28, 0x2c];

/// PI EFI_GCD_MEMORY_SPACE_DESCRIPTOR. Handles are opaque, never dereferenced.
#[repr(C)]
#[derive(Clone, Copy, Default)]
pub struct GcdDescriptor {
    pub base: u64,
    pub length: u64,
    pub capabilities: u64,
    pub attributes: u64,
    pub kind: u32,
    pub image: usize,
    pub device: usize,
}

impl GcdDescriptor {
    pub const MMIO: u32 = 3;

    /// An image handle of zero requires an unallocated descriptor.
    pub fn covers(&self, range: Range, image: usize) -> bool {
        self.kind == Self::MMIO
            && self.image == image
            && self.device == 0
            && range.min <= range.max
            && self.base <= range.min
            && self
                .base
                .checked_add(self.length)
                .is_some_and(|end| end > range.max)
    }
}

/// Called for a single root in segment zero. Do not fall through to the
/// unbounded memory-top search on a recognized port with missing resources.
pub fn amd_placement(
    root: Option<&RootResources>,
    id: u32,
    bus: u8,
    target: Bdf,
    old: Range,
) -> Option<Placement> {
    if !matches!(id, ROOT_PORT | DOWNSTREAM) {
        return None;
    }
    let Some(root) = root else {
        return Some(Placement::Unavailable);
    };
    let mut high = root.memory.iter().flatten().filter(|r| r.max >= HIGH_MMIO);
    let range = high.next().filter(|r| {
        !root.unusable
            && root.has_bus(0)
            && root.has_bus(bus)
            && root.has_bus(target.bus)
            && target.device == 0
            && target.function == 0
            && high.next().is_none()
            && r.min >= HIGH_MMIO
            && r.min <= old.min
            && old.max <= r.max
    });
    Some(
        range
            .copied()
            .map_or(Placement::Unavailable, Placement::AmdFootprint),
    )
}

fn read_window(io: &mut dyn Io, bridge: Bridge) -> [u32; 3] {
    WINDOW_REGS.map(|r| io.bridge_read(bridge, r))
}

fn bars(base: u64, size: u64) -> [u32; 4] {
    let bar3 = base + size;
    [
        base as u32 | 12,
        (base >> 32) as u32,
        bar3 as u32 | 12,
        (bar3 >> 32) as u32,
    ]
}

// A type-0 function with another assigned 64-bit prefetchable BAR could
// lose its resource when the old window closes. Inspect without sizing it.
fn private_bus(io: &mut impl Io, bus: u8) -> bool {
    for device in 0..32 {
        for function in 0..8 {
            if device == 0 && function == 0 {
                continue;
            }
            let peer = Bridge {
                root: 0,
                bdf: Bdf {
                    bus,
                    device,
                    function,
                },
            };
            if matches!(io.bridge_read(peer, 0), 0 | u32::MAX) {
                if function == 0 {
                    break;
                }
                continue;
            }
            let header = io.bridge_read(peer, 0x0c);
            if header & 0x7f0000 != 0 {
                return false;
            }
            let mut regs = (0x10..=0x24).step_by(4);
            while let Some(reg) = regs.next() {
                let low = io.bridge_read(peer, reg);
                if low == u32::MAX {
                    return false;
                }
                if low & 7 == 4 {
                    let Some(high) = regs.next() else {
                        return false;
                    };
                    let upper = io.bridge_read(peer, high);
                    if upper == u32::MAX || (low & 8 != 0 && (upper != 0 || low & !15 != 0)) {
                        return false;
                    }
                }
            }
            if function == 0 && header & 0x800000 == 0 {
                break;
            }
        }
    }
    true
}

// Bus order is root to leaf. Require a unique, continuous path, with no
// shared or wider parent window. Never disable an entire chipset bridge.
fn route(
    io: &mut impl Io,
    target: u8,
    saved: Saved,
    new: Range,
    path: &mut [Bridge],
) -> Option<usize> {
    let old = window(saved.window)?;
    let mut count = 0;
    let mut next = 0;
    let mut last = u8::MAX;
    let invalid = bridges(io, target, |io, port| {
        let buses = io.bridge_read(port, 0x18);
        let secondary = (buses >> 8) as u8;
        let subordinate = (buses >> 16) as u8;
        let command = io.bridge_read(port, 4);
        if buses == u32::MAX || command == u32::MAX {
            return true;
        }
        if secondary != 0 && (secondary..=subordinate).contains(&target) {
            if count == path.len()
                || port.bdf.bus != next
                || buses as u8 != next
                || secondary <= next
                || subordinate > last
                || command & 2 == 0
                || read_window(io, port) != saved.window
                || (count == 0 && io.bridge_read(port, 0) != ROOT_PORT)
            {
                return true;
            }
            path[count] = port;
            count += 1;
            next = secondary;
            last = subordinate;
        } else if command & 2 != 0 {
            let regs = read_window(io, port);
            if regs.contains(&u32::MAX)
                || window(regs).is_some_and(|r| {
                    r.overlaps(new.min, SPAN) || r.overlaps(old.min, STOCK_BAR1 + BAR3)
                })
            {
                return true;
            }
        }
        false
    });
    (!invalid && next == target && last == target && count > 0 && path[count - 1] == saved.bridge)
        .then_some(count)
}

fn command(io: &mut impl Io, value: u32) -> bool {
    // Zero the adjacent write-one-to-clear status bits.
    io.gpu_write(4, value & 0xffff);
    io.gpu_read(4) & 0xffff == value & 0xffff
}

fn close(io: &mut impl Io, path: &[Bridge]) -> bool {
    // Both the stock and new bases are above 4 GiB. Lowering only the
    // limit closes prefetch decode and leaves BAR0 and sibling I/O live.
    path.iter().all(|&port| {
        io.bridge_write(port, 0x2c, 0);
        io.bridge_read(port, 0x2c) == 0 && !matches!(io.bridge_read(port, 0x28), 0 | u32::MAX)
    })
}

fn program(io: &mut impl Io, path: &[Bridge], values: [u32; 4], regs: [u32; 3]) -> bool {
    for (offset, value) in BAR_REGS.into_iter().zip(values) {
        io.gpu_write(offset, value);
    }
    if BAR_REGS.map(|r| io.gpu_read(r)) != values {
        return false;
    }
    // Reopen from leaf to root, writing the high limit last.
    path.iter().rev().all(|&port| {
        for (offset, value) in WINDOW_REGS.into_iter().zip(regs) {
            io.bridge_write(port, offset, value);
        }
        read_window(io, port) == regs
    })
}

fn restore(io: &mut impl Io, saved: Saved, path: &[Bridge]) -> bool {
    if !close(io, path) || !command(io, saved.command & !4) {
        return false;
    }
    // BAR0 needs memory decode. Restore the size before writing the old
    // address, whose low bits would be lost with the 8 GiB mask.
    io.mmio_write(CONTROL, saved.xve[3]);
    io.mmio_write(CFG, saved.xve[1]);
    io.mmio_write(CYA, saved.xve[0]);
    [CYA, CFG, CAP, CONTROL].map(|r| io.mmio_read(r)) == saved.xve
        && command(io, saved.command & !6)
        && program(io, path, saved.bars, saved.window)
        && command(io, saved.command)
}

fn resize(
    io: &mut impl Io,
    saved: Saved,
    path: &[Bridge],
    report: &mut Report,
) -> Result<(), Outcome> {
    if !command(io, saved.command & !4) {
        return Err(Outcome::RouteRejected);
    }
    io.mmio_write(CYA, 0x30);
    io.mmio_write(CFG, (saved.xve[1] & !15) | ENABLE | SELECTOR);
    if io.mmio_read(CFG) & (ENABLE | 15) != ENABLE | SELECTOR || io.mmio_read(CAP) & (1 << 17) == 0
    {
        return Err(Outcome::XveRejected);
    }
    io.mmio_write(CONTROL, (saved.xve[3] & !0x3f00) | (13 << 8));
    if io.mmio_read(CONTROL) & 0x3f07 != 0xd01 || !command(io, saved.command & !6) {
        return Err(Outcome::XveRejected);
    }
    for offset in BAR_REGS {
        io.gpu_write(offset, u32::MAX);
    }
    report.bar1_probe = [io.gpu_read(0x14), io.gpu_read(0x18)];
    if report.bar1_probe != [12, 0xfffffffe] {
        return Err(Outcome::Bar1SizeRejected);
    }
    if [io.gpu_read(0x1c), io.gpu_read(0x20)] != [0xfe00000c, u32::MAX] {
        return Err(Outcome::Bar3SizeRejected);
    }
    report.bar3_bytes = BAR3;
    // 8 GiB alignment and 32 MiB BAR3 fix both low fields.
    let regs = [
        0x01f10001,
        (report.base >> 32) as u32,
        (report.limit >> 32) as u32,
    ];
    let expected = bars(report.base, BAR1_BYTES);
    if !program(io, path, expected, regs) || !command(io, saved.command) {
        return Err(Outcome::ApertureRejected);
    }
    let actual = BAR_REGS.map(|r| io.gpu_read(r));
    report.readback = [actual[0], actual[1]];
    if actual != expected
        || io.mmio_read(CONTROL) & 0x3f07 != 0xd01
        || !path.iter().all(|&port| {
            let command = io.bridge_read(port, 4);
            command != u32::MAX && command & 2 != 0 && read_window(io, port) == regs
        })
    {
        return Err(Outcome::ApertureRejected);
    }
    Ok(())
}

pub(super) fn relocate(
    io: &mut impl Io,
    target: u8,
    saved: Saved,
    footprint: Range,
    report: &mut Report,
) -> Outcome {
    let Some(old) = window(saved.window) else {
        return Outcome::RouteRejected;
    };
    if io.root_count() != 1
        || saved.window[0] & 0xf000f != 0x10001
        || old.min < HIGH_MMIO
        || old.min % STOCK_BAR1 != 0
        || old.max - old.min != STOCK_BAR1 + BAR3 - 1
        || saved.bars != bars(old.min, STOCK_BAR1)
        || saved.command == u32::MAX
        || saved.command & 2 == 0
        || saved.xve.contains(&u32::MAX)
        || saved.xve[3] & 0x3f07 != 0x601
    {
        return Outcome::RouteRejected;
    }
    // Only the highest aligned pair below the entire current footprint.
    // A hole in GetMemoryMap alone never authorizes this move.
    let Some(base) = footprint
        .min
        .checked_sub(SPAN)
        .map(|n| n & !(BAR1_BYTES - 1))
        .filter(|&n| n >= HIGH_MMIO)
    else {
        return Outcome::NoWindow;
    };
    let new = Range {
        min: base,
        max: base + SPAN - 1,
    };
    let mut ports = [saved.bridge; 8];
    let Some(count) = route(io, target, saved, new, &mut ports) else {
        return Outcome::RouteRejected;
    };
    let path = &ports[..count];
    if !private_bus(io, target) {
        return Outcome::RouteRejected;
    }
    if io.memory_conflict(base, SPAN) {
        return Outcome::NoWindow;
    }
    report.base = base;
    report.bar3_base = base + BAR1_BYTES;
    report.limit = new.max;
    if !io.reserve_mmio(new) {
        return Outcome::ReservationRejected;
    }
    if !close(io, path) {
        // No GPU changes yet. Even a read-only port can be left as found.
        for &port in path.iter().rev() {
            io.bridge_write(port, 0x2c, saved.window[2]);
        }
        return if path
            .iter()
            .all(|&port| read_window(io, port) == saved.window)
        {
            Outcome::RouteRejected
        } else {
            Outcome::RollbackFailed
        };
    }
    match resize(io, saved, path, report) {
        Ok(()) => Outcome::Configured,
        Err(reason) if restore(io, saved, path) => reason,
        Err(_) => Outcome::RollbackFailed,
    }
}
