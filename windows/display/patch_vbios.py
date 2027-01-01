#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
# Adapted from cat3399/cmp40hx-display-unlock 4312b98. See LICENSE.
# J1 DP++ data from caot60002/cmp40hx-dpplus v1.2.1 (7a82b69). See LICENSE.
"""Prepare a software VBIOS override for ASUS CG161P REV. 2.00. Never flash this image."""

import argparse
import hashlib
import struct
import sys
from pathlib import Path

FULL_DUMP_LEN = 0xFFA00
EXPECTED_LEN = 0x4FE00  # 327,168 bytes
RTX2070_OPTROM_LEN = 0x50200  # 328,192 bytes
RTX2070_FULL_SHA256 = "ad8495fd3b7589627e8a16d4308381ef3f9b045314cf6e2007db419ec1e24e3b"
RTX2070_OPTROM_SHA256 = "a8285770f7596da6aa0aa517580e2ed4a563fa44024852f6d24dbe468741ca8a"
RTX2070_DISPLAY_SHA256 = "4be920583b1e8b65fb6221968c264bc7458341a24dd65b9a50bf0a561107ee74"
RTX2070_SEGMENTS = [
    ("ROM[0]", 0x00000, 0x0F400),
    ("ROM[1]", 0x0F400, 0x20200),
]
# Keep the retail connector numbering and routing. J5 uses I2C3 and HPD_A.
# J1 already has the V19 level tables and a separate DP++ TMDS entry.
RTX2070_DISPLAY_EDITS = (
    (0x53D9, "324f040130006204", "324f040110000200", "J5 DCB[7] single-link HDMI"),
    (0x55AC, "31140000", "61140000", "J5 connector[4] HDMI-A"),
    (0x6128, "01", "00", "J1 DP_INFO target[3] level table"),
)
EXPECTED_STOCK_SHA256 = "980b52f4220b63acab1f8d34ef018157c16a293402711a6a98cebf215ea9a7b4"
EXPECTED_V17_SHA256 = "6cf7c283cc58fcd564076a9f3056d0814d0e6f75c3431ab71ff6cd76ff32643a"
EXPECTED_V19_SHA256 = "dfe7ed94af32ba160c79ca43cbbfd66d9cb77dbb5741d1772b27299b0f838e84"

OUTPUT_DIGESTS = {
    "v19": EXPECTED_V19_SHA256,
    "v17": EXPECTED_V17_SHA256,
    "v16": "15c774977fb433c501ce1b4a8f67ad6fba7c8b03d62c25fcf1b2afdc123968c3",
}

# Each stock Option ROM has its own set of known outputs. The second pair
# was reported in #51. The VBIOS version alone cannot identify the image.
OUTPUTS_BY_STOCK = {
    EXPECTED_STOCK_SHA256: OUTPUT_DIGESTS,
    "da1bf8b337ccf3a45228dd22b2e6576adf3940f598bf2c9acf191c53acfb5981": {
        "v19": "b295b4acd7bfca82d3da5f86e55f896d4733e609009b1d0aa371d856c5355aec",
    },
}

# Key each DP++ variant by the verified V19 from which it is derived.
DPPLUS_BY_V19 = {
    EXPECTED_V19_SHA256: "8664544fdca8c0f7212a1a8a8cbef1bbb3e93b5a46b99ae410ea3ca595e6e4d9",
    "b295b4acd7bfca82d3da5f86e55f896d4733e609009b1d0aa371d856c5355aec":
        "468425115652b02dbedd3ffeee053b74351da4e2fd4f9ec3e709f058946e2ad7",
}

DPPLUS_EDITS = (
    (0x53EF, "0f00000000000000", "620f000220006204"),
    (0x5929, "3a", "33"),
    (0x594A, "3a", "33"),
    (0x5968, "3d3e3f3a", "3f3f3f33"),
    (0x5975, "05050505", "0a0a0a00"),
    (0x5989, "3d3e3f3a", "3f3f3f33"),
    (0x5996, "05050505", "0a0a0a00"),
    (0x59B7, "40", "20"),
)

