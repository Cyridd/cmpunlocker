// SPDX-License-Identifier: MIT
//! Adapted from cat3399/cmp40hx-display-unlock (see windows/display/LICENSE).
//! Experimental volatile PDISP/UPHY/PMGR display-output probe for TU106.
//!
//! This mirrors the register-level research sequence supplied for ASUS
//! CMP 40HX boards with populated display connectors. It performs no OTP fuse
//! programming and never writes FUSE_WDATA. The MMIO writes are volatile and
//! are intended for early-boot experimentation only; they are not a general
//! display-enable implementation or a board-independent compatibility claim.

use super::bad;
use crate::gen2::{Io as Gen2Io, ReadIo as Gen2ReadIo};

pub const FUSE_PRIV2INTFC: u32 = 0x0002_1028;
pub const FUSE_OPT_PLM: u32 = 0x0002_10fc;
pub const FUSE_FLOORSWEEP_PLM: u32 = 0x0002_10dc;
pub const FUSE_OPT_SM_TTU_EN: u32 = 0x0002_1168;
pub const FUSE_OPT_SEC_UPHY_WR_SECURE: u32 = 0x0002_11a4;
pub const FUSE_OPT_DISPLAY_DISABLE_CP: u32 = 0x0002_124c;
pub const FUSE_OPT_TMDS_CAL_VALID: u32 = 0x0002_12b0;
pub const FUSE_OPT_HDMI_DISABLE: u32 = 0x0002_1318;
pub const FUSE_OPT_DISPLAY_DISABLE: u32 = 0x0002_137c;
pub const FUSE_OPT_DISP_HEAD_DISABLE: u32 = 0x0002_1418;
pub const FUSE_OPT_PCIE_DEVIDA: u32 = 0x0002_14d8;
pub const FUSE_OPT_DISP_MST_CLONE: u32 = 0x0002_14e4;
pub const FUSE_OPT_SEC_FS_WR_SECURE: u32 = 0x0002_1598;
pub const FUSE_OPT_DISPLAY_DEFECTIVE: u32 = 0x0002_15d8;
pub const FUSE_OPT_DEVID_SW_OVR_DIS: u32 = 0x0002_1584;
pub const FUSE_OPT_SEC_DISPPLL_WR_SECURE: u32 = 0x0002_1bf8;
pub const FUSE_CTRL_OPT_DISPLAY: u32 = 0x0002_1804;
pub const FUSE_CTRL_OPT_DISP_HEAD: u32 = 0x0002_1808;
pub const FUSE_STATUS_OPT_DISPLAY: u32 = 0x0002_1c04;
pub const FUSE_STATUS_OPT_DISP_HEAD: u32 = 0x0002_1c08;

pub const PMC_ENABLE: u32 = 0x0000_0200;
pub const PMC_ENABLE_PDISP: u32 = 1 << 30;
pub const PDISP_FE_CLASSES: u32 = 0x0061_0000;
pub const PDISP_FE_IP_VER: u32 = 0x0061_0018;
pub const PDISP_FE_HW_SYS_CAP: u32 = 0x0061_0060;
pub const PDISP_FE_HW_SYS_CAPB: u32 = 0x0061_0064;
pub const PDISP_FE_SW_SYS_CAP: u32 = 0x0064_0000;
pub const PDISP_CMGR_UPHY_CTL: u32 = 0x0061_171c;
pub const PDISP_CMGR_UPHY_SEC_PLM: u32 = 0x0061_1744;
pub const PDISP_CMGR_UPHY_SEC_PARAM: u32 = 0x0061_1748;
pub const PDISP_CMGR_UPHY_SEC_DATA: u32 = 0x0061_1750;
pub const PDISP_CMGR_UPHY_CFG_CTRL: u32 = 0x0061_1754;
pub const PDISP_CMGR_UPHY_CFG_STATUS: u32 = 0x0061_1758;
pub const PDISP_SOR0_CAP: u32 = 0x0061_c000;
pub const PDISP_SOR1_CAP: u32 = 0x0061_c800;
pub const PDISP_SOR2_CAP: u32 = 0x0061_d000;
pub const PDISP_SOR3_CAP: u32 = 0x0061_d800;

