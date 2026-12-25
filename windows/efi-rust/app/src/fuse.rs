// SPDX-License-Identifier: MIT
//! FULL image adapter for the volatile fuse stage.
use crate::{
    hardware::{Mmio, Pci, RebarRoots},
    output::{Output, Trace},
};
use alloc::vec::Vec;
use cmp40_efi_core::{
    fuse::{self, GateSnapshot, MmioIo, Profile, FUSE_SHADOW_COUNT},
    pci::{Bdf, Config},
    pcie::{Device, Io, ReadIo},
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

pub fn capture_gates(mmio: &mut Mmio, profile: Profile) -> GateSnapshot {
    GateSnapshot::capture(profile, |off| mmio.read32(off))
}

pub fn recover_gates(mmio: &mut Mmio, snapshot: &GateSnapshot, output: &mut Output) {
    let mut direct = DirectMmio(mmio);
    if let Some(reports) = fuse::recover_gates(&mut direct, snapshot) {
        for (gate, report) in snapshot.profile.gates().iter().zip(reports) {
            let _ = output.checkpoint(format_args!(
                "FUSE_RECOVER_GATE {} addr={:08x} before={:08x} post={:08x} after={:08x} status={:?}\n",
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
    let capacity = match snapshot.profile {
        Profile::Standard => cmp40_efi_core::trace::phase_capacity(false, root_count, pci.bdf.bus),
        _ => cmp40_efi_core::trace::display_phase_capacity(root_count, pci.bdf.bus),
    };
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
        "CMPUNLOCKER-FUSE: BEGIN volatile fuse-shadow unlock; FUSEWDATA=0; no OTP write\n"
    ))?;
    let mut backend = Backend {
        pci,
        mmio,
        roots,
        trace,
    };
    let report = fuse::run(&mut backend, snapshot, shadows, devid_swap);
    if report.result.is_err() {
        output.diagnostic();
    }
    output.retain_trace("FUSE", backend.trace)?;
    output.write(format_args!(
        "FUSE_SHADOWS restored={} en={:x} g3={:x} g23={:x} bg3={:x} ttu={:x} ss_or={:x} tpc_unlk={} sms={} devid_swap={} devid={:04x} priv_sec={:x} gsp_dbg={:x} scp_sec2={:08x} scp_gsp={:08x} wdata={:x}\n",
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
    for (gate, gate_report) in snapshot.profile.gates().iter().zip(report.gates) {
        output.write(format_args!(
            "FUSE_GATE {} addr={:08x} before={:08x} post={:08x} restore={:08x} after={:08x} status={:?}\n",
            gate.name,
            gate.addr,
            gate_report.before,
            gate_report.post,
            gate_report.restore,
            gate_report.after,
            gate_report.status,
        ))?;
    }
    if report.display.ran {
        log_display(output, &report.display)?;
        // One record for the installer's headless check. A successful fuse stage
        // return alone says nothing about PDISP or monitor detection.
        if report.result.is_ok()
            && report.display.post_pmc.pdisp_cls == 0xc570_0400
            && report.display.post_gates.pdisp_cls == 0xc570_0400
            && report.display.clk_init_ran
            && report.display.j5_ready
            && report.display.wdata_end == 0
        {
            output.write(format_args!(
                "FUSE_DISPLAY_V2 READY devid={:04X} sms={} swap={}\n",
                report.active_devid, report.active_sms, report.devid_swapped
            ))?;
        }
    } else if let Some((expected, sms)) = snapshot.profile.expected_swap() {
        output.write(format_args!(
            "FUSE_DISPLAY_SKIPPED expected={:04x} sms={} actual={:04x} sms={}\n",
            expected, sms, report.active_devid, report.active_sms
        ))?;
    }
    output.checkpoint(format_args!(
        "CMPUNLOCKER-FUSE: RESULT {:?} LCAP={:08x} LCAP2={:08x} VSEC={:08x} XP0={:08x} gpu_tls={} port_tls={}\n",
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

fn log_display(output: &mut Output, display: &fuse::DisplayProbeReport) -> Result<(), Status> {
    output.write(format_args!("FUSE_DISPLAY_J5 ready={}\n", display.j5_ready))?;
    if display.j5_status != fuse::display::J5Status::Skipped {
        let before = display.j5_before;
        output.write(format_args!(
            "FUSE_DISPLAY_J5_IO status={:?} pre_hpd={:08x} pre_pad={:08x} pre_spare={:08x} pre_i2c3={:08x}",
            display.j5_status, before.hpd, before.pad, before.spare, before.i2c3
        ))?;
        if let Some(after) = display.j5_after {
            output.write(format_args!(
                " hpd={:08x} pad={:08x} spare={:08x} i2c3={:08x}\n",
                after.hpd, after.pad, after.spare, after.i2c3
            ))?;
        } else {
            output.write(format_args!(" skipped=true\n"))?;
        }
    }
    output.write(format_args!(
        "FUSE_DISPLAY ran={} pre_cls={:08x} pre_ip={:08x} pre_cap={:08x} pre_capb={:08x} pre_pmc={:08x} post_cls={:08x} post_ip={:08x} post_cap={:08x} post_capb={:08x} post_pmc={:08x} post_gates_cls={:08x} wdata_end={:08x}\n",
        display.ran,
        display.pre.pdisp_cls,
        display.pre.pdisp_ip,
        display.pre.pdisp_cap,
        display.pre.pdisp_capb,
        display.pre.pmc,
        display.post_pmc.pdisp_cls,
        display.post_pmc.pdisp_ip,
        display.post_pmc.pdisp_cap,
        display.post_pmc.pdisp_capb,
        display.post_pmc.pmc,
        display.post_gates.pdisp_cls,
        display.wdata_end,
    ))?;
    output.write(format_args!(
        "FUSE_DISPLAY_FUSES fs_plm={:08x} opt_plm={:08x} en_sw={:08x} priv2intfc={:08x} fs_wr_sec={:08x} defective={:08x}/{:08x} dis_cp={:08x}/{:08x} dis={:08x}/{:08x} ctrl={:08x}/{:08x} status={:08x}/{:08x} hdmi_dis={:08x} head_dis={:08x} uphy_sec={:08x}->{:08x} disppll_sec={:08x} tmds_cal={:08x} mst_clone={:08x}\n",
        display.pre.fs_plm,
        display.pre.opt_plm,
        display.pre.en_sw,
        display.pre.priv2intfc,
        display.pre.fs_wr_sec,
        display.pre.defective,
        display.s1_defective.val,
        display.pre.dis_cp,
        display.s2_dis_cp.val,
        display.pre.dis,
        display.s3_dis.val,
        display.s4_ctrl.val,
        display.s4_ctrl.val2,
        display.s4_ctrl.stat_disp,
        display.s4_ctrl.stat_head,
        display.pre.hdmi_dis,
        display.pre.head_dis,
        display.uphy_fuse_pre,
        display.uphy_fuse_post,
        display.disppll_sec_fuse,
        display.tmds_cal_fuse,
        display.mst_clone_fuse,
    ))?;
    output.write(format_args!(
        "FUSE_DISPLAY_INIT clk_init={} clk_e8d0={:08x} sw_sys_cap={:08x} claim={:08x} uphy_plm={:08x} uphy_ctl={:08x} uphy_data={:08x} uphy_param={:08x} uphy_cfg={:08x}/{:08x} chn={:08x} evt={:08x}/{:08x}\n",
        display.clk_init_ran,
        display.clk_e8d0,
        display.sw_sys_cap,
        display.claim_6254e8,
        display.uphy_plm,
        display.uphy_ctl,
        display.uphy_sec_data,
        display.uphy_param,
        display.uphy_cfg_ctrl,
        display.uphy_cfg_status,
        display.chn_610630,
        display.evt_611860_pre,
        display.evt_611860_post,
    ))?;
    output.write(format_args!(
        "FUSE_DISPLAY_GPIO sense={:08x} hpd={:08x?} in={:08x?} in_post={:08x?} sor={:08x?} fuses={:08x?}\n",
        display.gpio_sense_mask,
        display.gpio_hpd_raw,
        display.gpio_in_cntl,
        display.gpio_in_cntl_post,
        display.sor_caps,
        display.fuses_extra,
    ))?;
    output.write(format_args!(
        "FUSE_DISPLAY_PMGR e5c4_plm={:08x} e5c8={:08x}->{:08x} fbc={:08x}->{:08x} e2e0={:08x}->{:08x} e2e4={:08x}->{:08x} hpd={:08x}->{:08x} e1b8={:08x}->{:08x} e288={:08x}->{:08x} trim={:08x}->{:08x} aux3_cold={:08x}\n",
        display.e5c4_plm,
        display.e5c8_pre,
        display.e5c8_post,
        display.sci_fbc_pre,
        display.sci_fbc_post,
        display.e2e0_pre,
        display.e2e0_post,
        display.e2e4_pre,
        display.e2e4_post,
        display.sci_hpd_pre,
        display.sci_hpd_post,
        display.e1b8_pre,
        display.e1b8_post,
        display.e288_pre,
        display.e288_post,
        display.trim_132a00_pre,
        display.trim_132a00_post,
        display.aux3_ctl_cold,
    ))?;
    for (index, aux) in display.aux.iter().enumerate() {
        output.write(format_args!(
            "FUSE_DISPLAY_AUX{} probed={} stat={:08x}->{:08x} cfg={:08x} pad={:08x} spare={:08x} ctl={:08x} dpcd={:08x}/{:08x}\n",
            index,
            aux.dpcd_probed,
            aux.stat_pre,
            aux.auxstat_post,
            aux.cfg_pre,
            aux.padctl_pre,
            aux.spare_pre,
            aux.auxctl_post,
            aux.dpcd_w0,
            aux.dpcd_w1,
        ))?;
    }
    Ok(())
}
