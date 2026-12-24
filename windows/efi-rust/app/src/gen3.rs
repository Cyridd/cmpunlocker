// SPDX-License-Identifier: MIT
//! Opt-in FULL-only volatile PCIe Gen3 x16 unlock adapter.
use crate::{
    hardware::{Mmio, Pci, RebarRoots},
    output::{Output, Trace},
};
use alloc::vec::Vec;
use cmp40_efi_core::{
    gen2::{Device, Io, ReadIo},
    gen3::{self, GateSnapshot, MmioIo, FUSE_SHADOW_COUNT, GATES},
    pci::{Bdf, Config},
};
use uefi::{boot, Status};

struct DirectMmio<'a>(&'a mut Mmio);

impl MmioIo for DirectMmio<'_> {
    fn read32(&mut self, offset: u32) -> u32 {
        self.0.read32(offset)
    }
    fn write32(&mut self, offset: u32, value: u32) {
        self.0.write32(offset, value);
    }
}

struct Backend<'a> {
    pci: &'a mut Pci,
    mmio: &'a mut Mmio,
    roots: Option<RebarRoots>,
    trace: Trace,
}

impl ReadIo for Backend<'_> {
    fn gpu_bdf(&self) -> Bdf {
        self.pci.bdf
    }
    fn config_read(&mut self, device: Device, offset: u8) -> u32 {
        let value = match device {
            Device::Gpu => self.pci.read32(self.pci.bdf, offset),
            Device::Bus(bdf) => self.pci.read32(bdf, offset),
            Device::Port(bridge) => self
                .roots
                .as_mut()
                .map_or(u32::MAX, |roots| roots.read(bridge, offset)),
        };
        if value != u32::MAX {
            self.trace.record(b'P', key(device, offset), value);
        }
        value
    }
    fn mmio_read(&mut self, offset: u32) -> u32 {
        let value = self.mmio.read32(offset);
        self.trace.record(b'R', offset, value);
        value
    }
}

impl Io for Backend<'_> {
    fn root_count(&self) -> usize {
        self.roots.as_ref().map_or(0, RebarRoots::count)
    }
    fn config_write16(&mut self, device: Device, offset: u8, value: u16) -> bool {
        let ok = match device {
            Device::Gpu => self.pci.write_control16(self.pci.bdf, offset, value),
            Device::Port(bridge) => self
                .roots
                .as_mut()
                .is_some_and(|roots| roots.write_control16(bridge, offset, value)),
            Device::Bus(_) => false,
        };
        self.trace
            .record(b'H', key(device, offset), u32::from(value));
        self.trace.record(b'E', key(device, offset), u32::from(ok));
        ok
    }
    fn mmio_write(&mut self, offset: u32, value: u32) {
        self.mmio.write32(offset, value);
        self.trace.record(b'W', offset, value);
    }
    fn delay_us(&mut self, us: u32) {
        boot::stall(core::time::Duration::from_micros(u64::from(us)));
        self.trace.record(b'S', 0, us);
    }
}

fn key(device: Device, offset: u8) -> u32 {
    match device {
        Device::Gpu => 0xf000_0000 | u32::from(offset),
        Device::Bus(bdf) => {
            0xe000_0000
                | (u32::from(bdf.bus) << 20)
                | (u32::from(bdf.device) << 15)
                | (u32::from(bdf.function) << 12)
                | u32::from(offset)
        }
        Device::Port(bridge) => {
            ((bridge.root as u32) << 28)
                | (u32::from(bridge.bdf.bus) << 20)
                | (u32::from(bridge.bdf.device) << 15)
                | (u32::from(bridge.bdf.function) << 12)
                | u32::from(offset)
        }
    }
}

pub fn capture_gates(mmio: &mut Mmio) -> GateSnapshot {
    GateSnapshot::capture(|off| mmio.read32(off))
}

pub fn recover_gates(mmio: &mut Mmio, snapshot: &GateSnapshot, output: &mut Output) {
    let mut direct = DirectMmio(mmio);
    if let Some(reports) = gen3::recover_gates(&mut direct, snapshot) {
        for (gate, report) in GATES.iter().zip(reports) {
            let _ = output.checkpoint(format_args!(
                "GEN3_RECOVER_GATE {} addr={:08x} before={:08x} post={:08x} after={:08x} status={:?}\n",
                gate.name, gate.addr, report.before, report.post, report.after, report.status
            ));
        }
    }
}

pub fn execute(
    pci: &mut Pci,
    mmio: &mut Mmio,
    snapshot: &GateSnapshot,
    devid_swap: bool,
    output: &mut Output,
) -> Result<(), Status> {
    let roots = RebarRoots::collect(pci).ok();
    let root_count = roots.as_ref().map_or(0, RebarRoots::count);
    let capacity = cmp40_efi_core::trace::phase_capacity(false, root_count, pci.bdf.bus);
    let trace = Trace::with_capacity(capacity)?;
    let mut shadow_vec = Vec::<u32>::new();
    shadow_vec
        .try_reserve_exact(FUSE_SHADOW_COUNT)
        .map_err(|_| Status::OUT_OF_RESOURCES)?;
    shadow_vec.resize(FUSE_SHADOW_COUNT, 0);
    let shadows: &mut [u32; FUSE_SHADOW_COUNT] = shadow_vec
        .as_mut_slice()
        .try_into()
        .map_err(|_| Status::INVALID_PARAMETER)?;

    output.checkpoint(format_args!(
        "CMPUNLOCKER-GEN3: BEGIN volatile fuse-shadow unlock; FUSEWDATA=0; no OTP write\n"
    ))?;
    let mut backend = Backend {
        pci,
        mmio,
        roots,
        trace,
    };
    let report = gen3::run(&mut backend, snapshot, shadows, devid_swap);
    if report.result.is_err() {
        output.diagnostic();
    }
    output.retain_trace("GEN3", backend.trace)?;
    output.write(format_args!(
        "GEN3_SHADOWS restored={} en={:x} g3={:x} g23={:x} bg3={:x} ttu={:x} ss_or={:x} tpc_unlk={} sms={} devid_swap={} devid={:04x} priv_sec={:x} gsp_dbg={:x} scp_sec2={:08x} scp_gsp={:08x} wdata={:x}\n",
        report.shadows_restored,
        report.en_sw,
        report.disable_gen3,
        report.boot_gen23_dis,
        report.boot_gen3_dis,
        report.sm_ttu_en,
        report.sm_speed_select_or,
        report.tpc_unlocked,
        report.active_sms,
        report.devid_swapped,
        report.active_devid,
        report.priv_sec_en,
        report.gsp_dbg_dis,
        report.sec2_scp,
        report.gsp_scp,
        report.wdata,
    ))?;
    for (gate, gate_report) in GATES.iter().zip(report.gates) {
        output.write(format_args!(
            "GEN3_GATE {} addr={:08x} before={:08x} post={:08x} restore={:08x} after={:08x} status={:?}\n",
            gate.name,
            gate.addr,
            gate_report.before,
            gate_report.post,
            gate_report.restore,
            gate_report.after,
            gate_report.status,
        ))?;
    }
    output.checkpoint(format_args!(
        "CMPUNLOCKER-GEN3: RESULT {:?} LCAP={:08x} LCAP2={:08x} VSEC={:08x} XP0={:08x} gpu_tls={} port_tls={}\n",
        report.result,
        report.lcap,
        report.lcap2,
        report.vsec,
        report.xp0,
        report.gpu_tls_set,
        report.port_tls_set,
    ))?;
    report.result.map_err(|_| Status::DEVICE_ERROR)
}
