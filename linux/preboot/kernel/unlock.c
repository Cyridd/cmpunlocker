// SPDX-License-Identifier: GPL-2.0-only
/* TU106 experiment using the shared TU102/TU104/TU106 production Booter. */
#include <linux/aperture.h>
#include <linux/delay.h>
#include <linux/dma-mapping.h>
#include <linux/firmware.h>
#include <linux/io.h>
#include <linux/module.h>
#include <linux/pci.h>
#include <linux/slab.h>
#include <linux/timekeeping.h>

#include "boot.h"
#include "diagnostic.h"
#include "display.h"
#include "firmware.h"
#include "gfw_eval.h"
#include "layout.h"
#include "prep.h"
#include "unlock.h"
#include "vbios.h"

#define GSP_BASE 0x00110000u
#define GSP_FBIF 0x00110600u

#define SEC_BASE 0x00840000u
#define SEC_FBIF 0x00840600u
#define SEC_FALCON2 0x00841000u

#define TU_FEAT_PLM 0x00409650u
#define TU_FEAT_SS0 0x00409664u
#define TU_FEAT_SS1 0x0040966cu
#define TU_FEAT_READOUT 0x00409668u
#define TU_SS0_UNLOCK 0x88888888u
#define TU_SS1_UNLOCK 0x8u
#define TU_FEAT_PLM_STOCK 0xffffff8fu
#define TU_WPR2_LO_DOWN 0x1ffffe00u

#define BOOTER_FILE "cmp40-preboot/610.43.03/booter_load_tu102.bin"
#define UNLOAD_FILE "cmp40-preboot/610.43.03/booter_unload_tu102.bin"
#define V67_FILE "cmp40-preboot/610.43.03/v67-tu102-610.43.03.bin"
#define STOCK_HANDOFF_FILE "cmp40-preboot/610.43.03/v67-tu106-stock-handoff-610.43.03.bin"
#define LOCKED_CONTROL_FILE "cmp40-preboot/610.43.03/v67-tu106-locked-control-610.43.03.bin"
#define L3_AUDIT_FILE "cmp40-preboot/610.43.03/v67-tu106-l3-audit-610.43.03.bin"
#define DISPLAY_FILE "cmp40-preboot/610.43.03/v67-tu106-display-610.43.03.bin"
#define GSP_FILE "cmp40-preboot/610.43.03/gsp_tu10x.bin"
#define BOOT_FILE "cmp40-preboot/610.43.03/gsp_boot_tu102.bin"
#define BOOT_DESC_FILE "cmp40-preboot/610.43.03/gsp_boot_desc_tu102.bin"
#define SEC2_BL_FILE "cmp40-preboot/610.43.03/sec2_bl_tu102.bin"

#define TU_V67_SIZE 0xfa00u
#define TU_SEC2_BL_SIZE 768u

/* Read-only / reversible L3 audit: fuse controller and link register windows. */
#define FUSE_BASE 0x00021000u
#define FUSE_CTRL (FUSE_BASE + 0x000u)
#define FUSE_ADDR (FUSE_BASE + 0x004u)
#define FUSE_RDATA (FUSE_BASE + 0x008u)
#define FUSE_WDATA (FUSE_BASE + 0x00cu)
#define FUSE_PRIV2INTFC (FUSE_BASE + 0x028u)
#define FUSE_EN_SW_OVERRIDE (FUSE_BASE + 0x040u)
#define FUSE_IFF_RECORD (FUSE_BASE + 0x050u)
#define FUSE_21054 (FUSE_BASE + 0x054u)
#define FUSE_DEBUGCTRL (FUSE_BASE + 0x060u)
#define FUSE_21064 (FUSE_BASE + 0x064u)
#define FUSE_SPARE_ADDR_START (FUSE_BASE + 0x068u)
#define FUSE_SPARE_ENDIS_ADDR_START (FUSE_BASE + 0x06cu)
#define FUSE_EN_PROGRAM (FUSE_BASE + 0x078u)
#define FUSE_DIS_PROGRAM (FUSE_BASE + 0x07cu)
#define FUSE_STATUS_80 (FUSE_BASE + 0x080u)
#define FUSE_DISABLE_SW_OVERRIDE_STATUS (FUSE_BASE + 0x084u)
#define FUSE_STATUS_88 (FUSE_BASE + 0x088u)
#define FUSE_PLM_START (FUSE_BASE + 0x0d4u)
#define FUSE_PLM_END (FUSE_BASE + 0x0fcu)
#define FUSE_SHADOW_START (FUSE_BASE + 0x100u)
#define FUSE_SHADOW_COUNT ((0x00022000u - FUSE_SHADOW_START) / 4u)
#define FUSE_OPT_DBG_FEAT_SW_OVR_EN (FUSE_BASE + 0x148u)
#define FUSE_OPT_SM_TTU_EN (FUSE_BASE + 0x168u)
#define FUSE_OPT_DISABLE_GEN3_SPEED (FUSE_BASE + 0x250u)
#define FUSE_OPT_FEATURES_OVERRIDE_DISABLE (FUSE_BASE + 0x3f0u)
#define FUSE_OPT_PRIV_SEC_EN (FUSE_BASE + 0x434u)
#define FUSE_WDATA_WR_SECURE (FUSE_BASE + 0x48cu)
#define FUSE_OPT_PCIE_DEVIDA (FUSE_BASE + 0x4d8u)
#define FUSE_OPT_PCIE_MAGIC_D (FUSE_BASE + 0x520u)
#define FUSE_OPT_PCIE_DEVIDB (FUSE_BASE + 0x56cu)
#define FUSE_OPT_PCIE_BOOT_GEN23_DIS (FUSE_BASE + 0x57cu)
#define FUSE_OPT_PCIE_BOOT_GEN3_DIS (FUSE_BASE + 0x580u)
#define FUSE_OPT_DEVID_SW_OVR_DIS (FUSE_BASE + 0x584u)
#define FUSE_OPT_TPC_GPC0_DISABLE (FUSE_BASE + 0x760u)
#define FUSE_OPT_TPC_GPC1_DISABLE (FUSE_BASE + 0x764u)
#define FUSE_OPT_TPC_GPC2_DISABLE (FUSE_BASE + 0x768u)
#define FUSE_OPT_TPC_GPC0_DEFECTIVE (FUSE_BASE + 0x5c8u)
#define FUSE_OPT_TPC_GPC1_DEFECTIVE (FUSE_BASE + 0x508u)
#define FUSE_OPT_TPC_GPC2_DEFECTIVE (FUSE_BASE + 0x50cu)
#define FUSE_OPT_TPC_GPC0_DISABLE_CP (FUSE_BASE + 0x230u)
#define FUSE_OPT_TPC_GPC1_DISABLE_CP (FUSE_BASE + 0x504u)
#define FUSE_OPT_TPC_GPC2_DISABLE_CP (FUSE_BASE + 0x5f4u)
#define FUSE_CTRL_OPT_TPC_GPC0 (FUSE_BASE + 0x838u)
#define FUSE_STATUS_OPT_TPC_GPC0 (FUSE_BASE + 0xc38u)
#define TU106_GPC_COUNT 3u
#define TU106_TPC_PER_GPC 6u
#define TU106_TPC_MASK ((1u << TU106_TPC_PER_GPC) - 1u)
#define TU106_DEVIDA_RTX2060S 0x1f06u
#define TU106_DEVIDA_RTX2070 0x1f07u
#define FUSE_OPT_GSP_DEBUG_DIS (FUSE_BASE + 0x74cu)
#define FUSE_OPT_SM_SPEED_SELECT_START (FUSE_BASE + 0x7d4u)
#define FUSE_OPT_SM_SPEED_SELECT_COUNT 7u
#define FUSE_OPT_DEBUGCTRL_WR_SECURE (FUSE_BASE + 0xb7cu)
#define FUSE_OPT_DBG_SW_OVR_EN (FUSE_BASE + 0xe20u)
#define FUSE_DEBUGCTRL_RWL 2u
#define FUSE_DEBUGCTRL_SENSE_ZERO 0x20u
#define FUSE_CTRL_CMD_READ 1u
#define FUSE_CTRL_CMD_SENSE_CTRL 3u
#define FUSE_CTRL_CMD_MASK 3u
#define FUSE_CTRL_STATE_MASK (0x1fu << 16)
#define FUSE_CTRL_STATE_IDLE (4u << 16)
#define FUSE_RIR_ROWS 8u
#define SCP_CTL_STAT_DEBUG_MODE (1u << 20)

struct l3_audit_gate {
	u32 addr;
	u32 restore;
	const char *name;
};

#define CMP40_MAX_AUDIT_GATES 7u

/* Stock closures observed on TU106/TU10x boards; the payload opens each gate
 * to 0xffffffff and the host restores the saved or canonical closed value. */
static const struct l3_audit_gate l3_audit_gates[] = {
	{ 0x000210e0u, 0xffffff8fu, "DEBUGCTRL_PLM" },
	{ 0x000210dcu, 0xffffff8fu, "FLOORSWEEP_PLM" },
	{ 0x00088ab4u, 0xffffff8fu, "XVE_B_PLM" },
	{ 0x0008e1b0u, 0xffffff8fu, "XP3G_PLM0" },
};

/* 7-gate profile matching DISPLAY_GATES in windows/efi-rust/core/src/fuse.rs. */
static const struct l3_audit_gate display_gates[CMP40_MAX_AUDIT_GATES] = {
	{ 0x000210e0u, 0xffffff8fu, "DEBUGCTRL_PLM" },
	{ 0x00088ab4u, 0xffffff8fu, "XVE_B_PLM" },
	{ 0x0008e1b0u, 0xffffff8fu, "XP3G_PLM0" },
	{ 0x000210dcu, 0xffffff8fu, "FLOORSWEEP_PLM" },
	{ 0x0000e5c4u, 0xffffffcfu, "PMGR_E5C4_PLM" },
	{ 0x0000e2b0u, 0xffffffccu, "PMGR_E2B0_PLM" },
	{ 0x0000e2b4u, 0xffffffcfu, "PMGR_E2B4_PLM" },
};

/* Transient coherent-sysmem staging must not leak into the native driver. */
static const u32 tu_fbif_offsets[] = {
	GSP_FBIF + 0x24, GSP_FBIF + 4 * 4,
	SEC_FBIF + 0x24, SEC_FBIF, SEC_FBIF + 1 * 4, SEC_FBIF + 4 * 4,
};

struct tu_work {
	struct pci_dev *pdev;
	void __iomem *bar;
	resource_size_t bar_len;
	const struct firmware *booter_fw, *v67_fw, *gsp_fw, *boot_fw, *desc_fw, *bl_fw;
	const struct firmware *unload_fw;
	struct turing_unlock_span image_span;
	struct turing_unlock_booter_hdr hdr;
	struct turing_unlock_boot_desc boot_desc;
	struct turing_unlock_radix_plan radix;
	struct turing_unlock_layout_in layout_in;
	struct turing_unlock_layout_out layout;
	struct page_list { void *cpu; dma_addr_t dma; } *pages;
	u32 page_count, pages_allocated;
	void *booter_cpu, *v67_cpu, *meta_cpu, *boot_cpu;
	dma_addr_t booter_dma, v67_dma, meta_dma, boot_dma;
	void *fwsec_code_cpu, *fwsec_data_cpu;
	dma_addr_t fwsec_code_dma, fwsec_data_dma;
	u32 fwsec_code_size, fwsec_data_size;
	u64 *streaming_ptr, streaming_before, coherent_before;
	u16 original_cmd;
	bool cmd_valid, enabled, master;
	bool streaming_set, coherent_set;
	bool gsp_started, gsp_quiesced, sec_started, sec_quiesced;
	bool retained;
	bool stock_handoff;
	bool locked_control;
	bool l3_audit;
	bool gen3_unlock;
	bool devid_swap;
	bool display_unlock;
	bool audit_armed;
	const struct l3_audit_gate *gates;
	unsigned int gate_count;
	u32 audit_en_sw_before;
	u32 audit_before[CMP40_MAX_AUDIT_GATES];
	u32 audit_restore[CMP40_MAX_AUDIT_GATES];
	bool unload_before_down;
	bool unload_full_wpr;
	bool small_wpr_heap;
	u32 preserved_wpr_lo, preserved_wpr_hi;
	bool loader_fb_control;
	u64 loader_fb_addr;
	u64 loader_instance_addr, loader_payload_addr;
	bool loader_virtual_control;
	bool loader_native_fbif;
	bool loader_native_addresses;
	bool loader_native_physical;
	unsigned int loader_boundary;
	u32 expected_readout;
	u32 fbif_before[ARRAY_SIZE(tu_fbif_offsets)];
	u32 last_off, last_val;
};

static u32 rd(struct tu_work *w, u32 off)
{
	u32 v = readl(w->bar + off);

	w->last_off = off;
	w->last_val = v;
	return v;
}

static void wr(struct tu_work *w, u32 off, u32 val)
{
	w->last_off = off;
	w->last_val = val;
	writel(val, w->bar + off);
}

static bool bad(u32 v)
{
	return v == ~0u || (v & 0xffff0000u) == 0xbadf0000u;
}

static int poll(struct tu_work *w, u32 off, u32 mask, u32 expect, unsigned int us, bool fatal)
{
	ktime_t deadline = ktime_add_us(ktime_get(), us);

	for (;;) {
		u32 v = rd(w, off);

		if (bad(v))
			return GU_DIAG(-EIO);
		if ((v & mask) == expect)
			return 0;
		if (ktime_compare(ktime_get(), deadline) >= 0) {
			if (!fatal) {
				GU_NOTE("poll tolerated timeout: reg=%#x last=%#x want=%#x&%#x\n",
					off, v, expect, mask);
				return -ETIMEDOUT;
			}
			return GU_DIAG(-ETIMEDOUT);
		}
		usleep_range(50, 100);
	}
}

static bool audit_poison(u32 v)
{
	return (v & 0xffff0000u) == 0xbadf0000u;
}

static void audit_note_reg(struct tu_work *w, const char *name, u32 off)
{
	u32 v = rd(w, off);

	GU_NOTE("L3_AUDIT: %s reg=%#x value=%#x%s\n", name, off, v,
		audit_poison(v) ? " blocked" : "");
}

/* Strictly read-only fuse audit: only CMD_READ (1) is issued on FUSECTRL,
 * FUSEWDATA is never written and must remain zero, and DEBUGCTRL.RWL is
 * cleared before returning. */
static int audit_rir_read_row(struct tu_work *w, u32 row, u32 *out)
{
	int rc;

	if (rd(w, FUSE_WDATA) != 0)
		return -EPERM;
	wr(w, FUSE_ADDR, row);
	if (rd(w, FUSE_ADDR) != row)
		return -ERANGE;
	wr(w, FUSE_CTRL, FUSE_CTRL_CMD_READ);
	/* Give the controller time to leave IDLE before polling it. */
	udelay(5);
	rc = poll(w, FUSE_CTRL, FUSE_CTRL_STATE_MASK, FUSE_CTRL_STATE_IDLE,
		  200000, false);
	if (rc)
		return rc;
	*out = rd(w, FUSE_RDATA);
	if (rd(w, FUSE_WDATA) != 0)
		return -EPERM;
	return 0;
}

