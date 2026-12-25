// SPDX-License-Identifier: MIT
//! Issue #25. The X870E trace shows the root port and leaf windows. The
//! three intermediate windows and the free DXE range are model inputs.
use cmp40_efi_core::{
    pci::Bdf,
    rebar::{
        self, Bridge, Io, Outcome, Placement, Range, RootResources, BAR1_BYTES, CAP, CFG, CONTROL,
        CYA,
    },
};

const X870E: Range = Range {
    min: 0xb800000000,
    max: 0xfc29ffffff,
};
const B650: Range = Range {
    min: 0xfce0000000,
    max: 0xfcf61fffff,
};
const WINDOW: [u32; 3] = [0x29f12401, 0xfc, 0xfc];
const SPAN: u64 = BAR1_BYTES + (32 << 20);

fn root(range: Range) -> RootResources {
    let mut root = RootResources::default();
    for (kind, min, max) in [(0, range.min, range.max), (2, 0, 255)] {
        let mut descriptor = [0; 46];
        descriptor[..4].copy_from_slice(&[0x8a, 43, 0, kind]);
        descriptor[14..22].copy_from_slice(&min.to_le_bytes());
        descriptor[22..30].copy_from_slice(&max.to_le_bytes());
        descriptor[38..46].copy_from_slice(&(max - min + 1).to_le_bytes());
        root.observe(&descriptor);
    }
    root
}

#[derive(Clone, Debug, PartialEq)]
struct Port {
    bdf: Bdf,
    buses: u32,
    window: [u32; 3],
}
fn port(bus: u8, device: u8, buses: u32, window: [u32; 3]) -> Port {
    Port {
        bdf: Bdf {
            bus,
            device,
            function: 0,
        },
        buses,
        window,
    }
}

#[derive(Clone, Debug, PartialEq)]
struct State {
    ports: Vec<Port>,
    command: u32,
    bars: [u32; 4],
    xve: [u32; 4],
}

