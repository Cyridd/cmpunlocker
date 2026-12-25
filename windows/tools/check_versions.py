"""Check the Windows release versions and, optionally, the Git tag (Python 3.11+)."""

import argparse
import re
import tomllib
from pathlib import Path


WINDOWS = Path(__file__).resolve().parents[1]


def read(path):
    return (WINDOWS / path).read_text(encoding="utf-8")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--tag", help="Expected release tag, including the leading v")
    args = parser.parse_args()
    workspace = tomllib.loads(read("efi-rust/Cargo.toml"))["workspace"]
    version = workspace["package"]["version"]
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version):
        parser.error("Expected X.Y.Z in the EFI workspace")
    tag = f"v{version}"
    if args.tag is not None and args.tag != tag:
        parser.error(f"Release tag must match the EFI version ({tag})")

    packages = tomllib.loads(read("efi-rust/Cargo.lock"))["package"]
    for member in workspace["members"]:
        package = tomllib.loads(read(f"efi-rust/{member}/Cargo.toml"))["package"]
        name = package["name"]
        locked = [p["version"] for p in packages if p["name"] == name]
        if package["version"] != {"workspace": True} or locked != [version]:
            parser.error(f"{name} must use workspace version {version} in Cargo.toml and Cargo.lock")

    for path, constant, expected in (
        ("tools/40hxcore/i18n.go", "Version", tag),
        ("tools/winres_gen/main.go", "windowsVersion", f"{version}.0"),
    ):
        values = re.findall(rf'^const {constant} = "([^"]+)"$', read(path), re.MULTILINE)
        if values != [expected]:
            parser.error(f"Expected {constant} = {expected} in {path}")

    usb = read("release-files/make_usb_efi.bat")
    if set(re.findall(r"\bv[0-9]+\.[0-9]+\.[0-9]+\b", usb)) != {tag}:
        parser.error(f"Expected {tag} in make_usb_efi.bat")
    print(f"Windows and EFI versions match {tag}")


if __name__ == "__main__":
    main()