static void audit_fuse_rir(struct tu_work *w)
{
	u32 ctrl = rd(w, FUSE_CTRL);
	u32 addr = rd(w, FUSE_ADDR);
	u32 dbg = rd(w, FUSE_DEBUGCTRL);
	u32 wdata = rd(w, FUSE_WDATA);
	u32 first[FUSE_RIR_ROWS], second[FUSE_RIR_ROWS];
	u32 v;
	unsigned int row;
	bool pass_diff = false;
	int rc;

	GU_NOTE("L3_AUDIT: FUSE_PRE ctrl=%#x addr=%#x debug=%#x wdata=%#x en_prog=%#x dis_prog=%#x sw_ovr_dis=%#x\n",
		ctrl, addr, dbg, wdata, rd(w, FUSE_EN_PROGRAM),
		rd(w, FUSE_DIS_PROGRAM), rd(w, FUSE_DISABLE_SW_OVERRIDE_STATUS));
	if (audit_poison(ctrl) || (ctrl & FUSE_CTRL_STATE_MASK) != FUSE_CTRL_STATE_IDLE ||
	    (ctrl & FUSE_CTRL_CMD_MASK) != 0) {
		GU_NOTE("L3_AUDIT: RIR_READ_SKIPPED fuse_ctrl_busy ctrl=%#x\n", ctrl);
		return;
	}
	if (wdata != 0) {
		GU_NOTE("L3_AUDIT: RIR_READ_SKIPPED fusewdata_nonzero=%#x\n", wdata);
		return;
	}
	if (audit_poison(dbg)) {
		GU_NOTE("L3_AUDIT: RIR_READ_SKIPPED debugctrl_unreadable=%#x\n", dbg);
		return;
	}

	wr(w, FUSE_CTRL, 0);
	wr(w, FUSE_DEBUGCTRL, dbg | FUSE_DEBUGCTRL_RWL);
	v = rd(w, FUSE_DEBUGCTRL);
	if (!(v & FUSE_DEBUGCTRL_RWL)) {
		GU_NOTE("L3_AUDIT: RIR_RWL_BLOCKED debugctrl=%#x\n", v);
		goto restore;
	}
	GU_NOTE("L3_AUDIT: RIR_RWL_LATCHED debugctrl=%#x\n", v);

	for (row = 0; row < FUSE_RIR_ROWS; row++) {
		rc = audit_rir_read_row(w, row, &first[row]);
		if (rc) {
			GU_NOTE("L3_AUDIT: RIR_READ_FAILED pass=0 row=%u rc=%d ctrl=%#x\n",
				row, rc, rd(w, FUSE_CTRL));
			goto restore;
		}
		GU_NOTE("L3_AUDIT: RIR_ROW pass=0 row=%u value=%#x\n", row, first[row]);
	}
	for (row = FUSE_RIR_ROWS; row-- > 0;) {
		rc = audit_rir_read_row(w, row, &second[row]);
		if (rc) {
			GU_NOTE("L3_AUDIT: RIR_READ_FAILED pass=1 row=%u rc=%d ctrl=%#x\n",
				row, rc, rd(w, FUSE_CTRL));
			goto restore;
		}
		GU_NOTE("L3_AUDIT: RIR_ROW pass=1 row=%u value=%#x\n", row, second[row]);
	}
	for (row = 0; row < FUSE_RIR_ROWS; row++)
		if (first[row] != second[row])
			pass_diff = true;
	GU_NOTE("L3_AUDIT: RIR_PASS_DIFF pass_diff=%u\n", pass_diff);

restore:
	if (rd(w, FUSE_WDATA) != 0)
		GU_ERROR("L3_AUDIT: FUSEWDATA_CHANGED value=%#x\n", rd(w, FUSE_WDATA));
	v = rd(w, FUSE_DEBUGCTRL);
	if (!audit_poison(v) && (v & FUSE_DEBUGCTRL_RWL)) {
		wr(w, FUSE_DEBUGCTRL, v & ~FUSE_DEBUGCTRL_RWL);
		GU_NOTE("L3_AUDIT: DEBUGCTRL_RESTORED value=%#x\n", rd(w, FUSE_DEBUGCTRL));
	}
	wr(w, FUSE_CTRL, 0);
	if (!audit_poison(addr))
		wr(w, FUSE_ADDR, addr);
	GU_NOTE("L3_AUDIT: FUSE_POST ctrl=%#x addr=%#x debug=%#x wdata=%#x\n",
		rd(w, FUSE_CTRL), rd(w, FUSE_ADDR), rd(w, FUSE_DEBUGCTRL), rd(w, FUSE_WDATA));
}

static bool audit_looks_like_closed_plm(u32 v)
{
	u32 lo = v & 0xffu;

	if (audit_poison(v) || v == 0xffffffffu)
		return false;
	if ((v & 0xffffff00u) == 0xffffff00u &&
	    (lo == 0x8fu || lo == 0xcfu || lo == 0xefu || lo == 0xfcu || lo == 0x0fu || lo == 0x88u))
		return true;
	return lo == 0x8fu && (v & 0x0000ff00u) == 0x0000cb00u;
}

static void audit_scan_pcie_plms(struct tu_work *w)
{
	static const struct {
		u32 start;
		u32 end;
		const char *name;
	} ranges[] = {
		{ 0x00088000u, 0x00088ffcu, "XVE" },
		{ 0x0008c000u, 0x0008cffcu, "XP_PL" },
		{ 0x0008e000u, 0x0008effcu, "XP3G" },
	};
	unsigned int i, hits = 0;

	for (i = 0; i < ARRAY_SIZE(ranges); i++) {
		u32 off;

		for (off = ranges[i].start; off <= ranges[i].end; off += 4) {
			u32 v = rd(w, off);

			if (!audit_looks_like_closed_plm(v))
				continue;
			if (hits < 64)
				GU_NOTE("L3_AUDIT: PCIE_PLM_CAND block=%s reg=%#x value=%#x\n",
					ranges[i].name, off, v);
			hits++;
		}
	}
	GU_NOTE("L3_AUDIT: PCIE_PLM_SCAN_TOTAL hits=%u\n", hits);
}

static void audit_link_regs(struct tu_work *w)
{
	static const struct {
		u32 off;
		const char *name;
	} regs[] = {
		{ 0x00085080u, "PCIE_85080" },
		{ 0x00085084u, "PCIE_85084" },
		{ 0x00088050u, "XVE_8050" },
		{ 0x00088084u, "XVE_LINK_CAP" },
		{ 0x00088088u, "XVE_LINK_STATUS" },
		{ 0x000880a4u, "XVE_LINK_CAP2" },
		{ 0x000880a8u, "XVE_LINK_CTRL2" },
		{ 0x000881c0u, "XVE_881C0" },
		{ 0x0008841cu, "XVE_PRIV_MISC1" },
		{ 0x0008860cu, "XVE_VSEC_DEVICE" },
		{ 0x00088610u, "XVE_VSEC_HIERARCHY" },
		{ 0x00088708u, "XVE_8708" },
		{ 0x0008872cu, "XVE_FUSE_OVERRIDE" },
		{ 0x00088ce0u, "XVE_88CE0" },
		{ 0x00088ce4u, "XVE_88CE4" },
		{ 0x00088dccu, "XVE_8DCC" },
		{ 0x0008c040u, "XP_LINK_CFG0" },
		{ 0x0008c044u, "XP_LINK_CFG1" },
		{ 0x0008c048u, "XP_LINK_CFG2" },
		{ 0x0008c04cu, "XP_LINK_CFG3" },
		{ 0x0008c1c0u, "XP_PL_LINK_RATE" },
		{ 0x0008c2c0u, "XP_PL_CYA0" },
		{ 0x0008e100u, "XP3G_STATUS0" },
		{ 0x0008e104u, "XP3G_STATUS1" },
		{ 0x0008e108u, "XP3G_STATUS2" },
		{ 0x0008e10cu, "XP3G_STATUS3" },
		{ 0x0008e110u, "XP3G_OVR0" },
		{ 0x0008e114u, "XP3G_OVR1" },
		{ 0x0008e118u, "XP3G_OVR2" },
		{ 0x0008e11cu, "XP3G_OVR3" },
		{ 0x0008e120u, "XP3G_VAL0" },
		{ 0x0008e124u, "XP3G_VAL1" },
		{ 0x0008e128u, "XP3G_VAL2" },
		{ 0x0008e12cu, "XP3G_VAL3" },
		{ 0x0008e130u, "XP3G_8E130" },
		{ 0x0008e13cu, "XP3G_8E13C" },
		{ 0x0008e1b4u, "XP3G_PLM4" },
		{ 0x0008e1b8u, "XP3G_PLM8" },
		{ 0x0008e1bcu, "XP3G_PLMC" },
	};
	unsigned int i;
	u32 off;

	for (i = 0; i < ARRAY_SIZE(regs); i++)
		audit_note_reg(w, regs[i].name, regs[i].off);
	for (off = 0x0008e0d8u; off <= 0x0008e0fcu; off += 4) {
		u32 v = rd(w, off);

		GU_NOTE("L3_AUDIT: XP3G_HIDDEN reg=%#x value=%#x%s\n", off, v,
			audit_poison(v) ? " blocked" : "");
	}
	audit_scan_pcie_plms(w);
}

static bool audit_gate_open(u32 v)
{
	return !audit_poison(v) && (v & 0x10u);
}

static bool audit_gate_closed(u32 v)
{
	return v != 0xffffffffu && !audit_poison(v) && !(v & 0x10u);
}

static bool audit_bar_ready(struct tu_work *w)
{
	u32 boot = rd(w, 0);

	return !bad(boot) && ((boot >> 20) & 0x1ffu) == 0x166u;
}

static int turing_pcie_rd16(struct pci_dev *dev, int reg, u16 *val)
{
	int pos = pci_pcie_cap(dev), ret;

	if (!pos)
		return -EOPNOTSUPP;
	ret = pci_read_config_word(dev, pos + reg, val);
	return ret ? -EIO : (*val == 0xffffu ? -ENODEV : 0);
}

static int turing_pcie_rd32(struct pci_dev *dev, int reg, u32 *val)
{
	int pos = pci_pcie_cap(dev), ret;

	if (!pos)
		return -EOPNOTSUPP;
	ret = pci_read_config_dword(dev, pos + reg, val);
	return ret ? -EIO : (*val == ~0u ? -ENODEV : 0);
}

static int turing_pcie_wr16(struct pci_dev *dev, int reg, u16 val)
{
	int pos = pci_pcie_cap(dev);

	if (!pos)
		return -EOPNOTSUPP;
	return pci_write_config_word(dev, pos + reg, val) ? -EIO : 0;
}

static int tu_fuse_sense_ctrl(struct tu_work *w)
{
	unsigned int i;

	if (rd(w, FUSE_WDATA) != 0)
		return -EPERM;
	wr(w, FUSE_CTRL, FUSE_CTRL_CMD_SENSE_CTRL);
	for (i = 0; i < 5000; i++) {
		u32 c = rd(w, FUSE_CTRL);

		if (bad(c)) {
			wr(w, FUSE_CTRL, 0u);
			return -EIO;
		}
		if (i > 5 && (c & FUSE_CTRL_STATE_MASK) == FUSE_CTRL_STATE_IDLE) {
			wr(w, FUSE_CTRL, 0u);
			return rd(w, FUSE_WDATA) == 0 ? 0 : -EPERM;
		}
		udelay(10);
	}
	wr(w, FUSE_CTRL, 0u);
	return -ETIMEDOUT;
}

static int audit_gate_restore(struct tu_work *w)
{
	unsigned int i;
	int ret = 0;

	for (i = 0; i < w->gate_count; i++) {
		const struct l3_audit_gate *g = &w->gates[i];
		u32 before = w->audit_before[i];
		u32 restore = w->audit_restore[i];
		u32 got = rd(w, g->addr);

		GU_NOTE("L3_AUDIT: GATE %s addr=%#x before=%#x post=%#x restore=%#x\n",
			g->name, g->addr, before, got, restore);
		if (got == restore || (got == before && !audit_gate_open(got))) {
			GU_NOTE("L3_AUDIT: GATE_RESTORED %s addr=%#x value=%#x\n",
				g->name, g->addr, got);
			continue;
		}
		if (audit_gate_open(got)) {
			u32 after;

			wr(w, g->addr, restore);
			after = rd(w, g->addr);
			if (after == restore) {
				GU_NOTE("L3_AUDIT: GATE_RESTORED %s addr=%#x after=%#x\n",
					g->name, g->addr, after);
				continue;
			}
			if (audit_poison(before) && audit_poison(after)) {
				GU_NOTE("L3_AUDIT: GATE_RESTORED %s addr=%#x after=%#x\n",
					g->name, g->addr, after);
				continue;
			}
			if (audit_gate_closed(after)) {
				GU_NOTE("L3_AUDIT: GATE_RESTORED_PARTIAL %s addr=%#x after=%#x wanted=%#x\n",
					g->name, g->addr, after, restore);
				continue;
			}
			GU_ERROR("L3_AUDIT: GATE_RESTORE_FAILED %s addr=%#x after=%#x wanted=%#x\n",
				 g->name, g->addr, after, restore);
			ret = -EIO;
			continue;
		}
		GU_ERROR("L3_AUDIT: GATE_UNEXPECTED %s addr=%#x before=%#x post=%#x\n",
			 g->name, g->addr, before, got);
		ret = -EIO;
	}
	return ret;
}

static void audit_recover_gates(struct tu_work *w)
{
	unsigned int i;

	if (!audit_bar_ready(w)) {
		GU_NOTE("L3_AUDIT: ERROR_PATH_RESTORE_SKIPPED bus_unready boot0=%#x\n",
			rd(w, 0));
		return;
	}
	if (!audit_poison(w->audit_en_sw_before) &&
	    rd(w, FUSE_EN_SW_OVERRIDE) != w->audit_en_sw_before) {
		wr(w, FUSE_EN_SW_OVERRIDE, w->audit_en_sw_before);
		GU_NOTE("L3_AUDIT: ERROR_PATH_RESTORE EN_SW_OVERRIDE after=%#x wanted=%#x\n",
			rd(w, FUSE_EN_SW_OVERRIDE), w->audit_en_sw_before);
	}
	for (i = 0; i < w->gate_count; i++) {
		const struct l3_audit_gate *g = &w->gates[i];
		u32 before = w->audit_before[i];
		u32 restore = w->audit_restore[i];
		u32 got = rd(w, g->addr);

		if (got == before || !audit_gate_open(got))
			continue;
		if (rd(w, g->addr) != got)
			continue;
		wr(w, g->addr, restore);
		GU_NOTE("L3_AUDIT: ERROR_PATH_RESTORE %s addr=%#x after=%#x wanted=%#x\n",
			g->name, g->addr, rd(w, g->addr), restore);
	}
}

static int run_l3_audit(struct tu_work *w)
{
	unsigned int i;
	u32 off;

	for (i = 0; i < ARRAY_SIZE(l3_audit_gates); i++) {
		u32 v = rd(w, l3_audit_gates[i].addr);

		GU_NOTE("L3_AUDIT: GATE_PRE %s addr=%#x value=%#x\n",
			l3_audit_gates[i].name, l3_audit_gates[i].addr, v);
	}
	audit_note_reg(w, "FUSECTRL", FUSE_CTRL);
	audit_note_reg(w, "FUSEADDR", FUSE_ADDR);
	audit_note_reg(w, "FUSERDATA", FUSE_RDATA);
	audit_note_reg(w, "FUSEWDATA", FUSE_WDATA);
	audit_note_reg(w, "PRIV2INTFC", FUSE_PRIV2INTFC);
	audit_note_reg(w, "EN_SW_OVERRIDE", FUSE_EN_SW_OVERRIDE);
	audit_note_reg(w, "IFF_RECORD", FUSE_IFF_RECORD);
	audit_note_reg(w, "FUSE_21054", FUSE_21054);
	audit_note_reg(w, "DEBUGCTRL", FUSE_DEBUGCTRL);
	audit_note_reg(w, "FUSE_21064", FUSE_21064);
	audit_note_reg(w, "SPARE_ADDR_START", FUSE_SPARE_ADDR_START);
	audit_note_reg(w, "SPARE_ENDIS_ADDR_START", FUSE_SPARE_ENDIS_ADDR_START);
	audit_note_reg(w, "FUSE_EN_PROGRAM", FUSE_EN_PROGRAM);
	audit_note_reg(w, "FUSE_DIS_PROGRAM", FUSE_DIS_PROGRAM);
	audit_note_reg(w, "FUSE_STATUS_80", FUSE_STATUS_80);
	audit_note_reg(w, "DISABLE_SW_OVERRIDE_STATUS", FUSE_DISABLE_SW_OVERRIDE_STATUS);
	audit_note_reg(w, "FUSE_STATUS_88", FUSE_STATUS_88);
	audit_note_reg(w, "OPT_DBG_FEAT_SW_OVR_EN", FUSE_OPT_DBG_FEAT_SW_OVR_EN);
	audit_note_reg(w, "OPT_DISABLE_GEN3_SPEED", FUSE_OPT_DISABLE_GEN3_SPEED);
	audit_note_reg(w, "FUSE_OPT_FEATURES_OVERRIDE_DISABLE",
		       FUSE_OPT_FEATURES_OVERRIDE_DISABLE);
	audit_note_reg(w, "WDATA_WR_SECURE", FUSE_WDATA_WR_SECURE);
	audit_note_reg(w, "OPT_PCIE_MAGIC_D", FUSE_OPT_PCIE_MAGIC_D);
	audit_note_reg(w, "OPT_PCIE_BOOT_GEN23_DIS", FUSE_OPT_PCIE_BOOT_GEN23_DIS);
	audit_note_reg(w, "OPT_PCIE_BOOT_GEN3_DIS", FUSE_OPT_PCIE_BOOT_GEN3_DIS);
	audit_note_reg(w, "OPT_DEVID_SW_OVR_DIS", FUSE_OPT_DEVID_SW_OVR_DIS);
	audit_note_reg(w, "OPT_DEBUGCTRL_WR_SECURE", FUSE_OPT_DEBUGCTRL_WR_SECURE);
	audit_note_reg(w, "OPT_DBG_SW_OVR_EN", FUSE_OPT_DBG_SW_OVR_EN);
	for (off = FUSE_PLM_START; off <= FUSE_PLM_END; off += 4)
		GU_NOTE("L3_AUDIT: FUSE_PLM reg=%#x value=%#x\n", off, rd(w, off));

	/* Restore EN_SW_OVERRIDE after observing the L3 shadow-override test. */
	if (!audit_poison(w->audit_en_sw_before) &&
	    rd(w, FUSE_EN_SW_OVERRIDE) != w->audit_en_sw_before) {
		wr(w, FUSE_EN_SW_OVERRIDE, w->audit_en_sw_before);
		GU_NOTE("L3_AUDIT: EN_SW_OVERRIDE_RESTORED after=%#x wanted=%#x\n",
			rd(w, FUSE_EN_SW_OVERRIDE), w->audit_en_sw_before);
	}

	audit_fuse_rir(w);
	audit_link_regs(w);
	return audit_gate_restore(w);
}

