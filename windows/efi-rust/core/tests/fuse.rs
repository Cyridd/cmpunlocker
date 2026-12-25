// SPDX-License-Identifier: MIT
use cmp40_efi_core::{
    fuse::{
        self, Error, GateRestoreStatus, GateSnapshot, PayloadError, Profile,
        DISPLAY_GATES as GATES, FUSE_SHADOW_COUNT,
    },
    metadata::PAYLOAD_BYTES,
    pci::{Bdf, CMP40_ID},
    pcie::{Device, Io, ReadIo},
    state::{SS0_FULL, SS1_FULL, STOCK_PLM, WPR2_LO_DOWN},
    transaction::reg,
};
use std::collections::BTreeMap;
use std::path::PathBuf;

struct FakeHardware {
    mmio: BTreeMap<u32, u32>,
    gpu_cfg: BTreeMap<u8, u32>,
    port_cfg: BTreeMap<u8, u32>,
    wrote_wdata: bool,
    wrote_cmd_write: bool,
    wrote_masked_ff: Vec<u32>,
    sense_polls: u32,
    sense_timeout: bool,
    force_debug_stuck: bool,
    fail_uphy_clear: bool,
    fail_uphy_restore: bool,
    j5_readback: Option<(u32, u32)>,
    stale_pci_id: bool,
    persist_lcap: bool,
}

