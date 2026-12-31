// SPDX-License-Identifier: GPL-2.0-only
/*
 * Adapted from cat3399/cmp40hx-display-unlock (see windows/display/LICENSE).
 * Experimental volatile PDISP/UPHY/PMGR display-output unlock for TU106.
 *
 * Mirrors windows/efi-rust/core/src/fuse/display.rs. Performs no OTP fuse
 * programming and never writes FUSE_WDATA. All MMIO writes are volatile.
 */
#ifdef __KERNEL__
#include <linux/errno.h>
#include <linux/kernel.h>
#include <linux/string.h>
#else
#include <errno.h>
#include <stddef.h>
#include <string.h>
#ifndef ARRAY_SIZE
#define ARRAY_SIZE(a) (sizeof(a) / sizeof((a)[0]))
#endif
#endif

#include "display.h"

#define FUSE_PRIV2INTFC			0x00021028u
#define FUSE_EN_SW_OVERRIDE		0x00021040u
#define FUSE_FLOORSWEEP_PLM		0x000210dcu
#define FUSE_OPT_PLM			0x000210fcu
#define FUSE_OPT_SM_TTU_EN		0x00021168u
#define FUSE_OPT_SEC_UPHY_WR_SECURE	0x000211a4u
#define FUSE_OPT_DISPLAY_DISABLE_CP	0x0002124cu
#define FUSE_OPT_TMDS_CAL_VALID		0x000212b0u
#define FUSE_OPT_HDMI_DISABLE		0x00021318u
#define FUSE_OPT_DISPLAY_DISABLE	0x0002137cu
#define FUSE_OPT_DISP_HEAD_DISABLE	0x00021418u
#define FUSE_OPT_PCIE_DEVIDA		0x000214d8u
#define FUSE_OPT_DISP_MST_CLONE		0x000214e4u
#define FUSE_OPT_DEVID_SW_OVR_DIS	0x00021584u
#define FUSE_OPT_SEC_FS_WR_SECURE	0x00021598u
#define FUSE_OPT_DISPLAY_DEFECTIVE	0x000215d8u
#define FUSE_CTRL_OPT_DISPLAY		0x00021804u
#define FUSE_CTRL_OPT_DISP_HEAD		0x00021808u
#define FUSE_OPT_SEC_DISPPLL_WR_SECURE	0x00021bf8u
#define FUSE_STATUS_OPT_DISPLAY		0x00021c04u
#define FUSE_STATUS_OPT_DISP_HEAD	0x00021c08u

#define PMC_ENABLE			0x00000200u
#define PMC_ENABLE_PDISP		(1u << 30)
#define PDISP_FE_CLASSES		0x00610000u
#define PDISP_FE_IP_VER			0x00610018u
#define PDISP_FE_HW_SYS_CAP		0x00610060u
#define PDISP_FE_HW_SYS_CAPB		0x00610064u
#define PDISP_FE_SW_SYS_CAP		0x00640000u
#define PDISP_CMGR_UPHY_CTL		0x0061171cu
#define PDISP_CMGR_UPHY_SEC_PLM		0x00611744u
#define PDISP_CMGR_UPHY_SEC_PARAM	0x00611748u
#define PDISP_CMGR_UPHY_SEC_DATA	0x00611750u
#define PDISP_CMGR_UPHY_CFG_CTRL	0x00611754u
#define PDISP_CMGR_UPHY_CFG_STATUS	0x00611758u
#define PDISP_SOR0_CAP			0x0061c000u
#define PDISP_SOR1_CAP			0x0061c800u
#define PDISP_SOR2_CAP			0x0061d000u
#define PDISP_SOR3_CAP			0x0061d800u

#define PMGR_DP_AUX_STRIDE		80u
#define PMGR_DP_AUXDATA_READ_W0_BASE	0x0000d940u
#define PMGR_DP_AUXADDR_BASE		0x0000d950u
#define PMGR_DP_AUXCTL_BASE		0x0000d954u
#define PMGR_DP_AUXSTAT_BASE		0x0000d958u
#define PMGR_HPD_IRQ_CONFIG_BASE	0x0000d968u
#define PMGR_HYBRID_PADCTL_BASE		0x0000d970u
#define PMGR_HYBRID_SPARE_BASE		0x0000d97cu