static u32 tu_display_rd32(void *ctx, u32 off)
{
	return rd(ctx, off);
}

static void tu_display_wr32(void *ctx, u32 off, u32 val)
{
	wr(ctx, off, val);
}

static void tu_display_delay_us(void *ctx, u32 us)
{
	(void)ctx;
	if (us >= 1000u)
		usleep_range(us, us + 200u);
	else
		udelay(us);
}

static void log_display_report(struct tu_work *w, const struct cmp40_display_report *d)
{
	unsigned int i;

	GU_NOTE("DISPLAY: J5 ready=%u status=%s pre_hpd=%#x pre_pad=%#x pre_spare=%#x pre_i2c3=%#x after=%u hpd=%#x pad=%#x spare=%#x i2c3=%#x\n",
		d->j5_ready, cmp40_j5_status_name(d->j5_status),
		d->j5_before.hpd, d->j5_before.pad, d->j5_before.spare, d->j5_before.i2c3,
		d->j5_has_after, d->j5_after.hpd, d->j5_after.pad, d->j5_after.spare, d->j5_after.i2c3);
	GU_NOTE("DISPLAY: STATE pre_cls=%#x pre_ip=%#x pre_cap=%#x pre_pmc=%#x post_cls=%#x post_ip=%#x post_cap=%#x post_pmc=%#x post_gates_cls=%#x wdata_end=%#x\n",
		d->pre.pdisp_cls, d->pre.pdisp_ip, d->pre.pdisp_cap, d->pre.pmc,
		d->post_pmc.pdisp_cls, d->post_pmc.pdisp_ip, d->post_pmc.pdisp_cap, d->post_pmc.pmc,
		d->post_gates.pdisp_cls, d->wdata_end);
	GU_NOTE("DISPLAY: FUSES def=%#x->%#x dis_cp=%#x->%#x dis=%#x->%#x ctrl=%#x/%#x stat=%#x/%#x uphy_sec=%#x->%#x disppll_sec=%#x\n",
		d->pre.defective, d->s1_defective.val,
		d->pre.dis_cp, d->s2_dis_cp.val,
		d->pre.dis, d->s3_dis.val,
		d->s4_ctrl.val, d->s4_ctrl.val2,
		d->s4_ctrl.stat_disp, d->s4_ctrl.stat_head,
		d->uphy_fuse_pre, d->uphy_fuse_post, d->disppll_sec_fuse);
	GU_NOTE("DISPLAY: INIT clk_init=%u clk_e8d0=%#x sw_sys_cap=%#x claim=%#x uphy_plm=%#x uphy_ctl=%#x uphy_data=%#x\n",
		d->clk_init_ran, d->clk_e8d0, d->sw_sys_cap, d->claim_6254e8,
		d->uphy_plm, d->uphy_ctl, d->uphy_sec_data);
	GU_NOTE("DISPLAY: PMGR e5c4_plm=%#x e5c8=%#x->%#x fbc=%#x->%#x e2e0=%#x->%#x e2e4=%#x->%#x gpio_sense=%#x\n",
		d->e5c4_plm, d->e5c8_pre, d->e5c8_post, d->sci_fbc_pre, d->sci_fbc_post,
		d->e2e0_pre, d->e2e0_post, d->e2e4_pre, d->e2e4_post, d->gpio_sense_mask);
	for (i = 0; i < CMP40_PMGR_DP_AUX_COUNT; i++) {
		const struct cmp40_aux_port_probe *aux = &d->aux[i];

		GU_NOTE("DISPLAY: AUX%u probed=%u stat=%#x->%#x ctl=%#x dpcd=%#x/%#x\n",
			i, aux->dpcd_probed, aux->stat_pre, aux->auxstat_post,
			aux->auxctl_post, aux->dpcd_w0, aux->dpcd_w1);
	}
}

/* Volatile software fuse-shadow unlock for TU106 CMP 40HX (PCIe Gen3, RT/TTU,
 * FLR-persistent SM speed-select, non-defective TPC/+2 SM unlock, optional
 * auto PCI Device ID swap, and optional experimental ASUS display unlock).
 * Never writes FUSEWDATA or issues CMD_WRITE: clears DISABLE_SW_OVERRIDE by
 * resensing Row 0/1 with DEBUGCTRL bit 5 set, restores every non-masked Row-0
 * shadow under EN_SW_OVERRIDE=1 (returning SEC2 and GSP to production mode),
 * clears the three PCIe Gen3 disable shadows, enables OPT_SM_TTU_EN (0x021168),
 * clears all seven OPT_SM_SPEED_SELECT_* shadows (0x0217d4..0x0217ec), clears
 * only non-defective/non-CP TPC disables across GPC0..2 under FLOORSWEEP_PLM
 * (0x0210dc), optionally swaps DEVIDA/B (36 SM -> 0x1f07/0x1f47 RTX 2070,
 * 34 SM -> 0x1f06/0x1f46 RTX 2060 SUPER), optionally unlocks PDISP/UPHY/PMGR
 * on ASUS 1043:8804, applies Gen3 XVE/XP/XP3G policy, and closes all active
 * PLM gates before driver handoff.
 */
static int tu_unlock_gen3(struct tu_work *w, bool *gen3_ready,
			  bool *display_ready, u32 *out_sms, u32 *out_devid)
{
	static const struct {
		u32 opt_dis;
		u32 defective;
		u32 dis_cp;
		u32 ctrl;
		u32 status;
	} tpc_regs[TU106_GPC_COUNT] = {
		{ FUSE_OPT_TPC_GPC0_DISABLE, FUSE_OPT_TPC_GPC0_DEFECTIVE,
		  FUSE_OPT_TPC_GPC0_DISABLE_CP, FUSE_CTRL_OPT_TPC_GPC0 + 0u,
		  FUSE_STATUS_OPT_TPC_GPC0 + 0u },
		{ FUSE_OPT_TPC_GPC1_DISABLE, FUSE_OPT_TPC_GPC1_DEFECTIVE,
		  FUSE_OPT_TPC_GPC1_DISABLE_CP, FUSE_CTRL_OPT_TPC_GPC0 + 4u,
		  FUSE_STATUS_OPT_TPC_GPC0 + 4u },
		{ FUSE_OPT_TPC_GPC2_DISABLE, FUSE_OPT_TPC_GPC2_DEFECTIVE,
		  FUSE_OPT_TPC_GPC2_DISABLE_CP, FUSE_CTRL_OPT_TPC_GPC0 + 8u,
		  FUSE_STATUS_OPT_TPC_GPC0 + 8u },
	};
	struct cmp40_display_io disp_io = {
		.rd32 = tu_display_rd32,
		.wr32 = tu_display_wr32,
		.delay_us = tu_display_delay_us,
		.ctx = w,
	};
	struct cmp40_display_report *disp_rpt = NULL;
	struct pci_dev *port = pci_upstream_bridge(w->pdev);
	u32 *pre = NULL;
	u32 orig_dbg, ctrl, hier, cya, cfg, pl;
	u32 sec2_scp, gsp_scp, lcap, lcap2, p_cap = 0, p_cap2 = 0;
	u32 ttu_en, ss_fuse_or = 0;
	u32 active_tpcs = 0, sms = 0, tpc_unlocked = 0;
	u32 target_devida = 0, target_devidb = 0, xve_id = 0, cfg_id = 0;
	u16 g_ctl2 = 0, p_ctl2 = 0;
	unsigned int i, restored = 0;
	bool gates_open = true;
	int ret, gate_ret;

	*gen3_ready = false;
	if (display_ready)
		*display_ready = false;
	if (out_sms)
		*out_sms = 0;
	if (out_devid)
		*out_devid = 0;
	ctrl = rd(w, FUSE_CTRL);
	orig_dbg = rd(w, FUSE_DEBUGCTRL);
	for (i = 0; i < w->gate_count; i++) {
		if (!audit_gate_open(rd(w, w->gates[i].addr)))
			gates_open = false;
	}
	if (!audit_bar_ready(w) || !gates_open ||
	    audit_poison(ctrl) || (ctrl & FUSE_CTRL_STATE_MASK) != FUSE_CTRL_STATE_IDLE ||
	    (ctrl & FUSE_CTRL_CMD_MASK) != 0 || rd(w, FUSE_WDATA) != 0 ||
	    audit_poison(orig_dbg)) {
		GU_ERROR("GEN3: preflight failed ctrl=%#x dbg=%#x wdata=%#x gates_open=%u\n",
			 ctrl, orig_dbg, rd(w, FUSE_WDATA), gates_open);
		ret = -EBUSY;
		goto close_gates;
	}
	if (w->display_unlock) {
		disp_rpt = kzalloc(sizeof(*disp_rpt), GFP_KERNEL);
		if (!disp_rpt) {
			ret = -ENOMEM;
			goto close_gates;
		}
	}

	pre = kvcalloc(FUSE_SHADOW_COUNT, sizeof(*pre), GFP_KERNEL);
	if (!pre) {
		ret = -ENOMEM;
		goto close_gates;
	}
	for (i = 0; i < FUSE_SHADOW_COUNT; i++)
		pre[i] = rd(w, FUSE_SHADOW_START + i * 4u);

	wr(w, FUSE_DEBUGCTRL, orig_dbg | FUSE_DEBUGCTRL_SENSE_ZERO);
	ret = tu_fuse_sense_ctrl(w);
	wr(w, FUSE_DEBUGCTRL, orig_dbg);
	if (ret) {
		GU_ERROR("GEN3: CMD_SENSE_CTRL failed ret=%d ctrl=%#x\n",
			 ret, rd(w, FUSE_CTRL));
		goto close_gates;
	}

	wr(w, FUSE_EN_SW_OVERRIDE, 1u);
	for (i = 0; i < FUSE_SHADOW_COUNT; i++) {
		u32 off = FUSE_SHADOW_START + i * 4u;

		if (off == FUSE_OPT_DISABLE_GEN3_SPEED ||
		    off == FUSE_OPT_PCIE_BOOT_GEN23_DIS ||
		    off == FUSE_OPT_PCIE_BOOT_GEN3_DIS ||
		    off == FUSE_OPT_SM_TTU_EN ||
		    off == FUSE_OPT_TPC_GPC0_DISABLE ||
		    off == FUSE_OPT_TPC_GPC1_DISABLE ||
		    off == FUSE_OPT_TPC_GPC2_DISABLE ||
		    (w->devid_swap &&
		     (off == FUSE_OPT_DEVID_SW_OVR_DIS ||
		      off == FUSE_OPT_PCIE_DEVIDA ||
		      off == FUSE_OPT_PCIE_DEVIDB)) ||
		    (off >= FUSE_OPT_SM_SPEED_SELECT_START &&
		     off < FUSE_OPT_SM_SPEED_SELECT_START +
			   FUSE_OPT_SM_SPEED_SELECT_COUNT * 4u))
			continue;
		if (audit_poison(pre[i]) || pre[i] == ~0u)
			continue;
		if (rd(w, off) != pre[i]) {
			wr(w, off, pre[i]);
			if (rd(w, off) == pre[i])
				restored++;
		}
	}
	wr(w, FUSE_OPT_DISABLE_GEN3_SPEED, 0u);
	wr(w, FUSE_OPT_PCIE_BOOT_GEN23_DIS, 0u);
	wr(w, FUSE_OPT_PCIE_BOOT_GEN3_DIS, 0u);
	wr(w, FUSE_OPT_SM_TTU_EN, 1u);
	for (i = 0; i < FUSE_OPT_SM_SPEED_SELECT_COUNT; i++)
		wr(w, FUSE_OPT_SM_SPEED_SELECT_START + i * 4u, 0u);

	/* Unlock only non-defective, non-CP-disabled TPCs across GPC0..2. */
	for (i = 0; i < TU106_GPC_COUNT; i++) {
		u32 dis = rd(w, tpc_regs[i].opt_dis);
		u32 def = rd(w, tpc_regs[i].defective);
		u32 cp = rd(w, tpc_regs[i].dis_cp);

		if (bad(dis) || bad(def) || bad(cp))
			continue;
		{
			u32 safe = dis & (def | cp);

			if (safe != dis) {
				wr(w, tpc_regs[i].opt_dis, safe);
				wr(w, tpc_regs[i].ctrl, 0u);
				tpc_unlocked += hweight32((dis & ~safe) & TU106_TPC_MASK);
			}
		}
	}
	udelay(100);

	for (i = 0; i < TU106_GPC_COUNT; i++) {
		u32 st = rd(w, tpc_regs[i].status);

		if (!bad(st))
			active_tpcs += TU106_TPC_PER_GPC - hweight32(st & TU106_TPC_MASK);
	}
	sms = active_tpcs * 2u;

	if (w->devid_swap) {
		target_devida = (sms >= 36u) ? TU106_DEVIDA_RTX2070 : TU106_DEVIDA_RTX2060S;
		target_devidb = target_devida + 0x40u;
		wr(w, FUSE_OPT_DEVID_SW_OVR_DIS, 0u);
		wr(w, FUSE_OPT_PCIE_DEVIDA, target_devida);
		wr(w, FUSE_OPT_PCIE_DEVIDB, target_devidb);
		udelay(50);
	}
	xve_id = rd(w, 0x00088000u);

	ttu_en = rd(w, FUSE_OPT_SM_TTU_EN);
	for (i = 0; i < FUSE_OPT_SM_SPEED_SELECT_COUNT; i++)
		ss_fuse_or |= rd(w, FUSE_OPT_SM_SPEED_SELECT_START + i * 4u);
	sec2_scp = rd(w, 0x00840408u);
	gsp_scp = rd(w, 0x00110408u);
	GU_NOTE("GEN3: shadows restored=%u en=%#x g3=%#x g23=%#x bg3=%#x ttu=%#x ss_or=%#x tpc_unlk=%u sms=%u devid_swap=%u xve_id=%#x priv_sec=%#x gsp_dbg=%#x scp_sec2=%#x scp_gsp=%#x wdata=%#x\n",
		restored, rd(w, FUSE_EN_SW_OVERRIDE),
		rd(w, FUSE_OPT_DISABLE_GEN3_SPEED),
		rd(w, FUSE_OPT_PCIE_BOOT_GEN23_DIS),
		rd(w, FUSE_OPT_PCIE_BOOT_GEN3_DIS),
		ttu_en, ss_fuse_or, tpc_unlocked, sms, w->devid_swap, xve_id,
		rd(w, FUSE_OPT_PRIV_SEC_EN), rd(w, FUSE_OPT_GSP_DEBUG_DIS),
		sec2_scp, gsp_scp, rd(w, FUSE_WDATA));
	if (rd(w, FUSE_EN_SW_OVERRIDE) != 1u ||
	    rd(w, FUSE_OPT_DISABLE_GEN3_SPEED) != 0u ||
	    rd(w, FUSE_OPT_PCIE_BOOT_GEN23_DIS) != 0u ||
	    rd(w, FUSE_OPT_PCIE_BOOT_GEN3_DIS) != 0u ||
	    ttu_en != 1u || ss_fuse_or != 0u ||
	    rd(w, FUSE_OPT_PRIV_SEC_EN) != 1u ||
	    rd(w, FUSE_OPT_GSP_DEBUG_DIS) != 1u ||
	    bad(sec2_scp) || bad(gsp_scp) ||
	    (sec2_scp & SCP_CTL_STAT_DEBUG_MODE) ||
	    (gsp_scp & SCP_CTL_STAT_DEBUG_MODE) ||
	    rd(w, FUSE_WDATA) != 0u ||
	    (w->devid_swap &&
	     (rd(w, FUSE_OPT_DEVID_SW_OVR_DIS) != 0u ||
	      rd(w, FUSE_OPT_PCIE_DEVIDA) != target_devida ||
	      rd(w, FUSE_OPT_PCIE_DEVIDB) != target_devidb ||
	      xve_id != ((target_devida << 16) | 0x10deu)))) {
		GU_ERROR("GEN3: shadow or production-mode verification failed\n");
		ret = -EIO;
		goto close_gates;
	}
	if (out_sms)
		*out_sms = sms;
	if (out_devid && !bad(xve_id))
		*out_devid = xve_id >> 16;

	/* Experimental volatile display-output unlock. Runs after fuse-shadow
	 * verification and before PCIe policy handoff; never writes FUSE_WDATA.
	 */
	if (w->display_unlock) {
		if ((!w->devid_swap && xve_id != 0x1f0b10deu) ||
		    pci_read_config_dword(w->pdev, 0, &cfg_id) ||
		    cfg_id != xve_id) {
			GU_ERROR("DISPLAY: PCI/XVE ID mismatch xve=%#x cfg=%#x\n",
				 xve_id, cfg_id);
			ret = -EIO;
			goto close_gates;
		}
		if (rd(w, FUSE_WDATA) != 0u) {
			GU_ERROR("DISPLAY: FUSE_WDATA non-zero before display unlock\n");
			ret = -EPERM;
			goto close_gates;
		}
		ret = cmp40_display_run(&disp_io, disp_rpt);
		if (ret) {
			GU_ERROR("DISPLAY: volatile PDISP/UPHY unlock failed ret=%d\n", ret);
			goto close_gates;
		}
	}

	hier = rd(w, 0x00088610u);
	cya = rd(w, 0x0008c2c0u);
	cfg = rd(w, 0x0008c040u);
	pl = rd(w, 0x0008c1c0u);
	if (bad(hier) || bad(cya) || bad(cfg) || bad(pl)) {
		ret = -EIO;
		goto close_gates;
	}
	wr(w, 0x00088610u, (hier & ~(1u << 12)) | 1u);
	wr(w, 0x0008841cu, 0x60b4ad00u);
	wr(w, 0x0008e120u, 0x00000000u);
	wr(w, 0x0008e110u, 0x00000001u);
	wr(w, 0x0008c2c0u, cya & ~((1u << 2) | (1u << 3)));
	wr(w, 0x0008c040u, (cfg & ~0x000c0000u) | 0x000c0000u);
	wr(w, 0x0008c1c0u, (pl & ~0x00060000u) | 0x00060000u);
	udelay(200);

	if (!turing_pcie_rd16(w->pdev, PCI_EXP_LNKCTL2, &g_ctl2))
		turing_pcie_wr16(w->pdev, PCI_EXP_LNKCTL2,
				 (g_ctl2 & ~PCI_EXP_LNKCTL2_TLS) | PCI_EXP_LNKCTL2_TLS_8_0GT);
	if (port &&
	    !turing_pcie_rd32(port, PCI_EXP_LNKCAP, &p_cap) &&
	    !turing_pcie_rd32(port, PCI_EXP_LNKCAP2, &p_cap2) &&
	    (p_cap & PCI_EXP_LNKCAP_SLS) >= 3u &&
	    (p_cap2 & PCI_EXP_LNKCAP2_SLS_8_0GB) &&
	    !turing_pcie_rd16(port, PCI_EXP_LNKCTL2, &p_ctl2))
		turing_pcie_wr16(port, PCI_EXP_LNKCTL2,
				 (p_ctl2 & ~PCI_EXP_LNKCTL2_TLS) | PCI_EXP_LNKCTL2_TLS_8_0GT);

	ret = 0;
close_gates:
	kvfree(pre);
	gate_ret = audit_gate_restore(w);
	if (disp_rpt && disp_rpt->ran) {
		cmp40_display_capture(&disp_io, &disp_rpt->post_gates);
		disp_rpt->wdata_end = rd(w, FUSE_WDATA);
		if (disp_rpt->wdata_end != 0u) {
			GU_ERROR("DISPLAY: FUSE_WDATA non-zero after gate restore (%#x)\n",
				 disp_rpt->wdata_end);
			if (!ret)
				ret = -EPERM;
		}
	}
	if (!ret && gate_ret)
		ret = gate_ret;
	if (ret) {
		if (disp_rpt && disp_rpt->ran)
			log_display_report(w, disp_rpt);
		kfree(disp_rpt);
		return ret;
	}
	if (disp_rpt && disp_rpt->ran) {
		u32 expected_id = ((xve_id >> 16) << 16) | 0x10deu;

		if (rd(w, 0x00088000u) != expected_id ||
		    pci_read_config_dword(w->pdev, 0, &cfg_id) ||
		    cfg_id != expected_id) {
			GU_ERROR("DISPLAY: post-gate PCI/XVE ID mismatch want=%#x xve=%#x cfg=%#x\n",
				 expected_id, rd(w, 0x00088000u), cfg_id);
			log_display_report(w, disp_rpt);
			kfree(disp_rpt);
			return -EIO;
		}
	}
	lcap = rd(w, 0x00088084u);
	lcap2 = rd(w, 0x000880a4u);
	GU_NOTE("GEN3: verified LCAP=%#x LCAP2=%#x VSEC=%#x xp0=%#x\n",
		lcap, lcap2, rd(w, 0x0008860cu), rd(w, 0x0008e100u));
	if (bad(lcap) || bad(lcap2) || (lcap & 0xfu) < 3u || !(lcap2 & 0x8u)) {
		GU_ERROR("GEN3: capability did not persist after gate restore LCAP=%#x LCAP2=%#x\n",
			 lcap, lcap2);
		if (disp_rpt && disp_rpt->ran)
			log_display_report(w, disp_rpt);
		kfree(disp_rpt);
		return -EIO;
	}
	*gen3_ready = true;
	if (disp_rpt && disp_rpt->clk_init_ran)
		cmp40_display_prepare_j5(&disp_io, disp_rpt);
	if (disp_rpt && disp_rpt->ran) {
		log_display_report(w, disp_rpt);
		if (cmp40_display_is_ready(disp_rpt)) {
			if (display_ready)
				*display_ready = true;
			GU_NOTE("DISPLAY: READY devid=%#04x sms=%u swap=%u\n",
				xve_id >> 16, sms, w->devid_swap);
		}
	}
	kfree(disp_rpt);
	return 0;
}

