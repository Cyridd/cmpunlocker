#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
# Build the CMP 40HX RM 0x20810107 LD_PRELOAD shim (64-bit by default, optional 32-bit).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
CC="${CC:-gcc}"
BUILD_32=0
OUT_DIR="${OUT_DIR:-$SCRIPT_DIR/build}"

usage() {
    cat <<EOF
Usage: $0 [--32bit] [--out-dir DIR]

Builds libcmp40_rm_pipeline_shim.so (x86_64) in DIR (default: $SCRIPT_DIR/build).
Pass --32bit to also build libcmp40_rm_pipeline_shim32.so (i386, requires multilib).
EOF
}

while (($#)); do
    case "$1" in
        --32bit) BUILD_32=1; shift ;;
        --out-dir) (($# >= 2)) || { usage >&2; exit 2; }; OUT_DIR="$2"; shift 2 ;;
        --out-dir=*) OUT_DIR="${1#--out-dir=}"; shift ;;
        -h|--help) usage; exit 0 ;;
        *) usage >&2; exit 2 ;;
    esac
done

mkdir -p "$OUT_DIR"
SRC="$SCRIPT_DIR/cmp40_rm_pipeline_shim.c"
OUT64="$OUT_DIR/libcmp40_rm_pipeline_shim.so"

"$CC" -shared -fPIC -O2 -Wall -Wextra -Werror "$SRC" -ldl -o "$OUT64"
printf 'Built %s\n' "$OUT64"

if ((BUILD_32)); then
    OUT32="$OUT_DIR/libcmp40_rm_pipeline_shim32.so"
    "$CC" -m32 -shared -fPIC -O2 -Wall -Wextra -Werror "$SRC" -ldl -o "$OUT32"
    printf 'Built %s\n' "$OUT32"
fi
