#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
# Adapted from cat3399/cmp40hx-display-unlock 4312b98. See LICENSE.
"""
Read-only Windows display diagnostic for CMP 40HX research.
Zero external Python dependencies (uses ctypes -> nvapi64.dll, user32.dll, gdi32.dll).

Checks:
  1. NVAPI physical GPUs, all/connected/active output bitmasks, EDID read, and I2CRead (0xA0)
  2. Windows QueryDisplayConfig (QDC) active paths, target friendlyNameFromEdid /
     friendlyNameForced / edidIdsValid, and exact pixel clock / HSync / VSync signal timings
  3. EnumDisplaySettingsExW available 32bpp resolutions & refresh rates
  4. Direct WDDM D3DKMTGetScanLine live hardware scanline sampling (verifies real CRTC scanout)
"""

import argparse
import ctypes
import sys
import struct
import time


OUTPUT_TECH_NAMES = {
    0: "HD15",
    4: "DVI",
    5: "HDMI",
    10: "DP_EXT",
    11: "DP_EMB",
}


class LUID(ctypes.Structure):
    _fields_ = [("LowPart", ctypes.c_uint32), ("HighPart", ctypes.c_int32)]


class DISPLAYCONFIG_PATH_SOURCE_INFO(ctypes.Structure):
    _fields_ = [
        ("adapterId", LUID),
        ("id", ctypes.c_uint32),
        ("modeInfoIdx", ctypes.c_uint32),
        ("statusFlags", ctypes.c_uint32),
    ]


class DISPLAYCONFIG_RATIONAL(ctypes.Structure):
    _fields_ = [("Numerator", ctypes.c_uint32), ("Denominator", ctypes.c_uint32)]


class DISPLAYCONFIG_PATH_TARGET_INFO(ctypes.Structure):
    _fields_ = [
        ("adapterId", LUID),
        ("id", ctypes.c_uint32),
        ("modeInfoIdx", ctypes.c_uint32),
        ("outputTechnology", ctypes.c_uint32),
        ("rotation", ctypes.c_uint32),
        ("scaling", ctypes.c_uint32),
        ("refreshRate", DISPLAYCONFIG_RATIONAL),
        ("scanLineOrdering", ctypes.c_uint32),
        ("targetAvailable", ctypes.c_int32),
        ("statusFlags", ctypes.c_uint32),
    ]


class DISPLAYCONFIG_PATH_INFO(ctypes.Structure):
    _fields_ = [
        ("sourceInfo", DISPLAYCONFIG_PATH_SOURCE_INFO),
        ("targetInfo", DISPLAYCONFIG_PATH_TARGET_INFO),
        ("flags", ctypes.c_uint32),
    ]


# Exact Windows SDK 64-byte DISPLAYCONFIG_MODE_INFO (16B header + 48B union)
class DISPLAYCONFIG_MODE_INFO(ctypes.Structure):
    _fields_ = [
        ("infoType", ctypes.c_uint32),
        ("id", ctypes.c_uint32),
        ("adapterId", LUID),
        ("raw", ctypes.c_ubyte * 48),
    ]


class DISPLAYCONFIG_DEVICE_INFO_HEADER(ctypes.Structure):
    _fields_ = [
        ("type", ctypes.c_uint32),
        ("size", ctypes.c_uint32),
        ("adapterId", LUID),
        ("id", ctypes.c_uint32),
    ]


class DISPLAYCONFIG_TARGET_DEVICE_NAME(ctypes.Structure):
    _fields_ = [
        ("header", DISPLAYCONFIG_DEVICE_INFO_HEADER),
        ("flags", ctypes.c_uint32),
        ("outputTechnology", ctypes.c_uint32),
        ("edidManufactureId", ctypes.c_uint16),
        ("edidProductCodeId", ctypes.c_uint16),
        ("connectorInstance", ctypes.c_uint32),
        ("monitorFriendlyDeviceName", ctypes.c_wchar * 64),
        ("monitorDevicePath", ctypes.c_wchar * 128),
    ]


class NV_I2C_INFO_V3(ctypes.Structure):
    _fields_ = [
        ("version", ctypes.c_uint32),
        ("displayMask", ctypes.c_uint32),
        ("bIsDDCPort", ctypes.c_ubyte),
        ("i2cDevAddress", ctypes.c_ubyte),
        ("pbI2cRegAddress", ctypes.c_void_p),
        ("regAddrSize", ctypes.c_uint32),
        ("pbData", ctypes.c_void_p),
        ("cbSize", ctypes.c_uint32),
        ("i2cSpeed", ctypes.c_uint32),
        ("i2cSpeedKhz", ctypes.c_uint32),
        ("portId", ctypes.c_ubyte),
        ("bIsPortIdSet", ctypes.c_uint32),
    ]


