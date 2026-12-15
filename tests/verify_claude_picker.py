#!/usr/bin/env python3
"""Linux black-box PTY test for the Roy session picker. No provider accounts.

From the repo: python3 -B tests/verify_claude_picker.py ./dist/roy
Uses only the standard library and the PTY test harness in verify_native.py.
"""
import json
from pathlib import Path
import subprocess
import sys
import time
import uuid

from verify_native import Trial, Tty, CSI, check


SID = "a1a10101-8971-4182-a446-000011112222"
HISTORY = "b2b20202-8971-4182-a446-000033334444"
OUTSIDE = "c3c30303-8971-4182-a446-000055556666"
FORE = "d4d40404-8971-4182-a446-000077778888"
SECRET = "UNRENDERED_TRANSCRIPT_PLACEHOLDER"

# Captures exact argv and start directory; interactive launches exec the fixture
# shell so a marker records the actual PTY pid, not a redraw of a stale frame.
AGENT = r'''#!/usr/bin/env python3
import json, os, pathlib, sys, time
home = pathlib.Path(os.environ["HOME"])
args = sys.argv[1:]
if args == ["agents", "--json", "--all"]:
    data = (home / "snapshot").read_bytes()
    with (home / "probes").open("a") as log:
        print("probe", file=log)
    if data == b"offline":
        sys.exit(42)
    if data == b"slow":
        time.sleep(3)
        data = b"[]"
    sys.stdout.buffer.write(data)
    sys.exit(0)
with (home / "launches").open("a") as log:
    print(json.dumps([pathlib.Path(sys.argv[0]).name, os.getpid(), os.getcwd(), args]), file=log)
os.execl(str(home / "shell"), "shell")
'''


def fixture(t):
    # Do not copy the host environment or use actual provider credentials.
    for provider in ("claude", "codex"):
        stub = t.root / provider
        stub.write_text(AGENT)
        stub.chmod(0o700)
        t.env["ROY_" + provider.upper() + "_BIN"] = str(stub)
    t.env["CLAUDE_CONFIG_DIR"] = str(t.root / ".claude")
    t.env["CODEX_HOME"] = str(t.root / "empty-codex")
    folder = t.root / ".claude" / "projects" / "synthetic"
    folder.mkdir(parents=True)
    for sid in (HISTORY, SID):
        (folder / (sid + ".jsonl")).write_text(SECRET)
    t.trusted = t.root / "Other repo (test)"
    t.other = t.root / "untrusted"
    t.trusted.mkdir()
    t.other.mkdir()
    cli(t, "add", "demo", str(t.project))
    cli(t, "add", "alpha", str(t.trusted))
    cli(t, "bind", HISTORY, "alpha")
    snapshot(t, [])


def cli(t, *args):
    proc = subprocess.run([t.binary, *args], env=t.env, cwd=t.project,
                          stdin=subprocess.DEVNULL, text=True, capture_output=True,
                          check=True, timeout=6)
    check(SECRET not in proc.stdout + proc.stderr, "private provider field in CLI output")
    return proc.stdout


def snapshot(t, value):
    # Atomic replacement even if the picker refreshes in the background.
    tmp = t.root / "next-snapshot"
    tmp.write_text(value if isinstance(value, str) else json.dumps(value))
    tmp.replace(t.root / "snapshot")


def launched(t):
    return [json.loads(s) for s in t.lines("launches")]


def active(t, count=None):
    rows = json.loads(cli(t, "status"))
    check(count is None or len(rows) == count, f"expected {count} panes; got {rows}")
    focus = [r["id"] for r in rows if r["active"]]
    check(len(focus) == 1, f"expected one active pane, got {focus}")
    return focus[0]


def plain(raw):
    view = " ".join(CSI.sub(b"", raw).decode("utf-8", "replace").split())
    check(SECRET not in view, "private provider field in TUI")
    return view


def wait_ui(t, condition, msg, raw=b"", timeout=4):
    until = time.monotonic() + timeout
    while time.monotonic() < until:
        if condition(plain(raw)):
            return plain(raw)
        raw += t.ui.drain(.03)
        check(t.ui.proc.poll() is None, "unexpected TUI detach")
    raise AssertionError(msg + ": " + plain(raw)[-600:])


