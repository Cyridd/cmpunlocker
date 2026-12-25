// SPDX-License-Identifier: MIT
use cmp40_efi_core::pci::{self, BarError, Bdf, Config, Encoding, CMP40_ID};
use std::collections::BTreeMap;

#[derive(Default)]
struct Model {
    registers: BTreeMap<(u8, u8, u8, u8), u32>,
    reads: Vec<(Bdf, u8)>,
    writes: Vec<(Bdf, u8, u32)>,
    reject_command: bool,
    unreadable_command_after_write: bool,
}
fn key(bdf: Bdf, offset: u8) -> (u8, u8, u8, u8) {
    (bdf.bus, bdf.device, bdf.function, offset)
}
impl Config for Model {
    fn read32(&mut self, bdf: Bdf, offset: u8) -> u32 {
        self.reads.push((bdf, offset));
        if offset == 4 && self.unreadable_command_after_write && !self.writes.is_empty() {
            return u32::MAX;
        }
        *self.registers.get(&key(bdf, offset)).unwrap_or(&u32::MAX)
    }
    fn write32(&mut self, bdf: Bdf, offset: u8, value: u32) {
        self.writes.push((bdf, offset, value));
        if !self.reject_command {
            self.registers.insert(key(bdf, offset), value);
        }
    }
}
const TARGET: Bdf = Bdf {
    bus: 2,
    device: 0,
    function: 0,
};
fn bar(low: u32, high: u32) -> Model {
    Model {
        registers: BTreeMap::from([
            (key(TARGET, 4), 0x00100000),
            (key(TARGET, 0x10), low),
            (key(TARGET, 0x14), high),
        ]),
        ..Model::default()
    }
}

#[test]
fn address_encodings_and_fast_probe_order() {
    let bdf = Bdf {
        bus: 0x10,
        device: 0x12,
        function: 3,
    };
    assert_eq!(Encoding::Standard.address(bdf, 0x14), 0x10120314);
    assert_eq!(Encoding::Compact.address(bdf, 0x14), 0x1093014);
    assert_eq!(Encoding::Cf8.address(bdf, 0x14), 0x80109314);
    let mut io = Model::default();
    io.registers
        .insert(key(Bdf { bus: 3, ..TARGET }, 0), CMP40_ID);
    assert_eq!(
        pci::find(&mut io, Encoding::Standard),
        Some(Bdf { bus: 3, ..TARGET })
    );
    assert_eq!(
        io.reads.iter().map(|(bdf, _)| bdf.bus).collect::<Vec<_>>(),
        [2, 1, 3]
    );
    assert!(io.writes.is_empty());
}
#[test]
fn bounded_and_cf8_scan_discover_multifunction_targets() {
    let secondary = Bdf {
        bus: 16,
        device: 7,
        function: 5,
    };
    let mut io = Model::default();
    io.registers.insert(
        key(
            Bdf {
                function: 0,
                ..secondary
            },
            0,
        ),
        0x12348086,
    );
    io.registers.insert(
        key(
            Bdf {
                function: 0,
                ..secondary
            },
            0x0c,
        ),
        0x00800000,
    );
    io.registers.insert(key(secondary, 0), CMP40_ID);
    assert_eq!(pci::find(&mut io, Encoding::Compact), Some(secondary));
    assert!(io.writes.is_empty());
    let mut io = Model::default();
    let high = Bdf {
        bus: 255,
        device: 31,
        function: 0,
    };
    io.registers.insert(key(high, 0), CMP40_ID);
    io.registers.insert(key(high, 0x0c), 0);
    assert_eq!(pci::find(&mut io, Encoding::Standard), None);
    assert_eq!(pci::find(&mut io, Encoding::Cf8), Some(high));
    assert!(io.writes.is_empty());
}
#[test]
fn unsupported_bars_refuse_before_writes() {
    for (low, high, error) in [
        (u32::MAX, 0, BarError::Unreadable),
        (0xc0000001, 0, BarError::IoBar),
        (0, 0, BarError::Zero),
        (0xc0000004, 1, BarError::Above4G),
        (0xffc00000, 0, BarError::InvalidWindow),
    ] {
        let mut io = bar(low, high);
        assert_eq!(pci::enable_bar(&mut io, TARGET), Err(error));
        assert!(io.writes.is_empty());
    }
}
#[test]
fn bar_command_requires_readable_successful_readback() {
    for low in [0xc0000000, 0xc0000004] {
        let mut io = bar(low, 0);
        assert_eq!(pci::enable_bar(&mut io, TARGET), Ok(0xc0000000));
        assert_eq!(io.writes, [(TARGET, 4, 0x00100006)]);
    }
    for unreadable in [false, true] {
        let mut io = bar(0xc0000000, 0);
        io.reject_command = !unreadable;
        io.unreadable_command_after_write = unreadable;
        assert_eq!(
            pci::enable_bar(&mut io, TARGET),
            Err(BarError::CommandRejected)
        );
        assert_eq!(io.writes.len(), 1);
    }
}

