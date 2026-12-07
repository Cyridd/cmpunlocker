# CMP 40HX RM 0x20810107 pipeline-throttle shim

This userspace `LD_PRELOAD` library removes the classic Vulkan pipeline-bind
delay on Linux without modifying `libnvidia-glcore.so` or relying on
driver-specific byte offsets.

NVIDIA's `libnvidia-glcore.so` queries RM control command `0x20810107` during
initialization and emits the 240-iteration MME delay macro when response byte 1
is nonzero. See the
[RM policy correlation report](../../docs/research/CMP40_NVIDIA_PATCHER_PIPELINE_CORRELATION.md).

On the open kernel modules, `sudo ./install.sh --pipeline-unlock` applies the
same override inside `binapiControl_IMPL` in the kernel driver itself, so no
`LD_PRELOAD` wrapper is needed there. Use this shim with the proprietary Linux
driver, or with open kernel modules installed without `--pipeline-unlock`.

## How it works

The shim intercepts `ioctl` in the target process, forwards every call to the
real C library implementation, and inspects only successful `NV_ESC_RM_CONTROL`
(`'F'`, `0x2a`, 32-byte `NVOS54_PARAMETERS`) requests for command `0x20810107`
with a two-byte payload and `status == 0` on an NVIDIA character device
(major `195`). When a CMP 40HX (`10de:1f0b`) is present in sysfs and RM returns
`01 01`, the shim clears byte 1 to `00` and preserves byte 0 and `errno`.
Non-CMP GPUs returning `00 00`, failed ioctls, and other commands pass through
untouched.

## Build

Requires a C compiler (`gcc` or `clang`). No NVIDIA source tree or kernel
headers are needed.

```bash
./linux/rm_pipeline_shim/build.sh
```

This writes `linux/rm_pipeline_shim/build/libcmp40_rm_pipeline_shim.so`
(x86-64). Pass `--32bit` to also build `libcmp40_rm_pipeline_shim32.so` when a
32-bit multilib toolchain is installed (verified on a multilib Linux host).

Run the offline tests:

```bash
python3 linux/rm_pipeline_shim/test_shim.py
```

## Usage

Preload the shared library for a single process:

```bash
LD_PRELOAD=/path/to/libcmp40_rm_pipeline_shim.so program args...
```

For Steam games (Properties, General, Launch Options):

```text
LD_PRELOAD=/path/to/libcmp40_rm_pipeline_shim.so:$LD_PRELOAD %command%
```

Environment variables:

- `CMP40_RM_SHIM_LOG=1` prints `CMP40_RM_SHIM: command=20810107 response=01 01 -> 01 00` to stderr when the shim clears byte 1.
- `CMP40_RM_SHIM_DISABLE=1` bypasses the override without changing `LD_PRELOAD`, which is convenient for A/B testing.
- `CMP40_RM_SHIM_FORCE=1` skips the `/sys/bus/pci/devices` `10de:1f0b` check (used by offline tests).

## Verification

On `7.3.6-3-cachyos` with NVIDIA open kernel modules `620.70.06` (built without
`--pipeline-unlock`) and `tools/devid/benchmarks/vulkan.cpp` against `10de:1f0b`:

| Case | Stock GPU ms | With RM shim GPU ms | `CMP40_RM_SHIM_DISABLE=1` GPU ms |
| --- | ---: | ---: | ---: |
| `compute_bind_only_same` (1000 binds) | 138.7309 | 0.0000 | 138.3894 |
| `compute_bind_only_alt2` (1000 binds) | 138.7277 | 0.0000 | not run |
| `bind_draw` (200 draws, pixel check) | 28.6074 | 0.5665 | not run |

The `0.0000 ms` reading reflects the 32 ns timestamp floor of bind-only command
buffers. The `bind_draw` run verified the rendered output pixels after each
submission.

Additional hardware confirmations on `620.70.06`:

- The `LD_PRELOAD` shim works on proprietary `620.70.06` with `cmp40_preboot`.
- The `--32bit` build produces `libcmp40_rm_pipeline_shim32.so` cleanly.
- The open-module patch (`sudo ./install.sh --pipeline-unlock`,
  `0005-cmp40hx-pipeline-unlock.patch`) returned `01 00` for RM command
  `0x20810107` without `LD_PRELOAD`.