#define HPD_A				0x0000d740u
#define HPD_A_GPIO14_INV		0x0000010eu
#define GPIO_INPUT_READ			(1u << 9)
#define J5_PAD_I2C			0x0000e3a1u
#define I2C3_OVR			0x0000d074u

/* Exact Asus RTX 2070 (TU106) 66-write UPHY calibration sequence from ROM @ 0x7594. */
static const u32 rtx_uphy_cfg_seq[66] = {
	0x80030000u, 0x80040000u, 0x8005100cu, 0x8006000au, 0x8007000fu, 0x80080030u,
	0x80092001u, 0x800a182bu, 0x800b1829u, 0x800d6454u, 0x800e6454u, 0x80240710u,
	0x80250710u, 0x80260710u, 0x8101000fu, 0x81060301u, 0x81070101u, 0x81080112u,
	0x810a2215u, 0x810b2215u, 0x810c2222u, 0x810d2222u, 0x81208000u, 0x81370022u,
	0x81380022u, 0x814a2001u, 0x814b3001u, 0x81670633u, 0x816800b7u, 0x81e40120u,
	0x81e50120u, 0x81e80002u, 0x81e90002u, 0x82030000u, 0x82040000u, 0x82051014u,
	0x82061014u, 0x82071014u, 0x82080031u, 0x820920c1u, 0x820a1841u, 0x820b182bu,
	0x820d6454u, 0x820e6454u, 0x82240620u, 0x82250620u, 0x82260620u, 0x8301000fu,
	0x83060133u, 0x83070130u, 0x830a2207u, 0x830b2214u, 0x830c2221u, 0x830d2232u,
	0x830e2400u, 0x83208000u, 0x83370022u, 0x83380022u, 0x834a2001u, 0x834b2001u,
	0x83670633u, 0x836800b7u, 0x83e40120u, 0x83e50120u, 0x83e80002u, 0x83e90002u,
};

static bool disp_bad(u32 v)
{
	return v == 0xffffffffu || (v & 0xffff0000u) == 0xbadf0000u;
}

static u32 disp_rd(const struct cmp40_display_io *io, u32 off)
{
	return io->rd32(io->ctx, off);
}

static void disp_wr(const struct cmp40_display_io *io, u32 off, u32 val)
{
	io->wr32(io->ctx, off, val);
}

static void disp_delay(const struct cmp40_display_io *io, u32 us)
{
	io->delay_us(io->ctx, us);
}

void cmp40_display_capture(const struct cmp40_display_io *io,
			   struct cmp40_display_snapshot *out)
{
	out->fs_plm = disp_rd(io, FUSE_FLOORSWEEP_PLM);
	out->opt_plm = disp_rd(io, FUSE_OPT_PLM);
	out->en_sw = disp_rd(io, FUSE_EN_SW_OVERRIDE);
	out->priv2intfc = disp_rd(io, FUSE_PRIV2INTFC);
	out->fs_wr_sec = disp_rd(io, FUSE_OPT_SEC_FS_WR_SECURE);
	out->defective = disp_rd(io, FUSE_OPT_DISPLAY_DEFECTIVE);
	out->dis_cp = disp_rd(io, FUSE_OPT_DISPLAY_DISABLE_CP);
	out->dis = disp_rd(io, FUSE_OPT_DISPLAY_DISABLE);
	out->head_dis = disp_rd(io, FUSE_OPT_DISP_HEAD_DISABLE);
	out->hdmi_dis = disp_rd(io, FUSE_OPT_HDMI_DISABLE);
	out->ctrl_disp = disp_rd(io, FUSE_CTRL_OPT_DISPLAY);
	out->ctrl_head = disp_rd(io, FUSE_CTRL_OPT_DISP_HEAD);
	out->stat_disp = disp_rd(io, FUSE_STATUS_OPT_DISPLAY);
	out->stat_head = disp_rd(io, FUSE_STATUS_OPT_DISP_HEAD);
	out->pmc = disp_rd(io, PMC_ENABLE);
	out->pdisp_cls = disp_rd(io, PDISP_FE_CLASSES);
	out->pdisp_ip = disp_rd(io, PDISP_FE_IP_VER);
	out->pdisp_cap = disp_rd(io, PDISP_FE_HW_SYS_CAP);
	out->pdisp_capb = disp_rd(io, PDISP_FE_HW_SYS_CAPB);
	out->sor0_cap = disp_rd(io, PDISP_SOR0_CAP);
	out->ttu_en = disp_rd(io, FUSE_OPT_SM_TTU_EN);
	out->devid_ovr_dis = disp_rd(io, FUSE_OPT_DEVID_SW_OVR_DIS);
	out->devida = disp_rd(io, FUSE_OPT_PCIE_DEVIDA);
}