pub const PMGR_DP_AUX_COUNT: usize = 7;
pub const PMGR_DP_AUX_STRIDE: u32 = 80;
pub const PMGR_DP_AUXDATA_WRITE_W0_BASE: u32 = 0x0000_d930;
pub const PMGR_DP_AUXDATA_READ_W0_BASE: u32 = 0x0000_d940;
pub const PMGR_DP_AUXDATA_READ_W1_BASE: u32 = 0x0000_d944;
pub const PMGR_DP_AUXDATA_READ_W2_BASE: u32 = 0x0000_d948;
pub const PMGR_DP_AUXDATA_READ_W3_BASE: u32 = 0x0000_d94c;
pub const PMGR_DP_AUXADDR_BASE: u32 = 0x0000_d950;
pub const PMGR_DP_AUXCTL_BASE: u32 = 0x0000_d954;
pub const PMGR_DP_AUXSTAT_BASE: u32 = 0x0000_d958;
pub const PMGR_HPD_IRQ_CONFIG_BASE: u32 = 0x0000_d968;
pub const PMGR_DP_AUX_CONFIG_BASE: u32 = 0x0000_d96c;
pub const PMGR_HYBRID_PADCTL_BASE: u32 = 0x0000_d970;
pub const PMGR_HYBRID_SPARE_BASE: u32 = 0x0000_d97c;

// Exact Asus RTX 2070 (TU106) 66-write UPHY calibration sequence from ROM @ 0x7594.
const RTX_UPHY_CFG_SEQ: [u32; 66] = [
    0x8003_0000,
    0x8004_0000,
    0x8005_100c,
    0x8006_000a,
    0x8007_000f,
    0x8008_0030,
    0x8009_2001,
    0x800a_182b,
    0x800b_1829,
    0x800d_6454,
    0x800e_6454,
    0x8024_0710,
    0x8025_0710,
    0x8026_0710,
    0x8101_000f,
    0x8106_0301,
    0x8107_0101,
    0x8108_0112,
    0x810a_2215,
    0x810b_2215,
    0x810c_2222,
    0x810d_2222,
    0x8120_8000,
    0x8137_0022,
    0x8138_0022,
    0x814a_2001,
    0x814b_3001,
    0x8167_0633,
    0x8168_00b7,
    0x81e4_0120,
    0x81e5_0120,
    0x81e8_0002,
    0x81e9_0002,
    0x8203_0000,
    0x8204_0000,
    0x8205_1014,
    0x8206_1014,
    0x8207_1014,
    0x8208_0031,
    0x8209_20c1,
    0x820a_1841,
    0x820b_182b,
    0x820d_6454,
    0x820e_6454,
    0x8224_0620,
    0x8225_0620,
    0x8226_0620,
    0x8301_000f,
    0x8306_0133,
    0x8307_0130,
    0x830a_2207,
    0x830b_2214,
    0x830c_2221,
    0x830d_2232,
    0x830e_2400,
    0x8320_8000,
    0x8337_0022,
    0x8338_0022,
    0x834a_2001,
    0x834b_2001,
    0x8367_0633,
    0x8368_00b7,
    0x83e4_0120,
    0x83e5_0120,
    0x83e8_0002,
    0x83e9_0002,
];

#[derive(Clone, Copy, Debug, Default, Eq, PartialEq)]
pub struct DisplayStep {
    pub val: u32,
    pub val2: u32,
    pub stat_disp: u32,
    pub stat_head: u32,
    pub pdisp_cls: u32,
}

#[derive(Clone, Copy, Debug, Default, Eq, PartialEq)]
pub struct DisplaySnapshot {
    pub fs_plm: u32,
    pub opt_plm: u32,
    pub en_sw: u32,
    pub priv2intfc: u32,
    pub fs_wr_sec: u32,
    pub defective: u32,
    pub dis_cp: u32,
    pub dis: u32,
    pub head_dis: u32,
    pub hdmi_dis: u32,
    pub ctrl_disp: u32,
    pub ctrl_head: u32,
    pub stat_disp: u32,
    pub stat_head: u32,
    pub pmc: u32,
    pub pdisp_cls: u32,
    pub pdisp_ip: u32,
    pub pdisp_cap: u32,
    pub pdisp_capb: u32,
    pub sor0_cap: u32,
    pub ttu_en: u32,
    pub devid_ovr_dis: u32,
    pub devida: u32,
}

#[derive(Clone, Copy, Debug, Default, Eq, PartialEq)]
pub struct AuxPortProbe {
    pub stat_pre: u32,
    pub stat_post_hpd: u32,
    pub cfg_pre: u32,
    pub padctl_pre: u32,
    pub spare_pre: u32,
    pub dpcd_probed: bool,
    pub auxctl_post: u32,
    pub auxstat_post: u32,
    pub dpcd_w0: u32,
    pub dpcd_w1: u32,
}

#[derive(Clone, Copy, Debug, Default, Eq, PartialEq)]
pub struct J5Registers {
    pub hpd: u32,
    pub pad: u32,
    pub spare: u32,
    pub i2c3: u32,
}