impl FakeHardware {
    fn new() -> Self {
        let mut mmio = BTreeMap::new();
        mmio.insert(0, 0x1660_00a1);
        mmio.insert(reg::SS0, SS0_FULL);
        mmio.insert(reg::SS1, SS1_FULL);
        mmio.insert(reg::WPR_HI, 0);
        mmio.insert(reg::WPR_LO, WPR2_LO_DOWN);
        mmio.insert(reg::FEAT_PLM, STOCK_PLM);
        mmio.insert(reg::SEC2 + reg::CPU, 0x10);
        mmio.insert(reg::SEC2 + reg::MBOX0, 0);
        mmio.insert(reg::GSP + reg::CPU, 0x10);

        // All seven PLM gates are open after the fuse payload runs.
        for gate in GATES {
            mmio.insert(gate.addr, 0xffff_ffff);
        }
        // The host model represents a GPU without a live display/AUX block.
        for index in 0..fuse::display::PMGR_DP_AUX_COUNT as u32 {
            let stride = index * fuse::display::PMGR_DP_AUX_STRIDE;
            mmio.insert(fuse::display::PMGR_DP_AUXSTAT_BASE + stride, u32::MAX);
            mmio.insert(fuse::display::PMGR_HYBRID_PADCTL_BASE + stride, u32::MAX);
            mmio.insert(fuse::display::PMGR_HYBRID_SPARE_BASE + stride, u32::MAX);
        }

        // Fuse controller in IDLE with FUSE_WDATA == 0.
        mmio.insert(fuse::FUSE_CTRL, fuse::FUSE_CTRL_STATE_IDLE);
        mmio.insert(fuse::FUSE_WDATA, 0);
        mmio.insert(fuse::FUSE_EN_SW_OVERRIDE, 0);
        mmio.insert(fuse::FUSE_DEBUGCTRL, 0);

        // Display-disable shadows begin asserted; the experimental probe clears
        // them in the volatile shadow layer. The secure-UPHY shadow is restored.
        mmio.insert(fuse::display::FUSE_OPT_DISPLAY_DEFECTIVE, 1);
        mmio.insert(fuse::display::FUSE_OPT_DISPLAY_DISABLE_CP, 1);
        mmio.insert(fuse::display::FUSE_OPT_DISPLAY_DISABLE, 1);
        mmio.insert(fuse::display::FUSE_OPT_DISP_HEAD_DISABLE, 1);
        mmio.insert(fuse::display::FUSE_OPT_HDMI_DISABLE, 1);
        mmio.insert(fuse::display::FUSE_OPT_SEC_UPHY_WR_SECURE, 1);
        mmio.insert(fuse::display::FUSE_CTRL_OPT_DISPLAY, 1);
        mmio.insert(fuse::display::FUSE_CTRL_OPT_DISP_HEAD, 1);

        // Representative shadows:
        // - 8 restorable Row-0 security shadows
        mmio.insert(0x0002_1410, 1);
        mmio.insert(fuse::FUSE_OPT_PRIV_SEC_EN, 1);
        mmio.insert(0x0002_163c, 1);
        mmio.insert(fuse::FUSE_OPT_GSP_DEBUG_DIS, 1);
        // - PLM read-blocked shadow (poison)
        mmio.insert(0x0002_1178, 0xbadf_510c);
        // - Masked registers reading 0xffffffff before Row-0 zeroing
        for off in [0x0002_1210u32, 0x0002_1214, 0x0002_121c, 0x0002_1238] {
            mmio.insert(off, 0xffff_ffff);
        }
        // - Gen3 disable shadows initially 1
        mmio.insert(fuse::FUSE_OPT_DISABLE_GEN3_SPEED, 1);
        mmio.insert(fuse::FUSE_OPT_PCIE_BOOT_GEN23_DIS, 1);
        mmio.insert(fuse::FUSE_OPT_PCIE_BOOT_GEN3_DIS, 1);
        // - RT/TTU initially disabled (0), SM speed-select initially throttled (6)
        mmio.insert(fuse::FUSE_OPT_SM_TTU_EN, 0);
        for index in 0..fuse::FUSE_OPT_SM_SPEED_SELECT_COUNT as u32 {
            mmio.insert(fuse::FUSE_OPT_SM_SPEED_SELECT_START + index * 4, 6);
        }
        // - Non-defective GPC0.TPC0 disabled (34 SM stock -> 36 SM unlocked)
        mmio.insert(fuse::FUSE_OPT_TPC_GPC0_DISABLE, 1);
        mmio.insert(fuse::FUSE_OPT_TPC_GPC1_DISABLE, 0);
        mmio.insert(fuse::FUSE_OPT_TPC_GPC2_DISABLE, 0);
        mmio.insert(fuse::FUSE_OPT_TPC_GPC0_DEFECTIVE, 0);
        mmio.insert(fuse::FUSE_OPT_TPC_GPC1_DEFECTIVE, 0);
        mmio.insert(fuse::FUSE_OPT_TPC_GPC2_DEFECTIVE, 0);
        mmio.insert(fuse::FUSE_OPT_TPC_GPC0_DISABLE_CP, 0);
        mmio.insert(fuse::FUSE_OPT_TPC_GPC1_DISABLE_CP, 0);
        mmio.insert(fuse::FUSE_OPT_TPC_GPC2_DISABLE_CP, 0);
        mmio.insert(fuse::FUSE_STATUS_OPT_TPC_GPC0, 1);
        mmio.insert(fuse::FUSE_STATUS_OPT_TPC_GPC0 + 4, 0);
        mmio.insert(fuse::FUSE_STATUS_OPT_TPC_GPC0 + 8, 0);
        // - Stock CMP 40HX DEVIDA/B and SW override disable
        mmio.insert(fuse::FUSE_OPT_DEVID_SW_OVR_DIS, 1);
        mmio.insert(fuse::FUSE_OPT_PCIE_DEVIDA, 0x1f0b);
        mmio.insert(fuse::FUSE_OPT_PCIE_DEVIDB, 0x1f4b);
        mmio.insert(fuse::XVE_ID, CMP40_ID);

        mmio.insert(fuse::SEC2_SCP_CTL_STAT, 0x0000_0002);
        mmio.insert(fuse::GSP_SCP_CTL_STAT, 0x0000_0002);

        mmio.insert(fuse::XVE_VSEC_HIERARCHY, 0x0000_1000);
        mmio.insert(fuse::XVE_PRIV_MISC1, 0x0000_0000);
        mmio.insert(fuse::XP3G_VAL0, 0x0000_0001);
        mmio.insert(fuse::XP3G_OVR0, 0x0000_0000);
        mmio.insert(fuse::XP_PL_CYA0, 0x0000_000c);
        mmio.insert(fuse::XP_LINK_CFG0, 0x0004_0000);
        mmio.insert(fuse::XP_PL_LINK_RATE, 0x0002_0000);
        mmio.insert(fuse::XVE_LINK_CAP, 0x0045_3d01);
        mmio.insert(fuse::XVE_LINK_CAP2, 0x0000_0002);
        mmio.insert(fuse::XVE_VSEC_DEVICE, 0x0000_0000);
        mmio.insert(fuse::XP3G_STATUS0, 0x0000_0001);

        let mut gpu_cfg = BTreeMap::new();
        gpu_cfg.insert(0x00, CMP40_ID);
        gpu_cfg.insert(0x08, 0x0300_00a1);
        gpu_cfg.insert(0x0c, 0x0000_0000);
        gpu_cfg.insert(0x34, 0x0000_0078);
        gpu_cfg.insert(0x78, 0x0002_0010); // PCIe cap v2, endpoint (type 0)
        gpu_cfg.insert(0x78 + 0x0c, 0x0045_3d03);
        gpu_cfg.insert(0x78 + 0x10, 0x1101_0040);
        gpu_cfg.insert(0x78 + 0x2c, 0x0000_000e);
        gpu_cfg.insert(0x78 + 0x30, 0x0000_0001); // TLS=1

        let mut port_cfg = BTreeMap::new();
        port_cfg.insert(0x00, 0x1483_1022);
        port_cfg.insert(0x08, 0x0604_0000);
        port_cfg.insert(0x0c, 0x0001_0000); // bridge header type 1
        port_cfg.insert(0x18, 0x0010_1000); // pri=0, sec=0x10, sub=0x10
        port_cfg.insert(0x34, 0x0000_0058);
        port_cfg.insert(0x58, 0x0042_0010); // PCIe cap v2, root port (type 4)
        port_cfg.insert(0x58 + 0x0c, 0x0045_3d03); // Gen3 capable
        port_cfg.insert(0x58 + 0x10, 0x1101_0040);
        port_cfg.insert(0x58 + 0x2c, 0x0000_000e); // 2.5-8GT/s
        port_cfg.insert(0x58 + 0x30, 0x0000_0001); // TLS=1

        Self {
            mmio,
            gpu_cfg,
            port_cfg,
            wrote_wdata: false,
            wrote_cmd_write: false,
            wrote_masked_ff: Vec::new(),
            sense_polls: 0,
            sense_timeout: false,
            force_debug_stuck: false,
            fail_uphy_clear: false,
            fail_uphy_restore: false,
            j5_readback: None,
            stale_pci_id: false,
            persist_lcap: true,
        }
    }

    fn update_scp(&mut self) {
        if self.force_debug_stuck {
            self.mmio
                .insert(fuse::SEC2_SCP_CTL_STAT, fuse::SCP_CTL_STAT_DEBUG_MODE | 2);
            return;
        }
        let sec2_dis = *self.mmio.get(&0x0002_163c).unwrap_or(&0);
        let gsp_dis = *self.mmio.get(&fuse::FUSE_OPT_GSP_DEBUG_DIS).unwrap_or(&0);
        let sec2_val = if sec2_dis == 1 {
            0x2
        } else {
            fuse::SCP_CTL_STAT_DEBUG_MODE | 0x2
        };
        let gsp_val = if gsp_dis == 1 {
            0x2
        } else {
            fuse::SCP_CTL_STAT_DEBUG_MODE | 0x2
        };
        self.mmio.insert(fuse::SEC2_SCP_CTL_STAT, sec2_val);
        self.mmio.insert(fuse::GSP_SCP_CTL_STAT, gsp_val);
    }