ROM_SEGMENTS = [
    ("ROM[0]", 0x00000, 0x0F400),
    ("ROM[1]", 0x0F400, 0x20400),
    ("ROM[2]", 0x20400, 0x2BA00),
    ("ROM[3]", 0x2BA00, 0x4E200),
    ("ROM[4]", 0x4E200, 0x4FE00),
]

# Stock CMP 40HX gutted DP_INFO LEVELS placeholder table (0x6834..0x68AC, 120 bytes)
STOCK_DP_LEVELS_HEX = (
    "140022190a331e14442b28661e0033250f442f21662800443214663c0066"
    "140022190a331e14442b28661e0033250f442f21662800443214663c0066"
    "140022190a331e14442b28661e0033250f442f21662800443214663c0066"
    "0f00221609331d0e44271266170033210944270e661f0044270966270066"
)

# Calibrated TU106 DisplayPort voltage-swing / pre-emphasis LEVELS table (120 bytes)
TU106_DP_LEVELS_HEX = (
    "1501021b0b032116042b29061e0103230e042d1e06280104301306350106"
    "1400021909031f13042924061d0003220c042919062600042d1006330006"
    "0b00020f0603130e041818040e0002120703160f04120003160904170004"
    "0f0022170a331e0f44271266170033210944270e661f0144270866270066"
)


def encode_ps6(nom_mhz: int, min_mhz: int, max_mhz: int) -> bytes:
    if not all(0 <= value <= 0x3FFF for value in (nom_mhz, min_mhz, max_mhz)):
        raise ValueError("Clock value out of range")
    packed = (min_mhz & 0x3FFF) | ((max_mhz & 0x3FFF) << 14)
    return struct.pack("<HI", nom_mhz, packed)


def fix_sum8(raw: bytearray, start: int, end: int) -> None:
    s = sum(raw[start : end - 1]) & 0xFF
    raw[end - 1] = (256 - s) & 0xFF


def patch_block(raw: bytearray, off: int, old_hex: str, new_hex: str, label: str) -> None:
    old_b = bytes.fromhex(old_hex)
    new_b = bytes.fromhex(new_hex)
    if len(old_b) != len(new_b):
        raise ValueError(f"[{label}] Block size mismatch")
    if bytes(raw[off : off + len(old_b)]) != old_b:
        raise ValueError(
            f"[{label}] Mismatch at 0x{off:05x}: got {raw[off:off+len(old_b)].hex()}, expected {old_hex}"
        )
    raw[off : off + len(new_b)] = new_b


def _stock_and_outputs(data: bytes) -> tuple[bytes, dict[str, str]]:
    # The full dump layout contains two identical, sector-aligned Option ROMs.
    if len(data) == FULL_DUMP_LEN:
        primary = data[0x28600 : 0x28600 + EXPECTED_LEN]
        if primary != data[0xA1600 : 0xA1600 + EXPECTED_LEN]:
            raise ValueError("The two Option ROM copies differ")
        data = primary
    if len(data) != EXPECTED_LEN:
        raise ValueError("Expected a 327168-byte ASUS CMP 40HX Option ROM or a 1047040-byte full dump")
    digest = hashlib.sha256(data).hexdigest()
    if digest not in OUTPUTS_BY_STOCK:
        raise ValueError(f"Unsupported stock ASUS CMP 40HX Option ROM (SHA256={digest})")
    return data, OUTPUTS_BY_STOCK[digest]


def stock_image(data: bytes) -> bytes:
    return _stock_and_outputs(data)[0]


def dpplus_image(v19: bytes) -> bytearray:
    expected = DPPLUS_BY_V19.get(hashlib.sha256(v19).hexdigest())
    if len(v19) != EXPECTED_LEN or expected is None:
        raise ValueError("J1 DP++ requires a known ASUS V19 image")
    raw = bytearray(v19)
    for offset, before, after in DPPLUS_EDITS:
        patch_block(raw, offset, before, after, "J1 DP++")
    _, start, end = ROM_SEGMENTS[0]
    fix_sum8(raw, start, end)
    for name, start, end in ROM_SEGMENTS:
        if sum(raw[start:end]) & 0xff:
            raise ValueError(f"Invalid {name} checksum after J1 DP++ edits")
    if hashlib.sha256(raw).hexdigest() != expected:
        raise ValueError("Unexpected J1 DP++ digest")
    return raw


