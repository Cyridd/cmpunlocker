// SPDX-License-Identifier: GPL-2.0-only
/* Offline unit tests for kernel/display.c against a simulated MMIO backend. */
#include <assert.h>
#include <errno.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>

#include "../kernel/display.h"

#define MAX_REGS 256

struct sim_reg {
	u32 off;
	u32 val;
};

struct sim_mmio {
	struct sim_reg regs[MAX_REGS];
	size_t count;
	bool wdata_written;
	bool forbidden_devinit_written;
	bool uphy_block_clear;
	u32 uphy_seq_writes;
	u32 hpd_a_read_mask;
	u32 j5_pad_force;
	bool j5_pad_override;
	u32 j5_i2c3_force;
	bool j5_i2c3_override;
	bool pdisp_live;
};

static u32 *sim_find(struct sim_mmio *s, u32 off, bool create)
{
	size_t i;

	for (i = 0; i < s->count; i++) {
		if (s->regs[i].off == off)
			return &s->regs[i].val;
	}
	if (!create)
		return NULL;
	assert(s->count < MAX_REGS);
	s->regs[s->count].off = off;
	s->regs[s->count].val = 0u;
	return &s->regs[s->count++].val;
}

static void sim_set(struct sim_mmio *s, u32 off, u32 val)
{
	*sim_find(s, off, true) = val;
}

static u32 sim_rd32(void *ctx, u32 off)
{
	struct sim_mmio *s = ctx;
	u32 *slot;

	if (off == 0x00610000u)
		return s->pdisp_live ? CMP40_DISPLAY_READY_CLS : 0xbadf1301u;
	if (off == 0x0000e8d0u)
		return 0x10u;
	if (off == 0x0000d740u) {
		slot = sim_find(s, off, false);
		return (slot ? *slot : 0u) | s->hpd_a_read_mask;
	}
	if (off == 0x0000d970u && s->j5_pad_override)
		return s->j5_pad_force;
	if (off == 0x0000d074u && s->j5_i2c3_override)
		return s->j5_i2c3_force;
	slot = sim_find(s, off, false);
	return slot ? *slot : 0u;
}

static void sim_wr32(void *ctx, u32 off, u32 val)
{
	struct sim_mmio *s = ctx;

	if (off == 0x0002100cu)
		s->wdata_written = true;
	if (off == 0x0000e1b8u || off == 0x0000e288u || off == 0x00132a00u)
		s->forbidden_devinit_written = true;
	if (off == 0x000211a4u && s->uphy_block_clear && val == 0u)
		return;
	if (off == 0x00000200u) {
		sim_set(s, off, val);
		if (val & (1u << 30))
			s->pdisp_live = true;
		return;
	}
	if (off == 0x00611750u) {
		if ((val & 0x80000000u) != 0u)
			s->uphy_seq_writes++;
		sim_set(s, off, val);
		return;
	}
	/* AUXCTL semaphore grant on request and auto-clear TRANSACTREQ. */
	if (off >= 0x0000d954u && ((off - 0x0000d954u) % 80u) == 0u &&
	    ((off - 0x0000d954u) / 80u) < CMP40_PMGR_DP_AUX_COUNT) {
		u32 out = val & ~0x00010000u;

		if (val & 0x00100000u)
			out = (out & ~0x07000000u) | 0x01000000u;
		else
			out &= ~0x07000000u;
		sim_set(s, off, out);
		return;
	}
	sim_set(s, off, val);
}

static void sim_delay_us(void *ctx, u32 us)
{
	(void)ctx;
	(void)us;
}

