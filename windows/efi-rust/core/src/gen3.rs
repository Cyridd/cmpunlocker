// SPDX-License-Identifier: MIT
//! Opt-in volatile software fuse-shadow unlock for TU106 CMP 40HX
//! (PCIe Gen3 x16, RT/TTU cores, SM speed-select, and experimental display probe).
//!
//! Mirrors `linux/preboot/kernel/unlock.c` (`tu_unlock_gen3`) and
//! `linux/preboot/firmware/prepare.py` (`audit_payload`):
//! - Never writes `FUSE_WDATA` (`0x02100c`) or issues `CMD_WRITE`.
//! - Uses the four-gate Gen3 profile unless an eligible board opts into display.
//! - Resenses Row 0/1 with `DEBUGCTRL` bit 5 set (`0x20`) to clear
//!   `DISABLE_SW_OVERRIDE`, restores all non-masked shadows under
//!   `EN_SW_OVERRIDE = 1` (skipping `0xbadf*` and `0xffffffff`), returns SEC2
//!   and GSP to production mode (`SCP_CTL_STAT.DEBUG_MODE == 0`), clears the
//!   three Gen3 disable fuse shadows (`0x021250`, `0x02157c`, `0x021580`),
//!   enables `OPT_SM_TTU_EN` (`0x021168`), clears all seven
//!   `OPT_SM_SPEED_SELECT_*` shadows (`0x0217d4..0x0217ec`), applies Gen3
//!   XVE/XP_PL/XP3G policy, optionally runs the ASUS display probe,
//!   seeds `LnkCtl2.TLS = 3`, and closes the selected PLM gates.
use crate::{
    gen2::{self, Device, Io as Gen2Io, ReadIo as Gen2ReadIo},
    metadata::PAYLOAD_BYTES,
    options::has_load_option,
    sha256,
    state::{Control, Snapshot},
    transaction::reg,
};

pub mod display;
pub use display::{AuxPortProbe, DisplayProbeReport, DisplaySnapshot, DisplayStep};

pub const GATE_COUNT: usize = 7;
pub const FUSE_SHADOW_START: u32 = 0x0002_1100;
pub const FUSE_SHADOW_COUNT: usize = (0x0002_2000 - FUSE_SHADOW_START as usize) / 4;

pub const FUSE_CTRL: u32 = 0x0002_1000;
pub const FUSE_WDATA: u32 = 0x0002_100c;
pub const FUSE_EN_SW_OVERRIDE: u32 = 0x0002_1040;
pub const FUSE_DEBUGCTRL: u32 = 0x0002_1060;
pub const FUSE_OPT_DISABLE_GEN3_SPEED: u32 = 0x0002_1250;
pub const FUSE_OPT_SM_TTU_EN: u32 = 0x0002_1168;
pub const FUSE_OPT_PRIV_SEC_EN: u32 = 0x0002_1434;
pub const FUSE_OPT_PCIE_DEVIDA: u32 = 0x0002_14d8;
pub const FUSE_OPT_PCIE_DEVIDB: u32 = 0x0002_156c;
pub const FUSE_OPT_PCIE_BOOT_GEN23_DIS: u32 = 0x0002_157c;
pub const FUSE_OPT_PCIE_BOOT_GEN3_DIS: u32 = 0x0002_1580;
pub const FUSE_OPT_DEVID_SW_OVR_DIS: u32 = 0x0002_1584;
pub const FUSE_OPT_GSP_DEBUG_DIS: u32 = 0x0002_174c;
pub const FUSE_OPT_TPC_GPC0_DISABLE: u32 = 0x0002_1760;
pub const FUSE_OPT_TPC_GPC1_DISABLE: u32 = 0x0002_1764;
pub const FUSE_OPT_TPC_GPC2_DISABLE: u32 = 0x0002_1768;
pub const FUSE_OPT_TPC_GPC0_DEFECTIVE: u32 = 0x0002_15c8;
pub const FUSE_OPT_TPC_GPC1_DEFECTIVE: u32 = 0x0002_1508;
pub const FUSE_OPT_TPC_GPC2_DEFECTIVE: u32 = 0x0002_150c;
pub const FUSE_OPT_TPC_GPC0_DISABLE_CP: u32 = 0x0002_1230;
pub const FUSE_OPT_TPC_GPC1_DISABLE_CP: u32 = 0x0002_1504;
pub const FUSE_OPT_TPC_GPC2_DISABLE_CP: u32 = 0x0002_15f4;
pub const FUSE_CTRL_OPT_TPC_GPC0: u32 = 0x0002_1838;
pub const FUSE_STATUS_OPT_TPC_GPC0: u32 = 0x0002_1c38;
pub const FUSE_OPT_SM_SPEED_SELECT_START: u32 = 0x0002_17d4;
pub const FUSE_OPT_SM_SPEED_SELECT_COUNT: usize = 7;

pub const TU106_GPC_COUNT: usize = 3;
pub const TU106_TPC_PER_GPC: u32 = 6;
pub const TU106_TPC_MASK: u32 = (1 << TU106_TPC_PER_GPC) - 1;
pub const TU106_DEVIDA_RTX2060S: u32 = 0x1f06;
pub const TU106_DEVIDA_RTX2070: u32 = 0x1f07;

