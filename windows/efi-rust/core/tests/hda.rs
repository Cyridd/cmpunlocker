// SPDX-License-Identifier: MIT
use cmp40_efi_core::{
    hda::{plan, plan_in_bus_range, Outcome, PlanError},
    pci::{Bdf, Config, CMP40_ID},
    rebar::Range,
};
use std::collections::BTreeMap;

const GPU: Bdf = Bdf {
    bus: 1,
    device: 0,
    function: 0,
};
const AUDIO: Bdf = Bdf { function: 1, ..GPU };
const PORT: Bdf = Bdf {
    bus: 0,
    device: 1,
    function: 0,
};
const PEER_PORT: Bdf = Bdf {
    bus: 0,
    device: 3,
    function: 0,
};
const PEER: Bdf = Bdf {
    bus: 255,
    device: 31,
    function: 0,
};
const ID: u32 = 0x10f9_10de;
const SLOT: u32 = 0xddf0_0000;
const WINDOW: u32 = 0xdef0_de00;
const EXTENDED: u32 = 0xdef0_ddf0;
const STATUS: u32 = 0xa500_0000;

type Write = (Bdf, u8, u32);

struct Model {
    config: BTreeMap<(u8, u8, u8), [u32; 16]>,
    writes: Vec<Write>,
    reject: Vec<Write>,
    mask: u32,
    bad_read: Option<Write>,
}

impl Model {
    fn new() -> Self {
        let mut io = Self {
            config: BTreeMap::new(),
            writes: Vec::new(),
            reject: Vec::new(),
            mask: 0xffff_c000,
            bad_read: None,
        };
        io.set(GPU, 0, CMP40_ID);
        io.set(GPU, 0x0c, 0x0080_0000);
        io.set(GPU, 0x10, 0xde00_0000);
        io.set(AUDIO, 0, ID);
        io.set(AUDIO, 4, STATUS | 0x400);
        io.set(AUDIO, 8, 0x0403_00a1);
        io.set(PORT, 0, 0x1234_8086);
        io.set(PORT, 4, 6);
        io.set(PORT, 0x0c, 0x0001_0000);
        io.set(PORT, 0x18, 0x0001_0100);
        io.set(PORT, 0x20, WINDOW);
        io.set(PEER_PORT, 0, 0x1234_8086);
        io.set(PEER_PORT, 4, 6);
        io.set(PEER_PORT, 0x0c, 0x0001_0000);
        io.set(PEER_PORT, 0x18, 0x00ff_ff00);
        io.set(PEER_PORT, 0x20, 0x0000_fff0);
        io.set(PEER_PORT, 0x24, 0x0001_fff1);
        io.set(PEER, 0, 0x4321_8086);
        io
    }

    fn set(&mut self, bdf: Bdf, offset: u8, value: u32) {
        self.config
            .entry((bdf.bus, bdf.device, bdf.function))
            .or_default()[usize::from(offset / 4)] = value;
    }

    fn run(&mut self) -> Outcome {
        match plan(self, GPU, ID) {
            Ok(plan) => plan.assign(self),
            Err(error) => error.outcome(),
        }
    }
}

impl Config for Model {
    fn read32(&mut self, bdf: Bdf, offset: u8) -> u32 {
        let value = self
            .config
            .get(&(bdf.bus, bdf.device, bdf.function))
            .map_or(u32::MAX, |regs| regs[usize::from(offset / 4)]);
        if self.bad_read == Some((bdf, offset, value)) {
            self.bad_read = None;
            return u32::MAX;
        }
        value
    }

    fn write32(&mut self, bdf: Bdf, offset: u8, value: u32) {
        let write = (bdf, offset, value);
        self.writes.push(write);
        if self.reject.contains(&write) {
            return;
        }
        match (bdf, offset) {
            (AUDIO, 4) => {
                assert_eq!(value >> 16, 0, "must preserve W1C status");
                self.set(AUDIO, 4, STATUS | value);
            }
            (AUDIO, 0x10) => {
                assert_eq!(self.read32(AUDIO, 4) & 6, 0, "live BAR write");
                self.set(AUDIO, 0x10, value & self.mask);
            }
            (PORT, 0x20) => self.set(PORT, offset, value),
            _ => panic!("unexpected write {write:?}"),
        }
    }
}

#[test]
fn plans_only_the_adjacent_mib_and_enables_decode_last() {
    let mut io = Model::new();
    let p = plan(&mut io, GPU, ID).unwrap();
    assert_eq!(
        p.slot(),
        Range {
            min: 0xddf0_0000,
            max: 0xddff_ffff
        }
    );
    assert!(io.writes.is_empty());
    assert_eq!(p.assign(&mut io), Outcome::Assigned);
    assert_eq!(
        io.writes,
        [
            (AUDIO, 4, 0x400),
            (AUDIO, 0x10, u32::MAX),
            (AUDIO, 0x10, 0),
            (PORT, 0x20, EXTENDED),
            (AUDIO, 0x10, SLOT),
            (AUDIO, 4, 0x406),
        ]
    );
    assert_eq!(io.read32(AUDIO, 4), STATUS | 0x406);
}

