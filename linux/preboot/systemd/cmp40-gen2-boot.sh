#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-2.0-only
# Optional boot wrapper for running gen2.sh after native proprietary NVIDIA init.
set -euo pipefail

die() { printf 'CMPUNLOCKER Gen2 boot: %s\n' "$*" >&2; exit 1; }
rd() { if [[ -r $1 ]]; then printf '%s' "$(<"$1")"; else printf '?'; fi; }

gen2_script=${CMP40_GEN2_SCRIPT:-/usr/lib/cmp40-unlock/gen2.sh}
guard=${CMP40_GUARD_FILE:-/run/modprobe.d/cmp40-block-nvidia.conf}
sys_pci=${CMP40_SYS_PCI:-/sys/bus/pci/devices}
sys_mod=${CMP40_SYS_MODULE:-/sys/module/cmp40_preboot}
gpu=${CMP40_GPU:-}

[[ ! -e $guard && ! -L $guard ]] || die "failure guard exists at $guard; power off before running Gen2"
[[ -x $gen2_script || -r $gen2_script ]] || die "gen2 helper not found at $gen2_script"

if [[ -z $gpu ]]; then
    found=()
    for dev in "$sys_pci"/*; do
        [[ -r $dev/vendor && -r $dev/device ]] || continue
        if [[ $(<"$dev/vendor") == 0x10de && $(<"$dev/device") == 0x1f0b ]]; then
            found+=("${dev##*/}")
        fi
    done
    ((${#found[@]} == 1)) || die "expected exactly one 10de:1f0b device (found ${#found[@]}); set CMP40_GPU"
    gpu=${found[0]}
fi

# After a verified initramfs unlock, cmp40_preboot remains loaded in mode=unlock.
# Unload it only when unlock_error=0 and resources_retained=N are both confirmed.
if [[ -d $sys_mod ]]; then
    p=$sys_mod/parameters
    mode=$(rd "$p/mode")
    ue=$(rd "$p/unlock_error")
    rr=$(rd "$p/resources_retained")
    if [[ $mode == unlock && $ue == 0 && $rr == N ]]; then
        modprobe -r cmp40_preboot || die "could not unload completed cmp40_preboot"
    else
        die "refusing to unload cmp40_preboot (mode=$mode unlock_error=$ue resources_retained=$rr)"
    fi
fi

modprobe nvidia || die "could not load NVIDIA"

exec bash "$gen2_script" --gpu "$gpu"
