// SPDX-License-Identifier: MIT
use crate::image::protocol;
use alloc::vec::Vec;
use cmp40_efi_core::pci::{self, Bdf, Config, Encoding};
#[cfg(feature = "unlock")]
use cmp40_efi_core::rebar::{self, Bridge, Placement, Range, RootResources};
use core::arch::asm;
use core::ffi::c_void;
use uefi::boot::{self, ScopedProtocol, SearchType};
use uefi::proto::unsafe_protocol;
use uefi::{Identify, Status};

type Read = unsafe extern "efiapi" fn(*const RootBridge, u32, u64, usize, *mut c_void) -> Status;
#[cfg(feature = "unlock")]
type Write = unsafe extern "efiapi" fn(*const RootBridge, u32, u64, usize, *const c_void) -> Status;
#[cfg(not(feature = "unlock"))]
type Write = usize; // opaque in the read-only build
#[cfg(feature = "unlock")]
type Configuration = unsafe extern "efiapi" fn(*const RootBridge, *mut *const u8) -> Status;
#[cfg(not(feature = "unlock"))]
type Configuration = usize;

#[repr(C)]
#[unsafe_protocol("2f707ebb-4a1a-11d4-9a38-0090273fc14d")]
struct RootBridge {
    prefix: [usize; 7], // Parent, PollMem/PollIo, Mem and Io read/write
    read: Read,
    write: Write,
    suffix: [usize; 8], // CopyMem through SetAttributes
    configuration: Configuration,
    segment: u32,
}
const _: () = assert!(core::mem::offset_of!(RootBridge, read) == 7 * 8);
const _: () = assert!(core::mem::offset_of!(RootBridge, write) == 8 * 8);
const _: () = assert!(core::mem::offset_of!(RootBridge, segment) == 18 * 8);
const _: () = assert!(core::mem::offset_of!(RootBridge, configuration) == 17 * 8);
const _: () = assert!(core::mem::size_of::<RootBridge>() == 19 * 8);

pub struct Pci {
    root: Option<ScopedProtocol<RootBridge>>,
    pub encoding: Encoding,
    pub segment: u32,
    pub bdf: Bdf,
}

impl Pci {
    pub fn discover() -> Result<Self, Status> {
        Self::discover_all()?
            .into_iter()
            .next()
            .ok_or(Status::NOT_FOUND)
    }

    pub fn discover_all() -> Result<Vec<Self>, Status> {
        const MAX_GPUS: usize = 16;
        let mut targets: Vec<Self> = Vec::new();
        let mut seen: Vec<(u32, Bdf)> = Vec::new();
        let mut buf = [Bdf {
            bus: 0,
            device: 0,
            function: 0,
        }; MAX_GPUS];

        match boot::locate_handle_buffer(SearchType::ByProtocol(&RootBridge::GUID)) {
            Ok(handles) => {
                for &handle in handles.iter() {
                    for encoding in [Encoding::Standard, Encoding::Compact] {
                        let root = match protocol::<RootBridge>(handle) {
                            Ok(root) => root,
                            Err(_) => continue,
                        };
                        let segment = root.segment;
                        let mut probe = Self {
                            root: Some(root),
                            encoding,
                            segment,
                            bdf: Bdf {
                                bus: 0,
                                device: 0,
                                function: 0,
                            },
                        };
                        let count = pci::find_all(&mut probe, encoding, &mut buf);
                        if count == 0 {
                            continue;
                        }
                        for &bdf in &buf[..count] {
                            if targets.len() == MAX_GPUS
                                || seen
                                    .iter()
                                    .any(|&(seg, prev)| seg == segment && prev == bdf)
                            {
                                continue;
                            }
                            if let Ok(target_root) = protocol::<RootBridge>(handle) {
                                targets
                                    .try_reserve(1)
                                    .map_err(|_| Status::OUT_OF_RESOURCES)?;
                                seen.try_reserve(1).map_err(|_| Status::OUT_OF_RESOURCES)?;
                                seen.push((segment, bdf));
                                targets.push(Self {
                                    root: Some(target_root),
                                    encoding,
                                    segment,
                                    bdf,
                                });
                            }
                        }
                        break;
                    }
                }
            }
            Err(error) => crate::cprintln!(
                "CMPUNLOCKER: ROOT_BRIDGE_UNAVAILABLE {:?}; probing CF8",
                error.status()
            ),
        }

        if targets.is_empty() {
            let mut probe = Self {
                root: None,
                encoding: Encoding::Cf8,
                segment: 0,
                bdf: Bdf {
                    bus: 0,
                    device: 0,
                    function: 0,
                },
            };
            let count = pci::find_all(&mut probe, Encoding::Cf8, &mut buf);
            for &bdf in &buf[..count] {
                if targets.len() == MAX_GPUS {
                    break;
                }
                targets
                    .try_reserve(1)
                    .map_err(|_| Status::OUT_OF_RESOURCES)?;
                targets.push(Self {
                    root: None,
                    encoding: Encoding::Cf8,
                    segment: 0,
                    bdf,
                });
            }
        }

        if targets.is_empty() {
            return Err(Status::NOT_FOUND);
        }
        targets.sort_by_key(|pci| (pci.segment, pci.bdf.bus, pci.bdf.device, pci.bdf.function));
        Ok(targets)
    }

