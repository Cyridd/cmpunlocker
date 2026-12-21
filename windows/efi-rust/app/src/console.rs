// SPDX-License-Identifier: MIT
//! Non-panicking UEFI console output and silent panic handler for headless boots.
//!
//! `uefi 0.41.0`'s `uefi::println!` panics when `SystemTable.stdout` is null or
//! when `SimpleTextOutput::OutputString` returns an error, and its default
//! `panic_handler` calls `println!` again (causing a double-panic hang on
//! headless boards before any EFI log file is created).
use core::fmt::{self, Write};
use core::sync::atomic::{AtomicBool, Ordering};
use uefi::{proto::console::text::Output, table};

static DISABLED: AtomicBool = AtomicBool::new(false);

/// Disable all UEFI console writes for the rest of this image execution
/// (for example when `--quiet` / `--no-console` is passed on headless hosts).
pub fn disable() {
    DISABLED.store(true, Ordering::Relaxed);
}

/// Write formatted text to the UEFI console if available and healthy.
/// Never panics: ignores null `stdout` pointers and disables further console
/// output if `SimpleTextOutput` returns an error.
pub fn write_fmt(args: fmt::Arguments<'_>) {
    if DISABLED.load(Ordering::Relaxed) {
        return;
    }
    let Some(st_ptr) = table::system_table_raw() else {
        return;
    };
    // SAFETY: `system_table_raw()` returns a valid live EFI_SYSTEM_TABLE
    // pointer while boot services are active.
    let st = unsafe { st_ptr.as_ref() };
    if st.boot_services.is_null() || st.stdout.is_null() {
        DISABLED.store(true, Ordering::Relaxed);
        return;
    }
    let stdout: *mut Output = st.stdout.cast();
    // SAFETY: `st.stdout` is non-null and points to the firmware's
    // EFI_SIMPLE_TEXT_OUTPUT_PROTOCOL while boot services are active. We do
    // not re-enter `write_fmt` from inside `stdout.write_fmt`.
    let stdout = unsafe { &mut *stdout };
    if stdout.write_fmt(args).is_err() {
        DISABLED.store(true, Ordering::Relaxed);
    }
}

#[macro_export]
macro_rules! cprint {
    ($($arg:tt)*) => {
        $crate::console::write_fmt(core::format_args!($($arg)*))
    };
}

#[macro_export]
macro_rules! cprintln {
    () => {
        $crate::cprint!("\n")
    };
    ($($arg:tt)*) => {
        $crate::console::write_fmt(core::format_args!("{}\n", core::format_args!($($arg)*)))
    };
}

#[cfg(target_os = "uefi")]
#[panic_handler]
fn panic(_info: &core::panic::PanicInfo<'_>) -> ! {
    // Never touch SimpleTextOutput here: a panic during console output on a
    // headless board would otherwise recurse into a double-panic.
    loop {
        // SAFETY: x86_64 EFI runs at firmware privilege; `hlt` idles the CPU
        // without mutating memory or GPU state.
        unsafe {
            core::arch::asm!("hlt", options(nomem, nostack));
        }
    }
}
