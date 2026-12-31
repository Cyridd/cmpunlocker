// SPDX-License-Identifier: GPL-2.0-only
/* CMP40HX-only pre-driver unlock; exact target and explicit mode required. */
#include <linux/init.h>
#include <linux/module.h>
#include <linux/pci.h>
#include <linux/pm_runtime.h>
#include <linux/string.h>

#include "display.h"
#include "inspect.h"
#include "gen2.h"
#include "unlock.h"

static char *target;
module_param(target, charp, 0444);
MODULE_PARM_DESC(target, "Exact PCI address of one CMP40HX in domain:bus:slot.function format");

static char *mode = "inspect";
module_param(mode, charp, 0444);
MODULE_PARM_DESC(mode, "inspect/sec2_timeline: read only; sec2_ports/sec2_vm: diagnostic reads with restored ports/window; direct: SS0/SS1; unlock: Booter; l3_audit: read-only L3 fuse/link audit; gen2_runtime: idle-driver PCIe experiment");
static bool timeline_armed;
module_param(timeline_armed, bool, 0444);
MODULE_PARM_DESC(timeline_armed, "Read-only SEC2 timeline is sampling; start the first native query now");

static int unlock_error;
module_param(unlock_error, int, 0444);
MODULE_PARM_DESC(unlock_error, "Operation errno; always check before loading NVIDIA");
static bool resources_retained;
module_param(resources_retained, bool, 0444);
MODULE_PARM_DESC(resources_retained, "Firmware could not stop; keep module resident and power off");
static bool driver_handoff = true;
module_param(driver_handoff, bool, 0444);
/* Keep existing modprobe configurations and initramfs images working. */
module_param_named(cpu_rm_handoff, driver_handoff, bool, 0444);
MODULE_PARM_DESC(cpu_rm_handoff, "Legacy name for driver_handoff");
MODULE_PARM_DESC(driver_handoff, "Reset stopped SEC2, clear DMEM, restore stock FECS protection before NVIDIA initialization");
static bool stock_handoff = true;
module_param(stock_handoff, bool, 0444);
MODULE_PARM_DESC(stock_handoff, "Use published CMP40HX GPU-side selector and stock-FECS-relock payload");
static bool locked_control;
module_param(locked_control, bool, 0444);
MODULE_PARM_DESC(locked_control, "Diagnostic stock-handoff control with SS0/SS1 kept zero");
static bool signed_unload;
module_param(signed_unload, bool, 0444);
MODULE_PARM_DESC(signed_unload, "Diagnostic: force production Booter Unload after WPR2 teardown, before NVIDIA initialization");
static bool unload_before_down;
module_param(unload_before_down, bool, 0444);
MODULE_PARM_DESC(unload_before_down, "Diagnostic: preserve the measured FWSEC WPR2 range in the payload, then run signed Unload before teardown");
static bool unload_full_wpr;
module_param(unload_full_wpr, bool, 0444);
MODULE_PARM_DESC(unload_full_wpr, "Diagnostic: substitute complete planned Booter WPR bounds, rather than FRTS-only, before signed Unload");
static bool small_wpr_heap = true;
module_param(small_wpr_heap, bool, 0444);
MODULE_PARM_DESC(small_wpr_heap, "Driver handoff: 1-MiB Booter WPR heap instead of 88 MiB; required for the tested proprietary path");
static bool gen3;
module_param(gen3, bool, 0444);
MODULE_PARM_DESC(gen3, "Opt-in pre-driver volatile PCIe Gen3 fuse-shadow unlock (mode=unlock only; never burns fuses)");
static bool gen3_ready;
module_param(gen3_ready, bool, 0444);
MODULE_PARM_DESC(gen3_ready, "Pre-driver Gen3 capability and Row-0 security restore verified with PLM gates closed");
static bool devid_swap;
module_param(devid_swap, bool, 0444);
MODULE_PARM_DESC(devid_swap, "Opt-in volatile PCI Device ID swap (requires gen3=1: 36 SM -> 0x1f07 RTX 2070, 34 SM -> 0x1f06 RTX 2060 SUPER)");
static bool display;
module_param(display, bool, 0444);
MODULE_PARM_DESC(display, "Opt-in experimental volatile display-output unlock for ASUS CMP 40HX 1043:8804 (requires gen3=1; never burns fuses)");
static bool display_ready;
module_param(display_ready, bool, 0444);
MODULE_PARM_DESC(display_ready, "Pre-driver PDISP class 0xc5700400, clocks, J5 I2C3 setup and zero FUSE_WDATA verified after gate closure");
static unsigned int active_sms;
module_param(active_sms, uint, 0444);
MODULE_PARM_DESC(active_sms, "Active SM count read from STATUS_OPT_TPC_GPC0..2 after volatile fuse-shadow unlock");
static unsigned int active_devid;
module_param(active_devid, uint, 0444);
MODULE_PARM_DESC(active_devid, "Active PCI Device ID read from NV_XVE_ID after volatile fuse-shadow unlock");
static bool loader_control;
module_param(loader_control, bool, 0444);
MODULE_PARM_DESC(loader_control, "Diagnostic: run an internal DMEM marker/EXIT NS probe through the native generic SEC2 loader");
static bool loader_fb_control;
module_param(loader_fb_control, bool, 0444);
MODULE_PARM_DESC(loader_fb_control, "Diagnostic: source the NS marker probe from temporary physical local FB instead of coherent sysmem");
static bool loader_virtual_control;
module_param(loader_virtual_control, bool, 0444);
MODULE_PARM_DESC(loader_virtual_control, "Diagnostic: use separate temporary local-FB instance/page tables and ctxDma 1 for the NS marker probe");
static bool loader_native_fbif;
module_param(loader_native_fbif, bool, 0444);
MODULE_PARM_DESC(loader_native_fbif, "Diagnostic: repeat the virtual NS probe using the exact native-capture FBIF_CTL value 0x10");
static bool loader_native_addresses;
module_param(loader_native_addresses, bool, 0444);
MODULE_PARM_DESC(loader_native_addresses, "Diagnostic: NS probe at native instance 0x1fdf96000 / first code PA 0x1fdf97000, with WPR2 down");
static bool loader_native_physical;
module_param(loader_native_physical, bool, 0444);
MODULE_PARM_DESC(loader_native_physical, "Diagnostic: physical FB NS probe from first native code PA 0x1fdf97000, with WPR2 down");
static unsigned int loader_boundary;
module_param(loader_boundary, uint, 0444);
MODULE_PARM_DESC(loader_boundary, "Diagnostic physical NS probe: 1 last page before former WPR, 2 first WPR page, 3 first heap page");
static bool mmu_invalidate;
module_param(mmu_invalidate, bool, 0444);
MODULE_PARM_DESC(mmu_invalidate, "Diagnostic: invalidate all MMU PDB/VA mappings with global ACK after quiesced driver handoff");

