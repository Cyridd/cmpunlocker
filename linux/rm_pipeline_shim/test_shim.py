#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Offline tests for the CMP 40HX RM 0x20810107 LD_PRELOAD shim."""
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


SHIM_DIR = Path(__file__).resolve().parent
SHIM_SRC = SHIM_DIR / "cmp40_rm_pipeline_shim.c"

FAKE_BACKEND_C = r'''
#define _GNU_SOURCE
#include <errno.h>
#include <stdarg.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/stat.h>
#include <sys/sysmacros.h>

struct nvos54 {
    uint32_t hClient;
    uint32_t hObject;
    uint32_t cmd;
    uint32_t flags;
    uint64_t params __attribute__((aligned(8)));
    uint32_t paramsSize;
    uint32_t status;
};

static int env_int(const char *name, int fallback)
{
    const char *v = getenv(name);
    return v ? atoi(v) : fallback;
}

int fstat(int fd, struct stat *st)
{
    (void)fd;
    memset(st, 0, sizeof(*st));
    st->st_mode = S_IFCHR | 0666;
    st->st_rdev = makedev((unsigned)env_int("TEST_MAJOR", 195), 255);
    return 0;
}

int ioctl(int fd, unsigned long request, ...)
{
    (void)fd;
    (void)request;
    va_list ap;
    va_start(ap, request);
    void *arg = va_arg(ap, void *);
    va_end(ap);

    if (env_int("TEST_IOCTL_FAIL", 0)) {
        errno = EBADF;
        return -1;
    }

    struct nvos54 *p = (struct nvos54 *)arg;
    if (p && p->params && p->paramsSize >= 2) {
        uint8_t *resp = (uint8_t *)(uintptr_t)p->params;
        resp[0] = (uint8_t)env_int("TEST_RESP0", 1);
        resp[1] = (uint8_t)env_int("TEST_RESP1", 1);
        p->status = (uint32_t)env_int("TEST_STATUS", 0);
    }
    errno = env_int("TEST_ERRNO", 42);
    return 0;
}
'''

HARNESS_C = r'''
#include <errno.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <sys/ioctl.h>

struct nvos54 {
    uint32_t hClient;
    uint32_t hObject;
    uint32_t cmd;
    uint32_t flags;
    uint64_t params __attribute__((aligned(8)));
    uint32_t paramsSize;
    uint32_t status;
};

static uint32_t env_u32(const char *name, uint32_t fallback)
{
    const char *v = getenv(name);
    return v ? (uint32_t)strtoul(v, NULL, 0) : fallback;
}

int main(void)
{
    unsigned long req = _IOWR('F', 0x2A, struct nvos54);
    if (getenv("TEST_BAD_PTR")) {
        errno = 0;
        int rc = ioctl(3, req, (void *)(uintptr_t)0x1000);
        printf("rc=%d errno=%d\n", rc, errno);
        return 0;
    }

    uint8_t resp[2] = { 0xAA, 0xBB };
    struct nvos54 p = {
        .hClient = 1,
        .hObject = 2,
        .cmd = env_u32("TEST_CMD", 0x20810107U),
        .flags = 0,
        .params = (uintptr_t)resp,
        .paramsSize = env_u32("TEST_PSIZE", 2),
        .status = 0,
    };
    errno = 0;
    int rc = ioctl(3, req, &p);
    printf("rc=%d errno=%d status=%u resp=%02x %02x\n",
           rc, errno, p.status, resp[0], resp[1]);
    return 0;
}
'''


class ShimTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.cc = os.environ.get("CC", "gcc")
        cls.tmp = tempfile.TemporaryDirectory(prefix="cmp40-rm-shim-test-")
        root = Path(cls.tmp.name)
        cls.shim = root / "libcmp40_rm_pipeline_shim.so"
        cls.backend = root / "libfake_backend.so"
        cls.harness = root / "harness"
        (root / "backend.c").write_text(FAKE_BACKEND_C)
        (root / "harness.c").write_text(HARNESS_C)
        subprocess.run(
            [cls.cc, "-shared", "-fPIC", "-O2", "-Wall", "-Wextra", "-Werror",
             str(SHIM_SRC), "-ldl", "-o", str(cls.shim)],
            check=True,
        )
        subprocess.run(
            [cls.cc, "-shared", "-fPIC", "-O2", "-Wall", "-Wextra", "-Werror",
             str(root / "backend.c"), "-o", str(cls.backend)],
            check=True,
        )
        subprocess.run(
            [cls.cc, "-O2", "-Wall", "-Wextra", "-Werror",
             str(root / "harness.c"), "-o", str(cls.harness)],
            check=True,
        )

    @classmethod
    def tearDownClass(cls):
        cls.tmp.cleanup()

    def run_case(self, **extra_env):
        env = {
            **os.environ,
            "LD_PRELOAD": f"{self.shim}:{self.backend}",
            "CMP40_RM_SHIM_FORCE": "1",
        }
        env.pop("CMP40_RM_SHIM_DISABLE", None)
        env.pop("CMP40_RM_SHIM_LOG", None)
        env.update(extra_env)
        return subprocess.run([str(self.harness)], capture_output=True, text=True, check=True, env=env)

    def test_clears_second_byte_and_preserves_errno(self):
        res = self.run_case(CMP40_RM_SHIM_LOG="1")
        self.assertEqual(res.stdout.strip(), "rc=0 errno=42 status=0 resp=01 00")
        self.assertIn("CMP40_RM_SHIM: command=20810107 response=01 01 -> 01 00", res.stderr)

    def test_leaves_non_cmp_zero_response_untouched(self):
        res = self.run_case(TEST_RESP0="0", TEST_RESP1="0", CMP40_RM_SHIM_LOG="1")
        self.assertEqual(res.stdout.strip(), "rc=0 errno=42 status=0 resp=00 00")
        self.assertEqual(res.stderr, "")

    def test_leaves_inverted_response_untouched(self):
        res = self.run_case(TEST_RESP0="0", TEST_RESP1="1")
        self.assertEqual(res.stdout.strip(), "rc=0 errno=42 status=0 resp=00 01")

    def test_disable_env_bypasses_override(self):
        res = self.run_case(CMP40_RM_SHIM_DISABLE="1")
        self.assertEqual(res.stdout.strip(), "rc=0 errno=42 status=0 resp=01 01")

    def test_ignores_nonzero_rm_status(self):
        res = self.run_case(TEST_STATUS="1")
        self.assertEqual(res.stdout.strip(), "rc=0 errno=42 status=1 resp=01 01")

    def test_ignores_other_command(self):
        res = self.run_case(TEST_CMD="0x20800101")
        self.assertEqual(res.stdout.strip(), "rc=0 errno=42 status=0 resp=01 01")

    def test_ignores_other_params_size(self):
        res = self.run_case(TEST_PSIZE="4")
        self.assertEqual(res.stdout.strip(), "rc=0 errno=42 status=0 resp=01 01")

    def test_ignores_non_nvidia_char_device(self):
        res = self.run_case(TEST_MAJOR="29")
        self.assertEqual(res.stdout.strip(), "rc=0 errno=42 status=0 resp=01 01")

    def test_failed_ioctl_never_dereferences_arg(self):
        res = self.run_case(TEST_IOCTL_FAIL="1", TEST_BAD_PTR="1")
        self.assertEqual(res.stdout.strip(), "rc=-1 errno=9")

    def test_build_script_64bit(self):
        with tempfile.TemporaryDirectory(prefix="cmp40-rm-shim-build-") as out:
            subprocess.run(["bash", str(SHIM_DIR / "build.sh"), "--out-dir", out], check=True)
            self.assertTrue((Path(out) / "libcmp40_rm_pipeline_shim.so").is_file())


if __name__ == "__main__":
    unittest.main(verbosity=2)