def shutdown(t):
    t.ui.key(b"q")
    check(t.ui.proc.wait(timeout=3) == 0, "unclean detach")
    cli(t, "stop")
    endpoint = t.root / ".roy-terminal" / "native" / "endpoint.json"
    deadline = time.monotonic() + 3
    while time.monotonic() < deadline:
        alive = []
        for pid in t.pids():
            try:
                Path(f"/proc/{pid}/exe").stat()
            except (FileNotFoundError, ProcessLookupError):
                # Linux can return ESRCH while the child is being reaped.
                continue
            alive.append(pid)
        if not alive and not endpoint.exists():
            return
        time.sleep(.03)
    raise AssertionError(f"stale endpoint or live pane processes: {alive}")


def relaunch(t, args, pane, pid):
    before = launched(t)
    t.ui.key(b"q")
    check(t.ui.proc.wait(timeout=3) == 0, "detach failed")
    t.ui = Tty([t.binary, *args], t.project, t.env)
    t.clients.append(t.ui)
    wait_ui(t, lambda s: f"READY-{pid}" in s, f"duplicate CLI did not focus {pane}")
    check(launched(t) == before and active(t, 3) == pane, "CLI duplicate launch")
    check(t.mark("cli")[0] == pid, "CLI duplicate focus went to wrong PID")


def project_case(t):
    show(t, "P1")
    t.ui.send(b"C")
    wait_ui(t, lambda s: "alpha" in s, "trusted project chooser not shown")
    search(t, "alpha")
    t.ui.send(b"\r")
    wait_ui(t, lambda s: "READY-" in s, "new agent failed")
    t.wait_count(2)
    provider, pid, cwd, args = launched(t)[0]
    check([provider, pid, cwd] == ["claude", t.pids()[1], str(t.trusted)],
          "new Claude started in the wrong project")
    check(len(args) == 2 and args[0] == "--session-id" and
          str(uuid.UUID(args[1])) == args[1], "missing explicit Claude identity")
    snapshot(t, [dict(kind="interactive", status="waiting", cwd=cwd,
                      sessionId=args[1], pid=pid, prompt=SECRET)])
    t.ui.key(b"1")
    show(t, "P2")
    select(t, args[1][:8], "P2", pid, 2, "newsession")
    check(len(launched(t)) == 1, "new session duplicated after live discovery")
    print("PASS: explicit project choice, generated Claude UUID and focus after discovery")


def refresh_case(t):
    snapshot(t, [background(t)])
    show(t, "agent-123")
    snapshot(t, "offline")
    t.ui.send(b"r")
    wait_ui(t, lambda s: "claude unavailable" in s.lower(), "missing offline warning")
    select(t, "P1", "P1", t.pids()[0], 1, "offline")
    check(not launched(t), "refresh created a provider session")
    snapshot(t, [background(t)])
    show(t, "agent-123")
    search(t, "agent-123")
    snapshot(t, [])
    t.ui.send(b"\x12")
    wait_ui(t, lambda s: "No matching sessions" in s, "row did not disappear on refresh")
    t.ui.send(b"\r")
    wait_ui(t, lambda s: "No match" in s, "Enter silently fell back to another row")
    t.ui.send(b"\x1b")
    wait_ui(t, lambda s: "READY-" in s, "cannot leave empty picker")
    check(active(t, 1) == "P1" and not launched(t), "vanished session was still activated")
    print("PASS: offline refresh keeps managed focus; vanished row cannot activate")


def show(t, *needles):
    start = t.ui.key(b"g")
    expected = ["session hub", *needles]
    return wait_ui(t, lambda s: all(needle.lower() in s.lower() for needle in expected),
                   f"picker missing {expected}", start)


def search(t, term):
    t.ui.send(b"/" + term.encode())
    wait_ui(t, lambda s: term.lower() in s.lower(), f"filter not visible: {term}")


def select(t, term, expected_pane, expected_pid, count, marker):
    search(t, term)
    t.ui.send(b"\rnot-for-the-agent\r")
    wait_ui(t, lambda s: f"READY-{expected_pid}" in s, f"failed to switch to {expected_pane}")
    check(active(t, count) == expected_pane, f"incorrect pane after searching for {term}")
    check(t.mark(marker)[0] == expected_pid, "input was routed to a different PTY")
    check(not any(line.startswith("unexpected ") for line in t.lines("actions")),
          "picker keystrokes leaked to a provider")


def open_agent(t, term, cwd, argv):
    before = len(t.pids())
    search(t, term)
    t.ui.send(b"\r")
    wait_ui(t, lambda s: "READY-" in s, f"launch failed: {term}")
    t.wait_count(before + 1)
    pid = t.pids()[-1]
    check(launched(t)[-1] == ["claude", pid, str(cwd), argv], "wrong cwd, executable or args")
    check(t.mark("opened")[0] == pid, "new PTY did not get focus")
    return active(t, before + 1), pid


