#!/usr/bin/bash
# SPDX-License-Identifier: GPL-2.0-only
# Dracut module for running CMP 40HX pre-driver compute unlock before udev.

check() {
    # Opt-in only: add `add_dracutmodules+=" cmp40-unlock "` in /etc/dracut.conf.d/.
    return 255
}

depends() {
    echo systemd
    return 0
}

_cmp40_firmware_root() {
    local rel=$1
    if [[ -s /usr/lib/firmware/$rel ]]; then
        printf '/usr/lib/firmware\n'
    elif [[ -s /lib/firmware/$rel ]]; then
        printf '/lib/firmware\n'
    else
        return 1
    fi
}

_cmp40_check_inputs() {
    local kver=${kernel:?dracut must set kernel}
    local firmware f
    if ! modinfo -k "$kver" cmp40_preboot &>/dev/null; then
        dwarn "cmp40-unlock: cmp40_preboot is missing for $kver; unlock skipped (rebuild and install the module, then regenerate the initramfs)"
        return 1
    fi
    if ! firmware=$(modinfo -k "$kver" -F firmware cmp40_preboot) || [[ -z $firmware ]]; then
        dwarn "cmp40-unlock: cannot read cmp40_preboot firmware list for $kver; unlock skipped"
        return 1
    fi
    while IFS= read -r f; do
        [[ -n $f ]] || continue
        if ! _cmp40_firmware_root "$f" >/dev/null; then
            dwarn "cmp40-unlock: firmware $f is missing or empty; unlock skipped"
            return 1
        fi
    done <<< "$firmware"
    return 0
}

installkernel() {
    _cmp40_check_inputs || return 0
    hostonly='' instmods cmp40_preboot
}

install() {
    local kver=${kernel:?dracut must set kernel}
    local mdir=${moddir:?dracut must set moddir}
    local unitdir=${systemdsystemunitdir:?dracut must set systemdsystemunitdir}
    local idir=${initdir:?dracut must set initdir}
    local firmware f root fwdir=''
    _cmp40_check_inputs || return 0

    firmware=$(modinfo -k "$kver" -F firmware cmp40_preboot)
    while IFS= read -r f; do
        [[ -n $f ]] || continue
        root=$(_cmp40_firmware_root "$f") || return 1
        fwdir="$root/${f%/*}"
        inst_simple "$root/$f" "$root/$f" || return 1
    done <<< "$firmware"
    if [[ -n $fwdir && -d $fwdir ]]; then
        for f in "$fwdir"/*; do
            [[ -f $f ]] || continue
            inst_simple "$f" "$f" || return 1
        done
    fi

    inst_multiple bash modprobe mkdir rm false || return 1
    inst_script "$mdir/cmp40-initrd-unlock" /usr/lib/cmp40-unlock/cmp40-initrd-unlock || return 1
    inst_simple "$mdir/cmp40-unlock.service" "$unitdir/cmp40-unlock.service" || return 1
    mkdir -p "$idir$unitdir/sysinit.target.wants" || return 1
    ln_r "$unitdir/cmp40-unlock.service" "$unitdir/sysinit.target.wants/cmp40-unlock.service" || return 1
}
