// SPDX-License-Identifier: MIT
//! Assign an unconfigured CMP HDA function without probing other devices.
use crate::pci::{Bdf, Config};
use crate::rebar::Range;

pub const CLASS: u32 = 0x0004_0300;
const ID: u32 = 0x10f9_10de;
pub const STEP: u32 = 1 << 20;
const FLOOR: u32 = 0x4000_0000;
const MEMORY_AND_MASTER: u32 = 6;

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum Outcome {
    Unexpected,
    Skipped,
    NoRoom,
    Assigned,
    RolledBack,
    RollbackFailed,
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum PlanError {
    UnexpectedAudio {
        bdf: Bdf,
        offset: u8,
        value: u32,
    },
    Unreadable {
        bdf: Bdf,
        offset: u8,
    },
    AudioAssigned {
        bdf: Bdf,
        command: u32,
        offset: u8,
        value: u32,
    },
    UnsupportedHeader {
        bdf: Bdf,
        header: u32,
    },
    UnsupportedBar {
        bdf: Bdf,
        offset: u8,
        value: u32,
    },
    UnsupportedPrefetch {
        bdf: Bdf,
        value: u32,
    },
    ParentBridge {
        bdf: Bdf,
        buses: u32,
        command: u32,
    },
    NoParentBridge {
        gpu_bus: u8,
    },
    WindowBounds {
        bridge: Bdf,
        window: u32,
        gpu_bar: u32,
    },
    SlotConflict {
        bdf: Bdf,
        offset: u8,
        base: u64,
        end: u64,
    },
}

impl PlanError {
    pub const fn outcome(self) -> Outcome {
        match self {
            Self::UnexpectedAudio { .. } => Outcome::Unexpected,
            Self::WindowBounds { .. } | Self::SlotConflict { .. } => Outcome::NoRoom,
            Self::Unreadable { .. }
            | Self::AudioAssigned { .. }
            | Self::UnsupportedHeader { .. }
            | Self::UnsupportedBar { .. }
            | Self::UnsupportedPrefetch { .. }
            | Self::ParentBridge { .. }
            | Self::NoParentBridge { .. } => Outcome::Skipped,
        }
    }
}

fn read(io: &mut dyn Config, bdf: Bdf, offset: u8) -> Result<u32, PlanError> {
    let value = io.read32(bdf, offset);
    if value == u32::MAX {
        return Err(PlanError::Unreadable { bdf, offset });
    }
    Ok(value)
}

// Upper 32-bit address registers (64-bit BAR high DWORD, bridge prefetchable
// upper base/limit) can legitimately hold 0xFFFFFFFF — for example EDK2 writes
// 0xFFFFFFFF to Prefetchable Base Upper 32 Bits (0x28) when disabling a bridge
// window. Only treat 0xFFFFFFFF as unreadable if the function itself stopped
// responding.
fn read_upper(io: &mut dyn Config, bdf: Bdf, offset: u8) -> Result<u32, PlanError> {
    let value = io.read32(bdf, offset);
    if value == u32::MAX && matches!(io.read32(bdf, 0) as u16, 0 | 0xffff) {
        return Err(PlanError::Unreadable { bdf, offset });
    }
    Ok(value)
}

fn scan(
    io: &mut impl Config,
    root_bus: u8,
    max_bus: u8,
    mut visit: impl FnMut(&mut dyn Config, Bdf, bool) -> Result<(), PlanError>,
) -> Result<(), PlanError> {
    if root_bus > max_bus {
        return Ok(());
    }
    let mut queued = [false; 256];
    let mut visited = [false; 256];
    queued[usize::from(root_bus)] = true;
    while let Some(bus) =
        (usize::from(root_bus)..=usize::from(max_bus)).find(|&bus| queued[bus] && !visited[bus])
    {
        visited[bus] = true;
        let bus = bus as u8;
        for device in 0..32 {
            for function in 0..8 {
                let bdf = Bdf {
                    bus,
                    device,
                    function,
                };
                if matches!(io.read32(bdf, 0) as u16, 0 | 0xffff) {
                    if function == 0 {
                        break;
                    }
                    continue;
                }
                let header = read(io, bdf, 0x0c)? >> 16;
                let bridge = match header & 0x7f {
                    0 => false,
                    1 => true,
                    _ => return Err(PlanError::UnsupportedHeader { bdf, header }),
                };
                if bridge {
                    let buses = read(io, bdf, 0x18)?;
                    let secondary = (buses >> 8) as u8;
                    let subordinate = (buses >> 16) as u8;
                    if secondary > bus && secondary <= subordinate && secondary <= max_bus {
                        queued[usize::from(secondary)] = true;
                    }
                }
                visit(io, bdf, bridge)?;
                if function == 0 && header & 0x80 == 0 {
                    break;
                }
            }
        }
    }
    Ok(())
}

fn window(reg: u32) -> Range {
    Range {
        min: u64::from((reg & 0xfff0) << 16),
        max: u64::from((reg & 0xfff0_0000) | (STEP - 1)),
    }
}

fn check_window(bdf: Bdf, offset: u8, slot: Range, other: Range) -> Result<(), PlanError> {
    if other.min <= other.max && other.overlaps(slot.min, u64::from(STEP)) {
        return Err(PlanError::SlotConflict {
            bdf,
            offset,
            base: other.min,
            end: other.max,
        });
    }
    Ok(())
}

// A naturally aligned BAR cannot be larger than the lowest set bit of
// its base. Reject the entire possible span without sizing a live peer.
fn check_bar(bdf: Bdf, offset: u8, slot: Range, base: u64) -> Result<(), PlanError> {
    if base != 0 {
        let size = base & base.wrapping_neg();
        if slot.overlaps(base, size) {
            return Err(PlanError::SlotConflict {
                bdf,
                offset,
                base,
                end: base.saturating_add(size - 1),
            });
        }
    }
    Ok(())
}

fn check_function(
    io: &mut dyn Config,
    bdf: Bdf,
    bridge: bool,
    slot: Range,
) -> Result<(), PlanError> {
    let (last, rom) = if bridge { (0x14, 0x38) } else { (0x24, 0x30) };
    let mut bars = (0x10..=last).step_by(4);
    while let Some(offset) = bars.next() {
        let low = read(io, bdf, offset)?;
        if low & 1 != 0 {
            continue;
        }
        let high = match low & 6 {
            0 => 0,
            4 => {
                let hi_offset = bars.next().ok_or(PlanError::UnsupportedBar {
                    bdf,
                    offset,
                    value: low,
                })?;
                read_upper(io, bdf, hi_offset)?
            }
            _ => {
                return Err(PlanError::UnsupportedBar {
                    bdf,
                    offset,
                    value: low,
                });
            }
        };
        check_bar(
            bdf,
            offset,
            slot,
            (u64::from(high) << 32) | u64::from(low & !15),
        )?;
    }
    check_bar(bdf, rom, slot, u64::from(read(io, bdf, rom)? & !0x7ff))?;
    if bridge {
        check_window(bdf, 0x20, slot, window(read(io, bdf, 0x20)?))?;
        let pref = read(io, bdf, 0x24)?;
        let mut range = window(pref);
        match pref & 0x000f_000f {
            0 => (),
            0x0001_0001 => {
                range.min |= u64::from(read_upper(io, bdf, 0x28)?) << 32;
                range.max |= u64::from(read_upper(io, bdf, 0x2c)?) << 32;
            }
            _ => return Err(PlanError::UnsupportedPrefetch { bdf, value: pref }),
        }
        check_window(bdf, 0x24, slot, range)?;
    }
    Ok(())
}

#[derive(Debug)]
pub struct Plan {
    bridge: Bdf,
    window: u32,
    address: u32,
    audio: Bdf,
    command: u32,
    bar: u32,
}

/// Only extend a single root port. An additional upstream bridge would
/// require proving forwarding through the whole path before assignment.
pub fn plan(io: &mut impl Config, gpu: Bdf, expected_id: u32) -> Result<Plan, PlanError> {
    plan_in_bus_range(io, gpu, expected_id, 0, u8::MAX)
}

/// Same as [`plan`], walking only buses reachable from `root_bus` within
/// `root_bus..=max_bus` so unforwarded buses beyond ECAM are never probed.
pub fn plan_in_bus_range(
    io: &mut impl Config,
    gpu: Bdf,
    expected_id: u32,
    root_bus: u8,
    max_bus: u8,
) -> Result<Plan, PlanError> {
    let audio = Bdf { function: 1, ..gpu };
    if gpu.function != 0 || gpu.bus == 0 || expected_id != ID {
        return Err(PlanError::UnexpectedAudio {
            bdf: gpu,
            offset: 0,
            value: expected_id,
        });
    }
    let audio_id = read(io, audio, 0)?;
    if audio_id != ID {
        return Err(PlanError::UnexpectedAudio {
            bdf: audio,
            offset: 0,
            value: audio_id,
        });
    }
    let audio_class = read(io, audio, 8)?;
    if audio_class >> 8 != CLASS {
        return Err(PlanError::UnexpectedAudio {
            bdf: audio,
            offset: 8,
            value: audio_class,
        });
    }
    let audio_hdr = read(io, audio, 0x0c)?;
    if audio_hdr & 0x007f_0000 != 0 {
        return Err(PlanError::UnexpectedAudio {
            bdf: audio,
            offset: 0x0c,
            value: audio_hdr,
        });
    }
    let command = read(io, audio, 4)? & 0xffff;
    let bar = read(io, audio, 0x10)?;
    // Keep firmware assignments intact. This transaction only supports an
    // unassigned 32-bit, non-prefetchable BAR0 on the known HDA controller.
    if bar != 0 || command == 0xffff {
        return Err(PlanError::AudioAssigned {
            bdf: audio,
            command,
            offset: 0x10,
            value: bar,
        });
    }
    for offset in (0x14..=0x24).step_by(4) {
        let value = io.read32(audio, offset);
        if value != 0 {
            return Err(PlanError::AudioAssigned {
                bdf: audio,
                command,
                offset,
                value,
            });
        }
    }

    let mut parent = None;
    scan(io, root_bus, max_bus, |io, bdf, bridge| {
        if !bridge {
            return Ok(());
        }
        let buses = read(io, bdf, 0x18)?;
        let secondary = (buses >> 8) as u8;
        let subordinate = (buses >> 16) as u8;
        if secondary == 0 || !(secondary..=subordinate).contains(&gpu.bus) {
            return Ok(());
        }
        if secondary != gpu.bus
            || buses as u8 != bdf.bus
            || bdf.bus >= secondary
            || parent.is_some()
        {
            return Err(PlanError::ParentBridge {
                bdf,
                buses,
                command: 0,
            });
        }
        let cmd = read(io, bdf, 4)?;
        if cmd & 2 == 0 {
            return Err(PlanError::ParentBridge {
                bdf,
                buses,
                command: cmd,
            });
        }
        parent = Some(bdf);
        Ok(())
    })?;
    let bridge = parent.ok_or(PlanError::NoParentBridge { gpu_bus: gpu.bus })?;
    let reg = read(io, bridge, 0x20)?;
    let old = window(reg);
    let gpu_bar_raw = read(io, gpu, 0x10)?;
    let gpu_bar = u64::from(gpu_bar_raw & !15);
    if !(old.min..=old.max).contains(&gpu_bar) || old.min < u64::from(FLOOR + STEP) {
        return Err(PlanError::WindowBounds {
            bridge,
            window: reg,
            gpu_bar: gpu_bar_raw,
        });
    }
    let address = old.min as u32 - STEP;
    let plan = Plan {
        bridge,
        window: reg,
        address,
        audio,
        command,
        bar,
    };
    scan(io, root_bus, max_bus, |io, bdf, bridge| {
        check_function(io, bdf, bridge, plan.slot())
    })?;
    Ok(plan)
}

fn command(io: &mut impl Config, audio: Bdf, value: u32) -> bool {
    // Write zero to W1C Status, and never accept an all-ones error as success.
    io.write32(audio, 4, value);
    let actual = io.read32(audio, 4);
    actual != u32::MAX && actual & 0xffff == value
}

impl Plan {
    pub fn slot(&self) -> Range {
        let min = u64::from(self.address);
        Range {
            min,
            max: min + u64::from(STEP) - 1,
        }
    }

    /// The caller must reserve the complete slot with firmware first.
    pub fn assign(self, io: &mut impl Config) -> Outcome {
        // Firmware calls separate preflight from the first config write.
        if io.read32(self.audio, 0) != ID
            || io.read32(self.audio, 4) & 0xffff != self.command
            || io.read32(self.audio, 0x10) != self.bar
            || io.read32(self.bridge, 0x20) != self.window
        {
            return Outcome::Skipped;
        }
        let off = self.command & !MEMORY_AND_MASTER;
        if !command(io, self.audio, off) {
            return if command(io, self.audio, self.command) {
                Outcome::RolledBack
            } else {
                Outcome::RollbackFailed
            };
        }
        io.write32(self.audio, 0x10, u32::MAX);
        let mask = io.read32(self.audio, 0x10);
        io.write32(self.audio, 0x10, self.bar);
        let size = (!mask).wrapping_add(1);
        if io.read32(self.audio, 0x10) != self.bar
            || !size.is_power_of_two()
            || !(0x100..=STEP).contains(&size)
        {
            return self.rollback(io, false);
        }

        let new_window = (self.window & !0xfff0) | (self.address >> 16);
        io.write32(self.bridge, 0x20, new_window);
        if io.read32(self.bridge, 0x20) != new_window {
            return self.rollback(io, true);
        }
        io.write32(self.audio, 0x10, self.address);
        if io.read32(self.audio, 0x10) != self.address
            || !command(io, self.audio, self.command | MEMORY_AND_MASTER)
            || io.read32(self.audio, 0x10) != self.address
            || io.read32(self.bridge, 0x20) != new_window
        {
            return self.rollback(io, true);
        }
        Outcome::Assigned
    }

    fn rollback(&self, io: &mut impl Config, changed_window: bool) -> Outcome {
        if !command(io, self.audio, self.command & !MEMORY_AND_MASTER) {
            return Outcome::RollbackFailed;
        }
        io.write32(self.audio, 0x10, self.bar);
        if changed_window {
            io.write32(self.bridge, 0x20, self.window);
        }
        // Never restore an enabled Command over unverified resources.
        if io.read32(self.audio, 0x10) == self.bar
            && io.read32(self.bridge, 0x20) == self.window
            && command(io, self.audio, self.command)
        {
            Outcome::RolledBack
        } else {
            Outcome::RollbackFailed
        }
    }
}