pub const XVE_ID: u32 = 0x0008_8000;

pub const FUSE_DEBUGCTRL_SENSE_ZERO: u32 = 0x20;
pub const FUSE_CTRL_CMD_SENSE_CTRL: u32 = 3;
pub const FUSE_CTRL_CMD_MASK: u32 = 3;
pub const FUSE_CTRL_STATE_MASK: u32 = 0x1f << 16;
pub const FUSE_CTRL_STATE_IDLE: u32 = 4 << 16;

pub const SEC2_SCP_CTL_STAT: u32 = 0x0084_0408;
pub const GSP_SCP_CTL_STAT: u32 = 0x0011_0408;
pub const SCP_CTL_STAT_DEBUG_MODE: u32 = 1 << 20;

pub const XVE_LINK_CAP: u32 = 0x0008_8084;
pub const XVE_LINK_CAP2: u32 = 0x0008_80a4;
pub const XVE_PRIV_MISC1: u32 = 0x0008_841c;
pub const XVE_VSEC_DEVICE: u32 = 0x0008_860c;
pub const XVE_VSEC_HIERARCHY: u32 = 0x0008_8610;
pub const XP_LINK_CFG0: u32 = 0x0008_c040;
pub const XP_PL_LINK_RATE: u32 = 0x0008_c1c0;
pub const XP_PL_CYA0: u32 = 0x0008_c2c0;
pub const XP3G_STATUS0: u32 = 0x0008_e100;
pub const XP3G_OVR0: u32 = 0x0008_e110;
pub const XP3G_VAL0: u32 = 0x0008_e120;

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub struct Gate {
    pub addr: u32,
    pub canonical_closed: u32,
    pub name: &'static str,
}

pub const DISPLAY_GATES: [Gate; GATE_COUNT] = [
    Gate {
        addr: 0x0002_10e0,
        canonical_closed: 0xffff_ff8f,
        name: "DEBUGCTRL_PLM",
    },
    Gate {
        addr: 0x0008_8ab4,
        canonical_closed: 0xffff_ff8f,
        name: "XVE_B_PLM",
    },
    Gate {
        addr: 0x0008_e1b0,
        canonical_closed: 0xffff_ff8f,
        name: "XP3G_PLM0",
    },
    Gate {
        addr: 0x0002_10dc,
        canonical_closed: 0xffff_ff8f,
        name: "FLOORSWEEP_PLM",
    },
    Gate {
        addr: 0x0000_e5c4,
        canonical_closed: 0xffff_ffcf,
        name: "PMGR_E5C4_PLM",
    },
    Gate {
        addr: 0x0000_e2b0,
        canonical_closed: 0xffff_ffcc,
        name: "PMGR_E2B0_PLM",
    },
    Gate {
        addr: 0x0000_e2b4,
        canonical_closed: 0xffff_ffcf,
        name: "PMGR_E2B4_PLM",
    },
];

/// Exact SHA-256 of the 7-gate display-probe payload (3 PCIe/Gen3 + 4 display gates).
pub const DISPLAY_PAYLOAD_SHA256: [u8; 32] = [
    0x15, 0xe7, 0x2e, 0x1a, 0xcb, 0x21, 0x2e, 0x7c, 0xab, 0x73, 0xb1, 0xdb, 0xaa, 0x68, 0x1f, 0xe7,
    0xf8, 0x61, 0x97, 0xd6, 0xeb, 0x93, 0xdf, 0x9a, 0x1c, 0xf3, 0x42, 0x08, 0xe1, 0xda, 0xb3, 0xd1,
];

// Preserve the order and digest of the original four-gate FULL image.
pub const GATES: [Gate; 4] = [
    DISPLAY_GATES[0],
    DISPLAY_GATES[3],
    DISPLAY_GATES[1],
    DISPLAY_GATES[2],
];
pub const GEN3_PAYLOAD_SHA256: [u8; 32] = [
    0xa5, 0xd1, 0xba, 0xaf, 0xc8, 0x02, 0x87, 0xaa, 0x6e, 0xc1, 0x3e, 0xa3, 0xfe, 0x8c, 0xf8, 0xa7,
    0x6b, 0x1b, 0x5b, 0x7d, 0x0f, 0xc5, 0x04, 0x90, 0x9c, 0xf7, 0x79, 0x14, 0x26, 0xc7, 0x08, 0x78,
];

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum Profile {
    Standard,
    AsusDisplay,
    AsusDisplay2060S,
    AsusDisplay2070,
}

impl Profile {
    pub fn select(display: bool, devid_swap: bool, targets: usize, subsystem: u32) -> Self {
        display_profile(&[], display.then_some(Self::AsusDisplay), devid_swap)
            .on_board(targets, subsystem)
    }

    pub fn on_board(self, targets: usize, subsystem: u32) -> Self {
        if targets == 1 && subsystem == 0x8804_1043 {
            self
        } else {
            Self::Standard
        }
    }

