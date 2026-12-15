"""Offline smoke of the packaged Windows/Linux executable, isolated from user state."""
from http.client import HTTPConnection
import json
import os
from pathlib import Path
import secrets
import socket
import subprocess
import sys
import tempfile
import time


def smoke(exe, home):
    key = secrets.token_urlsafe(32)
    env = dict(os.environ, HOME=home, USERPROFILE=home, ROY_API_TOKEN=key)
    for args, marker in [(["--version"], b"Roy Terminal "), (["doctor"], b"shell: available")]:
        result = subprocess.run([exe, *args], cwd=home, env=env, timeout=12,
                                check=True, capture_output=True)
        if marker not in result.stdout or key.encode() in result.stdout + result.stderr:
            raise AssertionError("Unexpected CLI response")
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]

    def request(path, authenticated=False):
        conn = HTTPConnection("127.0.0.1", port, timeout=3)
        try:
            auth = {"Authorization": "Bearer " + key} if authenticated else {}
            conn.request("GET", path, headers=auth)
            response = conn.getresponse()
            body = response.read()
            if key.encode() in body or response.getheader("Cache-Control") != "no-store":
                raise AssertionError("Unsafe HTTP response")
            return response.status, body
        finally:
            conn.close()

    proc = subprocess.Popen([exe, "serve", str(port)], env=env, cwd=home,
                            stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    try:
        deadline = time.monotonic() + 12
        while True:
            if proc.poll() is not None:
                raise AssertionError("HTTP service exited at startup")
            try:
                status, body = request("/health", True)
                break
            except ConnectionRefusedError:
                if time.monotonic() >= deadline:
                    raise
                time.sleep(.08)
        if status != 200 or json.loads(body).get("ok") is not True:
            raise AssertionError("Unexpected /health")
        for path, auth, expected in [("/", False, 200), ("/board.js", False, 200),
                                     ("/board.css", False, 200), ("/health", False, 401),
                                     ("/api/v1/sessions", False, 401),
                                     ("/api/v1/sessions", True, 503)]:
            status, _ = request(path, auth)
            if status != expected:
                raise AssertionError(f"{path}: {status}, expected {expected}")
        print(f"CLI + loopback smoke: {exe.name} passed")
    finally:
        if proc.poll() is None:
            proc.terminate()
        try:
            out, err = proc.communicate(timeout=5)
        except subprocess.TimeoutExpired:
            proc.kill()
            out, err = proc.communicate()
        if key.encode() in out + err:
            raise AssertionError("Caller-supplied access token should never be printed")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="roy-smoke-") as base:
        smoke(Path(sys.argv[1]).resolve(strict=True), base)