def extract_rtx2070_optrom(data: bytes) -> bytes:
    """Extract and verify the unmodified ASUS DUAL-RTX2070-O8G-EVO-V2-D2IS Option ROM.

    Accepts either the full 1,047,040-byte TechPowerUp ROM (222744.rom) or an
    already-extracted 328,192-byte Option ROM. Never modifies any bytes.
    """
    if len(data) == FULL_DUMP_LEN:
        full_digest = hashlib.sha256(data).hexdigest()
        if full_digest != RTX2070_FULL_SHA256:
            raise ValueError(
                f"Unsupported retail RTX 2070 full ROM (SHA256={full_digest}, "
                f"expected ASUS DUAL-RTX2070-O8G-EVO-V2-D2IS 222744.rom)"
            )
        primary = data[0x28600 : 0x28600 + RTX2070_OPTROM_LEN]
        if primary != data[0xA1600 : 0xA1600 + RTX2070_OPTROM_LEN]:
            raise ValueError("The two RTX 2070 Option ROM copies differ")
        data = primary
    if len(data) != RTX2070_OPTROM_LEN:
        raise ValueError(
            "Expected the 1047040-byte ASUS DUAL-RTX2070-O8G-EVO-V2-D2IS ROM "
            "(222744.rom) or its 328192-byte Option ROM"
        )
    if data[0:2] != b"\x55\xaa":
        raise ValueError("Missing 0x55AA Option ROM signature")
    pcir = struct.unpack_from("<H", data, 0x18)[0]
    if data[pcir : pcir + 4] != b"PCIR":
        raise ValueError("Missing PCIR header")
    vid, did = struct.unpack_from("<HH", data, pcir + 4)
    if (vid, did) != (0x10DE, 0x1F07):
        raise ValueError(f"Unexpected PCI {vid:04X}:{did:04X} (expected 10DE:1F07 RTX 2070)")
    for name, s, e in RTX2070_SEGMENTS:
        c = sum(data[s:e]) & 0xFF
        if c != 0:
            raise RuntimeError(f"RTX 2070 {name} checksum verification failed (sum8=0x{c:02x})")
    digest = hashlib.sha256(data).hexdigest()
    if digest != RTX2070_OPTROM_SHA256:
        raise ValueError(f"Unsupported RTX 2070 Option ROM (SHA256={digest})")
    return bytes(data)


def rtx2070_image(data: bytes) -> bytearray:
    """Prepare the J5 HDMI-A and J1 DP software override for the verified ASUS ROM."""
    if len(data) == RTX2070_OPTROM_LEN and hashlib.sha256(data).hexdigest() == RTX2070_DISPLAY_SHA256:
        return bytearray(data)
    image = bytearray(extract_rtx2070_optrom(data))
    for offset, before, after, label in RTX2070_DISPLAY_EDITS:
        patch_block(image, offset, before, after, label)
    _, start, end = RTX2070_SEGMENTS[0]
    fix_sum8(image, start, end)
    if hashlib.sha256(image).hexdigest() != RTX2070_DISPLAY_SHA256:
        raise ValueError("Unexpected RTX 2070 display image SHA-256")
    return image