static char *gen2 = "off";
module_param(gen2, charp, 0444);
MODULE_PARM_DESC(gen2, "Opt-in pre-driver Gen2 experiment: off/prepare/targets/retrain (pre-driver unlock only)");
static char *gen2_policy = "rmw";
module_param(gen2_policy, charp, 0444);
MODULE_PARM_DESC(gen2_policy, "Gen2 register policy: rmw preserves unrelated bits; windows uses the Windows full MISC/CYA constants");
static int gen2_error;
module_param(gen2_error, int, 0444);
MODULE_PARM_DESC(gen2_error, "Separate Gen2 errno; never causes compute-unlock FLR");
static bool gen2_device_ok;
module_param(gen2_device_ok, bool, 0444);
MODULE_PARM_DESC(gen2_device_ok, "Gen2 experiment ended with accessible GPU, active link and full compute selectors");
static unsigned int gen2_link_status;
module_param(gen2_link_status, uint, 0444);
MODULE_PARM_DESC(gen2_link_status, "Live PCIe Link Status after the Gen2 experiment");

static int __init cmp40_preboot_init(void)
{
    struct pci_dev *pdev = NULL;
    bool unlock, do_gen2, runtime_gen2, l3_audit;
    int ret;

    /* No wildcard selection, implicit writes, detach or background work. */
    if (!target || strlen(target) != 12)
        return -EINVAL;
    if (!mode || (strcmp(mode, "inspect") && strcmp(mode, "unlock") && strcmp(mode, "direct") && strcmp(mode, "l3_audit") && strcmp(mode, "sec2_ports") && strcmp(mode, "sec2_vm") && strcmp(mode, "sec2_timeline") && strcmp(mode, "gen2_runtime")))
        return -EINVAL;
    runtime_gen2 = !strcmp(mode, "gen2_runtime");
    l3_audit = !strcmp(mode, "l3_audit");
    unlock = !strcmp(mode, "unlock") || !strcmp(mode, "direct") || l3_audit;
    if (!gen2 || (strcmp(gen2, "off") && strcmp(gen2, "prepare") && strcmp(gen2, "targets") && strcmp(gen2, "retrain")) ||
        !gen2_policy || (strcmp(gen2_policy, "rmw") && strcmp(gen2_policy, "windows")))
        return -EINVAL;
    do_gen2 = strcmp(gen2, "off") != 0;
    if (runtime_gen2 && strcmp(gen2, "retrain"))
        return -EINVAL;
    if (do_gen2 && ((!runtime_gen2 && strcmp(mode, "unlock")) || !stock_handoff || !driver_handoff ||
                   !small_wpr_heap || locked_control || signed_unload || loader_control ||
                   mmu_invalidate || unload_before_down || unload_full_wpr ||
                   loader_fb_control || loader_virtual_control || loader_native_fbif ||
                   loader_native_addresses || loader_native_physical || loader_boundary))
        return -EINVAL;
    if (locked_control && (strcmp(mode, "unlock") || !stock_handoff || !driver_handoff))
        return -EINVAL;
    if (signed_unload && (strcmp(mode, "unlock") || !stock_handoff || !driver_handoff))
        return -EINVAL;
    if (unload_before_down && (!signed_unload || !locked_control || loader_control))
        return -EINVAL;
    if (unload_full_wpr && !unload_before_down)
        return -EINVAL;
    if (!strcmp(mode, "unlock") && small_wpr_heap && (!stock_handoff || !driver_handoff || signed_unload || loader_boundary))
        return -EINVAL;
    if (gen3 && (strcmp(mode, "unlock") || do_gen2 || !stock_handoff || !driver_handoff ||
                 !small_wpr_heap || locked_control || signed_unload || loader_control ||
                 mmu_invalidate || unload_before_down || unload_full_wpr ||
                 loader_fb_control || loader_virtual_control || loader_native_fbif ||
                 loader_native_addresses || loader_native_physical || loader_boundary))
        return -EINVAL;
    if (devid_swap && !gen3)
        return -EINVAL;
    if (display && !gen3)
        return -EINVAL;
    if (l3_audit && (!stock_handoff || !driver_handoff || !small_wpr_heap ||
                     locked_control || signed_unload || loader_control ||
                     mmu_invalidate || unload_before_down || unload_full_wpr ||
                     loader_fb_control || loader_virtual_control || loader_native_fbif ||
                     loader_native_addresses || loader_native_physical || loader_boundary))
        return -EINVAL;
    if (loader_control && (signed_unload || strcmp(mode, "unlock") || !stock_handoff || !driver_handoff))
        return -EINVAL;
    if (loader_fb_control && (!loader_control || !locked_control || signed_unload))
        return -EINVAL;
    if (loader_virtual_control && !loader_fb_control)
        return -EINVAL;
    if (loader_native_fbif && !loader_virtual_control)
        return -EINVAL;
    if (loader_native_addresses && (!loader_virtual_control || loader_native_fbif))
        return -EINVAL;
    if (loader_native_physical && (!loader_fb_control || loader_virtual_control || loader_native_addresses))
        return -EINVAL;
    if (loader_boundary > 3 || (loader_boundary && (!loader_fb_control || loader_virtual_control || loader_native_addresses || loader_native_physical)))
        return -EINVAL;
    if (mmu_invalidate && (strcmp(mode, "unlock") || !stock_handoff || !driver_handoff))
        return -EINVAL;
    while ((pdev = pci_get_device(PCI_VENDOR_ID_NVIDIA, 0x1f0b, pdev)))
        if (!strcmp(pci_name(pdev), target))
            break;
    if (!pdev)
        return -ENODEV;
    if (display && (pdev->subsystem_vendor != CMP40_ASUS_SUBSYS_VENDOR ||
                    pdev->subsystem_device != CMP40_ASUS_SUBSYS_DEVICE)) {
        pci_err(pdev, "CMPUNLOCKER: display unlock requires ASUS CMP 40HX subsystem %04x:%04x (found %04x:%04x)\n",
                CMP40_ASUS_SUBSYS_VENDOR, CMP40_ASUS_SUBSYS_DEVICE,
                pdev->subsystem_vendor, pdev->subsystem_device);
        ret = -EOPNOTSUPP;
        goto put_device;
    }
    /* PCI locking does not prevent runtime suspend while firmware is read.
     * Resume before taking the PCI lock, because resume callbacks may lock it.
     * Inspection pins only an already active device and never wakes it.
     */
    if (unlock && READ_ONCE(pdev->driver)) {
        ret = -EBUSY;
        goto put_device;
    }
    ret = unlock ? pm_runtime_resume_and_get(&pdev->dev)
                 : pm_runtime_get_if_active(&pdev->dev);
    if (ret < 0 || (!unlock && !ret)) {
        if (!ret)
            ret = -EHOSTDOWN;
        goto put_device;
    }
    pci_dev_lock(pdev);
    if (pdev->current_state != PCI_D0) {
        ret = -EHOSTDOWN;
        goto out;
    }
    if (unlock && pdev->driver) {
        pci_err(pdev, "CMPUNLOCKER: refusing unlock while driver %s owns the card\n",
                pdev->driver->name);
        ret = -EBUSY;
        goto out;
    }
    if (runtime_gen2) {
        struct cmp40_gen2_result result;

        /* No firmware runs, DMA allocation, detach, PCI enable or FLR here.
         * The external diagnostic helper checks the proprietary driver and its clients;
         * gen2.c additionally requires halted GSP and full selectors.
         */
        gen2_error = cmp40_gen2_runtime(pdev, !strcmp(gen2_policy, "windows"), &result);
        gen2_device_ok = result.device_ok;
        gen2_link_status = result.link_status;
        pci_info(pdev, "CMPUNLOCKER: GEN2_RUNTIME_RESULT error=%d device_ok=%u status=%04x\n",
                 gen2_error, gen2_device_ok, gen2_link_status);
        ret = 0;
    } else if (!strcmp(mode, "sec2_timeline")) {
        /* Keep the device/active-power references, but do not hold the PCI
         * device lock across sampling: native initialization must proceed.
         * This mode performs no GPU writes or ownership transitions.
         */
        pci_dev_unlock(pdev);
        ret = cmp40_sec2_timeline(pdev, &timeline_armed);
        goto release_power;
    } else if (!strcmp(mode, "sec2_vm")) {
        ret = cmp40_sec2_vm(pdev);
        if (!ret)
            pci_info(pdev, "CMPUNLOCKER: SEC2_VM_CAPTURE (window restored; see walk_status)\n");
    } else if (!strcmp(mode, "sec2_ports")) {
        ret = cmp40_sec2_ports(pdev);
        if (!ret)
            pci_info(pdev, "CMPUNLOCKER: SEC2_PORTS_PASS (index ports restored; memory unchanged)\n");
    } else if (!unlock) {
        ret = cmp40_inspect(pdev);
        if (!ret)
            cmp40_gen2_snapshot(pdev, "inspect");
        if (!ret)
            pci_info(pdev, "CMPUNLOCKER: INSPECT_PASS (no writes)\n");
    } else if (!strcmp(mode, "direct")) {
        ret = cmp40_direct_selectors(pdev);
        if (!ret)
            pci_info(pdev, "CMPUNLOCKER: PRE_DRIVER_DIRECT_PASS (driver compatibility untested)\n");
    } else {
        if (do_gen2)
            cmp40_gen2_snapshot(pdev, "before_compute");
        ret = turing_unlock_card(pdev, &resources_retained, driver_handoff,
                                 stock_handoff, locked_control, signed_unload, loader_control, mmu_invalidate, unload_before_down, loader_fb_control, loader_virtual_control, loader_native_fbif, loader_native_addresses, loader_native_physical, loader_boundary, unload_full_wpr, small_wpr_heap, l3_audit, gen3, devid_swap, display, &gen3_ready, &display_ready, &active_sms, &active_devid);
        if (!ret)
            pci_info(pdev, "CMPUNLOCKER: %s\n",
                     l3_audit ? "L3_AUDIT_PASS (read-only fuse gate audit; verify L3_AUDIT gate restoration)" :
                     display ? "PRE_DRIVER_UNLOCK_DISPLAY_PASS (check display_ready and dmesg before loading GPU driver)" :
                     gen3 ? "PRE_DRIVER_UNLOCK_GEN3_PASS (load NVIDIA with Gen3 enabled, then run gen3.sh)" :
                     locked_control ? "PRE_DRIVER_CONTROL_PASS (verify native driver and workload next)" :
                                      "PRE_DRIVER_UNLOCK_PASS (verify native driver and workload next)");
        /* turing_unlock_card has already freed DMA and restored device state.
         * Keep link errors out of its FLR cleanup and unlock_error entirely.
         */
        if (!ret && !resources_retained && do_gen2) {
            struct cmp40_gen2_result result;

            gen2_error = cmp40_gen2_prepare(pdev, !strcmp(gen2, "retrain") ? 2 :
                                           !strcmp(gen2, "targets") ? 1 : 0,
                                           !strcmp(gen2_policy, "windows"), &result);
            gen2_device_ok = result.device_ok;
            gen2_link_status = result.link_status;
            pci_info(pdev, "CMPUNLOCKER: GEN2_RESULT error=%d device_ok=%u status=%04x\n",
                     gen2_error, gen2_device_ok, gen2_link_status);
        }
    }
out:
    pci_dev_unlock(pdev);
release_power:
    if (!resources_retained)
        pm_runtime_put(&pdev->dev);
    /* Retained DMA requires both the module and the power reference to live. */
put_device:
    pci_dev_put(pdev);
    unlock_error = ret;
    if (resources_retained) {
        /* A failed module_init frees the module even if it holds a reference.
         * Keep this pinned module alive while firmware still owns DMA buffers.
         * This is a recorded failure, never a successful unlock.
         */
        pr_err("CMPUNLOCKER: RETAINED_ERROR errno=%d; power off before loading a GPU driver\n", ret);
        return 0;
    }
    return ret;
}

static void __exit cmp40_preboot_exit(void)
{
    cmp40_sec2_timeline_release();
}

module_init(cmp40_preboot_init);
module_exit(cmp40_preboot_exit);
MODULE_LICENSE("GPL");
MODULE_DESCRIPTION("CMP40HX pre-driver unlock and inspection");
MODULE_VERSION("0.17.0");
