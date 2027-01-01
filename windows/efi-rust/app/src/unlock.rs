// SPDX-License-Identifier: MIT
//! Experimental FULL/ZERO integration of the existing compute unlock transaction.
use crate::{
    assets,
    dma::{Dma, IommuSession},
    fuse, handoff,
    hardware::{Mmio, Pci},
    output::{Output, Trace},
    policy, rebar, terminal,
};
use alloc::string::String;
use alloc::vec::Vec;
use cmp40_efi_core::{
    allocation::HighSlots,
    fuse::Profile,
    metadata::{self, DmaAddresses, SignatureKind, WprMetadata},
    options::UnlockOptions,
    pci::Config,
    radix::RadixPlan,
    state::{Control, Snapshot},
    timer::{self, Rtc},
    transaction::{self, reg, Io, Transaction},
};
use core::fmt::Write as _;
use uefi::{boot, Handle, Status};

struct RunOptions {
    boot: UnlockOptions,
    rebar: bool,
    fuse: Option<Profile>,
    devid_swap: bool,
    /// True when `\EFI\40HX\AUDIO.CFG` opts in to the merged HDA audio step.
    audio: bool,
}

/// Audio observations for the optional HDAEXP.TXT report.
struct AudioState {
    targets: usize,
    phase1: &'static str,
    pcfg1_id: u32,
    result: &'static str,
    text: String,
}

#[derive(Clone, Copy)]
struct ComputeImage {
    control: Control,
    fuse_banner: &'static str,
    payload: &'static [u8; metadata::PAYLOAD_BYTES],
}

const FULL: ComputeImage = ComputeImage {
    control: Control::Full,
    fuse_banner: "CMPUNLOCKER-FUSE: FULL=true GPU_WRITES=0",
    payload: assets::FULL,
};
const ZERO: ComputeImage = ComputeImage {
    control: Control::Zero,
    fuse_banner: "CMPUNLOCKER-FUSE: FULL=false GPU_WRITES=0",
    payload: assets::ZERO,
};

struct Backend {
    mmio: Mmio,
    trace: Trace,
    booter_failure: Option<transaction::BooterFailure>,
    booter_wait: Option<transaction::BooterWaitResult>,
    fwsec_result: Option<transaction::FwsecResult>,
}
impl Io for Backend {
    fn read32(&mut self, offset: u32) -> u32 {
        let value = self.mmio.read32(offset);
        self.trace.record(b'R', offset, value);
        value
    }
    fn write32(&mut self, offset: u32, value: u32) {
        self.mmio.write32(offset, value);
        self.trace.record(b'W', offset, value);
    }
    fn stall(&mut self, microseconds: u32) {
        boot::stall(core::time::Duration::from_micros(u64::from(microseconds)));
        self.trace.record(b'S', 0, microseconds);
    }
    fn flush(&mut self) {
        Mmio::flush();
        self.trace.record(b'C', 0, 0);
    }
    fn booter_failure(&mut self, failure: transaction::BooterFailure) {
        self.booter_failure = Some(failure);
    }
    fn booter_wait(&mut self, result: transaction::BooterWaitResult) {
        self.booter_wait = Some(result);
    }
    fn fwsec_result(&mut self, result: transaction::FwsecResult) {
        self.fwsec_result = Some(result);
    }
}

pub fn full_entry() -> Status {
    entry_variant(FULL)
}

pub fn zero_entry() -> Status {
    entry_variant(ZERO)
}