#[derive(Clone, Copy, Debug, Default, Eq, PartialEq)]
pub enum J5Status {
    #[default]
    Skipped,
    Unreadable,
    HpdRoute,
    PadMode,
    PadPower,
    I2cRelease,
    Ready,
}

#[derive(Clone, Copy, Debug, Default, Eq, PartialEq)]
pub struct DisplayProbeReport {
    pub ran: bool,
    pub pre: DisplaySnapshot,
    pub s1_defective: DisplayStep,
    pub s2_dis_cp: DisplayStep,
    pub s3_dis: DisplayStep,
    pub s4_ctrl: DisplayStep,
    pub post_pmc: DisplaySnapshot,
    pub clk_init_ran: bool,
    pub j5_ready: bool,
    pub j5_status: J5Status,
    pub j5_before: J5Registers,
    pub j5_after: Option<J5Registers>,
    pub gpio_sense_mask: u32,
    pub gpio_hpd_raw: [u32; 4],
    pub gpio_in_cntl: [u32; 7],
    pub gpio_in_cntl_post: [u32; 7],
    pub claim_6254e8: u32,
    pub sw_sys_cap: u32,
    pub clk_e8d0: u32,
    pub uphy_ctl: u32,
    pub uphy_sec_data: u32,
    pub uphy_fuse_pre: u32,
    pub uphy_fuse_post: u32,
    pub uphy_plm: u32,
    pub uphy_param: u32,
    pub uphy_cfg_ctrl: u32,
    pub uphy_cfg_status: u32,
    pub disppll_sec_fuse: u32,
    pub tmds_cal_fuse: u32,
    pub mst_clone_fuse: u32,
    pub e1b8_pre: u32,
    pub e1b8_post: u32,
    pub e288_pre: u32,
    pub e288_post: u32,
    pub trim_132a00_pre: u32,
    pub trim_132a00_post: u32,
    pub chn_610630: u32,
    pub evt_611860_pre: u32,
    pub evt_611860_post: u32,
    pub e5c4_plm: u32,
    pub e5c8_pre: u32,
    pub e5c8_post: u32,
    pub sci_fbc_pre: u32,
    pub sci_fbc_post: u32,
    pub e2e0_pre: u32,
    pub e2e0_post: u32,
    pub e2e4_pre: u32,
    pub e2e4_post: u32,
    pub sci_hpd_pre: u32,
    pub sci_hpd_post: u32,
    pub aux3_ctl_cold: u32,
    pub sor_caps: [u32; 4],
    pub fuses_extra: [u32; 6],
    pub aux: [AuxPortProbe; PMGR_DP_AUX_COUNT],
    pub post_gates: DisplaySnapshot,
    pub wdata_end: u32,
}

pub fn capture(io: &mut impl Gen2ReadIo) -> DisplaySnapshot {
    DisplaySnapshot {
        fs_plm: io.mmio_read(FUSE_FLOORSWEEP_PLM),
        opt_plm: io.mmio_read(FUSE_OPT_PLM),
        en_sw: io.mmio_read(super::FUSE_EN_SW_OVERRIDE),
        priv2intfc: io.mmio_read(FUSE_PRIV2INTFC),
        fs_wr_sec: io.mmio_read(FUSE_OPT_SEC_FS_WR_SECURE),
        defective: io.mmio_read(FUSE_OPT_DISPLAY_DEFECTIVE),
        dis_cp: io.mmio_read(FUSE_OPT_DISPLAY_DISABLE_CP),
        dis: io.mmio_read(FUSE_OPT_DISPLAY_DISABLE),
        head_dis: io.mmio_read(FUSE_OPT_DISP_HEAD_DISABLE),
        hdmi_dis: io.mmio_read(FUSE_OPT_HDMI_DISABLE),
        ctrl_disp: io.mmio_read(FUSE_CTRL_OPT_DISPLAY),
        ctrl_head: io.mmio_read(FUSE_CTRL_OPT_DISP_HEAD),
        stat_disp: io.mmio_read(FUSE_STATUS_OPT_DISPLAY),
        stat_head: io.mmio_read(FUSE_STATUS_OPT_DISP_HEAD),
        pmc: io.mmio_read(PMC_ENABLE),
        pdisp_cls: io.mmio_read(PDISP_FE_CLASSES),
        pdisp_ip: io.mmio_read(PDISP_FE_IP_VER),
        pdisp_cap: io.mmio_read(PDISP_FE_HW_SYS_CAP),
        pdisp_capb: io.mmio_read(PDISP_FE_HW_SYS_CAPB),
        sor0_cap: io.mmio_read(PDISP_SOR0_CAP),
        ttu_en: io.mmio_read(FUSE_OPT_SM_TTU_EN),
        devid_ovr_dis: io.mmio_read(FUSE_OPT_DEVID_SW_OVR_DIS),
        devida: io.mmio_read(FUSE_OPT_PCIE_DEVIDA),
    }
}