def focus_case(t):
    t.ui.key(b"a")
    t.wait_count(2)
    t.ui.key(b"N")
    t.wait_count(3)
    t.ui.key(b"o")
    t.wait_count(4)
    _, claude, _, codex = t.pids()
    check(active(t, 4) == "P4", "unexpected launch focus")
    before = launched(t)
    show(t, "claude", "codex", "P2", "P4")
    select(t, "W1/T2/P2", "P2", claude, 4, "first")
    show(t, "P4")
    select(t, "codex", "P4", codex, 4, "second")
    check(launched(t) == before, "selecting a managed session launched another process")
    show(t, "P2")
    t.ui.send(b"\x1b")
    wait_ui(t, lambda s: f"READY-{codex}" in s, "Esc failed to return to prior pane")
    check(t.mark("afteresc")[0] == codex, "Esc changed focus")
    show(t, "Dự án")
    # The Unicode directory forms the common substring for all four panes.
    select(t, "Dự án", "P1", t.pids()[0], 4, "vietnamese")
    print("PASS: one client, two workspaces, Claude/Codex focus, UTF-8 filter, Esc cancel")


def background(t, **override):
    row = dict(kind="background", state="blocked", id="agent-123", cwd=str(t.trusted),
               sessionId=SID, pid=4242, prompt=SECRET)
    row.update(override)
    return row


def eligible_case(t):
    snapshot(t, [background(t)])
    show(t, "agent-123", "alpha", "attach")
    attached, apid = open_agent(t, "agent-123", t.trusted, ["attach", "agent-123"])
    show(t, HISTORY[:8], "resume")
    resumed, rpid = open_agent(t, HISTORY[:8], t.trusted, ["--resume", HISTORY])
    snapshot(t, [background(t), dict(kind="interactive", status="idle",
                                    cwd=str(t.trusted), pid=rpid, sessionId=HISTORY)])
    before = launched(t)
    check(len(before) == 2 and apid != rpid, "expected two distinct Claude processes")
    show(t, "agent-123")
    select(t, "agent-123", attached, apid, 3, "reattached")
    show(t, HISTORY[:8])
    select(t, HISTORY[:8], resumed, rpid, 3, "resumed")
    check(launched(t) == before, "duplicate attach or resume spawned another process")
    relaunch(t, ["attach", "agent-123"], attached, apid)
    relaunch(t, ["resume", HISTORY], resumed, rpid)
    status = cli(t, "status")
    for private in (str(t.root), SID, HISTORY, "agent-123", SECRET):
        check(private not in status, "provider metadata leaked into public pane projection")
    print("PASS: trusted cwd + exact argv, duplicate attach/resume focus, metadata redaction")


def deny_case(t, kind):
    row = background(t)
    term = "agent-123"
    after = None
    if kind == "external":
        row = dict(kind="interactive", status="waiting", cwd=str(t.trusted),
                   sessionId=FORE, pid=4321, prompt=SECRET)
        term = FORE[:8]
    elif kind == "untrusted":
        row.update(cwd=str(t.other), sessionId=OUTSIDE)
    elif kind == "stale":
        after = [background(t, sessionId=OUTSIDE, pid=8888)]
    elif kind == "pid-change":
        after = [background(t, pid=8888)]
    elif kind == "cwd-change":
        after = [background(t, cwd=str(t.project))]
    elif kind == "unavailable":
        term = HISTORY[:8]
        after = "offline"
    elif kind == "unidentified":
        term = HISTORY[:8]
        row.update(sessionId="")
    elif kind == "symlink":
        after = [row]
    elif kind == "bad-json":
        term = HISTORY[:8]
    source = "invalid" if kind == "bad-json" else [row]
    if kind == "ambiguous":
        source.append(background(t, sessionId=OUTSIDE, pid=5678))
    snapshot(t, source)
    show(t, term)
    search(t, term)
    if after is not None:
        snapshot(t, after)
    if kind == "symlink":
        t.trusted.rename(t.root / "prior")
        t.trusted.symlink_to(t.other, target_is_directory=True)
    probes = len(t.lines("probes"))
    t.ui.send(b"\r")
    if after is not None:
        wait_ui(t, lambda s: len(t.lines("probes")) > probes, "activation skipped live re-check")
    plain(t.ui.drain(.35))
    check(not launched(t) and active(t, 1) == "P1", f"{kind}: launched unsafe pane")
    check(not t.lines("actions"), f"{kind}: input leaked to terminal underneath picker")
    t.ui.send(b"\x1b")
    wait_ui(t, lambda s: f"READY-{t.pids()[0]}" in s, "Esc did not safely close hub")
    print(f"PASS: {kind}, no extra pane or provider launch")




