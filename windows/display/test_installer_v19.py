# SPDX-License-Identifier: MIT
import unittest

import generate_v19
import patch_vbios as vbios


class InstallerTableTests(unittest.TestCase):
    def test_bit_u_header_matches_stock(self):
        self.assertIn((0x4F35, bytes.fromhex("220502"), b"", "BIT U"),
                      list(vbios.profile_edits("v19")))

    def test_table_is_current(self):
        self.assertEqual(generate_v19.OUTPUT.read_text(encoding="ascii"), generate_v19.generate(),
                         "Run python3 windows/display/generate_v19.py after changing V19 edits")
        source = generate_v19.OUTPUT.with_name("v19.go").read_text(encoding="utf-8")
        for digest in vbios.OUTPUTS_BY_STOCK:
            self.assertIn(digest, source)
