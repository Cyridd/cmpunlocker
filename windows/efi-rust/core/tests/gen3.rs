// SPDX-License-Identifier: MIT
use cmp40_efi_core::{
    gen2::{Device, Io, ReadIo},
    gen3::{self, Error, GateRestoreStatus, GateSnapshot, PayloadError, FUSE_SHADOW_COUNT, GATES},
    metadata::PAYLOAD_BYTES,
    pci::{Bdf, CMP40_ID},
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

        // Gates initially open after 3-gate Booter run.
        for gate in GATES {
            mmio.insert(gate.addr, 0xffff_ffff);
        }

        // Fuse controller in IDLE with FUSE_WDATA == 0.
        mmio.insert(gen3::FUSE_CTRL, gen3::FUSE_CTRL_STATE_IDLE);
        mmio.insert(gen3::FUSE_WDATA, 0);
        mmio.insert(gen3::FUSE_EN_SW_OVERRIDE, 0);
        mmio.insert(gen3::FUSE_DEBUGCTRL, 0);

        // Representative shadows:
        // - 8 restorable Row-0 security shadows
        mmio.insert(0x0002_1410, 1);
        mmio.insert(gen3::FUSE_OPT_PRIV_SEC_EN, 1);
        mmio.insert(0x0002_163c, 1);
        mmio.insert(gen3::FUSE_OPT_GSP_DEBUG_DIS, 1);
        // - PLM read-blocked shadow (poison)
        mmio.insert(0x0002_1178, 0xbadf_510c);
        // - Masked registers reading 0xffffffff before Row-0 zeroing
        for off in [0x0002_1210u32, 0x0002_1214, 0x0002_121c, 0x0002_1238] {
            mmio.insert(off, 0xffff_ffff);
        }
        // - Gen3 disable shadows initially 1
        mmio.insert(gen3::FUSE_OPT_DISABLE_GEN3_SPEED, 1);
        mmio.insert(gen3::FUSE_OPT_PCIE_BOOT_GEN23_DIS, 1);
        mmio.insert(gen3::FUSE_OPT_PCIE_BOOT_GEN3_DIS, 1);
        // - RT/TTU initially disabled (0), SM speed-select initially throttled (6)
        mmio.insert(gen3::FUSE_OPT_SM_TTU_EN, 0);
        for index in 0..gen3::FUSE_OPT_SM_SPEED_SELECT_COUNT as u32 {
            mmio.insert(gen3::FUSE_OPT_SM_SPEED_SELECT_START + index * 4, 6);
        }
        // - Non-defective GPC0.TPC0 disabled (34 SM stock -> 36 SM unlocked)
        mmio.insert(gen3::FUSE_OPT_TPC_GPC0_DISABLE, 1);
        mmio.insert(gen3::FUSE_OPT_TPC_GPC1_DISABLE, 0);
        mmio.insert(gen3::FUSE_OPT_TPC_GPC2_DISABLE, 0);
        mmio.insert(gen3::FUSE_OPT_TPC_GPC0_DEFECTIVE, 0);
        mmio.insert(gen3::FUSE_OPT_TPC_GPC1_DEFECTIVE, 0);
        mmio.insert(gen3::FUSE_OPT_TPC_GPC2_DEFECTIVE, 0);
        mmio.insert(gen3::FUSE_OPT_TPC_GPC0_DISABLE_CP, 0);
        mmio.insert(gen3::FUSE_OPT_TPC_GPC1_DISABLE_CP, 0);
        mmio.insert(gen3::FUSE_OPT_TPC_GPC2_DISABLE_CP, 0);
        mmio.insert(gen3::FUSE_STATUS_OPT_TPC_GPC0, 1);
        mmio.insert(gen3::FUSE_STATUS_OPT_TPC_GPC0 + 4, 0);
        mmio.insert(gen3::FUSE_STATUS_OPT_TPC_GPC0 + 8, 0);
        // - Stock CMP 40HX DEVIDA/B and SW override disable
        mmio.insert(gen3::FUSE_OPT_DEVID_SW_OVR_DIS, 1);
        mmio.insert(gen3::FUSE_OPT_PCIE_DEVIDA, 0x1f0b);
        mmio.insert(gen3::FUSE_OPT_PCIE_DEVIDB, 0x1f4b);
        mmio.insert(gen3::XVE_ID, CMP40_ID);

        mmio.insert(gen3::SEC2_SCP_CTL_STAT, 0x0000_0002);
        mmio.insert(gen3::GSP_SCP_CTL_STAT, 0x0000_0002);

        mmio.insert(gen3::XVE_VSEC_HIERARCHY, 0x0000_1000);
        mmio.insert(gen3::XVE_PRIV_MISC1, 0x0000_0000);
        mmio.insert(gen3::XP3G_VAL0, 0x0000_0001);
        mmio.insert(gen3::XP3G_OVR0, 0x0000_0000);
        mmio.insert(gen3::XP_PL_CYA0, 0x0000_000c);
        mmio.insert(gen3::XP_LINK_CFG0, 0x0004_0000);
        mmio.insert(gen3::XP_PL_LINK_RATE, 0x0002_0000);
        mmio.insert(gen3::XVE_LINK_CAP, 0x0045_3d01);
        mmio.insert(gen3::XVE_LINK_CAP2, 0x0000_0002);
        mmio.insert(gen3::XVE_VSEC_DEVICE, 0x0000_0000);
        mmio.insert(gen3::XP3G_STATUS0, 0x0000_0001);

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
            persist_lcap: true,
        }
    }

    fn update_scp(&mut self) {
        if self.force_debug_stuck {
            self.mmio
                .insert(gen3::SEC2_SCP_CTL_STAT, gen3::SCP_CTL_STAT_DEBUG_MODE | 2);
            return;
        }
        let sec2_dis = *self.mmio.get(&0x0002_163c).unwrap_or(&0);
        let gsp_dis = *self.mmio.get(&gen3::FUSE_OPT_GSP_DEBUG_DIS).unwrap_or(&0);
        let sec2_val = if sec2_dis == 1 {
            0x2
        } else {
            gen3::SCP_CTL_STAT_DEBUG_MODE | 0x2
        };
        let gsp_val = if gsp_dis == 1 {
            0x2
        } else {
            gen3::SCP_CTL_STAT_DEBUG_MODE | 0x2
        };
        self.mmio.insert(gen3::SEC2_SCP_CTL_STAT, sec2_val);
        self.mmio.insert(gen3::GSP_SCP_CTL_STAT, gsp_val);
    }

    fn update_link_caps(&mut self) {
        if !self.persist_lcap {
            return;
        }
        let en = *self.mmio.get(&gen3::FUSE_EN_SW_OVERRIDE).unwrap_or(&0);
        let g3 = *self
            .mmio
            .get(&gen3::FUSE_OPT_DISABLE_GEN3_SPEED)
            .unwrap_or(&1);
        let g23 = *self
            .mmio
            .get(&gen3::FUSE_OPT_PCIE_BOOT_GEN23_DIS)
            .unwrap_or(&1);
        let bg3 = *self
            .mmio
            .get(&gen3::FUSE_OPT_PCIE_BOOT_GEN3_DIS)
            .unwrap_or(&1);
        let misc = *self.mmio.get(&gen3::XVE_PRIV_MISC1).unwrap_or(&0);
        if en == 1 && g3 == 0 && g23 == 0 && bg3 == 0 && misc == 0x60b4_ad00 {
            self.mmio.insert(gen3::XVE_LINK_CAP, 0x0045_3d03);
            self.mmio.insert(gen3::XVE_LINK_CAP2, 0x0000_000e);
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
        if offset == gen3::FUSE_CTRL && self.sense_polls > 0 {
            self.sense_polls -= 1;
            if self.sense_polls == 0 && !self.sense_timeout {
                self.mmio
                    .insert(gen3::FUSE_CTRL, gen3::FUSE_CTRL_STATE_IDLE);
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
        if offset == gen3::FUSE_WDATA {
            self.wrote_wdata = true;
        }
        if offset == gen3::FUSE_CTRL && (value & gen3::FUSE_CTRL_CMD_MASK) == 2 {
            self.wrote_cmd_write = true;
        }
        if matches!(
            offset,
            0x0002_1210 | 0x0002_1214 | 0x0002_121c | 0x0002_1238
        ) && value == u32::MAX
        {
            self.wrote_masked_ff.push(offset);
        }
        if offset == gen3::FUSE_CTRL && value == gen3::FUSE_CTRL_CMD_SENSE_CTRL {
            let dbg = *self.mmio.get(&gen3::FUSE_DEBUGCTRL).unwrap_or(&0);
            if dbg & gen3::FUSE_DEBUGCTRL_SENSE_ZERO != 0 {
                // Row-0 zeroing clears security shadows and exposes real masked values.
                self.mmio.insert(0x0002_1410, 0);
                self.mmio.insert(gen3::FUSE_OPT_PRIV_SEC_EN, 0);
                self.mmio.insert(0x0002_163c, 0);
                self.mmio.insert(gen3::FUSE_OPT_GSP_DEBUG_DIS, 0);
                self.mmio.insert(0x0002_1210, 0x1234_5678);
                self.mmio.insert(0x0002_1214, 0x9abc_def0);
                self.mmio.insert(0x0002_121c, 0x0000_0042);
                self.mmio.insert(0x0002_1238, 0x0000_0001);
                self.update_scp();
            }
            self.sense_polls = if self.sense_timeout { 6000 } else { 8 };
            self.mmio.insert(gen3::FUSE_CTRL, 0x0001_0003);
            return;
        }
        self.mmio.insert(offset, value);
        if offset == gen3::FUSE_OPT_TPC_GPC0_DISABLE {
            self.mmio.insert(gen3::FUSE_STATUS_OPT_TPC_GPC0, value);
        } else if offset == gen3::FUSE_OPT_TPC_GPC1_DISABLE {
            self.mmio.insert(gen3::FUSE_STATUS_OPT_TPC_GPC0 + 4, value);
        } else if offset == gen3::FUSE_OPT_TPC_GPC2_DISABLE {
            self.mmio.insert(gen3::FUSE_STATUS_OPT_TPC_GPC0 + 8, value);
        } else if offset == gen3::FUSE_OPT_PCIE_DEVIDA {
            self.mmio.insert(gen3::XVE_ID, (value << 16) | 0x10de);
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
fn policy_parsing_and_optout_precedence() {
    assert_eq!(gen3::file_policy(b"CMP40HX_GEN3_V1=1\n"), Some(true));
    assert_eq!(gen3::file_policy(b"CMP40HX_GEN3_V1=0\n"), Some(false));
    assert_eq!(gen3::file_policy(b"CMP40HX_GEN3_V1=1\nextra"), None);
    assert_eq!(gen3::file_policy(b""), None);

    assert!(gen3::requested(&[], None));
    assert!(gen3::requested(&[], Some(true)));
    assert!(!gen3::requested(&[], Some(false)));
    assert!(gen3::requested(&utf16("--experimental-gen3"), Some(false)));
    assert!(!gen3::requested(
        &utf16("--experimental-gen3 nogen3"),
        Some(true)
    ));
    assert!(!gen3::requested(
        &utf16("--experimental-gen3 --no-gen3"),
        Some(true)
    ));
    assert!(!gen3::requested(&utf16("nogen3"), None));

    assert_eq!(
        gen3::devid_file_policy(b"CMP40HX_DEVID_SWAP_V1=1\n"),
        Some(true)
    );
    assert_eq!(
        gen3::devid_file_policy(b"CMP40HX_DEVID_SWAP_V1=0\n"),
        Some(false)
    );
    assert_eq!(gen3::devid_file_policy(b""), None);
    assert!(!gen3::devid_swap_requested(&[], None));
    assert!(gen3::devid_swap_requested(&[], Some(true)));
    assert!(!gen3::devid_swap_requested(&[], Some(false)));
    assert!(gen3::devid_swap_requested(
        &utf16("--devid-swap"),
        Some(false)
    ));
    assert!(!gen3::devid_swap_requested(
        &utf16("--devid-swap --no-devid-swap"),
        Some(true)
    ));
}

#[test]
fn four_gate_payload_matches_pinned_sha256_and_rejects_tampering() {
    let manifest_dir = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
    let payload_path = manifest_dir.join("../../tools/unlock40x/v67_payload.bin");
    let raw = std::fs::read(&payload_path).expect("v67_payload.bin must exist");
    let mut buf: [u8; PAYLOAD_BYTES] = raw.try_into().expect("exact 0xfa00 payload size");
    gen3::apply_gate_payload(&mut buf).expect("4-gate payload digest must match pinned hash");

    let mut tampered = buf;
    tampered[0xbc0c] ^= 1;
    assert_eq!(
        gen3::apply_gate_payload(&mut tampered),
        Err(PayloadError::HandshakeMismatch)
    );
}

#[test]
fn gen3_unlock_happy_path_restores_shadows_and_closes_gates() {
    let mut hw = FakeHardware::new();
    let snapshot = GateSnapshot {
        before: [0xffff_ff8f; gen3::GATE_COUNT],
        restore: [0xffff_ff8f; gen3::GATE_COUNT],
    };
    let mut shadows = [0u32; FUSE_SHADOW_COUNT];

    let report = gen3::run(&mut hw, &snapshot, &mut shadows, false);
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
    assert_eq!(*hw.mmio.get(&gen3::FUSE_OPT_TPC_GPC0_DISABLE).unwrap(), 0);
    assert_eq!(*hw.mmio.get(&gen3::FUSE_OPT_SM_TTU_EN).unwrap(), 1);
    for index in 0..gen3::FUSE_OPT_SM_SPEED_SELECT_COUNT as u32 {
        assert_eq!(
            *hw.mmio
                .get(&(gen3::FUSE_OPT_SM_SPEED_SELECT_START + index * 4))
                .unwrap(),
            0
        );
    }
    assert_eq!(report.priv_sec_en, 1);
    assert_eq!(report.gsp_dbg_dis, 1);
    assert_eq!(report.sec2_scp & gen3::SCP_CTL_STAT_DEBUG_MODE, 0);
    assert_eq!(report.gsp_scp & gen3::SCP_CTL_STAT_DEBUG_MODE, 0);
    assert!(report.gpu_tls_set);
    assert!(report.port_tls_set);
    assert_eq!(*hw.gpu_cfg.get(&(0x78 + 0x30)).unwrap() & 0xf, 3);
    assert_eq!(*hw.port_cfg.get(&(0x58 + 0x30)).unwrap() & 0xf, 3);
    assert_eq!(*hw.mmio.get(&gen3::FUSE_DEBUGCTRL).unwrap(), 0);
    for (index, gate) in GATES.iter().enumerate() {
        assert_eq!(report.gates[index].status, GateRestoreStatus::Restored);
        assert_eq!(*hw.mmio.get(&gate.addr).unwrap(), 0xffff_ff8f);
    }
    assert_eq!(report.lcap & 0xf, 3);
    assert_ne!(report.lcap2 & 0x8, 0);
}

#[test]
fn gen3_devid_swap_auto_selects_2070_for_36sm_and_2060s_for_defective_34sm() {
    let snapshot = GateSnapshot {
        before: [0xffff_ff8f; gen3::GATE_COUNT],
        restore: [0xffff_ff8f; gen3::GATE_COUNT],
    };
    let mut shadows = [0u32; FUSE_SHADOW_COUNT];

    // Healthy die: GPC0.TPC0 unlocked -> 36 SM -> RTX 2070 (0x1f07 / 0x1f47)
    let mut hw = FakeHardware::new();
    let report = gen3::run(&mut hw, &snapshot, &mut shadows, true);
    assert_eq!(report.result, Ok(()));
    assert_eq!(report.tpc_unlocked, 1);
    assert_eq!(report.active_sms, 36);
    assert!(report.devid_swapped);
    assert_eq!(report.active_devid, 0x1f07);
    assert_eq!(*hw.mmio.get(&gen3::FUSE_OPT_DEVID_SW_OVR_DIS).unwrap(), 0);
    assert_eq!(*hw.mmio.get(&gen3::FUSE_OPT_PCIE_DEVIDA).unwrap(), 0x1f07);
    assert_eq!(*hw.mmio.get(&gen3::FUSE_OPT_PCIE_DEVIDB).unwrap(), 0x1f47);

    // Defective die: GPC0.TPC1 marked defective -> kept disabled (34 SM) -> RTX 2060S (0x1f06 / 0x1f46)
    let mut hw_def = FakeHardware::new();
    hw_def.mmio.insert(gen3::FUSE_OPT_TPC_GPC0_DISABLE, 2);
    hw_def.mmio.insert(gen3::FUSE_OPT_TPC_GPC0_DEFECTIVE, 2);
    hw_def.mmio.insert(gen3::FUSE_OPT_TPC_GPC0_DISABLE_CP, 2);
    hw_def.mmio.insert(gen3::FUSE_STATUS_OPT_TPC_GPC0, 2);
    let report_def = gen3::run(&mut hw_def, &snapshot, &mut shadows, true);
    assert_eq!(report_def.result, Ok(()));
    assert_eq!(report_def.tpc_unlocked, 0);
    assert_eq!(report_def.active_sms, 34);
    assert!(report_def.devid_swapped);
    assert_eq!(report_def.active_devid, 0x1f06);
    assert_eq!(
        *hw_def.mmio.get(&gen3::FUSE_OPT_TPC_GPC0_DISABLE).unwrap(),
        2
    );
    assert_eq!(
        *hw_def.mmio.get(&gen3::FUSE_OPT_PCIE_DEVIDA).unwrap(),
        0x1f06
    );
    assert_eq!(
        *hw_def.mmio.get(&gen3::FUSE_OPT_PCIE_DEVIDB).unwrap(),
        0x1f46
    );
}

#[test]
fn gen3_unlock_closes_gates_on_sense_timeout_and_debug_failure() {
    let snapshot = GateSnapshot {
        before: [0xffff_ff8f; gen3::GATE_COUNT],
        restore: [0xffff_ff8f; gen3::GATE_COUNT],
    };

    let mut hw = FakeHardware::new();
    hw.sense_timeout = true;
    let mut shadows = [0u32; FUSE_SHADOW_COUNT];
    let report = gen3::run(&mut hw, &snapshot, &mut shadows, false);
    assert_eq!(report.result, Err(Error::SenseTimeout));
    assert_eq!(*hw.mmio.get(&gen3::FUSE_DEBUGCTRL).unwrap(), 0);
    for gate in GATES {
        assert_eq!(*hw.mmio.get(&gate.addr).unwrap(), 0xffff_ff8f);
    }

    let mut hw = FakeHardware::new();
    hw.force_debug_stuck = true;
    let report = gen3::run(&mut hw, &snapshot, &mut shadows, false);
    assert_eq!(report.result, Err(Error::ShadowVerify));
    for gate in GATES {
        assert_eq!(*hw.mmio.get(&gate.addr).unwrap(), 0xffff_ff8f);
    }
}

#[test]
fn gen3_unlock_refuses_nonzero_wdata_and_non_persistent_lcap() {
    let snapshot = GateSnapshot {
        before: [0xffff_ff8f; gen3::GATE_COUNT],
        restore: [0xffff_ff8f; gen3::GATE_COUNT],
    };
    let mut shadows = [0u32; FUSE_SHADOW_COUNT];

    let mut hw = FakeHardware::new();
    hw.mmio.insert(gen3::FUSE_WDATA, 1);
    let report = gen3::run(&mut hw, &snapshot, &mut shadows, false);
    assert_eq!(report.result, Err(Error::WdataNonZero));
    for gate in GATES {
        assert_eq!(*hw.mmio.get(&gate.addr).unwrap(), 0xffff_ff8f);
    }

    let mut hw = FakeHardware::new();
    hw.persist_lcap = false;
    let report = gen3::run(&mut hw, &snapshot, &mut shadows, false);
    assert_eq!(report.result, Err(Error::CapabilityNotPersistent));
    for gate in GATES {
        assert_eq!(*hw.mmio.get(&gate.addr).unwrap(), 0xffff_ff8f);
    }
}

#[test]
fn gen3_unlock_leaves_gen2_only_upstream_port_tls_untouched() {
    let mut hw = FakeHardware::new();
    hw.port_cfg.insert(0x58 + 0x0c, 0x0045_3d02); // Gen2 max
    hw.port_cfg.insert(0x58 + 0x2c, 0x0000_0006); // 2.5-5GT/s
    let snapshot = GateSnapshot {
        before: [0xffff_ff8f; gen3::GATE_COUNT],
        restore: [0xffff_ff8f; gen3::GATE_COUNT],
    };
    let mut shadows = [0u32; FUSE_SHADOW_COUNT];

    let report = gen3::run(&mut hw, &snapshot, &mut shadows, false);
    assert_eq!(report.result, Ok(()));
    assert!(report.gpu_tls_set);
    assert!(!report.port_tls_set);
    assert_eq!(*hw.port_cfg.get(&(0x58 + 0x30)).unwrap() & 0xf, 1);
}