static int wait_gfw(struct tu_work *w)
{
	ktime_t deadline = ktime_add_us(ktime_get(), GU_GFW_TIMEOUT_US);

	for (;;) {
		struct turing_unlock_gfw_sample sample = { .config_ok = true };
		int ret;

		sample.plm = rd(w, GU_GFW_PLM_OFFSET);
		sample.cpuctl = rd(w, GU_GFW_CPUCTL_OFFSET);
		if (!bad(sample.plm) && (sample.plm & GU_GFW_PLM_LEVEL0))
			sample.boot = rd(w, GU_GFW_BOOT_OFFSET);
		if (bad(sample.plm) || bad(sample.boot) || bad(sample.cpuctl))
			ret = -EAGAIN;
		else
			ret = turing_unlock_gfw_assess(&sample);
		if (!ret) {
			GU_NOTE("GFW boot complete: plm=%#x boot=%#x cpuctl=%#x\n",
				sample.plm, sample.boot, sample.cpuctl);
			return 0;
		}
		if (ret != -EAGAIN)
			return GU_DIAG(ret);
		if (ktime_compare(ktime_get(), deadline) >= 0)
			return GU_DIAG(-ETIMEDOUT);
		usleep_range(1000, 2000);
	}
}

/* kflcnReset_TU102: scrub status is in DMACTL, and there is no BCR switch. */
static int flcn_reset(struct tu_work *w, u32 base)
{
	u32 engine;
	unsigned int i;
	int ret;

	engine = rd(w, base + 0x3c0);
	if (bad(engine))
		return GU_DIAG(-ENODEV);
	wr(w, base + 0x3c0, engine | 1);
	for (i = 0; i < 10; i++)
		readl(w->bar + base + 0x3c0);
	wr(w, base + 0x3c0, engine & ~1u);
	for (i = 0; i < 10; i++)
		readl(w->bar + base + 0x3c0);
	ret = poll(w, base + 0x10c, 0x6, 0, 1000000, true);
	if (ret)
		return GU_DIAG(ret);
	wr(w, base + 0x84, rd(w, 0));
	GU_NOTE("flcn reset done: base=%#x\n", base);
	return 0;
}

static int sec_reset(struct tu_work *w)
{
	return flcn_reset(w, SEC_BASE);
}

static void flcn_pio_imem(struct tu_work *w, u32 base, u32 dst, const void *src,
			  u32 size, bool secure, u32 tag)
{
	const u32 *words = src;
	u32 i, n = size >> 2;
	u32 c = ((dst >> 2) & 0x3fu) | (((dst >> 8) & 0xffu) << 8) | (1u << 24);

	if (secure)
		c |= 1u << 28;
	wr(w, base + 0x180, c); /* IMEMC(0): offs/blk/AINCW(+SECURE) */
	tag >>= 8;
	for (i = 0; i < n; i++) {
		if (!(i & 63))
			wr(w, base + 0x188, tag++); /* IMEMT(0), per 256B block */
		wr(w, base + 0x184, words[i]);      /* IMEMD(0) */
	}
}

static void flcn_pio_dmem(struct tu_work *w, u32 base, u32 dst, const void *src,
			  u32 size)
{
	const u32 *words = src;
	u32 i, n = size >> 2;
	u32 c = ((dst >> 2) & 0x3fu) | (((dst >> 8) & 0xffu) << 8) | (1u << 24);

	wr(w, base + 0x1c0, c); /* DMEMC(0): offs/blk/AINCW */
	for (i = 0; i < n; i++)
		wr(w, base + 0x1c4, words[i]); /* DMEMD(0) */
}

static void sec_pio_imem(struct tu_work *w, u32 dst, const void *src, u32 size,
			 bool secure, u32 tag)
{
	flcn_pio_imem(w, SEC_BASE, dst, src, size, secure, tag);
}

static void sec_pio_dmem(struct tu_work *w, u32 dst, const void *src, u32 size)
{
	flcn_pio_dmem(w, SEC_BASE, dst, src, size);
}

#define TU_DMA_CMD_DMEM (6u << 8)
#define TU_DMA_CMD_IMEM_NS (TU_DMA_CMD_DMEM | (1u << 4))
#define TU_DMA_CMD_IMEM_SEC (TU_DMA_CMD_DMEM | (1u << 4) | (1u << 2))

static int alloc_dma(struct tu_work *w, const char *name, size_t size, void **cpu, dma_addr_t *dma)
{
	*cpu = dma_alloc_coherent(&w->pdev->dev, size, dma, GFP_KERNEL);
	if (!*cpu) {
		GU_ERROR("dma alloc failed: %s %zu bytes\n", name, size);
		return GU_DIAG(-ENOMEM);
	}
	return 0;
}

struct tu_bl_dmem_desc {
	u32 reserved[4];
	u32 signature[4];
	u32 ctx_dma;
	u32 code_dma_lo;
	u32 code_dma_hi;
	u32 ns_code_off;
	u32 ns_code_size;
	u32 sec_code_off;
	u32 sec_code_size;
	u32 code_entry_point;
	u32 data_dma_lo;
	u32 data_dma_hi;
	u32 data_size;
	u32 argc;
	u32 argv;
};

static int gsp_fwsec_frts(struct tu_work *w)
{
	size_t mapped;
	u8 *rom = NULL;
	struct turing_unlock_fwsec fw;
	struct tu_bl_dmem_desc bldesc = { 0 };
	u32 trans, hwcfg, imem_blks, dst_blk, cpuctl, scratch, wpr_lo, wpr_hi;
	u64 frts = w->layout.frts_offset;
	int ret;

	wpr_hi = rd(w, 0x1fa828);
	wpr_lo = rd(w, 0x1fa824);
	if ((wpr_hi >> 4) && (wpr_lo >> 4) == (u32)(frts >> 12)) {
		GU_NOTE("FWSEC: WPR2 already up at %#x:%#x\n", wpr_hi, wpr_lo);
		return 0;
	}
	if (w->bar_len < 0x300000 + 0x1a)
		return GU_DIAG(-ENODEV);
	mapped = min_t(size_t, 1024 * 1024, w->bar_len - 0x300000);
	rom = kvmalloc(mapped, GFP_KERNEL);
	if (!rom)
		return GU_DIAG(-ENOMEM);
	memcpy_fromio(rom, w->bar + 0x300000, mapped);
	ret = turing_unlock_vbios_fwsec(rom, mapped, &fw);
	if (ret)
		goto out;
	if (fw.desc_version != 2) {
		ret = GU_DIAG(-EOPNOTSUPP);
		goto out;
	}
	/* Patch FRTS command into VBIOS image buffer before copying to DMA */
	ret = turing_unlock_fwsec_patch_frts(rom + fw.image_off, &fw, frts);
	if (ret)
		goto out;
	w->fwsec_code_size = (fw.imem_size + 255u) & ~255u;
	w->fwsec_data_size = (fw.dmem_size + 255u) & ~255u;
	ret = alloc_dma(w, "fwsec-code", w->fwsec_code_size, &w->fwsec_code_cpu, &w->fwsec_code_dma);
	if (ret)
		goto out;
	ret = alloc_dma(w, "fwsec-data", w->fwsec_data_size, &w->fwsec_data_cpu, &w->fwsec_data_dma);
	if (ret)
		goto out;
	memset(w->fwsec_code_cpu, 0, w->fwsec_code_size);
	memcpy(w->fwsec_code_cpu + fw.imem_pa, rom + fw.image_off, fw.imem_size);
	memset(w->fwsec_data_cpu, 0, w->fwsec_data_size);
	memcpy(w->fwsec_data_cpu + fw.dmem_pa, rom + fw.image_off + fw.data_off, fw.dmem_size);
	dma_wmb();

	bldesc.ctx_dma = 4;
	bldesc.code_dma_lo = lower_32_bits(w->fwsec_code_dma);
	bldesc.code_dma_hi = upper_32_bits(w->fwsec_code_dma);
	bldesc.ns_code_off = fw.imem_pa;
	bldesc.ns_code_size = fw.imem_ns_size;
	bldesc.sec_code_off = fw.imem_sec_pa;
	bldesc.sec_code_size = fw.imem_sec_size;
	bldesc.code_entry_point = 0;
	bldesc.data_dma_lo = lower_32_bits(w->fwsec_data_dma);
	bldesc.data_dma_hi = upper_32_bits(w->fwsec_data_dma);
	bldesc.data_size = fw.dmem_size;

	ret = flcn_reset(w, GSP_BASE);
	if (ret)
		goto out;
	/* kflcnDisableCtxReq */
	trans = rd(w, GSP_FBIF + 0x24);
	if (bad(trans)) {
		ret = GU_DIAG(-EIO);
		goto out;
	}
	wr(w, GSP_FBIF + 0x24, trans | (1u << 7));
	wr(w, GSP_BASE + 0x10c, 0);
	/* s_setupLoaderAperture: dmaIdx=4 -> coherent sysmem, physical */
	trans = rd(w, GSP_FBIF + 4 * 4);
	if (bad(trans)) {
		ret = GU_DIAG(-EIO);
		goto out;
	}
	wr(w, GSP_FBIF + 4 * 4, (trans & ~7u) | 5u);

	flcn_pio_dmem(w, GSP_BASE, 0, &bldesc, sizeof(bldesc));
	hwcfg = rd(w, GSP_BASE + 0x108);
	imem_blks = hwcfg & 0x1ffu;
	if (bad(hwcfg) || imem_blks < 2) {
		ret = GU_DIAG(-ENODEV);
		goto out;
	}
	dst_blk = imem_blks - 2u; /* blCodeSize = 0x200 = 2 blocks */
	GU_NOTE("FWSEC loader: hwcfg=%#x imem_blks=%u dst_blk=%u frts=%#llx\n",
		hwcfg, imem_blks, dst_blk, (unsigned long long)frts);
	flcn_pio_imem(w, GSP_BASE, dst_blk << 8, w->bl_fw->data, 0x200u,
		      false, 0xfd00u);
	wr(w, GSP_BASE + 0x104, 0xfd00u); /* BOOTVEC = 0xfd00 */
	wr(w, GSP_BASE + 0x40, 0);
	wr(w, GSP_BASE + 0x44, 0);
	cpuctl = rd(w, GSP_BASE + 0x100);
	if (bad(cpuctl)) {
		ret = GU_DIAG(-EIO);
		goto out;
	}
	w->gsp_started = true;
	if (cpuctl & (1u << 6))
		wr(w, GSP_BASE + 0x130, 1u << 1);
	else
		wr(w, GSP_BASE + 0x100, 1u << 1);
	ret = poll(w, GSP_BASE + 0x100, 1u << 4, 1u << 4, 5000000, true);
	scratch = rd(w, 0x001400 + 0x0e * 4);
	wpr_lo = rd(w, 0x1fa824);
	wpr_hi = rd(w, 0x1fa828);
	GU_NOTE("FWSEC done: ret=%d mb0=%#x mb1=%#x scratch0e=%#x wpr2=%#x:%#x\n",
		ret, rd(w, GSP_BASE + 0x40), rd(w, GSP_BASE + 0x44),
		scratch, wpr_hi, wpr_lo);
	if (ret)
		goto out;
	if ((scratch >> 16) || !(wpr_hi >> 4) || (wpr_lo >> 4) != (u32)(frts >> 12)) {
		GU_ERROR("FWSEC FRTS check failed: scratch=%#x wpr2=%#x:%#x want_lo=%#x\n",
			 scratch, wpr_hi, wpr_lo, (u32)(frts >> 12));
		ret = GU_DIAG(-EIO);
	}
out:
	kvfree(rom);
	return ret;
}