#[test]
fn find_all_discovers_multiple_targets_in_order() {
    let first = Bdf {
        bus: 1,
        device: 0,
        function: 0,
    };
    let second = Bdf {
        bus: 2,
        device: 0,
        function: 0,
    };
    let mut io = Model::default();
    io.registers.insert(key(first, 0), CMP40_ID);
    io.registers.insert(key(first, 0x0c), 0);
    io.registers.insert(key(second, 0), CMP40_ID);
    io.registers.insert(key(second, 0x0c), 0);
    let mut found = [Bdf {
        bus: 0,
        device: 0,
        function: 0,
    }; 8];
    let n = pci::find_all(&mut io, Encoding::Standard, &mut found);
    assert_eq!(n, 2);
    assert_eq!(&found[..n], &[first, second]);
    assert!(io.writes.is_empty());

    // Respects output buffer capacity.
    let mut small = [Bdf {
        bus: 0,
        device: 0,
        function: 0,
    }; 1];
    assert_eq!(pci::find_all(&mut io, Encoding::Standard, &mut small), 1);
    assert_eq!(small[0], first);
}

#[test]
fn upstream_bus_master_enables_only_bridges_on_target_path_without_clearing_status() {
    let root_port = Bdf {
        bus: 0,
        device: 1,
        function: 0,
    };
    let unrelated_bridge = Bdf {
        bus: 0,
        device: 2,
        function: 0,
    };
    let already_enabled = Bdf {
        bus: 1,
        device: 0,
        function: 0,
    };
    let mut io = Model::default();
    // Root port 00:01.0 -> secondary 1, subordinate 3; MSE=1, BME=0, Status=0x0010.
    io.registers.insert(key(root_port, 0), 0x460d8086);
    io.registers.insert(key(root_port, 0x0c), 0x00010000);
    io.registers.insert(key(root_port, 0x18), 0x00030100);
    io.registers.insert(key(root_port, 4), 0x00100002);
    // Unrelated bridge 00:02.0 -> secondary 4, subordinate 4; BME=0.
    io.registers.insert(key(unrelated_bridge, 0), 0x12348086);
    io.registers.insert(key(unrelated_bridge, 0x0c), 0x00010000);
    io.registers.insert(key(unrelated_bridge, 0x18), 0x00040400);
    io.registers.insert(key(unrelated_bridge, 4), 0x00000002);
    // Downstream switch 01:00.0 -> secondary 2, subordinate 2; already has BME=1.
    io.registers.insert(key(already_enabled, 0), 0x567810b5);
    io.registers.insert(key(already_enabled, 0x0c), 0x00010000);
    io.registers.insert(key(already_enabled, 0x18), 0x00020201);
    io.registers.insert(key(already_enabled, 4), 0x00100006);

    let report = pci::enable_upstream_bus_master(&mut io, 2);
    assert_eq!(report.bridges_found, 2);
    assert_eq!(report.bridges_enabled, 1);
    assert_eq!(report.bridges_failed, 0);
    // Upper 16-bit W1C status must be masked to 0 when writing Command.
    assert_eq!(io.writes, [(root_port, 4, 0x00000006)]);

    // Bus 0 targets have no upstream bridge.
    io.writes.clear();
    let bus0 = pci::enable_upstream_bus_master(&mut io, 0);
    assert_eq!(bus0.bridges_found, 0);
    assert!(io.writes.is_empty());
}

#[test]
fn initial_discovery_does_not_select_geforce_ids() {
    for id in [0x1f07_10de, 0x1f06_10de] {
        let mut io = Model::default();
        io.registers.insert(key(TARGET, 0), id);
        io.registers.insert(key(TARGET, 0x0c), 0);
        assert_eq!(pci::find(&mut io, Encoding::Standard), None);
        assert_eq!(
            pci::find_all(&mut io, Encoding::Standard, &mut [TARGET; 2]),
            0
        );
        assert!(io.writes.is_empty());
    }
}