def identity_case(t):
    for n in (2, 3):
        t.ui.key(b"a")
        t.wait_count(n)
    first, second = launched(t)
    check(first[3] != second[3], "two Claude tabs share a UUID")
    snapshot(t, [
        dict(kind="interactive", status="idle", cwd=first[2], sessionId=first[3][1], pid=first[1]),
        dict(kind="interactive", status="waiting", waitingFor="permission prompt",
             cwd=second[2], sessionId=second[3][1], pid=second[1]),
        background(t, status="idle", waitingFor=SECRET, sessionId="", cwd=second[2]),
    ])
    t.ui.key(b"1")
    show(t, "permission prompt", "agent-123", "blocked")
    t.ui.send(b"b")
    wait_ui(t, lambda s: "/2 blocked" in s, "attention filter lost blocked jobs")
    select(t, "permission prompt", "P3", second[1], 3, "permission")
    show(t, first[3][1][:8])
    select(t, first[3][1][:8], "P2", first[1], 3, "samecwd")
    check(len(launched(t)) == 2, "same project sessions incorrectly duplicated")
    old = first[3][1]
    (t.root / ".claude" / "projects" / "synthetic" / (old + ".jsonl")).write_text(SECRET)
    # Simulate /resume while the exact same interactive Claude process survives.
    snapshot(t, [dict(kind="interactive", status="waiting", waitingFor="dialog open",
                      cwd=first[2], sessionId=FORE, pid=first[1], prompt=SECRET)])
    t.ui.key(b"1")
    show(t, "dialog open", FORE[:8])
    select(t, FORE[:8], "P2", first[1], 3, "insideprovider")
    check(len(launched(t)) == 2, "in-process conversation change created another session")
    print("PASS: same-repo UUIDs, reason allowlist, blocked overrides idle, in-process /resume")


def cancellation_case(t):
    snapshot(t, [background(t)])
    show(t, "agent-123")
    search(t, "agent-123")
    probes = len(t.lines("probes"))
    snapshot(t, "slow")
    t.ui.send(b"\r")
    wait_ui(t, lambda s: len(t.lines("probes")) > probes, "missing slow probe")
    t.ui.send(b"\x1b")
    wait_ui(t, lambda s: "READY-" in s, "slow probe blocked cancellation", timeout=1.5)
    check(t.mark("cancelled")[0] == t.pids()[0], "slow probe blocked PTY input")
    snapshot(t, [])
    show(t, HISTORY[:8])
    t.ui.send(b"\x1b")
    wait_ui(t, lambda s: "READY-" in s, "picker did not recover")
    check(not launched(t) and active(t, 1) == "P1", "stale probe launched after cancellation")
    print("PASS: cancel pending attach and reopen hub without detaching")


def reopen(t, *args):
    if t.ui.proc.poll() is None:
        t.ui.key(b"q")
        check(t.ui.proc.wait(timeout=3) == 0, "detach failed")
    t.ui = Tty([t.binary, *args], t.project, t.env)
    t.clients.append(t.ui)