    fn update_link_caps(&mut self) {
        if !self.persist_lcap {
            return;
        }
        let en = *self.mmio.get(&fuse::FUSE_EN_SW_OVERRIDE).unwrap_or(&0);
        let g3 = *self
            .mmio
            .get(&fuse::FUSE_OPT_DISABLE_GEN3_SPEED)
            .unwrap_or(&1);
        let g23 = *self
            .mmio
            .get(&fuse::FUSE_OPT_PCIE_BOOT_GEN23_DIS)
            .unwrap_or(&1);
        let bg3 = *self
            .mmio
            .get(&fuse::FUSE_OPT_PCIE_BOOT_GEN3_DIS)
            .unwrap_or(&1);
        let misc = *self.mmio.get(&fuse::XVE_PRIV_MISC1).unwrap_or(&0);
        if en == 1 && g3 == 0 && g23 == 0 && bg3 == 0 && misc == 0x60b4_ad00 {
            self.mmio.insert(fuse::XVE_LINK_CAP, 0x0045_3d03);
            self.mmio.insert(fuse::XVE_LINK_CAP2, 0x0000_000e);
        }
    }
}

impl ReadIo for FakeHardware {
    fn gpu_bdf(&self) -> Bdf {
        Bdf {
            bus: 0x10,
            device: 0,
            function: 0,
        }
    }
    fn config_read(&mut self, device: Device, offset: u8) -> u32 {
        match device {
            Device::Gpu => *self.gpu_cfg.get(&offset).unwrap_or(&0),
            Device::Bus(bdf) if bdf == self.gpu_bdf() => *self.gpu_cfg.get(&offset).unwrap_or(&0),
            Device::Bus(_) => u32::MAX,
            Device::Port(bridge)
                if bridge.root == 0
                    && bridge.bdf.bus == 0
                    && bridge.bdf.device == 1
                    && bridge.bdf.function == 0 =>
            {
                *self.port_cfg.get(&offset).unwrap_or(&0)
            }
            Device::Port(_) => u32::MAX,
        }
    }
    fn mmio_read(&mut self, offset: u32) -> u32 {
        if let Some((addr, value)) = self.j5_readback {
            if offset == addr && self.mmio.get(&0xd074) == Some(&3) {
                return value;
            }
        }
        if offset == fuse::FUSE_CTRL && self.sense_polls > 0 {
            self.sense_polls -= 1;
            if self.sense_polls == 0 && !self.sense_timeout {
                self.mmio
                    .insert(fuse::FUSE_CTRL, fuse::FUSE_CTRL_STATE_IDLE);
            }
        }
        *self.mmio.get(&offset).unwrap_or(&0)
    }
}

impl Io for FakeHardware {
    fn root_count(&self) -> usize {
        1
    }
    fn config_write16(&mut self, device: Device, offset: u8, value: u16) -> bool {
        let map = match device {
            Device::Gpu => &mut self.gpu_cfg,
            Device::Port(_) => &mut self.port_cfg,
            Device::Bus(_) => return false,
        };
        let aligned = offset & !3;
        let cur = *map.get(&aligned).unwrap_or(&0);
        let updated = if offset & 2 == 0 {
            (cur & 0xffff_0000) | u32::from(value)
        } else {
            (cur & 0x0000_ffff) | (u32::from(value) << 16)
        };
        map.insert(aligned, updated);
        true
    }
    fn mmio_write(&mut self, offset: u32, value: u32) {
        assert!(!matches!(offset, 0xe1b8 | 0xe288 | 0x132a00 | 0x610800));
        if self.fail_uphy_clear
            && offset == fuse::display::FUSE_OPT_SEC_UPHY_WR_SECURE
            && value == 0
        {
            // The write reached the device but the following readback failed.
            self.mmio.insert(offset, u32::MAX);
            return;
        }
        if self.fail_uphy_restore
            && offset == fuse::display::FUSE_OPT_SEC_UPHY_WR_SECURE
            && value == 1
        {
            return;
        }
        if offset == fuse::FUSE_WDATA {
            self.wrote_wdata = true;
        }
        if offset == fuse::FUSE_CTRL && (value & fuse::FUSE_CTRL_CMD_MASK) == 2 {
            self.wrote_cmd_write = true;
        }
        if matches!(
            offset,
            0x0002_1210 | 0x0002_1214 | 0x0002_121c | 0x0002_1238
        ) && value == u32::MAX
        {
            self.wrote_masked_ff.push(offset);
        }
        if offset == fuse::FUSE_CTRL && value == fuse::FUSE_CTRL_CMD_SENSE_CTRL {
            let dbg = *self.mmio.get(&fuse::FUSE_DEBUGCTRL).unwrap_or(&0);
            if dbg & fuse::FUSE_DEBUGCTRL_SENSE_ZERO != 0 {
                // Row-0 zeroing clears security shadows and exposes real masked values.
                self.mmio.insert(0x0002_1410, 0);
                self.mmio.insert(fuse::FUSE_OPT_PRIV_SEC_EN, 0);
                self.mmio.insert(0x0002_163c, 0);
                self.mmio.insert(fuse::FUSE_OPT_GSP_DEBUG_DIS, 0);
                self.mmio.insert(0x0002_1210, 0x1234_5678);
                self.mmio.insert(0x0002_1214, 0x9abc_def0);
                self.mmio.insert(0x0002_121c, 0x0000_0042);
                self.mmio.insert(0x0002_1238, 0x0000_0001);
                self.update_scp();
            }
            self.sense_polls = if self.sense_timeout { 6000 } else { 8 };
            self.mmio.insert(fuse::FUSE_CTRL, 0x0001_0003);
            return;
        }
        self.mmio.insert(offset, value);
        if offset == fuse::FUSE_OPT_TPC_GPC0_DISABLE {
            self.mmio.insert(fuse::FUSE_STATUS_OPT_TPC_GPC0, value);
        } else if offset == fuse::FUSE_OPT_TPC_GPC1_DISABLE {
            self.mmio.insert(fuse::FUSE_STATUS_OPT_TPC_GPC0 + 4, value);
        } else if offset == fuse::FUSE_OPT_TPC_GPC2_DISABLE {
            self.mmio.insert(fuse::FUSE_STATUS_OPT_TPC_GPC0 + 8, value);
        } else if offset == fuse::FUSE_OPT_PCIE_DEVIDA {
            self.mmio.insert(fuse::XVE_ID, (value << 16) | 0x10de);
            if !self.stale_pci_id {
                self.gpu_cfg.insert(0, (value << 16) | 0x10de);
            }
        }
        self.update_scp();
        self.update_link_caps();
    }
    fn delay_us(&mut self, _microseconds: u32) {}
}