class DEVMODEW(ctypes.Structure):
    _fields_ = [
        ("dmDeviceName", ctypes.c_wchar * 32),
        ("dmSpecVersion", ctypes.c_uint16), ("dmDriverVersion", ctypes.c_uint16),
        ("dmSize", ctypes.c_uint16), ("dmDriverExtra", ctypes.c_uint16),
        ("dmFields", ctypes.c_uint32),
        ("dmPositionX", ctypes.c_int32), ("dmPositionY", ctypes.c_int32),
        ("dmDisplayOrientation", ctypes.c_uint32), ("dmDisplayFixedOutput", ctypes.c_uint32),
        ("dmColor", ctypes.c_int16), ("dmDuplex", ctypes.c_int16),
        ("dmYResolution", ctypes.c_int16), ("dmTTOption", ctypes.c_int16),
        ("dmCollate", ctypes.c_int16), ("dmFormName", ctypes.c_wchar * 32),
        ("dmLogPixels", ctypes.c_uint16), ("dmBitsPerPel", ctypes.c_uint32),
        ("dmPelsWidth", ctypes.c_uint32), ("dmPelsHeight", ctypes.c_uint32),
        ("dmDisplayFlags", ctypes.c_uint32), ("dmDisplayFrequency", ctypes.c_uint32),
        ("dmICMMethod", ctypes.c_uint32), ("dmICMIntent", ctypes.c_uint32),
        ("dmMediaType", ctypes.c_uint32), ("dmDitherType", ctypes.c_uint32),
        ("dmReserved1", ctypes.c_uint32), ("dmReserved2", ctypes.c_uint32),
        ("dmPanningWidth", ctypes.c_uint32), ("dmPanningHeight", ctypes.c_uint32),
    ]


class D3DKMT_OPENADAPTERFROMLUID(ctypes.Structure):
    _fields_ = [("AdapterLuid", LUID), ("hAdapter", ctypes.c_uint32)]


class D3DKMT_CLOSEADAPTER(ctypes.Structure):
    _fields_ = [("hAdapter", ctypes.c_uint32)]


class D3DKMT_GETSCANLINE(ctypes.Structure):
    _fields_ = [
        ("hAdapter", ctypes.c_uint32),
        ("VidPnSourceId", ctypes.c_uint32),
        ("InVerticalBlank", ctypes.c_uint32),
        ("ScanLine", ctypes.c_uint32),
    ]


def check_headless(fn, gpus, get_name) -> None:
    # NvAPI_GPU_GetAllDisplayIds, count-only query. Disconnected outputs
    # can be listed without attempting to read a monitor's EDID over I2C.
    get_count = fn(0x785210A2, ctypes.c_int, [ctypes.c_void_p, ctypes.c_void_p, ctypes.POINTER(ctypes.c_uint32)])
    if not gpus:
        raise OSError("NVAPI returned no physical GPUs")
    failed = False
    for i, gpu in enumerate(gpus):
        name = ctypes.create_string_buffer(64)
        label = name.value.decode(errors="replace") if get_name(gpu, name) == 0 else "unknown GPU"
        count = ctypes.c_uint32()
        rc = get_count(gpu, None, ctypes.byref(count))
        if rc:
            print(f"  GPU[{i}] {label} | GetAllDisplayIds rc={rc}")
            failed = True
        else:
            print(f"  GPU[{i}] {label} | possible display IDs={count.value}")
    print("Counts include disconnected outputs. A count alone cannot confirm a physical signal.")
    if failed:
        raise OSError("NVAPI could not enumerate outputs on every GPU")