static int sec_dma(struct tu_work *w, u32 dest, u32 mem_off, dma_addr_t src, u32 size, u32 cmd)
{
	u32 done = 0;
	int ret;

	if (!size || ((size | dest | mem_off | src) & 255) ||
	    (u64)dest + size > (1ull << 24) || (u64)mem_off + size > (1ull << 32) ||
	    src >= (1ull << 49))
		return GU_DIAG(-EINVAL);
	ret = poll(w, SEC_BASE + 0x118, 1, 0, 1000000, true);
	if (ret)
		return GU_DIAG(ret);
	wr(w, SEC_BASE + 0x110, lower_32_bits(src >> 8));
	wr(w, SEC_BASE + 0x128, upper_32_bits(src >> 8) & 0x1ff);
	while (done < size) {
		ret = poll(w, SEC_BASE + 0x118, 1, 0, 1000000, true);
		if (ret)
			return GU_DIAG(ret);
		wr(w, SEC_BASE + 0x114, dest);
		wr(w, SEC_BASE + 0x11c, mem_off);
		wr(w, SEC_BASE + 0x118, cmd);
		done += 256;
		dest += 256;
		mem_off += 256;
	}
	return GU_DIAG(poll(w, SEC_BASE + 0x118, 2, 2, 1000000, true));
}

/* Nouveau tu102_sec2 uses gm200_flcn_bind_inst/gm200_flcn_fw_load.
 * This is their normal VID instance handshake, with readback and bounded
 * waits. Only our separate temporary instance is bound, without native RM.
 */
static int bind_ns_probe_context(struct tu_work *w)
{
	u32 instance = (u32)(w->loader_instance_addr >> 12), ctl;
	int ret;

	if (w->pdev->driver || !instance || w->loader_instance_addr >= (8ull << 30))
		return GU_DIAG(-EINVAL);
	wr(w, SEC_FBIF + 4, rd(w, SEC_FBIF + 4) & ~7u);
	wr(w, SEC_BASE + 0x10c, 1); /* REQUIRE_CTX */
	ctl = rd(w, SEC_FBIF + 0x24) & ~(1u << 7);
	if (w->loader_native_fbif) {
		/* Exact measured native value, not an inferred field meaning.
		 * Restrict the comparison to the observed 0x110/0x10 states.
		 * The staging register is restored before any driver load.
		 */
		if (ctl != 0x110 && ctl != 0x10)
			return GU_DIAG(-EINVAL);
		GU_NOTE("NS_VM_NATIVE_FBIF_CONTROL: before=%#x native_capture=0x10 (bit 0x100 semantics unresolved)\n", ctl);
		ctl = 0x10;
	}
	wr(w, SEC_FBIF + 0x24, ctl);
	GU_NOTE("NS_VM_BIND_SETUP: wanted_fbif=%#x observed_fbif=%#x trans1=%#x dmactl=%#x\n",
		ctl, rd(w, SEC_FBIF + 0x24), rd(w, SEC_FBIF + 4), rd(w, SEC_BASE + 0x10c));
	if ((rd(w, SEC_FBIF + 4) & 7u) || rd(w, SEC_BASE + 0x10c) != 1 ||
	    rd(w, SEC_FBIF + 0x24) != ctl)
		return GU_DIAG(-EACCES);
	wr(w, SEC_BASE + 0x48, rd(w, SEC_BASE + 0x48) | 1u);
	wr(w, SEC_BASE + 0x54, (1u << 30) | instance);
	wr(w, SEC_BASE + 0x90, rd(w, SEC_BASE + 0x90) | (1u << 16));
	wr(w, SEC_BASE + 0xa4, rd(w, SEC_BASE + 0xa4) | 8u);
	ret = poll(w, SEC_BASE + 0xdc, 0x7000, 0x5000, 100000, true);
	GU_NOTE("NS_VM_BIND_PAUSE: status=%d debug=%#x irq=%#x next=%#x\n",
		ret, rd(w, SEC_BASE + 0xdc), rd(w, SEC_BASE + 8), rd(w, SEC_BASE + 0x54));
	if (ret)
		return ret;
	wr(w, SEC_BASE + 4, 8u); /* acknowledge our ctxsw request */
	wr(w, SEC_BASE + 0x58, rd(w, SEC_BASE + 0x58) | 2u);
	ret = poll(w, SEC_BASE + 0xdc, 0x7000, 0, 100000, true);
	GU_NOTE("NS_VM_BIND_DONE: status=%d debug=%#x current=%#x instblk=%#x pause=%#x trans1=%#x dmactl=%#x fbif=%#x\n",
		ret, rd(w, SEC_BASE + 0xdc), rd(w, SEC_BASE + 0x50), rd(w, SEC_FBIF + 0x20),
		rd(w, SEC_BASE + 0x5c), rd(w, SEC_FBIF + 4), rd(w, SEC_BASE + 0x10c), rd(w, SEC_FBIF + 0x24));
	if (!ret && (rd(w, SEC_FBIF + 0x20) != instance ||
	    rd(w, SEC_BASE + 0x50) != ((1u << 30) | instance)))
		ret = -EIO;
	return ret;
}

static int sec_hs_fire(struct tu_work *w, u32 arg0, u32 arg1, bool unload, bool loader)
{
	const struct turing_unlock_booter_hdr *h = &w->hdr;
	u32 trans, cpuctl = 0, plm = 0, mb0, mb1, saw_running = 0;
	ktime_t deadline;
	int ret;

	ret = sec_reset(w);
	if (ret)
		return GU_DIAG(ret);
	/* kflcnWaitForResetToFinish: IMEM/DMEM scrubbing done (bits read 0). */
	ret = poll(w, SEC_BASE + 0x10c, 0x6, 0, 1000000, true);
	if (ret)
		return GU_DIAG(ret);
	/* kflcnDisableCtxReq: FBIF_CTL.ALLOW_PHYS_NO_CTX + DMACTL := 0. */
	trans = rd(w, SEC_FBIF + 0x24);
	if (bad(trans))
		return GU_DIAG(-EIO);
	wr(w, SEC_FBIF + 0x24, trans | (1u << 7));
	wr(w, SEC_BASE + 0x10c, 0);
	/* TRANSCFG(0) = coherent sysmem, physical (staging aperture). Writable
	 * in the post-FLR no-RM state this module requires. */
	trans = rd(w, SEC_FBIF);
	if (bad(trans))
		return GU_DIAG(-ENODEV);
	wr(w, SEC_FBIF, (trans & ~7u) | 5u);
	trans = rd(w, SEC_FBIF);
	if (bad(trans) || (trans & 7u) != 5u)
		return GU_DIAG(-EIO);
	dma_wmb();

	/* s_prepareHsFalconDirect: PIO staging of the three regions. */
	if (loader) {
		struct tu_bl_dmem_desc desc = { 0 };
		u64 code_dma = w->loader_virtual_control ? 0x1000 :
			       (w->loader_fb_control ? w->loader_payload_addr : w->booter_dma);
		u64 data_dma = code_dma + h->os_data_off;
		u32 imem_blocks = rd(w, SEC_BASE + 0x108) & 0x1ffu;
		u32 ctx = w->loader_virtual_control ? 1 : 4;
		u32 cfg = w->loader_virtual_control ? 0 : (w->loader_fb_control ? 4 : 5);

		if (imem_blocks < 2)
			return GU_DIAG(-EINVAL);
		/* Same byte descriptor and first 512 loader bytes observed in RM.
		 * The source s_setupLoader uses byte addresses, ctxDma=4 here
		 * selects our coherent sysmem allocation. Native uses ctxDma=1;
		 * its mapping requires separate TRANSCFG/context verification.
		 */
		desc.ctx_dma = ctx;
		desc.code_dma_lo = lower_32_bits(code_dma);
		desc.code_dma_hi = upper_32_bits(code_dma);
		desc.ns_code_off = h->os_code_off;
		desc.ns_code_size = h->os_code_size;
		desc.sec_code_off = h->app_code_off;
		desc.sec_code_size = h->app_code_size;
		desc.data_dma_lo = lower_32_bits(data_dma);
		desc.data_dma_hi = upper_32_bits(data_dma);
		desc.data_size = h->os_data_size;
		trans = rd(w, SEC_FBIF + ctx * 4);
		if (bad(trans))
			return GU_DIAG(-EIO);
		wr(w, SEC_FBIF + ctx * 4, (trans & ~7u) | cfg);
		if ((rd(w, SEC_FBIF + ctx * 4) & 7u) != cfg)
			return GU_DIAG(-EACCES);
		if (w->loader_virtual_control) {
			ret = bind_ns_probe_context(w);
			if (ret)
				return ret;
		}
		sec_pio_dmem(w, 0, &desc, sizeof(desc));
		sec_pio_imem(w, (imem_blocks - 2) << 8, w->bl_fw->data, 512, false, 0xfd00);
		GU_NOTE("SEC2_GENERIC_LOADER: dst=%#x tag=0xfd00 size=512 code=%#llx data=%#llx ctx=%u trans=%#x\n",
			(imem_blocks - 2) << 8, (unsigned long long)code_dma,
			(unsigned long long)data_dma, ctx, rd(w, SEC_FBIF + ctx * 4));
		goto staged;
	}
	sec_pio_imem(w, 0, w->booter_cpu + h->os_code_off, h->os_code_size,
		     false, h->os_code_off);
	sec_pio_imem(w, (h->os_code_size + 255u) & ~255u,
		     w->booter_cpu + h->app_code_off, h->app_code_size,
		     true, h->app_code_off);
	sec_pio_dmem(w, 0, w->booter_cpu + h->os_data_off, h->os_data_size);
	{
		u32 saved_imemc = rd(w, SEC_BASE + 0x180);
		u32 words[4], i;

		for (i = 0; i < ARRAY_SIZE(words); i++) {
			wr(w, SEC_BASE + 0x180, i * 4);
			words[i] = rd(w, SEC_BASE + 0x184);
		}
		wr(w, SEC_BASE + 0x180, saved_imemc);
		GU_NOTE("imem PIO positive control: %08x %08x %08x %08x match=%u\n",
			words[0], words[1], words[2], words[3],
			!memcmp(words, w->booter_cpu, sizeof(words)));
	}

	/* Verify staging by DMAing falcon memory back (DMATRFCMD.WRITE=1).
	 * Secure IMEM pages read back as zeros by design; check the NS stub
	 * and the patched signature in DMEM. */
	{
		void *rb;
		dma_addr_t rb_dma;

		rb = dma_alloc_coherent(&w->pdev->dev, 256, &rb_dma, GFP_KERNEL);
		if (rb) {
			u32 *s = rb;
			bool ok_ns, ok_dmem;

			memset(rb, 0xa5, 256);
			ret = sec_dma(w, 0, 0, rb_dma, 256,
				      TU_DMA_CMD_IMEM_NS | (1u << 5));
			if (ret) {
				dma_free_coherent(&w->pdev->dev, 256, rb, rb_dma);
				return GU_DIAG(ret);
			}
			ok_ns = !memcmp(rb, w->booter_cpu, 16);
			GU_NOTE("imem ns readback: %08x %08x %08x %08x match=%u\n",
				s[0], s[1], s[2], s[3], ok_ns);
			memset(rb, 0xa5, 256);
			ret = sec_dma(w, h->patch_loc - h->os_data_off, 0, rb_dma,
				      256, TU_DMA_CMD_DMEM | (1u << 5));
			if (ret) {
				dma_free_coherent(&w->pdev->dev, 256, rb, rb_dma);
				return GU_DIAG(ret);
			}
			ok_dmem = !memcmp(rb, w->booter_cpu + h->patch_loc, 16);
			GU_NOTE("dmem sig readback: %08x %08x %08x %08x match=%u\n",
				s[0], s[1], s[2], s[3], ok_dmem);
			dma_free_coherent(&w->pdev->dev, 256, rb, rb_dma);
			if (!ok_ns || !ok_dmem)
				GU_NOTE("staging readback unverified (DMA aperture locked?)\n");
		}
	}

staged:
	wr(w, SEC_BASE + 0x104, loader ? 0xfd00 : 0); /* NS stub or generic loader tag */
	wr(w, SEC_BASE + 0x40, arg0);
	wr(w, SEC_BASE + 0x44, arg1);
	cpuctl = rd(w, SEC_BASE + 0x100);
	if (bad(cpuctl))
		return GU_DIAG(-EIO);
	GU_NOTE("sec fire: unload=%u loader=%u cpuctl=%#x arg=%#x:%#x\n",
		unload, loader, cpuctl, arg1, arg0);
	w->sec_quiesced = false;
	w->sec_started = true;
	if (cpuctl & (1u << 6))
		wr(w, SEC_BASE + 0x130, 1u << 1);
	else
		wr(w, SEC_BASE + 0x100, 1u << 1);

	/* The payload must finish its mutex release and normal main handoff. */
	deadline = ktime_add_us(ktime_get(), 5000000);
	for (;;) {
		cpuctl = rd(w, SEC_BASE + 0x100);
		if (bad(cpuctl))
			return GU_DIAG(-EIO);
		if (cpuctl & (1u << 4))
			break;
		if (ktime_compare(ktime_get(), deadline) >= 0) {
			GU_ERROR("sec fire timeout: cpuctl=%#x dmactl=%#x plm=%#x mb=%#x:%#x ever_ran=%u\n",
				 cpuctl, rd(w, SEC_BASE + 0x10c), rd(w, TU_FEAT_PLM),
				 rd(w, SEC_BASE + 0x44), rd(w, SEC_BASE + 0x40), saw_running);
			return GU_DIAG(-ETIMEDOUT);
		}
		if (cpuctl != 0x20)
			saw_running = 1;
		udelay(2);
	}
	plm = rd(w, TU_FEAT_PLM);
	mb0 = rd(w, SEC_BASE + 0x40);
	mb1 = rd(w, SEC_BASE + 0x44);
	GU_NOTE("sec done: unload=%u halted=%u plm=%#x mailbox=%#x:%#x\n",
		unload, !!(cpuctl & (1u << 4)), plm, mb1, mb0);
	if (plm != (w->stock_handoff ? TU_FEAT_PLM_STOCK : ~0u) || mb0 || (!unload && mb1)) {
		GU_ERROR("sec fire failed: halted=%u mb0=%#x plm=%#x\n",
			 !!(cpuctl & (1u << 4)), mb0, plm);
		return -EIO;
	}
	return 0;
}

/* Diagnostic only: RM normally skips Unload when WPR2 is already down.
 * Use the signed, unchanged production image and NORMAL unload mailboxes.
 * Completion and selector/WPR retention must be checked before handoff.
 */
/* Temporary NS probe storage. Both engines are quiesced, WPR2 is down and
 * no driver owns FB. Default uses the measured non-WPR heap. The fixed native
 * address control uses the former Booter WPR heap, below its GSP image.
 * Preserve all scratch bytes/window and verify every readback. No active
 * WPR bounds/security fields or native driver page tables are changed.
 */