    pub fn expected_swap(self) -> Option<(u32, u32)> {
        match self {
            Self::AsusDisplay2060S => Some((TU106_DEVIDA_RTX2060S, 34)),
            Self::AsusDisplay2070 => Some((TU106_DEVIDA_RTX2070, 36)),
            _ => None,
        }
    }

    pub fn gates(self) -> &'static [Gate] {
        match self {
            Self::Standard => &GATES,
            _ => &DISPLAY_GATES,
        }
    }

    pub fn digest(self) -> [u8; 32] {
        match self {
            Self::Standard => GEN3_PAYLOAD_SHA256,
            _ => DISPLAY_PAYLOAD_SHA256,
        }
    }
}

pub fn display_file_policy(bytes: &[u8]) -> Option<bool> {
    match bytes {
        b"CMP40HX_DISPLAY_V1=1\n" => Some(true),
        b"CMP40HX_DISPLAY_V1=0\n" => Some(false),
        _ => None,
    }
}

pub fn display_requested(options: &[u8], policy: Option<bool>) -> bool {
    !has_load_option(options, "--no-display")
        && (policy == Some(true) || has_load_option(options, "--experimental-display"))
}

/// V1 and the legacy load option apply only to the original device ID.
/// V2 binds the Windows override to one particular post-swap driver instance.
pub fn display_policy(bytes: &[u8]) -> Option<Profile> {
    match bytes {
        b"CMP40HX_DISPLAY_V2=1F06\n" => Some(Profile::AsusDisplay2060S),
        b"CMP40HX_DISPLAY_V2=1F07\n" => Some(Profile::AsusDisplay2070),
        _ => display_file_policy(bytes).map(|enabled| {
            if enabled {
                Profile::AsusDisplay
            } else {
                Profile::Standard
            }
        }),
    }
}

pub fn display_profile(options: &[u8], policy: Option<Profile>, swap: bool) -> Profile {
    let requested = policy.unwrap_or(Profile::Standard);
    if requested.expected_swap().is_some() != swap
        || !display_requested(options, Some(requested != Profile::Standard))
    {
        return Profile::Standard;
    }
    if swap {
        requested
    } else {
        Profile::AsusDisplay
    }
}

const AUDIT_PREV_OFFSET: usize = 0xbc0c;
const AUDIT_TAIL_OFFSET: usize = 0xbc3c;
const AUDIT_TAIL_END: usize = 0xbcb0;
const AUDIT_BLOCK_STRIDE: usize = 0x30;
const AUDIT_PREV_BLOCK: [u32; 12] = [
    0xff, 0xcbd, 0x10aa, 0xcbd, 0, 0, 0, 0x84_03c4, 0xcbd, 0x1f89, 0, 0,
];
const AUDIT_TAIL: [u32; 29] = [
    0x0, 0xcbd, 0x10aa, 0x5ff, 0, 0, 0, 0x8e18, 0xc2, 0, 0, 0xcbd, 0xd27, 0, 0, 0, 0, 0, 0, 0,
    0xcbd, 0xcbd, 0, 0, 0, 0, 0xcbd, 0x1cdd, 0x7c43,
];

pub fn file_policy(bytes: &[u8]) -> Option<bool> {
    match bytes {
        b"CMP40HX_GEN3_V1=1\n" => Some(true),
        b"CMP40HX_GEN3_V1=0\n" => Some(false),
        _ => None,
    }
}

pub fn requested(options: &[u8], file_policy: Option<bool>) -> bool {
    if has_load_option(options, "nogen3") || has_load_option(options, "--no-gen3") {
        return false;
    }
    if has_load_option(options, "--experimental-gen3") {
        return true;
    }
    file_policy.unwrap_or(true)
}

pub fn devid_file_policy(bytes: &[u8]) -> Option<bool> {
    match bytes {
        b"CMP40HX_DEVID_SWAP_V1=1\n" => Some(true),
        b"CMP40HX_DEVID_SWAP_V1=0\n" => Some(false),
        _ => None,
    }
}

