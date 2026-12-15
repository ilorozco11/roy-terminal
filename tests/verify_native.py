#!/usr/bin/env python3
"""Test a native Roy binary in a new Linux PTY, or benchmark shell-only control.

Python 3.11+, Linux, /bin/sh and stty only. No external PTY packages, agent,
user settings, transcripts or credentials. Run only on an isolated local test
account. The target must isolate all of its state using HOME and XDG_*.
"""
import argparse
import contextlib
import errno
import fcntl
import http.client
import secrets
import socket
import json
import math
import os
from pathlib import Path
import pty
import re
import select
import statistics
import subprocess as sp
import tempfile
import termios
import time

# No interpolation as code. Terminal echo disabled: markers prove the *inner*
# process handled input, not just the outer TTY echoing it. Distinct markers
# avoid mistaking a redraw of an old frame for a fresh response.
SHELL = r'''#!/bin/sh
[ -t 0 ] && [ -t 1 ] || exit 71
stty -echo
trap 'cancelled=1; printf "interrupt %s\n" "$$" >> "$HOME/actions"' INT
printf '%s\n' "$$" >> "$HOME/pids"
printf 'READY-%s\n' "$$"
while :; do
  cancelled=0
  IFS= read -r line || { [ "$cancelled" -eq 1 ] && continue; exit 0; }
  case "$line" in
    t:*) token=${line#t:}; printf '%s%s\n' "$token" "$token";;
    s:*) value=${line#s:}; printf 'stored %s %s\n' "$$" "$value" >> "$HOME/actions";;
    m:*) printf '%s %s %s\n' "${line#m:}" "$$" "${value:-empty}" >> "$HOME/actions";;
    size) printf 'size %s %s\n' "$$" "$(stty size)" >> "$HOME/actions";;
    quit) exit 0;;
    *) printf 'unexpected %s %s\n' "$$" "$line" >> "$HOME/actions";;
  esac
done
'''
CSI = re.compile(rb'\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)')

def check(ok, msg):
    if not ok:
        raise AssertionError(msg)


class Tty:
    def __init__(self, argv, cwd, env):
        self.master, slave = pty.openpty()
        termios.tcsetwinsize(slave, (34, 119))
        def claim():
            fcntl.ioctl(0, termios.TIOCSCTTY, 0)
        try:
            self.proc = sp.Popen(argv, env=env, cwd=cwd, stdin=slave, stdout=slave, stderr=slave,
                                 start_new_session=True, preexec_fn=claim)
        finally:
            os.close(slave)

    def send(self, data):
        if len(data)<=1024:
            check(os.write(self.master, data)==len(data),'short PTY write')
            return
        deadline = time.monotonic()+5
        rest = memoryview(data)
        while rest:
            check(time.monotonic()<deadline,'paste timed out')
            if select.select([], [self.master], [], .1)[1]:
                rest = rest[os.write(self.master,rest[:1024]):]

    def line(self, line):
        self.send(line.encode() + b'\r')

    def drain(self, seconds=.04, marker=None):
        until, seen = time.monotonic()+seconds, bytearray()
        while True:
            wait = until - time.monotonic()
            if wait <= 0 or not select.select([self.master], [], [], wait)[0]:
                break
            try:
                b = os.read(self.master, 65536)
            except OSError as exc:
                if exc.errno == errno.EIO:
                    break
                raise
            if not b:
                break
            seen.extend(b)
            if marker is not None and (marker in seen or marker in CSI.sub(b'', seen)):
                return
            if len(seen)>131072:
                del seen[:-65536]
        if marker is not None:
            raise AssertionError(f'inner marker {marker!r} missing; recent UI bytes: {bytes(seen[-180:])!r}')
        return bytes(seen)

    def key(self, key):
        self.send(b'\x02')
        time.sleep(.03)
        self.send(key)
        return self.drain(.14)

    def close(self):
        if self.proc.poll() is None:
            self.proc.terminate()
            try:
                self.proc.wait(timeout=2)
            except sp.TimeoutExpired:
                self.proc.kill()
                self.proc.wait(timeout=3)
        os.close(self.master)


