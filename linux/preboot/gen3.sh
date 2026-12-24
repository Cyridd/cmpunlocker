#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-2.0-only
# Explicit one-shot PCIe Gen3 activation through NVIDIA RM after pre-driver gen3=1 unlock.
set -euo pipefail
usage() { echo "Usage: sudo $0 --gpu 0000:01:00.0 [--speed-tool /path/cmp40_pcie_speed]"; }
die() { printf 'CMPUNLOCKER Gen3: %s\n' "$*" >&2; exit 1; }
gpu='' speed_tool=''
while (($#)); do
    case "$1" in
        --gpu) (($# >= 2)) || die "--gpu needs a PCI address"; gpu=$2; shift 2 ;;
        --speed-tool) (($# >= 2)) || die "--speed-tool needs a path"; speed_tool=$2; shift 2 ;;
        -h|--help) usage; exit 0 ;;
        *) usage; die "unknown argument: $1" ;;
    esac
done
[[ $gpu =~ ^[0-9a-f]{4}:[0-9a-f]{2}:[0-9a-f]{2}\.[0-7]$ ]] || die "specify the full lowercase PCI address with --gpu"
((EUID == 0)) || die "run as root"
for tool in nvidia-smi setpci; do
    command -v "$tool" >/dev/null || die "$tool is required"
done
device=/sys/bus/pci/devices/$gpu
dev_id=$(<"$device/device")
[[ -d $device && $(<"$device/vendor") == 0x10de && ( $dev_id == 0x1f0b || $dev_id == 0x1f06 || $dev_id == 0x1f07 ) ]] || die "target is not CMP40HX (or swapped TU106 1f06/1f07)"
[[ $(basename -- "$(readlink -f "$device/driver")") == nvidia ]] || die "NVIDIA does not own the target"
# Calling nvidia-smi checks driver health and triggers /dev/nvidia* node creation.
nvidia-smi -i "$gpu" -q >/dev/null || die "NVIDIA is not responding"
lcap=$(setpci -s "$gpu" CAP_EXP+0c.L)
lcap2=$(setpci -s "$gpu" CAP_EXP+2c.L)
[[ $lcap =~ ^[[:xdigit:]]{8}$ && $lcap != ffffffff && $lcap2 =~ ^[[:xdigit:]]{8}$ && $lcap2 != ffffffff ]] ||
    die "cannot read live Link Capabilities"
if (( (16#$lcap & 15) < 3 || (16#$lcap2 & 8) == 0 )); then
    die "GPU does not advertise Gen3 capability (LnkCap=0x$lcap LnkCap2=0x$lcap2); run pre-driver unlock with gen3=1 first"
fi
status=$(setpci -s "$gpu" CAP_EXP+12.W)
[[ $status =~ ^[[:xdigit:]]{4}$ && $status != ffff ]] || die "cannot read live Link Status"
if (( (16#$status & 15) == 3 && (16#$status & 0x3f0) != 0 && (16#$status & 0x800) == 0 )); then
    printf 'CMP40HX already has an active Gen3 link; no writes needed.\n'
    exit 0
fi
if [[ -z $speed_tool ]]; then
    script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
    if [[ -x $script_dir/build/cmp40_pcie_speed ]]; then
        speed_tool=$script_dir/build/cmp40_pcie_speed
    elif command -v cmp40_pcie_speed >/dev/null 2>&1; then
        speed_tool=$(command -v cmp40_pcie_speed)
    else
        die "cmp40_pcie_speed not found; build it with 'make -C linux/preboot build/cmp40_pcie_speed' or pass --speed-tool"
    fi
fi
[[ -x $speed_tool ]] || die "speed tool is not executable: $speed_tool"
"$speed_tool" --gpu "$gpu" 2 3 || die "NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED failed"
status=$(setpci -s "$gpu" CAP_EXP+12.W)
[[ $status =~ ^[[:xdigit:]]{4}$ && $status != ffff ]] || die "cannot read Link Status after Gen3 request"
if (( (16#$status & 15) != 3 || (16#$status & 0x3f0) == 0 || (16#$status & 0x800) != 0 )); then
    die "link did not settle at Gen3 (LnkSta=0x$status)"
fi
nvidia-smi -i "$gpu" >/dev/null || die "NVIDIA health check failed after Gen3"
printf 'CMP40HX Gen3 trained successfully (LnkSta=0x%s). Verify a transfer and compute workload.\n' "$status"
