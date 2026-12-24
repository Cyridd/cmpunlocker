// SPDX-License-Identifier: MIT
use cmp40_efi_core::{
    pci::Bdf,
    rebar::{self, Bridge, Io, Outcome, Placement, Range, RootResources, BAR1_BYTES},
};

const OLD: Range = Range {
    min: 0x39ff_f800_0000,
    max: 0x39ff_fdff_ffff,
};
const HIGH: Range = Range {
    min: 0x39c0_0000_0000,
    max: 0x39ff_ffff_ffff,
};

fn descriptor(kind: u8, range: Range) -> [u8; 46] {
    let mut data = [0; 46];
    data[..4].copy_from_slice(&[0x8a, 43, 0, kind]);
    data[14..22].copy_from_slice(&range.min.to_le_bytes());
    data[22..30].copy_from_slice(&range.max.to_le_bytes());
    data[38..46].copy_from_slice(&(range.max - range.min + 1).to_le_bytes());
    data
}

fn root(first: u64, memory: Range) -> RootResources {
    let mut root = RootResources::default();
    root.observe(&descriptor(0, memory));
    root.observe(&descriptor(
        2,
        Range {
            min: first,
            max: first + 127,
        },
    ));
    root
}

#[test]
fn cf8_matches_the_bus_and_original_window_not_the_handle_order() {
    let route = |roots: Vec<RootResources>| rebar::placement_for_roots(&roots, 0x80, 0x81, OLD);
    let other = Range {
        min: HIGH.min - (1 << 38),
        max: HIGH.min - 1,
    };
    assert_eq!(
        route(vec![root(0, HIGH), root(128, HIGH)]),
        Placement::Unavailable
    );
    assert_eq!(
        route(vec![
            root(
                0,
                Range {
                    max: HIGH.min,
                    ..other
                }
            ),
            root(128, HIGH)
        ]),
        Placement::Unavailable
    );
    assert_eq!(
        route(vec![root(0, other), root(128, HIGH)]),
        Placement::Bounded(HIGH)
    );
    assert_eq!(
        route(vec![root(128, HIGH), root(0, other)]),
        Placement::Bounded(HIGH)
    );
    assert_eq!(route(vec![root(0, HIGH)]), Placement::Unavailable);
    assert_eq!(route(vec![]), Placement::Unavailable);
    assert_eq!(
        route(vec![root(128, HIGH), root(128, HIGH)]),
        Placement::Unavailable
    );
    assert_eq!(
        route(vec![root(
            128,
            Range {
                min: 1 << 32,
                max: HIGH.min - 1
            }
        )]),
        Placement::Unavailable
    );
    let mut translated = RootResources::default();
    let mut memory = descriptor(0, HIGH);
    memory[30] = 1;
    translated.observe(&memory);
    translated.observe(&descriptor(2, Range { min: 128, max: 255 }));
    assert_eq!(route(vec![translated]), Placement::Unavailable);
    assert_eq!(
        rebar::placement_for_roots(&[root(0, OLD)], 0, 2, OLD),
        Placement::Legacy
    );
}

struct Model {
    placement: Placement,
    writes: usize,
    checks: Vec<u64>,
    bars: [u32; 4],
    window: [u32; 3],
    cfg: u32,
    reject_window: bool,
    probes: Vec<u64>,
}

impl Model {
    fn new(placement: Placement) -> Self {
        Self {
            placement,
            writes: 0,
            checks: vec![],
            bars: [0xf800000c, 0x39ff, 0xfc00000c, 0x39ff],
            window: [0xfdf1f801, 0x39ff, 0x39ff],
            cfg: 0,
            reject_window: false,
            probes: vec![],
        }
    }
}

