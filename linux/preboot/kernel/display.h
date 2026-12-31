/* SPDX-License-Identifier: GPL-2.0-only */
/*
 * Adapted from cat3399/cmp40hx-display-unlock (see windows/display/LICENSE).
 * Experimental volatile PDISP/UPHY/PMGR display-output unlock for ASUS
 * CMP 40HX (TU106, subsystem 1043:8804). Never writes FUSE_WDATA or issues
 * OTP programming commands.
 */
#ifndef CMP40_DISPLAY_H
#define CMP40_DISPLAY_H

#ifdef __KERNEL__
#include <linux/types.h>
#else
#include <stdbool.h>
#include <stdint.h>
typedef uint32_t u32;
#endif

#define CMP40_ASUS_SUBSYS_VENDOR 0x1043u
#define CMP40_ASUS_SUBSYS_DEVICE 0x8804u
#define CMP40_DISPLAY_READY_CLS 0xc5700400u
#define CMP40_PMGR_DP_AUX_COUNT 7u

enum cmp40_j5_status {
	CMP40_J5_SKIPPED = 0,
	CMP40_J5_UNREADABLE,
	CMP40_J5_HPD_ROUTE,
	CMP40_J5_PAD_MODE,
	CMP40_J5_PAD_POWER,
	CMP40_J5_I2C_RELEASE,
	CMP40_J5_READY,
};

struct cmp40_display_io {
	u32 (*rd32)(void *ctx, u32 off);
	void (*wr32)(void *ctx, u32 off, u32 val);
	void (*delay_us)(void *ctx, u32 us);
	void *ctx;
};

struct cmp40_display_step {
	u32 val;
	u32 val2;
	u32 stat_disp;
	u32 stat_head;
	u32 pdisp_cls;
};

struct cmp40_display_snapshot {
	u32 fs_plm;
	u32 opt_plm;
	u32 en_sw;
	u32 priv2intfc;
	u32 fs_wr_sec;
	u32 defective;
	u32 dis_cp;
	u32 dis;
	u32 head_dis;
	u32 hdmi_dis;
	u32 ctrl_disp;
	u32 ctrl_head;
	u32 stat_disp;
	u32 stat_head;
	u32 pmc;
	u32 pdisp_cls;
	u32 pdisp_ip;
	u32 pdisp_cap;
	u32 pdisp_capb;
	u32 sor0_cap;
	u32 ttu_en;
	u32 devid_ovr_dis;
	u32 devida;
};

struct cmp40_aux_port_probe {
	u32 stat_pre;
	u32 stat_post_hpd;
	u32 cfg_pre;
	u32 padctl_pre;
	u32 spare_pre;
	bool dpcd_probed;
	u32 auxctl_post;
	u32 auxstat_post;
	u32 dpcd_w0;
	u32 dpcd_w1;
};

struct cmp40_j5_regs {
	u32 hpd;
	u32 pad;
	u32 spare;
	u32 i2c3;
};

struct cmp40_display_report {
	bool ran;
	struct cmp40_display_snapshot pre;
	struct cmp40_display_step s1_defective;
	struct cmp40_display_step s2_dis_cp;
	struct cmp40_display_step s3_dis;
	struct cmp40_display_step s4_ctrl;
	struct cmp40_display_snapshot post_pmc;
	bool clk_init_ran;
	bool j5_ready;
	enum cmp40_j5_status j5_status;
	struct cmp40_j5_regs j5_before;
	bool j5_has_after;
	struct cmp40_j5_regs j5_after;
	u32 gpio_sense_mask;
	u32 gpio_hpd_raw[4];
	u32 gpio_in_cntl[7];
	u32 gpio_in_cntl_post[7];
	u32 claim_6254e8;
	u32 sw_sys_cap;
	u32 clk_e8d0;
	u32 uphy_ctl;
	u32 uphy_sec_data;
	u32 uphy_fuse_pre;
	u32 uphy_fuse_post;
	u32 uphy_plm;
	u32 uphy_param;
	u32 uphy_cfg_ctrl;
	u32 uphy_cfg_status;
	u32 disppll_sec_fuse;
	u32 tmds_cal_fuse;
	u32 mst_clone_fuse;
	u32 e1b8_pre;
	u32 e1b8_post;
	u32 e288_pre;
	u32 e288_post;
	u32 trim_132a00_pre;
	u32 trim_132a00_post;
	u32 chn_610630;
	u32 evt_611860_pre;
	u32 evt_611860_post;
	u32 e5c4_plm;
	u32 e5c8_pre;
	u32 e5c8_post;
	u32 sci_fbc_pre;
	u32 sci_fbc_post;
	u32 e2e0_pre;
	u32 e2e0_post;
	u32 e2e4_pre;
	u32 e2e4_post;
	u32 sci_hpd_pre;
	u32 sci_hpd_post;
	u32 aux3_ctl_cold;
	u32 sor_caps[4];
	u32 fuses_extra[6];
	struct cmp40_aux_port_probe aux[CMP40_PMGR_DP_AUX_COUNT];
	struct cmp40_display_snapshot post_gates;
	u32 wdata_end;
};

void cmp40_display_capture(const struct cmp40_display_io *io,
			   struct cmp40_display_snapshot *out);
int cmp40_display_run(const struct cmp40_display_io *io,
		      struct cmp40_display_report *out);
void cmp40_display_prepare_j5(const struct cmp40_display_io *io,
			      struct cmp40_display_report *out);
bool cmp40_display_is_ready(const struct cmp40_display_report *rpt);
const char *cmp40_j5_status_name(enum cmp40_j5_status status);

#endif