    // A scan through this handle cannot rule out conflicting decoders on
    // another root. Do not guess when firmware cannot enumerate the roots.
    #[cfg(feature = "unlock")]
    pub(crate) fn single_root_buses(&self) -> Option<(u8, u8)> {
        let handles = boot::locate_handle_buffer(SearchType::ByProtocol(&RootBridge::GUID)).ok()?;
        if handles.len() != 1 {
            return None;
        }
        let root = protocol::<RootBridge>(handles[0]).ok()?;
        if root.segment != self.segment {
            return None;
        }
        let resources = RebarRoots::resources(&root);
        let range = resources.bus_range().unwrap_or((0, u8::MAX));
        Some(range)
    }

    #[cfg(feature = "unlock")]
    pub fn enable_upstream_bus_master(&mut self) -> pci::UpstreamBmeReport {
        let bus = self.bdf.bus;
        pci::enable_upstream_bus_master(self, bus)
    }

    #[cfg(feature = "unlock")]
    pub fn enable_bar(&mut self) -> Result<u32, Status> {
        if self.bdf.function != 0 {
            return Err(Status::UNSUPPORTED);
        }
        let bdf = self.bdf;
        // Recheck through the same selected route before any GPU config write.
        if self.read32(bdf, 0) != pci::CMP40_ID {
            return Err(Status::DEVICE_ERROR);
        }
        pci::enable_bar(self, bdf).map_err(|_| Status::DEVICE_ERROR)
    }

    #[cfg(feature = "unlock")]
    pub fn write_control16(&mut self, bdf: Bdf, offset: u8, value: u16) -> bool {
        if offset & 1 != 0 || offset > 0xfe {
            return false;
        }
        let address = self.encoding.address(bdf, offset);
        if let Some(root) = self.root.as_ref() {
            // SAFETY: Live asserted x64 RootBridgeIo layout, UINT16 width=1,
            // aligned valid WORD buffer. Core restricts these writes to Link
            // Control/Control2; adjacent W1C status is never included.
            let status =
                unsafe { (root.write)(&**root, 1, address, 1, core::ptr::from_ref(&value).cast()) };
            !status.is_error()
        } else {
            let port = 0xcfcu16 + u16::from(offset & 2);
            // SAFETY: Firmware-privileged segment-zero CF8 access. Select the
            // aligned DWORD address, then store only the requested WORD.
            unsafe {
                asm!("out dx, eax", in("dx")0xcf8u16, in("eax")address as u32, options(nostack,preserves_flags));
                asm!("out dx, ax", in("dx")port, in("ax")value, options(nostack,preserves_flags));
            }
            true
        }
    }
}

impl Config for Pci {
    fn read32(&mut self, bdf: Bdf, offset: u8) -> u32 {
        let address = self.encoding.address(bdf, offset);
        if let Some(root) = self.root.as_ref() {
            let mut value = u32::MAX;
            // SAFETY: Layout assertions above match the standard x64 protocol.
            // Live GetProtocol borrow, UINT32 width=2, one valid DWORD output.
            let status = unsafe {
                (root.read)(
                    &**root,
                    2,
                    address,
                    1,
                    core::ptr::from_mut(&mut value).cast(),
                )
            };
            if status.is_error() {
                u32::MAX
            } else {
                value
            }
        } else {
            let value: u32;
            // SAFETY: x86-64 UEFI runs at firmware privilege. CF8/CFC is only
            // used for segment zero after both RootBridge encodings failed.
            unsafe {
                asm!("out dx, eax",in("dx")0xcf8u16,in("eax")address as u32,options(nostack,preserves_flags));
                asm!("in eax, dx",in("dx")0xcfcu16,out("eax")value,options(nostack,preserves_flags));
            }
            value
        }
    }

