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
pub fn no_log_requested(options: UnlockOptions) -> bool {
    if options.no_log {
        return true;
    }
    let policy = protocol::<LoadedImage>(boot::image_handle()).and_then(|image| {
        read_policy(
            &image,
            cstr16!("\\EFI\\40HX\\NOLOG.CFG"),
            cmp40_efi_core::options::no_log_file_policy,
        )
    });
    // A damaged policy or an I/O error must not silently resume ESP writes.
    let disabled = !matches!(policy, Err(Status::NOT_FOUND) | Ok(Some(false)));
    crate::cprintln!(
        "CMPUNLOCKER-NOLOG: POLICY file={:?} disabled={}",
        policy,
        disabled
    );
    disabled
}

#[cfg(feature = "unlock")]
pub fn rebar_requested() -> bool {
    let Ok(image) = protocol::<LoadedImage>(boot::image_handle()) else {
        return false;
    };
    let policy = read_policy(
        &image,
        cstr16!("\\EFI\\40HX\\REBAR.CFG"),
        cmp40_efi_core::rebar::file_policy,
    );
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
fn read_policy<T>(
    image: &LoadedImage,
    path: &uefi::CStr16,
    parse: fn(&[u8]) -> Option<T>,
) -> Result<Option<T>, Status> {
    let volume = image.device().ok_or(Status::NOT_FOUND)?;
    let mut fs = protocol::<SimpleFileSystem>(volume)?;
    let mut root = fs.open_volume().map_err(|e| e.status())?;
    let mut file = root
        .open(path, FileMode::Read, FileAttribute::empty())
        .map_err(|e| e.status())?
        .into_regular_file()
        .ok_or(Status::UNSUPPORTED)?;
    let mut data = [0; 64];
    let bytes = file.read(&mut data).map_err(|e| e.status())?;
    if bytes > data.len() {
        return Err(Status::DEVICE_ERROR);
    }
    let parsed = parse(&data[..bytes]);
    let mut extra = [0; 1];
    if parsed.is_some() && file.read(&mut extra).map_err(|e| e.status())? != 0 {
        return Ok(None);
    }
    Ok(parsed)
}

#[cfg(feature = "unlock")]
pub fn devid_swap_requested() -> bool {
    let Ok(image) = protocol::<LoadedImage>(boot::image_handle()) else {
        return false;
    };
    let policy = read_policy(
        &image,
        cstr16!("\\EFI\\40HX\\DEVID.CFG"),
        cmp40_efi_core::fuse::devid_file_policy,
    );
    let file_policy = policy.ok().flatten();
    let enabled = cmp40_efi_core::fuse::devid_swap_requested(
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

#[cfg(feature = "unlock")]
pub fn display_requested(swap: bool) -> cmp40_efi_core::fuse::Profile {
    use cmp40_efi_core::fuse::{self, Profile};
    let Ok(image) = protocol::<LoadedImage>(boot::image_handle()) else {
        return Profile::Standard;
    };
    let policy = read_policy(
        &image,
        cstr16!("\\EFI\\40HX\\DISPLAY.CFG"),
        fuse::display_policy,
    );
    let profile = fuse::display_profile(
        image.load_options_as_bytes().unwrap_or(&[]),
        policy.ok().flatten(),
        swap,
    );
    crate::cprintln!(
        "CMPUNLOCKER-DISPLAY: POLICY file={:?} requested={} swap={} profile={:?}",
        policy.map(|file| file.map(|p| p != Profile::Standard)),
        profile != Profile::Standard,
        swap,
        profile
    );
    profile
}

#[cfg(feature = "unlock")]
fn audio_file_policy(bytes: &[u8]) -> Option<bool> {
    match bytes {
        b"CMP40HX_AUDIO_V1=1\n" => Some(true),
        b"CMP40HX_AUDIO_V1=0\n" => Some(false),
        _ => None,
    }
}

/// True when `\EFI\40HX\AUDIO.CFG` opts in (`CMP40HX_AUDIO_V1=1`).
/// Default off. `--no-audio` on the load options overrides an enabling file.
#[cfg(feature = "unlock")]
pub fn audio_requested() -> bool {
    let Ok(image) = protocol::<LoadedImage>(boot::image_handle()) else {
        return false;
    };
    let policy = read_policy(&image, cstr16!("\\EFI\\40HX\\AUDIO.CFG"), audio_file_policy);
    let file_enabled = matches!(policy, Ok(Some(true)));
    let options = image.load_options_as_bytes().unwrap_or(&[]);
    let enabled = file_enabled && !cmp40_efi_core::options::has_load_option(options, "--no-audio");
    crate::cprintln!(
        "CMPUNLOCKER-AUDIO: POLICY file={:?} requested={}",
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