static int restore_uphy(const struct cmp40_display_io *io, u32 original)
{
	if (original != 0u) {
		disp_wr(io, FUSE_OPT_SEC_UPHY_WR_SECURE, original);
		disp_delay(io, 100u);
	}
	if (disp_rd(io, FUSE_OPT_SEC_UPHY_WR_SECURE) != original)
		return -EIO;
	return 0;
}

int cmp40_display_run(const struct cmp40_display_io *io,
		      struct cmp40_display_report *out)
{
	static const u32 cap_pairs[4][2] = {
		{ 0x00610060u, 0x00640000u },
		{ 0x00610064u, 0x00640004u },
		{ 0x00610068u, 0x00640008u },
		{ 0x00610070u, 0x0064000cu },
	};
	u32 pmc0, r, gmask;
	unsigned int i, attempt, poll_idx;
	int rc;

	memset(out, 0, sizeof(*out));
	out->ran = true;
	cmp40_display_capture(io, &out->pre);
	out->uphy_fuse_pre = disp_rd(io, FUSE_OPT_SEC_UPHY_WR_SECURE);
	if (disp_bad(out->uphy_fuse_pre))
		return -EIO;

	/* Step 1: Clear OPT_DISPLAY_DEFECTIVE (0x215d8). */
	disp_wr(io, FUSE_OPT_DISPLAY_DEFECTIVE, 0u);
	disp_delay(io, 100u);
	out->s1_defective.val = disp_rd(io, FUSE_OPT_DISPLAY_DEFECTIVE);
	out->s1_defective.stat_disp = disp_rd(io, FUSE_STATUS_OPT_DISPLAY);
	out->s1_defective.stat_head = disp_rd(io, FUSE_STATUS_OPT_DISP_HEAD);
	out->s1_defective.pdisp_cls = disp_rd(io, PDISP_FE_CLASSES);

	/* Step 2: Clear OPT_DISPLAY_DISABLE_CP (0x2124c). */
	disp_wr(io, FUSE_OPT_DISPLAY_DISABLE_CP, 0u);
	disp_delay(io, 100u);
	out->s2_dis_cp.val = disp_rd(io, FUSE_OPT_DISPLAY_DISABLE_CP);
	out->s2_dis_cp.stat_disp = disp_rd(io, FUSE_STATUS_OPT_DISPLAY);
	out->s2_dis_cp.stat_head = disp_rd(io, FUSE_STATUS_OPT_DISP_HEAD);
	out->s2_dis_cp.pdisp_cls = disp_rd(io, PDISP_FE_CLASSES);

	/* Step 3: Clear OPT_DISPLAY_DISABLE (0x2137c). */
	disp_wr(io, FUSE_OPT_DISPLAY_DISABLE, 0u);
	disp_delay(io, 100u);
	out->s3_dis.val = disp_rd(io, FUSE_OPT_DISPLAY_DISABLE);
	out->s3_dis.stat_disp = disp_rd(io, FUSE_STATUS_OPT_DISPLAY);
	out->s3_dis.stat_head = disp_rd(io, FUSE_STATUS_OPT_DISP_HEAD);
	out->s3_dis.pdisp_cls = disp_rd(io, PDISP_FE_CLASSES);

	/* Step 4: Clear CTRL_OPT_DISPLAY (0x21804) and CTRL_OPT_DISP_HEAD (0x21808). */
	disp_wr(io, FUSE_CTRL_OPT_DISPLAY, 0u);
	disp_wr(io, FUSE_CTRL_OPT_DISP_HEAD, 0u);
	disp_delay(io, 100u);
	out->s4_ctrl.val = disp_rd(io, FUSE_CTRL_OPT_DISPLAY);
	out->s4_ctrl.val2 = disp_rd(io, FUSE_CTRL_OPT_DISP_HEAD);
	out->s4_ctrl.stat_disp = disp_rd(io, FUSE_STATUS_OPT_DISPLAY);
	out->s4_ctrl.stat_head = disp_rd(io, FUSE_STATUS_OPT_DISP_HEAD);
	out->s4_ctrl.pdisp_cls = disp_rd(io, PDISP_FE_CLASSES);

