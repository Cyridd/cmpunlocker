# SPDX-License-Identifier: MIT
"""Test ROM selection without distributing either firmware image."""
import hashlib
import unittest
from pathlib import Path
from unittest.mock import patch

import patch_vbios as vbios


class VariantTests(unittest.TestCase):
    def test_issue_51_pair_is_v19_only(self):
        stock = "da1bf8b337ccf3a45228dd22b2e6576adf3940f598bf2c9acf191c53acfb5981"
        v19 = "b295b4acd7bfca82d3da5f86e55f896d4733e609009b1d0aa371d856c5355aec"
        self.assertEqual(vbios.OUTPUTS_BY_STOCK[stock], {"v19": v19})
        self.assertNotIn(v19, vbios.OUTPUT_DIGESTS.values())
        root = Path(__file__).resolve().parents[1]
        source = (root / "tools/40hxcore/display/profile.go").read_text(encoding="utf-8")
        for digest, outputs in vbios.OUTPUTS_BY_STOCK.items():
            self.assertIn(outputs["v19"], source)
            self.assertNotIn(digest, source)

    def test_identical_copies_select_the_same_profiles_as_the_option_rom(self):
        rom = bytes(vbios.EXPECTED_LEN)
        full = bytes(vbios.FULL_DUMP_LEN)
        with self.assertRaisesRegex(ValueError, hashlib.sha256(rom).hexdigest()):
            vbios.stock_image(full)
        outputs = {"v19": "fixture"}
        with patch.dict(vbios.OUTPUTS_BY_STOCK, {hashlib.sha256(rom).hexdigest(): outputs}):
            for data in (rom, full):
                self.assertEqual(vbios._stock_and_outputs(data), (rom, outputs))
                for profile in ("v16", "v17"):
                    with self.assertRaisesRegex(ValueError, "Unsupported profile for this stock"):
                        vbios.patch_vbios(data, profile)
                with self.assertRaisesRegex(ValueError, "Missing 0x55AA"):
                    vbios.patch_vbios(data)