#[derive(Default)]
struct Model {
    state: State,
    conflict: bool,
    peer_bar: bool,
    deny: bool,
    claim: Option<Range>,
    writes: usize,
    wrong_size: bool,
    stuck: Option<(u8, u8, u32)>,
    fail_restore: bool,
}
impl Default for State {
    fn default() -> Self {
        Self {
            // Function numbers are normalized to zero in this fixture.
            ports: vec![
                port(0, 1, 0x010100, [0x01f10001, 0xf8, 0xfc]),
                port(0, 2, 0x150300, WINDOW),
                port(0, 3, 0x791600, [0xfff10001, 0xb8, 0xf7]),
                port(3, 0, 0x150403, WINDOW),
                port(4, 8, 0x130a04, WINDOW),
                port(10, 0, 0x130b0a, WINDOW),
                port(11, 8, 0x11110b, WINDOW),
            ],
            command: 6,
            bars: [0x2400000c, 0xfc, 0x2800000c, 0xfc],
            xve: [6, 0x80000000, 0x400, 0x601],
        }
    }
}
impl Io for Model {
    fn gpu_read(&mut self, r: u8) -> u32 {
        if r == 4 {
            return self.state.command | 0x100000;
        }
        let i = usize::from(r - 0x14) / 4;
        match self.state.bars[i] {
            u32::MAX if self.wrong_size && i == 2 => 0xff00000c,
            u32::MAX => [12, 0xfffffffe, 0xfe00000c, u32::MAX][i],
            v => v,
        }
    }
    fn gpu_write(&mut self, r: u8, value: u32) {
        assert!(self.claim.is_some());
        self.writes += 1;
        if r == 4 {
            assert_eq!(value >> 16, 0);
            self.state.command = value;
        } else {
            assert_eq!(self.state.command & 6, 0);
            if self.fail_restore && value == 0x2400000c {
                return;
            }
            self.state.bars[usize::from(r - 0x14) / 4] = value;
        }
    }
    fn root_count(&self) -> usize {
        1
    }
    fn bridge_read(&mut self, b: Bridge, r: u8) -> u32 {
        if b.bdf.bus == 17 && b.bdf.device == 0 && b.bdf.function == 1 && self.peer_bar {
            return match r {
                0 => 1,
                0x10 => 12,
                0x14 => 0xfc,
                _ => 0,
            };
        }
        let Some(port) = self.state.ports.iter().find(|p| p.bdf == b.bdf) else {
            return u32::MAX;
        };
        match r {
            0 if b.bdf.bus == 0 => 0x14db1022,
            0 => 0x43f51022,
            4 => 0x100007,
            0xc => 0x10000,
            0x18 => port.buses,
            _ => port.window[usize::from(r - 0x24) / 4],
        }
    }
    fn bridge_write(&mut self, b: Bridge, r: u8, value: u32) {
        assert!(self.claim.is_some());
        assert!(matches!(r, 0x24 | 0x28 | 0x2c));
        self.writes += 1;
        if self.stuck == Some((b.bdf.bus, r, value)) {
            return;
        }
        let port = self
            .state
            .ports
            .iter_mut()
            .find(|p| p.bdf == b.bdf)
            .unwrap();
        port.window[usize::from(r - 0x24) / 4] = value;
    }
    fn mmio_read(&mut self, r: u32) -> u32 {
        assert_ne!(self.state.command & 2, 0);
        self.state.xve[[CYA, CFG, CAP, CONTROL]
            .iter()
            .position(|&v| v == r)
            .unwrap()]
    }
    fn mmio_write(&mut self, r: u32, value: u32) {
        assert!(self.claim.is_some());
        assert_eq!(self.state.command & 6, 2);
        self.writes += 1;
        if r == CFG {
            self.state.xve[2] = if value & 7 == 7 { 0x3fc00 } else { 0x400 };
        }
        self.state.xve[[CYA, CFG, CAP, CONTROL]
            .iter()
            .position(|&v| v == r)
            .unwrap()] = value;
    }
    fn memory_top(&mut self) -> u64 {
        panic!("unbounded search")
    }
    fn memory_conflict(&mut self, _: u64, bytes: u64) -> bool {
        assert_eq!(bytes, SPAN);
        self.conflict
    }
    fn vram_read(&mut self, _: u64) -> u32 {
        panic!("unsafe VRAM probe")
    }
    fn placement(&mut self, port: Bridge, old: Range) -> Placement {
        let direct = port.bdf.bus == 0;
        let target = Bdf {
            bus: if direct { 1 } else { 17 },
            device: 0,
            function: 0,
        };
        rebar::amd_placement(
            Some(&root(if direct { B650 } else { X870E })),
            self.bridge_read(port, 0),
            port.bdf.bus,
            target,
            old,
        )
        .unwrap()
    }
    fn reserve_mmio(&mut self, range: Range) -> bool {
        assert_eq!(self.writes, 0);
        if self.deny {
            return false;
        }
        self.claim = Some(range);
        true
    }
}

#[test]
fn x870e_full_footprint_moves_only_the_five_private_windows() {
    let mut model = Model::default();
    let leaf = Bridge {
        root: 0,
        bdf: model.state.ports[6].bdf,
    };
    // Even an exhaustive bounded search cannot fit both BARs in the trace.
    for i in 0..34 {
        assert!(rebar::window_conflicts(
            &mut model,
            17,
            leaf,
            X870E.min + i * BAR1_BYTES,
            SPAN
        ));
    }
    let before = model.state.clone();
    let report = rebar::relocate(&mut model, 17);
    assert_eq!(report.outcome, Outcome::Configured);
    assert_eq!(
        model.claim,
        Some(Range {
            min: 0xb400000000,
            max: 0xb601ffffff
        })
    );
    assert_eq!(model.state.bars, [12, 0xb4, 12, 0xb6]);
    for (old, new) in before.ports.iter().zip(&model.state.ports) {
        if old.window == WINDOW {
            assert_eq!(new.window, [0x01f10001, 0xb4, 0xb6]);
        } else {
            assert_eq!(old, new);
        }
    }
    assert_eq!(model.state.command, before.command);
}

