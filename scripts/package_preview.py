"""Build a deterministic unsigned preview ZIP from the already tested native binary."""
import hashlib
import io
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
import tempfile
import zipfile


def require(condition, message):
    if not condition:
        raise ValueError(message)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def checksum(name, data):
    return f"{digest(data)}  {name}\n".encode("ascii")


def package(exe, revision, target):
    # Never include a working directory, a provider log or the source tree.
    require(re.fullmatch("[a-f0-9]{40}", revision), "invalid checkout SHA")
    require(target in ("windows", "linux"), "expected Windows or Linux")
    require(exe.name == ("roy.exe" if target == "windows" else "roy"), "unexpected filename")
    require(exe.is_file() and not exe.is_symlink(), "expected a regular executable")
    binary = exe.read_bytes()
    require(binary.startswith(b"MZ" if target == "windows" else b"\x7fELF"), "incorrect executable format")
    build = json.loads(subprocess.check_output([str(exe.resolve()), "build-info"], timeout=10))
    version = build["version"]
    require(re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version), "invalid executable version")
    require(build == dict(version=version, revision=revision, backend="stdlib-preview",
                          arch="amd64", os=target, ipc="6"), "wrong revision, platform, backend or IPC")
    require(subprocess.check_output([str(exe.resolve()), "--version"], timeout=10).decode().strip()
            == "Roy Terminal " + version, "version mismatch")
    name = f"Roy-Terminal-v{version}-zero-preview-{target}-x64-{revision[:12]}.zip"
    build.update(channel="preview", signed=False, executable=exe.name, sha256=digest(binary))
    payload = {exe.name: binary, exe.name + ".sha256": checksum(exe.name, binary),
               "build-info.json": (json.dumps(build, sort_keys=True, indent=2)+"\n").encode()}
    for doc in ("README.md", "BUILD.md", "HERDR-PARITY.md", "THIRD_PARTY_NOTICES.txt",
                "tests/ACCEPTANCE-NATIVE.md", "tests/benchmark-linux.ndjson", "LICENSE"):
        path = Path(doc)
        if doc == "LICENSE" and not path.exists():
            continue
        require(path.is_file() and not path.is_symlink(), "missing or invalid " + doc)
        payload[doc] = path.read_bytes()
    payload["SHA256SUMS"] = b"".join(checksum(k, v) for k, v in sorted(payload.items()))
    return name, payload


def archive(payload, executable):
    # Uncompressed inner ZIP: exact bytes independent of zlib, locale and host
    # timestamps. Actions compresses the outer artifact for transfer/storage.
    output = io.BytesIO()
    with zipfile.ZipFile(output, "w") as z:
        for name, data in sorted(payload.items()):
            info = zipfile.ZipInfo(name, (1980, 1, 1, 0, 0, 0))
            info.create_system = 3
            info.external_attr = (stat.S_IFREG | (0o755 if name == executable else 0o644)) << 16
            z.writestr(info, data)
    return output.getvalue()


def verify(raw, payload):
    with zipfile.ZipFile(io.BytesIO(raw)) as z:
        require(z.namelist() == sorted(payload), "unexpected archive entries")
        for entry, content in payload.items():
            require(z.read(entry) == content, "archive content mismatch")
        manifest = b"".join(checksum(n, z.read(n)) for n in z.namelist() if n != "SHA256SUMS")
        require(z.read("SHA256SUMS") == manifest, "invalid inner checksums")


def main(exe):
    revision = subprocess.check_output(["git", "rev-parse", "HEAD"], text=True).strip()
    require(os.environ.get("GITHUB_SHA", revision) == revision, "checkout does not match workflow")
    target = "windows" if sys.platform == "win32" else "linux"
    name, payload = package(exe, revision, target)
    raw = archive(payload, exe.name)
    require(raw == archive(dict(reversed(list(payload.items()))), exe.name), "unstable archive")
    verify(raw, payload)
    with tempfile.TemporaryDirectory() as tmp:
        installed = Path(tmp) / exe.name
        with zipfile.ZipFile(io.BytesIO(raw)) as z:
            installed.write_bytes(z.read(exe.name))
        installed.chmod(0o755)
        subprocess.run([sys.executable, "scripts/smoke.py", str(installed)], check=True, timeout=60)
        # Exercise the extracted executable itself through the host OS PTY.
        # The separate smoke above intentionally checks 503 without a daemon.
        env = dict(os.environ, ROY_PACKAGED_EXE=str(installed.resolve()))
        subprocess.run(["go", "test", "-mod=readonly", "-count=1", "-timeout=75s",
                        "-v", "-run", "^TestPackagedShell$", "./tests"],
                       check=True, timeout=120, env=env)
    output = Path("dist/packages")
    output.mkdir(parents=True, exist_ok=True)
    (output/name).write_bytes(raw)
    (output/(name+".sha256")).write_bytes(checksum(name, raw))
    print(f"Unsigned preview: {digest(raw)}  {name}")


if __name__ == "__main__":
    main(Path(sys.argv[1]))