def check_nvapi(headless: bool = False) -> None:
    print("=== NVAPI display inventory ===" if headless else "=== 1. NVAPI Physical GPU / Output / EDID / I2C ===")
    nv = ctypes.WinDLL("nvapi64.dll")
    qi = nv.nvapi_QueryInterface
    qi.argtypes = [ctypes.c_uint32]
    qi.restype = ctypes.c_void_p

    def fn(fid, rt, at):
        address = qi(fid)
        if not address:
            raise OSError(f"NVAPI function {fid:#x} unavailable")
        return ctypes.CFUNCTYPE(rt, *at)(address)

    if fn(0x0150E828, ctypes.c_int, [])() != 0:
        raise OSError("NVAPI initialization failed")
    gpus = (ctypes.c_void_p * 64)()
    cnt = ctypes.c_uint32(0)
    rc = fn(0xE5AC921F, ctypes.c_int, [ctypes.c_void_p, ctypes.POINTER(ctypes.c_uint32)])(gpus, ctypes.byref(cnt))
    if rc or cnt.value > len(gpus):
        raise OSError(f"NVAPI GPU enumeration failed (rc={rc}, count={cnt.value})")

    get_name = fn(0xCEEE8E9F, ctypes.c_int, [ctypes.c_void_p, ctypes.c_char_p])
    if headless:
        check_headless(fn, gpus[:cnt.value], get_name)
        return
    get_all = fn(0x7D554F8E, ctypes.c_int, [ctypes.c_void_p, ctypes.POINTER(ctypes.c_uint32)])
    get_conn = fn(0x1730BFC9, ctypes.c_int, [ctypes.c_void_p, ctypes.POINTER(ctypes.c_uint32)])
    get_act = fn(0xE3E89B6F, ctypes.c_int, [ctypes.c_void_p, ctypes.POINTER(ctypes.c_uint32)])
    get_edid = fn(0x37D32E69, ctypes.c_int, [ctypes.c_void_p, ctypes.c_uint32, ctypes.c_void_p])
    i2c_read = fn(0x2FDE12C5, ctypes.c_int, [ctypes.c_void_p, ctypes.c_void_p])

    for i in range(cnt.value):
        g = gpus[i]
        name = ctypes.create_string_buffer(64)
        get_name(g, name)
        a, c, act = ctypes.c_uint32(0), ctypes.c_uint32(0), ctypes.c_uint32(0)
        get_all(g, ctypes.byref(a))
        get_conn(g, ctypes.byref(c))
        get_act(g, ctypes.byref(act))
        print(f"  GPU[{i}] {name.value.decode(errors='replace')} | allOut=0x{a.value:x} conn=0x{c.value:x} active=0x{act.value:x}")

        for bit in range(32):
            mask = 1 << bit
            if not (a.value & mask):
                continue
            buf = ctypes.create_string_buffer(280)
            ctypes.memmove(buf, ctypes.byref(ctypes.c_uint32((3 << 16) | 272)), 4)
            rce = get_edid(g, mask, buf)
            if rce == 0:
                ed_sz = struct.unpack_from("<I", bytes(buf), 260)[0]
                hdr = bytes(buf[4:20]).hex()
                print(f"    Out 0x{mask:x}: EDID OK (bytes={ed_sz}, hdr={hdr})")
            else:
                print(f"    Out 0x{mask:x}: EDID rc={rce}")
            if c.value & mask:
                reg = (ctypes.c_ubyte * 1)(0)
                data = (ctypes.c_ubyte * 16)()
                info = NV_I2C_INFO_V3()
                info.version = (3 << 16) | ctypes.sizeof(NV_I2C_INFO_V3)
                info.displayMask = mask
                info.bIsDDCPort = 1
                info.i2cDevAddress = 0xA0
                info.pbI2cRegAddress = ctypes.cast(reg, ctypes.c_void_p)
                info.regAddrSize = 1
                info.pbData = ctypes.cast(data, ctypes.c_void_p)
                info.cbSize = 16
                info.i2cSpeed = 0xFFFF
                rci = i2c_read(g, ctypes.byref(info))
                print(f"    Out 0x{mask:x}: NvAPI_I2CRead(0xA0) rc={rci} hdr={bytes(data).hex()}")