fn restore_uphy(io: &mut impl Gen2Io, original: u32) -> Result<(), super::Error> {
    if original != 0 {
        io.mmio_write(FUSE_OPT_SEC_UPHY_WR_SECURE, original);
        io.delay_us(100);
    }
    if io.mmio_read(FUSE_OPT_SEC_UPHY_WR_SECURE) != original {
        return Err(super::Error::ShadowVerify);
    }
    Ok(())
}

pub(super) fn run(io: &mut impl Gen2Io, out: &mut DisplayProbeReport) -> Result<(), super::Error> {
    out.ran = true;
    out.pre = capture(io);
    out.uphy_fuse_pre = io.mmio_read(FUSE_OPT_SEC_UPHY_WR_SECURE);
    if bad(out.uphy_fuse_pre) {
        return Err(super::Error::ShadowVerify);
    }

    // Step 1: Clear OPT_DISPLAY_DEFECTIVE (0x215d8).
    io.mmio_write(FUSE_OPT_DISPLAY_DEFECTIVE, 0);
    io.delay_us(100);
    out.s1_defective = DisplayStep {
        val: io.mmio_read(FUSE_OPT_DISPLAY_DEFECTIVE),
        val2: 0,
        stat_disp: io.mmio_read(FUSE_STATUS_OPT_DISPLAY),
        stat_head: io.mmio_read(FUSE_STATUS_OPT_DISP_HEAD),
        pdisp_cls: io.mmio_read(PDISP_FE_CLASSES),
    };

    // Step 2: Clear OPT_DISPLAY_DISABLE_CP (0x2124c).
    io.mmio_write(FUSE_OPT_DISPLAY_DISABLE_CP, 0);
    io.delay_us(100);
    out.s2_dis_cp = DisplayStep {
        val: io.mmio_read(FUSE_OPT_DISPLAY_DISABLE_CP),
        val2: 0,
        stat_disp: io.mmio_read(FUSE_STATUS_OPT_DISPLAY),
        stat_head: io.mmio_read(FUSE_STATUS_OPT_DISP_HEAD),
        pdisp_cls: io.mmio_read(PDISP_FE_CLASSES),
    };

    // Step 3: Clear OPT_DISPLAY_DISABLE (0x2137c).
    io.mmio_write(FUSE_OPT_DISPLAY_DISABLE, 0);
    io.delay_us(100);
    out.s3_dis = DisplayStep {
        val: io.mmio_read(FUSE_OPT_DISPLAY_DISABLE),
        val2: 0,
        stat_disp: io.mmio_read(FUSE_STATUS_OPT_DISPLAY),
        stat_head: io.mmio_read(FUSE_STATUS_OPT_DISP_HEAD),
        pdisp_cls: io.mmio_read(PDISP_FE_CLASSES),
    };

    // Step 4: Clear CTRL_OPT_DISPLAY (0x21804) and CTRL_OPT_DISP_HEAD (0x21808).
    io.mmio_write(FUSE_CTRL_OPT_DISPLAY, 0);
    io.mmio_write(FUSE_CTRL_OPT_DISP_HEAD, 0);
    io.delay_us(100);
    out.s4_ctrl = DisplayStep {
        val: io.mmio_read(FUSE_CTRL_OPT_DISPLAY),
        val2: io.mmio_read(FUSE_CTRL_OPT_DISP_HEAD),
        stat_disp: io.mmio_read(FUSE_STATUS_OPT_DISPLAY),
        stat_head: io.mmio_read(FUSE_STATUS_OPT_DISP_HEAD),
        pdisp_cls: io.mmio_read(PDISP_FE_CLASSES),
    };

    // Step 4B: Temporarily clear the secure-UPHY shadow before PDISP reset.
    out.disppll_sec_fuse = io.mmio_read(FUSE_OPT_SEC_DISPPLL_WR_SECURE);
    out.tmds_cal_fuse = io.mmio_read(FUSE_OPT_TMDS_CAL_VALID);
    out.mst_clone_fuse = io.mmio_read(FUSE_OPT_DISP_MST_CLONE);
    if out.uphy_fuse_pre != 0 {
        io.mmio_write(FUSE_OPT_SEC_UPHY_WR_SECURE, 0);
        io.delay_us(100);
    }
    out.uphy_fuse_post = io.mmio_read(FUSE_OPT_SEC_UPHY_WR_SECURE);
    if out.uphy_fuse_post != 0 {
        restore_uphy(io, out.uphy_fuse_pre)?;
        return Err(super::Error::ShadowVerify);
    }

    // Step 4C: only the experimentally retained writable DEVINIT locations.
    // E1B8, E288 and 132A00 are deliberately read-only: writes were observed
    // to stall the PRI ring in the source investigation.
    out.aux3_ctl_cold = io.mmio_read(PMGR_DP_AUXCTL_BASE + 3 * PMGR_DP_AUX_STRIDE);
    out.e5c4_plm = io.mmio_read(0x0000_e5c4);
    out.e5c8_pre = io.mmio_read(0x0000_e5c8);
    out.sci_fbc_pre = io.mmio_read(0x0011_8fbc);
    out.e2e0_pre = io.mmio_read(0x0000_e2e0);
    out.e2e4_pre = io.mmio_read(0x0000_e2e4);
    out.sci_hpd_pre = io.mmio_read(0x0011_8e0c);
    out.e1b8_pre = io.mmio_read(0x0000_e1b8);
    out.e288_pre = io.mmio_read(0x0000_e288);
    out.trim_132a00_pre = io.mmio_read(0x0013_2a00);

    io.mmio_write(0x0000_e5c8, 0x0000_0001);
    io.mmio_write(0x0000_e2e0, 0xffff_ffff);
    io.mmio_write(0x0000_e2e4, 0xffff_ffff);
    io.mmio_write(0x0011_8fbc, 0x0000_0000);
    io.delay_us(500);
    out.e5c8_post = io.mmio_read(0x0000_e5c8);
    out.sci_fbc_post = io.mmio_read(0x0011_8fbc);
    out.e2e0_post = io.mmio_read(0x0000_e2e0);
    out.e2e4_post = io.mmio_read(0x0000_e2e4);
    out.sci_hpd_post = io.mmio_read(0x0011_8e0c);
    out.e1b8_post = io.mmio_read(0x0000_e1b8);
    out.e288_post = io.mmio_read(0x0000_e288);
    out.trim_132a00_post = io.mmio_read(0x0013_2a00);

    // Step 5: Pulse NV_PMC_ENABLE.PDISP (bit 30) to release/reset PDISP.
    let pmc0 = io.mmio_read(PMC_ENABLE);
    if !bad(pmc0) {
        io.mmio_write(PMC_ENABLE, pmc0 & !PMC_ENABLE_PDISP);
        io.delay_us(1000);
        io.mmio_write(PMC_ENABLE, pmc0 | PMC_ENABLE_PDISP);
        io.delay_us(2000);
    }
    out.post_pmc = capture(io);

    // Step 5B: replay the measured Asus RTX 2070 DispPLL + SW_SYS_CAP + UPHY init.
    if !bad(out.post_pmc.pdisp_cls) && out.post_pmc.pdisp_cls != 0 {
        out.clk_init_ran = true;
        io.mmio_write(0x0013_7270, 0x8710_0004);
        let r = io.mmio_read(0x0013_7180);
        io.mmio_write(0x0013_7180, (r & 0xdfff_fefc) | 0x2000_0003);
        for off in [0x0000_e9c0, 0x0000_e9c4, 0x0000_e9c8, 0x0000_e9cc] {
            io.mmio_write(off, 0x8710_0000);
        }
        for off in [0x0000_e900, 0x0000_e904, 0x0000_e908, 0x0000_e90c] {
            io.mmio_write(off, 0x2000_0000);
        }
        io.mmio_write(0x0000_ebc4, 0x8710_0000);
        for off in [0x0000_e940, 0x0000_e944, 0x0000_e948, 0x0000_e94c] {
            io.mmio_write(off, 0x2000_0000);
        }
        io.mmio_write(0x0000_e9a0, 0x2000_0000);
        io.mmio_write(0x0000_eac4, 0x8710_0001);
        io.mmio_write(0x0000_eac0, 0x2000_0000);
        let r = io.mmio_read(0x0000_eb80);
        io.mmio_write(0x0000_eb80, r & 0xffff_fffc);
        io.delay_us(5);
        io.mmio_write(0x0000_eb90, 0xf000_0000);
        let r = io.mmio_read(0x0000_eb8c);
        io.mmio_write(0x0000_eb8c, (r & 0xffff_f4ff) | 0x0000_0900);
        io.mmio_write(0x0000_eb84, 0x0001_2801);
        io.mmio_write(0x0000_eb98, 0x0000_0608);
        let r = io.mmio_read(0x0000_eb80);
        io.mmio_write(0x0000_eb80, (r & 0xffff_ffee) | 0x0000_0011);
        io.delay_us(64);
        let r = io.mmio_read(0x0000_eb80);
        io.mmio_write(0x0000_eb80, r & 0xffff_fff7);
        let r = io.mmio_read(0x0000_e8c0);
        io.mmio_write(0x0000_e8c0, (r & 0xffff_ffef) | 0x0000_0010);
        for _ in 0..500u32 {
            let st = io.mmio_read(0x0000_e8d0);
            out.clk_e8d0 = st;
            if (st & 0x10) == 0x10 {
                break;
            }
            io.delay_us(100);
        }

        // Copy hardware system capabilities to SW_SYS_CAP.
        for &(src, dst) in &[
            (0x0061_0060u32, 0x0064_0000u32),
            (0x0061_0064, 0x0064_0004),
            (0x0061_0068, 0x0064_0008),
            (0x0061_0070, 0x0064_000c),
        ] {
            let v = io.mmio_read(src);
            if !bad(v) {
                io.mmio_write(dst, v);
            }
        }
        for i in 0..4u32 {
            let v = io.mmio_read(0x0061_c000 + i * 0x800);
            if !bad(v) {
                io.mmio_write(0x0064_0144 + i * 8, v);
            }
            let h0 = io.mmio_read(0x0061_6140 + i * 0x800);
            if !bad(h0) {
                io.mmio_write(0x0064_0680 + i * 0x20, h0);
            }
            let h1 = io.mmio_read(0x0061_614c + i * 0x800);
            if !bad(h1) {
                io.mmio_write(0x0064_068c + i * 0x20, h1);
            }
        }
        for i in 0..8u32 {
            let w = io.mmio_read(0x0063_0104 + i * 0x800);
            if !bad(w) {
                io.mmio_write(0x0064_0784 + i * 0x20, w);
            }
        }
        let clm = io.mmio_read(0x0062_54e8);
        if !bad(clm) && (clm & 1) != 0 {
            io.mmio_write(0x0062_54e8, clm & !1u32);
            for _ in 0..500u32 {
                if (io.mmio_read(0x0062_54e8) & 2) == 0 {
                    break;
                }
                io.delay_us(10);
            }
        }
        out.chn_610630 = io.mmio_read(0x0061_0630);
        out.evt_611860_pre = io.mmio_read(0x0061_1860);
        out.evt_611860_post = out.evt_611860_pre;
        out.sw_sys_cap = io.mmio_read(PDISP_FE_SW_SYS_CAP);

        out.uphy_plm = io.mmio_read(PDISP_CMGR_UPHY_SEC_PLM);
        let r = io.mmio_read(PDISP_CMGR_UPHY_CTL);
        if !bad(r) {
            io.mmio_write(PDISP_CMGR_UPHY_CTL, (r & 0xffff_ff80) | 0x7f);
        }
        io.mmio_write(0x0061_c080, 0);
        io.mmio_write(0x0061_c084, 0);
        io.mmio_write(0x0061_c880, 0);
        io.mmio_write(0x0061_c884, 0);
        let r = io.mmio_read(PDISP_CMGR_UPHY_SEC_DATA);
        if !bad(r) {
            io.mmio_write(PDISP_CMGR_UPHY_SEC_DATA, (r & 0x1fff_ffff) | 0x2000_0000);
            for &val in &RTX_UPHY_CFG_SEQ {
                io.mmio_write(PDISP_CMGR_UPHY_SEC_DATA, val);
            }
            let r2 = io.mmio_read(PDISP_CMGR_UPHY_SEC_DATA);
            io.mmio_write(PDISP_CMGR_UPHY_SEC_DATA, (r2 & 0x1fff_ffff) | 0x4000_0000);
        }
        out.uphy_ctl = io.mmio_read(PDISP_CMGR_UPHY_CTL);
        out.uphy_sec_data = io.mmio_read(PDISP_CMGR_UPHY_SEC_DATA);
        out.uphy_param = io.mmio_read(PDISP_CMGR_UPHY_SEC_PARAM);
        out.uphy_cfg_ctrl = io.mmio_read(PDISP_CMGR_UPHY_CFG_CTRL);
        out.uphy_cfg_status = io.mmio_read(PDISP_CMGR_UPHY_CFG_STATUS);
    }

    restore_uphy(io, out.uphy_fuse_pre)?;
    if !out.clk_init_ran {
        return Ok(());
    }

    // Step 5C: sample GPIO and route the ASUS RTX 2070 HPD inputs.
    let mut gmask = 0u32;
    for line in 0..32u32 {
        let v = io.mmio_read(0x0000_d610 + line * 4);
        if !bad(v) && ((v >> 14) & 1) != 0 {
            gmask |= 1u32 << line;
        }
    }
    out.gpio_sense_mask = gmask;
    out.gpio_hpd_raw = [
        io.mmio_read(0x0000_d610 + 14 * 4),
        io.mmio_read(0x0000_d610 + 17 * 4),
        io.mmio_read(0x0000_d610 + 18 * 4),
        io.mmio_read(0x0000_d610 + 27 * 4),
    ];
    for (idx, value) in out.gpio_in_cntl.iter_mut().enumerate() {
        *value = io.mmio_read(0x0000_d740 + (idx as u32) * 4);
    }
    for (i, port) in out.aux.iter_mut().enumerate() {
        let stride = (i as u32) * PMGR_DP_AUX_STRIDE;
        port.stat_pre = io.mmio_read(PMGR_DP_AUXSTAT_BASE + stride);
    }

    // DCB v4.1 mapping: IN3/4/5 -> GPIO27/17/18, active-low HPD.
    io.mmio_write(0x0000_d748, 0x0000_011b);
    io.mmio_write(0x0000_d74c, 0x0000_0111);
    io.mmio_write(0x0000_d750, 0x0000_0112);
    io.delay_us(2000);
    for (idx, value) in out.gpio_in_cntl_post.iter_mut().enumerate() {
        *value = io.mmio_read(0x0000_d740 + (idx as u32) * 4);
    }

    out.claim_6254e8 = io.mmio_read(0x0062_54e8);
    out.sor_caps = [
        io.mmio_read(PDISP_SOR0_CAP),
        io.mmio_read(PDISP_SOR1_CAP),
        io.mmio_read(PDISP_SOR2_CAP),
        io.mmio_read(PDISP_SOR3_CAP),
    ];
    out.fuses_extra = [
        io.mmio_read(0x0002_12fc),
        io.mmio_read(0x0002_163c),
        io.mmio_read(0x0002_16f4),
        io.mmio_read(0x0002_13f4),
        io.mmio_read(0x0002_167c),
        io.mmio_read(0x0002_12a4),
    ];

    // Probe AUX0..6 using the Turing semaphore + reset + TRANSACTREQ sequence.
    for (i, port) in out.aux.iter_mut().enumerate() {
        let stride = (i as u32) * PMGR_DP_AUX_STRIDE;
        let stat_addr = PMGR_DP_AUXSTAT_BASE + stride;
        let hpd_irq_addr = PMGR_HPD_IRQ_CONFIG_BASE + stride;
        let pad_addr = PMGR_HYBRID_PADCTL_BASE + stride;
        let spare_addr = PMGR_HYBRID_SPARE_BASE + stride;
        let ctl_addr = PMGR_DP_AUXCTL_BASE + stride;
        let addr_reg = PMGR_DP_AUXADDR_BASE + stride;

        let stat_hpd = io.mmio_read(stat_addr);
        let cfg = io.mmio_read(hpd_irq_addr);
        let pad = io.mmio_read(pad_addr);
        let spare = io.mmio_read(spare_addr);
        port.stat_post_hpd = stat_hpd;
        port.cfg_pre = cfg;
        port.padctl_pre = pad;
        port.spare_pre = spare;

        if !bad(stat_hpd) && !bad(pad) && !bad(spare) {
            // Power up hybrid pad; AUX mode; AUX input receiver enabled.
            io.mmio_write(spare_addr, spare & !1u32);
            io.mmio_write(pad_addr, (pad & !0x0000_c001u32) | 2u32);
            // Disable automatic DPCD read before starting a manual AUX transfer.
            if !bad(cfg) {
                io.mmio_write(hpd_irq_addr, (cfg & !0x0001_ffffu32) | 0x0000_00fa);
            }
            for _ in 0..200u32 {
                let s = io.mmio_read(stat_addr);
                if bad(s) || (s & 0x00f0_0000) == 0 {
                    break;
                }
                io.delay_us(100);
            }
            io.delay_us(500);

            // Acquire AUXCTL semaphore (SEMA_REQUEST bit 20, SEMA_GRANT bits 26:24).
            let ctl0 = io.mmio_read(ctl_addr);
            if !bad(ctl0) {
                io.mmio_write(ctl_addr, (ctl0 & !0x0070_0000) | 0x0010_0000);
                for _ in 0..20u32 {
                    let g = (io.mmio_read(ctl_addr) >> 24) & 7;
                    if g == 1 {
                        break;
                    }
                    io.delay_us(50);
                }
            }

            // DPCD 0x0000..0x0003 read (AUXRD command 9, four-byte length).
            let ctl_cur = io.mmio_read(ctl_addr);
            if bad(ctl0) || bad(ctl_cur) || (ctl_cur >> 24) & 7 != 1 {
                if !bad(ctl0) && !bad(ctl_cur) {
                    io.mmio_write(ctl_addr, ctl_cur & !0x0070_0000);
                }
                continue;
            }
            port.dpcd_probed = true;
            let base_ctl: u32 = ((ctl_cur & !0x0071_f1ff) | 0x0010_0000) | (9u32 << 12) | 3u32;
            for _attempt in 0..3u32 {
                io.mmio_write(stat_addr, 0x0000_0f00);
                io.mmio_write(addr_reg, 0x0000_0000);
                io.mmio_write(ctl_addr, base_ctl | 0x8000_0000);
                io.mmio_write(ctl_addr, base_ctl);
                io.delay_us(400);
                io.mmio_write(ctl_addr, base_ctl | 0x0001_0000);
                for _ in 0..400u32 {
                    let c = io.mmio_read(ctl_addr);
                    port.auxctl_post = c;
                    if bad(c) || (c & 0x0001_0000) == 0 {
                        break;
                    }
                    io.delay_us(100);
                }
                let st = io.mmio_read(stat_addr);
                port.auxstat_post = st;
                port.dpcd_w0 = io.mmio_read(PMGR_DP_AUXDATA_READ_W0_BASE + stride);
                if !bad(st) && (st & 0x0000_0f00) == 0 {
                    io.mmio_write(stat_addr, 0x0000_0f00);
                    io.mmio_write(addr_reg, 0x0000_0004);
                    io.mmio_write(ctl_addr, base_ctl | 0x8000_0000);
                    io.mmio_write(ctl_addr, base_ctl);
                    io.delay_us(400);
                    io.mmio_write(ctl_addr, base_ctl | 0x0001_0000);
                    for _ in 0..400u32 {
                        let c = io.mmio_read(ctl_addr);
                        if bad(c) || (c & 0x0001_0000) == 0 {
                            break;
                        }
                        io.delay_us(100);
                    }
                    port.dpcd_w1 = io.mmio_read(PMGR_DP_AUXDATA_READ_W0_BASE + stride);
                    break;
                }
                io.delay_us(1000);
            }

            // Release AUXCTL semaphore.
            let ctl_end = io.mmio_read(ctl_addr);
            if !bad(ctl_end) {
                io.mmio_write(ctl_addr, ctl_end & !0x0070_0000);
            }
        }
    }
    Ok(())
}