fn utf16(s: &str) -> Vec<u8> {
    s.encode_utf16().flat_map(u16::to_le_bytes).collect()
}

#[test]
fn display_swap_needs_exact_v2_policy_and_one_matching_asus() {
    for (id, expected) in [
        ("1F06", Profile::AsusDisplay2060S),
        ("1F07", Profile::AsusDisplay2070),
    ] {
        let policy = fuse::display_policy(format!("CMP40HX_DISPLAY_V2={id}\n").as_bytes());
        assert_eq!(policy, Some(expected));
        let selected = fuse::display_profile(&[], policy, true);
        assert_eq!(selected.on_board(1, 0x8804_1043), expected);
        assert_eq!(selected.on_board(2, 0x8804_1043), Profile::Standard);
        assert_eq!(selected.on_board(1, 0x8805_1043), Profile::Standard);
        assert_eq!(fuse::display_profile(&[], policy, false), Profile::Standard);
        assert_eq!(
            fuse::display_profile(&utf16("--no-display"), policy, true),
            Profile::Standard
        );
    }
    for text in [
        "CMP40HX_DISPLAY_V2=1F07\nextra",
        "CMP40HX_DISPLAY_V2=1F0B\n",
        "CMP40HX_DISPLAY_V2=1F06",
    ] {
        assert_eq!(fuse::display_policy(text.as_bytes()), None);
    }
    let v1 = fuse::display_policy(b"CMP40HX_DISPLAY_V1=1\n");
    assert_eq!(fuse::display_profile(&[], v1, false), Profile::AsusDisplay);
    for policy in [None, v1] {
        assert_eq!(
            fuse::display_profile(&utf16("--experimental-display"), policy, true),
            Profile::Standard
        );
    }
}

#[test]
fn display_swap_checks_actual_pci_id_and_sms_before_pdisp() {
    use fuse::display::*;
    for (profile, disabled, stale, expected_id, ran) in [
        (Profile::AsusDisplay2070, 0, false, 0x1f07, true),
        (Profile::AsusDisplay2060S, 1, false, 0x1f06, true),
        (Profile::AsusDisplay2060S, 0, false, 0x1f07, false),
        (Profile::AsusDisplay2070, 1, false, 0x1f06, false),
        (Profile::AsusDisplay2060S, 3, false, 0x1f06, false),
        (Profile::AsusDisplay2060S, u32::MAX, false, 0x1f06, false),
        (Profile::AsusDisplay2070, 0, true, 0x1f07, false),
    ] {
        let mut hw = FakeHardware::new();
        hw.stale_pci_id = stale;
        hw.mmio.insert(fuse::FUSE_STATUS_OPT_TPC_GPC0 + 4, disabled);
        hw.mmio.insert(PDISP_FE_CLASSES, 0xc570_0400);
        hw.mmio.insert(PMGR_HYBRID_SPARE_BASE, 1);
        hw.mmio.insert(PMGR_HYBRID_PADCTL_BASE, 0);
        let snapshot = GateSnapshot::capture(profile, |_| u32::MAX);
        let report = fuse::run(&mut hw, &snapshot, &mut [0; FUSE_SHADOW_COUNT], true);
        assert_eq!(report.active_devid, expected_id);
        assert_eq!(report.display.ran, ran);
        assert_eq!(report.display.clk_init_ran && report.display.j5_ready, ran);
        assert_eq!(hw.mmio.contains_key(&PMC_ENABLE), ran);
        assert_eq!(hw.mmio[&FUSE_OPT_DISPLAY_DISABLE], u32::from(!ran));
        if stale {
            assert_eq!(report.result, Err(Error::ShadowVerify));
        } else {
            assert_eq!(report.result, Ok(()));
            assert!(report.gpu_tls_set && report.port_tls_set);
        }
        assert!(!hw.wrote_wdata && !hw.wrote_cmd_write);
        for gate in GATES {
            assert_eq!(hw.mmio[&gate.addr], gate.canonical_closed);
        }
    }
}

#[test]
fn devid_policy_parsing_and_optout_precedence() {
    assert_eq!(
        fuse::devid_file_policy(b"CMP40HX_DEVID_SWAP_V1=1\n"),
        Some(true)
    );
    assert_eq!(
        fuse::devid_file_policy(b"CMP40HX_DEVID_SWAP_V1=0\n"),
        Some(false)
    );
    assert_eq!(fuse::devid_file_policy(b""), None);
    assert!(!fuse::devid_swap_requested(&[], None));
    assert!(fuse::devid_swap_requested(&[], Some(true)));
    assert!(!fuse::devid_swap_requested(&[], Some(false)));
    assert!(fuse::devid_swap_requested(
        &utf16("--devid-swap"),
        Some(false)
    ));
    assert!(!fuse::devid_swap_requested(
        &utf16("--devid-swap --no-devid-swap"),
        Some(true)
    ));
}

#[test]
fn both_payloads_match_pinned_sha256_and_reject_tampering() {
    let manifest_dir = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
    let payload_path = manifest_dir.join("../../tools/unlock40x/v67_payload.bin");
    let raw = std::fs::read(&payload_path).expect("v67_payload.bin must exist");
    let mut buf: [u8; PAYLOAD_BYTES] = raw.try_into().expect("exact 0xfa00 payload size");
    let mut standard = buf;
    fuse::apply_gate_payload(Profile::Standard, &mut standard)
        .expect("4-gate digest must stay pinned");
    assert_ne!(standard, buf);
    standard[0xbc0c] ^= 1;
    assert_eq!(
        fuse::apply_gate_payload(Profile::Standard, &mut standard),
        Err(PayloadError::HandshakeMismatch)
    );
    fuse::apply_gate_payload(Profile::AsusDisplay, &mut buf)
        .expect("7-gate payload digest must match pinned hash");

    let mut tampered = buf;
    tampered[0xbc0c] ^= 1;
    assert_eq!(
        fuse::apply_gate_payload(Profile::AsusDisplay, &mut tampered),
        Err(PayloadError::HandshakeMismatch)
    );
}

