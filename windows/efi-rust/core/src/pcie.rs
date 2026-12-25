// SPDX-License-Identifier: MIT
//! PCIe access and read-only discovery of a dedicated upstream port.
use crate::{pci::Bdf, rebar::Bridge};

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum Device {
    Gpu,
    Port(Bridge),
    Bus(Bdf),
}
#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum Error {
    Unreadable,
    Capability,
    Topology,
    SharedBus,
    NoPort,
}

pub trait ReadIo {
    fn gpu_bdf(&self) -> Bdf;
    fn config_read(&mut self, device: Device, offset: u8) -> u32;
    fn mmio_read(&mut self, offset: u32) -> u32;
}
pub trait Io: ReadIo {
    fn root_count(&self) -> usize;
    /// A true control WORD store: never write the adjacent W1C status WORD.
    fn config_write16(&mut self, device: Device, offset: u8, value: u16) -> bool;
    fn mmio_write(&mut self, offset: u32, value: u32);
    fn delay_us(&mut self, microseconds: u32);
}
#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub struct Port {
    pub bridge: Bridge,
    pub identity: u32,
    pub port_cap: u8,
    pub port_type: u8,
}
fn read(io: &mut impl ReadIo, device: Device, offset: u8) -> Result<u32, Error> {
    let value = io.config_read(device, offset);
    if value == u32::MAX {
        Err(Error::Unreadable)
    } else {
        Ok(value)
    }
}
fn capability(io: &mut impl ReadIo, device: Device) -> Result<(u8, u8), Error> {
    let mut offset = (read(io, device, 0x34)? & 0xff) as u8;
    let mut seen = 0u64;
    for _ in 0..48 {
        if offset == 0 {
            break;
        }
        if !(0x40..=0xfc).contains(&offset) || offset & 3 != 0 {
            return Err(Error::Capability);
        }
        let bit = 1u64 << (offset / 4);
        if seen & bit != 0 {
            return Err(Error::Capability);
        }
        seen |= bit;
        let header = read(io, device, offset)?;
        if header & 255 == 0x10 {
            if offset > 0xcc || (header >> 16) & 15 == 0 {
                return Err(Error::Capability);
            }
            return Ok((offset, ((header >> 20) & 15) as u8));
        }
        offset = ((header >> 8) & 255) as u8;
    }
    Err(Error::Capability)
}
fn leaf_bus(io: &mut impl ReadIo, expected_id: u32) -> Result<(), Error> {
    let gpu = io.gpu_bdf();
    if read(io, Device::Gpu, 0)? != expected_id {
        return Err(Error::Topology);
    }
    // Use the selected GPU route for its bus; no config writes during discovery.
    for device in 0..32 {
        for function in 0..8 {
            let bdf = Bdf {
                bus: gpu.bus,
                device,
                function,
            };
            let route = Device::Bus(bdf);
            let id = io.config_read(route, 0);
            if id == 0 || id == u32::MAX {
                continue;
            }
            if device != gpu.device || id & 0xffff != 0x10de {
                return Err(Error::SharedBus);
            }
            let header = read(io, route, 0x0c)?;
            let class = read(io, route, 8)?;
            if (header >> 16) & 0x7f != 0
                || (function != gpu.function && [1, 6].contains(&(class >> 24)))
            {
                return Err(Error::SharedBus);
            }
        }
    }
    Ok(())
}
pub(crate) fn discover(io: &mut impl Io, expected_id: u32) -> Result<Port, Error> {
    let gpu = io.gpu_bdf();
    if gpu.bus == 0 {
        return Err(Error::NoPort);
    }
    leaf_bus(io, expected_id)?;
    let (_, gpu_type) = capability(io, Device::Gpu)?;
    if gpu_type != 0 {
        return Err(Error::Capability);
    }
    let mut found: Option<Port> = None;
    for root in 0..io.root_count() {
        for bus in 0..gpu.bus {
            for device in 0..32 {
                let mut multi = true;
                for function in 0..8 {
                    if !multi {
                        break;
                    }
                    let bridge = Bridge {
                        root,
                        bdf: Bdf {
                            bus,
                            device,
                            function,
                        },
                    };
                    let route = Device::Port(bridge);
                    let id = io.config_read(route, 0);
                    if id == 0 || id == u32::MAX {
                        if function == 0 {
                            break;
                        }
                        continue;
                    }
                    let header = read(io, route, 0x0c)?;
                    if function == 0 && header & 0x00800000 == 0 {
                        multi = false;
                    }
                    if (header >> 16) & 0x7f != 1 {
                        continue;
                    }
                    let buses = read(io, route, 0x18)?;
                    if (buses >> 8) & 255 != u32::from(gpu.bus) {
                        continue;
                    }
                    if buses & 255 != u32::from(bus) || (buses >> 16) & 255 != u32::from(gpu.bus) {
                        return Err(Error::SharedBus);
                    }
                    if (read(io, route, 8)? >> 16) & 0xffff != 0x0604 {
                        return Err(Error::Topology);
                    }
                    let (port_cap, port_type) = capability(io, route)?;
                    if port_type != 4 && port_type != 6 {
                        return Err(Error::Capability);
                    }
                    let port = Port {
                        bridge,
                        identity: id,
                        port_cap,
                        port_type,
                    };
                    if let Some(old) = found {
                        // Overlapping RootBridgeIo protocols can expose the same port.
                        if old.bridge.bdf != bridge.bdf
                            || old.identity != id
                            || old.port_cap != port_cap
                            || old.port_type != port_type
                        {
                            return Err(Error::Topology);
                        }
                    } else {
                        found = Some(port);
                    }
                }
            }
        }
    }
    found.ok_or(Error::NoPort)
}