def cli_identity_case(t):
    # No-argument entrypoint and no picker refresh before reopening A.
    reopen(t)
    wait_ui(t, lambda s: "READY-" in s, "no-argument entrypoint failed")
    t.ui.key(b"a")
    t.wait_count(2)
    _, old_pid, cwd, args = launched(t)[0]
    old = args[1]
    (t.root / ".claude" / "projects" / "synthetic" / (old + ".jsonl")).write_text(SECRET)
    cli(t, "bind", old, "demo")
    changed = dict(kind="interactive", pid=old_pid, cwd=cwd, status="idle", sessionId=FORE)
    snapshot(t, [changed])
    check("resume" in cli(t, "list", old), "old conversation not resumable")
    reopen(t, "resume", old)
    t.wait_count(3)
    _, new_pid, new_cwd, argv = launched(t)[-1]
    check(new_pid != old_pid and new_cwd == cwd and argv == ["--resume", old],
          "CLI focused a stale owner instead of resuming A")
    check(t.mark("resume-a")[0] == new_pid, "B received input for A")

    live = dict(changed, pid=new_pid, sessionId=old)
    snapshot(t, [changed, live])
    relaunch(t, ["resume", FORE], "P2", old_pid)
    relaunch(t, ["resume", old], "P3", new_pid)

    # This snapshot cannot prove A is still at P3. Never focus the stale
    # UUID nor start a duplicate. Existing panes remain available by ID.
    snapshot(t, [changed])
    reopen(t, "resume", old)
    check(t.ui.proc.wait(timeout=5) != 0, "accepted stale UUID without live PID")
    check("cannot be verified" in plain(t.ui.drain(.15)), "missing identity error")
    check(len(launched(t)) == 2, "missing evidence launched duplicate A")
    # The client can have a different CLI environment than the daemon.
    # Neither an unavailable daemon snapshot nor a conflicting live record
    # may be overridden by the client's seemingly valid interactive row.
    client = t.root / "client-claude"
    client.write_text(AGENT.replace('home / "snapshot"', 'home / "client-snapshot"'))
    client.chmod(0o700)
    (t.root / "client-snapshot").write_text(json.dumps([changed, live]))
    t.env["ROY_CLAUDE_BIN"] = str(client)
    for daemon_rows in ("offline", [changed, dict(live, sessionId=OUTSIDE)],
                        [changed, live, dict(live, sessionId=OUTSIDE)]):
        snapshot(t, daemon_rows)
        reopen(t, "resume", old)
        check(t.ui.proc.wait(timeout=5) != 0, "client overrode conflicting daemon evidence")
        check("cannot be verified" in plain(t.ui.drain(.15)), "missing daemon recheck error")
        check(len(launched(t)) == 2, "daemon discrepancy spawned a provider")
    t.env["ROY_CLAUDE_BIN"] = str(t.root / "claude")
    snapshot(t, [changed, live])
    reopen(t, "focus", "P1")
    wait_ui(t, lambda s: "READY-" in s, "could not reattach")
    show(t, old)
    search(t, old)
    snapshot(t, [changed, dict(live, sessionId=OUTSIDE)])
    t.ui.send(b"\r")
    wait_ui(t, lambda s: "Session changed" in s or "Selection changed" in s, "stale focus was not revalidated")
    check(active(t, 3) == "P1", "stale picker selection focused another conversation")
    t.ui.send(b"\x1b")
    wait_ui(t, lambda s: "READY-" in s, "could not close picker")
    print("PASS: CLI and picker recheck exact interactive PID across in-process /resume")


def consistency_case(t):
    snapshot(t, [background(t, cwd=str(t.other))])
    check("observe" in cli(t, "list", "agent-123"), "untrusted CLI advertised attach")
    cli(t, "add", "beta", str(t.trusted))
    show(t, "agent-123")
    t.ui.send(b"C")
    wait_ui(t, lambda s: "beta" in s, "second alias not visible")
    search(t, "beta")
    t.ui.send(b"\r")
    t.wait_count(2)
    _, pid, cwd, args = launched(t)[0]
    check(cwd == str(t.trusted), "second alias launched in wrong directory")
    sid = args[1]
    (t.root / ".claude" / "projects" / "synthetic" / (sid + ".jsonl")).write_text(SECRET)
    cli(t, "bind", sid, "beta")
    t.ui.line("quit")
    wait_ui(t, lambda s: "exited" in s, "pane did not exit")
    snapshot(t, [])
    show(t, "exited", "resume", sid)
    _, new_pid = open_agent(t, sid, t.trusted, ["--resume", sid])
    check(new_pid != pid, "exited pane shadowed resume")
    print("PASS: trustworthy CLI actions, duplicate project aliases and resume before dead pane")


def run(binary):
    for case in ("cli-identity", "consistency", "focus", "eligible", "project", "refresh", "identity", "cancellation",
                 "external", "untrusted", "unidentified", "stale", "pid-change", "cwd-change",
                 "ambiguous", "symlink", "unavailable", "bad-json"):
        t = Trial(binary)
        try:
            fixture(t)
            t.attach()
            if case == "cli-identity":
                cli_identity_case(t)
            elif case == "consistency":
                consistency_case(t)
            elif case == "focus":
                focus_case(t)
            elif case == "project":
                project_case(t)
            elif case == "refresh":
                refresh_case(t)
            elif case == "identity":
                identity_case(t)
            elif case == "cancellation":
                cancellation_case(t)
            elif case == "eligible":
                eligible_case(t)
            else:
                deny_case(t, case)
            shutdown(t)
        finally:
            t.cleanup()
    print("PASS: all isolated daemons stopped and pane processes exited")


if __name__ == "__main__":
    run(Path(sys.argv[1]).resolve(strict=True))
