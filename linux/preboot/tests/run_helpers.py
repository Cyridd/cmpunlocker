#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-2.0-only
"""Exercise the driver helpers with private sysfs and command fixtures."""
from pathlib import Path
import subprocess
import tempfile

source = Path(__file__).resolve().parents[1] / "common.sh"
with tempfile.TemporaryDirectory(prefix="cmp40-gsp-test-") as directory:
    root = Path(directory)
    sys_file, proc_file = root / "sys-param", root / "proc-params"
    for sys_value, proc_value, expected in (
        ("0\n", "EnableGpuFirmware: 1\n", "0"),
        ("1\n", "EnableGpuFirmware: 0\n", "1"),
        (None, "OtherParam: 1\nEnableGpuFirmware: 0\n", "0"),
        (None, "EnableGpuFirmware: 1\n", "1"),
        (None, "OtherParam: 0\n", None),
        (None, None, None),
    ):
        for path, value in ((sys_file, sys_value), (proc_file, proc_value)):
            if value is None:
                path.unlink(missing_ok=True)
            else:
                path.write_text(value)
        result = subprocess.run(
            ["bash", "-c", 'source "$1"; cmp40_gsp_setting "$2" "$3"',
             "test", str(source), str(sys_file), str(proc_file)],
            capture_output=True, text=True, check=False,
        )
        if expected is None:
            assert result.returncode != 0, result
        else:
            assert result.returncode == 0 and result.stdout.strip() == expected, result
print("GSP setting reader: 6 stock/GRID cases passed")

# Run the manual helper against a private sysfs tree. Record all modprobe
# arguments so an explicit GSP override fails the test even if it is zero.
unlock = (source.parent / "unlock.sh").read_text()
unlock = unlock.replace("/sys/", "./sys/").replace("((EUID == 0))", "true")
mocks = """
modinfo() { echo NVIDIA; }
modprobe() {
    echo "$*" >> calls
    if [[ $1 == cmp40_preboot ]]; then
        mkdir -p sys/module/cmp40_preboot/parameters
        echo 0 > sys/module/cmp40_preboot/parameters/unlock_error
        echo N > sys/module/cmp40_preboot/parameters/resources_retained
        echo Y > sys/module/cmp40_preboot/parameters/gen3_ready
        echo Y > sys/module/cmp40_preboot/parameters/display_ready
    fi
}
"""
for load_nvidia in (False, True):
    with tempfile.TemporaryDirectory(prefix="cmp40-unlock-test-") as directory:
        root = Path(directory)
        gpu = "0000:01:00.0"
        device = root / "sys/bus/pci/devices" / gpu
        device.mkdir(parents=True)
        (device / "vendor").write_text("0x10de\n")
        (device / "device").write_text("0x1f0b\n")
        args = ["--gpu", gpu]
        if load_nvidia:
            args.append("--load-nvidia")
        subprocess.run(["bash", "-c", mocks + unlock, "unlock.sh", *args],
                       cwd=root, capture_output=True, text=True, check=True)
        calls = (root / "calls").read_text().splitlines()
        assert calls[0].startswith("cmp40_preboot ") and "gen3=0" in calls[0], calls
        assert calls[1:] == (["nvidia"] if load_nvidia else []), calls

    with tempfile.TemporaryDirectory(prefix="cmp40-unlock-gen3-test-") as directory:
        root = Path(directory)
        gpu = "0000:01:00.0"
        device = root / "sys/bus/pci/devices" / gpu
        device.mkdir(parents=True)
        (device / "vendor").write_text("0x10de\n")
        (device / "device").write_text("0x1f0b\n")
        args = ["--gpu", gpu, "--gen3"]
        if load_nvidia:
            args.append("--load-nvidia")
        subprocess.run(["bash", "-c", mocks + unlock, "unlock.sh", *args],
                       cwd=root, capture_output=True, text=True, check=True)
        calls = (root / "calls").read_text().splitlines()
        assert calls[0].startswith("cmp40_preboot ") and "gen3=1" in calls[0], calls
        expected_nv = (["nvidia NVreg_EnablePCIeGen3=1 NVreg_RegistryDwords=RMPcieLinkSpeed=0x5"]
                       if load_nvidia else [])
        assert calls[1:] == expected_nv, calls