const HPD_A: u32 = 0xd740;
const HPD_A_GPIO14_INV: u32 = 0x10e;
const GPIO_INPUT_READ: u32 = 1 << 9;
const J5_PAD_I2C: u32 = 0xe3a1;
const I2C3_OVR: u32 = 0xd074;

impl J5Registers {
    fn read(io: &mut impl Gen2Io) -> Self {
        Self {
            hpd: io.mmio_read(HPD_A),
            pad: io.mmio_read(PMGR_HYBRID_PADCTL_BASE),
            spare: io.mmio_read(PMGR_HYBRID_SPARE_BASE),
            i2c3: io.mmio_read(I2C3_OVR),
        }
    }

    fn readable(self) -> bool {
        ![self.hpd, self.pad, self.spare, self.i2c3]
            .into_iter()
            .any(bad)
    }

    fn status(self) -> J5Status {
        // GPIO_INPUT_CNTL bit 9 varies with the sampled input. Check every
        // other bit, including the pin number, inversion and filter setting.
        if !self.readable() {
            J5Status::Unreadable
        } else if self.hpd & !GPIO_INPUT_READ != HPD_A_GPIO14_INV {
            J5Status::HpdRoute
        } else if self.pad != J5_PAD_I2C {
            J5Status::PadMode
        } else if self.spare & 1 != 0 {
            J5Status::PadPower
        } else if self.i2c3 & 3 != 3 {
            J5Status::I2cRelease
        } else {
            J5Status::Ready
        }
    }
}

// The AUX probe leaves pad 0 in DP mode. J5 needs the I2C3 bus idle for EDID.
pub(super) fn prepare_j5(io: &mut impl Gen2Io, out: &mut DisplayProbeReport) {
    out.j5_before = J5Registers::read(io);
    if !out.j5_before.readable() {
        out.j5_status = J5Status::Unreadable;
        return;
    }
    io.mmio_write(HPD_A, HPD_A_GPIO14_INV);
    io.mmio_write(PMGR_HYBRID_SPARE_BASE, out.j5_before.spare & !1);
    io.mmio_write(PMGR_HYBRID_PADCTL_BASE, J5_PAD_I2C);
    io.mmio_write(I2C3_OVR, 3);
    let after = J5Registers::read(io);
    out.j5_after = Some(after);
    out.j5_status = after.status();
    out.j5_ready = out.j5_status == J5Status::Ready;
}