impl Io for Model {
    fn gpu_read(&mut self, offset: u8) -> u32 {
        if offset == 4 {
            return 6;
        }
        let i = usize::from(offset - 0x14) / 4;
        match self.bars[i] {
            u32::MAX => [12, 0xfffffffe, 0xfe00000c, u32::MAX][i],
            value => value,
        }
    }
    fn gpu_write(&mut self, offset: u8, value: u32) {
        self.writes += 1;
        if offset != 4 {
            self.bars[usize::from(offset - 0x14) / 4] = value;
        }
    }
    fn root_count(&self) -> usize {
        1
    }
    fn bridge_read(&mut self, bridge: Bridge, offset: u8) -> u32 {
        if bridge.bdf.bus != 128 || bridge.bdf.device != 3 {
            return u32::MAX;
        }
        match offset {
            0 => 0x6f088086,
            0xc => 0x10000,
            0x18 => 0x818180,
            0x24 | 0x28 | 0x2c => self.window[usize::from(offset - 0x24) / 4],
            _ => 0,
        }
    }
    fn bridge_write(&mut self, _: Bridge, offset: u8, value: u32) {
        self.writes += 1;
        if offset != 4 && !self.reject_window {
            self.window[usize::from(offset - 0x24) / 4] = value;
        }
    }
    fn mmio_read(&mut self, offset: u32) -> u32 {
        if offset == rebar::CFG {
            self.cfg
        } else {
            0
        }
    }
    fn mmio_write(&mut self, offset: u32, value: u32) {
        self.writes += 1;
        if offset == rebar::CFG {
            self.cfg = value;
        }
    }
    fn memory_top(&mut self) -> u64 {
        panic!("must not use the global 130 GiB memory top")
    }
    fn memory_conflict(&mut self, base: u64, _: u64) -> bool {
        self.checks.push(base);
        self.checks.len() == 1
    }
    fn vram_read(&mut self, address: u64) -> u32 {
        assert!((HIGH.min..=HIGH.max).contains(&address));
        self.probes.push(address);
        0
    }
    fn placement(&mut self, bridge: Bridge, old: Range) -> Placement {
        assert_eq!(bridge.bdf.bus, 128);
        assert_eq!(old, OLD);
        self.placement
    }
}

#[test]
fn no_route_or_only_a_small_footprint_refuses_before_writes() {
    for placement in [Placement::Unavailable, Placement::Bounded(OLD)] {
        let mut model = Model::new(placement);
        assert_eq!(rebar::relocate(&mut model, 129).outcome, Outcome::NoWindow);
        assert_eq!(model.writes, 0);
    }
}

#[test]
fn conflict_search_keeps_both_bars_in_the_same_aperture() {
    let bridge = Bridge {
        root: 0,
        bdf: Bdf {
            bus: 128,
            device: 3,
            function: 0,
        },
    };
    let span = BAR1_BYTES + (32 << 20);
    for short in [false, true] {
        let range = Range {
            min: HIGH.min,
            max: HIGH.min + BAR1_BYTES + span - 1 - u64::from(short),
        };
        let placement = Placement::Bounded(range);
        let mut model = Model::new(placement);
        let result = rebar::choose_window(&mut model, 129, bridge, placement, span, BAR1_BYTES);
        assert_eq!(result, (!short).then_some((HIGH.min + BAR1_BYTES, 1)));
        assert_eq!(model.checks.len(), if short { 1 } else { 2 });
        assert_eq!(model.checks[0], HIGH.min);
    }
}

#[test]
fn bounded_relocation_verifies_decode_before_probing_and_restores_on_refusal() {
    let placement = rebar::placement_for_roots(&[root(128, HIGH)], 128, 129, OLD);
    let mut model = Model::new(placement);
    let report = rebar::relocate(&mut model, 129);
    assert_eq!(report.outcome, Outcome::Active);
    assert_eq!(report.base, HIGH.min + BAR1_BYTES);
    assert_eq!(report.limit, report.base + BAR1_BYTES + (32 << 20) - 1);
    assert_eq!(model.probes, [report.base, report.base + BAR1_BYTES / 2]);

    let mut model = Model::new(placement);
    let saved = (model.bars, model.window, model.cfg);
    model.reject_window = true;
    assert_eq!(
        rebar::relocate(&mut model, 129).outcome,
        Outcome::ApertureRejected
    );
    assert!(model.probes.is_empty());
    assert_eq!((model.bars, model.window, model.cfg), saved);
}