fn entry_variant(image: ComputeImage) -> Status {
    if let Err(error) = uefi::helpers::init() {
        return error.status();
    }
    if crate::image::protocol::<uefi::proto::loaded_image::LoadedImage>(boot::image_handle())
        .is_ok_and(|loaded| {
            let bytes = loaded.load_options_as_bytes().unwrap_or(&[]);
            cmp40_efi_core::options::has_load_option(bytes, "--quiet")
                || cmp40_efi_core::options::has_load_option(bytes, "--no-console")
        })
    {
        crate::console::disable();
    }
    let control = image.control;
    let name = match control {
        Control::Full => "full",
        Control::Zero => "zero",
    };
    crate::cprintln!(
        "CMPUNLOCKER: BEGIN control={} version={}",
        name,
        env!("CARGO_PKG_VERSION")
    );
    if let Err(error) = boot::set_watchdog_timer(0, 0x10000, None) {
        return error.status();
    }
    let options = match policy::options() {
        Ok(options) => options,
        Err(status) => {
            crate::cprintln!("CMPUNLOCKER: OPTIONS_REFUSED {:?} GPU_WRITES=0", status);
            return status;
        }
    };
    let no_log = policy::no_log_requested(options);
    if no_log {
        crate::cprintln!("CMPUNLOCKER: LOG_MODE console-only GPU_WRITES=0");
    } else {
        crate::cprintln!("CMPUNLOCKER: LOG_MODE trace={} GPU_WRITES=0", options.trace);
    }
    // Cache the policies on this image's volume before any GPU mutation.
    let rebar_requested = policy::rebar_requested();
    let full = control == Control::Full;
    // A distinct literal per image lets the installer recognize FULL even
    // when both binaries retain the same shared Fuse logging code.
    crate::cprintln!("{}", image.fuse_banner);
    let devid_swap = full && policy::devid_swap_requested();
    let audio_unlock = full && policy::audio_requested();
    let display = if full {
        policy::display_requested(devid_swap)
    } else {
        Profile::Standard
    };
    let mut options = RunOptions {
        boot: options,
        rebar: rebar_requested,
        fuse: full.then_some(Profile::Standard),
        devid_swap,
        audio: audio_unlock,
    };
    // Resolve all targets without any writes. No-device QEMU exits here.
    let mut gpus = match Pci::discover_all() {
        Ok(gpus) => gpus,
        Err(status) => {
            crate::cprintln!("CMPUNLOCKER: GPU_NOT_FOUND {:?} GPU_WRITES=0", status);
            return status;
        }
    };
    if display != Profile::Standard {
        let subsystem = gpus
            .first_mut()
            .map_or(u32::MAX, |gpu| gpu.read32(gpu.bdf, 0x2c));
        options.fuse = Some(display.on_board(gpus.len(), subsystem));
        crate::cprintln!(
            "CMPUNLOCKER-DISPLAY: targets={} subsystem={:08x} devid_swap={} profile={:?}",
            gpus.len(),
            subsystem,
            devid_swap,
            options.fuse
        );
    }
    if gpus.len() > 1 {
        crate::cprintln!("CMPUNLOCKER: TARGET_COUNT {}", gpus.len());
    }
    for pci in &gpus {
        crate::cprintln!(
            "CMPUNLOCKER: TARGET {:04x}:{:02x}:{:02x}.{} {:?}",
            pci.segment,
            pci.bdf.bus,
            pci.bdf.device,
            pci.bdf.function,
            pci.encoding
        );
    }
    let mut output = match Output::for_unlock(name, no_log) {
        Ok(output) => output,
        Err(status) => {
            crate::cprintln!(
                "CMPUNLOCKER: LOG_FAILED {:?} while opening log; GPU_WRITES=0",
                status
            );
            return status;
        }
    };
    output.request_trace(options.boot.trace);
    let mut windows = None;
    let mut gpu_attempted = false;
    let result = run(
        &mut gpus,
        &mut output,
        &mut windows,
        &mut gpu_attempted,
        options,
        image,
    );
    let mut status = result.err().map_or(Status::SUCCESS, failure_status);
    let mut log_result = output.finish_traces(status.is_error());
    if !status.is_error() {
        log_result = log_result.and_then(|()| {
            let batches = output.physical_writes();
            output.write(format_args!(
                "LOG_IO batches_before_seal={} buffer_bytes=4096\n",
                batches
            ))
        });
        if let Err(error) = log_result {
            status = failure_status(error);
        }
    }
    if status.is_error() {
        let abort_result = output.checkpoint(format_args!(
            "CMPUNLOCKER: ABORT {:?}; no retry; power off before another attempt\n",
            status
        ));
        log_result = log_result.and(abort_result);
    }
    let seal_result = output.seal();
    if let Err(error) = log_result.and(seal_result) {
        crate::cprintln!("CMPUNLOCKER: LOG_FAILED {:?}; handoff refused", error);
        if !status.is_error() {
            status = failure_status(error);
        }
    }
    if status.is_error() {
        if let Some(image) = windows {
            handoff::release(image);
        }
        return terminal::failure(status, gpu_attempted);
    }
    if full {
        crate::cprintln!("CMPUNLOCKER-FUSE: READY (compute, RT cores, PCIe Gen3 capability)");
    }
    if let Some(image) = windows {
        // Logs and scoped hardware protocols are closed before entering Windows.
        drop(gpus);
        handoff::start_prepared(image, gpu_attempted)
    } else {
        Status::SUCCESS
    }
}