class Trial:
    def __init__(self, binary):
        self.binary = binary
        self.tmp = tempfile.TemporaryDirectory(prefix='roy-qa-')
        self.root = Path(self.tmp.name)
        self.project = self.root / 'Dự án; demo & (1)'
        self.project.mkdir()
        self.shell = self.root / 'shell'
        self.shell.write_text(SHELL)
        self.shell.chmod(0o700)
        self.env = {k:str(self.root) for k in ('HOME','XDG_CONFIG_HOME','XDG_RUNTIME_DIR',
                                              'XDG_DATA_HOME','XDG_STATE_HOME','TMPDIR')}
        self.env.update(SHELL=str(self.shell), ROY_CLAUDE_BIN=str(self.shell),
                        ROY_CODEX_BIN=str(self.shell), PATH='/usr/bin:/bin', TERM='xterm-256color', LANG='C.UTF-8')
        self.clients = []

    def lines(self, file):
        f = self.root / file
        return f.read_text().splitlines() if f.exists() else []

    def attach(self):
        args = [self.binary, 'tui'] if self.binary else [self.shell]
        client = Tty(args, self.project, self.env)
        self.clients.append(client)
        self.ui = client
        if len(self.clients) == 1:
            self.wait_count(1)

    def wait_count(self, n):
        until = time.monotonic() + 4
        while len(self.pids()) < n and time.monotonic() < until:
            out = self.ui.drain(.035)
            check(self.ui.proc.poll() is None, f'client closed: {out[-230:]!r}')
        check(len(self.pids()) == n, f'expected {n} created PTYs, got {len(self.pids())}')

    def pids(self):
        return list(map(int,self.lines('pids')))

    def capture(self, line, key):
        prev = len(self.lines('actions'))
        self.ui.line(line)
        until = time.monotonic()+2
        while time.monotonic()<until:
            self.ui.drain(.025)
            events = self.lines('actions')[prev:]
            if events:
                check(len(events)==1 and events[0].startswith(key+' '), f'wrong route/duplicate: {events}')
                _, pid, val = events[0].split(' ',2)
                return int(pid), val
        raise AssertionError(f'no response to {line!r}')

    def mark(self, ident):
        return self.capture('m:'+ident, ident)

    def cleanup(self):
        for c in self.clients:
            c.close()
        if self.binary:
            # Only this trial's daemon, via the same isolated user state.
            sp.run([self.binary, 'stop'], cwd=self.project, env=self.env, timeout=5,
                   stdout=sp.DEVNULL, stderr=sp.DEVNULL)
        self.tmp.cleanup()


@contextlib.contextmanager
def trial(binary):
    run = Trial(binary)
    try:
        run.attach()
        yield run
    finally:
        run.cleanup()


def observe(t):
    # Read only the known test shell PIDs, this trial's client(s), and (if a
    # direct parent of those shells) the daemon running the same binary.
    active_clients = {c.proc.pid for c in t.clients if c.proc.poll() is None}
    known = set(t.pids()) | active_clients
    shell_rss = total_rss = 0
    for pid in t.pids():
        status = Path(f'/proc/{pid}/status').read_text()
        parent = int(re.search(r'^PPid:\s+(\d+)',status,re.M)[1])
        if t.binary and parent != os.getpid() and os.path.realpath(f'/proc/{parent}/exe') == str(t.binary):
            known.add(parent)
    for pid in known:
        status = Path(f'/proc/{pid}/status').read_text()
        rss = int(re.search(r'^VmRSS:\s+(\d+)',status,re.M)[1])
        if pid in t.pids():
            shell_rss += rss
        total_rss += rss
    return dict(processes=len(known), total_rss_mib=round(total_rss/1024,2),
                application_rss_mib=round((total_rss-shell_rss)/1024,2))


def timing(t, n, samples):
    latencies, total = [], samples + 5
    for i in range(total):
        # Alternate disjoint character sets for incremental renderers.
        digits = f'{i:04d}'.translate(str.maketrans('0123456789', 'ABCDEFGHIJ' if i%2 else 'KLMNOPQRST'))
        token = digits * 2
        start = time.perf_counter_ns()
        t.ui.line('t:'+digits)
        t.ui.drain(2.5, token.encode())
        elapsed = (time.perf_counter_ns() - start) / 1e6
        if i>=5:
            latencies.append(elapsed)
    return dict(target='roy' if t.binary else 'direct', shells=n, samples=samples,
                p50_ms=round(statistics.median(latencies),3),
                p95_ms=round(sorted(latencies)[math.ceil(samples*.95)-1],3),
                **observe(t))


