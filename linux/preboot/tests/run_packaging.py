#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-2.0-only
"""Exercise DKMS, dracut, initramfs-tools, and systemd Gen2 packaging helpers offline."""
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import unittest


PREBOOT = Path(__file__).resolve().parents[1]
MAIN_C = PREBOOT / "kernel/main.c"
DKMS_CONF = PREBOOT / "kernel/dkms.conf"
DRACUT_DIR = PREBOOT / "dracut/90cmp40-unlock"
INITRAMFS_HOOK = PREBOOT / "initramfs-tools/hooks/cmp40-unlock"
INITRAMFS_TOP = PREBOOT / "initramfs-tools/scripts/init-top/cmp40-unlock"
GEN2_BOOT = PREBOOT / "systemd/cmp40-gen2-boot.sh"
GEN2_SERVICE = PREBOOT / "systemd/cmp40-gen2.service"
GEN3_BOOT = PREBOOT / "systemd/cmp40-gen3-boot.sh"
GEN3_SERVICE = PREBOOT / "systemd/cmp40-gen3.service"

MODPROBE_STUB = r'''#!/bin/sh
printf '%s\n' "$*" >> "$TEST_CALLS"
if [ "$1" = "-n" ]; then
    [ "$TEST_RESULT" != "unavailable" ]
    exit $?
fi
if [ "$1" = "-r" ]; then
    [ "$TEST_UNLOAD" != "fail" ]
    exit $?
fi
if [ "$1" = "nvidia" ]; then
    [ "$TEST_NVIDIA" != "fail" ]
    exit $?
fi
[ -s "$TEST_GUARD" ] || exit 80
if [ "$TEST_RESULT" = "interrupt" ]; then
    kill -KILL "$PPID"
    exit 1
fi
[ "$TEST_RESULT" != "load-error" ] || exit 6
mkdir -p "$TEST_PARAMETERS"
[ "$TEST_RESULT" = "missing-error" ] || printf '%s\n' "$TEST_ERROR" > "$TEST_PARAMETERS/unlock_error"
[ "$TEST_RESULT" = "missing-retained" ] || printf '%s\n' "$TEST_RETAINED" > "$TEST_PARAMETERS/resources_retained"
if [ "$TEST_RESULT" = "gen3-not-ready" ]; then
    printf 'N\n' > "$TEST_PARAMETERS/gen3_ready"
else
    printf 'Y\n' > "$TEST_PARAMETERS/gen3_ready"
fi
if [ "$TEST_RESULT" = "display-not-ready" ]; then
    printf 'N\n' > "$TEST_PARAMETERS/display_ready"
else
    printf 'Y\n' > "$TEST_PARAMETERS/display_ready"
fi
'''

DRACUT_HARNESS = r'''
dwarn() { printf 'dwarn: %s\n' "$*" >&2; }
modinfo() {
    [[ $TEST_MODULE != missing ]] || return 1
    if [[ " $* " == *" -F firmware "* ]]; then
        printf '%s\n' cmp40-preboot/610.43.03/first.bin cmp40-preboot/610.43.03/second.bin
    fi
    return 0
}
instmods() { printf 'instmods: %s\n' "$*" >> "$initdir/manifest"; }
inst_multiple() { printf 'inst_multiple: %s\n' "$*" >> "$initdir/manifest"; }
inst_simple() {
    local src=$1 dst=${2:-$1}
    mkdir -p "$initdir${dst%/*}"
    cp "$src" "$initdir$dst"
}
inst_script() {
    local src=$1 dst=${2:-$1}
    mkdir -p "$initdir${dst%/*}"
    cp "$src" "$initdir$dst"
    chmod 755 "$initdir$dst"
}
ln_r() {
    mkdir -p "$initdir${2%/*}"
    ln -s "$1" "$initdir$2"
}
kernel=test-kernel
systemdsystemunitdir=/usr/lib/systemd/system
source "$1"
check_rc=0
check || check_rc=$?
printf 'check=%d\n' "$check_rc"
printf 'depends=%s\n' "$(depends)"
installkernel
install
'''