def patch_vbios(stock_bytes: bytes, profile: str = "v19") -> bytearray:
    if profile == "rtx2070":
        return rtx2070_image(stock_bytes)
    if profile == "dpplus":
        return dpplus_image(patch_vbios(stock_bytes))
    if profile not in ("v16", "v17", "v19"):
        raise ValueError(f"Unsupported profile: {profile}")

    stock, outputs = _stock_and_outputs(stock_bytes)
    if profile not in outputs:
        raise ValueError(f"Unsupported profile for this stock Option ROM: {profile}")
    raw = bytearray(stock)
    if raw[0:2] != b"\x55\xaa":
        raise ValueError("Missing 0x55AA Option ROM signature")
    pcir = struct.unpack_from("<H", raw, 0x18)[0]
    if raw[pcir : pcir + 4] != b"PCIR":
        raise ValueError("Missing PCIR header")
    vid, did = struct.unpack_from("<HH", raw, pcir + 4)
    if (vid, did) != (0x10DE, 0x1F0B):
        raise ValueError(f"Refusing to patch PCI {vid:04X}:{did:04X} (expected 10DE:1F0B CMP 40HX)")

    for offset, expected, replacement, label in profile_edits(profile):
        if expected and replacement:
            patch_block(raw, offset, expected.hex(), replacement.hex(), label)
        elif expected:
            if raw[offset : offset + len(expected)] != expected:
                raise ValueError(f"[{label}] Signature mismatch at 0x{offset:05x}")
        else:
            raw[offset : offset + len(replacement)] = replacement

    # Recompute checksums for modified segments
    fix_sum8(raw, 0x00000, 0x0F400)
    fix_sum8(raw, 0x20400, 0x2BA00)
    fix_sum8(raw, 0x2BA00, 0x4E200)

    for name, s, e in ROM_SEGMENTS:
        c = sum(raw[s:e]) & 0xFF
        if c != 0:
            raise RuntimeError(f"{name} checksum verification failed (sum8=0x{c:02x})")

    if hashlib.sha256(raw).hexdigest() != outputs[profile]:
        raise ValueError(f"Unexpected {profile} digest, refusing to write output")
    return raw