static int ns_probe_fb(struct tu_work *w, u32 *backup, const u32 *image, u32 size, bool restore)
{
	u32 saved = rd(w, 0x1700), window, i, observed;
	const u32 *source = restore ? backup : image;
	u64 addr = w->loader_fb_addr;
	int ret = 0;

	if (w->pdev->driver || w->bar_len < 0x710000 || bad(saved) ||
	    (w->gsp_started && !w->gsp_quiesced) ||
	    (w->sec_started && !w->sec_quiesced) ||
	    !size || (size & 3) || size > 0x10000 ||
	    ((addr & 0xffffu) + size > 0x10000) || rd(w, 0x1fa828) ||
	    rd(w, 0x1fa824) != TU_WPR2_LO_DOWN)
		return GU_DIAG(-EINVAL);
	if (w->loader_boundary) {
		u64 expected = w->loader_boundary == 1 ? w->layout.wpr_start - 0x1000 :
			       (w->loader_boundary == 2 ? w->layout.wpr_start : w->layout.heap_offset);

		if (w->loader_boundary > 3 || size != 512 || addr != expected ||
		    w->layout_in.usable_fb != (8ull << 30) ||
		    w->layout.wpr_start != 0x1f8900000ull ||
		    w->layout.heap_offset != 0x1f8a00000ull ||
		    addr < w->layout.nonwpr_start || addr >= w->layout.gsp_offset ||
		    w->layout.gsp_offset - addr < size)
			return GU_DIAG(-EINVAL);
	} else if (w->loader_native_addresses || w->loader_native_physical) {
		/* Explicitly restrict writes in the former WPR heap to this single
		 * captured pair on the pinned 8-GiB layout, after full quiescence.
		 */
		if ((addr & 0xffffu) || addr != 0x1fdf90000ull || size != 0x8000 ||
		    w->layout_in.usable_fb != (8ull << 30))
			return GU_DIAG(-EINVAL);
		if (w->small_wpr_heap) {
			if (w->layout.nonwpr_start != 0x1fdf00000ull ||
			    w->layout.wpr_start != 0x1fe000000ull ||
			    addr < w->layout.nonwpr_start || addr >= w->layout.wpr_start ||
			    w->layout.wpr_start - addr < size)
				return GU_DIAG(-EINVAL);
		} else if (addr < w->layout.heap_offset || addr >= w->layout.gsp_offset ||
			   w->layout.gsp_offset - addr < size) {
			return GU_DIAG(-EINVAL);
		}
	} else if ((addr & 0xffffu) || addr < w->layout.nonwpr_start || addr >= w->layout.wpr_start ||
		   w->layout.wpr_start - addr < size) {
		return GU_DIAG(-EINVAL);
	}
	window = (saved & ~0x03ffffffu) | (u32)(addr >> 16);
	wr(w, 0x1700, window);
	if (rd(w, 0x1700) != window) {
		ret = -EACCES;
		goto out_window;
	}
	for (i = 0; i < size / 4; i++) {
		if (!restore)
			backup[i] = rd(w, 0x700000 + (addr & 0xffffu) + i * 4);
		wr(w, 0x700000 + (addr & 0xffffu) + i * 4, source[i]);
		observed = rd(w, 0x700000 + (addr & 0xffffu) + i * 4);
		if (observed != source[i]) {
			ret = -EIO;
			break;
		}
	}
out_window:
	wr(w, 0x1700, saved);
	if (rd(w, 0x1700) != saved)
		ret = -EIO;
	GU_NOTE("NS_LOADER_FB_%s: addr=%#llx size=%u window_restored=%u status=%d\n",
		restore ? "RESTORE" : "STAGE", (unsigned long long)addr, size,
		rd(w, 0x1700) == saved, ret);
	return ret;
}

static void ns_probe_vm_image(struct tu_work *w, u32 *image)
{
	u64 base = w->loader_fb_addr, pd3 = base + 0x1000;
	u32 instance_offset = w->loader_instance_addr - base;
	u32 payload_offset = w->loader_payload_addr - base;
	u32 i;

	/* Native 610 RAMIN layout / GP100 version-2 tables: full instance
	 * page, four directory pages, one PT4K, one payload page. Only VA
	 * 0x1000 is mapped. The code/data source share that 4K leaf.
	 */
	image[(instance_offset + 0x200) / 4] = lower_32_bits(pd3) | (1u << 10) | (1u << 11);
	image[(instance_offset + 0x204) / 4] = upper_32_bits(pd3);
	image[(instance_offset + 0x208) / 4] = 0x20000fffu; /* same bounded native ADR_LIMIT */
	for (i = 1; i <= 3; i++)
		((u64 *)image)[i * 0x1000 / 8] = (((base + (i + 1) * 0x1000) >> 12) << 8) | 2u;
	((u64 *)image)[0x4000 / 8 + 1] = (((base + 0x5000) >> 12) << 8) | 2u;
	((u64 *)image)[0x5000 / 8 + 1] = ((w->loader_payload_addr >> 12) << 8) | 1u | (6ull << 56);
	memcpy((u8 *)image + payload_offset, w->booter_cpu, 512);
	GU_NOTE("NS_VM_IMAGE: instance=%#llx pd3=%#llx pt4k=%#llx codeVA=0x1000 dataVA=0x1100 payloadPA=%#llx pte=%#llx\n",
		(unsigned long long)w->loader_instance_addr, (unsigned long long)pd3, (unsigned long long)(base + 0x5000),
		(unsigned long long)w->loader_payload_addr, ((u64 *)image)[0x5000 / 8 + 1]);
}

static int run_ns_loader_control(struct tu_work *w)
{
	static const u8 probe[] = { 0x40, 0x80, 0x00, 0xd1, 0x01, 0xde,
		0xc0, 0x40, 0xa0, 0x01, 0xf8, 0x02 };
	u32 saved_dmemc, marker, *backup = NULL, *image = NULL;
	bool native = w->loader_native_addresses || w->loader_native_physical;
	u32 size = native ? 0x8000 : (w->loader_virtual_control ? 0x7000 : 512);
	int ret, cleanup;

	/* Native loader starts with SP=0x4000, so keep data far below it.
	 * NS target from firmware/ns_loader_probe.fuc: internal DMEM marker,
	 * then EXIT. No BAR writes; verify execution, not just reset HALTED.
	 * This checks generic-loader execution/sysmem DMA, not ACR completion.
	 */
	memset(w->booter_cpu, 0, TU_BOOTER_IMAGE_SIZE);
	memcpy(w->booter_cpu, probe, sizeof(probe));
	memset(&w->hdr, 0, sizeof(w->hdr));
	w->hdr.os_code_size = 256;
	w->hdr.os_data_off = 256;
	w->hdr.os_data_size = 256;
	w->hdr.app_code_off = 256;
	if (w->loader_fb_control) {
		w->loader_fb_addr = native ? 0x1fdf90000ull : w->layout.nonwpr_start;
		if (w->loader_boundary)
			w->loader_fb_addr = w->loader_boundary == 1 ? w->layout.wpr_start - 0x1000 :
				(w->loader_boundary == 2 ? w->layout.wpr_start : w->layout.heap_offset);
		w->loader_instance_addr = w->loader_fb_addr + (w->loader_native_addresses ? 0x6000 : 0);
		w->loader_payload_addr = w->loader_fb_addr + (native ? 0x7000 : (w->loader_virtual_control ? 0x6000 : 0));
		if (w->loader_boundary)
			GU_NOTE("NS_BOUNDARY_CONTROL: point=%u sourcePA=%#llx size=512 former_wpr=%#llx former_heap=%#llx WPR2=%#x:%#x\n",
				w->loader_boundary, (unsigned long long)w->loader_payload_addr,
				(unsigned long long)w->layout.wpr_start, (unsigned long long)w->layout.heap_offset,
				rd(w, 0x1fa828), rd(w, 0x1fa824));
		if (native)
			GU_NOTE("NS_NATIVE_ADDRESSES: scratch=%#llx bytes=%u instance=%#llx payload=%#llx former_heap=%#llx:%#llx WPR2=%#x:%#x (no native RM)\n",
				(unsigned long long)w->loader_fb_addr, size,
				(unsigned long long)w->loader_instance_addr, (unsigned long long)w->loader_payload_addr,
				(unsigned long long)w->layout.heap_offset, (unsigned long long)w->layout.gsp_offset,
				rd(w, 0x1fa828), rd(w, 0x1fa824));
		backup = kvzalloc(size, GFP_KERNEL);
		image = kvzalloc(size, GFP_KERNEL);
		if (!backup || !image) {
			ret = -ENOMEM;
			goto out_probe;
		}
		if (w->loader_virtual_control)
			ns_probe_vm_image(w, image);
		else
			memcpy((u8 *)image + (w->loader_payload_addr - w->loader_fb_addr), w->booter_cpu, 512);
		ret = ns_probe_fb(w, backup, image, size, false);
		if (ret)
			goto out_probe;
	}
	GU_NOTE("NS_LOADER_CONTROL_BEGIN: target=DMEM marker + EXIT, %s %s DMA, selectors unchanged\n",
		w->loader_virtual_control ? "virtual" : "physical",
		w->loader_fb_control ? "local FB" : "coherent sysmem");
	GU_NOTE("NS_REGION_BEFORE: sec630=%#x sec634=%#x sec638=%#x sec63c=%#x mmu81c=%#x mmu820=%#x mmu830=%#x mmu834=%#x mmu838=%#x mmu83c=%#x fault_status=%#x fault_info=%#x\n",
		rd(w, 0x840630), rd(w, 0x840634), rd(w, 0x840638), rd(w, 0x84063c),
		rd(w, 0x1fa81c), rd(w, 0x1fa820), rd(w, 0x1fa830), rd(w, 0x1fa834), rd(w, 0x1fa838), rd(w, 0x1fa83c),
		rd(w, 0xb83094), rd(w, 0xb83090));
	ret = sec_hs_fire(w, 0, 0, true, true);
	if (ret) {
		if (w->loader_fb_control)
			GU_NOTE("NS_LOADER_FB_FAULT_RAW: status=%#x info=%#x addr=%#x:%#x instance=%#x:%#x\n",
				rd(w, 0xb83094), rd(w, 0xb83090), rd(w, 0xb83084), rd(w, 0xb83080),
				rd(w, 0xb8308c), rd(w, 0xb83088));
		/* No FB restore while SEC2 may be running; error-path FLR below
		 * ends the test and discards its temporary scratch contents.
		 */
		goto out_probe;
	}
	w->sec_quiesced = true;
	saved_dmemc = rd(w, SEC_BASE + 0x1c0);
	wr(w, SEC_BASE + 0x1c0, 0x80);
	marker = rd(w, SEC_BASE + 0x1c4);
	wr(w, SEC_BASE + 0x1c0, saved_dmemc);
	GU_NOTE("NS_LOADER_CONTROL_END: halted=1 marker=%#x SS0=%#x SS1=%#x WPR2=%#x:%#x\n",
		marker, rd(w, TU_FEAT_SS0), rd(w, TU_FEAT_SS1), rd(w, 0x1fa828), rd(w, 0x1fa824));
	if (w->loader_fb_control) {
		if (w->loader_virtual_control) {
			/* Drop our bound instance before restoring its tables. */
			cleanup = sec_reset(w);
			if (cleanup) {
				ret = cleanup;
				goto out_probe;
			}
		}
		cleanup = ns_probe_fb(w, backup, image, size, true);
		if (cleanup) {
			ret = cleanup;
			goto out_probe;
		}
	}
	if (marker != 0x40c0de01 || rd(w, TU_FEAT_SS0) != (w->locked_control ? 0 : TU_SS0_UNLOCK) ||
	    rd(w, TU_FEAT_SS1) != (w->locked_control ? 0 : TU_SS1_UNLOCK) ||
	    rd(w, TU_FEAT_READOUT) != w->expected_readout || rd(w, 0x1fa828))
		ret = GU_DIAG(-EIO);
out_probe:
	kvfree(backup);
	kvfree(image);
	return ret;
}

static int run_signed_unload(struct tu_work *w)
{
	int ret = turing_unlock_unload_parse(w->unload_fw, &w->hdr);

	if (ret)
		return ret;
	memset(w->booter_cpu, 0, TU_BOOTER_IMAGE_SIZE);
	memcpy(w->booter_cpu, w->unload_fw->data + 72, TU_UNLOAD_IMAGE_SIZE);
	ret = turing_unlock_booter_patch(w->booter_cpu, TU_UNLOAD_IMAGE_SIZE, &w->hdr,
		w->unload_fw->data + 72 + TU_UNLOAD_IMAGE_SIZE, TU_BOOTER_SIG_TOTAL, 0);
	if (ret)
		return ret;
	if (w->unload_before_down &&
	    (rd(w, 0x1fa824) != w->preserved_wpr_lo ||
	     rd(w, 0x1fa828) != w->preserved_wpr_hi))
		return GU_DIAG(-EIO);
	GU_NOTE("SIGNED_UNLOAD_BEGIN: NORMAL 0xff:0xff before_down=%u WPR2=%#x:%#x\n",
		w->unload_before_down, rd(w, 0x1fa828), rd(w, 0x1fa824));
	ret = sec_hs_fire(w, 0xff, 0xff, true, false);
	if (ret)
		return ret;
	w->sec_quiesced = true;
	GU_NOTE("SIGNED_UNLOAD_END: SS0=%#x SS1=%#x READOUT=%#x WPR2=%#x:%#x RESET_PLM=%#x\n",
		rd(w, TU_FEAT_SS0), rd(w, TU_FEAT_SS1), rd(w, TU_FEAT_READOUT),
		rd(w, 0x1fa828), rd(w, 0x1fa824), rd(w, SEC_BASE + 0x3c4));
	if (rd(w, 0x1fa828) || rd(w, TU_FEAT_SS0) != (w->locked_control ? 0 : TU_SS0_UNLOCK) ||
	    rd(w, TU_FEAT_SS1) != (w->locked_control ? 0 : TU_SS1_UNLOCK) ||
	    rd(w, TU_FEAT_READOUT) != w->expected_readout)
		return GU_DIAG(-EIO);
	return 0;
}

/* Controlled ordering variant: the verified canonical ROP data contains
 * two literal WPR2-bound writes. Replace only their values with the actual
 * FWSEC FRTS bounds, so signed Unload receives an up region. No new register
 * addresses, permissions or ROP targets. Do not load native RM until signed
 * Unload and the existing down/selector/completion checks have passed.
 */
static int preserve_wpr_before_unload(struct tu_work *w)
{
	u32 *payload = w->v67_cpu;
	u32 lo = rd(w, 0x1fa824), hi = rd(w, 0x1fa828);

	if (!w->locked_control || !w->unload_fw || bad(lo) || bad(hi) ||
	    !hi || (lo >> 4) != (w->layout.frts_offset >> 12) ||
	    (hi >> 4) < (lo >> 4) ||
	    payload[0xbb7c / 4] != 0 ||
	    payload[0xbb98 / 4] != 0x001fa828u ||
	    payload[0xbbdc / 4] != TU_WPR2_LO_DOWN ||
	    payload[0xbbf8 / 4] != 0x001fa824u)
		return GU_DIAG(-EINVAL);
	if (w->unload_full_wpr) {
		/* Only change the two existing payload values. Use the complete
		 * 128-KiB-aligned interval described by this run's packed metadata.
		 * HI is the inclusive last aligned block, matching measured FRTS.
		 * This establishes bounds, not proof of every normal GSP state.
		 */
		u32 full_lo = (u32)(w->layout.wpr_start >> 8);
		u32 full_hi = (u32)((w->layout.wpr_end - 0x20000) >> 8);

		if (w->layout_in.usable_fb != (8ull << 30) ||
		    w->layout.wpr_start != 0x1f8900000ull ||
		    w->layout.wpr_end != 0x1fff00000ull ||
		    (w->layout.wpr_start & 0x1ffff) ||
		    (w->layout.wpr_end & 0x1ffff) || hi != full_hi || full_lo >= full_hi)
			return GU_DIAG(-EINVAL);
		GU_NOTE("WPR2_FULL_BOUNDS_CONTROL: measured_frts=%#x:%#x planned_full=%#x:%#x metadata_wpr=%#llx:%#llx heap=%#llx:%#llx\n",
			hi, lo, full_hi, full_lo,
			(unsigned long long)w->layout.wpr_start, (unsigned long long)w->layout.wpr_end,
			(unsigned long long)w->layout.heap_offset, (unsigned long long)w->layout.gsp_offset);
		lo = full_lo;
		hi = full_hi;
	}
	w->preserved_wpr_lo = lo;
	w->preserved_wpr_hi = hi;
	payload[0xbb7c / 4] = hi;
	payload[0xbbdc / 4] = lo;
	dma_wmb();
	GU_NOTE("WPR2_ORDER_CONTROL: two payload values replaced, HI[0xbb7c]=%#x LO[0xbbdc]=%#x; signed Unload required\n",
		hi, lo);
	return 0;
}

/* Host cleanup runs only after signed firmware has halted and released ACR.
 * Mirror the existing cmpunlocker handoff: a stopped fresh SEC2, empty DMEM,
 * a host-reset window, and stock FECS protection over the unlocked selectors.
 */
