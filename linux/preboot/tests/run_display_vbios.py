#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Offline tests for linux/preboot/display_vbios.py."""

from __future__ import annotations

import hashlib
import importlib.util
import sys
import tempfile
import unittest
from pathlib import Path

PREBOOT_DIR = Path(__file__).resolve().parents[1]
REPO_ROOT = PREBOOT_DIR.parents[1]


def _load_module():
    path = PREBOOT_DIR / "display_vbios.py"
    spec = importlib.util.spec_from_file_location("cmp40_display_vbios", path)
    assert spec is not None and spec.loader is not None
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


class DisplayVbiosTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.mod = _load_module()

    def test_normalize_bdf(self) -> None:
        self.assertEqual(self.mod.normalize_bdf("0000:10:00.0"), "0000:10:00.0")
        self.assertEqual(self.mod.normalize_bdf(" 0000:0A:00.0 "), "0000:0a:00.0")
        for bad in ("10:00.0", "0000:10:00.8", "0000:10:00", "invalid", "0000:10:00.0;foo=1"):
            with self.assertRaises(ValueError):
                self.mod.normalize_bdf(bad)

    def test_normalize_relative_firmware_path(self) -> None:
        self.assertEqual(
            self.mod.normalize_relative_firmware_path("cmp40hx/cmp40hx-dpplus.bin"),
            "cmp40hx/cmp40hx-dpplus.bin",
        )
        for bad in ("", "../evil.bin", "nvidia/cmp40hx.bin", "foo bar.bin", "foo;bar"):
            with self.assertRaises(ValueError):
                self.mod.normalize_relative_firmware_path(bad)

    def test_render_modprobe_conf_rtx2070_minimal_default(self) -> None:
        text = self.mod.render_modprobe_conf(
            "0000:10:00.0",
            "cmp40hx/rtx2070-evo-v2-optrom.bin",
        )
        self.assertIn("options nvidia NVreg_EnableGpuFirmware=1\n", text)
        self.assertIn(
            'options nvidia NVreg_RegistryBinaryFilePerDevice="pci=0000:10:00.0;vbios=cmp40hx/rtx2070-evo-v2-optrom.bin"\n',
            text,
        )
        self.assertIn("options nvidia_drm modeset=1\n", text)
        self.assertNotIn("NVreg_EnablePCIeGen3", text)
        self.assertNotIn("RMPcieLinkSpeed", text)
        self.assertNotIn("NVreg_RegistryDwordsPerDevice", text)
        self.assertNotIn("AdapterType", text)

    def test_render_modprobe_conf_rtx2070_no_gsp_and_extra_dword(self) -> None:
        text = self.mod.render_modprobe_conf(
            "0000:10:00.0",
            "cmp40hx/rtx2070-evo-v2-optrom.bin",
            profile="rtx2070",
            gsp=False,
            extra_dwords=[("GridLicenseEnforcement", "1")],
        )
        self.assertIn("options nvidia NVreg_EnableGpuFirmware=0\n", text)
        self.assertIn(
            'options nvidia NVreg_RegistryDwordsPerDevice="pci=0000:10:00.0;GridLicenseEnforcement=1"\n',
            text,
        )
        self.assertNotIn("AdapterType", text)
        self.assertNotIn("NVreg_EnablePCIeGen3", text)

    def test_render_modprobe_conf_cpu_rm(self) -> None:
        text = self.mod.render_modprobe_conf(
            "0000:10:00.0",
            "cmp40hx/cmp40hx-dpplus.bin",
            profile="dpplus",
            gsp=False,
            pcie_gen3=True,
            extra_dwords=[("GridLicenseEnforcement", "1")],
        )
        self.assertIn("options nvidia NVreg_EnableGpuFirmware=0\n", text)
        self.assertIn(
            'options nvidia NVreg_EnablePCIeGen3=1 NVreg_RegistryDwords="RMPcieLinkSpeed=0x5"\n',
            text,
        )
        self.assertIn(
            'options nvidia NVreg_RegistryBinaryFilePerDevice="pci=0000:10:00.0;vbios=cmp40hx/cmp40hx-dpplus.bin"\n',
            text,
        )
        self.assertIn("AdapterType=1", text)
        self.assertIn("EnableGpuFirmware=0", text)
        self.assertIn("RmDisableGspLoad=1", text)
        self.assertIn("RMI2cValidatedPortMask=0x3ff", text)
        self.assertIn("GridLicenseEnforcement=1", text)
        self.assertNotIn("EnableMsHybrid", text)
        self.assertIn("options nvidia_drm modeset=1\n", text)

    def test_render_modprobe_conf_gsp_and_no_gen3(self) -> None:
        text = self.mod.render_modprobe_conf(
            "0000:01:00.0",
            "cmp40hx/cmp40hx-v19.bin",
            profile="v19",
            gsp=True,
            pcie_gen3=False,
        )
        self.assertIn("options nvidia NVreg_EnableGpuFirmware=1\n", text)
        self.assertNotIn("NVreg_EnablePCIeGen3", text)
        self.assertIn("EnableGpuFirmware=1", text)
        self.assertNotIn("RmDisableGspLoad", text)
        self.assertIn(
            'options nvidia NVreg_RegistryBinaryFilePerDevice="pci=0000:01:00.0;vbios=cmp40hx/cmp40hx-v19.bin"\n',
            text,
        )

    def test_parse_extra_dwords(self) -> None:
        parsed = self.mod.parse_extra_dwords(["GridLicenseEnforcement=1;Foo=0x2", "Bar=3"])
        self.assertEqual(
            parsed,
            [("GridLicenseEnforcement", "1"), ("Foo", "0x2"), ("Bar", "3")],
        )
        for bad in (["NoEquals"], ["Key="], ["=Val"], ['Key="1"']):
            with self.assertRaises(ValueError):
                self.mod.parse_extra_dwords(bad)

    def test_cli_with_real_stock_rom_if_present(self) -> None:
        stock_rom = REPO_ROOT / "artifacts" / "TU106.rom"
        if not stock_rom.is_file():
            self.skipTest("local stock ROM fixture not present")
        with tempfile.TemporaryDirectory() as tmp:
            out_bin = Path(tmp) / "cmp40hx-dpplus.bin"
            out_conf = Path(tmp) / "99-cmp40hx-display.conf"
            rc = self.mod.main(
                [
                    "-i",
                    str(stock_rom),
                    "-o",
                    str(out_bin),
                    "--profile",
                    "dpplus",
                    "--gpu",
                    "0000:10:00.0",
                    "--extra-dword",
                    "GridLicenseEnforcement=1",
                    "--modprobe-out",
                    str(out_conf),
                ]
            )
            self.assertEqual(rc, 0)
            data = out_bin.read_bytes()
            self.assertEqual(len(data), 327168)
            self.assertEqual(
                hashlib.sha256(data).hexdigest(),
                "8664544fdca8c0f7212a1a8a8cbef1bbb3e93b5a46b99ae410ea3ca595e6e4d9",
            )
            conf = out_conf.read_text(encoding="utf-8")
            self.assertIn(
                'NVreg_RegistryBinaryFilePerDevice="pci=0000:10:00.0;vbios=cmp40hx/cmp40hx-dpplus.bin"',
                conf,
            )
            self.assertIn("GridLicenseEnforcement=1", conf)

    def test_cli_with_real_rtx2070_rom_if_present(self) -> None:
        rtx_rom = REPO_ROOT / "artifacts" / "DUAL-RTX2070-O8G-EVO-V2-D2IS.rom"
        if not rtx_rom.is_file():
            self.skipTest("local retail RTX 2070 ROM fixture not present")
        with tempfile.TemporaryDirectory() as tmp:
            out_bin = Path(tmp) / "rtx2070-evo-v2-optrom.bin"
            out_conf = Path(tmp) / "99-cmp40hx-display.conf"
            rc = self.mod.main(
                [
                    "-i",
                    str(rtx_rom),
                    "-o",
                    str(out_bin),
                    "--gpu",
                    "0000:10:00.0",
                    "--modprobe-out",
                    str(out_conf),
                ]
            )
            self.assertEqual(rc, 0)
            data = out_bin.read_bytes()
            self.assertEqual(len(data), 328192)
            patcher = self.mod._load_patch_vbios()
            original = patcher.extract_rtx2070_optrom(rtx_rom.read_bytes())
            self.assertEqual(
                hashlib.sha256(original).hexdigest(),
                "a8285770f7596da6aa0aa517580e2ed4a563fa44024852f6d24dbe468741ca8a",
            )
            self.assertEqual(
                hashlib.sha256(data).hexdigest(),
                "4be920583b1e8b65fb6221968c264bc7458341a24dd65b9a50bf0a561107ee74",
            )
            self.assertEqual(patcher.patch_vbios(original, "rtx2070"), data)
            self.assertEqual(patcher.patch_vbios(data, "rtx2070"), data)
            self.assertEqual(
                [i for i, (a, b) in enumerate(zip(original, data)) if a != b],
                [0x53DD, 0x53DF, 0x53E0, 0x55AC, 0x6128, 0xF3FF],
            )
            for _, start, end in patcher.RTX2070_SEGMENTS:
                self.assertEqual(sum(data[start:end]) & 0xff, 0)
            conf = out_conf.read_text(encoding="utf-8")
            self.assertIn("options nvidia NVreg_EnableGpuFirmware=1\n", conf)
            self.assertIn(
                'NVreg_RegistryBinaryFilePerDevice="pci=0000:10:00.0;vbios=cmp40hx/rtx2070-evo-v2-optrom.bin"',
                conf,
            )
            self.assertNotIn("NVreg_EnablePCIeGen3", conf)
            self.assertNotIn("NVreg_RegistryDwordsPerDevice", conf)


if __name__ == "__main__":
    unittest.main()