fn run(
    gpus: &mut [Pci],
    output: &mut Output,
    windows: &mut Option<Handle>,
    gpu_attempted: &mut bool,
    options: RunOptions,
    image: ComputeImage,
) -> Result<(), Status> {
    let control = image.control;
    output.checkpoint(format_args!("CMPUNLOCKER: BEGIN {:?}; FLR=off\n", control))?;
    output.write(format_args!(
        "LOG_FORMAT version=2 image_version={} trace_requested={}\n",
        env!("CARGO_PKG_VERSION"),
        options.boot.trace
    ))?;
    output.write(format_args!(
        "CMPUNLOCKER-REBAR: POLICY requested={}\n",
        options.rebar
    ))?;
    output.write(format_args!(
        "CMPUNLOCKER-FUSE: FULL={}\n",
        options.fuse.is_some()
    ))?;
    output.write(format_args!(
        "CMPUNLOCKER-DISPLAY: profile={:?}\n",
        options.fuse
    ))?;
    if gpus.len() > 1 {
        output.write(format_args!("TARGET_COUNT {}\n", gpus.len()))?;
    }
    for pci in gpus.iter() {
        output.write(format_args!(
            "TARGET {:04x}:{:02x}:{:02x}.{} route={:?}\n",
            pci.segment, pci.bdf.bus, pci.bdf.device, pci.bdf.function, pci.encoding
        ))?;
    }
    output.write(format_args!("PINNED_ASSETS\n"))?;
    for line in assets::MANIFEST.lines() {
        output.write(format_args!("{}\n", line))?;
    }
    // Prepare the OS handoff before any PCI/MMIO mutation.
    let source = if !options.boot.return_to_bootloader {
        let prepared = handoff::windows_prepared()?;
        *windows = Some(prepared.image);
        Some(prepared.source)
    } else {
        None
    };
    output.checkpoint(format_args!(
        "CMPUNLOCKER: HANDOFF_PREPARED parent={} source={:?}\n",
        options.boot.return_to_bootloader, source
    ))?;
    // Open optional UEFI IOMMU sessions before any PCI/MMIO mutation so an
    // active IOMMU without a resolvable PCI handle fails cleanly (GPU_WRITES=0).
    let mut iommu_sessions = Vec::new();
    iommu_sessions
        .try_reserve_exact(gpus.len())
        .map_err(|_| Status::OUT_OF_RESOURCES)?;
    for pci in gpus.iter() {
        let session = match IommuSession::open(pci.segment, pci.bdf) {
            Ok(session) => session,
            Err(status) => {
                output.checkpoint(format_args!(
                    "CMPUNLOCKER: IOMMU_ERROR {:04x}:{:02x}:{:02x}.{} status={:?}; disable Intel VT-d / Pre-Boot DMA Protection in BIOS\n",
                    pci.segment, pci.bdf.bus, pci.bdf.device, pci.bdf.function, status
                ))?;
                return Err(status);
            }
        };
        output.write(format_args!(
            "IOMMU {:04x}:{:02x}:{:02x}.{} active={}\n",
            pci.segment,
            pci.bdf.bus,
            pci.bdf.device,
            pci.bdf.function,
            session.is_active()
        ))?;
        iommu_sessions.push(session);
    }
    // Conservatively own the failure tail before a config operation that may
    // modify a GPU even if its command readback later fails.
    *gpu_attempted = true;
    let total = gpus.len();
    let mut slots = HighSlots::new();
    let mut audio = options.audio.then(|| {
        let mut text = crate::hda::merged_header();
        let _ = writeln!(text, "NVIDIA_DISPLAY_TARGETS={total}");
        AudioState {
            targets: total,
            phase1: "NOT_RUN",
            pcfg1_id: 0,
            result: "NOT_RUN",
            text,
        }
    });
    for (index, (pci, iommu)) in gpus.iter_mut().zip(iommu_sessions).enumerate() {
        if total > 1 {
            output.checkpoint(format_args!(
                "CMPUNLOCKER: GPU {}/{} {:04x}:{:02x}:{:02x}.{}\n",
                index + 1,
                total,
                pci.segment,
                pci.bdf.bus,
                pci.bdf.device,
                pci.bdf.function
            ))?;
        }
        unlock_one(pci, iommu, &mut slots, output, &options, image, &mut audio)?;
    }
    if let Some(mut state) = audio {
        let _ = writeln!(
            state.text,
            "\nEXPOSE_SUMMARY targets={} unlock_state=ok result={}",
            state.targets, state.result
        );
        crate::cprintln!("CMPUNLOCKER-AUDIO: RESULT {}", state.result);
        output.write(format_args!("CMPUNLOCKER-AUDIO: RESULT {}\n", state.result))?;
        crate::hda::commit_log(output, &state.text);
    }
    output.checkpoint(format_args!("CMPUNLOCKER: HANDOFF_READY {:?}\n", control))
}