	/* Step 4B: Temporarily clear the secure-UPHY shadow before PDISP reset. */
	out->disppll_sec_fuse = disp_rd(io, FUSE_OPT_SEC_DISPPLL_WR_SECURE);
	out->tmds_cal_fuse = disp_rd(io, FUSE_OPT_TMDS_CAL_VALID);
	out->mst_clone_fuse = disp_rd(io, FUSE_OPT_DISP_MST_CLONE);
	if (out->uphy_fuse_pre != 0u) {
		disp_wr(io, FUSE_OPT_SEC_UPHY_WR_SECURE, 0u);
		disp_delay(io, 100u);
	}
	out->uphy_fuse_post = disp_rd(io, FUSE_OPT_SEC_UPHY_WR_SECURE);
	if (out->uphy_fuse_post != 0u) {
		restore_uphy(io, out->uphy_fuse_pre);
		return -EIO;
	}

	/* Step 4C: only the experimentally retained writable DEVINIT locations.
	 * E1B8, E288 and 132A00 are deliberately read-only: writes were observed
	 * to stall the PRI ring in the source investigation.
	 */
	out->aux3_ctl_cold = disp_rd(io, PMGR_DP_AUXCTL_BASE + 3u * PMGR_DP_AUX_STRIDE);
	out->e5c4_plm = disp_rd(io, 0x0000e5c4u);
	out->e5c8_pre = disp_rd(io, 0x0000e5c8u);
	out->sci_fbc_pre = disp_rd(io, 0x00118fbcu);
	out->e2e0_pre = disp_rd(io, 0x0000e2e0u);
	out->e2e4_pre = disp_rd(io, 0x0000e2e4u);
	out->sci_hpd_pre = disp_rd(io, 0x00118e0cu);
	out->e1b8_pre = disp_rd(io, 0x0000e1b8u);
	out->e288_pre = disp_rd(io, 0x0000e288u);
	out->trim_132a00_pre = disp_rd(io, 0x00132a00u);

	disp_wr(io, 0x0000e5c8u, 0x00000001u);
	disp_wr(io, 0x0000e2e0u, 0xffffffffu);
	disp_wr(io, 0x0000e2e4u, 0xffffffffu);
	disp_wr(io, 0x00118fbcu, 0x00000000u);
	disp_delay(io, 500u);
	out->e5c8_post = disp_rd(io, 0x0000e5c8u);
	out->sci_fbc_post = disp_rd(io, 0x00118fbcu);
	out->e2e0_post = disp_rd(io, 0x0000e2e0u);
	out->e2e4_post = disp_rd(io, 0x0000e2e4u);
	out->sci_hpd_post = disp_rd(io, 0x00118e0cu);
	out->e1b8_post = disp_rd(io, 0x0000e1b8u);
	out->e288_post = disp_rd(io, 0x0000e288u);
	out->trim_132a00_post = disp_rd(io, 0x00132a00u);

	/* Step 5: Pulse NV_PMC_ENABLE.PDISP (bit 30) to release/reset PDISP. */
	pmc0 = disp_rd(io, PMC_ENABLE);
	if (!disp_bad(pmc0)) {
		disp_wr(io, PMC_ENABLE, pmc0 & ~PMC_ENABLE_PDISP);
		disp_delay(io, 1000u);
		disp_wr(io, PMC_ENABLE, pmc0 | PMC_ENABLE_PDISP);
		disp_delay(io, 2000u);
	}
	cmp40_display_capture(io, &out->post_pmc);