static int prepare_driver_handoff(struct tu_work *w)
{
	u32 i, reset_plm;
	int ret;

	if (!(rd(w, SEC_BASE + 0x100) & (1u << 4)))
		return GU_DIAG(-EBUSY);
	reset_plm = rd(w, SEC_BASE + 0x3c4);
	GU_NOTE("handoff before: reset_plm=%#x wpr2=%#x:%#x\n",
		reset_plm, rd(w, 0x1fa828), rd(w, 0x1fa824));
	wr(w, SEC_BASE + 0x3c4, 0xff);
	if (rd(w, SEC_BASE + 0x3c4) != 0xff)
		return GU_DIAG(-EIO);
	w->sec_quiesced = false;
	ret = sec_reset(w);
	if (ret)
		return ret;
	if (!(rd(w, SEC_BASE + 0x100) & (1u << 4)))
		return GU_DIAG(-EBUSY);
	w->sec_quiesced = true;
	wr(w, SEC_BASE + 0x1c0, 1u << 24);
	for (i = 0; i < 0x10000; i += 4)
		wr(w, SEC_BASE + 0x1c4, 0);
	wr(w, SEC_BASE + 0x1c0, 1u << 25);
	for (i = 0; i < 0x10000; i += 4)
		if (rd(w, SEC_BASE + 0x1c4))
			return GU_DIAG(-EIO);
	wr(w, SEC_BASE + 0x1c0, 0);
	/* Only privileged firmware can restore all stock permission bits. */
	if (!w->stock_handoff)
		wr(w, TU_FEAT_PLM, TU_FEAT_PLM_STOCK);
	GU_NOTE("handoff observed: FECS_PLM=%#x SS0=%#x SS1=%#x READOUT=%#x WPR2=%#x:%#x\n",
		rd(w, TU_FEAT_PLM), rd(w, TU_FEAT_SS0), rd(w, TU_FEAT_SS1),
		rd(w, TU_FEAT_READOUT), rd(w, 0x1fa828), rd(w, 0x1fa824));
	if (rd(w, TU_FEAT_PLM) != TU_FEAT_PLM_STOCK ||
	    rd(w, TU_FEAT_SS0) != (w->locked_control ? 0 : TU_SS0_UNLOCK) ||
	    rd(w, TU_FEAT_SS1) != (w->locked_control ? 0 : TU_SS1_UNLOCK) ||
	    rd(w, TU_FEAT_READOUT) != w->expected_readout || rd(w, 0x1fa828) ||
	    (w->stock_handoff && rd(w, 0x1fa824) != TU_WPR2_LO_DOWN))
		return GU_DIAG(-EIO);
	GU_NOTE("handoff verified: FECS_PLM=%#x RESET_PLM=%#x SEC2_CPUCTL=%#x DMEM=zero WPR2=%#x:%#x\n",
		rd(w, TU_FEAT_PLM), rd(w, SEC_BASE + 0x3c4),
		rd(w, SEC_BASE + 0x100), rd(w, 0x1fa828), rd(w, 0x1fa824));
	return 0;
}

static int restore_staging_fbif(struct tu_work *w)
{
	u32 i, observed;

	if ((w->gsp_started && !w->gsp_quiesced) ||
	    (w->sec_started && !w->sec_quiesced))
		return GU_DIAG(-EBUSY);
	for (i = 0; i < ARRAY_SIZE(tu_fbif_offsets); i++) {
		observed = rd(w, tu_fbif_offsets[i]);
		GU_NOTE("restore staging FBIF: reg=%#x staged=%#x original=%#x\n",
			tu_fbif_offsets[i], observed, w->fbif_before[i]);
		wr(w, tu_fbif_offsets[i], w->fbif_before[i]);
		if (rd(w, tu_fbif_offsets[i]) != w->fbif_before[i])
			return GU_DIAG(-EIO);
	}
	return 0;
}

static int invalidate_mmu_handoff(struct tu_work *w)
{
	/* TU102 dev_vm.h / kgmmuCommitTlbInvalidate_TU102. ALL_VA, ALL_PDB,
	 * SYS_MEMBAR, ACK_GLOBALLY, TRIGGER. REPLAY_NONE, all caches/page sizes.
	 * No permission changes and no PDB/PTE writes. Run only with firmware
	 * quiesced and no bound driver; preserve the native completion check.
	 */
	const u32 offset = 0xb830b0u, command = 0x800000c3u;
	u32 before, after;
	int ret;

	if (w->pdev->driver || (w->gsp_started && !w->gsp_quiesced) ||
	    (w->sec_started && !w->sec_quiesced) || w->bar_len < offset + 4)
		return GU_DIAG(-EBUSY);
	ret = poll(w, offset, 1u << 31, 0, 1000000, true);
	if (ret)
		return ret;
	before = rd(w, offset);
	wr(w, offset, command);
	ret = poll(w, offset, 1u << 31, 0, 1000000, true);
	after = rd(w, offset);
	GU_NOTE("MMU_HANDOFF_INVALIDATE: before=%#x command=%#x after=%#x status=%d SS0=%#x SS1=%#x WPR2=%#x:%#x\n",
		before, command, after, ret, rd(w, TU_FEAT_SS0), rd(w, TU_FEAT_SS1),
		rd(w, 0x1fa828), rd(w, 0x1fa824));
	if (ret)
		return ret;
	if ((after & 0x7fffffffu) != (command & 0x7fffffffu) ||
	    rd(w, TU_FEAT_SS0) != (w->locked_control ? 0 : TU_SS0_UNLOCK) ||
	    rd(w, TU_FEAT_SS1) != (w->locked_control ? 0 : TU_SS1_UNLOCK) ||
	    rd(w, TU_FEAT_READOUT) != w->expected_readout || rd(w, 0x1fa828) ||
	    rd(w, 0x1fa824) != TU_WPR2_LO_DOWN)
		return GU_DIAG(-EIO);
	return 0;
}

static int build_radix(struct tu_work *w)
{
	const struct turing_unlock_radix_plan *r = &w->radix;
	u64 *addrs;
	u32 i, level, first = 0;
	int ret = 0;

	w->page_count = r->table_pages + r->pages[3];
	w->pages = kvcalloc(w->page_count, sizeof(*w->pages), GFP_KERNEL);
	addrs = kvcalloc(w->page_count, sizeof(*addrs), GFP_KERNEL);
	if (!w->pages || !addrs) {
		kvfree(addrs);
		return GU_DIAG(-ENOMEM);
	}
	for (i = 0; i < w->page_count; i++) {
		w->pages[i].cpu = dma_alloc_coherent(&w->pdev->dev, GU_RADIX_PAGE,
						     &w->pages[i].dma, GFP_KERNEL);
		if (!w->pages[i].cpu) {
			ret = GU_DIAG(-ENOMEM);
			goto out;
		}
		w->pages_allocated++;
		addrs[i] = w->pages[i].dma;
		memset(w->pages[i].cpu, 0, GU_RADIX_PAGE);
		if (i >= r->table_pages) {
			u64 off = (u64)(i - r->table_pages) * GU_RADIX_PAGE;
			size_t n = min_t(u64, GU_RADIX_PAGE, w->image_span.size - off);

			memcpy(w->pages[i].cpu, w->gsp_fw->data + w->image_span.offset + off, n);
		}
	}
	for (level = 0; level < 3; level++) {
		u32 child = first + r->pages[level];

		for (i = 0; i < r->pages[level]; i++) {
			u32 at = i * (GU_RADIX_PAGE / 8);
			u32 n = min_t(u64, GU_RADIX_PAGE / 8, r->pages[level + 1] - at);

			ret = turing_unlock_radix_page(w->pages[first + i].cpu, addrs + child + at, n);
			if (ret)
				goto out;
		}
		first = child;
	}
out:
	kvfree(addrs);
	return ret;
}

static bool firmware_quiesced(const struct tu_work *w)
{
	return (!w->gsp_started || w->gsp_quiesced) &&
		(!w->sec_started || w->sec_quiesced);
}

static int tu_flr(struct tu_work *w)
{
	u16 pending;
	int ret;

	if (w->master) {
		pci_clear_master(w->pdev);
		w->master = false;
	}
	ret = pci_save_state(w->pdev);
	if (ret)
		return GU_DIAG(ret);
	ret = aperture_remove_conflicting_pci_devices(w->pdev, "cmp40_preboot");
	if (ret)
		return GU_DIAG(ret);
	ret = pcie_flr(w->pdev);
	if (ret)
		return GU_DIAG(ret);
	pci_restore_state(w->pdev);
	ret = pcie_capability_read_word(w->pdev, PCI_EXP_DEVSTA, &pending);
	if (ret)
		return GU_DIAG(ret);
	if (pending == 0xffff || (pending & PCI_EXP_DEVSTA_TRPND))
		return GU_DIAG(-EBUSY);
	w->gsp_quiesced = w->gsp_started;
	w->sec_quiesced = w->sec_started;
	return 0;
}