fn unlock_one(
    pci: &mut Pci,
    mut iommu: IommuSession,
    slots: &mut HighSlots,
    output: &mut Output,
    options: &RunOptions,
    image: ComputeImage,
    audio: &mut Option<AudioState>,
) -> Result<(), Status> {
    let control = image.control;
    let trace = Trace::new()?;
    let bme = pci.enable_upstream_bus_master();
    if bme.bridges_enabled != 0 || bme.bridges_failed != 0 {
        output.checkpoint(format_args!(
            "UPSTREAM_BME found={} enabled={} failed={}\n",
            bme.bridges_found, bme.bridges_enabled, bme.bridges_failed
        ))?;
    }
    let base = pci.enable_bar()?;
    // SAFETY: enable_bar rechecks CMP40 identity, rejects unsupported BARs,
    // and verifies memory/bus-master enable on the existing assigned window.
    let mmio = unsafe { Mmio::new(base) }?;
    let mut io = Backend {
        mmio,
        trace,
        booter_failure: None,
        booter_wait: None,
        fwsec_result: None,
    };
    let fuse_gates = options
        .fuse
        .map(|profile| fuse::capture_gates(&mut io.mmio, profile));
    // Audio phase 1: 30HX-style gates + the single volatile write, before any
    // unlock transaction.
    if let Some(state) = audio.as_mut() {
        if state.targets == 1 {
            let (tag, id) = crate::hda::expose_phase1(pci, &mut state.text);
            state.phase1 = tag;
            state.pcfg1_id = id;
        } else {
            let _ = writeln!(
                state.text,
                "ACTION: SKIPPED_TARGETS need exactly one NVIDIA display target; no write performed."
            );
            state.phase1 = "SKIPPED_TARGETS";
        }
    }
    let mut txn = Transaction::new();
    // Retain even a preparation/checkpoint failure's captured observations.
    let native_result = (|| {
        let result = prepare_and_execute(
            &mut io,
            &mut txn,
            &mut iommu,
            slots,
            output,
            image,
            options.fuse,
        );
        if result.is_err() && txn.failed_at() == Some(transaction::Phase::Fwsec) {
            let dmactl = io.mmio.read32(reg::GSP + reg::DMA);
            let dmatrfbase = io.mmio.read32(reg::GSP + 0x110);
            let dmatrfcmd = io.mmio.read32(reg::GSP + 0x118);
            output.checkpoint(format_args!(
                "FWSEC_TIMEOUT_DMA DMACTL={:08x} DMATRFBASE={:08x} DMATRFCMD={:08x}\n",
                dmactl, dmatrfbase, dmatrfcmd
            ))?;
        }
        if let Some(fwsec) = io.fwsec_result {
            output.checkpoint(format_args!(
                "FWSEC_COMPLETION CPUCTL={:08x} waited_us={} registers={:08x?}\n",
                fwsec.cpuctl, fwsec.waited_us, fwsec.registers
            ))?;
        }
        if let Some(wait) = io.booter_wait {
            output.checkpoint(format_args!(
                "BOOTER_WAIT mode=PollHalt CPUCTL={:08x} waited_us={} polls={} first_halt_us={:?} saw_running={}\n",
                wait.cpuctl, wait.waited_us, wait.polls, wait.first_halt_us, wait.saw_running
            ))?;
        }
        if let Some(failure) = io.booter_failure {
            // This detail remains visible even if dumping or sealing the log fails.
            output.checkpoint(format_args!(
                "BOOTER_FAILURE check={:?} reg={:08x} observed={:08x} expected={:08x}\n",
                failure.check, failure.register, failure.observed, failure.expected
            ))?;
        }
        output.checkpoint(format_args!(
            "CMPUNLOCKER: TRANSACTION {:?} failed_at={:?} result={:?}\n",
            txn.phase(),
            txn.failed_at(),
            result
        ))?;
        result?;
        output.write(format_args!(
        "NATIVE_STATE SS0={:08x?} SS1={:08x?} WPR2_HI={:08x?} WPR2_LO={:08x?} PLM={:08x?} SEC2_CPU={:08x?} MBOX0={:08x?} GSP_CPU={:08x?}\n",
        io.trace.last_read(reg::SS0), io.trace.last_read(reg::SS1),
        io.trace.last_read(reg::WPR_HI), io.trace.last_read(reg::WPR_LO),
        io.trace.last_read(reg::FEAT_PLM), io.trace.last_read(reg::SEC2 + reg::CPU),
        io.trace.last_read(reg::SEC2 + reg::MBOX0), io.trace.last_read(reg::GSP + reg::CPU),
    ))
    })();
    // Logging and allocation can also fail between native completion and gate closure.
    let finish = (|| {
        output.retain_trace("UNLOCK", io.trace)?;
        native_result?;
        if iommu.is_active() {
            let unmapped = iommu.unmap_all();
            output.write(format_args!("IOMMU_UNMAPPED count={}\n", unmapped))?;
        }
        output.checkpoint(format_args!("CMPUNLOCKER: NATIVE_READY {:?}\n", control))?;
        if let Some(ref gates) = fuse_gates {
            fuse::execute(pci, &mut io.mmio, gates, options.devid_swap, output)
        } else {
            output.write(format_args!("CMPUNLOCKER-FUSE: SKIPPED ZERO control\n"))
        }
    })();
    if let Err(status) = finish {
        if let Some(ref gates) = fuse_gates {
            fuse::recover_gates(&mut io.mmio, gates, output);
        }
        return Err(status);
    }
    if options.rebar {
        rebar::execute(pci, &mut io.mmio, output)?;
    } else {
        output.checkpoint(format_args!(
            "CMPUNLOCKER-REBAR: SKIPPED no effective opt-in; stock BARs retained\n"
        ))?;
    }
    // Audio phase 2: after the unlock (transaction + fuse + rebar) is done,
    // re-check function 1 and assign its BAR inside an extended bridge window.
    if let Some(state) = audio.as_mut() {
        if state.targets == 1 {
            if matches!(state.phase1, "WROTE" | "ALREADY_VISIBLE") {
                state.result =
                    crate::hda::phase2_after_unlock(pci, state.pcfg1_id, &mut state.text, output)?;
            } else {
                let _ = writeln!(
                    state.text,
                    "RESULT: {} (phase2 skipped: gates not met)",
                    state.phase1
                );
                state.result = state.phase1;
            }
        } else {
            let _ = writeln!(state.text, "RESULT: SKIPPED_TARGETS");
            state.result = "SKIPPED_TARGETS";
        }
    }
    Ok(())
}