    #[cfg(feature = "unlock")]
    fn write32(&mut self, bdf: Bdf, offset: u8, value: u32) {
        let address = self.encoding.address(bdf, offset);
        if let Some(root) = self.root.as_ref() {
            // SAFETY: Same protocol/width/buffer contract as read32. Writes are
            // limited to the target and its selected upstream bridge by the
            // core policies. BAR0 is never relocated.
            let _ =
                unsafe { (root.write)(&**root, 2, address, 1, core::ptr::from_ref(&value).cast()) };
        } else {
            // SAFETY: Selected segment-zero CF8 route; same config DWORD that
            // was read immediately before the policy's write/readback gate.
            unsafe {
                asm!("out dx, eax",in("dx")0xcf8u16,in("eax")address as u32,options(nostack,preserves_flags));
                asm!("out dx, eax",in("dx")0xcfcu16,in("eax")value,options(nostack,preserves_flags));
            }
        }
    }
    #[cfg(not(feature = "unlock"))]
    fn write32(&mut self, _: Bdf, _: u8, _: u32) {
        panic!("PCI writes are unavailable in the read-only build");
    }
}

/// ReBAR reuses the discovery encoding on every root, with CF8 restricted
/// to segment zero. Segment filtering prevents a bridge on another PCI
/// segment from being mistaken for the target's parent.
#[cfg(feature = "unlock")]
pub struct RebarRoots {
    roots: Vec<Pci>,
}
#[cfg(feature = "unlock")]
impl RebarRoots {
    pub fn collect(target: &Pci) -> Result<Self, Status> {
        let mut roots = Vec::new();
        roots
            .try_reserve_exact(8)
            .map_err(|_| Status::OUT_OF_RESOURCES)?;
        if target.encoding == Encoding::Cf8 {
            roots.push(Pci {
                root: None,
                encoding: Encoding::Cf8,
                segment: 0,
                bdf: target.bdf,
            });
        } else {
            let handles = boot::locate_handle_buffer(SearchType::ByProtocol(&RootBridge::GUID))
                .map_err(|e| e.status())?;
            for &handle in handles.iter() {
                if roots.len() == 8 {
                    break;
                }
                let root = match protocol::<RootBridge>(handle) {
                    Ok(root) if root.segment == target.segment => root,
                    _ => continue,
                };
                roots.push(Pci {
                    root: Some(root),
                    encoding: target.encoding,
                    segment: target.segment,
                    bdf: target.bdf,
                });
            }
        }
        Ok(Self { roots })
    }
    pub fn count(&self) -> usize {
        self.roots.len()
    }
    pub fn read(&mut self, bridge: Bridge, offset: u8) -> u32 {
        self.roots
            .get_mut(bridge.root)
            .map_or(u32::MAX, |pci| pci.read32(bridge.bdf, offset))
    }
    pub fn write(&mut self, bridge: Bridge, offset: u8, value: u32) {
        if let Some(pci) = self.roots.get_mut(bridge.root) {
            pci.write32(bridge.bdf, offset, value);
        }
    }
    #[cfg(feature = "unlock")]
    pub fn write_control16(&mut self, bridge: Bridge, offset: u8, value: u16) -> bool {
        self.roots
            .get_mut(bridge.root)
            .is_some_and(|pci| pci.write_control16(bridge.bdf, offset, value))
    }
    pub fn placement(target: &Pci, bridge: Bridge, old: Range, port_id: u32) -> Placement {
        // Config IO may use CF8, or a limited set of protocol handles.
        // Independently enumerate all root resources before touching BARs.
        let mut roots = Vec::new();
        match boot::locate_handle_buffer(SearchType::ByProtocol(&RootBridge::GUID)) {
            Ok(handles) => {
                for &handle in handles.iter() {
                    let Ok(root) = protocol::<RootBridge>(handle) else {
                        return Placement::Unavailable;
                    };
                    if root.segment != target.segment {
                        continue;
                    }
                    if roots.try_reserve(1).is_err() {
                        return Placement::Unavailable;
                    }
                    roots.push(Self::resources(&root));
                }
            }
            Err(error) if error.status() == Status::NOT_FOUND => (),
            Err(_) => return Placement::Unavailable,
        }
        if target.segment == 0 && roots.len() <= 1 {
            if let Some(placement) =
                rebar::amd_placement(roots.first(), port_id, bridge.bdf.bus, target.bdf, old)
            {
                return placement;
            }
        }
        rebar::placement_for_roots(&roots, bridge.bdf.bus, target.bdf.bus, old)
    }