	/* Step 5B: replay the measured Asus RTX 2070 DispPLL + SW_SYS_CAP + UPHY init. */
	if (!disp_bad(out->post_pmc.pdisp_cls) && out->post_pmc.pdisp_cls != 0u) {
		u32 clm;

		out->clk_init_ran = true;
		disp_wr(io, 0x00137270u, 0x87100004u);
		r = disp_rd(io, 0x00137180u);
		disp_wr(io, 0x00137180u, (r & 0xdffffefcu) | 0x20000003u);
		for (i = 0; i < 4u; i++)
			disp_wr(io, 0x0000e9c0u + i * 4u, 0x87100000u);
		for (i = 0; i < 4u; i++)
			disp_wr(io, 0x0000e900u + i * 4u, 0x20000000u);
		disp_wr(io, 0x0000ebc4u, 0x87100000u);
		for (i = 0; i < 4u; i++)
			disp_wr(io, 0x0000e940u + i * 4u, 0x20000000u);
		disp_wr(io, 0x0000e9a0u, 0x20000000u);
		disp_wr(io, 0x0000eac4u, 0x87100001u);
		disp_wr(io, 0x0000eac0u, 0x20000000u);
		r = disp_rd(io, 0x0000eb80u);
		disp_wr(io, 0x0000eb80u, r & 0xfffffffcu);
		disp_delay(io, 5u);
		disp_wr(io, 0x0000eb90u, 0xf0000000u);
		r = disp_rd(io, 0x0000eb8cu);
		disp_wr(io, 0x0000eb8cu, (r & 0xfffff4ffu) | 0x00000900u);
		disp_wr(io, 0x0000eb84u, 0x00012801u);
		disp_wr(io, 0x0000eb98u, 0x00000608u);
		r = disp_rd(io, 0x0000eb80u);
		disp_wr(io, 0x0000eb80u, (r & 0xffffffeeu) | 0x00000011u);
		disp_delay(io, 64u);
		r = disp_rd(io, 0x0000eb80u);
		disp_wr(io, 0x0000eb80u, r & 0xfffffff7u);
		r = disp_rd(io, 0x0000e8c0u);
		disp_wr(io, 0x0000e8c0u, (r & 0xffffffefu) | 0x00000010u);
		for (poll_idx = 0; poll_idx < 500u; poll_idx++) {
			u32 st = disp_rd(io, 0x0000e8d0u);

			out->clk_e8d0 = st;
			if ((st & 0x10u) == 0x10u)
				break;
			disp_delay(io, 100u);
		}

		/* Copy hardware system capabilities to SW_SYS_CAP. */
		for (i = 0; i < ARRAY_SIZE(cap_pairs); i++) {
			u32 v = disp_rd(io, cap_pairs[i][0]);

			if (!disp_bad(v))
				disp_wr(io, cap_pairs[i][1], v);
		}
		for (i = 0; i < 4u; i++) {
			u32 v = disp_rd(io, 0x0061c000u + i * 0x800u);
			u32 h0 = disp_rd(io, 0x00616140u + i * 0x800u);
			u32 h1 = disp_rd(io, 0x0061614cu + i * 0x800u);

			if (!disp_bad(v))
				disp_wr(io, 0x00640144u + i * 8u, v);
			if (!disp_bad(h0))
				disp_wr(io, 0x00640680u + i * 0x20u, h0);
			if (!disp_bad(h1))
				disp_wr(io, 0x0064068cu + i * 0x20u, h1);
		}
		for (i = 0; i < 8u; i++) {
			u32 w = disp_rd(io, 0x00630104u + i * 0x800u);

			if (!disp_bad(w))
				disp_wr(io, 0x00640784u + i * 0x20u, w);
		}
		clm = disp_rd(io, 0x006254e8u);
		if (!disp_bad(clm) && (clm & 1u)) {
			disp_wr(io, 0x006254e8u, clm & ~1u);
			for (poll_idx = 0; poll_idx < 500u; poll_idx++) {
				if ((disp_rd(io, 0x006254e8u) & 2u) == 0u)
					break;
				disp_delay(io, 10u);
			}
		}
		out->chn_610630 = disp_rd(io, 0x00610630u);
		out->evt_611860_pre = disp_rd(io, 0x00611860u);
		out->evt_611860_post = out->evt_611860_pre;
		out->sw_sys_cap = disp_rd(io, PDISP_FE_SW_SYS_CAP);

		out->uphy_plm = disp_rd(io, PDISP_CMGR_UPHY_SEC_PLM);
		r = disp_rd(io, PDISP_CMGR_UPHY_CTL);
		if (!disp_bad(r))
			disp_wr(io, PDISP_CMGR_UPHY_CTL, (r & 0xffffff80u) | 0x7fu);
		disp_wr(io, 0x0061c080u, 0u);
		disp_wr(io, 0x0061c084u, 0u);
		disp_wr(io, 0x0061c880u, 0u);
		disp_wr(io, 0x0061c884u, 0u);
		r = disp_rd(io, PDISP_CMGR_UPHY_SEC_DATA);
		if (!disp_bad(r)) {
			u32 r2;

			disp_wr(io, PDISP_CMGR_UPHY_SEC_DATA,
				(r & 0x1fffffffu) | 0x20000000u);
			for (i = 0; i < ARRAY_SIZE(rtx_uphy_cfg_seq); i++)
				disp_wr(io, PDISP_CMGR_UPHY_SEC_DATA, rtx_uphy_cfg_seq[i]);
			r2 = disp_rd(io, PDISP_CMGR_UPHY_SEC_DATA);
			disp_wr(io, PDISP_CMGR_UPHY_SEC_DATA,
				(r2 & 0x1fffffffu) | 0x40000000u);
		}
		out->uphy_ctl = disp_rd(io, PDISP_CMGR_UPHY_CTL);
		out->uphy_sec_data = disp_rd(io, PDISP_CMGR_UPHY_SEC_DATA);
		out->uphy_param = disp_rd(io, PDISP_CMGR_UPHY_SEC_PARAM);
		out->uphy_cfg_ctrl = disp_rd(io, PDISP_CMGR_UPHY_CFG_CTRL);
		out->uphy_cfg_status = disp_rd(io, PDISP_CMGR_UPHY_CFG_STATUS);
	}

