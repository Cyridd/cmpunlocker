# CMP40HX Rust EFI port

The port builds a read-only EFI carrier and separate FULL and ZERO images
with opt-in ReBAR relocation. A shared library implements the unlock transaction.
The library compares its results with functions compiled from this repository's
C EFI source. The frozen carrier-r1 FULL/ZERO pair has
[Windows acceptance](tests/evidence/stage4c/README.md), and FULL has
[Limine/Linux acceptance](tests/evidence/stage4d/README.md) with proprietary
NVIDIA 620.70.06, GSP OFF. I also confirmed FULL compute unlock in Windows
with GSP enabled. See the [GSP test results](../../docs/results.md#gsp-enabled-on-linux-and-windows).
The Windows installer embeds the Rust FULL image. The installer
and standalone checker read its logs from the mounted ESP.
ReBAR-r1 now has [FULL/ZERO hardware acceptance](tests/evidence/stage5/README.md),
including `norebar` precedence, OS-visible 8 GiB BAR1 and retained FULL compute.

`core/` is `no_std`, uses no allocator or third-party dependencies, and forbids
unsafe Rust. It provides:

- Explicit little-endian serialization of the 256-byte WPR metadata for the
  8 GiB CMP40HX profile, including the measured 960 KiB heap.
- Radix planning and construction in a caller-owned buffer, with the current
  root + one L1 + L2 + image arrangement.
- The existing bounded UTF-16LE boot-option matching.
- Initial-state and native FULL/ZERO completion checks, including GSP HALT/idle.
- The current reserved-page allocation policy and PTIMER seed arithmetic.
- Backend-driven GFW stop, FWSEC WITH_LOADER, SEC2 port loading and sparse
  Booter completion, with per-attempt failure state and no cleanup/retry tail.
- Bounded file-path comparison to avoid recursively launching the application
  when it has been placed at the Windows loader path.
- Read-only FAT16/FAT32 lookup and size-consistent file chains, LFN checksum and
  sequence validation, bounded regions and cyclic-directory refusal.
- Primary MBR FAT partition and GPT ESP parsing, native 512/4096-byte blocks,
  header/table CRC checks and checked partition bounds.
- The C EFI's 8 GiB BAR1/BAR3 relocation, upstream-bridge window changes,
  memory-map and bridge conflict checks, sizing/readback and rollback.
- A mandatory Fuse stage in FULL for compute, RT cores and PCIe Gen3 support.
  DEVID swap and the ASUS display profile are optional.
  The compute and PCIe tests do not verify display output.

## FULL/ZERO images

Build in this directory using the pinned inputs already used by the C loader:

```bash
cargo build --locked --offline --release --target x86_64-unknown-uefi -p cmp40-efi -p cmp40-efi-boot-fixture --features unlock,adapters
python3 tests/test_assets.py
python3 tests/qemu_smoke.py --unlock --adapters --raw --rebar --fuse
python3 tests/package_unlock.py
```

The `unlock` feature produces `cmp40-unlock-full.efi` and
`cmp40-unlock-zero.efi`. Frozen baselines retain their original filenames.

The additional QEMU cases execute FULL/ZERO discovery/refusal without NVIDIA,
verify actual FAT log bytes after VM termination, and verify that a simulated
failed GPU attempt cannot return to its parent. `cmp40-logcheck.efi` is a
physical filesystem diagnostic using the same log code with no PCI/MMIO access.
It creates a managed log in `EFI/40HX/LOGS/` and reports `LOG_CHECK_READY`
after verification.
The test-only fixture binaries remain for QEMU; do not deploy them to hardware.

`app/prepare_assets.py` verifies complete source sizes/SHA-256 before publishing
generated inputs into Cargo's output directory. The GSP boot source is 128 KiB;
only its first 24 KiB are copied by C and embedded by Rust, with a separate
prefix hash. ZERO changes only the two original selector operands. The current
production Booter signature is reapplied at `0x8700` immediately before port
loading. The installer keeps its reviewed FULL image in `tools/inst40hx/embed/`
under `windows/`. Intermediate firmware and diagnostic images stay in Cargo's
output directory.

The experimental adapter preserves RootBridgeIo standard/compact addressing
and segment-zero CF8 fallback, assigned BAR0 below 4 GiB, high reserved slots
with the existing low fallback, and WBINVD. When `EDKII_IOMMU_PROTOCOL` is
present, it maps the transaction's DMA buffers for the target GPU handle and
unmaps them after completion before OS handoff; when the protocol is absent, it
uses identity DMA as in the C baseline. Before enabling BAR0, it ensures Bus
Master Enable is set on upstream PCI-to-PCI bridges covering the target bus. It
does not disconnect GOP. PCI resources stay assigned unless ReBAR is
explicitly enabled after native completion. Reserved pages are
retained on success and failure; allocation and copying follow the accepted
memory-r1 sequence, constructing the zero image directly in radix leaves.
Page padding is initialized before Rust slices are made.

The physical ZERO log showed WPR2 appearing while FWSEC was still running,
followed by Booter mailbox `0x91`. `Transaction::run` now waits up to 5 seconds
for GSP HALT, checks scratch0e's FRTS error field and rechecks WPR2 before SEC2
health/preparation. The new `FwsecCompletion` phase and `FWSEC_COMPLETION` log
record expose this boundary. This adds a read-only completion barrier to the
C entry's early WPR2 return; firmware writes, payloads and metadata stay the
same. The low-level C comparisons remain unchanged, while orchestration tests
cover delayed HALT, timeout and invalid FRTS/window results. Two subsequent FULL/ZERO runs succeeded after this fix.
Both needed 99 ms of additional completion waiting. See the
[acceptance record](tests/evidence/stage3e/README.md) for observations and limits.

The Booter completion wait polls SEC2 CPUCTL and ends at HALT. The managed log
records the poll count, first HALT time and total wait in `BOOTER_WAIT`.

FULL and ZERO require a writable image volume by default. For
[Windows hibernation](../README.md#hibernation-and-efi-logs), `--no-log`
or `NOLOG.CFG` selects [console-only mode](LOGGING_POLICY.md#console-only-mode)
and leaves existing files untouched, even on failure.

With disk logging enabled, optimization-r1 stores managed
8.3 logs at `EFI/40HX/LOGS/L0000001.LOG` and subsequent generations, retaining
up to 32 summaries and four diagnostics within an 8 MiB file-byte budget.
Legacy root `RF`/`RZ` logs and unrelated files are preserved. Each
checkpoint checks write position, flushes/closes/reopens the file, verifies all
bytes with a streaming checksum and checks EOF. The log volume/partition is
printed to the console. Verification happens before firmware transaction entry
and after return, never inside the transaction.
The file records input hashes, target/access route, buffer addresses, all
metadata bytes and register observations. Successful runs use compact logs
with phase trace counters by default. The accepted logging-r1 FULL/ReBAR runs
produced a 3662-byte summary (3.6 KiB) and a 15422-byte diagnostic log (15.1 KiB).
I reported successful testing with no observed issues; the supplied pair
confirms native FULL completion, active 8 GiB ReBAR and zero trace drops in
both modes. See the [logging acceptance](LOGGING_POLICY.md#logging-r1-acceptance)
for the verified counters and scope. `--trace`, handled errors
before handoff, ReBAR refusal/rollback and capture overflow select full
compressed traces. Completed phase buffers remain available until the overall
result is known, so a late error retains earlier observations.
The core transaction records into preallocated RAM; no console/filesystem
call occurs during it. IMEM/DMEM data ports are omitted and counted. Other
operations retain their order and single-event counts. Serialization compresses
identical adjacent MMIO read/stall pairs using version 2 `REPEAT_PAIR` records.
`A` records the FWSEC address as high/low DWORDs; `dropped` reports capture loss.
Traces are appended after the final result and the log closes before handoff.
A hard firmware stall can leave only the last verified checkpoint.
The [logging policy and test procedure](LOGGING_POLICY.md) describe the format,
bounded host decoder, managed ownership/completion records and separate
`--optimize` USB package with a frozen logging-r1 FULL control. Buffered 4 KiB
writes preserve checkpoint verification, and a failed batch is never replayed.
Fuse and ReBAR trace capacities follow conservative topology bounds; compute unlock keeps
its previous capture limit. Radix tables are built on already initialized DMA
leaves, avoiding a duplicate 28 MiB zero pass. Raw loading batches aligned
reads and adjacent FAT clusters without bypassing chain checks.
Both FULL and ZERO completed the
[optimization-r1 hardware trials](LOGGING_POLICY.md#optimization-r1-hardware-acceptance)
with stock BARs under `norebar` and active 8 GiB BAR1 with ReBAR enabled.
Physical speedup for this variant remains unmeasured. `StartImage` errors
after GPU mutation now enter the parked failure path.

Only native completion permits Windows StartImage or parent return. After a
failed attempt that could have modified the GPU, the application parks at
`FAILURE_PARKED` with interrupts disabled and requires physical power-off.
Returning an error alone allows a parent/firmware boot fallback; it is used only
before GPU mutation. Failures perform no GPU cleanup or retry. Booter failures
print `BOOTER_FAILURE` with the exact gate/register/observed/expected value,
using existing reads. Incompatible handoff options are refused. Use the
[physical test guide](tests/UNLOCK_HARDWARE.md) for changed GPU variants.

## Fuse stage

`cmp40-unlock-full.efi` always runs [Fuse](core/src/fuse.rs) after native
Booter completion. The ZERO control skips this stage. Older `GEN3.CFG` files
and the load options `nogen3`, `--no-gen3` and `--experimental-gen3` have no
effect. ReBAR, DEVID swap and experimental display output remain independent
options.

FULL still checks the native FECS selectors. The later `FUSE_SHADOWS` line
reports the seven SM speed-select shadows (`ss_or=0`) and RT enable bit
(`ttu=1`). Use `40HXCheck.exe` to measure compute throughput in Windows.

The initial PCI scan accepts only `10de:1f0b`. After an optional ID change,
[PCIe discovery](core/src/pcie.rs) checks the selected device against the
exact ID expected for this boot before identifying its upstream port. The
`gpu_tls` and `port_tls` fields in `CMPUNLOCKER-FUSE: RESULT` report target
speed setup. Windows measures the negotiated speed separately.

By default, the EFI derives the minimal 4-gate payload in place from `v67_payload.bin` (`0x0210e0`, `0x0210dc`, `0x088ab4`, `0x08e1b0`) and checks its SHA-256 digest (`a5d1baafc80287aa6ec13ea3fe8cf8a76b1b5b7d0fc504909cf7791426c70878`) before DMA staging. After native compute completion, `cmp40_efi_core::fuse::run` snapshots the 960 fuse shadow registers (`0x021100..0x021ffc`), resenses Row 0/1 with `DEBUGCTRL` bit 5 set (`0x20`) to clear `DISABLE_SW_OVERRIDE`, enables `EN_SW_OVERRIDE`, restores non-masked shadows (skipping `0xbadf*` and `0xffffffff` so SEC2 and GSP return to production mode), clears `0x021250`, `0x02157c`, and `0x021580`, enables `OPT_SM_TTU_EN` (`0x021168`), clears all seven `OPT_SM_SPEED_SELECT_*` shadows (`0x0217d4..0x0217ec`), clears only non-defective/non-CP TPC disables across `GPC0..2` (`0x021760..0x021768`, unlocking 36 SMs / 2304 CUDA cores on healthy dies while keeping defective TPCs disabled), optionally swaps `OPT_PCIE_DEVIDA/B` (with `OPT_DEVID_SW_OVERRIDE_DIS = 0`: 36 SM -> `0x1f07`/`0x1f47` RTX 2070, 34 SM -> `0x1f06`/`0x1f46` RTX 2060 SUPER), applies the Gen3 XVE/XP_PL/XP3G policy, seeds `LnkCtl2.TLS = 3`, and closes all four PLM gates. `FUSE_WDATA` (`0x02100c`) is never written and must remain zero throughout; `CMD_WRITE` is never issued. If Booter or Fuse fails after opening gates, the EFI attempts best-effort gate closure before entering the parked failure path.

The [experimental ASUS display profile](../../docs/research/CMP40_DISPLAY_OUTPUT_PROBE.md)
requires FULL and one CMP target with subsystem `0x88041043`.
The EFI reads `\EFI\40HX\DISPLAY.CFG` from its own volume. With the stock ID,
use `CMP40HX_DISPLAY_V1=1\n` or the load option `--experimental-display`.
With DEVID swap enabled, only `CMP40HX_DISPLAY_V2=1F06\n` (34 SM) or
`CMP40HX_DISPLAY_V2=1F07\n` (36 SM) can request PDISP. The resulting ID and
SM count must match before display initialization. The option `--no-display`
overrides both sources.
Without an explicit request the EFI uses the standard four-gate image. The
installer also needs the matching [software VBIOS override](../README.md#experimental-asus-display-output).

Optional volatile PCI Device ID swap is disabled by default. Writing `CMP40HX_DEVID_SWAP_V1=1\n` to `\EFI\40HX\DEVID.CFG` on the EFI image's own volume (via `40HXInstaller.exe -devid-swap` or the GUI checkbox), or passing `--devid-swap` in load options, enables it in FULL. `CMP40HX_DEVID_SWAP_V1=0\n` or `--no-devid-swap` disables it.

On Windows, `40HXInstaller.exe` and `40HXCheck.exe` no longer embed or load `WinRing0x64.sys` or `ThrottleStop.sys`:

- Default installation deploys `40HXUNLK.EFI` and removes legacy Gen2 and Gen3 tasks, project-specific driver services and the `RMPcieLinkSpeed=0x5` DWORD. The [ASUS RTX 2070 VBIOS](../README.md#windows-pcie-gen3-settings) defines how PCIe speed changes with GPU power state, independently of ASPM.
- `40HXInstaller.exe -devid-swap` / `-nodevid-swap` toggles `\EFI\40HX\DEVID.CFG`. `40hxcore` matches both stock `VEN_10DE&DEV_1F0B` and DEVID-swapped `1F06`/`1F07` instances only when `HardwareID` contains `CC_0302` (displayless 3D controller), so retail VGA GeForce cards (`CC_0300`) are never matched.
- `40HXInstaller.exe -gen3` queries the CMP 40HX through `nvlddmkm` RM escapes (`\\.\NvAdminDevice` with `D3DKMTEscape` fallback) and requests `NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED` (`0x20801805`) for Gen2 then Gen3 with retries for transient RM initialization statuses.
- `40HXInstaller.exe -gen3-status` prints current and maximum PCIe link speed, width, and BAR1 size reported by RM without changing link state.
- `40HXInstaller.exe -gen3-disable` removes the installer-managed `RMPcieLinkSpeed = 0x5` value and the Gen3 logon task. It leaves Fuse and other speed values unchanged.
- `40HXCheck.exe` reads PCIe link state and BAR1 (ReBAR) size via `nvlddmkm` RM escapes (`NV2080_CTRL_CMD_BUS_GET_INFO_V2` and `NV2080_CTRL_CMD_BUS_GET_PCI_BAR_INFO`) and verifies compute unlock via lightweight `nvcuda.dll` PTX microbenchmarks (INT8 `dp4a` and Tensor Core FP16 WMMA, thresholds `>= 5.0 TOPS` and `>= 10.0 TFLOPS`).

Earlier Windows testing on NVIDIA `621.01` trained the CMP 40HX to PCIe Gen3 x16 (`8.0 GT/s`), reached `12.80 GB/s` send / `12.59 GB/s` receive / `28.85 TIOPs/s` INT8 `dp4a` in OpenCL-Benchmark (with an undervolt of 800 mV at 1755 MHz), and ran 30 minutes of Cyberpunk 2077 with zero PCIe errors reported in HWiNFO64. Core unit tests (`core/tests/fuse.rs`), `40hxcore` wire/PTX tests (`rm_wire_test.go`, `cuda_ptx_test.go`), and QEMU tests for legacy options and display profiles (`qemu_smoke.py --fuse`) cover the offline logic. The driverless `40HXCheck.exe` and updated `40HXInstaller.exe` GUI still require live testing on Windows.

## Build the installer EFI

The installer embeds only FULL, with opt-in ReBAR and managed ESP logs.
Build it on x86-64 Linux with Python 3 and Rust 1.100.1.

```bash
rustup toolchain install 1.100.1 --profile minimal --target x86_64-unknown-uefi
cargo +1.100.1 fetch --locked --target x86_64-unknown-uefi
RUSTUP_TOOLCHAIN=1.100.1 bash build_installer_efi.sh
python3 tests/compare_installer_efi.py \
  target/x86_64-unknown-uefi/release/cmp40-unlock-full.efi \
  ../tools/inst40hx/embed/40HXUNLK.EFI
```

Run these commands from `windows/efi-rust/`. The build remaps compiler paths
and omits variable linker metadata so CI can compare every byte. QEMU boots
the same FULL build. The Go test `TestEmbeddedRustEfiIsFull` checks the
SHA-256 of the installer copy.

## Local checks

Run these commands in `windows/efi-rust/` with Rust, Python 3 and a native host
C compiler. The C comparison currently runs on x86-64 Linux; it uses `gcc` by
default (`CC` overrides it, and `PYTHON` selects the Python executable).
On a fresh checkout, fetch the workspace dependencies with the command below
before running checks with `--offline`.

```bash
cargo fmt --all -- --check
cargo test --locked --offline -p cmp40-efi-core
cargo clippy --locked --offline -p cmp40-efi-core --all-targets -- -D warnings
cargo check --locked --offline -p cmp40-efi-core --lib --target x86_64-pc-windows-gnu
python3 -m unittest discover -s tests -p 'test_trace_log.py' -v
```

The Windows command checks the library; it does not run Windows test binaries
or require a Windows linker. The CI job uses Rust 1.100.1. This dependency-free
core declares Rust 1.85 as its minimum supported compiler.

## Build and boot-check the read-only EFI

The EFI application requires Rust 1.91 or newer, the `x86_64-unknown-uefi`
target and the locked uefi-rs 0.41 dependencies. Fetch once before offline builds:

```bash
rustup target add x86_64-unknown-uefi
cargo fetch --locked --target x86_64-unknown-uefi
cargo build --locked --offline --release --target x86_64-unknown-uefi -p cmp40-efi
cargo clippy --locked --offline --target x86_64-unknown-uefi -p cmp40-efi -- -D warnings
```

The result is `target/x86_64-unknown-uefi/release/cmp40-readonly.efi`. For a
separate FAT32 test USB, use that image as `EFI/BOOT/BOOTX64.EFI`; back up any
existing file first. Keep the shipped unlock EFI and system ESP intact.
The unsigned diagnostic image needs Secure Boot disabled or a signature trusted
by the firmware. It prints to the EFI console; physical-boot file logging is
not implemented in this stage.

PCI inventory uses a small read-only standard PciIo ABI adapter, with layout
assertions and no callable write/DMA methods. It does not access GPU BARs,
disconnect controllers, modify PCI configuration or NVRAM, or launch firmware.
It also exercises the shared RootBridgeIo Standard/Compact and CF8 finder and
reports `TARGET_ROUTE`. The read-only build exposes no callable RootBridge write
function or MMIO transaction. CF8 address selection is followed by config reads.

By default it prepares Windows from its own volume, or a single other volume
containing `\\EFI\\Microsoft\\Boot\\bootmgfw.efi`, then calls StartImage.
On supported FAT16/FAT32 volumes it reads through aligned BlockIo buffers and
passes the file to LoadImage as SourceBuffer with the exact volume/file device
path. The returned image's device must resolve to that volume. MBR partitions,
GPT ESPs and firmware partition handles are deduplicated by exact device path.
Unsupported raw formats may retain the firmware loading path; corrupt supported
formats and image/security errors do not trigger that fallback. GPU logging
still uses SimpleFileSystem outside the transaction.
Multiple candidates on other volumes cause `WINDOWS_AMBIGUOUS` and `NO_MAPPING`;
it does not guess a boot disk. Corrupt/security-rejected images stop the search.
`--return-to-bootloader`, `--return-to-grub` and `--return-to-limine` return
success to the parent instead. Follow the [carrier hardware procedure](tests/CARRIER_HARDWARE.md)
before accepting this changed loading path. A separate read-only archive can be
prepared with `python3 tests/package_carrier.py`; its default input is the
isolated `target/carrier-r1/readonly/` build. It includes only the carrier and
hardware guide, without QEMU fixture images.

For QEMU/OVMF checks, build the two test-only EFI targets as well:

```bash
cargo build --locked --offline --release --target x86_64-unknown-uefi -p cmp40-efi -p cmp40-efi-boot-fixture
python3 tests/qemu_smoke.py
```

The script checks x86-64 PE/COFF headers, EFI subsystem and base relocations,
then boots seven scenarios using read-only temporary FAT volumes and private
OVMF variables. The Windows target is a small test EFI, not a copy of Windows.
Logs and image hashes remain in `target/qemu-smoke/`; CI retains the serial
logs. Never deploy the fixture binaries to a real ESP or USB. The cases cover
own-volume and other-volume chainloading, parent return, missing/corrupt or
ambiguous Windows targets, and recursion avoidance. None uses GPU passthrough.
The [recorded stage-2 evidence](tests/evidence/stage2/README.md) includes the
seven passing logs and image hashes.
The later [hardware report](tests/evidence/stage2/hardware-report.md)
confirms CMP40HX discovery and Windows boot from another disk on the tested machine.

## What the comparison verifies

`core/tests/c_reference.py` extracts selected functions from
`windows/tools/unlock40x/unlock40x_v70.c`, compiles them in a temporary host
program, and supplies artificial input. It reads no other project's source.
The tests compare every metadata byte, every meaningful radix byte, boot-option
decisions, and EFI status categories under changed register snapshots.

The radix reference substitutes host allocation for EFI allocation and removes
its single `WBINVD` instruction. Table pointers are normalized to the supplied
DMA base. The Rust builder additionally clears last-leaf padding; the C source
does not define that padding's contents, so padding is tested separately.
The in-place zero-image builder is compared against the actual C builder fed
a zero-filled source, including the real image size and leaf-table boundaries.
The host reference uses `-fno-builtin` like the EFI build so Clang cannot replace
CHAR16 length loops with the host's incompatible 32-bit `wcslen` ABI.
These checks establish data and decision parity over the tested inputs.
PCI/DMA reachability, firmware execution and Windows driver compatibility
require separate validation.

`c_execution_reference.py` additionally compiles actual FWSEC/Booter/native
finish routines and the pre-FWSEC entry segment against synthetic host buffers.
It retains reads embedded in Print arguments, records WBINVD, and compares
every write, delay and read result. Only consecutive read groups are sorted,
because C diagnostic argument evaluation order differs across compilers.
`c_preparation_reference.py` exercises the actual allocation policy and PTIMER
seed, including high-slot exhaustion, occupied ranges and calendar fallbacks.
The [stage-3 record](tests/evidence/stage3/README.md) documents the tested cases.

An EFI adapter must use `Transaction::run`'s deferred FWSEC and Booter callbacks
to preserve allocation, recopy, signature-patch and cache-barrier timing.
`run_prepared` only supplies synthetic/prepared-buffer orchestration for host
checks. Input hashes, target identity, physical buffer ownership, Windows
preparation and terminal handoff remain the EFI caller's responsibility.

## Next stages

The [port record](../../docs/research/RUST_EFI_PORT.md) describes the fixed
runtime contract and remaining work. The accepted memory-r1 variant constructs the
zero-filled image directly in the radix buffer, removing 27.98 MiB of duplicate
reserved memory. Cold FULL/ZERO success and FULL compute unlock are confirmed
in the [acceptance record](tests/evidence/stage3f/README.md), which includes
the verified FULL log. ZERO success is reported without a raw log.
The provided pair is frozen under `target/baseline-memory-e1422c1/`; the earlier
pair remains under `target/baseline-9f0882b/`. Future variants should follow the
[physical procedure](tests/UNLOCK_HARDWARE.md). Carrier-r1 implements raw loading,
boot-option parsing and shared discovery; see [stage 4a](tests/evidence/stage4a/README.md).
Read-only Windows/NVIDIA preload, return to Limine and subsequent Linux boot
are confirmed. The separately packaged carrier-r1 ZERO/FULL pair now
has [Windows acceptance](tests/evidence/stage4c/README.md), including verified
raw logs and confirmation of FULL compute unlock. The original pair is frozen
under `target/baseline-carrier-gpu-fe02bf7/`. FULL parent/Linux compute handoff
also has [acceptance](tests/evidence/stage4d/README.md) with proprietary driver
620.70.06, GSP OFF and no independent Linux unlocker. ReBAR-r1 FULL/ZERO with and without `norebar`
is accepted on the tested configuration in [stage 5](tests/evidence/stage5/README.md).