    fn resources(root: &RootBridge) -> RootResources {
        let mut pointer = core::ptr::null();
        // SAFETY: Valid x64 protocol layout, live GetProtocol borrow, valid
        // output pointer. UEFI owns the returned ACPI resource template.
        let status = unsafe { (root.configuration)(root, &mut pointer) };
        if status.is_error() || pointer.is_null() {
            return RootResources::default();
        }
        let mut storage = [0u8; 46];
        let mut resources = RootResources::default();
        let mut consumed = 0usize;
        for _ in 0..128 {
            if consumed > 0x10000 - 3 {
                break;
            }
            // SAFETY: Configuration's success contract supplies a valid
            // descriptor stream through its end tag. Read the header before
            // the payload; cap traversal to 128 descriptors / 64 KiB.
            let tag = unsafe { pointer.read() };
            if tag == 0x79 {
                return resources;
            }
            let size = if tag & 0x80 == 0 {
                usize::from(tag & 7) + 1
            } else {
                // SAFETY: A large ACPI descriptor has a two-byte length
                // immediately after its tag. The end tag was handled above.
                usize::from(unsafe {
                    u16::from_le_bytes([pointer.add(1).read(), pointer.add(2).read()])
                }) + 3
            };
            if size > 0x10000 - consumed {
                break;
            }
            if matches!(tag, 0x8a | 0x87 | 0x88) {
                let wanted = size.min(storage.len());
                // SAFETY: The descriptor declares at least wanted bytes and
                // the copy fits the fixed-size buffer. Ignore optional fields.
                unsafe { core::ptr::copy_nonoverlapping(pointer, storage.as_mut_ptr(), wanted) };
                resources.observe(&storage[..wanted]);
            }
            consumed += size;
            // SAFETY: Remains within the protocol-owned descriptor stream,
            // bounded above. The next iteration checks its header/end tag.
            pointer = unsafe { pointer.add(size) };
        }
        RootResources::default()
    }
}

#[cfg(feature = "unlock")]
pub struct Mmio {
    base: usize,
}
#[cfg(feature = "unlock")]
impl Mmio {
    /// The caller has verified the target and enabled its preassigned BAR0.
    /// This adapter deliberately preserves direct BAR access and identity DMA
    /// from the C baseline; it does not establish IOMMU reachability.
    ///
    /// # Safety
    /// The caller must provide a live, assigned CMP40HX BAR0 with at least
    /// 9 MiB of CPU-accessible MMIO, and retain exclusive transaction access.
    pub unsafe fn new(base: u32) -> Result<Self, Status> {
        if base == 0 || base & 15 != 0 || u64::from(base) + 0x900000 > 0x100000000 {
            return Err(Status::UNSUPPORTED);
        }
        Ok(Self {
            base: base as usize,
        })
    }
    pub fn read32(&mut self, offset: u32) -> u32 {
        assert!(offset < 0x900000 && offset.is_multiple_of(4));
        // SAFETY: Live verified BAR0 window and aligned register offset. Each
        // access is volatile; no reference to device memory is constructed.
        unsafe { core::ptr::read_volatile((self.base + offset as usize) as *const u32) }
    }
    pub fn write32(&mut self, offset: u32, value: u32) {
        assert!(offset < 0x900000 && offset.is_multiple_of(4));
        // SAFETY: Same verified window as read32, exclusively used by this
        // one transaction. Callers do not mutate PCI resources under it.
        unsafe { core::ptr::write_volatile((self.base + offset as usize) as *mut u32, value) };
    }
    pub fn flush() {
        // SAFETY: Firmware privilege permits WBINVD. Omitting nomem supplies
        // the compiler memory barrier required by the existing DMA sequence.
        unsafe { asm!("wbinvd", options(nostack, preserves_flags)) };
    }
}