#[test]
fn fuse_unlock_happy_path_restores_shadows_and_closes_gates() {
    let mut hw = FakeHardware::new();
    let snapshot = GateSnapshot {
        profile: Profile::AsusDisplay,
        before: GATES.map(|gate| gate.canonical_closed),
        restore: GATES.map(|gate| gate.canonical_closed),
    };
    let mut shadows = [0u32; FUSE_SHADOW_COUNT];

    let report = fuse::run(&mut hw, &snapshot, &mut shadows, false);
    assert_eq!(report.result, Ok(()));
    assert!(!hw.wrote_wdata, "FUSE_WDATA must never be written");
    assert!(!hw.wrote_cmd_write, "CMD_WRITE must never be issued");
    assert!(
        hw.wrote_masked_ff.is_empty(),
        "masked 0xffffffff registers must never be written: {:x?}",
        hw.wrote_masked_ff
    );
    assert_eq!(report.shadows_restored, 4);
    assert_eq!(report.en_sw, 1);
    assert_eq!(report.disable_gen3, 0);
    assert_eq!(report.boot_gen23_dis, 0);
    assert_eq!(report.boot_gen3_dis, 0);
    assert_eq!(report.sm_ttu_en, 1);
    assert_eq!(report.sm_speed_select_or, 0);
    assert_eq!(report.tpc_unlocked, 1);
    assert_eq!(report.active_sms, 36);
    assert!(!report.devid_swapped);
    assert_eq!(report.active_devid, 0x1f0b);
    assert!(report.display.ran);
    assert_eq!(report.display.s1_defective.val, 0);
    assert_eq!(report.display.s2_dis_cp.val, 0);
    assert_eq!(report.display.s3_dis.val, 0);
    assert_eq!(report.display.s4_ctrl.val, 0);
    assert_eq!(report.display.s4_ctrl.val2, 0);
    assert_eq!(report.display.uphy_fuse_pre, 1);
    assert_eq!(report.display.uphy_fuse_post, 0);
    assert_eq!(report.display.wdata_end, 0);
    assert_eq!(
        *hw.mmio
            .get(&fuse::display::FUSE_OPT_SEC_UPHY_WR_SECURE)
            .unwrap(),
        1,
        "secure-UPHY shadow must be restored after the probe"
    );
    assert_eq!(
        *hw.mmio
            .get(&fuse::display::FUSE_OPT_DISPLAY_DISABLE)
            .unwrap(),
        0
    );
    assert_eq!(
        *hw.mmio.get(&fuse::display::FUSE_CTRL_OPT_DISPLAY).unwrap(),
        0
    );
    assert!(!report.display.clk_init_ran);
    assert!(report.display.aux.iter().all(|port| !port.dpcd_probed));
    assert_eq!(*hw.mmio.get(&fuse::FUSE_OPT_TPC_GPC0_DISABLE).unwrap(), 0);
    assert_eq!(*hw.mmio.get(&fuse::FUSE_OPT_SM_TTU_EN).unwrap(), 1);
    for index in 0..fuse::FUSE_OPT_SM_SPEED_SELECT_COUNT as u32 {
        assert_eq!(
            *hw.mmio
                .get(&(fuse::FUSE_OPT_SM_SPEED_SELECT_START + index * 4))
                .unwrap(),
            0
        );
    }
    assert_eq!(report.priv_sec_en, 1);
    assert_eq!(report.gsp_dbg_dis, 1);
    assert_eq!(report.sec2_scp & fuse::SCP_CTL_STAT_DEBUG_MODE, 0);
    assert_eq!(report.gsp_scp & fuse::SCP_CTL_STAT_DEBUG_MODE, 0);
    assert!(report.gpu_tls_set);
    assert!(report.port_tls_set);
    assert_eq!(*hw.gpu_cfg.get(&(0x78 + 0x30)).unwrap() & 0xf, 3);
    assert_eq!(*hw.port_cfg.get(&(0x58 + 0x30)).unwrap() & 0xf, 3);
    assert_eq!(*hw.mmio.get(&fuse::FUSE_DEBUGCTRL).unwrap(), 0);
    for (index, gate) in GATES.iter().enumerate() {
        assert_eq!(report.gates[index].status, GateRestoreStatus::Restored);
        assert_eq!(*hw.mmio.get(&gate.addr).unwrap(), gate.canonical_closed);
    }
    assert_eq!(report.lcap & 0xf, 3);
    assert_ne!(report.lcap2 & 0x8, 0);
}