	rc = restore_uphy(io, out->uphy_fuse_pre);
	if (rc)
		return rc;
	if (!out->clk_init_ran)
		return 0;

	/* Step 5C: sample GPIO and route the ASUS RTX 2070 HPD inputs. */
	gmask = 0u;
	for (i = 0; i < 32u; i++) {
		u32 v = disp_rd(io, 0x0000d610u + i * 4u);

		if (!disp_bad(v) && ((v >> 14) & 1u))
			gmask |= 1u << i;
	}
	out->gpio_sense_mask = gmask;
	out->gpio_hpd_raw[0] = disp_rd(io, 0x0000d610u + 14u * 4u);
	out->gpio_hpd_raw[1] = disp_rd(io, 0x0000d610u + 17u * 4u);
	out->gpio_hpd_raw[2] = disp_rd(io, 0x0000d610u + 18u * 4u);
	out->gpio_hpd_raw[3] = disp_rd(io, 0x0000d610u + 27u * 4u);
	for (i = 0; i < ARRAY_SIZE(out->gpio_in_cntl); i++)
		out->gpio_in_cntl[i] = disp_rd(io, 0x0000d740u + i * 4u);
	for (i = 0; i < CMP40_PMGR_DP_AUX_COUNT; i++)
		out->aux[i].stat_pre = disp_rd(io, PMGR_DP_AUXSTAT_BASE + i * PMGR_DP_AUX_STRIDE);

	/* DCB v4.1 mapping: IN3/4/5 -> GPIO27/17/18, active-low HPD. */
	disp_wr(io, 0x0000d748u, 0x0000011bu);
	disp_wr(io, 0x0000d74cu, 0x00000111u);
	disp_wr(io, 0x0000d750u, 0x00000112u);
	disp_delay(io, 2000u);
	for (i = 0; i < ARRAY_SIZE(out->gpio_in_cntl_post); i++)
		out->gpio_in_cntl_post[i] = disp_rd(io, 0x0000d740u + i * 4u);

	out->claim_6254e8 = disp_rd(io, 0x006254e8u);
	out->sor_caps[0] = disp_rd(io, PDISP_SOR0_CAP);
	out->sor_caps[1] = disp_rd(io, PDISP_SOR1_CAP);
	out->sor_caps[2] = disp_rd(io, PDISP_SOR2_CAP);
	out->sor_caps[3] = disp_rd(io, PDISP_SOR3_CAP);
	out->fuses_extra[0] = disp_rd(io, 0x000212fcu);
	out->fuses_extra[1] = disp_rd(io, 0x0002163cu);
	out->fuses_extra[2] = disp_rd(io, 0x000216f4u);
	out->fuses_extra[3] = disp_rd(io, 0x000213f4u);
	out->fuses_extra[4] = disp_rd(io, 0x0002167cu);
	out->fuses_extra[5] = disp_rd(io, 0x000212a4u);

