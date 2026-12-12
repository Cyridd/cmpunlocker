// SPDX-License-Identifier: MIT
//! Identity-addressed reserved pages, retained across failure and OS handoff,
//! with optional EDKII_IOMMU_PROTOCOL DMA mapping when UEFI IOMMU is active.
use crate::image::protocol;
use alloc::vec::Vec;
use cmp40_efi_core::allocation::{Allocator, HighSlots, Request};
use cmp40_efi_core::pci::Bdf;
use cmp40_efi_core::{valid_dma_region, PAGE_BYTES};
use core::ffi::c_void;
use core::ptr::NonNull;
use uefi::boot::{self, MemoryType, ScopedProtocol, SearchType};
use uefi::proto::unsafe_protocol;
use uefi::{Handle, Identify, Status};
use uefi_raw::protocol::iommu::{EdkiiIommuAccess, EdkiiIommuOperation, EdkiiIommuProtocol};
use uefi_raw::table::boot::AllocateType;

#[repr(transparent)]
#[unsafe_protocol("4e939de9-d948-4b0f-88ed-e6e1ce517c1e")]
struct IommuProtocol(EdkiiIommuProtocol);

type PciLocation = unsafe extern "efiapi" fn(
    *const PciIoLocation,
    *mut usize,
    *mut usize,
    *mut usize,
    *mut usize,
) -> Status;

#[repr(C)]
#[unsafe_protocol("4cf5b200-68b8-4ca5-9eec-b23e3f50029a")]
struct PciIoLocation {
    prefix: [usize; 14], // PollMem through Flush
    location: PciLocation,
    suffix: [usize; 5], // Attributes through RomImage
}
const _: () = assert!(core::mem::offset_of!(PciIoLocation, location) == 14 * 8);
const _: () = assert!(core::mem::size_of::<PciIoLocation>() == 20 * 8);

fn find_pci_handle(segment: u32, bdf: Bdf) -> Result<Handle, Status> {
    let handles = boot::locate_handle_buffer(SearchType::ByProtocol(&PciIoLocation::GUID))
        .map_err(|e| e.status())?;
    for &handle in handles.iter() {
        let Ok(pci_io) = protocol::<PciIoLocation>(handle) else {
            continue;
        };
        let [mut seg, mut bus, mut dev, mut func] = [0usize; 4];
        // SAFETY: Standard x64 EFI_PCI_IO_PROTOCOL layout asserted above;
        // live GetProtocol borrow and four valid UINTN output pointers.
        let status =
            unsafe { (pci_io.location)(&*pci_io, &mut seg, &mut bus, &mut dev, &mut func) };
        if !status.is_error()
            && seg == segment as usize
            && bus == usize::from(bdf.bus)
            && dev == usize::from(bdf.device)
            && func == usize::from(bdf.function)
        {
            return Ok(handle);
        }
    }
    Err(Status::NOT_FOUND)
}

struct ActiveIommu {
    protocol: ScopedProtocol<IommuProtocol>,
    device: Handle,
    mappings: Vec<*mut c_void>,
}

/// Optional UEFI IOMMU DMA mapping session for one target PCI device.
/// When `EDKII_IOMMU_PROTOCOL` is absent, all map calls are identity no-ops.
/// Dropping without calling `unmap_all` deliberately retains mappings so a
/// failed transaction never revokes DMA under an active engine.
pub struct IommuSession {
    active: Option<ActiveIommu>,
}

impl IommuSession {
    pub fn open(segment: u32, bdf: Bdf) -> Result<Self, Status> {
        let handles = match boot::locate_handle_buffer(SearchType::ByProtocol(&IommuProtocol::GUID))
        {
            Ok(handles) => handles,
            Err(error) if error.status() == Status::NOT_FOUND => {
                return Ok(Self { active: None });
            }
            Err(error) => return Err(error.status()),
        };
        let &iommu_handle = handles.first().ok_or(Status::NOT_FOUND)?;
        let protocol = protocol::<IommuProtocol>(iommu_handle)?;
        let device = find_pci_handle(segment, bdf)?;
        let mut mappings = Vec::new();
        mappings
            .try_reserve_exact(8)
            .map_err(|_| Status::OUT_OF_RESOURCES)?;
        Ok(Self {
            active: Some(ActiveIommu {
                protocol,
                device,
                mappings,
            }),
        })
    }

    pub fn is_active(&self) -> bool {
        self.active.is_some()
    }

    pub fn mapped_count(&self) -> usize {
        self.active.as_ref().map_or(0, |a| a.mappings.len())
    }

    pub fn map(&mut self, host_address: u64, bytes: usize, writable: bool) -> Result<u64, Status> {
        let Some(active) = self.active.as_mut() else {
            return Ok(host_address);
        };
        active
            .mappings
            .try_reserve(1)
            .map_err(|_| Status::OUT_OF_RESOURCES)?;
        let op = if writable {
            EdkiiIommuOperation::BUS_MASTER_WRITE64
        } else {
            EdkiiIommuOperation::BUS_MASTER_READ64
        };
        let access = if writable {
            EdkiiIommuAccess::READ | EdkiiIommuAccess::WRITE
        } else {
            EdkiiIommuAccess::READ
        };
        let mut mapped_bytes = bytes;
        let mut device_address = 0u64;
        let mut mapping: *mut c_void = core::ptr::null_mut();
        // SAFETY: Live EDKII_IOMMU_PROTOCOL borrowed via GetProtocol, valid
        // page-aligned reserved host buffer, and live out-parameters.
        let status = unsafe {
            (active.protocol.0.map)(
                &active.protocol.0,
                op,
                host_address as *mut c_void,
                &mut mapped_bytes,
                &mut device_address,
                &mut mapping,
            )
        };
        if status.is_error() {
            return Err(status);
        }
        if mapped_bytes != bytes || !valid_dma_region(device_address, bytes) {
            if !mapping.is_null() {
                // SAFETY: `mapping` was returned by `map` above on this protocol.
                let _ = unsafe { (active.protocol.0.unmap)(&active.protocol.0, mapping) };
            }
            return Err(Status::UNSUPPORTED);
        }
        // SAFETY: `active.device` is the target GPU's UEFI PCI handle and
        // `mapping` is the live mapping returned by `map` above.
        let status = unsafe {
            (active.protocol.0.set_attribute)(
                &active.protocol.0,
                active.device.as_ptr(),
                mapping,
                access,
            )
        };
        if status.is_error() {
            if !mapping.is_null() {
                // SAFETY: `mapping` was returned by `map` above on this protocol.
                let _ = unsafe { (active.protocol.0.unmap)(&active.protocol.0, mapping) };
            }
            return Err(status);
        }
        active.mappings.push(mapping);
        Ok(device_address)
    }