#[test]
fn fuse_devid_swap_auto_selects_2070_for_36sm_and_2060s_for_defective_34sm() {
    let snapshot = GateSnapshot::capture(Profile::Standard, |_| 0xffff_ff8f);
    let mut shadows = [0u32; FUSE_SHADOW_COUNT];

    // Healthy die: GPC0.TPC0 unlocked -> 36 SM -> RTX 2070 (0x1f07 / 0x1f47)
    let mut hw = FakeHardware::new();
    let report = fuse::run(&mut hw, &snapshot, &mut shadows, true);
    assert_eq!(report.result, Ok(()));
    assert_eq!(report.tpc_unlocked, 1);
    assert_eq!(report.active_sms, 36);
    assert!(report.devid_swapped);
    assert_eq!(report.active_devid, 0x1f07);
    assert_eq!(hw.gpu_cfg[&0], 0x1f07_10de);
    assert!(report.gpu_tls_set && report.port_tls_set);
    assert_eq!(hw.gpu_cfg[&0xa8] & 0xf, 3);
    assert_eq!(hw.port_cfg[&0x88] & 0xf, 3);
    assert_eq!(*hw.mmio.get(&fuse::FUSE_OPT_DEVID_SW_OVR_DIS).unwrap(), 0);
    assert_eq!(*hw.mmio.get(&fuse::FUSE_OPT_PCIE_DEVIDA).unwrap(), 0x1f07);
    assert_eq!(*hw.mmio.get(&fuse::FUSE_OPT_PCIE_DEVIDB).unwrap(), 0x1f47);

    // Defective die: GPC0.TPC1 marked defective -> kept disabled (34 SM) -> RTX 2060S (0x1f06 / 0x1f46)
    let mut hw_def = FakeHardware::new();
    hw_def.mmio.insert(fuse::FUSE_OPT_TPC_GPC0_DISABLE, 2);
    hw_def.mmio.insert(fuse::FUSE_OPT_TPC_GPC0_DEFECTIVE, 2);
    hw_def.mmio.insert(fuse::FUSE_OPT_TPC_GPC0_DISABLE_CP, 2);
    hw_def.mmio.insert(fuse::FUSE_STATUS_OPT_TPC_GPC0, 2);
    let report_def = fuse::run(&mut hw_def, &snapshot, &mut shadows, true);
    assert_eq!(report_def.result, Ok(()));
    assert_eq!(report_def.tpc_unlocked, 0);
    assert_eq!(report_def.active_sms, 34);
    assert!(report_def.devid_swapped);
    assert_eq!(report_def.active_devid, 0x1f06);
    assert_eq!(hw_def.gpu_cfg[&0], 0x1f06_10de);
    assert!(report_def.gpu_tls_set && report_def.port_tls_set);
    assert_eq!(hw_def.gpu_cfg[&0xa8] & 0xf, 3);
    assert_eq!(hw_def.port_cfg[&0x88] & 0xf, 3);
    assert_eq!(
        *hw_def.mmio.get(&fuse::FUSE_OPT_TPC_GPC0_DISABLE).unwrap(),
        2
    );
    assert_eq!(
        *hw_def.mmio.get(&fuse::FUSE_OPT_PCIE_DEVIDA).unwrap(),
        0x1f06
    );
    assert_eq!(
        *hw_def.mmio.get(&fuse::FUSE_OPT_PCIE_DEVIDB).unwrap(),
        0x1f46
    );
}

#[test]
fn fuse_unlock_closes_gates_on_sense_timeout_and_debug_failure() {
    let snapshot = GateSnapshot {
        profile: Profile::AsusDisplay,
        before: GATES.map(|gate| gate.canonical_closed),
        restore: GATES.map(|gate| gate.canonical_closed),
    };

    let mut hw = FakeHardware::new();
    hw.sense_timeout = true;
    let mut shadows = [0u32; FUSE_SHADOW_COUNT];
    let report = fuse::run(&mut hw, &snapshot, &mut shadows, false);
    assert_eq!(report.result, Err(Error::SenseTimeout));
    assert_eq!(*hw.mmio.get(&fuse::FUSE_DEBUGCTRL).unwrap(), 0);
    for gate in GATES {
        assert_eq!(*hw.mmio.get(&gate.addr).unwrap(), gate.canonical_closed);
    }

    let mut hw = FakeHardware::new();
    hw.force_debug_stuck = true;
    let report = fuse::run(&mut hw, &snapshot, &mut shadows, false);
    assert_eq!(report.result, Err(Error::ShadowVerify));
    for gate in GATES {
        assert_eq!(*hw.mmio.get(&gate.addr).unwrap(), gate.canonical_closed);
    }
}

#[test]
fn fuse_unlock_refuses_nonzero_wdata_and_non_persistent_lcap() {
    let snapshot = GateSnapshot {
        profile: Profile::AsusDisplay,
        before: GATES.map(|gate| gate.canonical_closed),
        restore: GATES.map(|gate| gate.canonical_closed),
    };
    let mut shadows = [0u32; FUSE_SHADOW_COUNT];

    let mut hw = FakeHardware::new();
    hw.mmio.insert(fuse::FUSE_WDATA, 1);
    let report = fuse::run(&mut hw, &snapshot, &mut shadows, false);
    assert_eq!(report.result, Err(Error::WdataNonZero));
    for gate in GATES {
        assert_eq!(*hw.mmio.get(&gate.addr).unwrap(), gate.canonical_closed);
    }

    let mut hw = FakeHardware::new();
    hw.persist_lcap = false;
    let report = fuse::run(&mut hw, &snapshot, &mut shadows, false);
    assert_eq!(report.result, Err(Error::CapabilityNotPersistent));
    for gate in GATES {
        assert_eq!(*hw.mmio.get(&gate.addr).unwrap(), gate.canonical_closed);
    }
}

#[test]
fn fuse_unlock_leaves_gen2_only_upstream_port_tls_untouched() {
    let mut hw = FakeHardware::new();
    hw.port_cfg.insert(0x58 + 0x0c, 0x0045_3d02); // Gen2 max
    hw.port_cfg.insert(0x58 + 0x2c, 0x0000_0006); // 2.5-5GT/s
    let snapshot = GateSnapshot {
        profile: Profile::AsusDisplay,
        before: GATES.map(|gate| gate.canonical_closed),
        restore: GATES.map(|gate| gate.canonical_closed),
    };
    let mut shadows = [0u32; FUSE_SHADOW_COUNT];

    let report = fuse::run(&mut hw, &snapshot, &mut shadows, false);
    assert_eq!(report.result, Ok(()));
    assert!(report.gpu_tls_set);
    assert!(!report.port_tls_set);
    assert_eq!(*hw.port_cfg.get(&(0x58 + 0x30)).unwrap() & 0xf, 1);
}