#[test]
fn finds_the_parent_above_bus_fifteen() {
    let mut io = Model::new();
    for ((bus, dev, func), regs) in std::mem::take(&mut io.config) {
        let new_bus = match bus {
            0 => 32,
            1 => 33,
            _ => bus,
        };
        io.config.insert((new_bus, dev, func), regs);
    }
    io.set(Bdf { bus: 32, ..PORT }, 0x18, 0x0021_2120);
    io.set(
        Bdf {
            bus: 32,
            ..PEER_PORT
        },
        0x18,
        0x00ff_ff20,
    );
    let p = plan_in_bus_range(&mut io, Bdf { bus: 33, ..GPU }, ID, 32, u8::MAX).unwrap();
    assert_eq!(p.slot().min, u64::from(SLOT));
    assert!(io.writes.is_empty());
}

#[test]
fn rejects_stale_plan_after_firmware_calls() {
    let mut io = Model::new();
    let p = plan(&mut io, GPU, ID).unwrap();
    io.set(AUDIO, 0x10, 0xde00_4000);
    assert_eq!(p.assign(&mut io), Outcome::Skipped);
    assert!(io.writes.is_empty());
}

#[test]
fn refuses_overlapping_peer_bars_on_the_last_bus_without_any_writes() {
    for (offset, low, high) in [
        (0x10, 0xdc00_0000, 0),     // 32 MiB BAR beginning below the slot
        (0x10, 0xdc00_000c, 0),     // 64-bit prefetchable BAR below 4 GiB
        (0x24, SLOT + 0xf_0000, 0), // beyond HDA's own 16 KiB
        (0x30, SLOT | 1, 0),        // expansion ROM
    ] {
        let mut io = Model::new();
        io.set(PEER, offset, low);
        if low & 4 != 0 {
            io.set(PEER, offset + 4, high);
        }
        assert_eq!(io.run(), Outcome::NoRoom);
        assert!(io.writes.is_empty());
    }
}

#[test]
fn distinguishes_high_and_io_bars_from_low_mmio() {
    let mut io = Model::new();
    io.set(PEER, 0x10, SLOT | 4);
    io.set(PEER, 0x14, 1);
    io.set(PEER, 0x18, SLOT | 1);
    io.set(PEER, 0x1c, SLOT - 0x1000); // ends exactly before the slot
    io.set(PEER, 0x20, SLOT + 0x10_0000);
    assert_eq!(io.run(), Outcome::Assigned);
}

#[test]
fn checks_bridge_bars_and_both_windows_including_other_functions() {
    for (offset, value) in [
        (0x14, SLOT),
        (0x20, 0xddf0_dd00),
        (0x24, 0xddf0_ddf0),
        (0x24, 0xddf1_dd01),
        (0x38, SLOT),
    ] {
        let mut io = Model::new();
        io.set(PEER, 0x0c, 0x0080_0000);
        let other = Bdf {
            function: 7,
            ..PEER
        };
        io.set(other, 0, 0x1234_8086);
        io.set(other, 0x0c, 0x0001_0000);
        io.set(other, offset, value);
        assert_eq!(io.run(), Outcome::NoRoom);
        assert!(io.writes.is_empty());
    }
    let mut io = Model::new();
    io.set(PORT, 0x24, 0xddf1_dd01);
    io.set(PORT, 0x28, 1);
    io.set(PORT, 0x2c, 1);
    assert_eq!(io.run(), Outcome::Assigned);
}

#[test]
fn skips_ambiguous_topology_invalid_resources_and_existing_assignments() {
    for (bdf, offset, value) in [
        (PORT, 0x18, 0),
        (PORT, 0x20, 0xdef0_4000),
        (PORT, 0x20, u32::MAX),
        (PORT, 4, 0),
        (PEER, 0x24, 4), // truncated 64-bit BAR
        (PEER, 0x10, u32::MAX),
        (AUDIO, 0, 0x1234_10de),
        (AUDIO, 0x10, 0xe000_0000),
        (AUDIO, 0x10, 4),
        (AUDIO, 0x14, 0xde10_0000),
    ] {
        let mut io = Model::new();
        io.set(bdf, offset, value);
        assert_ne!(io.run(), Outcome::Assigned);
        assert!(io.writes.is_empty());
    }
    let mut io = Model::new();
    let second = Bdf { device: 2, ..PORT };
    io.set(second, 0, 0x1234_8086);
    io.set(second, 0x0c, 0x0001_0000);
    io.set(second, 0x18, 0x0001_0100);
    assert_eq!(io.run(), Outcome::Skipped);
    assert!(io.writes.is_empty());
}

#[test]
fn rejected_bar_never_enables_memory_or_bus_master() {
    let mut io = Model::new();
    io.reject.push((AUDIO, 0x10, SLOT));
    let original = io.config.clone();
    assert_eq!(io.run(), Outcome::RolledBack);
    assert_eq!(io.config, original);
    assert!(!io.writes.contains(&(AUDIO, 4, 0x406)));
}

