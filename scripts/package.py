"""Build the Windows ARM64 gift and the matching offline firmware restore ZIP."""
import hashlib
import os
from pathlib import Path
import struct
import subprocess
import tempfile
from urllib.request import urlopen
import zipfile

ROOT = Path(__file__).resolve().parents[1]
DIST = ROOT / "dist"
UF2 = ROOT / "firmware/runtime/adafruit-circuitpython-adafruit_neokey_trinkey_m0-en_US-10.3.2.uf2"
UF2_SHA = "0617adf1168c9c57ca14ef9cd7ea9d18d9c2df3643ac62bc3ef5f4c0cf8bcaa9"
UF2_URL = f"https://downloads.circuitpython.org/bin/adafruit_neokey_trinkey_m0/en_US/{UF2.name}"


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def fetch_runtime():
    if UF2.is_file():
        if digest(UF2) != UF2_SHA:
            raise ValueError(f"{UF2} has an unexpected checksum. Move it aside and run this build again.")
        return
    print(f"Downloading {UF2.name}", flush=True)
    with urlopen(UF2_URL, timeout=30) as response:
        data = response.read(512 * 1024)
    if hashlib.sha256(data).hexdigest() != UF2_SHA:
        raise ValueError("Downloaded NeoKey runtime does not match the pinned CircuitPython checksum")
    with tempfile.NamedTemporaryFile(dir=UF2.parent, delete=False) as temporary:
        temporary.write(data)
        staging = Path(temporary.name)
    staging.replace(UF2)


def archive(path, files):
    # Fixed metadata keeps identical inputs byte-for-byte reproducible.
    with zipfile.ZipFile(path, "w") as out:
        for name, source in sorted(files.items()):
            info = zipfile.ZipInfo(name)
            info.compress_type = zipfile.ZIP_DEFLATED
            info.create_system = 3
            info.external_attr = 0o100644 << 16
            out.writestr(info, source.read_bytes())
    with zipfile.ZipFile(path) as check:
        if check.testzip() is not None:
            raise ValueError(f"ZIP integrity check failed for {path}")


def main():
    fetch_runtime()
    DIST.mkdir(exist_ok=True)
    exe = DIST / "agentkey.exe"
    env = dict(os.environ, CGO_ENABLED="0", GOOS="windows", GOARCH="arm64")
    subprocess.run(["go", "build", "-buildvcs=false", "-trimpath", "-ldflags=-s -w",
                    "-o", str(exe), "./cmd/agentkey"], cwd=ROOT, env=env, check=True)
    data = exe.read_bytes()
    pe = struct.unpack_from("<I", data, 0x3c)[0]
    if data[pe:pe + 6] != b"PE\0\0\x64\xaa":
        raise ValueError("expected an ARM64 PE executable")

    license_file = ROOT / "LICENSE"
    flash = ROOT / "scripts/flash-neokey.ps1"
    restore = {UF2.name: UF2, "boot.py": ROOT / "firmware/boot.py",
               "code.py": ROOT / "firmware/code.py", "RESTORE.md": ROOT / "docs/RESTORE.md",
               "flash-neokey.ps1": flash, "LICENSE": license_file,
               "CircuitPython-LICENSE.txt": ROOT / "firmware/runtime/LICENSE.txt"}
    restore_zip = DIST / "agent-key-restore.zip"
    archive(restore_zip, restore)

    gift = {"agentkey.exe": exe, "QUICKSTART.md": ROOT / "docs/QUICKSTART.md",
            "flash-neokey.ps1": flash, "LICENSE": license_file}
    gift.update({f"restore/{name}": source for name, source in restore.items()
                 if name not in gift})
    gift["licenses/Go.txt"] = ROOT / "licenses/Go.txt"
    for module in ("github.com/Microsoft/go-winio", "go.bug.st/serial",
                   "github.com/creack/goselect", "golang.org/x/sys"):
        directory = subprocess.check_output(["go", "list", "-m", "-f", "{{.Dir}}", module],
                                            cwd=ROOT, env=env, text=True).strip()
        licenses = sorted(p for p in Path(directory).iterdir()
                          if p.name.upper().startswith("LICENSE") and p.is_file())
        if not licenses:
            raise ValueError(f"Missing license for {module}")
        for dependency_license in licenses:
            gift[f"licenses/{module}/{dependency_license.name}"] = dependency_license
    gift_zip = DIST / "agent-key-windows-arm64.zip"
    archive(gift_zip, gift)
    wsl_zip = DIST / "agent-key-wsl-test.zip"
    archive(wsl_zip, {"wsl_demo.py": ROOT / "tests/agents/wsl_demo.py",
                      "model.py": ROOT / "tests/agents/model.py", "LICENSE": license_file})
    checksums = "".join(f"{digest(p)}  {p.name}\n" for p in (exe, gift_zip, restore_zip, wsl_zip))
    (DIST / "SHA256SUMS").write_bytes(checksums.encode("ascii"))
    print(checksums, end="")


if __name__ == "__main__":
    main()