def check_qdc_and_scanline() -> None:
    print("\n=== 2. Windows QDC Active Paths & Signal Timings ===")
    user32 = ctypes.WinDLL("user32")
    gdi32 = ctypes.WinDLL("gdi32")

    np = ctypes.c_uint32()
    nm = ctypes.c_uint32()
    if user32.GetDisplayConfigBufferSizes(2, ctypes.byref(np), ctypes.byref(nm)):
        raise OSError("Could not count active display paths")
    paths = (DISPLAYCONFIG_PATH_INFO * np.value)()
    modes = (DISPLAYCONFIG_MODE_INFO * nm.value)()
    if user32.QueryDisplayConfig(2, ctypes.byref(np), paths, ctypes.byref(nm), modes, None):
        raise OSError("Could not read active display paths. Retry after the display settles.")

    for idx in range(np.value):
        p = paths[idx]
        if max(p.sourceInfo.modeInfoIdx, p.targetInfo.modeInfoIdx) >= nm.value:
            print(f"  Path[{idx}] timing details unavailable")
            continue
        sm = modes[p.sourceInfo.modeInfoIdx]
        sw, sh = struct.unpack_from("<II", bytes(sm.raw), 0)
        tm = modes[p.targetInfo.modeInfoIdx]
        pclk, hs_n, hs_d, vs_n, vs_d, aw, ah, tw, th = struct.unpack_from("<QIIIIIIII", bytes(tm.raw), 0)

        tn = DISPLAYCONFIG_TARGET_DEVICE_NAME()
        tn.header.type = 2
        tn.header.size = ctypes.sizeof(DISPLAYCONFIG_TARGET_DEVICE_NAME)
        tn.header.adapterId = p.targetInfo.adapterId
        tn.header.id = p.targetInfo.id
        user32.DisplayConfigGetDeviceInfo(ctypes.byref(tn))

        tech_str = OUTPUT_TECH_NAMES.get(p.targetInfo.outputTechnology, str(p.targetInfo.outputTechnology))
        print(
            f"  Path[{idx}] LUID={p.sourceInfo.adapterId.LowPart:08x}:{p.sourceInfo.adapterId.HighPart} "
            f"src={p.sourceInfo.id} tgt=0x{p.targetInfo.id:x} tech={p.targetInfo.outputTechnology}({tech_str})"
        )
        print(
            f"    Monitor: name=\"{tn.monitorFriendlyDeviceName}\" fromEdid={tn.flags & 1} "
            f"forced={(tn.flags >> 1) & 1} edidValid={(tn.flags >> 2) & 1} "
            f"mfg=0x{tn.edidManufactureId:04x} prod=0x{tn.edidProductCodeId:04x}"
        )
        hs_khz = (hs_n / hs_d / 1000.0) if hs_d else 0.0
        vs_hz = (vs_n / vs_d) if vs_d else 0.0
        print(
            f"    Source : {sw}x{sh} -> Target: active={aw}x{ah} total={tw}x{th} "
            f"pclk={pclk/1e6:.3f} MHz hSync={hs_khz:.3f} kHz vSync={vs_hz:.3f} Hz"
        )

        # Sample hardware scanline via D3DKMTGetScanLine
        oa = D3DKMT_OPENADAPTERFROMLUID(AdapterLuid=p.sourceInfo.adapterId, hAdapter=0)
        if gdi32.D3DKMTOpenAdapterFromLuid(ctypes.byref(oa)) == 0:
            try:
                gs = D3DKMT_GETSCANLINE(hAdapter=oa.hAdapter, VidPnSourceId=p.sourceInfo.id)
                samples = []
                vblanks = 0
                t0 = time.perf_counter()
                for _ in range(48):
                    if gdi32.D3DKMTGetScanLine(ctypes.byref(gs)) == 0:
                        if gs.InVerticalBlank:
                            vblanks += 1
                            samples.append("VB")
                        else:
                            samples.append(str(gs.ScanLine))
                    time.sleep(0.001)
                dt_ms = (time.perf_counter() - t0) * 1000.0
                unique_lines = len({s for s in samples if s != "VB"})
                print(
                    f"    ScanLine (48 samples over {dt_ms:.1f}ms): unique={unique_lines}, vblanks={vblanks}, "
                    f"head=[{', '.join(samples[:12])}]"
                )
            finally:
                ca = D3DKMT_CLOSEADAPTER(hAdapter=oa.hAdapter)
                gdi32.D3DKMTCloseAdapter(ctypes.byref(ca))


def check_modes() -> None:
    print("\n=== 3. Primary Display Available 32bpp Modes ===")
    user32 = ctypes.WinDLL("user32")
    dm = DEVMODEW()
    dm.dmSize = ctypes.sizeof(DEVMODEW)
    user32.EnumDisplaySettingsExW(None, -1, ctypes.byref(dm), 0)
    print(f"  Current Desktop: {dm.dmPelsWidth}x{dm.dmPelsHeight} @{dm.dmDisplayFrequency}Hz ({dm.dmBitsPerPel}bpp)")

    modes = {}
    i = 0
    while user32.EnumDisplaySettingsExW(None, i, ctypes.byref(dm), 0):
        if dm.dmBitsPerPel == 32:
            modes.setdefault((dm.dmPelsWidth, dm.dmPelsHeight), set()).add(dm.dmDisplayFrequency)
        i += 1
    for (w, h) in sorted(modes.keys(), reverse=True)[:12]:
        hzs = sorted(modes[(w, h)], reverse=True)
        print(f"  {w}x{h}: {hzs} Hz")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description="Inspect NVIDIA display outputs on Windows.")
    parser.add_argument("--headless", action="store_true", help="Count possible display IDs per GPU without a monitor or EDID queries.")
    args = parser.parse_args()
    if sys.platform != "win32" or ctypes.sizeof(ctypes.c_void_p) != 8:
        sys.exit("Run with 64-bit Python on Windows.")
    if args.headless:
        try:
            check_nvapi(headless=True)
        except (OSError, AttributeError) as exc:
            sys.exit(str(exc))
        sys.exit(0)
    for check in (check_nvapi, check_qdc_and_scanline, check_modes):
        try:
            check()
        except (OSError, AttributeError) as exc:
            print(f"{check.__name__}: {exc}")