with tempfile.TemporaryDirectory(prefix="cmp40-unlock-conflict-") as directory:
    res = subprocess.run(
        ["bash", "-c", mocks + unlock, "unlock.sh", "--gpu", "0000:01:00.0", "--gen3", "--gen2", "retrain"],
        cwd=directory, capture_output=True, text=True, check=False,
    )
    assert res.returncode != 0 and "cannot be combined" in res.stderr, res
    res = subprocess.run(
        ["bash", "-c", mocks + unlock, "unlock.sh", "--gpu", "0000:01:00.0", "--display"],
        cwd=directory, capture_output=True, text=True, check=False,
    )
    assert res.returncode != 0 and "--display requires --gen3" in res.stderr, res

with tempfile.TemporaryDirectory(prefix="cmp40-unlock-display-test-") as directory:
    root = Path(directory)
    gpu = "0000:01:00.0"
    device = root / "sys/bus/pci/devices" / gpu
    device.mkdir(parents=True)
    (device / "vendor").write_text("0x10de\n")
    (device / "device").write_text("0x1f0b\n")
    subprocess.run(["bash", "-c", mocks + unlock, "unlock.sh", "--gpu", gpu, "--gen3", "--display"],
                   cwd=root, capture_output=True, text=True, check=True)
    calls = (root / "calls").read_text().splitlines()
    assert calls[0].startswith("cmp40_preboot ") and "gen3=1" in calls[0] and "display=1" in calls[0], calls
print("Manual unlock helper: optional NVIDIA load, Gen3 and display options passed")

# Exercise the Gen2 shell preflight without a GPU or a loadable kernel module.
gen2 = (source.parent / "gen2.sh").read_text()
gen2 = gen2.replace("/sys/", "./sys/").replace("/proc/", "./proc/").replace("((EUID == 0))", "true")
gen2_mocks = """
nvidia-smi() { [[ $1 == -i && $3 == -q && $driver_health == ok ]] || return 1; echo "$report"; }
setpci() { echo "$link"; }
modinfo() { echo fixture; }
modprobe() { return 1; }
insmod() { return 1; }
rmmod() { return 1; }
fuser() { return 1; }
"""
with tempfile.TemporaryDirectory(prefix="cmp40-gen2-helper-") as directory:
    root = Path(directory)
    gpu = "0000:01:00.0"
    device = root / "sys/bus/pci/devices" / gpu
    device.mkdir(parents=True)
    (device / "vendor").write_text("0x10de\n")
    (device / "device").write_text("0x1f0b\n")
    (device / "driver").symlink_to("nvidia")
    version = root / "proc/driver/nvidia/version"
    version.parent.mkdir(parents=True)
    version.write_text("NVIDIA proprietary driver\n")
    for report in ("GSP Firmware Version : N/A", "GSP Firmware Version : 620.70.06", ""):
        for health, link, expected in (
            ("ok", "0102", "already has an active Gen2 link"),
            ("ok", "0101", "pre-driver module/kernel mismatch"),
            ("failed", "0102", "NVIDIA is not responding"),
        ):
            wrapper = 'report=$1; driver_health=$2; link=$3; shift 3\n' + gen2_mocks + gen2
            result = subprocess.run(["bash", "-c", wrapper, "gen2.sh", report, health, link, "--gpu", gpu],
                                    cwd=root, capture_output=True, text=True)
            assert (result.returncode == 0) == (health == "ok" and link == "0102"), result
            assert expected in result.stdout + result.stderr, result
print("Gen2 helper: 9 driver health and link cases passed without GSP settings")