    /// Release all IOMMU mappings after a completed transaction when the GPU
    /// engines are halted and idle, before handing off to the OS.
    pub fn unmap_all(mut self) -> usize {
        let Some(active) = self.active.as_mut() else {
            return 0;
        };
        let count = active.mappings.len();
        for mapping in active.mappings.drain(..) {
            if mapping.is_null() {
                continue;
            }
            // SAFETY: Each `mapping` was created by `map` on this protocol and
            // is unmapped at most once after the transaction has completed.
            unsafe {
                let _ = (active.protocol.0.set_attribute)(
                    &active.protocol.0,
                    active.device.as_ptr(),
                    mapping,
                    EdkiiIommuAccess::empty(),
                );
                let _ = (active.protocol.0.unmap)(&active.protocol.0, mapping);
            }
        }
        count
    }
}

pub struct Reserved;
impl Allocator for Reserved {
    type Error = Status;
    fn reserve(&mut self, pages: usize, request: Request) -> Result<u64, Status> {
        let table = uefi::table::system_table_raw().ok_or(Status::NOT_READY)?;
        let (kind, mut address) = match request {
            Request::Address(address) => (AllocateType::ADDRESS, address),
            Request::MaxAddress(address) => (AllocateType::MAX_ADDRESS, address),
        };
        // SAFETY: Live boot services, valid page count supplied by HighSlots,
        // and a live UINT64 out parameter. Raw call preserves one request per
        // C policy probe (uefi-rs retries allocations returned at address zero).
        let status = unsafe {
            ((*table.as_ptr())
                .boot_services
                .as_ref()
                .ok_or(Status::NOT_READY)?
                .allocate_pages)(kind, MemoryType::RESERVED, pages, &mut address)
        };
        if status.is_error() {
            Err(status)
        } else {
            Ok(address)
        }
    }
}

/// Unique ownership of an initialized reserved allocation. Deliberately no
/// FreePages/Drop: even on error, firmware may still hold a DMA pointer.
pub struct Dma {
    pointer: NonNull<u8>,
    dma_address: u64,
    bytes: usize,
}
impl Dma {
    pub fn allocate(slots: &mut HighSlots, bytes: usize) -> Result<Self, Status> {
        let pages = bytes
            .checked_add(PAGE_BYTES - 1)
            .ok_or(Status::INVALID_PARAMETER)?
            / PAGE_BYTES;
        let address = slots
            .reserve(&mut Reserved, pages)
            .map_err(|_| Status::OUT_OF_RESOURCES)?;
        let bytes = pages
            .checked_mul(PAGE_BYTES)
            .ok_or(Status::INVALID_PARAMETER)?;
        if !valid_dma_region(address, bytes) {
            return Err(Status::INVALID_PARAMETER);
        }
        let pointer = NonNull::new(address as *mut u8).ok_or(Status::OUT_OF_RESOURCES)?;
        // SAFETY: AllocatePages returned exclusively owned, contiguous system
        // RAM. EFI x64 uses the physical address as a valid CPU pointer. Clear
        // uninitialized pages before constructing any Rust slice/reference.
        unsafe {
            pointer.as_ptr().write_bytes(0, bytes);
        }
        Ok(Self {
            pointer,
            dma_address: address,
            bytes,
        })
    }
    pub fn map_iommu(&mut self, iommu: &mut IommuSession, writable: bool) -> Result<u64, Status> {
        let mapped = iommu.map(self.address(), self.bytes, writable)?;
        self.dma_address = mapped;
        Ok(mapped)
    }
    pub fn address(&self) -> u64 {
        self.pointer.as_ptr() as u64
    }
    pub fn dma_address(&self) -> u64 {
        self.dma_address
    }
    pub fn bytes(&self) -> &[u8] {
        // SAFETY: Initialized, owned allocation; borrow prevents mutation.
        unsafe { core::slice::from_raw_parts(self.pointer.as_ptr(), self.bytes) }
    }
    pub fn bytes_mut(&mut self) -> &mut [u8] {
        // SAFETY: Exclusive borrow of the unique initialized allocation.
        unsafe { core::slice::from_raw_parts_mut(self.pointer.as_ptr(), self.bytes) }
    }
    pub fn copy(&mut self, source: &[u8]) {
        self.bytes_mut()[..source.len()].copy_from_slice(source);
    }
    /// Transfer the allocation permanently to the single transaction. This
    /// consumes the owner; no second slice or release path can be obtained.
    pub fn into_bytes(self) -> &'static mut [u8] {
        // SAFETY: Self is consumed and reserved pages are never freed. No CPU
        // alias survives; firmware DMA is used only at the transaction's flush
        // boundaries, as in the C reference.
        unsafe { core::slice::from_raw_parts_mut(self.pointer.as_ptr(), self.bytes) }
    }
}