int turing_unlock_card(struct pci_dev *pdev, bool *retained, bool driver_handoff,
                       bool stock_handoff, bool locked_control, bool signed_unload,
                       bool loader_control, bool mmu_invalidate, bool unload_before_down,
                       bool loader_fb_control, bool loader_virtual_control,
                       bool loader_native_fbif, bool loader_native_addresses,
                       bool loader_native_physical, unsigned int loader_boundary,
                       bool unload_full_wpr, bool small_wpr_heap, bool l3_audit,
                       bool gen3_unlock, bool devid_swap, bool display_unlock,
                       bool *gen3_ready, bool *display_ready,
                       u32 *active_sms, u32 *active_devid)
{
	struct tu_work *w;
	u16 command;
	u32 plm, ss0, ss1, readout, wpr_lo, wpr_hi, boot_state, i;
	int ret, cleanup, audit_ret = 0;

	*retained = false;
	if (gen3_ready)
		*gen3_ready = false;
	if (display_ready)
		*display_ready = false;
	if (active_sms)
		*active_sms = 0;
	if (active_devid)
		*active_devid = 0;
	w = kzalloc(sizeof(*w), GFP_KERNEL);
	if (!w)
		return -ENOMEM;
	w->pdev = pci_dev_get(pdev);
	w->stock_handoff = stock_handoff;
	w->locked_control = locked_control;
	w->l3_audit = l3_audit;
	w->gen3_unlock = gen3_unlock;
	w->devid_swap = devid_swap;
	w->display_unlock = display_unlock;
	w->gates = display_unlock ? display_gates : l3_audit_gates;
	w->gate_count = display_unlock ? ARRAY_SIZE(display_gates) : ARRAY_SIZE(l3_audit_gates);
	w->unload_before_down = unload_before_down;
	w->unload_full_wpr = unload_full_wpr;
	w->small_wpr_heap = small_wpr_heap;
	w->loader_fb_control = loader_fb_control;
	w->loader_virtual_control = loader_virtual_control;
	w->loader_native_fbif = loader_native_fbif;
	w->loader_native_addresses = loader_native_addresses;
	w->loader_native_physical = loader_native_physical;
	w->loader_boundary = loader_boundary;
	if (!pdev->dev.dma_mask) {
		ret = GU_DIAG(-EINVAL);
		goto out;
	}
	w->streaming_ptr = pdev->dev.dma_mask;
	w->streaming_before = *w->streaming_ptr;
	w->coherent_before = pdev->dev.coherent_dma_mask;

	ret = turing_unlock_check_devres(&pdev->dev, "entry");
	if (ret)
		goto out;
	ret = turing_unlock_request_scoped(&pdev->dev, &w->booter_fw, BOOTER_FILE);
	if (ret)
		goto out;
	if (signed_unload) {
		ret = turing_unlock_request_scoped(&pdev->dev, &w->unload_fw, UNLOAD_FILE);
		if (ret)
			goto out;
		ret = turing_unlock_unload_parse(w->unload_fw, &w->hdr);
		if (ret)
			goto out;
	}
	ret = turing_unlock_request_scoped(&pdev->dev, &w->v67_fw,
		display_unlock ? DISPLAY_FILE :
		((l3_audit || gen3_unlock) ? L3_AUDIT_FILE :
		(locked_control ? LOCKED_CONTROL_FILE : (stock_handoff ? STOCK_HANDOFF_FILE : V67_FILE))));
	if (ret)
		goto out;
	if (w->v67_fw->size != TU_V67_SIZE) {
		ret = GU_DIAG(-EBADMSG);
		goto out;
	}
	ret = turing_unlock_request_scoped(&pdev->dev, &w->gsp_fw, GSP_FILE);
	if (ret)
		goto out;
	ret = turing_unlock_request_scoped(&pdev->dev, &w->boot_fw, BOOT_FILE);
	if (ret)
		goto out;
	ret = turing_unlock_request_scoped(&pdev->dev, &w->desc_fw, BOOT_DESC_FILE);
	if (ret)
		goto out;
	ret = turing_unlock_request_scoped(&pdev->dev, &w->bl_fw, SEC2_BL_FILE);
	if (ret)
		goto out;
	if (w->bl_fw->size != TU_SEC2_BL_SIZE) {
		ret = GU_DIAG(-EBADMSG);
		goto out;
	}
	w->streaming_set = true;
	ret = dma_set_mask(&pdev->dev, DMA_BIT_MASK(32));
	if (ret)
		goto out;
	w->coherent_set = true;
	ret = dma_set_coherent_mask(&pdev->dev, DMA_BIT_MASK(32));
	if (ret)
		goto out;
	ret = turing_unlock_booter_parse(w->booter_fw, &w->hdr);
	if (ret)
		goto out;
	ret = turing_unlock_elf_section(w->gsp_fw->data, w->gsp_fw->size, ".fwimage",
				     &w->image_span);
	if (ret)
		goto out;
	if (!w->image_span.size || w->image_span.size > (128ull << 20)) {
		ret = GU_DIAG(-EINVAL);
		goto out;
	}
	ret = turing_unlock_boot_desc_v4(w->desc_fw->data, w->desc_fw->size,
					   w->boot_fw->size, &w->boot_desc);
	if (ret)
		goto out;
	ret = turing_unlock_radix_plan(w->image_span.size, &w->radix);
	if (ret)
		goto out;

	if (pci_resource_len(pdev, 0) < SEC_FALCON2 + 0x1000) {
		ret = GU_DIAG(-ENODEV);
		goto out;
	}
	ret = pci_read_config_word(pdev, PCI_COMMAND, &command);
	if (ret || command == 0xffff) {
		ret = GU_DIAG(ret ? ret : -ENODEV);
		goto out;
	}
	w->original_cmd = command;
	w->cmd_valid = true;
	if (command & PCI_COMMAND_MASTER) {
		pci_clear_master(pdev);
		ret = pci_read_config_word(pdev, PCI_COMMAND, &command);
		if (ret || command == 0xffff || (command & PCI_COMMAND_MASTER)) {
			ret = GU_DIAG(ret ? ret : -EBUSY);
			goto out;
		}
		w->original_cmd = command;
	}
	if (!(command & PCI_COMMAND_MEMORY)) {
		ret = pci_enable_device_mem(pdev);
		if (ret)
			goto out;
		w->enabled = true;
	}
	w->bar_len = pci_resource_len(pdev, 0);
	w->bar = ioremap(pci_resource_start(pdev, 0), w->bar_len);
	if (!w->bar) {
		ret = GU_DIAG(-ENOMEM);
		goto out;
	}
	boot_state = rd(w, 0);
	if (bad(boot_state) || ((boot_state >> 20) & 0x1ffu) != 0x166u) {
		ret = GU_DIAG(-ENODEV);
		goto out;
	}

	plm = rd(w, TU_FEAT_PLM);
	ss0 = rd(w, TU_FEAT_SS0);
	ss1 = rd(w, TU_FEAT_SS1);
	wpr_lo = rd(w, 0x1fa824);
	wpr_hi = rd(w, 0x1fa828);
	boot_state = rd(w, 0x1180f8);
	GU_NOTE("entry: plm=%#x ss0=%#x ss1=%#x wpr2=%#x:%#x boot=%#x\n",
		plm, ss0, ss1, wpr_hi, wpr_lo, boot_state);
	/* A previous FWSEC or completed boot requires a clean first-fire state. */
	if ((wpr_hi >> 4) || (boot_state & 0xfff00000u)) {
		GU_NOTE("reset required: wpr2=%#x:%#x boot=%#x, doing PCIe FLR first\n",
			wpr_hi, wpr_lo, boot_state);
		ret = tu_flr(w);
		if (ret)
			goto out;
		msleep(50);
	}

	/* Layout from live NV_PFB_PRI_MMU_LOCAL_MEMORY_RANGE (0x100ce0) and
	 * NV_PDISP_VGA_WORKSPACE_BASE (0x625f04), matching kgspPopulateWprMeta_TU102.
	 * After a PCIe FLR the GPU re-runs devinit asynchronously and
	 * LOCAL_MEMORY_RANGE reads 0 until that finishes (~100ms), so poll. */
	{
		u32 range_reg = 0, vga_reg, mag, scale;
		u64 fb_bytes;
		ktime_t wait_end = ktime_add_us(ktime_get(), 3000000);

		for (;;) {
			range_reg = rd(w, 0x100ce0);
			if (turing_unlock_fb_range_ready(range_reg))
				break;
			if (ktime_compare(ktime_get(), wait_end) >= 0) {
				ret = GU_DIAG(-ETIMEDOUT);
				goto out;
			}
			msleep(20);
		}
		ret = wait_gfw(w);
		if (ret)
			goto out;
		/* kgspPopulateWprMeta_TU102 uses fbSize - PRAMIN when there is
		 * no KernelDisplay. CMP40HX is a 3D controller with no live PDISP
		 * workspace register, so do not read that inaccessible block.
		 */
		vga_reg = 0;
		if ((pdev->class >> 8) == PCI_CLASS_DISPLAY_3D) {
			GU_NOTE("CMP40HX without display workspace: reserve default 1MiB PRAMIN\n");
		} else {
			vga_reg = rd(w, 0x625f04);
			if (bad(vga_reg)) {
				ret = GU_DIAG(-EIO);
				goto out;
			}
		}
		mag = (range_reg >> 4) & 0x3fu;
		scale = range_reg & 0xfu;
		fb_bytes = (u64)mag << (scale + 20);

		if (range_reg & (1u << 30))
			fb_bytes = fb_bytes / 16 * 15;
		GU_NOTE("fb layout regs: range=%#x (fb=%#llx) vga=%#x\n",
			range_reg, (unsigned long long)fb_bytes, vga_reg);
		w->layout_in.usable_fb = fb_bytes;
		w->layout_in.vga_base = fb_bytes - (1ull << 20);
		if (vga_reg & (1u << 3)) {
			w->layout_in.vga_base = (u64)(vga_reg >> 8) << 16;
			if (w->layout_in.vga_base < fb_bytes - (1ull << 20))
				w->layout_in.vga_base = fb_bytes - 0x20000ull;
		}
		w->layout_in.mmu_lock_valid = false;
		w->layout_in.frts_size = 1ull << 20;
		w->layout_in.boot_size = w->boot_desc.image_size;
		w->layout_in.image_size = w->image_span.size;
		w->layout_in.nonwpr_size = 1ull << 20;
		w->layout_in.heap_request = (w->small_wpr_heap ? 1ull : 88ull) << 20;
		ret = turing_unlock_layout(&w->layout_in, &w->layout);
		if (ret)
			goto out;
		GU_NOTE("layout ok: nonwpr=%#llx wpr=%#llx frts=%#llx end=%#llx\n",
			(unsigned long long)w->layout.nonwpr_start,
			(unsigned long long)w->layout.wpr_start,
			(unsigned long long)w->layout.frts_offset,
			(unsigned long long)w->layout.wpr_end);
		if (w->small_wpr_heap) {
			if (fb_bytes != (8ull << 30) || w->layout.nonwpr_start != 0x1fdf00000ull ||
			    w->layout.wpr_start != 0x1fe000000ull || w->layout.heap_size != (1ull << 20)) {
				ret = GU_DIAG(-EINVAL);
				goto out;
			}
			GU_NOTE("SMALL_WPR_HEAP_CONTROL: request=1MiB instead_of=88MiB nonwpr=%#llx WPR=%#llx:%#llx heap=%#llx:%#llx native_codePA=0x1fdf97000 below_WPR=1\n",
				(unsigned long long)w->layout.nonwpr_start,
				(unsigned long long)w->layout.wpr_start, (unsigned long long)w->layout.wpr_end,
				(unsigned long long)w->layout.heap_offset, (unsigned long long)w->layout.gsp_offset);
		}
	}

	if (locked_control) {
		w->expected_readout = rd(w, TU_FEAT_READOUT);
		if (rd(w, TU_FEAT_SS0) || rd(w, TU_FEAT_SS1) || bad(w->expected_readout)) {
			ret = GU_DIAG(-EIO);
			goto out;
		}
	}
	for (i = 0; i < ARRAY_SIZE(tu_fbif_offsets); i++) {
		w->fbif_before[i] = rd(w, tu_fbif_offsets[i]);
		if (bad(w->fbif_before[i])) {
			ret = GU_DIAG(-EIO);
			goto out;
		}
	}
	pci_set_master(pdev);
	w->master = true;
	ret = pci_read_config_word(pdev, PCI_COMMAND, &command);
	if (ret || command == 0xffff || !(command & PCI_COMMAND_MASTER)) {
		ret = GU_DIAG(ret ? ret : -EIO);
		goto out;
	}
	ret = gsp_fwsec_frts(w);
	if (ret)
		goto out;
	/* kflcnResetIntoRiscv_TU102 == kflcnReset_TU102 (no BCR switch on Turing) */
	ret = flcn_reset(w, GSP_BASE);
	if (ret)
		goto out;
	w->gsp_quiesced = w->gsp_started;

	ret = alloc_dma(w, "booter", TU_BOOTER_IMAGE_SIZE, &w->booter_cpu, &w->booter_dma);
	if (ret)
		goto out;
	memcpy(w->booter_cpu, w->booter_fw->data + 72, TU_BOOTER_IMAGE_SIZE);
	/* single 16-byte production signature, fuse version always selects slot 0 */
	ret = turing_unlock_booter_patch(w->booter_cpu, TU_BOOTER_IMAGE_SIZE, &w->hdr,
				      w->booter_fw->data + 72 + TU_BOOTER_IMAGE_SIZE,
				      TU_BOOTER_SIG_TOTAL, 0);
	if (ret)
		goto out;
	dma_wmb();
	ret = alloc_dma(w, "v67", TU_V67_SIZE, &w->v67_cpu, &w->v67_dma);
	if (ret)
		goto out;
	memcpy(w->v67_cpu, w->v67_fw->data, TU_V67_SIZE);
	ret = alloc_dma(w, "meta", GU_WPR_META_SIZE, &w->meta_cpu, &w->meta_dma);
	if (ret)
		goto out;
	ret = alloc_dma(w, "boot", w->boot_desc.image_size, &w->boot_cpu, &w->boot_dma);
	if (ret)
		goto out;
	memcpy(w->boot_cpu, w->boot_fw->data, w->boot_desc.image_size);
	ret = build_radix(w);
	if (ret)
		goto out;

	{
		struct turing_unlock_wpr_args args = {
			.fb_size = w->layout_in.usable_fb,
			.vga_offset = w->layout_in.vga_base,
			.frts_size = w->layout_in.frts_size,
			.signature_dma = w->v67_dma,
			.signature_size = TU_V67_SIZE,
			.radix_dma = w->pages[0].dma,
			.image_size = w->image_span.size,
			.boot_dma = w->boot_dma,
			.boot = w->boot_desc,
		};

		ret = turing_unlock_wpr_meta_pack(w->meta_cpu, &w->layout, &args);
		if (ret)
			goto out;
		dma_wmb();
	}

	if (unload_before_down) {
		ret = preserve_wpr_before_unload(w);
		if (ret)
			goto out;
	}
	if (l3_audit || gen3_unlock) {
		u32 ctrl = rd(w, FUSE_CTRL), wdata = rd(w, FUSE_WDATA);

		if (bad(ctrl) || (ctrl & FUSE_CTRL_STATE_MASK) != FUSE_CTRL_STATE_IDLE ||
		    (ctrl & FUSE_CTRL_CMD_MASK) != 0 || wdata != 0) {
			GU_ERROR("L3_AUDIT: refusing dirty fuse controller ctrl=%#x wdata=%#x\n",
				 ctrl, wdata);
			ret = GU_DIAG(-EBUSY);
			goto out;
		}
		w->audit_en_sw_before = rd(w, FUSE_EN_SW_OVERRIDE);
		for (i = 0; i < w->gate_count; i++) {
			u32 v = rd(w, w->gates[i].addr);

			w->audit_before[i] = v;
			if (audit_gate_open(v)) {
				GU_ERROR("L3_AUDIT: gate already open %s addr=%#x value=%#x\n",
					 w->gates[i].name, w->gates[i].addr, v);
				ret = GU_DIAG(-EBUSY);
				goto out;
			}
			w->audit_restore[i] = audit_gate_closed(v) ? v : w->gates[i].restore;
		}
		w->audit_armed = true;
	}
	ret = sec_hs_fire(w, lower_32_bits(w->meta_dma), upper_32_bits(w->meta_dma), false, false);
	if (ret)
		goto out;
	w->sec_quiesced = w->sec_started;

	plm = rd(w, TU_FEAT_PLM);
	GU_NOTE("post-fire plm=%#x\n", plm);
	if (plm != (stock_handoff ? TU_FEAT_PLM_STOCK : ~0u)) {
		ret = GU_DIAG(-EIO);
		goto out;
	}
	if (!stock_handoff) {
		wr(w, TU_FEAT_SS0, TU_SS0_UNLOCK);
		wr(w, TU_FEAT_SS1, TU_SS1_UNLOCK);
	} else if (rd(w, 0x1fa828) != (unload_before_down ? w->preserved_wpr_hi : 0) ||
		   rd(w, 0x1fa824) != (unload_before_down ? w->preserved_wpr_lo : TU_WPR2_LO_DOWN) ||
		   rd(w, SEC_BASE + 0x3c4) != 0xff) {
		ret = GU_DIAG(-EIO);
		goto out;
	}
	if (l3_audit) {
		audit_ret = run_l3_audit(w);
		if (audit_ret) {
			ret = GU_DIAG(audit_ret);
			goto out;
		}
	} else if (gen3_unlock) {
		bool ready = false;
		bool disp_ready = false;

		audit_ret = tu_unlock_gen3(w, &ready, &disp_ready, active_sms, active_devid);
		if (gen3_ready)
			*gen3_ready = ready;
		if (display_ready)
			*display_ready = disp_ready;
		if (audit_ret) {
			ret = GU_DIAG(audit_ret);
			goto out;
		}
	}
	ss0 = rd(w, TU_FEAT_SS0);
	ss1 = rd(w, TU_FEAT_SS1);
	readout = rd(w, TU_FEAT_READOUT);
	GU_NOTE("selector result: control=%u ss0=%#x ss1=%#x readout=%#x (want ss0=%#x ss1=%#x readout=%#x)\n",
		locked_control, ss0, ss1, readout, locked_control ? 0 : TU_SS0_UNLOCK,
		locked_control ? 0 : TU_SS1_UNLOCK, w->expected_readout);
	if (ss0 != (locked_control ? 0 : TU_SS0_UNLOCK) ||
	    ss1 != (locked_control ? 0 : TU_SS1_UNLOCK) || readout != w->expected_readout)
		ret = GU_DIAG(-EIO);
	else
		GU_NOTE("TU106 selectors verified before driver initialization\n");
	if (!ret && unload_before_down)
		GU_NOTE("WPR2_ORDER_CONTROL_VERIFIED: before signed Unload WPR2=%#x:%#x SS0=%#x SS1=%#x\n",
			rd(w, 0x1fa828), rd(w, 0x1fa824), ss0, ss1);
	if (!ret && signed_unload)
		ret = run_signed_unload(w);
	if (!ret && loader_control)
		ret = run_ns_loader_control(w);
	if (!ret && driver_handoff)
		ret = prepare_driver_handoff(w);
	if (!ret && driver_handoff && stock_handoff)
		ret = restore_staging_fbif(w);
	if (!ret && mmu_invalidate)
		ret = invalidate_mmu_handoff(w);
out:
	if (ret && (l3_audit || gen3_unlock) && w->audit_armed && w->bar)
		audit_recover_gates(w);
	if (ret && w->bar && (w->gsp_started || w->sec_started)) {
		cleanup = tu_flr(w);
		if (cleanup)
			GU_ERROR("error-path FLR failed: %d\n", cleanup);
	}
	if (!firmware_quiesced(w)) {
		w->retained = true;
		*retained = true;
		pci_err(pdev, "CMPUNLOCKER: firmware did not stop; retaining DMA resources until power off\n");
		__module_get(THIS_MODULE);
		if (!ret)
			ret = -EBUSY;
		return ret;
	}
	if (w->bar) {
		iounmap(w->bar);
		w->bar = NULL;
	}
	if (w->master) {
		pci_clear_master(pdev);
		w->master = false;
	}
	if (w->streaming_set) {
		if (pdev->dev.dma_mask != w->streaming_ptr) {
			cleanup = -EIO;
		} else {
			cleanup = dma_set_mask(&pdev->dev, w->streaming_before);
			if (!cleanup && *w->streaming_ptr != w->streaming_before)
				cleanup = -EIO;
		}
		if (cleanup && !ret)
			ret = GU_DIAG(cleanup);
	}
	if (w->coherent_set) {
		cleanup = dma_set_coherent_mask(&pdev->dev, w->coherent_before);
		if (!cleanup && pdev->dev.coherent_dma_mask != w->coherent_before)
			cleanup = -EIO;
		if (cleanup && !ret)
			ret = GU_DIAG(cleanup);
	}
	if (w->pages) {
		u32 i;

		for (i = 0; i < w->pages_allocated; i++)
			dma_free_coherent(&pdev->dev, GU_RADIX_PAGE,
					  w->pages[i].cpu, w->pages[i].dma);
		kvfree(w->pages);
	}
	if (w->booter_cpu)
		dma_free_coherent(&pdev->dev, TU_BOOTER_IMAGE_SIZE, w->booter_cpu, w->booter_dma);
	if (w->v67_cpu)
		dma_free_coherent(&pdev->dev, TU_V67_SIZE, w->v67_cpu, w->v67_dma);
	if (w->meta_cpu)
		dma_free_coherent(&pdev->dev, GU_WPR_META_SIZE, w->meta_cpu, w->meta_dma);
	if (w->boot_cpu)
		dma_free_coherent(&pdev->dev, w->boot_desc.image_size, w->boot_cpu, w->boot_dma);
	if (w->fwsec_code_cpu)
		dma_free_coherent(&pdev->dev, w->fwsec_code_size, w->fwsec_code_cpu, w->fwsec_code_dma);
	if (w->fwsec_data_cpu)
		dma_free_coherent(&pdev->dev, w->fwsec_data_size, w->fwsec_data_cpu, w->fwsec_data_dma);
	if (w->booter_fw)
		release_firmware(w->booter_fw);
	if (w->unload_fw)
		release_firmware(w->unload_fw);
	if (w->v67_fw)
		release_firmware(w->v67_fw);
	if (w->gsp_fw)
		release_firmware(w->gsp_fw);
	if (w->boot_fw)
		release_firmware(w->boot_fw);
	if (w->desc_fw)
		release_firmware(w->desc_fw);
	if (w->bl_fw)
		release_firmware(w->bl_fw);
	if (w->enabled) {
		pci_disable_device(pdev);
		w->enabled = false;
	}
	if (w->cmd_valid) {
		u16 want;

		cleanup = pci_read_config_word(pdev, PCI_COMMAND, &command);
		if (!cleanup && command != 0xffff) {
			want = turing_unlock_command_restore(w->original_cmd, command);
			if (want != command)
				cleanup = pci_write_config_word(pdev, PCI_COMMAND, want);
			if (!cleanup)
				cleanup = pci_read_config_word(pdev, PCI_COMMAND, &command);
		}
		if (cleanup || command == 0xffff ||
		    (command & (PCI_COMMAND_MEMORY | PCI_COMMAND_MASTER)) !=
		    (w->original_cmd & (PCI_COMMAND_MEMORY | PCI_COMMAND_MASTER))) {
			if (!ret)
				ret = GU_DIAG(cleanup ? cleanup : -EIO);
		}
	}
	cleanup = turing_unlock_check_devres(&pdev->dev, "handoff");
	if (!ret)
		ret = cleanup;
	pci_dev_put(w->pdev);
	kfree(w);
	return ret;
}

MODULE_FIRMWARE(BOOTER_FILE);
MODULE_FIRMWARE(UNLOAD_FILE);
MODULE_FIRMWARE(V67_FILE);
MODULE_FIRMWARE(STOCK_HANDOFF_FILE);
MODULE_FIRMWARE(LOCKED_CONTROL_FILE);
MODULE_FIRMWARE(L3_AUDIT_FILE);
MODULE_FIRMWARE(DISPLAY_FILE);
MODULE_FIRMWARE(GSP_FILE);
MODULE_FIRMWARE(BOOT_FILE);
MODULE_FIRMWARE(BOOT_DESC_FILE);
MODULE_FIRMWARE(SEC2_BL_FILE);