#[test]
fn display_is_explicit_and_limited_to_one_stock_asus_card() {
    assert_eq!(
        fuse::display_file_policy(b"CMP40HX_DISPLAY_V1=1\n"),
        Some(true)
    );
    assert_eq!(
        fuse::display_file_policy(b"CMP40HX_DISPLAY_V1=0\n"),
        Some(false)
    );
    assert_eq!(
        fuse::display_file_policy(b"CMP40HX_DISPLAY_V1=1\nextra"),
        None
    );
    assert!(!fuse::display_requested(&[], None));
    assert!(fuse::display_requested(&[], Some(true)));
    assert!(fuse::display_requested(
        &utf16("--experimental-display"),
        None
    ));
    assert!(!fuse::display_requested(
        &utf16("--experimental-display --no-display"),
        Some(true)
    ));
    let asus = 0x8804_1043;
    assert_eq!(Profile::select(true, false, 1, asus), Profile::AsusDisplay);
    for (requested, swap, count, id) in [
        (false, false, 1, asus),
        (true, true, 1, asus),
        (true, false, 2, asus),
        (true, false, 1, u32::MAX),
        (true, false, 1, 0x8805_1043),
    ] {
        assert_eq!(
            Profile::select(requested, swap, count, id),
            Profile::Standard
        );
    }
}

#[test]
fn standard_path_preserves_display_state_and_uses_only_four_gates() {
    let mut hw = FakeHardware::new();
    let snapshot = GateSnapshot::capture(Profile::Standard, |addr| {
        assert!(fuse::GATES.iter().any(|g| g.addr == addr));
        0xffff_ff8f
    });
    let report = fuse::run(&mut hw, &snapshot, &mut [0; FUSE_SHADOW_COUNT], false);
    assert_eq!(report.result, Ok(()));
    assert!(!report.display.ran);
    assert_eq!(hw.mmio[&fuse::display::FUSE_OPT_DISPLAY_DISABLE], 1);
    assert!(!hw.mmio.contains_key(&fuse::display::PMC_ENABLE));
    assert!(!hw.mmio.contains_key(&0xd740));
    for gate in fuse::GATES {
        assert_eq!(hw.mmio[&gate.addr], gate.canonical_closed);
    }
    for gate in &GATES[4..] {
        assert_eq!(hw.mmio[&gate.addr], u32::MAX);
    }
}

#[test]
fn live_display_routes_j1_and_leaves_j5_in_i2c_mode() {
    use fuse::display::*;
    let mut hw = FakeHardware::new();
    hw.mmio.insert(PDISP_FE_CLASSES, 0xc570_0400);
    hw.mmio.insert(0xe8d0, 0x10);
    for index in [0, 3] {
        let stride = index * PMGR_DP_AUX_STRIDE;
        hw.mmio.insert(PMGR_DP_AUXSTAT_BASE + stride, 0);
        hw.mmio.insert(PMGR_HYBRID_PADCTL_BASE + stride, 0);
        hw.mmio.insert(PMGR_HYBRID_SPARE_BASE + stride, 1);
    }
    hw.mmio
        .insert(PMGR_DP_AUXCTL_BASE + 3 * PMGR_DP_AUX_STRIDE, 1 << 24);
    let snapshot = GateSnapshot::capture(Profile::AsusDisplay, |_| u32::MAX);
    let report = fuse::run(&mut hw, &snapshot, &mut [0; FUSE_SHADOW_COUNT], false);
    assert_eq!(report.result, Ok(()));
    assert!(report.display.clk_init_ran && report.display.j5_ready);
    assert!(!report.display.aux[0].dpcd_probed);
    assert!(report.display.aux[3].dpcd_probed);
    assert_eq!(hw.mmio[&0xd74c], 0x111);
    assert_eq!(hw.mmio[&0xd740], 0x10e);
    assert_eq!(hw.mmio[&0xd074], 3);
    assert_eq!(hw.mmio[&PMGR_HYBRID_PADCTL_BASE], 0xe3a1);
    assert_eq!(hw.mmio[&FUSE_OPT_SEC_UPHY_WR_SECURE], 1);
    assert!(!hw.wrote_wdata && !hw.wrote_cmd_write);
    for gate in GATES {
        assert_eq!(hw.mmio[&gate.addr], gate.canonical_closed);
    }
}

#[test]
fn swapped_j5_checks_routing_independently_of_the_sampled_input() {
    use fuse::display::*;
    let snapshot = GateSnapshot::capture(Profile::AsusDisplay2070, |_| u32::MAX);
    for (address, value, expected) in [
        (0xd740, 0x10e, J5Status::Ready),
        (0xd740, 0x30e, J5Status::Ready),
        (0xd740, 0x30f, J5Status::HpdRoute),
        (0xd740, 0x20e, J5Status::HpdRoute),
        (0xd740, 0x70e, J5Status::HpdRoute),
        (0xd740, 0xbadf_1301, J5Status::Unreadable),
        (PMGR_HYBRID_PADCTL_BASE, 0x23a2, J5Status::PadMode),
        (PMGR_HYBRID_SPARE_BASE, 1, J5Status::PadPower),
        (0xd074, 2, J5Status::I2cRelease),
        (0xd074, u32::MAX, J5Status::Unreadable),
    ] {
        let mut hw = FakeHardware::new();
        hw.mmio.insert(PDISP_FE_CLASSES, 0xc570_0400);
        hw.mmio.insert(PMGR_HYBRID_SPARE_BASE, 1);
        hw.mmio.insert(PMGR_HYBRID_PADCTL_BASE, 0x23a2);
        hw.mmio.insert(0xd740, 1);
        hw.j5_readback = Some((address, value));
        let report = fuse::run(&mut hw, &snapshot, &mut [0; FUSE_SHADOW_COUNT], true);
        assert_eq!(report.result, Ok(()));
        assert_eq!(report.display.j5_before.hpd, 1);
        assert_eq!(report.display.j5_before.pad, 0x23a2);
        assert_eq!(report.display.j5_status, expected);
        assert_eq!(report.display.j5_ready, expected == J5Status::Ready);
        let after = report.display.j5_after.unwrap();
        assert_eq!(after.hpd, if address == 0xd740 { value } else { 0x10e });
        assert_eq!(hw.mmio[&0xd740], 0x10e);
        assert!(!hw.wrote_wdata && !hw.wrote_cmd_write);
    }
}