#[cfg(feature = "unlock")]
fn find_all_nvidia_display(io: &mut impl Config, encoding: Encoding, out: &mut [Bdf]) -> usize {
    let mut count = 0;
    if out.is_empty() {
        return 0;
    }
    let limit = if encoding == Encoding::Cf8 { 256 } else { 17 };
    for bus in 0..limit {
        for device in 0..32 {
            let mut bdf = Bdf {
                bus: bus as u8,
                device,
                function: 0,
            };
            let id = io.read32(bdf, 0);
            if id == u32::MAX || id & 0xffff == 0xffff || id & 0xffff == 0 {
                continue;
            }
            let header = io.read32(bdf, 0x0c);
            if header == u32::MAX || (header >> 16) & 0x7f != 0 {
                continue;
            }
            let functions = if header & 0x800000 != 0 { 8 } else { 1 };
            for function in 0..functions {
                bdf.function = function;
                let identity = if function == 0 { id } else { io.read32(bdf, 0) };
                if identity == u32::MAX || identity & 0xffff != 0x10de {
                    continue;
                }
                let class = io.read32(bdf, 8);
                if class == u32::MAX || (class >> 24) & 0xff != 0x03 {
                    continue;
                }
                out[count] = bdf;
                count += 1;
                if count == out.len() {
                    return count;
                }
            }
        }
    }
    count
}

#[cfg(feature = "unlock")]
impl Pci {
    /// Read-only discovery for the HDA probe: NVIDIA display functions
    /// (vendor 10DE, base class 03) regardless of the current device ID
    /// (1F0B / 1F06 / 1F07 / ...). Never writes PCI config or GPU registers.
    pub fn discover_nvidia_display() -> Result<Vec<Self>, Status> {
        const MAX_GPUS: usize = 16;
        let mut targets: Vec<Self> = Vec::new();
        let mut seen: Vec<(u32, Bdf)> = Vec::new();
        let mut buf = [Bdf {
            bus: 0,
            device: 0,
            function: 0,
        }; MAX_GPUS];

        if let Ok(handles) = boot::locate_handle_buffer(SearchType::ByProtocol(&RootBridge::GUID)) {
            for &handle in handles.iter() {
                for encoding in [Encoding::Standard, Encoding::Compact] {
                    let root = match protocol::<RootBridge>(handle) {
                        Ok(root) => root,
                        Err(_) => continue,
                    };
                    let segment = root.segment;
                    let mut probe = Self {
                        root: Some(root),
                        encoding,
                        segment,
                        bdf: Bdf {
                            bus: 0,
                            device: 0,
                            function: 0,
                        },
                    };
                    let count = find_all_nvidia_display(&mut probe, encoding, &mut buf);
                    if count == 0 {
                        continue;
                    }
                    for &bdf in &buf[..count] {
                        if targets.len() == MAX_GPUS
                            || seen
                                .iter()
                                .any(|&(seg, prev)| seg == segment && prev == bdf)
                        {
                            continue;
                        }
                        if let Ok(target_root) = protocol::<RootBridge>(handle) {
                            targets
                                .try_reserve(1)
                                .map_err(|_| Status::OUT_OF_RESOURCES)?;
                            seen.try_reserve(1).map_err(|_| Status::OUT_OF_RESOURCES)?;
                            seen.push((segment, bdf));
                            targets.push(Self {
                                root: Some(target_root),
                                encoding,
                                segment,
                                bdf,
                            });
                        }
                    }
                    break;
                }
            }
        }

        if targets.is_empty() {
            let mut probe = Self {
                root: None,
                encoding: Encoding::Cf8,
                segment: 0,
                bdf: Bdf {
                    bus: 0,
                    device: 0,
                    function: 0,
                },
            };
            let count = find_all_nvidia_display(&mut probe, Encoding::Cf8, &mut buf);
            for &bdf in &buf[..count] {
                if targets.len() == MAX_GPUS {
                    break;
                }
                targets
                    .try_reserve(1)
                    .map_err(|_| Status::OUT_OF_RESOURCES)?;
                targets.push(Self {
                    root: None,
                    encoding: Encoding::Cf8,
                    segment: 0,
                    bdf,
                });
            }
        }

        if targets.is_empty() {
            return Err(Status::NOT_FOUND);
        }
        targets.sort_by_key(|pci| (pci.segment, pci.bdf.bus, pci.bdf.device, pci.bdf.function));
        Ok(targets)
    }
}
