// SPDX-License-Identifier: MIT
//! Parse bounded UTF-16LE load options before GPU mutation.
use crate::image::protocol;
use cmp40_efi_core::options::UnlockOptions;
use uefi::{boot, proto::loaded_image::LoadedImage, Status};
#[cfg(feature = "unlock")]
use uefi::{
    cstr16,
    proto::media::{
        file::{File, FileAttribute, FileMode},
        fs::SimpleFileSystem,
    },
};

#[cfg(feature = "unlock")]
pub fn rebar_requested() -> bool {
    let Ok(image) = protocol::<LoadedImage>(boot::image_handle()) else {
        return false;
    };
    let policy = (|| {
        let volume = image.device().ok_or(Status::NOT_FOUND)?;
        let mut fs = protocol::<SimpleFileSystem>(volume)?;
        let mut root = fs.open_volume().map_err(|e| e.status())?;
        let mut file = root
            .open(
                cstr16!("\\EFI\\40HX\\REBAR.CFG"),
                FileMode::Read,
                FileAttribute::empty(),
            )
            .map_err(|e| e.status())?
            .into_regular_file()
            .ok_or(Status::UNSUPPORTED)?;
        let mut data = [0; 64];
        let bytes = file.read(&mut data).map_err(|e| e.status())?;
        if bytes > data.len() {
            return Err(Status::DEVICE_ERROR);
        }
        let parsed = cmp40_efi_core::rebar::file_policy(&data[..bytes]);
        let mut extra = [0; 1];
        if parsed.is_some() && file.read(&mut extra).map_err(|e| e.status())? != 0 {
            return Ok(None);
        }
        Ok::<_, Status>(parsed)
    })();
    let file_enabled = matches!(policy, Ok(Some(true)));
    let enabled = cmp40_efi_core::rebar::requested(
        image.load_options_as_bytes().unwrap_or(&[]),
        file_enabled,
    );
    crate::cprintln!(
        "CMPUNLOCKER-REBAR: POLICY file={:?} requested={}",
        policy,
        enabled
    );
    enabled
}

#[cfg(feature = "unlock")]
pub fn gen3_requested() -> bool {
    let Ok(image) = protocol::<LoadedImage>(boot::image_handle()) else {
        return false;
    };
    let policy = (|| {
        let volume = image.device().ok_or(Status::NOT_FOUND)?;
        let mut fs = protocol::<SimpleFileSystem>(volume)?;
        let mut root = fs.open_volume().map_err(|e| e.status())?;
        let mut file = root
            .open(
                cstr16!("\\EFI\\40HX\\GEN3.CFG"),
                FileMode::Read,
                FileAttribute::empty(),
            )
            .map_err(|e| e.status())?
            .into_regular_file()
            .ok_or(Status::UNSUPPORTED)?;
        let mut data = [0; 64];
        let bytes = file.read(&mut data).map_err(|e| e.status())?;
        if bytes > data.len() {
            return Err(Status::DEVICE_ERROR);
        }
        let parsed = cmp40_efi_core::gen3::file_policy(&data[..bytes]);
        let mut extra = [0; 1];
        if parsed.is_some() && file.read(&mut extra).map_err(|e| e.status())? != 0 {
            return Ok(None);
        }
        Ok::<_, Status>(parsed)
    })();
    let file_policy = policy.ok().flatten();
    let enabled =
        cmp40_efi_core::gen3::requested(image.load_options_as_bytes().unwrap_or(&[]), file_policy);
    crate::cprintln!(
        "CMPUNLOCKER-GEN3: POLICY file={:?} requested={}",
        policy,
        enabled
    );
    enabled
}

#[cfg(feature = "unlock")]
pub fn devid_swap_requested() -> bool {
    let Ok(image) = protocol::<LoadedImage>(boot::image_handle()) else {
        return false;
    };
    let policy = (|| {
        let volume = image.device().ok_or(Status::NOT_FOUND)?;
        let mut fs = protocol::<SimpleFileSystem>(volume)?;
        let mut root = fs.open_volume().map_err(|e| e.status())?;
        let mut file = root
            .open(
                cstr16!("\\EFI\\40HX\\DEVID.CFG"),
                FileMode::Read,
                FileAttribute::empty(),
            )
            .map_err(|e| e.status())?
            .into_regular_file()
            .ok_or(Status::UNSUPPORTED)?;
        let mut data = [0; 64];
        let bytes = file.read(&mut data).map_err(|e| e.status())?;
        if bytes > data.len() {
            return Err(Status::DEVICE_ERROR);
        }
        let parsed = cmp40_efi_core::gen3::devid_file_policy(&data[..bytes]);
        let mut extra = [0; 1];
        if parsed.is_some() && file.read(&mut extra).map_err(|e| e.status())? != 0 {
            return Ok(None);
        }
        Ok::<_, Status>(parsed)
    })();
    let file_policy = policy.ok().flatten();
    let enabled = cmp40_efi_core::gen3::devid_swap_requested(
        image.load_options_as_bytes().unwrap_or(&[]),
        file_policy,
    );
    crate::cprintln!(
        "CMPUNLOCKER-DEVID: POLICY file={:?} requested={}",
        policy,
        enabled
    );
    enabled
}

pub fn options() -> Result<UnlockOptions, Status> {
    let image = protocol::<LoadedImage>(boot::image_handle())?;
    UnlockOptions::parse(image.load_options_as_bytes().unwrap_or(&[]))
        .map_err(|_| Status::INVALID_PARAMETER)
}
