# SPDX-License-Identifier: MIT
"""Exercise the NVAPI count query without a driver or connected display."""
import ctypes
import io
import unittest
from contextlib import redirect_stdout

from verify_display_state import check_headless


class HeadlessTests(unittest.TestCase):
    def inventory(self, devices, output):
        def query(gpu, entries, count):
            self.assertIsNone(entries)
            if gpu < 0:
                return -1
            ctypes.cast(count, ctypes.POINTER(ctypes.c_uint32))[0] = gpu
            return 0

        def resolve(fid, result, args):
            self.assertEqual(fid, 0x785210A2)
            self.assertEqual(len(args), 3)
            return query

        def name(gpu, buf):
            buf.value = b"fixture"
            return 0

        with redirect_stdout(output):
            check_headless(resolve, devices, name)

    def test_reports_each_gpu_including_zero_outputs(self):
        output = io.StringIO()
        self.inventory([0, 2], output)
        self.assertIn("GPU[0] fixture | possible display IDs=0", output.getvalue())
        self.assertIn("GPU[1] fixture | possible display IDs=2", output.getvalue())

    def test_driver_failure_is_distinct_from_zero_outputs(self):
        output = io.StringIO()
        with self.assertRaises(OSError):
            self.inventory([-1], output)
        self.assertIn("GetAllDisplayIds rc=-1", output.getvalue())
        self.assertNotIn("possible display IDs=0", output.getvalue())
        with self.assertRaises(OSError):
            self.inventory([], output)
