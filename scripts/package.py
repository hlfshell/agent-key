"""Build Windows and Linux agent-key releases and the firmware restore ZIP."""
import hashlib
import os
import shutil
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
            info.external_attr = (0o100755 if source.suffix == ".sh" or name == "agentkey" else 0o100644) << 16
            out.writestr(info, source.read_bytes())
    with zipfile.ZipFile(path) as check:
        if check.testzip() is not None:
            raise ValueError(f"ZIP integrity check failed for {path}")


def build(exe, platform, arch):
    env = dict(os.environ, CGO_ENABLED="0", GOOS=platform, GOARCH=arch)
    subprocess.run(["go", "build", "-buildvcs=false", "-trimpath", "-ldflags=-s -w",
                    "-o", str(exe), "./cmd/agentkey"], cwd=ROOT, env=env, check=True)
    with exe.open("rb") as f:
        header = f.read(64)
        if platform == "windows":
            f.seek(struct.unpack_from("<I", header, 0x3c)[0])
            signature = b"PE\0\0" + struct.pack("<H", {"amd64": 0x8664, "arm64": 0xaa64}[arch])
            valid = f.read(6) == signature
        else:
            machine = {"amd64": 62, "arm64": 183}[arch]
            valid = header[:6] == b"\x7fELF\x02\x01" and struct.unpack_from("<H", header, 18)[0] == machine
    if not valid:
        raise ValueError(f"expected a {platform} {arch} executable")


def licenses(platform):
    files = {"licenses/Go.txt": ROOT / "licenses/Go.txt"}
    modules = ["go.bug.st/serial", "github.com/creack/goselect", "golang.org/x/sys"]
    if platform == "windows":
        modules.append("github.com/Microsoft/go-winio")
    else:
        modules.append("github.com/pelletier/go-toml/v2")
        for notice in (ROOT / "cmd/agentkey/dashboard/fonts").glob("*-OFL.txt"):
            files[f"licenses/fonts/{notice.name}"] = notice
    for module in modules:
        directory = subprocess.check_output(["go", "list", "-m", "-f", "{{.Dir}}", module],
                                            cwd=ROOT, text=True).strip()
        notices = [p for p in Path(directory).iterdir() if p.name.upper().startswith("LICENSE") and p.is_file()]
        if not directory or not notices:
            raise ValueError(f"Missing license for {module}")
        for notice in notices:
            files[f"licenses/{module}/{notice.name}"] = notice
    return files


def main():
    fetch_runtime()
    DIST.mkdir(exist_ok=True)
    license_file = ROOT / "LICENSE"
    firmware = {name: ROOT / "firmware" / name for name in ("boot.py", "key_lights.py", "code.py")}
    firmware.update({UF2.name: UF2, "RESTORE.md": ROOT / "docs/RESTORE.md",
                     "CircuitPython-LICENSE.txt": ROOT / "firmware/runtime/LICENSE.txt"})
    linux = {name: ROOT / "scripts" / name for name in ("flash-neokey.sh", "test_neokey.py")}
    windows = {"flash-neokey.ps1": ROOT / "scripts/flash-neokey.ps1"}
    restore = DIST / "agent-key-restore.zip"
    archive(restore, {**firmware, **linux, **windows, "LICENSE": license_file})
    artifacts = [restore]
    with tempfile.TemporaryDirectory() as staging:
        for platform, executable, guide, tools in (
            ("linux", "agentkey", "LINUX.md", linux),
            ("windows", "agentkey.exe", "QUICKSTART.md", windows),
        ):
            files = {f"restore/{name}": source for name, source in firmware.items()}
            files.update({"LICENSE": license_file, guide: ROOT / "docs" / guide, **tools})
            for arch in ("amd64", "arm64"):
                # Keep the original standalone Windows ARM64 executable available.
                binary = (DIST if (platform, arch) == ("windows", "arm64") else Path(staging)) / executable
                build(binary, platform, arch)
                if arch == "amd64":
                    files.update(licenses(platform))
                target = DIST / f"agent-key-{platform}-{arch}.zip"
                archive(target, {**files, executable: binary})
                artifacts.append(target)
                standalone = DIST / f"agentkey-{platform}-{arch}{'.exe' if platform == 'windows' else ''}"
                shutil.copy2(binary, standalone)
                artifacts.append(standalone)
                if binary.parent == DIST:
                    artifacts.append(binary)

    wsl_zip = DIST / "agent-key-wsl-test.zip"
    archive(wsl_zip, {"wsl_demo.py": ROOT / "tests/agents/wsl_demo.py",
                      "model.py": ROOT / "tests/agents/model.py", "LICENSE": license_file})
    artifacts.append(wsl_zip)
    checksums = "".join(f"{digest(p)}  {p.name}\n" for p in artifacts)
    (DIST / "SHA256SUMS").write_bytes(checksums.encode("ascii"))
    print(checksums, end="")


if __name__ == "__main__":
    main()