#[test]
fn swapped_j5_requires_both_i2c3_release_bits_with_upper_bits_set() {
    use fuse::display::*;
    let snapshot = GateSnapshot::capture(Profile::AsusDisplay2070, |_| u32::MAX);
    for (i2c3, expected) in [
        (0x33, J5Status::Ready),
        (0x32, J5Status::I2cRelease),
        (0x31, J5Status::I2cRelease),
        (0x30, J5Status::I2cRelease),
    ] {
        let mut hw = FakeHardware::new();
        hw.mmio.insert(PDISP_FE_CLASSES, 0xc570_0400);
        hw.mmio.insert(PMGR_HYBRID_SPARE_BASE, 0);
        hw.mmio.insert(PMGR_HYBRID_PADCTL_BASE, 0x23a2);
        hw.j5_readback = Some((0xd074, i2c3));
        let report = fuse::run(&mut hw, &snapshot, &mut [0; FUSE_SHADOW_COUNT], true);
        assert_eq!(report.result, Ok(()));
        assert_eq!(hw.mmio[&0xd074], 3);
        assert_eq!(report.display.j5_after.unwrap().i2c3, i2c3);
        assert_eq!(report.display.j5_status, expected);
        assert_eq!(report.display.j5_ready, expected == J5Status::Ready);
    }
}

#[test]
fn unreadable_pad_skips_j5_writes_and_reports_no_final_sample() {
    use fuse::display::*;
    let mut hw = FakeHardware::new();
    hw.mmio.insert(PDISP_FE_CLASSES, 0xc570_0400);
    let snapshot = GateSnapshot::capture(Profile::AsusDisplay, |_| u32::MAX);
    let report = fuse::run(&mut hw, &snapshot, &mut [0; FUSE_SHADOW_COUNT], false);
    assert_eq!(report.result, Ok(()));
    assert_eq!(report.display.j5_status, J5Status::Unreadable);
    assert_eq!(report.display.j5_before.pad, u32::MAX);
    assert_eq!(report.display.j5_after, None);
    assert!(!report.display.j5_ready);
    assert!(!hw.mmio.contains_key(&0xd740));
    assert!(!hw.mmio.contains_key(&0xd074));
}

#[test]
fn unrecoverable_or_unverified_uphy_shadow_prevents_display_reset() {
    use fuse::display::*;
    let snapshot = GateSnapshot::capture(Profile::AsusDisplay, |_| u32::MAX);
    for initial in [u32::MAX, 0xbadf_510c, 1] {
        let mut hw = FakeHardware::new();
        hw.mmio.insert(FUSE_OPT_SEC_UPHY_WR_SECURE, initial);
        hw.fail_uphy_clear = initial == 1;
        let report = fuse::run(&mut hw, &snapshot, &mut [0; FUSE_SHADOW_COUNT], false);
        assert_eq!(report.result, Err(Error::ShadowVerify));
        assert_eq!(hw.mmio[&FUSE_OPT_SEC_UPHY_WR_SECURE], initial);
        if initial != 1 {
            assert_eq!(hw.mmio[&FUSE_OPT_DISPLAY_DEFECTIVE], 1);
        }
        assert!(!hw.mmio.contains_key(&0xe5c8));
        assert!(!hw.mmio.contains_key(&PMC_ENABLE));
        for gate in GATES {
            assert_eq!(hw.mmio[&gate.addr], gate.canonical_closed);
        }
        assert!(!hw.wrote_wdata && !hw.wrote_cmd_write);
    }
}

#[test]
fn failed_uphy_restore_stops_before_handoff_and_closes_every_gate() {
    let mut hw = FakeHardware::new();
    hw.fail_uphy_restore = true;
    let snapshot = GateSnapshot::capture(Profile::AsusDisplay, |_| u32::MAX);
    let report = fuse::run(&mut hw, &snapshot, &mut [0; FUSE_SHADOW_COUNT], false);
    assert_eq!(report.result, Err(Error::ShadowVerify));
    for gate in GATES {
        assert_eq!(hw.mmio[&gate.addr], gate.canonical_closed);
    }
    assert!(!hw.wrote_wdata && !hw.wrote_cmd_write);
}

#[test]
fn refuse_unknown_or_already_swapped_endpoint_before_fuse_writes() {
    for id in [0x1f07_10de, 0x1f06_10de, 0x1f0b_1234, u32::MAX] {
        let mut hw = FakeHardware::new();
        hw.gpu_cfg.insert(0, id);
        let snapshot = GateSnapshot::capture(Profile::Standard, |_| 0xffff_ff8f);
        let report = fuse::run(&mut hw, &snapshot, &mut [0; FUSE_SHADOW_COUNT], true);
        assert_eq!(report.result, Err(Error::Preflight));
        assert_eq!(hw.mmio[&fuse::FUSE_EN_SW_OVERRIDE], 0);
        assert_eq!(hw.port_cfg[&0x88], 1);
    }
}

#[test]
fn stale_id_or_invalid_topology_never_seeds_the_upstream_port() {
    for fault in 0..4 {
        let mut hw = FakeHardware::new();
        match fault {
            0 => hw.stale_pci_id = true,
            1 => {
                hw.port_cfg.insert(0x18, 0x0011_1000);
            }
            2 => {
                hw.port_cfg.insert(0x34, 0x59);
            }
            _ => {
                hw.port_cfg.insert(0x08, 0x0600_0000);
            }
        }
        let snapshot = GateSnapshot::capture(Profile::Standard, |_| 0xffff_ff8f);
        let report = fuse::run(&mut hw, &snapshot, &mut [0; FUSE_SHADOW_COUNT], true);
        assert_eq!(report.result, Ok(()));
        assert!(report.gpu_tls_set && !report.port_tls_set);
        assert_eq!(hw.port_cfg[&0x88], 1);
    }
}
