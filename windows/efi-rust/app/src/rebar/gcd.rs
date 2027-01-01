// SPDX-License-Identifier: MIT
//! PI DXE Services, x64. Only claim existing unallocated MMIO. Never add
//! resources or change memory types, attributes or capabilities.
use cmp40_efi_core::rebar::{GcdDescriptor as Descriptor, Range, BAR1_BYTES};
use core::{ffi::c_void, mem, ptr};
use uefi::{boot, system, table::cfg::ConfigTableEntry, Status};
use uefi_raw::table::Header;

const ALLOCATE_ADDRESS: u32 = 2;

type Allocate =
    unsafe extern "efiapi" fn(u32, u32, usize, u64, *mut u64, *mut c_void, *mut c_void) -> Status;
type Free = unsafe extern "efiapi" fn(u64, u64) -> Status;
type Describe = unsafe extern "efiapi" fn(u64, *mut Descriptor) -> Status;

#[repr(C)]
struct DxePrefix {
    header: Header,
    add_memory_space: usize,
    allocate: Option<Allocate>,
    free: Option<Free>,
    remove_memory_space: usize,
    describe: Option<Describe>,
}
const _: () = assert!(
    mem::offset_of!(DxePrefix, allocate) == 32
        && mem::offset_of!(DxePrefix, free) == 40
        && mem::offset_of!(DxePrefix, describe) == 56
        && mem::offset_of!(Descriptor, image) == 40
        && mem::size_of::<Descriptor>() == 56
);

fn services() -> Option<(Allocate, Free, Describe)> {
    system::with_config_table(|tables| {
        let address = tables
            .iter()
            .find(|t| t.guid == ConfigTableEntry::DXE_SERVICES_GUID)?
            .address;
        if address.is_null() || !address.cast::<DxePrefix>().is_aligned() {
            return None;
        }
        // SAFETY: The PI configuration entry points to a boot-time table
        // beginning with EFI_TABLE_HEADER. Check its size before entry access.
        let header = unsafe { &*address.cast::<Header>() };
        if header.signature != u64::from_le_bytes(*b"DXE_SERV")
            || (header.size as usize) < mem::size_of::<DxePrefix>()
        {
            return None;
        }
        // SAFETY: The signature and size identify the x64 PI prefix above.
        // Only copied service pointers escape this configuration table borrow.
        let table = unsafe { &*address.cast::<DxePrefix>() };
        Some((table.allocate?, table.free?, table.describe?))
    })
}

fn verify(describe: Describe, range: Range, image: usize) -> Result<(), Status> {
    let mut d = Descriptor::default();
    // SAFETY: Live DXE service and aligned, writable PI descriptor storage.
    let status = unsafe { describe(range.min, &mut d) };
    if status != Status::SUCCESS {
        return Err(status);
    }
    if !d.covers(range, image) {
        return Err(Status::ACCESS_DENIED);
    }
    Ok(())
}

pub(crate) struct Reservation {
    base: u64,
    length: u64,
    free: Free,
}

impl Reservation {
    pub(super) fn claim(range: Range, footprint: Range) -> Result<Self, Status> {
        Self::claim_aligned(range, footprint.min, BAR1_BYTES)
    }

    pub(crate) fn claim_hda(range: Range) -> Result<Self, Status> {
        let step = u64::from(cmp40_efi_core::hda::STEP);
        if range.max > u64::from(u32::MAX) || range.min.checked_add(step - 1) != Some(range.max) {
            return Err(Status::INVALID_PARAMETER);
        }
        Self::claim_aligned(range, range.max + 1, step)
    }

    fn claim_aligned(range: Range, ceiling: u64, alignment: u64) -> Result<Self, Status> {
        let (allocate, free, describe) = services().ok_or(Status::UNSUPPORTED)?;
        if !range.min.is_multiple_of(alignment) || range.max >= ceiling || range.min > range.max {
            return Err(Status::INVALID_PARAMETER);
        }
        // Require one free descriptor reaching all the way to the root's
        // current allocation. Do not skip across a gap to unrelated MMIO.
        verify(
            describe,
            Range {
                min: range.min,
                max: ceiling - 1,
            },
            0,
        )?;
        let mut base = range.min;
        let length = range.max - base + 1;
        let owner = boot::image_handle().as_ptr();
        // SAFETY: Exact aligned subrange of the verified MMIO descriptor.
        // PI takes log2 alignment, a live image handle and an optional device.
        let status = unsafe {
            allocate(
                ALLOCATE_ADDRESS,
                Descriptor::MMIO,
                alignment.trailing_zeros() as usize,
                length,
                &mut base,
                owner,
                ptr::null_mut(),
            )
        };
        if status != Status::SUCCESS {
            return Err(status);
        }
        let claim = Self { base, length, free };
        if base != range.min {
            return Err(Status::DEVICE_ERROR);
        }
        verify(describe, range, owner as usize)?;
        Ok(claim)
    }
}

impl Drop for Reservation {
    fn drop(&mut self) {
        // SAFETY: Only successful exact DXE allocations construct a reservation.
        let status = unsafe { (self.free)(self.base, self.length) };
        if status != Status::SUCCESS {
            crate::cprintln!("CMPUNLOCKER-REBAR: GCD release failed {:?}", status);
        }
    }
}