# Exercise the Gen3 shell helper and cmp40_pcie_speed CLI validation offline.
gen3 = (source.parent / "gen3.sh").read_text()
gen3 = gen3.replace("/sys/", "./sys/").replace("((EUID == 0))", "true")
gen3_mocks = """
nvidia-smi() { [[ $driver_health == ok ]] || return 1; return 0; }
setpci() {
    case "$3" in
        CAP_EXP+0c.L) echo "$lcap" ;;
        CAP_EXP+2c.L) echo "$lcap2" ;;
        CAP_EXP+12.W)
            if [[ -f ./trained ]]; then echo "$post_link"; else echo "$pre_link"; fi ;;
        *) return 1 ;;
    esac
}
"""
with tempfile.TemporaryDirectory(prefix="cmp40-gen3-helper-") as directory:
    root = Path(directory)
    gpu = "0000:01:00.0"
    device = root / "sys/bus/pci/devices" / gpu
    device.mkdir(parents=True)
    (device / "vendor").write_text("0x10de\n")
    (device / "device").write_text("0x1f0b\n")
    (device / "driver").symlink_to("nvidia")
    fake_tool = root / "fake_speed"
    fake_tool.write_text("#!/usr/bin/env bash\necho \"$*\" > ./speed_args\ntouch ./trained\nexit \"${TOOL_RC:-0}\"\n")
    fake_tool.chmod(0o755)
    for case_name, health, lcap, lcap2, pre_link, post_link, tool_rc, ok, expected in (
        ("already_gen3", "ok", "00453d03", "0000000e", "1103", "1103", "0", True, "already has an active Gen3 link"),
        ("no_gen3_cap", "ok", "00453d01", "00000002", "1101", "1101", "0", False, "does not advertise Gen3 capability"),
        ("driver_down", "failed", "00453d03", "0000000e", "1101", "1103", "0", False, "NVIDIA is not responding"),
        ("train_ok", "ok", "00453d03", "0000000e", "1101", "1103", "0", True, "Gen3 trained successfully"),
        ("train_stays_gen1", "ok", "00453d03", "0000000e", "1101", "1101", "0", False, "did not settle at Gen3"),
        ("tool_fails", "ok", "00453d03", "0000000e", "1101", "1103", "1", False, "SET_PCIE_SPEED failed"),
    ):
        (root / "trained").unlink(missing_ok=True)
        (root / "speed_args").unlink(missing_ok=True)
        wrapper = (
            'driver_health=$1; lcap=$2; lcap2=$3; pre_link=$4; post_link=$5; '
            'export TOOL_RC=$6; shift 6\n' + gen3_mocks + gen3
        )
        result = subprocess.run(
            ["bash", "-c", wrapper, "gen3.sh",
             health, lcap, lcap2, pre_link, post_link, tool_rc,
             "--gpu", gpu, "--speed-tool", str(fake_tool)],
            cwd=root, capture_output=True, text=True,
        )
        assert (result.returncode == 0) == ok, (case_name, result)
        assert expected in result.stdout + result.stderr, (case_name, result)
        if case_name == "train_ok":
            assert (root / "speed_args").read_text().strip() == f"--gpu {gpu} 2 3"

speed_bin = source.parent / "build/cmp40_pcie_speed"
if speed_bin.exists():
    r_help = subprocess.run([str(speed_bin), "--help"], capture_output=True, text=True)
    assert r_help.returncode == 0 and "Usage:" in r_help.stderr, r_help
    r_bad_bdf = subprocess.run([str(speed_bin), "--gpu", "0000:10:00.X"], capture_output=True, text=True)
    assert r_bad_bdf.returncode == 2, r_bad_bdf
    r_bad_spd = subprocess.run([str(speed_bin), "--gpu", "0000:10:00.0", "4"], capture_output=True, text=True)
    assert r_bad_spd.returncode == 2, r_bad_spd
    r_bad_ret = subprocess.run([str(speed_bin), "--gpu", "0000:10:00.0", "--retries", "999"], capture_output=True, text=True)
    assert r_bad_ret.returncode == 2, r_bad_ret
    r_bad_dly = subprocess.run([str(speed_bin), "--gpu", "0000:10:00.0", "--retry-delay-ms", "0"], capture_output=True, text=True)
    assert r_bad_dly.returncode == 2, r_bad_dly
print("Gen3 helper: 6 link/capability cases and speed-tool CLI checks passed")