	/* Probe AUX0..6 using the Turing semaphore + reset + TRANSACTREQ sequence. */
	for (i = 0; i < CMP40_PMGR_DP_AUX_COUNT; i++) {
		struct cmp40_aux_port_probe *port = &out->aux[i];
		u32 stride = i * PMGR_DP_AUX_STRIDE;
		u32 stat_addr = PMGR_DP_AUXSTAT_BASE + stride;
		u32 hpd_irq_addr = PMGR_HPD_IRQ_CONFIG_BASE + stride;
		u32 pad_addr = PMGR_HYBRID_PADCTL_BASE + stride;
		u32 spare_addr = PMGR_HYBRID_SPARE_BASE + stride;
		u32 ctl_addr = PMGR_DP_AUXCTL_BASE + stride;
		u32 addr_reg = PMGR_DP_AUXADDR_BASE + stride;
		u32 stat_hpd = disp_rd(io, stat_addr);
		u32 cfg = disp_rd(io, hpd_irq_addr);
		u32 pad = disp_rd(io, pad_addr);
		u32 spare = disp_rd(io, spare_addr);
		u32 ctl0, ctl_cur, base_ctl, ctl_end;

		port->stat_post_hpd = stat_hpd;
		port->cfg_pre = cfg;
		port->padctl_pre = pad;
		port->spare_pre = spare;

		if (disp_bad(stat_hpd) || disp_bad(pad) || disp_bad(spare))
			continue;

		/* Power up hybrid pad; AUX mode; AUX input receiver enabled. */
		disp_wr(io, spare_addr, spare & ~1u);
		disp_wr(io, pad_addr, (pad & ~0x0000c001u) | 2u);
		/* Disable automatic DPCD read before starting a manual AUX transfer. */
		if (!disp_bad(cfg))
			disp_wr(io, hpd_irq_addr, (cfg & ~0x0001ffffu) | 0x000000fau);
		for (poll_idx = 0; poll_idx < 200u; poll_idx++) {
			u32 s = disp_rd(io, stat_addr);

			if (disp_bad(s) || (s & 0x00f00000u) == 0u)
				break;
			disp_delay(io, 100u);
		}
		disp_delay(io, 500u);

		/* Acquire AUXCTL semaphore (SEMA_REQUEST bit 20, SEMA_GRANT bits 26:24). */
		ctl0 = disp_rd(io, ctl_addr);
		if (!disp_bad(ctl0)) {
			disp_wr(io, ctl_addr, (ctl0 & ~0x00700000u) | 0x00100000u);
			for (poll_idx = 0; poll_idx < 20u; poll_idx++) {
				if (((disp_rd(io, ctl_addr) >> 24) & 7u) == 1u)
					break;
				disp_delay(io, 50u);
			}
		}

		/* DPCD 0x0000..0x0003 read (AUXRD command 9, four-byte length). */
		ctl_cur = disp_rd(io, ctl_addr);
		if (disp_bad(ctl0) || disp_bad(ctl_cur) || ((ctl_cur >> 24) & 7u) != 1u) {
			if (!disp_bad(ctl0) && !disp_bad(ctl_cur))
				disp_wr(io, ctl_addr, ctl_cur & ~0x00700000u);
			continue;
		}
		port->dpcd_probed = true;
		base_ctl = ((ctl_cur & ~0x0071f1ffu) | 0x00100000u) | (9u << 12) | 3u;
		for (attempt = 0; attempt < 3u; attempt++) {
			u32 st;

			disp_wr(io, stat_addr, 0x00000f00u);
			disp_wr(io, addr_reg, 0x00000000u);
			disp_wr(io, ctl_addr, base_ctl | 0x80000000u);
			disp_wr(io, ctl_addr, base_ctl);
			disp_delay(io, 400u);
			disp_wr(io, ctl_addr, base_ctl | 0x00010000u);
			for (poll_idx = 0; poll_idx < 400u; poll_idx++) {
				u32 c = disp_rd(io, ctl_addr);

				port->auxctl_post = c;
				if (disp_bad(c) || (c & 0x00010000u) == 0u)
					break;
				disp_delay(io, 100u);
			}
			st = disp_rd(io, stat_addr);
			port->auxstat_post = st;
			port->dpcd_w0 = disp_rd(io, PMGR_DP_AUXDATA_READ_W0_BASE + stride);
			if (!disp_bad(st) && (st & 0x00000f00u) == 0u) {
				disp_wr(io, stat_addr, 0x00000f00u);
				disp_wr(io, addr_reg, 0x00000004u);
				disp_wr(io, ctl_addr, base_ctl | 0x80000000u);
				disp_wr(io, ctl_addr, base_ctl);
				disp_delay(io, 400u);
				disp_wr(io, ctl_addr, base_ctl | 0x00010000u);
				for (poll_idx = 0; poll_idx < 400u; poll_idx++) {
					u32 c = disp_rd(io, ctl_addr);

					if (disp_bad(c) || (c & 0x00010000u) == 0u)
						break;
					disp_delay(io, 100u);
				}
				port->dpcd_w1 = disp_rd(io, PMGR_DP_AUXDATA_READ_W0_BASE + stride);
				break;
			}
			disp_delay(io, 1000u);
		}

		/* Release AUXCTL semaphore. */
		ctl_end = disp_rd(io, ctl_addr);
		if (!disp_bad(ctl_end))
			disp_wr(io, ctl_addr, ctl_end & ~0x00700000u);
	}
	return 0;
}