fn prepare_and_execute(
    io: &mut Backend,
    txn: &mut Transaction,
    iommu: &mut IommuSession,
    slots: &mut HighSlots,
    output: &mut Output,
    image: ComputeImage,
    fuse_profile: Option<Profile>,
) -> Result<(), Status> {
    let boot0 = io.read32(0);
    let initial = Snapshot {
        ss0: io.read32(reg::SS0),
        ss1: io.read32(reg::SS1),
        wpr2_lo: io.read32(reg::WPR_LO),
        wpr2_hi: io.read32(reg::WPR_HI),
        ..Snapshot::default()
    };
    output.checkpoint(format_args!(
        "ENTRY BOOT0={:08x} SS={:08x}:{:08x} WPR2={:08x}:{:08x}\n",
        boot0, initial.ss0, initial.ss1, initial.wpr2_hi, initial.wpr2_lo
    ))?;
    if boot0 & 0xff000000 != 0x16000000 {
        return Err(Status::DEVICE_ERROR);
    }
    initial.check_entry().map_err(|e| status(e.into()))?;
    if io.read32(reg::GFW) & 0xff != 0xff {
        for _ in 0..200 {
            io.stall(50000);
            if io.read32(reg::GFW) & 0xff == 0xff {
                break;
            }
        }
    }
    let gfw = io.read32(reg::GFW);
    if gfw == u32::MAX || gfw & 0xffff0000 == 0xbadf0000 || gfw & 0xff != 0xff {
        return Err(Status::NOT_READY);
    }
    let rtc = uefi::runtime::get_time().ok().map(|t| Rtc {
        year: t.year(),
        month: t.month(),
        day: t.day(),
        hour: t.hour(),
        minute: t.minute(),
        second: t.second(),
    });
    timer::seed(io, rtc);
    let mut payload = Dma::allocate(slots, metadata::PAYLOAD_BYTES)?;
    payload.copy(image.payload);
    if let Some(profile) = fuse_profile {
        let slice: &mut [u8; metadata::PAYLOAD_BYTES] = payload
            .bytes_mut()
            .get_mut(..metadata::PAYLOAD_BYTES)
            .and_then(|s| s.try_into().ok())
            .ok_or(Status::INVALID_PARAMETER)?;
        cmp40_efi_core::fuse::apply_gate_payload(profile, slice)
            .map_err(|_| Status::INVALID_PARAMETER)?;
        output.hex_line(
            format_args!("FUSE_PAYLOAD {}gate=true sha256=", profile.gates().len()),
            &profile.digest(),
        )?;
    }
    payload.map_iommu(iommu, false)?;
    io.flush();
    let mut booter = Dma::allocate(slots, transaction::BOOTER_BYTES)?;
    booter.copy(assets::BOOTER);
    let mut boot = Dma::allocate(slots, metadata::BOOTLOADER_BYTES)?;
    boot.copy(assets::BOOT);
    boot.map_iommu(iommu, false)?;
    let plan = RadixPlan::new(metadata::IMAGE_BYTES).map_err(|_| Status::INVALID_PARAMETER)?;
    let mut radix = Dma::allocate(slots, plan.total_bytes())?;
    let radix_address = radix.map_iommu(iommu, false)?;
    // Dma::allocate initialized every byte before exposing the slice. Only
    // tables need rebuilding; clearing the image leaves again is redundant.
    plan.write_tables(radix.bytes_mut(), radix_address)
        .map_err(|_| Status::INVALID_PARAMETER)?;
    io.flush();
    let mut meta = Dma::allocate(slots, metadata::METADATA_BYTES)?;
    let wire = WprMetadata::small_wpr(
        DmaAddresses {
            radix: radix.dma_address(),
            signature: payload.dma_address(),
            bootloader: boot.dma_address(),
        },
        SignatureKind::Payload,
    )
    .map_err(|_| Status::INVALID_PARAMETER)?;
    meta.copy(wire.as_bytes());
    let meta_dma = meta.map_iommu(iommu, true)?;
    io.flush();
    output.write(format_args!(
        "MEMORY_LAYOUT zero_image=in_radix saved_reserved_bytes={} image_bytes={} table_bytes={} radix_bytes={}\n",
        metadata::IMAGE_BYTES.div_ceil(cmp40_efi_core::PAGE_BYTES) * cmp40_efi_core::PAGE_BYTES,
        metadata::IMAGE_BYTES, plan.table_bytes(), plan.total_bytes()
    ))?;
    output.checkpoint(format_args!(
        "BUFFERS payload={:016x} booter={:016x} boot={:016x} radix={:016x} meta={:016x}\n",
        payload.dma_address(),
        booter.address(),
        boot.dma_address(),
        radix.dma_address(),
        meta_dma
    ))?;
    if iommu.is_active() {
        output.write(format_args!(
            "IOMMU_MAPPED count={}\n",
            iommu.mapped_count()
        ))?;
    }
    for (index, chunk) in wire.as_bytes().chunks(32).enumerate() {
        output.hex_line(format_args!("META {:02x} ", index * 32), chunk)?;
    }
    output.checkpoint(format_args!(
        "CMPUNLOCKER: TRANSACTION_BEGIN; trace buffered until completion\n"
    ))?;
    let mut allocation_failure = None;
    let result = txn.run(
        io,
        image.control,
        meta_dma,
        |io| {
            let mut fwsec = Dma::allocate(slots, transaction::FWSEC_BYTES).map_err(|error| {
                allocation_failure = Some(error);
                transaction::Error::InvalidInput
            })?;
            fwsec.copy(assets::FWSEC);
            let dma = fwsec.map_iommu(iommu, false).map_err(|error| {
                allocation_failure = Some(error);
                transaction::Error::InvalidInput
            })?;
            io.trace.record(b'A', (dma >> 32) as u32, dma as u32);
            io.flush();
            Ok(transaction::Fwsec {
                bytes: &mut fwsec.into_bytes()[..transaction::FWSEC_BYTES],
                dma,
                loader: assets::LOADER,
            })
        },
        |io| {
            booter.copy(assets::BOOTER);
            let start = transaction::BOOTER_SIGNATURE_OFFSET;
            booter.bytes_mut()[start..start + 16].copy_from_slice(assets::BOOTER_SIG);
            io.flush();
            Ok(&booter.into_bytes()[..transaction::BOOTER_BYTES])
        },
    );
    result.map_err(|error| allocation_failure.unwrap_or_else(|| status(error)))
}
fn status(error: transaction::Error) -> Status {
    match error {
        transaction::Error::Device => Status::DEVICE_ERROR,
        transaction::Error::Timeout => Status::TIMEOUT,
        transaction::Error::InvalidInput => Status::INVALID_PARAMETER,
        transaction::Error::NotReady | transaction::Error::AlreadyAttempted => Status::NOT_READY,
    }
}

fn failure_status(status: Status) -> Status {
    // Result::Err includes UEFI warnings such as WARN_DELETE_FAILURE. They
    // must not bypass the failure tail after a required logging operation.
    if status.is_error() {
        status
    } else {
        Status::DEVICE_ERROR
    }
}