def bench(binary, samples, counts):
    with trial(binary) as t:
        for n in counts:
            while len(t.pids())<n:
                needed = len(t.pids())+1
                if binary:
                    t.ui.key(b'c')
                    t.wait_count(needed)
                else:
                    # Same number of shell fixtures connected to independent PTYs.
                    client = Tty([t.shell], t.project, t.env)
                    t.clients.append(client)
                    t.ui = client
                    t.wait_count(needed)
            t.ui.drain(.08)
            print(json.dumps(timing(t,n,samples)), flush=True)


def check_api(t, expected, providers=None, stop=False):
    with socket.socket() as sock:
        sock.bind(('127.0.0.1', 0))
        port = sock.getsockname()[1]
    token = secrets.token_urlsafe(32)
    headers = {'Authorization': 'Bearer '+token}
    process = sp.Popen([t.binary, 'serve', str(port)], cwd=t.project, env={**t.env,'ROY_API_TOKEN':token},
                       stdin=sp.DEVNULL, stdout=sp.DEVNULL, stderr=sp.PIPE)
    def req(code, method='GET', path='/api/v1/sessions', h=headers):
        con = http.client.HTTPConnection('127.0.0.1',port,timeout=4)
        try:
            con.request(method, path, headers=h)
            r = con.getresponse()
            data = r.read().decode()
            check(r.status==code, f'expected {code} from {method} {path}, got {r.status}')
            check(not r.getheader('Access-Control-Allow-Origin'), 'unexpected CORS')
            check(r.getheader('Cache-Control')=='no-store', 'cache enabled')
            for secret in (token, str(t.root), 'keep_this', 'Tiếng Việt'):
                check(secret not in data, 'sensitive data in API response')
            return json.loads(data)
        finally:
            con.close()
    try:
        until = time.monotonic()+4
        while True:
            try:
                req(200,path='/health')
                break
            except ConnectionRefusedError:
                check(time.monotonic()<until and process.poll() is None, 'API startup failed')
                time.sleep(.04)
        req(401,h={})
        req(401,h={'Authorization':'Bearer '+secrets.token_urlsafe(32)})
        req(403,h={**headers,'Origin':'https://foreign.invalid'})
        req(403,h={**headers,'Host':'foreign.invalid'})
        req(403,h={**headers,'Sec-Fetch-Site':'cross-site'})
        req(405,method='POST')
        req(404,path='/api/v1/launch')
        payload = req(200)
        req(401, h={})
        req(401, h={'Authorization':'Bearer '+secrets.token_urlsafe(32)})
        rows = payload['sessions']
        check(payload['total']==expected==len(rows),'wrong number of panes in live API')
        check(len({r['id'] for r in rows})==expected,'duplicate pane ID')
        check(sum(r['active'] for r in rows)==1,'active pane is not unique')
        check(all(set(r)=={'id','provider','status','workspace','tab','active'} for r in rows),
              'unreviewed metadata in API')
        if providers is not None:
            check({row['provider'] for row in rows} == set(providers), 'provider attribution mismatch')
        print('PASS: authenticated read-only API, focus, count and redaction', flush=True)
        if stop:
            sp.run([t.binary,'stop'],cwd=t.project,env=t.env,timeout=5,check=True,capture_output=True)
            time.sleep(1.25)
            failed = req(503)
            check('sessions' not in failed, 'stale data returned after daemon stop')
            print('PASS: after daemon stop the dashboard API no longer returns stale sessions', flush=True)
    finally:
        if process.poll() is None:
            process.terminate()
        process.communicate(timeout=3)


def paste_and_scroll(t):
    # Several I/O buffers, but each line shorter than the canonical-mode limit.
    prefix = len(t.lines('actions'))
    lines = [f'paste{i:03d}' + 'x'*1000 for i in range(128)]
    buf = ''.join('m:'+line+'\r' for line in lines).encode()
    t.ui.send(buf)
    until = time.monotonic() + 5
    while len(t.lines('actions')) < prefix+len(lines) and time.monotonic()<until:
        t.ui.drain(.02)
    actual = t.lines('actions')[prefix:]
    check([row.split()[0] for row in actual]==lines,'paste dropped or reordered data')
    print(f'PASS: {len(buf)}-byte multi-line paste',flush=True)
    t.ui.send(b''.join(f't:K{i:04d}\r'.encode() for i in range(100)))
    t.ui.drain(3,b'K0099K0099')
    t.ui.drain(.05)
    past = CSI.sub(b'',t.ui.key(b'['))
    check(b'K0048K0048' in past and b'K0099K0099' not in past, 'did not scroll into earlier output')
    latest = CSI.sub(b'',t.ui.key(b']'))
    check(b'K0099K0099' in latest, 'did not return to current output')
    print('PASS: scrollback retrieves prior text and returns to latest',flush=True)