def profile_edits(profile: str):
    """Yield (offset, expected bytes, replacement bytes, label) for both clients.

    An empty expected block denotes an unconditional write within a pinned ROM.
    An empty replacement denotes a signature check without a write.
    """
    # -------------------------------------------------------------------------
    # 1. BIT Display Script Root Pointers (ROM[0])
    # -------------------------------------------------------------------------
    yield 0x5231, bytes.fromhex("200d04"), b"", "BIT d"
    yield 0x4F35, bytes.fromhex("220502"), b"", "BIT U"
    yield 0x6819, bytes.fromhex("420d02"), b"", "Display scripting"
    yield 0x03CC, b"", struct.pack("<H", 0x5231), "BIT d"
    yield 0x03CE, b"", bytes.fromhex("354f000000"), "BIT U"
    yield 0x03E1, b"", struct.pack("<H", 0x6819), "Display scripting"

    # -------------------------------------------------------------------------
    # 2. GPIO v4.1 HPD Entries (ROM[0] @ 0x4BAA)
    # -------------------------------------------------------------------------
    gpio_checks = [
        (0x4C04, "0eff0041ef00", "0e070041bf01"),  # GPIO[14] HOTPLUG_A -> J5 DVI-D (IFP_AB)
        (0x4C16, "11ff0044ef00", "11520044bf01"),  # GPIO[17] HOTPLUG_D -> J1 DP (IFP_D)
        (0x4C1C, "12ff0045bf01", "125e0045bf01"),  # GPIO[18] HOTPLUG_E -> IFP_E
        (0x4C52, "1bff0043ef00", "1b510043bf01"),  # GPIO[27] HOTPLUG_C -> IFP_C
    ]
    for off, old_hex, new_hex in gpio_checks:
        yield off, bytes.fromhex(old_hex), bytes.fromhex(new_hex), "GPIO"

    # -------------------------------------------------------------------------
    # 3. DCB 4.1 (@ 0x53AC) & Connector Table (@ 0x55C5)
    #    DCB[0] / Conn[0] = J1 Pure Native DP (IFP_D / AUX3 / GPIO[17])
    #    DCB[3] / Conn[3] = J5 physical port (IFP_A / I2C3 / GPIO[14])
    #      - v17 / v19: Single-Link A HDMI-A (w1=0x00020010, Conn=0x00001361)
    #      - v16      : Pure Single-Link A DVI-D (w1=0x00000010, Conn=0x00001331)
    # -------------------------------------------------------------------------
    pure_dvid = profile == "v16"
    j5_w1 = 0x00000010 if pure_dvid else 0x00020010
    j5_conn = 0x00001331 if pure_dvid else 0x00001361

    yield 0x53AE, b"", b"\x10", "DCB count"
    dcb_entries = [
        (0x02800F66, 0x04600020),  # DCB[0]: Native DP on IFP_D (J1, or=2, i2c=6/AUX3, conn=0)
        (0x02011F52, 0x00020010),  # DCB[1]: HDMI TMDS on IFP_C (or=2, i2c=5/AUX2, conn=1)
        (0x04822F76, 0x04600010),  # DCB[2]: Native DP on IFP_E (or=4, i2c=7/AUX4, conn=2)
        (0x01033F32, j5_w1),       # DCB[3]: J5 on IFP_A (or=1, i2c=3/AUX0, conn=3)
    ]
    for i in range(16):
        w0, w1 = dcb_entries[i] if i < len(dcb_entries) else (0x0000000F, 0x00000000)
        yield 0x53CF + i * 8, b"", struct.pack("<II", w0, w1), "DCB"

    yield 0x55C7, b"", b"\x10", "Connector count"
    connectors = [
        0x00020046,  # Conn[0]: DP_EXT, loc=0, HPD_D (GPIO[17])
        0x00010161,  # Conn[1]: HDMI_A, loc=1, HPD_C (GPIO[27])
        0x01000246,  # Conn[2]: DP_EXT, loc=2, HPD_E (GPIO[18])
        j5_conn,     # Conn[3]: J5 (HDMI-A or DVI-D), loc=3, HPD_A (GPIO[14])
    ]
    for i, cw in enumerate(connectors):
        yield 0x55CA + i * 4, b"", struct.pack("<I", cw), "Connector"

    # -------------------------------------------------------------------------
    # 4. BIT 'U' TMDS SOR_PLL0/2/4, subA (0x61c138), IED[0] Drive/PADCTL,
    #    and SOR_SEQ_INST[0..15] (TU106 standard values, fixing gutted mining ROM)
    # -------------------------------------------------------------------------
    tmds_pll_patches = [
        # sub_0MHz (0x52c5): SOR_PLL0, SOR_PLL4, SOR_PLL2
        (0x52D0, 0x00, 0x05), (0x52D1, 0x01, 0x05),  # 0x61c00c: 01000000 -> 05050000
        (0x52E2, 0x00, 0x58),                        # 0x61c1b8: 00000500 -> 58000500
        (0x52E9, 0x01, 0x00),                        # 0x61c014: 00020001 -> 00020000
        # sub_65MHz (0x52f8)
        (0x5303, 0x00, 0x05), (0x5304, 0x01, 0x05),  # 0x61c00c -> 05050000
        (0x5315, 0x00, 0x48),                        # 0x61c1b8 -> 48000500
        (0x531C, 0x01, 0x00),                        # 0x61c014 -> 00020000
        # sub_165MHz (0x532b)
        (0x5336, 0x00, 0x05), (0x5337, 0x01, 0x05),  # 0x61c00c -> 05050000
        (0x5348, 0x00, 0x38),                        # 0x61c1b8 -> 38000500
        (0x534F, 0x01, 0x00),                        # 0x61c014 -> 00020000
        # sub_340MHz (0x535e)
        (0x5368, 0x00, 0x03), (0x5369, 0x00, 0x05), (0x536A, 0x01, 0x03),  # 0x61c00c -> 03050300
        (0x537B, 0x00, 0x38),                        # 0x61c1b8 -> 38000500
        (0x5382, 0x01, 0x00),                        # 0x61c014 -> 00020000
        # subA (0x5391): 0x61c138 mask=fffff00c data=0x00000442
        (0x5396, 0xFC, 0x0C), (0x5397, 0xFF, 0xF0),
        (0x539A, 0x01, 0x42), (0x539B, 0x00, 0x04),
    ]
    for off, old, new in tmds_pll_patches:
        yield off, bytes([old]), bytes([new]), "TMDS_PLL"

    ied0_drive_patches = [
        # 0..65 MHz & 65..165 MHz: TXC drive current 0x3a -> 0x33
        (0x563F, 0x3A, 0x33), (0x564D, 0x3A, 0x33),
        (0x5677, 0x3A, 0x33), (0x5685, 0x3A, 0x33),
        # 165..340 MHz: drive current & pre-emphasis
        (0x56AE, 0x3F, 0x33), (0x56B7, 0x3F, 0x33),
        (0x56BD, 0x0A, 0x0F), (0x56BE, 0x0A, 0x0F), (0x56BF, 0x0A, 0x0F), (0x56C0, 0x0A, 0x00),
        (0x56C6, 0x0A, 0x0F), (0x56C7, 0x0A, 0x0F), (0x56C8, 0x0A, 0x0F), (0x56C9, 0x0A, 0x00),
        # >340 MHz (HDMI 2.0b 4K60 band!): drive current & pre-emphasis
        (0x56DA, 0x3D, 0x3F), (0x56DB, 0x3E, 0x3F), (0x56DD, 0x3A, 0x33),
        (0x56E7, 0x05, 0x03), (0x56E8, 0x05, 0x03), (0x56E9, 0x05, 0x03), (0x56EA, 0x05, 0x00),
        # sub_56fe PADCTL 0x61c130 / 0x61c1b0 TX_PU 0x4000 -> 0x2000
        (0x5708, 0x40, 0x20), (0x5715, 0x40, 0x20),
    ]
    for off, old, new in ied0_drive_patches:
        yield off, bytes([old]), bytes([new]), "IED0_DRIVE"

    sor_seq_patches = [
        (0x5CD7, 0x1F, 0x03),
        (0x5CDB, 0x06, 0x02), (0x5CDF, 0x06, 0x02), (0x5CE3, 0x06, 0x02),
        (0x5CFB, 0x1F, 0x03), (0x5CFF, 0x1F, 0x03), (0x5D03, 0x1F, 0x03),
        (0x5D07, 0x1F, 0x03), (0x5D0B, 0x1F, 0x03), (0x5D0F, 0x1F, 0x03), (0x5D13, 0x1F, 0x03),
    ]
    for off, old, new in sor_seq_patches:
        yield off, bytes([old]), bytes([new]), "SOR_SEQ_INST"

    # -------------------------------------------------------------------------
    # 5. (V19) DisplayPort BIT 'd' before_lt SOR_PLL0/4, ENT[3] PADCTL TX_PU,
    #    and DP_INFO header[11] + 120-byte LEVELS table (TU106 standard values)
    # -------------------------------------------------------------------------
    if profile == "v19":
        # 5a. DP before_lt SOR_PLL script @ 0x5d15
        yield 0x5D3C, bytes.fromhex("6e38c16140fcffffff01000000"), bytes.fromhex("6e38c161400cf0ffff42040000"), "DP_PLL_CTL"
        yield 0x5D49, bytes.fromhex("7a0cc0614010030001"), bytes.fromhex("7a0cc0614010030505"), "DP_SOR_PLL0"
        yield 0x5D5B, bytes.fromhex("7ab8c1614000050000"), bytes.fromhex("7ab8c1614000050038"), "DP_SOR_PLL4"

        # 5b. ENT[3] (IFP_D / J1 DP) before_spd PADCTL TX_PU @ 0x623b..0x626e
        for off, old_hi in [(0x623B, 0x50), (0x624C, 0x50), (0x625D, 0x40), (0x626E, 0x30)]:
            yield (
                off,
                bytes.fromhex(f"6e30c16160ff0fffff00{old_hi:02x}0000"),
                bytes.fromhex("6e30c16160ff0fffff00200000"),
                "DP_ENT3_TX_PU",
            )

        # 5c. DP_INFO header[11] (@ 0x6824: 0x19 -> 0x28) & 120-byte LEVELS table (@ 0x6834..0x68AC)
        yield 0x6819, bytes.fromhex("420d02071304030a0428231923"), bytes.fromhex("420d02071304030a0428232823"), "DP_INFO_HDR"
        yield 0x68AC, bytes.fromhex("0171c3f9c3f8c30b"), b"", "DP_INFO sentinel"
        yield 0x6834, bytes.fromhex(STOCK_DP_LEVELS_HEX), bytes.fromhex(TU106_DP_LEVELS_HEX), "DP_INFO_LEVELS"

    # -------------------------------------------------------------------------
    # 6. PMU-Safe HUBCLK & DISPCLK Curves (ROM[0], ROM[2], ROM[3])
    #    Eliminates 27 MHz stock lock (Code 43) & duplicate-slot PMU Xid 62
    # -------------------------------------------------------------------------
    yield 0x75B5, bytes.fromhex("000b0f1b0000007100ffff"), bytes.fromhex("020c0f170200007100ffff"), "HUBCLK"
    yield 0x75D6, bytes.fromhex("0000041b0000008000ffff"), bytes.fromhex("010104000000008000ffff"), "DISPCLK"

    prog_patches = [
        (0x20982, 0x1F, 0x11),  # PROG[1]
        (0x2099E, 0x0F, 0x01),  # PROG[2]
        (0x209BA, 0x0F, 0x01),  # PROG[3]
        (0x209D6, 0x0F, 0x01),  # PROG[4]
        (0x20AB6, 0x1F, 0x12),  # PROG[12]
        (0x20AD2, 0x1F, 0x12),  # PROG[13]
        (0x20AEE, 0x1F, 0x12),  # PROG[14]
        (0x20B0A, 0x1F, 0x12),  # PROG[15]
    ]
    for off, old, new in prog_patches:
        yield off, bytes([old]), bytes([new]), "CLK_PROG"

    stock_27 = encode_ps6(27, 27, 27)
    ps_patches = [
        (0, 0x07, (540, 405, 648), (1080, 810, 1080)),
        (3, 0x0C, (540, 405, 810), (1080, 810, 1330)),
        (6, 0x0F, (540, 405, 810), (1080, 810, 1330)),
    ]
    for ps_idx, raw0, hub_t, disp_t in ps_patches:
        ps_off = 0x2BB55 + 10 + ps_idx * 65
        yield ps_off, bytes([raw0]), b"", f"P-State[{ps_idx}]"
        hub_off = ps_off + 5 + 4 * 6
        disp_off = ps_off + 5 + 7 * 6
        yield hub_off, stock_27, encode_ps6(*hub_t), "HUBCLK P-State"
        yield disp_off, stock_27, encode_ps6(*disp_t), "DISPCLK P-State"