#[test]
fn rolls_back_rejected_writes_and_unreadable_registers() {
    for write in [
        (PORT, 0x20, EXTENDED),
        (AUDIO, 0x10, SLOT),
        (AUDIO, 4, 0x406),
    ] {
        for bad_read in [false, true] {
            let mut io = Model::new();
            if bad_read {
                let (bdf, offset, value) = write;
                io.bad_read = Some((
                    bdf,
                    offset,
                    if offset == 4 { STATUS | value } else { value },
                ));
            } else {
                io.reject.push(write);
            }
            let original = io.config.clone();
            assert_eq!(io.run(), Outcome::RolledBack);
            assert_eq!(io.config, original);
        }
    }
}

#[test]
fn invalid_sizing_or_rejected_quiesce_preserves_original_state() {
    for mask in [0, 0xffe0_0000, 0xffff_5000, u32::MAX] {
        let mut io = Model::new();
        io.set(AUDIO, 4, STATUS | 0x406);
        io.mask = mask;
        let original = io.config.clone();
        assert_eq!(io.run(), Outcome::RolledBack);
        assert_eq!(io.config, original);
        assert!(io.writes.iter().all(|w| w.0 == AUDIO));
    }
    let mut io = Model::new();
    io.set(AUDIO, 4, STATUS | 0x406);
    io.reject.push((AUDIO, 4, 0x400));
    let original = io.config.clone();
    assert_eq!(io.run(), Outcome::RolledBack);
    assert_eq!(io.config, original);
    assert!(io.writes.iter().all(|w| w.1 == 4));
}

#[test]
fn reports_failed_restoration_and_leaves_decode_off() {
    let mut io = Model::new();
    io.reject
        .extend([(AUDIO, 0x10, SLOT), (PORT, 0x20, WINDOW)]);
    assert_eq!(io.run(), Outcome::RollbackFailed);
    assert_eq!(io.read32(AUDIO, 4) & 6, 0);
    assert_eq!(io.read32(AUDIO, 0x10), 0);
    assert_eq!(io.read32(PORT, 0x20), EXTENDED);
}

#[test]
fn accepts_disabled_64bit_prefetch_window_with_all_ones_upper_base() {
    let mut io = Model::new();
    let other_bridge = Bdf {
        bus: 0,
        device: 2,
        function: 1,
    };
    io.set(
        Bdf {
            function: 0,
            ..other_bridge
        },
        0,
        0x1632_1022,
    );
    io.set(
        Bdf {
            function: 0,
            ..other_bridge
        },
        0x0c,
        0x0080_0000,
    );
    io.set(other_bridge, 0, 0x1634_1022);
    io.set(other_bridge, 4, 0x0010_0407);
    io.set(other_bridge, 0x0c, 0x0081_0010);
    io.set(other_bridge, 0x18, 0x002a_1600);
    io.set(other_bridge, 0x20, 0xfc60_fc40);
    io.set(other_bridge, 0x24, 0x0001_fff1);
    io.set(other_bridge, 0x28, u32::MAX);
    io.set(other_bridge, 0x2c, 0);
    assert_eq!(io.run(), Outcome::Assigned);
}

#[test]
fn reports_exact_preflight_error_details() {
    let mut io = Model::new();
    io.set(PORT, 0x24, 0x0001_0002);
    assert_eq!(
        plan(&mut io, GPU, ID).unwrap_err(),
        PlanError::UnsupportedPrefetch {
            bdf: PORT,
            value: 0x0001_0002,
        }
    );

    let mut io = Model::new();
    io.set(AUDIO, 0x18, 0x1234_0000);
    assert_eq!(
        plan(&mut io, GPU, ID).unwrap_err(),
        PlanError::AudioAssigned {
            bdf: AUDIO,
            command: 0x400,
            offset: 0x18,
            value: 0x1234_0000,
        }
    );

    let mut io = Model::new();
    io.set(PEER, 0x10, SLOT);
    assert_eq!(
        plan(&mut io, GPU, ID).unwrap_err(),
        PlanError::SlotConflict {
            bdf: PEER,
            offset: 0x10,
            base: u64::from(SLOT),
            end: u64::from(SLOT) + (u64::from(SLOT) & u64::from(SLOT).wrapping_neg()) - 1,
        }
    );
}

#[test]
fn ignores_unforwarded_buses_beyond_ecam() {
    let mut io = Model::new();
    // Simulate a 128 MiB ECAM overflow at bus 0xb0 aliasing GPU BAR0 MMIO
    // (0x1660_00A1 at +0x00, 0xBADF_1301 at +0x0c).
    let aliased = Bdf {
        bus: 0xb0,
        device: 0,
        function: 0,
    };
    io.set(aliased, 0, 0x1660_00a1);
    io.set(aliased, 0x0c, 0xbadf_1301);
    assert_eq!(io.run(), Outcome::Assigned);
}
