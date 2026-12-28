# SPDX-License-Identifier: MIT
"""Exercise the J1 DP++ conversion without a ROM dump."""
import hashlib
import unittest
from unittest.mock import patch

import patch_vbios as vbios


class DPPlusTests(unittest.TestCase):
    def test_known_inputs_and_profiles(self):
        self.assertEqual(set(vbios.DPPLUS_BY_V19),
                         {profiles["v19"] for profiles in vbios.OUTPUTS_BY_STOCK.values()})
        self.assertEqual(len(set(vbios.DPPLUS_BY_V19.values())), 2)
        for bad in (b"", bytes(vbios.EXPECTED_LEN), bytes(vbios.FULL_DUMP_LEN)):
            with self.assertRaises(ValueError):
                vbios.patch_vbios(bad, "dpplus")
            with self.assertRaises(ValueError):
                vbios.dpplus_image(bad)

    def test_dpplus_edits(self):
        image = bytearray(vbios.EXPECTED_LEN)
        for offset, before, _ in vbios.DPPLUS_EDITS:
            image[offset:offset + len(before) // 2] = bytes.fromhex(before)
        vbios.fix_sum8(image, 0, 0xf400)
        expected = image.copy()
        expected[0x53ef:0x53f7] = bytes.fromhex("620f000220006204")
        expected[0x5929] = expected[0x594a] = 0x33
        for offset in (0x5968, 0x5989):
            expected[offset:offset + 4] = bytes.fromhex("3f3f3f33")
            expected[offset + 13:offset + 17] = bytes.fromhex("0a0a0a00")
        expected[0x59b7] = 0x20
        vbios.fix_sum8(expected, 0, 0xf400)
        before = hashlib.sha256(image).hexdigest()
        after = hashlib.sha256(expected).hexdigest()
        with patch.dict(vbios.DPPLUS_BY_V19, {before: before}):
            with self.assertRaisesRegex(ValueError, "digest"):
                vbios.dpplus_image(image)
        with patch.dict(vbios.DPPLUS_BY_V19, {before: after}):
            result = vbios.dpplus_image(image)
        self.assertEqual(result, expected)
        self.assertEqual(hashlib.sha256(image).hexdigest(), before)
        self.assertEqual(sum(a != b for a, b in zip(result, image)), 24)
        for offset, error in ((0x53ef, "Mismatch"), (0x20400, "checksum")):
            bad = image.copy()
            bad[offset] ^= 1
            with patch.dict(vbios.DPPLUS_BY_V19, {hashlib.sha256(bad).hexdigest(): after}):
                with self.assertRaisesRegex(ValueError, error):
                    vbios.dpplus_image(bad)