def keyboard_backpressure(binary):
    # Use the unadorned entry point; unlike the canonical line-oriented fixture,
    # this consumer intentionally stops reading while a large paste is sent.
    run = Trial(binary)
    try:
        run.shell.write_text(r"""#!/usr/bin/python3
import os, time, tty
tty.setraw(0)
os.write(1, b'\x1b[?2004h\x1b[?1hINPUT-READY')
time.sleep(.45)
with open(os.path.join(os.environ['HOME'], 'received'), 'wb') as f:
    while True:
        b = os.read(0, 16384)
        if not b: break
        f.write(b)
        f.flush()
""")
        ui = Tty([binary], run.project, run.env)
        run.clients.append(ui)
        frame = bytearray()
        until = time.monotonic() + 4
        while b'INPUT-READY' not in frame and time.monotonic() < until:
            frame += ui.drain(.03)
        check(b'INPUT-READY' in frame and b'\x1b[?2004h' in frame and b'\x1b[?1h' in frame,
              'active pane did not project keyboard modes')
        body = ('Dĩ An!\n'.encode() * 65536)
        data = b'\x1b[200~' + body + b'\x02q\x02x\x1b[201~'
        ui.send(data)
        dest = run.root / 'received'
        until = time.monotonic() + 6
        while time.monotonic() < until and (not dest.exists() or dest.stat().st_size < len(data)):
            ui.drain(.03)
        check(dest.exists() and dest.read_bytes() == data, 'slow reader: dropped or reordered paste')
        ui.send(b'\x02q')
        tail = ui.drain(1.5)
        check(b'\x1b[?2004l' in tail and b'\x1b[?1l' in tail, 'detach left input modes active')
        check(ui.proc.wait(timeout=3) == 0, 'failed to detach after paste')
        print(f'PASS: bare roy, keyboard modes, {len(data)}-byte delayed paste and clean detach')
    finally:
        run.cleanup()