static struct cmp40_j5_regs j5_read(const struct cmp40_display_io *io)
{
	struct cmp40_j5_regs regs;

	regs.hpd = disp_rd(io, HPD_A);
	regs.pad = disp_rd(io, PMGR_HYBRID_PADCTL_BASE);
	regs.spare = disp_rd(io, PMGR_HYBRID_SPARE_BASE);
	regs.i2c3 = disp_rd(io, I2C3_OVR);
	return regs;
}

static bool j5_readable(struct cmp40_j5_regs regs)
{
	return !disp_bad(regs.hpd) && !disp_bad(regs.pad) &&
	       !disp_bad(regs.spare) && !disp_bad(regs.i2c3);
}

static enum cmp40_j5_status j5_eval(struct cmp40_j5_regs regs)
{
	/* GPIO_INPUT_CNTL bit 9 varies with the sampled input. Check every
	 * other bit, including the pin number, inversion and filter setting.
	 */
	if (!j5_readable(regs))
		return CMP40_J5_UNREADABLE;
	if ((regs.hpd & ~GPIO_INPUT_READ) != HPD_A_GPIO14_INV)
		return CMP40_J5_HPD_ROUTE;
	if (regs.pad != J5_PAD_I2C)
		return CMP40_J5_PAD_MODE;
	if ((regs.spare & 1u) != 0u)
		return CMP40_J5_PAD_POWER;
	if ((regs.i2c3 & 3u) != 3u)
		return CMP40_J5_I2C_RELEASE;
	return CMP40_J5_READY;
}

/* The AUX probe leaves pad 0 in DP mode. J5 needs the I2C3 bus idle for EDID. */
void cmp40_display_prepare_j5(const struct cmp40_display_io *io,
			      struct cmp40_display_report *out)
{
	struct cmp40_j5_regs after;

	out->j5_before = j5_read(io);
	if (!j5_readable(out->j5_before)) {
		out->j5_status = CMP40_J5_UNREADABLE;
		out->j5_ready = false;
		return;
	}
	disp_wr(io, HPD_A, HPD_A_GPIO14_INV);
	disp_wr(io, PMGR_HYBRID_SPARE_BASE, out->j5_before.spare & ~1u);
	disp_wr(io, PMGR_HYBRID_PADCTL_BASE, J5_PAD_I2C);
	disp_wr(io, I2C3_OVR, 3u);
	after = j5_read(io);
	out->j5_after = after;
	out->j5_has_after = true;
	out->j5_status = j5_eval(after);
	out->j5_ready = (out->j5_status == CMP40_J5_READY);
}

bool cmp40_display_is_ready(const struct cmp40_display_report *rpt)
{
	return rpt->ran &&
	       rpt->post_pmc.pdisp_cls == CMP40_DISPLAY_READY_CLS &&
	       rpt->post_gates.pdisp_cls == CMP40_DISPLAY_READY_CLS &&
	       rpt->clk_init_ran &&
	       rpt->j5_ready &&
	       rpt->wdata_end == 0u;
}

const char *cmp40_j5_status_name(enum cmp40_j5_status status)
{
	switch (status) {
	case CMP40_J5_SKIPPED:
		return "Skipped";
	case CMP40_J5_UNREADABLE:
		return "Unreadable";
	case CMP40_J5_HPD_ROUTE:
		return "HpdRoute";
	case CMP40_J5_PAD_MODE:
		return "PadMode";
	case CMP40_J5_PAD_POWER:
		return "PadPower";
	case CMP40_J5_I2C_RELEASE:
		return "I2cRelease";
	case CMP40_J5_READY:
		return "Ready";
	}
	return "Unknown";
}
