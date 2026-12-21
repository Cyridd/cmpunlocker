#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-2.0-only
# Optional boot wrapper for running gen3.sh after native NVIDIA initialization.
set -euo pipefail

die() { printf 'CMPUNLOCKER Gen3 boot: %s\n' "$*" >&2; exit 1; }
rd() { if [[ -r $1 ]]; then printf '%s' "$(<"$1")"; else printf '?'; fi; }

gen3_script=${CMP40_GEN3_SCRIPT:-/usr/lib/cmp40-unlock/gen3.sh}
speed_tool=${CMP40_SPEED_TOOL:-/usr/lib/cmp40-unlock/cmp40_pcie_speed}
guard=${CMP40_GUARD_FILE:-/run/modprobe.d/cmp40-block-nvidia.conf}
sys_pci=${CMP40_SYS_PCI:-/sys/bus/pci/devices}
sys_mod=${CMP40_SYS_MODULE:-/sys/module/cmp40_preboot}
gpu=${CMP40_GPU:-}

[[ ! -e $guard && ! -L $guard ]] || die "failure guard exists at $guard; power off before running Gen3"
[[ -x $gen3_script || -r $gen3_script ]] || die "gen3 helper not found at $gen3_script"
[[ -x $speed_tool ]] || die "speed tool not found or not executable at $speed_tool"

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
# Unload it only when unlock_error=0, resources_retained=N, and (if gen3=Y) gen3_ready=Y.
if [[ -d $sys_mod ]]; then
    p=$sys_mod/parameters
    mode=$(rd "$p/mode")
    ue=$(rd "$p/unlock_error")
    rr=$(rd "$p/resources_retained")
    g3=$(rd "$p/gen3")
    g3r=$(rd "$p/gen3_ready")
    if [[ $mode == unlock && $ue == 0 && $rr == N && ( $g3 != Y || $g3r == Y ) ]]; then
        modprobe -r cmp40_preboot || die "could not unload completed cmp40_preboot"
    else
        die "refusing to unload cmp40_preboot (mode=$mode unlock_error=$ue resources_retained=$rr gen3=$g3 gen3_ready=$g3r)"
    fi
fi

modprobe nvidia || die "could not load NVIDIA"

exec bash "$gen3_script" --gpu "$gpu" --speed-tool "$speed_tool"