def acceptance(binary):
    with trial(binary) as t:
        first = t.pids()[0]
        second_client = Tty([binary,'tui'],t.project,t.env)
        try:
            err = second_client.drain(1.5)
            check(second_client.proc.wait(timeout=2)!=0 and b'already attached' in err.lower(),
                  'a second client was not explicitly refused')
            check(t.mark('guard')[0]==first,'second client stole focus')
            print('PASS: second client cannot steal active input',flush=True)
        finally:
            second_client.close()
        check(t.capture('s:Tiếng Việt ở Dĩ An 🌱','stored') == (first,'Tiếng Việt ở Dĩ An 🌱'), 'UTF-8 corrupted')
        t.ui.line('t:Việt')
        t.ui.drain(2.5, 'ViệtViệt'.encode())
        t.ui.send(b'\x03')
        t.ui.drain(.2)
        check(t.lines('actions')[-1] == f'interrupt {first}', 'Ctrl+C was not handled by the focused shell')
        check(t.mark('after_int')[0] == first, 'shell lost after Ctrl+C')
        _, size_before = t.capture('size','size')
        termios.tcsetwinsize(t.ui.master,(41,131))
        t.ui.drain(.25)
        _, size_after = t.capture('size','size')
        check(size_before!=size_after, 'inner PTY did not resize')
        check(all(int(x)>0 for x in size_after.split()), 'empty terminal')
        print('PASS: shell, Vietnamese UTF-8 and resize', size_before, '->', size_after, flush=True)
        paste_and_scroll(t)
        t.ui.key(b'v')
        t.wait_count(2)
        second = t.mark('split')[0]
        check(second!=first, 'split did not focus a new shell')
        t.ui.key(b'\t')
        check(t.mark('focus')[0]==first, 'Tab did not move pane focus')
        _, split_size = t.capture('size','size')
        t.ui.key(b'+')
        _, enlarged = t.capture('size','size')
        check(enlarged!=split_size,'manual pane resize had no effect')
        t.ui.key(b'_')
        check(t.capture('size','size') == (first,split_size), 'manual pane resize did not undo')
        t.ui.key(b'z')
        _, zoom_size = t.capture('size','size')
        check(zoom_size!=split_size, 'zoom did not resize selected PTY')
        t.ui.key(b'z')
        check(t.capture('size','size') == (first,split_size), 'zoom undo failed')
        t.ui.key(b'-')
        t.wait_count(3)
        third = t.mark('horizontal')[0]
        check(third not in (first,second), 'split did not create a separate shell')
        print('PASS: vertical/horizontal splits, focus and zoom', flush=True)
        t.ui.key(b'c')
        t.wait_count(4)
        tab = t.mark('tab')[0]
        t.ui.key(b'p')
        check(t.mark('prev')[0]==third,'tab focus lost')
        t.ui.key(b'n')
        check(t.mark('next')[0]==tab,'next tab mismatch')
        t.ui.key(b'N')
        t.wait_count(5)
        workspace = t.mark('workspace')[0]
        check(len({first,second,third,tab,workspace})==5,'missing distinct shell')
        t.ui.key(b'w')
        check(t.mark('switch')[0]==tab,'workspace focus lost')
        print('PASS: tab and workspace navigation, each input reached exactly one shell', flush=True)
        t.capture('s:keep_this','stored')
        t.ui.key(b'q')
        check(t.ui.proc.wait(timeout=3)==0,'detach failed')
        time.sleep(.2)
        t.attach()
        t.ui.drain(.15)
        check(t.mark('reattach')==(tab,'keep_this'),'reattach changed process or lost shell state')
        check(len(t.pids())==5,'duplicate shell on reattach')
        print('PASS: same PID + variable on reattach, no duplicate shell', flush=True)
        t.ui.proc.kill()  # Only our own client; simulate abnormal disconnect.
        t.ui.proc.wait(timeout=2)
        time.sleep(.35)
        t.attach()
        t.ui.drain(.18)
        check(t.mark('recovered')==(tab,'keep_this'),'killing client lost the session')
        print('PASS: same shell survived abrupt client exit',flush=True)
        check_api(t,5)
        t.ui.key(b'x')
        t.ui.drain(.25)
        check(t.mark('after_close')[0]!=tab,'closed tab still receiving input')
        print('PASS: close redirected input to a different shell', flush=True)
        t.ui.key(b'a')
        t.wait_count(6)
        claude = t.mark('claude')[0]
        t.ui.key(b'o')
        t.wait_count(7)
        codex = t.mark('codex')[0]
        check(claude!=codex, 'agent tabs unexpectedly target one shell')
        check_api(t,6,providers=['claude','codex','shell'],stop=True)
        print('PASS: synthetic Claude/Codex tabs routed independently',flush=True)