static void test_full_display_unlock_success(void)
{
	struct sim_mmio sim;
	struct cmp40_display_io io = {
		.rd32 = sim_rd32,
		.wr32 = sim_wr32,
		.delay_us = sim_delay_us,
		.ctx = &sim,
	};
	struct cmp40_display_report rpt;

	memset(&sim, 0, sizeof(sim));
	sim_set(&sim, 0x000211a4u, 1u);
	sim_set(&sim, 0x000215d8u, 1u);
	sim_set(&sim, 0x0002124cu, 1u);
	sim_set(&sim, 0x0002137cu, 1u);
	sim_set(&sim, 0x00021804u, 1u);
	sim_set(&sim, 0x00021808u, 0xfu);
	sim_set(&sim, 0x00000200u, 0x10000000u);
	sim_set(&sim, 0x00610060u, 0x11223344u);
	sim_set(&sim, 0x0000d940u + 3u * 80u, 0x01041412u);
	sim.hpd_a_read_mask = 1u << 9; /* simulates observed 0x30e readback */

	assert(cmp40_display_run(&io, &rpt) == 0);
	assert(rpt.ran);
	assert(rpt.clk_init_ran);
	assert(rpt.pre.pdisp_cls == 0xbadf1301u);
	assert(rpt.post_pmc.pdisp_cls == CMP40_DISPLAY_READY_CLS);
	assert(rpt.sw_sys_cap == 0x11223344u);
	assert(sim.uphy_seq_writes == 66u);
	assert(sim_rd32(&sim, 0x000211a4u) == 1u);
	assert(rpt.aux[3].dpcd_probed);
	assert(rpt.aux[3].dpcd_w0 == 0x01041412u);
	assert(!sim.wdata_written);
	assert(!sim.forbidden_devinit_written);

	cmp40_display_capture(&io, &rpt.post_gates);
	rpt.wdata_end = 0u;
	cmp40_display_prepare_j5(&io, &rpt);
	assert(rpt.j5_ready);
	assert(rpt.j5_status == CMP40_J5_READY);
	assert(rpt.j5_after.hpd == 0x30eu);
	assert(rpt.j5_after.pad == 0xe3a1u);
	assert(cmp40_display_is_ready(&rpt));
}

static void test_uphy_unreadable_and_clear_failure(void)
{
	struct sim_mmio sim;
	struct cmp40_display_io io = {
		.rd32 = sim_rd32,
		.wr32 = sim_wr32,
		.delay_us = sim_delay_us,
		.ctx = &sim,
	};
	struct cmp40_display_report rpt;

	memset(&sim, 0, sizeof(sim));
	sim_set(&sim, 0x000211a4u, 0xbadf1234u);
	assert(cmp40_display_run(&io, &rpt) == -EIO);
	assert(!rpt.clk_init_ran);
	assert(!sim.wdata_written);

	memset(&sim, 0, sizeof(sim));
	sim_set(&sim, 0x000211a4u, 1u);
	sim.uphy_block_clear = true;
	assert(cmp40_display_run(&io, &rpt) == -EIO);
	assert(sim_rd32(&sim, 0x000211a4u) == 1u);
	assert(!rpt.clk_init_ran);
	assert(!sim.wdata_written);
}

static void test_j5_error_statuses(void)
{
	struct sim_mmio sim;
	struct cmp40_display_io io = {
		.rd32 = sim_rd32,
		.wr32 = sim_wr32,
		.delay_us = sim_delay_us,
		.ctx = &sim,
	};
	struct cmp40_display_report rpt;

	memset(&sim, 0, sizeof(sim));
	memset(&rpt, 0, sizeof(rpt));
	sim.j5_pad_override = true;
	sim.j5_pad_force = 0xbadf0001u;
	cmp40_display_prepare_j5(&io, &rpt);
	assert(!rpt.j5_ready);
	assert(rpt.j5_status == CMP40_J5_UNREADABLE);
	assert(!rpt.j5_has_after);

	memset(&sim, 0, sizeof(sim));
	memset(&rpt, 0, sizeof(rpt));
	sim.j5_pad_override = true;
	sim.j5_pad_force = 0x1234u;
	cmp40_display_prepare_j5(&io, &rpt);
	assert(!rpt.j5_ready);
	assert(rpt.j5_status == CMP40_J5_PAD_MODE);
	assert(rpt.j5_has_after);

	memset(&sim, 0, sizeof(sim));
	memset(&rpt, 0, sizeof(rpt));
	sim.j5_i2c3_override = true;
	sim.j5_i2c3_force = 1u;
	cmp40_display_prepare_j5(&io, &rpt);
	assert(!rpt.j5_ready);
	assert(rpt.j5_status == CMP40_J5_I2C_RELEASE);
}

int main(void)
{
	test_full_display_unlock_success();
	test_uphy_unreadable_and_clear_failure();
	test_j5_error_statuses();
	puts("Display core: PDISP/UPHY/AUX/J5 and safety checks passed");
	return 0;
}