#[test]
fn b650_direct_port_uses_the_highest_aligned_pair_below_its_own_footprint() {
    let mut model = Model::default();
    model.state.ports = vec![port(0, 1, 0x10100, [0xf5f1f001, 0xfc, 0xfc])];
    model.state.bars = [0xf000000c, 0xfc, 0xf400000c, 0xfc];
    let report = rebar::relocate(&mut model, 1);
    assert_eq!(report.outcome, Outcome::Configured);
    assert_eq!((report.base, report.limit), (0xfa00000000, 0xfc01ffffff));
    assert_eq!(model.state.ports[0].window, [0x01f10001, 0xfa, 0xfc]);
}

#[test]
fn no_writes_on_unproven_route_conflict_or_failed_reservation() {
    for fault in 0..7 {
        let mut model = Model::default();
        match fault {
            0 => model.state.ports[4].window[0] = 0x29f12001,
            1 => model.state.ports[0].window[1] = 0xb4,
            2 => model.state.ports[3].buses = 0x150503,
            3 => model.state.ports[4].buses = 0x160a04,
            4 => model.peer_bar = true,
            5 => model.conflict = true,
            _ => model.deny = true,
        }
        let expected = match fault {
            5 => Outcome::NoWindow,
            6 => Outcome::ReservationRejected,
            _ => Outcome::RouteRejected,
        };
        assert_eq!(
            rebar::relocate(&mut model, 17).outcome,
            expected,
            "fault {fault}"
        );
        assert_eq!(model.writes, 0);
        assert!(model.claim.is_none());
    }
}

#[test]
fn failed_sizing_or_partial_bridge_update_restores_every_port_and_bar() {
    for fault in [None, Some((4, 0x28, 0xb4)), Some((3, 0x2c, 0))] {
        let mut model = Model {
            wrong_size: fault.is_none(),
            stuck: fault,
            ..Model::default()
        };
        let old = model.state.clone();
        let expected = match fault {
            None => Outcome::Bar3SizeRejected,
            Some((_, 0x28, _)) => Outcome::ApertureRejected,
            _ => Outcome::RouteRejected,
        };
        assert_eq!(rebar::relocate(&mut model, 17).outcome, expected);
        assert_eq!(model.state, old);
    }
}

#[test]
fn unverified_rollback_blocks_handoff() {
    let mut model = Model {
        wrong_size: true,
        fail_restore: true,
        ..Model::default()
    };
    assert_eq!(
        rebar::relocate(&mut model, 17).outcome,
        Outcome::RollbackFailed
    );
}

#[test]
fn gcd_requires_one_complete_mmio_range_and_exact_ownership() {
    use rebar::GcdDescriptor;
    let pair = Range {
        min: 0xb400000000,
        max: 0xb601ffffff,
    };
    let free = GcdDescriptor {
        base: pair.min,
        length: SPAN,
        kind: 3,
        ..Default::default()
    };
    assert!(free.covers(pair, 0));
    assert!(!free.covers(pair, 17));
    assert!(GcdDescriptor { image: 17, ..free }.covers(pair, 17));
    for invalid in [
        GcdDescriptor { kind: 2, ..free },
        GcdDescriptor { device: 1, ..free },
        GcdDescriptor { image: 1, ..free },
        GcdDescriptor {
            base: pair.min + 1,
            ..free
        },
        GcdDescriptor {
            length: SPAN - 1,
            ..free
        },
        GcdDescriptor {
            length: u64::MAX,
            ..free
        },
    ] {
        assert!(!invalid.covers(pair, 0));
        assert!(!invalid.covers(pair, 17));
    }
}

#[test]
fn no_legacy_retry_for_missing_or_ambiguous_amd_resources() {
    let gpu = Bdf {
        bus: 1,
        device: 0,
        function: 0,
    };
    let mut ambiguous = root(B650);
    let mut extra = [0u8; 46];
    extra[..3].copy_from_slice(&[0x8a, 43, 0]);
    extra[22..30].copy_from_slice(&X870E.max.to_le_bytes());
    extra[38..46].copy_from_slice(&(X870E.max + 1).to_le_bytes());
    ambiguous.observe(&extra);
    for resources in [None, Some(&ambiguous), Some(&RootResources::default())] {
        assert_eq!(
            rebar::amd_placement(resources, 0x14db1022, 0, gpu, B650),
            Some(Placement::Unavailable)
        );
    }
    assert_eq!(rebar::amd_placement(None, 0x12348086, 0, gpu, B650), None);
}
