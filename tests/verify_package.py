"""Exercise integrity checks and reproducibility without requiring a signing key."""
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
from package_preview import archive, checksum, require, verify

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
