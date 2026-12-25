# SPDX-License-Identifier: MIT
"""Offline VBIOS checks without redistributing a firmware image."""
import unittest
from pathlib import Path

import patch_vbios as vbios


class DisplayImageTests(unittest.TestCase):
    def test_wrong_size_signature_or_digest(self):
        for data in (b"", bytes(vbios.EXPECTED_LEN), b"\x55\xaa" + bytes(vbios.EXPECTED_LEN - 2)):
            with self.assertRaises(ValueError):
                vbios.patch_vbios(data)

    def test_inconsistent_full_dump(self):
        data = bytearray(vbios.FULL_DUMP_LEN)
        data[0xA1600] = 1
        with self.assertRaisesRegex(ValueError, "copies differ"):
            vbios.stock_image(bytes(data))

    def test_guarded_edits(self):
        data = bytearray.fromhex("0011ff00")
        with self.assertRaises(ValueError):
            vbios.patch_block(data, 1, "11ff", "00", "size")
        with self.assertRaises(ValueError):
            vbios.patch_block(data, 1, "1122", "0000", "value")
        self.assertEqual(data.hex(), "0011ff00")
        vbios.patch_block(data, 1, "11ff", "2233", "value")
        vbios.fix_sum8(data, 0, len(data))
        self.assertEqual(data.hex(), "002233ab")

    def test_profile_and_clock_bounds(self):
        with self.assertRaises(ValueError):
            vbios.patch_vbios(b"", "unsupported")
        with self.assertRaises(ValueError):
            vbios.encode_ps6(1, 0, 16384)
        self.assertEqual(vbios.encode_ps6(27, 27, 27).hex(), "1b001bc00600")

    def test_installer_accepts_only_v19(self):
        root = Path(__file__).resolve().parents[1]
        source = (root / "tools/40hxcore/display/profile.go").read_text(encoding="utf-8")
        self.assertIn(vbios.OUTPUT_DIGESTS["v19"], source)
        self.assertNotIn(vbios.OUTPUT_DIGESTS["v17"], source)
        self.assertNotIn(vbios.OUTPUT_DIGESTS["v16"], source)


if __name__ == "__main__":
    unittest.main()