def external_session_checks(binary):
    t = Trial(binary)
    try:
        sid = 'd010cafe-aabb-4dde-9a11-111122223333'
        history = t.root / '.claude/projects/sample'
        history.mkdir(parents=True)
        (history/(sid+'.jsonl')).write_text('DO_NOT_READ_TRANSCRIPT')
        agent = t.root / 'agent'
        agent.write_text("""#!/bin/sh
if [ "$*" = 'agents --json --all' ]; then cat "$HOME/live"; exit; fi
printf '%s %s\\n' "$PWD" "$*" >> "$HOME/commands"
exec "$HOME/shell"
""")
        agent.chmod(0o700)
        t.env.update(ROY_CLAUDE_BIN=str(agent),ROY_CODEX_BIN=str(agent))
        def live(*rows):
            (t.root/'live').write_text(json.dumps(rows))
        def cli(*args):
            return sp.run([binary,*args],env=t.env,cwd=t.root,check=True,
                          stdin=sp.DEVNULL,timeout=4,text=True,capture_output=True).stdout
        def launch(*args, expected=None, focus=False):
            prior = len(t.lines('commands'))
            ui=Tty([binary,*args],t.root,t.env)
            t.clients.append(ui)
            if expected or focus:
                ui.drain(2,b'READY-')
                ui.key(b'q')
            status = ui.proc.wait(timeout=3)
            check((status==0)==bool(expected or focus), f'wrong status {status} for {args}')
            wanted = [str(t.project)+' '+expected] if expected else []
            check(t.lines('commands')[prior:]==wanted,f'wrong provider invocation for {args}')
        cli('add','demo',str(t.project))
        fg = dict(kind='interactive',cwd=str(t.project),pid=5040,sessionId=sid,status='busy')
        bg = dict(fg,kind='background',id='agent-123',state='working')
        live(fg)
        rows = cli('list')
        check(rows.count(sid)==1 and 'observe' in rows and 'DO_NOT_READ_TRANSCRIPT' not in rows,
              'foreground duplicated or exposed')
        launch('resume',sid)
        live(fg,bg)
        launch('attach','agent-123')
        live(bg)
        launch('attach','agent-123',expected='attach agent-123')
        live()
        launch('resume',sid)
        cli('bind',sid,'demo')
        (t.root/'live').write_text('invalid')
        launch('resume',sid)
        # Reuse an attached pane only while its handle and PID are current.
        live(bg)
        launch('attach','agent-123',focus=True)
        live()
        # The cached UUID alone cannot authorize either focus or resume.
        launch('resume',sid)
        cli('stop')
        time.sleep(.15)
        launch('resume',sid,expected='--resume '+sid)
        launch('codex-resume',sid,'demo',expected='resume '+sid)
        # Simulate the thread changing while the Codex process stays alive.
        # The shell marker stores a new identity privately; Roy must not infer
        # the active thread from the previous resume argument or the PID.
        t.attach()
        next_sid = '11223344-aabb-4dde-9a11-111122223333'
        pid, _ = t.capture('s:'+next_sid, 'stored')
        t.ui.key(b'q')
        t.ui.proc.wait(timeout=3)
        launch('focus','P1',focus=True)
        before = t.pids()
        for thread in (sid.upper(), next_sid):
            launch('codex-resume',thread,'demo')
            diagnostic = t.clients[-1].drain()
            check(b'cannot verify active Codex thread' in diagnostic and b'roy focus' in diagnostic,
                  'missing refusal or pane focus guidance')
            rows = json.loads(cli('status'))
            check([r['id'] for r in rows if r['active']] == ['P1'] and t.pids() == before,
                  'unverified resume moved focus or launched another process')
        launch('focus','P2',focus=True)
        t.attach()
        check(t.mark('explicit') == (pid,next_sid), 'explicit pane focus lost Codex process')
        t.ui.key(b'o')
        t.wait_count(len(before)+1)
        check(t.mark('fresh')[0] != pid, 'fresh Codex pane reused an existing thread')
        t.ui.key(b'q')
        t.ui.proc.wait(timeout=3)
        cli('stop')
        time.sleep(.15)
        launch('codex-resume',sid,'demo',expected='resume '+sid)
        print('PASS: Codex stale and unknown thread refusal, explicit pane focus, fresh tabs, resume after exit')
        t.project.rename(t.root/'previous')
        t.project.symlink_to(t.root/'previous',target_is_directory=True)
        launch('codex-resume',sid,'demo')
        check(b'project path changed' in t.clients[-1].drain(), 'project guard did not reject the changed path')
        print('PASS: external view-only, duplicate guard, fresh snapshot, attach/bind/resume, trusted paths')
    finally:
        t.cleanup()

if __name__=='__main__':
    ap = argparse.ArgumentParser()
    ap.add_argument('binary', nargs='?', type=Path, help='absolute or relative path to the native Roy executable')
    ap.add_argument('--bench', action='store_true', help='measure input to PTY output rather than functional test')
    ap.add_argument('--samples', type=int, default=50)
    ap.add_argument('--counts', default='1,5,20')
    args = ap.parse_args()
    target = args.binary.resolve(strict=True) if args.binary else None
    counts = list(map(int,args.counts.split(',')))
    check(1<=args.samples<=5000 and counts==sorted(set(counts)) and 1<=min(counts)<=max(counts)<=50,'invalid benchmark parameters')
    if args.bench:
        bench(target,args.samples,counts)
    else:
        check(target, 'supply path to binary, or --bench for a shell-only control')
        keyboard_backpressure(target)
        acceptance(target)
        external_session_checks(target)
