"""Exercise integrity checks and reproducibility without requiring a signing key."""
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
from package_preview import archive, checksum, package_identity, require, verify

payload = {"roy": b"program", "SHA256SUMS": checksum("roy", b"program")}
raw = archive(payload, "roy")
verify(raw, payload)
require(raw == archive(dict(reversed(list(payload.items()))), "roy"), "unstable ZIP order")
for changed in (dict(payload, roy=b"wrong bytes"), dict(payload, extra=b"unexpected")):
    try:
        verify(archive(changed, "roy"), changed)
    except ValueError:
        pass
    else:
        raise AssertionError("checksum test accepted changed contents")
print("PASS: deterministic order and rejection of altered or extra payload")

for target in ("windows", "linux"):
    args = ("1.20.3", "a"*40, target)
    require(package_identity(*args) ==
            ("preview", f"Roy-Terminal-v1.20.3-zero-preview-{target}-x64-aaaaaaaaaaaa.zip"),
            "preview regression")
    require(package_identity(*args, "v1.20.3") ==
            ("release", f"Roy-Terminal-v1.20.3-{target}-x64.zip"),
            "wrong release filename or channel")
    for invalid in ("", "1.20.3", "v1.20.4", "v1.20.3-rc.1", "v1.20.3\n", "v1.20.3/extra", "v01.20.3"):
        try:
            package_identity(*args, invalid)
        except ValueError:
            continue
        raise AssertionError(f"accepted invalid tag {invalid!r}")
print("PASS: preview naming, release names and rejection of wrong or malformed tags")