def main() -> int:
    ap = argparse.ArgumentParser(
        description="Prepare an ASUS CMP 40HX software VBIOS override from a stock dump"
    )
    ap.add_argument("-i", "--input", required=True, type=Path, help="Path to user-dumped stock CMP 40HX VBIOS (.bin/.rom)")
    ap.add_argument("-o", "--output", required=True, type=Path, help="Path to write patched software-override VBIOS")
    ap.add_argument(
        "--profile",
        choices=("rtx2070", "v19", "dpplus", "v17", "v16"),
        default="v19",
        help="Use rtx2070 for ASUS 222744.rom (J1 DP/DP++ and J5 HDMI-A), v19 for stock dump J1 DP/J5 HDMI, dpplus for stock dump J1 DP++",
    )
    ap.add_argument(
        "--pure-dvid",
        action="store_true",
        help="Alias for --profile v16 (pure Single-Link DVI-D, HDMI=0)",
    )
    args = ap.parse_args()

    if args.pure_dvid and args.profile == "dpplus":
        ap.error("--pure-dvid conflicts with --profile dpplus")
    profile = "v16" if args.pure_dvid else args.profile
    try:
        with args.input.open("rb") as file:
            stock = file.read(FULL_DUMP_LEN + 1)
        patched = patch_vbios(stock, profile)
        with args.output.open("xb") as file:
            file.write(patched)
    except (OSError, ValueError, RuntimeError) as exc:
        ap.error(str(exc))
    print(f"{profile.upper()} software override, {len(patched)} bytes, SHA256={hashlib.sha256(patched).hexdigest()}")
    print("Never flash this image to SPI.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
