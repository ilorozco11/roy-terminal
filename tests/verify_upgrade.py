"""Linux PTY upgrade checks. Synthetic panes; never use the caller's HOME."""
import subprocess
import sys
from pathlib import Path

from verify_native import Trial, Tty, check, trial


def cli(t, exe, *args):
    return subprocess.run([exe, *args], env=t.env, cwd=t.project, timeout=8,
                          stdout=subprocess.PIPE, stderr=subprocess.STDOUT)


def mismatch(current, previous):
    with trial(previous) as t:
        pid, _ = t.mark("before")
        t.ui.key(b"q")
        t.ui.proc.wait(timeout=3)
        probe = cli(t, current, "doctor")
        check(probe.returncode == 0 and b"incompatible or unversioned" in probe.stdout,
              "old daemon not identified")
        check(cli(t, current, "stop").returncode != 0, "incompatible stop accepted")
        other = Tty([current], t.project, t.env)
        try:
            output = other.drain(.7)
            check(other.proc.wait(timeout=4) != 0 and b"sessions left running" in output,
                  "new client silently attached to incompatible daemon")
        finally:
            other.close()
        t.attach()
        check(t.mark("after")[0] == pid and t.pids() == [pid], "old job lost or duplicated")
    print("PASS: mismatched client refuses attach/stop; old client resumes same shell PID")


def diagnostics(current):
    t = Trial(current)
    try:
        missing = t.root / "private-fake-cli-name"
        t.env["ROY_CLAUDE_BIN"] = str(missing)
        t.attach()
        t.env["ROY_CLAUDE_BIN"] = str(t.shell)
        output = cli(t, current, "doctor").stdout
        client, _, daemon = output.partition(b"daemon:")
        check(b"claude: available" in client and b"claude: not detected" in daemon
              and b"Tool availability differs" in daemon, "stale tool report")
        check(str(t.root).encode() not in output and b"private-fake-cli-name" not in output,
              "path appeared in tool report")
        check(len(t.pids()) == 1, "doctor launched a provider")
    finally:
        t.cleanup()
    print("PASS: client and running daemon report independent tool discovery without paths")


if __name__ == "__main__":
    current, previous = [Path(p).resolve(strict=True) for p in sys.argv[1:]]
    mismatch(current, previous)
    diagnostics(current)
