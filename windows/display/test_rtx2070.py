# SPDX-License-Identifier: MIT
"""Test the ASUS RTX 2070 display profile without a retail firmware dump."""
import hashlib
import unittest
from unittest.mock import patch

import patch_vbios as vbios


def digest(data):
    return hashlib.sha256(data).hexdigest()


class RTX2070Tests(unittest.TestCase):
    def setUp(self):
        self.rom = bytearray(vbios.RTX2070_OPTROM_LEN)
        self.rom[:2] = b"\x55\xaa"
        self.rom[0x18] = 0x40
        self.rom[0x40:0x48] = b"PCIR\xde\x10\x07\x1f"
        self.rom[0x53a1:0x53b1] = bytes.fromhex("660f800220006004620f000220006204")
        self.rom[0x53d9:0x53e1] = bytes.fromhex("324f040130006204")
        self.rom[0x55ac:0x55b0] = bytes.fromhex("31140000")
        self.rom[0x6128] = 1
        vbios.fix_sum8(self.rom, 0, 0xf400)

    def test_j5_and_j1_only(self):
        original = bytes(self.rom)
        expected = self.rom.copy()
        expected[0x53dd:0x53e1] = bytes.fromhex("10000200")
        expected[0x55ac] = 0x61
        expected[0x6128] = 0
        vbios.fix_sum8(expected, 0, 0xf400)
        with patch.multiple(vbios, RTX2070_OPTROM_SHA256=digest(original),
                            RTX2070_DISPLAY_SHA256=digest(expected)):
            result = vbios.patch_vbios(self.rom, "rtx2070")
            self.assertEqual(self.rom, original)
            self.assertEqual(result, expected)
            self.assertEqual(vbios.patch_vbios(result, "rtx2070"), expected)
            result[0x53a9] ^= 1
            vbios.fix_sum8(result, 0, 0xf400)
            with self.assertRaisesRegex(ValueError, "Unsupported RTX 2070"):
                vbios.patch_vbios(result, "rtx2070")

    def test_input_blocks_and_output_digest(self):
        for offset in (0x53d9, 0x55ac, 0x6128):
            bad = self.rom.copy()
            bad[offset] ^= 1
            vbios.fix_sum8(bad, 0, 0xf400)
            with patch.object(vbios, "RTX2070_OPTROM_SHA256", digest(bad)):
                with self.assertRaisesRegex(ValueError, "Mismatch"):
                    vbios.patch_vbios(bad, "rtx2070")
        with patch.object(vbios, "RTX2070_OPTROM_SHA256", digest(self.rom)):
            with self.assertRaisesRegex(ValueError, "Unexpected RTX 2070 display"):
                vbios.patch_vbios(self.rom, "rtx2070")