def _rewrite_firmware_paths(text: str, root: Path) -> str:
    return re.sub(
        r"(?:/usr)?/lib/firmware",
        lambda m: str(root / m.group(0).lstrip("/")),
        text,
    )


class PackagingTests(unittest.TestCase):
    def test_dkms_conf(self):
        main_ver = re.search(r'MODULE_VERSION\("([^"]+)"\)', MAIN_C.read_text())[1]
        conf = DKMS_CONF.read_text()
        self.assertIn('PACKAGE_NAME="cmp40-preboot"', conf)
        self.assertIn(f'PACKAGE_VERSION="{main_ver}"', conf)
        self.assertIn('BUILT_MODULE_NAME[0]="cmp40_preboot"', conf)
        self.assertIn('DEST_MODULE_LOCATION[0]="/extra"', conf)
        self.assertIn('AUTOINSTALL="yes"', conf)
        self.assertIn('BUILD_EXCLUSIVE_ARCH="^x86_64$"', conf)

    def test_dracut_build(self):
        setup_src = (DRACUT_DIR / "module-setup.sh").read_text()
        for case in ("success", "missing-module", "missing-firmware", "empty-firmware"):
            with self.subTest(case=case), tempfile.TemporaryDirectory(prefix="cmp40-dracut-") as directory:
                root = Path(directory)
                fw = root / "usr/lib/firmware/cmp40-preboot/610.43.03"
                fw.mkdir(parents=True)
                for name in ("first.bin", "second.bin", "LICENSE"):
                    (fw / name).write_text("fixture\n")
                if case == "missing-firmware":
                    (fw / "second.bin").unlink()
                elif case == "empty-firmware":
                    (fw / "second.bin").write_text("")
                mod = root / "module"
                shutil.copytree(DRACUT_DIR, mod)
                patched = _rewrite_firmware_paths(setup_src, root)
                (mod / "module-setup.sh").write_text(patched)
                initdir = root / "initdir"
                initdir.mkdir()
                res = subprocess.run(
                    ["bash", "-c", DRACUT_HARNESS, "test", str(mod / "module-setup.sh")],
                    capture_output=True, text=True,
                    env={
                        **os.environ,
                        "moddir": str(mod),
                        "initdir": str(initdir),
                        "TEST_MODULE": "missing" if case == "missing-module" else "present",
                    },
                )
                self.assertEqual(res.returncode, 0, res)
                self.assertIn("check=255", res.stdout)
                self.assertIn("depends=systemd", res.stdout)
                unit = initdir / "usr/lib/systemd/system/cmp40-unlock.service"
                if case != "success":
                    self.assertFalse(unit.exists())
                    self.assertFalse((initdir / "manifest").exists())
                    continue
                self.assertTrue(unit.exists())
                manifest = (initdir / "manifest").read_text()
                self.assertIn("instmods: cmp40_preboot", manifest)
                self.assertIn("inst_multiple: bash modprobe mkdir rm false", manifest)
                wrapper = initdir / "usr/lib/cmp40-unlock/cmp40-initrd-unlock"
                self.assertTrue(wrapper.stat().st_mode & 0o111)
                link = unit.parent / "sysinit.target.wants/cmp40-unlock.service"
                self.assertTrue(link.is_symlink())
                self.assertTrue((initdir / str(fw / "LICENSE").lstrip("/")).exists())

    def test_initramfs_tools_build(self):
        hook_src = INITRAMFS_HOOK.read_text()
        for case in ("success", "missing-module", "missing-firmware", "empty-firmware"):
            with self.subTest(case=case), tempfile.TemporaryDirectory(prefix="cmp40-ift-build-") as directory:
                root = Path(directory)
                fw = root / "lib/firmware/cmp40-preboot/610.43.03"
                fw.mkdir(parents=True)
                for name in ("first.bin", "second.bin", "LICENSE"):
                    (fw / name).write_text("fixture\n")
                if case == "missing-firmware":
                    (fw / "second.bin").unlink()
                elif case == "empty-firmware":
                    (fw / "second.bin").write_text("")
                hook_funcs = root / "hook-functions"
                hook_funcs.write_text('manual_add_modules() { printf "%s\\n" "$*" >> "$DESTDIR/modules"; }\n')
                bins = root / "bin"
                bins.mkdir()
                modinfo = bins / "modinfo"
                modinfo.write_text(
                    '#!/bin/sh\n'
                    '[ "$TEST_MODULE" != "missing" ] || exit 1\n'
                    'case " $* " in *" -F firmware "*) printf "%s\\n" cmp40-preboot/610.43.03/first.bin cmp40-preboot/610.43.03/second.bin ;; esac\n'
                )
                modinfo.chmod(0o755)
                patched = _rewrite_firmware_paths(
                    hook_src.replace("/usr/share/initramfs-tools/hook-functions", str(hook_funcs)),
                    root,
                )
                hook = root / "hook.sh"
                hook.write_text(patched)
                destdir = root / "destdir"
                destdir.mkdir()
                res = subprocess.run(
                    ["sh", str(hook)], capture_output=True, text=True,
                    env={
                        **os.environ,
                        "PATH": f"{bins}:{os.environ['PATH']}",
                        "version": "6.12.69-test",
                        "DESTDIR": str(destdir),
                        "TEST_MODULE": "missing" if case == "missing-module" else "present",
                    },
                )
                self.assertEqual(res.returncode, 0, res)
                mods_file = destdir / "modules"
                if case != "success":
                    self.assertFalse(mods_file.exists())
                    continue
                self.assertEqual(mods_file.read_text().strip(), "cmp40_preboot")
                copied = destdir / str(root / "lib/firmware/cmp40-preboot/610.43.03").lstrip("/")
                self.assertTrue((copied / "first.bin").exists())
                self.assertTrue((copied / "LICENSE").exists())

    def _run_initrd_runtime(self, shell, source_text, include_cmdline=False):
        cases = [
            "success", "gen3-ok", "gen3-not-ready", "display-ok", "display-not-ready",
            "no-gpu", "two-gpus", "bound", "nvidia-loaded", "preboot-loaded",
            "unavailable", "no-firmware", "previous-guard", "load-error", "unlock-error",
            "retained", "missing-error", "missing-retained", "guard-error", "interrupt",
        ]
        if include_cmdline:
            cases.append("cmdline-skip")
        skipped = {
            "no-gpu", "two-gpus", "bound", "nvidia-loaded", "preboot-loaded",
            "unavailable", "no-firmware", "previous-guard", "cmdline-skip",
        }
        for case in cases:
            with self.subTest(shell=shell, case=case), tempfile.TemporaryDirectory(prefix="cmp40-rt-") as directory:
                root = Path(directory)
                devices = root / "sys/bus/pci/devices"
                devices.mkdir(parents=True)
                count = 0 if case == "no-gpu" else 2 if case == "two-gpus" else 1
                for index in range(count):
                    dev = devices / f"0000:0{index + 1}:00.0"
                    dev.mkdir()
                    (dev / "vendor").write_text("0x10de\n")
                    (dev / "device").write_text("0x1f0b\n")
                    if case == "bound":
                        (dev / "driver").symlink_to("/nonexistent/test-driver")
                for module, selected in (("nvidia", "nvidia-loaded"), ("cmp40_preboot", "preboot-loaded")):
                    if case == selected:
                        (root / "sys/module" / module).mkdir(parents=True)
                if case != "no-firmware":
                    (root / "lib/firmware/cmp40-preboot/610.43.03").mkdir(parents=True)
                cmdline = root / "proc/cmdline"
                cmdline.parent.mkdir(parents=True)
                if case == "cmdline-skip":
                    cmdline.write_text("quiet cmp40.skip splash\n")
                elif case in ("display-ok", "display-not-ready"):
                    cmdline.write_text("quiet cmp40.gen3 cmp40.display splash\n")
                elif case in ("gen3-ok", "gen3-not-ready"):
                    cmdline.write_text("quiet cmp40.gen3 splash\n")
                else:
                    cmdline.write_text("quiet splash\n")
                guard = root / "run/modprobe.d/cmp40-block-nvidia.conf"
                if case == "previous-guard":
                    guard.parent.mkdir(parents=True)
                    guard.write_text("existing guard\n")
                elif case == "guard-error":
                    guard.parent.parent.mkdir(parents=True)
                    guard.parent.write_text("not a directory\n")
                script = _rewrite_firmware_paths(source_text, root)
                script = (
                    script.replace("/sys/", str(root / "sys") + "/")
                    .replace("/run/modprobe.d/", str(root / "run/modprobe.d") + "/")
                    .replace("/dev/kmsg", str(root / "kmsg"))
                    .replace("/proc/cmdline", str(cmdline))
                )
                wrapper = root / "runtime.sh"
                wrapper.write_text(script)
                bins = root / "bin"
                bins.mkdir()
                probe = bins / "modprobe"
                probe.write_text(MODPROBE_STUB)
                probe.chmod(0o755)
                calls = root / "calls"
                res = subprocess.run(
                    [shell, str(wrapper)], capture_output=True, text=True,
                    env={
                        **os.environ,
                        "PATH": f"{bins}:{os.environ['PATH']}",
                        "TEST_RESULT": case,
                        "TEST_CALLS": str(calls),
                        "TEST_GUARD": str(guard),
                        "TEST_PARAMETERS": str(root / "sys/module/cmp40_preboot/parameters"),
                        "TEST_ERROR": "-5" if case == "unlock-error" else "0",
                        "TEST_RETAINED": "Y" if case == "retained" else "N",
                    },
                )
                attempted = calls.exists() and "mode=unlock" in calls.read_text()
                if case in ("success", "gen3-ok", "display-ok"):
                    self.assertEqual(res.returncode, 0, res)
                    self.assertTrue(attempted)
                    self.assertIn("gen3=1" if case in ("gen3-ok", "display-ok") else "gen3=0", calls.read_text())
                    if case == "display-ok":
                        self.assertIn("display=1", calls.read_text())
                    self.assertFalse(guard.exists())
                elif case in skipped:
                    self.assertEqual(res.returncode, 0, res)
                    self.assertFalse(attempted)
                    if case == "previous-guard":
                        self.assertEqual(guard.read_text(), "existing guard\n")
                    else:
                        self.assertFalse(guard.exists())
                elif case == "guard-error":
                    self.assertEqual(res.returncode, 1, res)
                    self.assertFalse(attempted)
                else:
                    self.assertEqual(res.returncode, -9 if case == "interrupt" else 1, res)
                    self.assertTrue(attempted)
                    rules = guard.read_text()
                    for module in ("nvidia", "nvidia_vgpu_vfio", "nouveau"):
                        self.assertIn(f"install {module} ", rules)

    def test_dracut_runtime(self):
        self._run_initrd_runtime("bash", (DRACUT_DIR / "cmp40-initrd-unlock").read_text())

    def test_initramfs_tools_runtime(self):
        self._run_initrd_runtime("sh", INITRAMFS_TOP.read_text(), include_cmdline=True)

    def test_systemd_gen2_boot_wrapper(self):
        unit_text = GEN2_SERVICE.read_text()
        self.assertIn("ConditionKernelCommandLine=!cmp40.skip", unit_text)
        self.assertIn("ConditionKernelCommandLine=!cmp40.nogen2", unit_text)
        cases = (
            "unloaded-ok", "unload-completed-ok", "explicit-gpu-multi",
            "no-gpu", "two-gpus", "guard-exists", "retained-refuse",
            "unlock-error-refuse", "wrong-mode-refuse", "unload-fail", "nvidia-fail",
        )
        for case in cases:
            with self.subTest(case=case), tempfile.TemporaryDirectory(prefix="cmp40-gen2boot-") as directory:
                root = Path(directory)
                pci = root / "pci"
                pci.mkdir()
                count = 0 if case == "no-gpu" else 2 if case in ("two-gpus", "explicit-gpu-multi") else 1
                for i in range(count):
                    dev = pci / f"0000:0{i + 1}:00.0"
                    dev.mkdir()
                    (dev / "vendor").write_text("0x10de\n")
                    (dev / "device").write_text("0x1f0b\n")
                mod = root / "mod"
                if case in ("unload-completed-ok", "retained-refuse", "unlock-error-refuse",
                            "wrong-mode-refuse", "unload-fail"):
                    params = mod / "parameters"
                    params.mkdir(parents=True)
                    (params / "mode").write_text("inspect\n" if case == "wrong-mode-refuse" else "unlock\n")
                    (params / "unlock_error").write_text("-5\n" if case == "unlock-error-refuse" else "0\n")
                    (params / "resources_retained").write_text("Y\n" if case == "retained-refuse" else "N\n")
                guard = root / "guard.conf"
                if case == "guard-exists":
                    guard.write_text("blocked\n")
                gen2_out = root / "gen2_calls"
                fake_gen2 = root / "gen2.sh"
                fake_gen2.write_text(f'#!/usr/bin/env bash\nprintf "%s\\n" "$*" > "{gen2_out}"\n')
                fake_gen2.chmod(0o755)
                bins = root / "bin"
                bins.mkdir()
                calls = root / "modprobe_calls"
                probe = bins / "modprobe"
                probe.write_text(MODPROBE_STUB)
                probe.chmod(0o755)
                env = {
                    **os.environ,
                    "PATH": f"{bins}:{os.environ['PATH']}",
                    "CMP40_GEN2_SCRIPT": str(fake_gen2),
                    "CMP40_GUARD_FILE": str(guard),
                    "CMP40_SYS_PCI": str(pci),
                    "CMP40_SYS_MODULE": str(mod),
                    "TEST_CALLS": str(calls),
                    "TEST_UNLOAD": "fail" if case == "unload-fail" else "ok",
                    "TEST_NVIDIA": "fail" if case == "nvidia-fail" else "ok",
                }
                if case == "explicit-gpu-multi":
                    env["CMP40_GPU"] = "0000:02:00.0"
                res = subprocess.run(["bash", str(GEN2_BOOT)], capture_output=True, text=True, env=env)
                if case in ("unloaded-ok", "unload-completed-ok", "explicit-gpu-multi"):
                    self.assertEqual(res.returncode, 0, res)
                    expected_gpu = "0000:02:00.0" if case == "explicit-gpu-multi" else "0000:01:00.0"
                    self.assertEqual(gen2_out.read_text().strip(), f"--gpu {expected_gpu}")
                    expected_calls = ["-r cmp40_preboot", "nvidia"] if case == "unload-completed-ok" else ["nvidia"]
                    self.assertEqual(calls.read_text().splitlines(), expected_calls)
                else:
                    self.assertNotEqual(res.returncode, 0, res)
                    self.assertFalse(gen2_out.exists())
                    if case in ("retained-refuse", "unlock-error-refuse", "wrong-mode-refuse", "guard-exists"):
                        self.assertFalse(calls.exists())

    def test_systemd_gen3_boot_wrapper(self):
        unit_text = GEN3_SERVICE.read_text()
        self.assertIn("ConditionKernelCommandLine=!cmp40.skip", unit_text)
        self.assertIn("ConditionKernelCommandLine=!cmp40.nogen3", unit_text)
        cases = (
            "unloaded-ok", "unload-completed-ok", "explicit-gpu-multi",
            "no-gpu", "two-gpus", "guard-exists", "retained-refuse",
            "unlock-error-refuse", "gen3-not-ready-refuse", "wrong-mode-refuse", "unload-fail", "nvidia-fail",
        )
        for case in cases:
            with self.subTest(case=case), tempfile.TemporaryDirectory(prefix="cmp40-gen3boot-") as directory:
                root = Path(directory)
                pci = root / "pci"
                pci.mkdir()
                count = 0 if case == "no-gpu" else 2 if case in ("two-gpus", "explicit-gpu-multi") else 1
                for i in range(count):
                    dev = pci / f"0000:0{i + 1}:00.0"
                    dev.mkdir()
                    (dev / "vendor").write_text("0x10de\n")
                    (dev / "device").write_text("0x1f0b\n")
                mod = root / "mod"
                if case in ("unload-completed-ok", "retained-refuse", "unlock-error-refuse",
                            "gen3-not-ready-refuse", "wrong-mode-refuse", "unload-fail"):
                    params = mod / "parameters"
                    params.mkdir(parents=True)
                    (params / "mode").write_text("inspect\n" if case == "wrong-mode-refuse" else "unlock\n")
                    (params / "unlock_error").write_text("-5\n" if case == "unlock-error-refuse" else "0\n")
                    (params / "resources_retained").write_text("Y\n" if case == "retained-refuse" else "N\n")
                    (params / "gen3").write_text("Y\n")
                    (params / "gen3_ready").write_text("N\n" if case == "gen3-not-ready-refuse" else "Y\n")
                guard = root / "guard.conf"
                if case == "guard-exists":
                    guard.write_text("blocked\n")
                gen3_out = root / "gen3_calls"
                fake_gen3 = root / "gen3.sh"
                fake_gen3.write_text(f'#!/usr/bin/env bash\nprintf "%s\\n" "$*" > "{gen3_out}"\n')
                fake_gen3.chmod(0o755)
                fake_tool = root / "cmp40_pcie_speed"
                fake_tool.write_text("#!/usr/bin/env bash\nexit 0\n")
                fake_tool.chmod(0o755)
                bins = root / "bin"
                bins.mkdir()
                calls = root / "modprobe_calls"
                probe = bins / "modprobe"
                probe.write_text(MODPROBE_STUB)
                probe.chmod(0o755)
                env = {
                    **os.environ,
                    "PATH": f"{bins}:{os.environ['PATH']}",
                    "CMP40_GEN3_SCRIPT": str(fake_gen3),
                    "CMP40_SPEED_TOOL": str(fake_tool),
                    "CMP40_GUARD_FILE": str(guard),
                    "CMP40_SYS_PCI": str(pci),
                    "CMP40_SYS_MODULE": str(mod),
                    "TEST_CALLS": str(calls),
                    "TEST_UNLOAD": "fail" if case == "unload-fail" else "ok",
                    "TEST_NVIDIA": "fail" if case == "nvidia-fail" else "ok",
                }
                if case == "explicit-gpu-multi":
                    env["CMP40_GPU"] = "0000:02:00.0"
                res = subprocess.run(["bash", str(GEN3_BOOT)], capture_output=True, text=True, env=env)
                if case in ("unloaded-ok", "unload-completed-ok", "explicit-gpu-multi"):
                    self.assertEqual(res.returncode, 0, res)
                    expected_gpu = "0000:02:00.0" if case == "explicit-gpu-multi" else "0000:01:00.0"
                    self.assertEqual(gen3_out.read_text().strip(), f"--gpu {expected_gpu} --speed-tool {fake_tool}")
                    expected_calls = ["-r cmp40_preboot", "nvidia"] if case == "unload-completed-ok" else ["nvidia"]
                    self.assertEqual(calls.read_text().splitlines(), expected_calls)
                else:
                    self.assertNotEqual(res.returncode, 0, res)
                    self.assertFalse(gen3_out.exists())
                    if case in ("retained-refuse", "unlock-error-refuse", "gen3-not-ready-refuse",
                                "wrong-mode-refuse", "guard-exists"):
                        self.assertFalse(calls.exists())


if __name__ == "__main__":
    unittest.main(verbosity=2)
