#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-2.0-only
# Explicit pre-driver unlock. No unbind, reset, PCI rescan or background task.
set -euo pipefail
usage() {
    echo "Usage: sudo $0 --gpu 0000:01:00.0 [--load-nvidia] [--gen2 prepare|targets|retrain] [--gen2-policy rmw|windows] [--gen3] [--devid-swap] [--display]"
    echo "The target must be an unbound 10de:1f0b; firmware/module must be installed."
}
die() { echo "cmpunlocker: $*" >&2; exit 1; }
gpu='' load_nvidia=0 gen2=off gen2_policy=rmw gen3=0 devid_swap=0 display=0
while (($#)); do
    case "$1" in
        --gpu) (($# >= 2)) || die "--gpu needs a PCI address"; gpu=$2; shift 2 ;;
        --load-nvidia) load_nvidia=1; shift ;;
        --gen2) (($# >= 2)) || die "--gen2 needs prepare, targets or retrain"; gen2=$2; shift 2 ;;
        --gen2-policy) (($# >= 2)) || die "--gen2-policy needs rmw or windows"; gen2_policy=$2; shift 2 ;;
        --gen3) gen3=1; shift ;;
        --devid-swap) devid_swap=1; shift ;;
        --display) display=1; shift ;;
        -h|--help) usage; exit 0 ;;
        *) usage; die "unknown argument: $1" ;;
    esac
done
[[ $gpu =~ ^[0-9a-f]{4}:[0-9a-f]{2}:[0-9a-f]{2}\.[0-7]$ ]] || die "specify the full lowercase PCI address with --gpu"
[[ $gen2 == off || $gen2 == prepare || $gen2 == targets || $gen2 == retrain ]] || die "--gen2 needs prepare, targets or retrain"
[[ $gen2_policy == rmw || $gen2_policy == windows ]] || die "--gen2-policy needs rmw or windows"
[[ $gen2 != off || $gen2_policy == rmw ]] || die "--gen2-policy requires --gen2"
((!gen3)) || [[ $gen2 == off ]] || die "--gen3 cannot be combined with --gen2"
((!devid_swap)) || ((gen3)) || die "--devid-swap requires --gen3"
((!display)) || ((gen3)) || die "--display requires --gen3"
((EUID == 0)) || die "run as root"
device=/sys/bus/pci/devices/$gpu
[[ -d $device ]] || die "PCI device $gpu does not exist"
[[ $(cat "$device/vendor") == 0x10de && $(cat "$device/device") == 0x1f0b ]] || die "target is not CMP 40HX (10de:1f0b)"
[[ ! -L $device/driver ]] || die "a driver owns $gpu; boot with the GPU unbound before using this tool"
[[ ! -d /sys/module/cmp40_preboot ]] || die "cmp40_preboot is already loaded; inspect its status before another operation"
if ((load_nvidia)); then
    [[ ! -d /sys/module/nvidia ]] || die "NVIDIA is already loaded; boot without NVIDIA to load the proprietary driver"
    [[ $(modinfo -F license nvidia) == NVIDIA ]] || die "--load-nvidia requires the proprietary kernel module"
fi
modprobe_args=(target="$gpu" mode=unlock driver_handoff=1 stock_handoff=1 small_wpr_heap=1
    gen2="$gen2" gen2_policy="$gen2_policy" gen3="$gen3")
if ((devid_swap)); then
    modprobe_args+=(devid_swap=1)
fi
if ((display)); then
    modprobe_args+=(display=1)
fi
modprobe cmp40_preboot "${modprobe_args[@]}"
parameters=/sys/module/cmp40_preboot/parameters
[[ $(cat "$parameters/unlock_error") == 0 && $(cat "$parameters/resources_retained") == N ]] ||
    die "unlock failed or DMA resources are retained; read dmesg and power off before loading NVIDIA"
echo "Pre-driver unlock completed on $gpu; native driver/workload verification is still required."
if ((gen3)); then
    [[ $(cat "$parameters/gen3_ready") == Y ]] || die "Gen3 fuse-shadow unlock did not confirm Gen3 capability; inspect dmesg before loading NVIDIA"
    sms=$(cat "$parameters/active_sms" 2>/dev/null || echo "?")
    devid=$(cat "$parameters/active_devid" 2>/dev/null || echo "0")
    printf 'Pre-driver Gen3 capability ready on %s (SMs=%s, XVE_DEVID=0x%04x; load NVIDIA with Gen3 enabled, then run gen3.sh).\n' "$gpu" "$sms" "$devid"
fi
if ((display)); then
    [[ $(cat "$parameters/display_ready") == Y ]] || die "display unlock did not confirm PDISP/J5 readiness; inspect dmesg before loading a GPU driver"
    echo "Pre-driver display unlock ready on $gpu (PDISP class 0xc5700400, clocks and J5 I2C3 verified)."
fi
if [[ $gen2 != off ]]; then
    gen2_error=$(cat "$parameters/gen2_error")
    [[ $(cat "$parameters/gen2_device_ok") == Y ]] || die "Gen2 experiment did not confirm a healthy unlocked device; read dmesg before loading NVIDIA"
    [[ $gen2_error == 0 || $gen2_error == -110 ]] || die "Gen2 preparation failed (errno=$gen2_error); inspect the register readbacks before loading NVIDIA"
    echo "Gen2 experiment: errno=$gen2_error Link Status=$(cat "$parameters/gen2_link_status") (decimal)."
fi
if ((load_nvidia)); then
    if ((gen3)); then
        modprobe nvidia NVreg_EnablePCIeGen3=1 NVreg_RegistryDwords="RMPcieLinkSpeed=0x5"
        echo "Proprietary NVIDIA loaded with Gen3 enabled. Run gen3.sh --gpu $gpu to train 8.0 GT/s."
    else
        modprobe nvidia
        echo "Proprietary NVIDIA loaded. Verify compute with a workload."
    fi
fi
