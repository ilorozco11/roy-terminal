#!/usr/bin/env python3
"""Linux: python3 -B tests/verify_codex_picker.py ./roy. No real agents/accounts."""
from pathlib import Path
import sys

from verify_claude_picker import (SECRET, Trial, Tty, active, check, cli, fixture,
                                  launched, show, shutdown, snapshot, wait_ui)

SID = "01940d7b-7916-75c5-a120-000011112222"

STUB = r'''#!/usr/bin/env python3
import json, os, pathlib, sys, time
home = pathlib.Path(os.environ["HOME"])
mode = (home / "mode").read_text()
with (home / "codex-calls").open("a") as f:
    print(" ".join(sys.argv[1:]), file=f)
assert sys.argv[1:] == ["app-server", "--listen", "stdio://", "-c", "analytics.enabled=false"]
assert not any(k in os.environ for k in ("OPENAI_API_KEY", "ROY_API_TOKEN", "DUMMY_SECRET"))
assert pathlib.Path.cwd() == home
assert os.environ["CODEX_HOME"] == str(home / "empty-codex")
if mode == "slow":
    time.sleep(15)
    sys.exit(2)
assert json.loads(input())["method"] == "initialize"
ver = "0.100.0" if mode == "old" else "0.172.0-alpha.2"
print(json.dumps({"id":1,"result":{"userAgent":"roy_terminal/"+ver}}),flush=True)
assert json.loads(input())["method"] == "initialized"
req = json.loads(input())
assert req["id"] == 2 and req["method"] == "thread/list"
params = req["params"]
assert params["limit"] == 50 and params["currentAccountOnly"] and params["useStateDbOnly"]
assert not params["archived"] and params["sourceKinds"] == ["cli"]
assert params["sortKey"] == "updated_at"
assert set(params["cwd"]) == {p["cwd"] for p in json.loads((home/".roy-terminal"/"projects.json").read_text())["projects"]}
private = "UNRENDERED_TRANSCRIPT_PLACEHOLDER"
row = dict(id="__SID__", cwd=str(home/"Other repo (test)"), updatedAt=1700000000,
           source="cli", status={"type":"active"}, ephemeral=False,
           name=private, preview=private, path=private, turns=[private])
print(json.dumps({"id":2,"result":{"data":[row],"nextCursor":"opaque"}}),flush=True)
assert sys.stdin.read() == ""
'''.replace("__SID__", SID)


def run(binary):
    t = Trial(binary)
    try:
        fixture(t)
        t.env.update(OPENAI_API_KEY=SECRET, DUMMY_SECRET=SECRET)
        (t.root / "codex").write_text(STUB)
        mode = t.root / "mode"
        mode.write_text("ok")
        snapshot(t, "offline")
        t.ui = Tty([t.binary], t.project, t.env)
        t.clients.append(t.ui)
        t.wait_count(1)
        show(t, "Claude unavailable")
        check(not t.lines("codex-calls"), "Hub auto-probed Codex")
        t.ui.send(b"o")
        wait_ui(t, lambda s: all(v in s for v in ("Codex partial", SID, "observe", "unknown", "alpha")),
                "Codex catalog unavailable without Claude")
        t.ui.send(b"\rnot-a-prompt\r")
        wait_ui(t, lambda s: "Codex history only" in s, "Enter did not show read-only guidance")
        check(active(t, 1) == "P1" and SID not in cli(t, "status"), "catalog entered pane API")
        t.ui.send(b"a")
        wait_ui(t, lambda s: "P1" in s and "all" in s, "all did not restore panes")
        t.ui.send(b"r")
        wait_ui(t, lambda s: len(t.lines("probes")) > 1, "Claude refresh failed")
        check(len(t.lines("codex-calls")) == 1, "Claude refresh probed Codex")
        mode.write_text("old")
        t.ui.send(b"o")
        wait_ui(t, lambda s: "Codex unsupported" in s, "unsupported CLI not indicated")
        mode.write_text("slow")
        t.ui.send(b"ooo")
        wait_ui(t, lambda s: len(t.lines("codex-calls")) >= 3, "slow probe not started")
        t.ui.send(b"\x1b")
        wait_ui(t, lambda s: "READY-" in s, "slow probe blocked Esc", timeout=1.5)
        check(len(t.lines("codex-calls")) == 3, "duplicate probe")
        check(not t.lines("actions") and not launched(t), "input or launch leaked to a pane")
        check(t.mark("cancelled")[0] == t.pids()[0], "terminal unresponsive")
        shutdown(t)
        print("PASS: bare roy, explicit Codex catalog, privacy, scope, offline Claude, older CLI, cancellation")
    finally:
        t.cleanup()


if __name__ == "__main__":
    run(Path(sys.argv[1]).resolve(strict=True))