pub fn devid_swap_requested(options: &[u8], file_policy: Option<bool>) -> bool {
    if has_load_option(options, "nodevid-swap") || has_load_option(options, "--no-devid-swap") {
        return false;
    }
    if has_load_option(options, "devid-swap") || has_load_option(options, "--devid-swap") {
        return true;
    }
    file_policy.unwrap_or(false)
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum PayloadError {
    HandshakeMismatch,
    TailMismatch,
    DigestMismatch,
}

fn read_u32_le(buf: &[u8], offset: usize) -> u32 {
    u32::from_le_bytes([
        buf[offset],
        buf[offset + 1],
        buf[offset + 2],
        buf[offset + 3],
    ])
}

fn write_u32_le(buf: &mut [u8], offset: usize, value: u32) {
    buf[offset..offset + 4].copy_from_slice(&value.to_le_bytes());
}

/// Derive the selected Gen3 payload in-place from the validated stock
/// FULL payload and verify its exact SHA-256 digest before DMA staging.
pub fn apply_gate_payload(
    profile: Profile,
    buf: &mut [u8; PAYLOAD_BYTES],
) -> Result<(), PayloadError> {
    for (index, &expected) in AUDIT_PREV_BLOCK.iter().enumerate() {
        if read_u32_le(buf, AUDIT_PREV_OFFSET + index * 4) != expected {
            return Err(PayloadError::HandshakeMismatch);
        }
    }
    for (index, &expected) in AUDIT_TAIL.iter().enumerate() {
        if read_u32_le(buf, AUDIT_TAIL_OFFSET + index * 4) != expected {
            return Err(PayloadError::TailMismatch);
        }
    }
    let mut tail = [0u8; AUDIT_TAIL_END - AUDIT_TAIL_OFFSET];
    tail.copy_from_slice(&buf[AUDIT_TAIL_OFFSET..AUDIT_TAIL_END]);

    let mut offset = AUDIT_TAIL_OFFSET;
    for gate in profile.gates() {
        let block = [
            0xffff_ffffu32,
            0xcbd,
            0x10aa,
            0xcbd,
            0,
            0,
            0,
            gate.addr,
            0xcbd,
            0x1f89,
            0,
            0,
        ];
        for (index, word) in block.into_iter().enumerate() {
            write_u32_le(buf, offset + index * 4, word);
        }
        offset += AUDIT_BLOCK_STRIDE;
    }
    buf[offset..offset + tail.len()].copy_from_slice(&tail);

    if sha256::digest(buf) != profile.digest() {
        return Err(PayloadError::DigestMismatch);
    }
    Ok(())
}

pub fn poison(v: u32) -> bool {
    (v & 0xffff_0000) == 0xbadf_0000
}

pub fn bad(v: u32) -> bool {
    v == u32::MAX || poison(v)
}

pub fn gate_open(v: u32) -> bool {
    !poison(v) && (v & 0x10) != 0
}

pub fn gate_closed(v: u32) -> bool {
    v != u32::MAX && !poison(v) && (v & 0x10) == 0
}

pub fn bar_ready(boot0: u32) -> bool {
    !bad(boot0) && ((boot0 >> 20) & 0x1ff) == 0x166
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub struct GateSnapshot {
    pub profile: Profile,
    pub before: [u32; GATE_COUNT],
    pub restore: [u32; GATE_COUNT],
}

impl GateSnapshot {
    pub fn capture(profile: Profile, mut read: impl FnMut(u32) -> u32) -> Self {
        let mut before = [0u32; GATE_COUNT];
        let mut restore = [0u32; GATE_COUNT];
        for (index, gate) in profile.gates().iter().enumerate() {
            let v = read(gate.addr);
            before[index] = v;
            restore[index] = if gate_closed(v) {
                v
            } else {
                gate.canonical_closed
            };
        }
        Self {
            profile,
            before,
            restore,
        }
    }
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum GateRestoreStatus {
    Unchanged,
    Restored,
    RestoredPartial,
    Failed,
    Unexpected,
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub struct GateReport {
    pub before: u32,
    pub post: u32,
    pub restore: u32,
    pub after: u32,
    pub status: GateRestoreStatus,
}

pub trait MmioIo {
    fn read32(&mut self, offset: u32) -> u32;
    fn write32(&mut self, offset: u32, value: u32);
}

struct Gen2Mmio<'a, T>(&'a mut T);

impl<T: Gen2Io> MmioIo for Gen2Mmio<'_, T> {
    fn read32(&mut self, offset: u32) -> u32 {
        self.0.mmio_read(offset)
    }
    fn write32(&mut self, offset: u32, value: u32) {
        self.0.mmio_write(offset, value);
    }
}

pub fn restore_gates(
    io: &mut impl MmioIo,
    snapshot: &GateSnapshot,
) -> ([GateReport; GATE_COUNT], bool) {
    let mut reports = [GateReport {
        before: 0,
        post: 0,
        restore: 0,
        after: 0,
        status: GateRestoreStatus::Unchanged,
    }; GATE_COUNT];
    let mut all_ok = true;
    for (index, gate) in snapshot.profile.gates().iter().enumerate() {
        let before = snapshot.before[index];
        let restore = snapshot.restore[index];
        let got = io.read32(gate.addr);
        if got == restore || (got == before && !gate_open(got)) {
            reports[index] = GateReport {
                before,
                post: got,
                restore,
                after: got,
                status: GateRestoreStatus::Unchanged,
            };
            continue;
        }
        if gate_open(got) {
            io.write32(gate.addr, restore);
            let after = io.read32(gate.addr);
            let status = if after == restore || (poison(before) && poison(after)) {
                GateRestoreStatus::Restored
            } else if gate_closed(after) {
                GateRestoreStatus::RestoredPartial
            } else {
                all_ok = false;
                GateRestoreStatus::Failed
            };
            reports[index] = GateReport {
                before,
                post: got,
                restore,
                after,
                status,
            };
            continue;
        }
        all_ok = false;
        reports[index] = GateReport {
            before,
            post: got,
            restore,
            after: got,
            status: GateRestoreStatus::Unexpected,
        };
    }
    (reports, all_ok)
}

/// Best-effort error-path closure if Booter failed after opening PLM gates.
pub fn recover_gates(
    io: &mut impl MmioIo,
    snapshot: &GateSnapshot,
) -> Option<[GateReport; GATE_COUNT]> {
    if !bar_ready(io.read32(0)) {
        return None;
    }
    let (reports, _) = restore_gates(io, snapshot);
    Some(reports)
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum Error {
    Preflight,
    WdataNonZero,
    SenseFailed,
    SenseTimeout,
    ShadowVerify,
    PolicyUnreadable,
    GateRestore,
    CapabilityNotPersistent,
    NativeState,
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub struct Report {
    pub result: Result<(), Error>,
    pub shadows_restored: u32,
    pub en_sw: u32,
    pub disable_gen3: u32,
    pub boot_gen23_dis: u32,
    pub boot_gen3_dis: u32,
    pub sm_ttu_en: u32,
    pub sm_speed_select_or: u32,
    pub tpc_unlocked: u32,
    pub active_sms: u32,
    pub devid_swapped: bool,
    pub active_devid: u32,
    pub priv_sec_en: u32,
    pub gsp_dbg_dis: u32,
    pub sec2_scp: u32,
    pub gsp_scp: u32,
    pub wdata: u32,
    pub lcap: u32,
    pub lcap2: u32,
    pub vsec: u32,
    pub xp0: u32,
    pub gpu_tls_set: bool,
    pub port_tls_set: bool,
    pub gates: [GateReport; GATE_COUNT],
    pub display: DisplayProbeReport,
}

fn fuse_sense_ctrl(io: &mut impl Gen2Io) -> Result<(), Error> {
    if io.mmio_read(FUSE_WDATA) != 0 {
        return Err(Error::WdataNonZero);
    }
    io.mmio_write(FUSE_CTRL, FUSE_CTRL_CMD_SENSE_CTRL);
    for i in 0..5000u32 {
        let c = io.mmio_read(FUSE_CTRL);
        if bad(c) {
            io.mmio_write(FUSE_CTRL, 0);
            return Err(Error::SenseFailed);
        }
        if i > 5 && (c & FUSE_CTRL_STATE_MASK) == FUSE_CTRL_STATE_IDLE {
            io.mmio_write(FUSE_CTRL, 0);
            return if io.mmio_read(FUSE_WDATA) == 0 {
                Ok(())
            } else {
                Err(Error::WdataNonZero)
            };
        }
        io.delay_us(10);
    }
    io.mmio_write(FUSE_CTRL, 0);
    Err(Error::SenseTimeout)
}

fn pcie_cap_offset(io: &mut impl Gen2ReadIo, device: Device) -> Option<u8> {
    let cap_ptr = io.config_read(device, 0x34);
    if cap_ptr == u32::MAX {
        return None;
    }
    let mut offset = (cap_ptr & 0xff) as u8;
    let mut seen = 0u64;
    for _ in 0..48 {
        if offset == 0 {
            break;
        }
        if !(0x40..=0xfc).contains(&offset) || offset & 3 != 0 {
            return None;
        }
        let bit = 1u64 << (offset / 4);
        if seen & bit != 0 {
            return None;
        }
        seen |= bit;
        let header = io.config_read(device, offset);
        if header == u32::MAX {
            return None;
        }
        if (header & 0xff) == 0x10 {
            if offset > 0xcc || ((header >> 16) & 0xf) < 2 {
                return None;
            }
            return Some(offset);
        }
        offset = ((header >> 8) & 0xff) as u8;
    }
    None
}

fn seed_tls_gen3(io: &mut impl Gen2Io, device: Device, cap: u8, require_port_gen3: bool) -> bool {
    if require_port_gen3 {
        let lcap = io.config_read(device, cap + 0x0c);
        let lcap2 = io.config_read(device, cap + 0x2c);
        if lcap == u32::MAX || lcap2 == u32::MAX || (lcap & 0xf) < 3 || (lcap2 & 0x8) == 0 {
            return false;
        }
    }
    let ctl2_dw = io.config_read(device, cap + 0x30);
    if ctl2_dw == u32::MAX {
        return false;
    }
    let old = ctl2_dw as u16;
    if old & 0x410 != 0 {
        return false;
    }
    let wanted = (old & !0xf) | 3;
    if (old & 0xf) == 3 {
        return true;
    }
    io.config_write16(device, cap + 0x30, wanted)
}

fn check_native_full(io: &mut impl Gen2ReadIo) -> Result<(), Error> {
    if !bar_ready(io.mmio_read(0)) {
        return Err(Error::NativeState);
    }
    let snapshot = Snapshot {
        ss0: io.mmio_read(reg::SS0),
        ss1: io.mmio_read(reg::SS1),
        wpr2_hi: io.mmio_read(reg::WPR_HI),
        wpr2_lo: io.mmio_read(reg::WPR_LO),
        sec2_cpu: io.mmio_read(reg::SEC2 + reg::CPU),
        mailbox0: io.mmio_read(reg::SEC2 + reg::MBOX0),
        feat_plm: io.mmio_read(reg::FEAT_PLM),
    };
    snapshot
        .check_booter_completion(Control::Full)
        .map_err(|_| Error::NativeState)?;
    let gsp = io.mmio_read(reg::GSP + reg::CPU);
    if bad(gsp) || (gsp & 0x10) == 0 {
        return Err(Error::NativeState);
    }
    Ok(())
}

/// Execute the volatile software PCIe Gen3, RT/TTU, SM speed-select,
/// non-defective TPC (+2 SM), optional PCI Device ID swap, and experimental
/// display-output probe after native FULL compute completion. Always closes
/// gates in the captured profile.
pub fn run(
    io: &mut impl Gen2Io,
    snapshot: &GateSnapshot,
    shadows: &mut [u32; FUSE_SHADOW_COUNT],
    devid_swap: bool,
) -> Report {
    let mut report = Report {
        result: Ok(()),
        shadows_restored: 0,
        en_sw: 0,
        disable_gen3: 0,
        boot_gen23_dis: 0,
        boot_gen3_dis: 0,
        sm_ttu_en: 0,
        sm_speed_select_or: 0,
        tpc_unlocked: 0,
        active_sms: 0,
        devid_swapped: false,
        active_devid: 0,
        priv_sec_en: 0,
        gsp_dbg_dis: 0,
        sec2_scp: 0,
        gsp_scp: 0,
        wdata: 0,
        lcap: 0,
        lcap2: 0,
        vsec: 0,
        xp0: 0,
        gpu_tls_set: false,
        port_tls_set: false,
        gates: [GateReport {
            before: 0,
            post: 0,
            restore: 0,
            after: 0,
            status: GateRestoreStatus::Unchanged,
        }; GATE_COUNT],
        display: DisplayProbeReport::default(),
    };

    let work_result = execute_body(io, shadows, devid_swap, snapshot.profile, &mut report);

    let (gates, gates_ok) = restore_gates(&mut Gen2Mmio(io), snapshot);
    report.gates = gates;
    if report.display.ran {
        report.display.post_gates = display::capture(io);
        report.display.wdata_end = io.mmio_read(FUSE_WDATA);
        if report.display.wdata_end != 0 {
            report.result = Err(Error::WdataNonZero);
            return report;
        }
    }

    if let Err(err) = work_result {
        report.result = Err(err);
        return report;
    }
    if !gates_ok {
        report.result = Err(Error::GateRestore);
        return report;
    }
    if report.display.ran {
        let expected = (report.active_devid << 16) | 0x10de;
        if io.mmio_read(XVE_ID) != expected || io.config_read(Device::Gpu, 0) != expected {
            report.result = Err(Error::ShadowVerify);
            return report;
        }
    }

    report.lcap = io.mmio_read(XVE_LINK_CAP);
    report.lcap2 = io.mmio_read(XVE_LINK_CAP2);
    report.vsec = io.mmio_read(XVE_VSEC_DEVICE);
    report.xp0 = io.mmio_read(XP3G_STATUS0);
    if bad(report.lcap) || bad(report.lcap2) || (report.lcap & 0xf) < 3 || (report.lcap2 & 0x8) == 0
    {
        report.result = Err(Error::CapabilityNotPersistent);
        return report;
    }
    if let Err(err) = check_native_full(io) {
        report.result = Err(err);
        return report;
    }
    if report.display.clk_init_ran {
        display::prepare_j5(io, &mut report.display);
    }
    report.result = Ok(());
    report
}

fn execute_body(
    io: &mut impl Gen2Io,
    shadows: &mut [u32; FUSE_SHADOW_COUNT],
    devid_swap: bool,
    profile: Profile,
    report: &mut Report,
) -> Result<(), Error> {
    const TPC_REGS: [(u32, u32, u32, u32, u32); TU106_GPC_COUNT] = [
        (
            FUSE_OPT_TPC_GPC0_DISABLE,
            FUSE_OPT_TPC_GPC0_DEFECTIVE,
            FUSE_OPT_TPC_GPC0_DISABLE_CP,
            FUSE_CTRL_OPT_TPC_GPC0,
            FUSE_STATUS_OPT_TPC_GPC0,
        ),
        (
            FUSE_OPT_TPC_GPC1_DISABLE,
            FUSE_OPT_TPC_GPC1_DEFECTIVE,
            FUSE_OPT_TPC_GPC1_DISABLE_CP,
            FUSE_CTRL_OPT_TPC_GPC0 + 4,
            FUSE_STATUS_OPT_TPC_GPC0 + 4,
        ),
        (
            FUSE_OPT_TPC_GPC2_DISABLE,
            FUSE_OPT_TPC_GPC2_DEFECTIVE,
            FUSE_OPT_TPC_GPC2_DISABLE_CP,
            FUSE_CTRL_OPT_TPC_GPC0 + 8,
            FUSE_STATUS_OPT_TPC_GPC0 + 8,
        ),
    ];

    let ctrl = io.mmio_read(FUSE_CTRL);
    let orig_dbg = io.mmio_read(FUSE_DEBUGCTRL);
    let wdata = io.mmio_read(FUSE_WDATA);
    report.wdata = wdata;

    if !bar_ready(io.mmio_read(0))
        || (profile != Profile::Standard
            && (profile.expected_swap().is_some() != devid_swap
                || io.config_read(Device::Gpu, 0) != crate::pci::CMP40_ID))
        || !profile
            .gates()
            .iter()
            .all(|g| gate_open(io.mmio_read(g.addr)))
        || poison(ctrl)
        || (ctrl & FUSE_CTRL_STATE_MASK) != FUSE_CTRL_STATE_IDLE
        || (ctrl & FUSE_CTRL_CMD_MASK) != 0
        || poison(orig_dbg)
    {
        return Err(Error::Preflight);
    }
    if wdata != 0 {
        return Err(Error::WdataNonZero);
    }

    for (index, slot) in shadows.iter_mut().enumerate() {
        *slot = io.mmio_read(FUSE_SHADOW_START + (index as u32) * 4);
    }

    io.mmio_write(FUSE_DEBUGCTRL, orig_dbg | FUSE_DEBUGCTRL_SENSE_ZERO);
    let sense_res = fuse_sense_ctrl(io);
    io.mmio_write(FUSE_DEBUGCTRL, orig_dbg);
    sense_res?;

    io.mmio_write(FUSE_EN_SW_OVERRIDE, 1);
    let mut restored = 0u32;
    for (index, &pre) in shadows.iter().enumerate() {
        let off = FUSE_SHADOW_START + (index as u32) * 4;
        if off == FUSE_OPT_DISABLE_GEN3_SPEED
            || off == FUSE_OPT_PCIE_BOOT_GEN23_DIS
            || off == FUSE_OPT_PCIE_BOOT_GEN3_DIS
            || off == FUSE_OPT_SM_TTU_EN
            || off == FUSE_OPT_TPC_GPC0_DISABLE
            || off == FUSE_OPT_TPC_GPC1_DISABLE
            || off == FUSE_OPT_TPC_GPC2_DISABLE
            || (devid_swap
                && (off == FUSE_OPT_DEVID_SW_OVR_DIS
                    || off == FUSE_OPT_PCIE_DEVIDA
                    || off == FUSE_OPT_PCIE_DEVIDB))
            || (off >= FUSE_OPT_SM_SPEED_SELECT_START
                && off
                    < FUSE_OPT_SM_SPEED_SELECT_START + (FUSE_OPT_SM_SPEED_SELECT_COUNT as u32) * 4)
        {
            continue;
        }
        if poison(pre) || pre == u32::MAX {
            continue;
        }
        if io.mmio_read(off) != pre {
            io.mmio_write(off, pre);
            if io.mmio_read(off) == pre {
                restored += 1;
            }
        }
    }
    io.mmio_write(FUSE_OPT_DISABLE_GEN3_SPEED, 0);
    io.mmio_write(FUSE_OPT_PCIE_BOOT_GEN23_DIS, 0);
    io.mmio_write(FUSE_OPT_PCIE_BOOT_GEN3_DIS, 0);
    io.mmio_write(FUSE_OPT_SM_TTU_EN, 1);
    for index in 0..FUSE_OPT_SM_SPEED_SELECT_COUNT as u32 {
        io.mmio_write(FUSE_OPT_SM_SPEED_SELECT_START + index * 4, 0);
    }

    // Unlock only non-defective, non-CP-disabled TPCs across GPC0..2.
    let mut tpc_unlocked = 0u32;
    for &(opt_dis, defective, dis_cp, ctrl_off, _) in &TPC_REGS {
        let dis = io.mmio_read(opt_dis);
        let def = io.mmio_read(defective);
        let cp = io.mmio_read(dis_cp);
        if bad(dis) || bad(def) || bad(cp) {
            continue;
        }
        let safe = dis & (def | cp);
        if safe != dis {
            io.mmio_write(opt_dis, safe);
            io.mmio_write(ctrl_off, 0);
            tpc_unlocked += ((dis & !safe) & TU106_TPC_MASK).count_ones();
        }
    }
    io.delay_us(100);

    let mut active_tpcs = 0u32;
    for &(_, _, _, _, status_off) in &TPC_REGS {
        let st = io.mmio_read(status_off);
        if !bad(st) {
            active_tpcs += TU106_TPC_PER_GPC - (st & TU106_TPC_MASK).count_ones();
        }
    }
    let active_sms = active_tpcs * 2;
    report.tpc_unlocked = tpc_unlocked;
    report.active_sms = active_sms;

    let mut target_devida = 0u32;
    let mut target_devidb = 0u32;
    // Port discovery requires the stock CMP identity. Resolve the bridge
    // before the display swap changes PCI configuration space.
    let display_port = profile.expected_swap().map(|_| gen2::discover(io));
    if devid_swap {
        target_devida = if active_sms >= 36 {
            TU106_DEVIDA_RTX2070
        } else {
            TU106_DEVIDA_RTX2060S
        };
        target_devidb = target_devida + 0x40;
        io.mmio_write(FUSE_OPT_DEVID_SW_OVR_DIS, 0);
        io.mmio_write(FUSE_OPT_PCIE_DEVIDA, target_devida);
        io.mmio_write(FUSE_OPT_PCIE_DEVIDB, target_devidb);
        io.delay_us(50);
    }
    let xve_id = io.mmio_read(XVE_ID);
    if !bad(xve_id) {
        report.active_devid = xve_id >> 16;
    }
    report.devid_swapped = devid_swap;

    report.shadows_restored = restored;
    report.en_sw = io.mmio_read(FUSE_EN_SW_OVERRIDE);
    report.disable_gen3 = io.mmio_read(FUSE_OPT_DISABLE_GEN3_SPEED);
    report.boot_gen23_dis = io.mmio_read(FUSE_OPT_PCIE_BOOT_GEN23_DIS);
    report.boot_gen3_dis = io.mmio_read(FUSE_OPT_PCIE_BOOT_GEN3_DIS);
    report.sm_ttu_en = io.mmio_read(FUSE_OPT_SM_TTU_EN);
    let mut ss_or = 0u32;
    for index in 0..FUSE_OPT_SM_SPEED_SELECT_COUNT as u32 {
        ss_or |= io.mmio_read(FUSE_OPT_SM_SPEED_SELECT_START + index * 4);
    }
    report.sm_speed_select_or = ss_or;
    report.priv_sec_en = io.mmio_read(FUSE_OPT_PRIV_SEC_EN);
    report.gsp_dbg_dis = io.mmio_read(FUSE_OPT_GSP_DEBUG_DIS);
    report.sec2_scp = io.mmio_read(SEC2_SCP_CTL_STAT);
    report.gsp_scp = io.mmio_read(GSP_SCP_CTL_STAT);
    report.wdata = io.mmio_read(FUSE_WDATA);

    if report.wdata != 0 {
        return Err(Error::WdataNonZero);
    }
    if report.en_sw != 1
        || report.disable_gen3 != 0
        || report.boot_gen23_dis != 0
        || report.boot_gen3_dis != 0
        || report.sm_ttu_en != 1
        || report.sm_speed_select_or != 0
        || report.priv_sec_en != 1
        || report.gsp_dbg_dis != 1
        || bad(report.sec2_scp)
        || bad(report.gsp_scp)
        || (report.sec2_scp & SCP_CTL_STAT_DEBUG_MODE) != 0
        || (report.gsp_scp & SCP_CTL_STAT_DEBUG_MODE) != 0
        || (devid_swap
            && (io.mmio_read(FUSE_OPT_DEVID_SW_OVR_DIS) != 0
                || io.mmio_read(FUSE_OPT_PCIE_DEVIDA) != target_devida
                || io.mmio_read(FUSE_OPT_PCIE_DEVIDB) != target_devidb
                || xve_id != ((target_devida << 16) | 0x10de)))
    {
        return Err(Error::ShadowVerify);
    }

    // Experimental volatile display-output probe. This is intentionally after
    // fuse-shadow verification and before PCIe policy handoff; it never writes
    // FUSE_WDATA or issues a permanent fuse-programming command.
    let matching_swap = profile.expected_swap() == Some((report.active_devid, active_sms));
    if profile == Profile::AsusDisplay || matching_swap {
        if (!devid_swap && xve_id != crate::pci::CMP40_ID)
            || io.config_read(Device::Gpu, 0) != xve_id
        {
            return Err(Error::ShadowVerify);
        }
        if io.mmio_read(FUSE_WDATA) != 0 {
            return Err(Error::WdataNonZero);
        }
        display::run(io, &mut report.display)?;
    }

    let hier = io.mmio_read(XVE_VSEC_HIERARCHY);
    let cya = io.mmio_read(XP_PL_CYA0);
    let cfg = io.mmio_read(XP_LINK_CFG0);
    let pl = io.mmio_read(XP_PL_LINK_RATE);
    if bad(hier) || bad(cya) || bad(cfg) || bad(pl) {
        return Err(Error::PolicyUnreadable);
    }
    io.mmio_write(XVE_VSEC_HIERARCHY, (hier & !(1 << 12)) | 1);
    io.mmio_write(XVE_PRIV_MISC1, 0x60b4_ad00);
    io.mmio_write(XP3G_VAL0, 0x0000_0000);
    io.mmio_write(XP3G_OVR0, 0x0000_0001);
    io.mmio_write(XP_PL_CYA0, cya & !((1 << 2) | (1 << 3)));
    io.mmio_write(XP_LINK_CFG0, (cfg & !0x000c_0000) | 0x000c_0000);
    io.mmio_write(XP_PL_LINK_RATE, (pl & !0x0006_0000) | 0x0006_0000);
    io.delay_us(200);

    if let Some(gpu_cap) = pcie_cap_offset(io, Device::Gpu) {
        report.gpu_tls_set = seed_tls_gen3(io, Device::Gpu, gpu_cap, false);
    }
    if let Ok(port) = display_port.unwrap_or_else(|| gen2::discover(io)) {
        let port_dev = Device::Port(port.bridge);
        if let Some(port_cap) = pcie_cap_offset(io, port_dev) {
            report.port_tls_set = seed_tls_gen3(io, port_dev, port_cap, true);
        }
    }
    Ok(())
}
