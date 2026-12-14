"""Admission for explicit Clarin releases. Based on the verified 7-Dec supervisor.

Only the exclusive parents of services in the plan are bounded. The host
sampler and watchdog are independent of the SSH session and of the build.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import socket
import stat
import subprocess
import sys
import tempfile
import time
import math
import shlex

sys.dont_write_bytecode = True

class Abort(Exception):
    pass

def need(condition, message):
    if not condition:
        raise Abort(message)

PARENT = "clarinvalidation-production.slice"
TARGETS = ('backend', 'mcp-file-egress', 'frontend')
PARENTS = {'backend': 'clarinvalidation-production-accountpurge.slice',
           'mcp-file-egress': 'clarinvalidation-production-accountpurge.slice',
           'frontend': 'clarinvalidation-production-mcptrust.slice'}
GROUPS = {name: Path('/sys/fs/cgroup/clarinvalidation.slice') / PARENT / name
          for name in sorted(set(PARENTS.values()))}
GUARD_SOURCE = Path('/root/deploy/clarin/ops/cpu_guard_balanced_20261207.py')
GUARD_SHA = 'af1218a16e8d4a0504d27f8d96f0469596837bb5a64f14ce2e38f24ae1daed5b'
MAX_AGE = 1.10
TARGET = set(TARGETS)
CHECK = 0.065
PROC = Path("/proc")
ENGINE_CONFIG = Path("/var/lib/docker/containers")


def primary_guard(directory, identities=None):
    """Read the one existing 1-second guard; never sample host CPU here."""
    try:
        directory = Path(directory)
        need(re.fullmatch(r'/root/deploy/clarin/logs/cpu-manual-[A-Za-z0-9_.-]+', str(directory)), 'unexpected primary phase')
        secure(directory)
        phase = hashlib.sha256(str(directory).encode()).hexdigest()[:12]
        expected = dict(version=1, preserve_work=True, slice='clarinbuild.slice', state_dir=str(directory),
            source=str(GUARD_SOURCE), source_sha256_lf=GUARD_SHA,
            monitor_unit='clarinvalidation-preserve-' + phase + '-monitor.service',
            watchdog_unit='clarinvalidation-preserve-' + phase + '-watchdog.service')
        for file in (directory / 'controller.json', Path('/run/clarin-preserve-work-owner.json')):
            secure(file, directory=False)
            need(load(file) == expected, 'primary owner changed')
        need(not any((directory / marker).exists() for marker in ('fatal', 'closing', 'lost')), 'primary safety latch')
        need(not GUARD_SOURCE.is_symlink() and GUARD_SOURCE.resolve() == GUARD_SOURCE
             and GUARD_SOURCE.stat().st_nlink == 1
             and hashlib.sha256(GUARD_SOURCE.read_bytes().replace(b'\r\n', b'\n')).hexdigest() == GUARD_SHA,
             'primary source changed')
        if identities is None:
            identities = {}
            for command in ('monitor', 'watchdog'):
                unit = expected[command + '_unit']
                properties = dict(line.split('=', 1) for line in run('systemctl', 'show', unit,
                    '--property=ActiveState,MainPID,ExecStart').splitlines() if '=' in line)
                matches = re.findall(r'argv\[\]=(.*?)(?:\s+;|$)', properties.get('ExecStart', ''))
                argv = shlex.split(matches[0]) if len(matches) == 1 else []
                need(properties.get('ActiveState') == 'active' and len(argv) >= 6
                     and Path(argv[0]).resolve() == Path(sys.executable).resolve()
                     and argv[1:5] == [str(GUARD_SOURCE), '--state-dir', str(directory), command], 'primary unit changed')
                tail = argv[5:]
                need((command == 'watchdog' and tail == ['--preserve-work'])
                     or (command == 'monitor' and len(tail) == 3 and tail[0] == '--budget'
                         and tail[1].isdigit() and 5 <= int(tail[1]) <= 60 and tail[2] == '--preserve-work'), 'primary argv changed')
                pid = int(properties['MainPID'])
                need(pid > 1, 'primary PID unavailable')
                raw = (PROC / str(pid) / 'stat').read_text()
                identities[command] = dict(pid=pid, start=raw[raw.rindex(')') + 2:].split()[19], argv=argv)
        for identity in identities.values():
            raw = (PROC / str(identity['pid']) / 'stat').read_text()
            argv = (PROC / str(identity['pid']) / 'cmdline').read_bytes().split(b'\0')[:-1]
            need(raw[raw.rindex(')') + 2:].split()[19] == identity['start']
                 and [value.decode() for value in argv] == identity['argv'], 'primary process replaced')
        value = load(directory / 'state.json')
        return adapt_guard_state(value, time.monotonic(), identities)
    except (Abort, OSError, ValueError, KeyError, TypeError, IndexError):
        return None


def adapt_guard_state(value, now, identities):
    latest = value.get('latest')
    end = value.get('monotonic')
    need(type(end) in (int, float) and math.isfinite(end) and 0 <= now - end <= MAX_AGE
         and isinstance(latest, dict) and type(latest.get('interval')) in (int, float)
         and .95 <= latest['interval'] <= 1.10
         and type(latest.get('cpu')) in (int, float) and math.isfinite(latest['cpu'])
         and 0 <= latest['cpu'] <= 100 and value.get('preserve_work') is True,
         'primary complete sample unavailable')
    for key in ('samples', 'crossings55', 'crossings60', 'lost_measurements'):
        need(type(value.get(key)) is int and value[key] >= (1 if key == 'samples' else 0), 'primary counters invalid')
    need(type(value.get('cpu_sum')) in (int, float) and math.isfinite(value['cpu_sum']), 'primary sum invalid')
    return dict(mode=value.get('mode'), heartbeat=end, samples=value['samples'], cpu_sum=value['cpu_sum'],
        cpu=latest['cpu'], interval=latest['interval'], c55=value['crossings55'], c60=value['crossings60'],
        lost=value['lost_measurements'], stable_since=value.get('stable_since'),
        monitor_pid=identities['monitor']['pid'], identities=identities)


def run(*args, timeout=12, accepted=(0,)):
    p = subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.PIPE, stdin=subprocess.DEVNULL,
                       env={"PATH": "/usr/sbin:/usr/bin:/sbin:/bin:/usr/local/bin", "LC_ALL": "C",
                            "HOME": "/root", "DOCKER_HOST": "unix:///var/run/docker.sock"}, timeout=timeout)
    need(p.returncode in accepted, "systemd or Docker operation failed: " + args[0] + " " + args[1])
    return p.stdout.decode().strip()


def secure(p, directory=True):
    st = p.lstat()
    need(p.is_absolute() and p.resolve() == p and st.st_uid == 0 and not st.st_mode & 0o077 and
         not any(parent.is_symlink() for parent in p.parents) and
         (stat.S_ISDIR(st.st_mode) if directory else stat.S_ISREG(st.st_mode) and st.st_nlink == 1), "unsafe control directory or receipt")


def store(p, v, durable=True):
    fd, f = tempfile.mkstemp(dir=p.parent)
    try:
        with os.fdopen(fd, "w") as out:
            json.dump(v, out)
            out.flush()
            if durable:
                os.fsync(out.fileno())
        os.replace(f, p)
    finally:
        if os.path.exists(f):
            os.unlink(f)


def load(p):
    return json.loads(p.read_text())


def smaller_budget(value):
    return next((x for x in (12, 8, 6, 4, 3, 2, 1, .5, .25, .125, .1) if x <= value/2), .1) if value>.1 else None

def quota_value(value):
    if value>=1 and int(value)==value:
        return f"{int(value)*1000} 100000"
    return {.5:"1000 200000", .25:"1000 400000", .125:"1000 800000", .1:"1000 1000000"}[value]

class Policy:
    """Follow primary guard admission; never introduce another host sampler."""
    def __init__(self, budget, started=False):
        self.budget, self.opened = budget, started
        self.frozen, self.previous, self.cool = True, None, None
        self.last_running_counters = None

    def hold(self):
        self.frozen = True
        self.cool = None

    def tick(self, record, now, forced=False):
        if not record or forced or not 0 <= now - record['heartbeat'] <= MAX_AGE:
            self.previous = None
            self.hold()
            return
        counters = [record[key] for key in ('c55', 'c60', 'lost')]
        previous, self.previous = self.previous, record
        if record['mode'] != 'running' or record['cpu'] >= 55:
            self.hold()
            return
        if previous and record['samples'] == previous['samples']:
            return
        if previous and (record['samples'] != previous['samples'] + 1
                         or not .95 <= record['heartbeat'] - previous['heartbeat'] <= 1.10):
            self.hold()
            return
        if not previous:
            return
        if not self.opened:
            self.opened, self.frozen = True, False
        elif self.frozen:
            # The pinned primary reaches running after its own 60-second low
            # recovery. A changed cumulative threshold/loss counter proves that
            # transition even if this observer missed the paused state.
            primary_recovered = (self.last_running_counters is not None
                                 and any(a > b for a, b in zip(counters, self.last_running_counters)))
            stable = record.get('stable_since')
            uninterrupted_low = (type(stable) in (int, float) and math.isfinite(stable)
                                 and 60 <= record['heartbeat'] - stable and record['cpu'] < 40)
            if not (primary_recovered or uninterrupted_low):
                return
            lower = smaller_budget(self.budget)
            if lower is None:
                return
            self.budget, self.frozen = lower, False
        self.last_running_counters = counters



class Supervisor:
    def __init__(self, state):
        # Select only the already exclusive verified groups. Each helper
        # runs as a separate process and uses the same immutable plan.
        global TARGET, TARGETS, PARENTS, GROUPS
        secure(state / 'plan.json', directory=False)
        TARGET = set(load(state / 'plan.json')['changed'])
        need(TARGET in ({'backend','mcp-file-egress'}, {'frontend'},
                        {'backend','mcp-file-egress','frontend'}), "unsupported parent set")
        TARGETS = tuple(sorted(TARGET))
        PARENTS = {k: PARENTS[k] for k in TARGETS}
        GROUPS = {k: GROUPS[k] for k in sorted(set(PARENTS.values()))}
        self.state = state
        self.d = state / 'startup-control'
        self.key = hashlib.sha256(os.fsencode(state)).hexdigest()[:12]
        self.anchors = {name: 'clarin-manual-anchor-' + self.key + '-' + str(index) + '.service'
                        for index, name in enumerate(GROUPS)}
        self.guardunit = 'clarin-manual-startup-' + self.key + '.service'
        self.watchunit = 'clarin-manual-watch-' + self.key + '.service'
        self.gate = Path('/run') / ('clarin-manual-startup-' + self.key + '.gate')
        self.configs = {name: Path('/etc/systemd/system') / (name + '.d') /
                        ('90-clarin-manual-' + self.key + '.conf') for name in GROUPS}
        self.fence = '[Unit]\nAssertPathExists=' + str(self.gate) + '\n'
        self.base = self.d / 'original.json'
        self.beat = self.d / 'heartbeat.json'
        self.done = self.d / 'released.json'
        self.watchbeat = self.d / 'watchdog.json'


    def event(self, kind, budget=None):
        with (self.d / "events.jsonl").open("a") as f:
            f.write(json.dumps(dict(t=time.monotonic(), event=kind, budget=budget)) + "\n")

    def id(self):
        result = {}
        for name, group in GROUPS.items():
            need(group.resolve() == group and not any(part.is_symlink() for part in (group, *group.parents)), 'linked application parent')
            value = group.stat()
            result[name] = [value.st_dev, value.st_ino]
        return result


    def check(self, original):
        need(self.id() == original['identity'] and original.get('parent_by_service') == PARENTS
             and original.get('boot') == Path('/proc/sys/kernel/random/boot_id').read_text().strip()
             and original.get('source_sha256') == hashlib.sha256(Path(__file__).read_bytes()).hexdigest(),
             'startup ownership, source or parent changed')

    def freeze(self, yes):
        for group in GROUPS.values():
            file = group / 'cgroup.freeze'
            value = str(int(yes))
            if file.read_text().strip() != value:
                file.write_text(value)
        if yes:
            deadline = time.monotonic() + 1.0
            while True:
                ready = True
                for group in GROUPS.values():
                    fields = dict(line.split() for line in (group / 'cgroup.events').read_text().splitlines())
                    ready = ready and fields.get('frozen') == '1'
                if ready:
                    break
                need(time.monotonic() < deadline, 'application freeze confirmation unavailable')
                time.sleep(.01)
            before = {name: int(dict(line.split() for line in (group / 'cpu.stat').read_text().splitlines())['usage_usec'])
                      for name, group in GROUPS.items()}
            time.sleep(.05)
            after = {name: int(dict(line.split() for line in (group / 'cpu.stat').read_text().splitlines())['usage_usec'])
                     for name, group in GROUPS.items()}
            need(before == after, 'application CPU usage continued while frozen')


    def members(self):
        all_anchors, ids = True, set()
        for name, group in GROUPS.items():
            need(not (group / 'cgroup.procs').read_text().strip(), 'direct process in application parent')
            children = {path.name for path in group.iterdir() if path.is_dir()}
            all_anchors = all_anchors and self.anchors[name] in children
            children.discard(self.anchors[name])
            need(all(re.fullmatch(r'docker-[0-9a-f]{64}[.]scope', child) for child in children), 'foreign application cgroup')
            for child in children:
                cid = child[7:-6]
                need(cid not in ids, 'duplicate application scope')
                ids.add(cid)
        return all_anchors, ids


    def guard(self, original):
        return primary_guard(Path(original['guard']), original['guard_identities'])


    def put(self, name, value):
        need(name in ('cpu.max', 'cgroup.freeze'), 'unexpected application control')
        for group in GROUPS.values():
            file = group / name
            file.write_text(value)
            need(file.read_text().strip() == value, 'application control rejected')


    def unit(self, name, cmd, *extra):
        run("systemd-run", "--quiet", "--collect", "--unit=" + name, *extra, "--", *cmd, timeout=25)

    def unit_info(self, unit):
        text = run('systemctl', 'show', '--property=LoadState,ControlGroup,Description',
                   unit, accepted=(0,4))
        return dict(line.split('=', 1) for line in text.splitlines() if '=' in line)

    def anchor_owned(self, name, marker):
        unit = self.anchors[name]
        info = self.unit_info(unit)
        if info.get('LoadState') == 'not-found':
            return False
        expected = str(GROUPS[name] / unit).removeprefix('/sys/fs/cgroup')
        return (info.get('Description') == marker and info.get('ControlGroup') == expected)

    def abort_arm(self, marker, attempted, files, original_max, original_freeze):
        # A failed systemd-run may already have handed off to a supervisor.
        # Never dismantle protection once that handoff could have happened.
        if self.base.exists():
            if any(self.unit_info(u).get('LoadState') != 'not-found'
                   for u in (self.watchunit, self.guardunit)):
                return
            if any((group / 'cpu.max').read_text().strip() != original_max[name]
                   or (group / 'cgroup.freeze').read_text().strip() != original_freeze[name]
                   for name, group in GROUPS.items()):
                return
            store(self.done, dict(reason="arm_failed_before_supervision", t=time.monotonic(),
                                  restored=original_max))
        for name in attempted:
            if self.anchor_owned(name, marker):
                run('systemctl', 'stop', self.anchors[name])
        # Exclusive creation alone is insufficient if a path was replaced.
        def owned(path):
            if path not in files or not path.exists():
                return False
            current = path.lstat()
            return (stat.S_ISREG(current.st_mode) and current.st_nlink == 1
                    and os.path.samestat(current, files[path])
                    and path.resolve() == path
                    and path.read_text() == (marker if path == self.gate else self.fence))

        for path in self.configs.values():
            if owned(path):
                path.unlink()
        if any(path in files for path in self.configs.values()):
            run('systemctl', 'daemon-reload', timeout=35)
        if owned(self.gate):
            self.gate.unlink()
        store(self.d / 'cleanup.json', dict(arm_failed=True, limits_restored=True,
                                            supervision_started=False))

    def arm(self, guarddir, budget, ttl):
        secure(guarddir)
        guard = primary_guard(guarddir)
        need(guard and guard['mode'] == 'running' and guard['cpu'] < 55, 'primary admission unavailable')
        if self.base.exists():
            seed = self.seed()
            self.check(seed)
            need(seed['guard'] == str(guarddir) and not self.done.exists(), 'existing startup owner differs')
            self.start_units()
            return
        plan = load(self.state / 'plan.json')
        before = load(self.state / 'live-before.json')
        need(set(plan["changed"]) == TARGET and set(plan["ids"]) == set(before["ids"]),
             "startup plan mismatch")
        prior = before['runtime']
        need(set(prior) == set(json.loads(before['content'])['services']) and len(prior) == 9,
             'unexpected baseline services')
        for service, row in prior.items():
            parent = row['resources']['CgroupParent']
            need((service in TARGET and parent == PARENTS[service])
                 or (service not in TARGET and parent not in GROUPS), 'application parent is shared with a sibling')
        expected = {prior[name]['container'] for name in TARGETS}
        anchor, current = self.members()
        need(not anchor and current == expected and not any(self.anchors[name] in
             {part.name for part in group.iterdir() if part.is_dir()} for name, group in GROUPS.items()),
             'application parent membership differs from baseline')
        new_ids = {name: plan["ids"][name] for name in TARGETS}
        for name, image in new_ids.items():
            need(re.fullmatch(r"sha256:[a-f0-9]{64}", image) and
                 run("docker", "image", "inspect", "--format", "{{.Id}}", plan["images"][name]) == image,
                 "missing or replaced image")
        self.d.mkdir(mode=0o700, exist_ok=False)
        secure(self.d)
        original_max, original_freeze = {}, {}
        for name, group in GROUPS.items():
            original_max[name] = (group / 'cpu.max').read_text().strip()
            original_freeze[name] = (group / 'cgroup.freeze').read_text().strip()
            need(original_freeze[name] == '0', 'application parent already frozen')
            limit, period = original_max[name].split()
            if limit != 'max':
                budget = max((value for value in (*range(1,25), .5,.25,.125,.1)
                              if value <= budget and value * int(period) <= 100 * int(limit)), default=0)
            need(not (group / 'cpu.max.burst').exists() or (group / 'cpu.max.burst').read_text().strip() == '0', 'application burst enabled')
        need(budget >= .1 and not self.gate.exists() and all(not path.exists() for path in self.configs.values()),
             'existing fence or insufficient budget')
        marker = 'clarin-anchor-' + os.urandom(16).hex()
        attempted, files = [], {}
        try:
            for path in self.configs.values():
                path.parent.mkdir(mode=0o755, exist_ok=True)
                need(path.parent.resolve() == path.parent and not any(path.parent.glob('90-clarin-*.conf')),
                     'another startup owns parent')
            for path in (self.gate, *self.configs.values()):
                with path.open('x') as stream:
                    files[path] = os.fstat(stream.fileno())
                    stream.write(marker if path == self.gate else self.fence)
            for name, unit in self.anchors.items():
                attempted.append(name)
                self.unit(unit, ['/usr/bin/sleep', 'infinity'], '--slice=' + name,
                          '--description=' + marker, '--property=NoNewPrivileges=yes', '--property=CPUWeight=1')
                need(self.anchor_owned(name, marker), 'startup anchor misplaced or foreign')
            need(self.members() == (True, expected), 'startup membership changed while arming')
            original = dict(identity=self.id(), original_max=original_max, original_freeze=original_freeze,
                budget=budget, ttl=ttl, guard=str(guarddir), guard_identities=guard['identities'],
                monitor_pid=guard['monitor_pid'], start=time.monotonic(),
                boot=Path('/proc/sys/kernel/random/boot_id').read_text().strip(),
                prior_ids={name: prior[name]['image'] for name in TARGETS}, new_ids=new_ids,
                parent_by_service=PARENTS, anchor_owner=marker,
                source_sha256=hashlib.sha256(Path(__file__).read_bytes()).hexdigest())
            store(self.base, original)
            store(self.beat, dict(t=time.monotonic(), mode='armed', opened=False, budget=budget))
            # The independent watchdog is started first. Only the outside
            # monitor then writes quotas; the caller can safely be frozen.
            self.start_units()
        except Exception:
            self.abort_arm(marker, attempted, files, original_max, original_freeze)
            raise
        self.event('armed', budget)


    def start_units(self):
        script = str(Path(__file__).resolve())
        for action, unit in (('watchdog', self.watchunit), ('monitor', self.guardunit)):
            if run('systemctl', 'show', '--value', '-p', 'ActiveState', unit, accepted=(0,4)) not in ('active','activating','reloading'):
                self.unit(unit, [sys.executable, '-B', script, action, '--state-dir', str(self.state)],
                    '--slice=system.slice', '--property=CPUQuota=3%', '--property=MemoryMax=64M',
                    '--property=Restart=on-failure', '--property=RestartSec=250ms', '--property=OOMScoreAdjust=-400')


    def emergency_hold(self):
        with self.lock():
            if not self.done.exists():
                self.check(load(self.base))
                self.freeze(True)
                (self.d/"watchdog-hold").touch()

    def watchdog_current(self, now):
        try:
            heartbeat = load(self.watchbeat)["t"]
            return 0 <= time.monotonic()-heartbeat < MAX_AGE
        except (OSError,ValueError,KeyError,TypeError):
            return False

    def remove_fence(self):
        for path in self.configs.values():
            if path.exists():
                need(not path.is_symlink() and path.read_text() == self.fence, 'startup boot fence edited')
                path.unlink()

        # Unit configuration is re-read on the next boot. Keeping this harmless
        # tmpfs marker for the current boot also satisfies any cached condition.
        # It is removed after this release's anchor has stopped and manager reloads.

    def lock(self):
        import fcntl
        f=(self.d/"gate.lock").open("a")
        fcntl.flock(f,fcntl.LOCK_EX)
        return f

    def fresh(self, g, now):
        return g and g.get("mode")=="running" and 0<=time.monotonic()-g.get("heartbeat",-1)<MAX_AGE

    def watch(self):
        last_write=0.0
        while not self.done.exists():
            seed=self.seed()
            try:
                h=load(self.beat)
            except (OSError,ValueError):
                h={}
            now=time.monotonic()
            if now-last_write>=.18:
                store(self.watchbeat, {"t":now}, durable=False)
                last_write=now
            guard = self.guard(seed)
            now = time.monotonic()
            lost = (now - h.get("t",-10) >= MAX_AGE or not guard or
                    not 0<=now-guard.get("heartbeat",-1)<MAX_AGE or now-seed["start"]>=seed["ttl"])
            failed = lost or guard["mode"] != "running"
            if failed:
                with self.lock():
                    if not self.done.exists():
                        self.check(seed)
                        self.freeze(True)
                        if lost and not (self.d/"watchdog-hold").exists():
                            (self.d/"watchdog-hold").touch()
            time.sleep(CHECK)

    def seed(self):
        original=load(self.base)
        if (self.d/"renewed.json").exists():
            original.update(load(self.d/"renewed.json"))
        return original

    def renew(self, guarddir, ttl):
        guard = primary_guard(guarddir)
        need(guard and self.fresh(guard, time.monotonic()), 'fresh primary admission required')
        with self.lock():
            seed = self.seed()
            self.check(seed)
            need(not self.done.exists() and all((group / 'cgroup.freeze').read_text().strip() == '1'
                 for group in GROUPS.values()), 'renewal requires both parents frozen')
            need(smaller_budget(load(self.beat)['budget']) is not None, 'startup minimum budget reached')
            (self.d / 'watchdog-hold').touch()
            store(self.d / 'renewed.json', dict(guard=str(guarddir), guard_identities=guard['identities'],
                monitor_pid=guard['monitor_pid'], start=time.monotonic(), ttl=ttl))
        self.start_units()
        self.event('renewed-frozen')


    def finish(self, seed, reason):
        self.check(seed)
        self.freeze(True)
        for name, group in GROUPS.items():
            for filename, value in (('cpu.max', seed['original_max'][name]), ('cgroup.freeze', seed['original_freeze'][name])):
                (group / filename).write_text(value)
                need((group / filename).read_text().strip() == value, 'application restoration failed')
        store(self.done, dict(reason=reason, t=time.monotonic(), restored=seed['original_max']))
        self.event(reason)


    def loop(self):
        seed=self.seed()
        last=load(self.beat)
        policy=Policy(last["budget"], bool(last.get("opened")))
        policy.last_running_counters = last.get("guard_counters")
        self.check(seed)
        if self.done.exists():
            return
        if last.get("opened"):
            self.freeze(True)  # restart is a new safety hold
        last_state=None
        last_write=0.0
        audited=set()
        auditing=None
        auditing_ids=None
        next_retry=0.0
        while not self.done.exists():
            now=time.monotonic()
            replacement=self.seed()
            if replacement["start"]!=seed["start"]:
                policy=Policy(policy.budget,started=True)
                seed=replacement
            guard=self.guard(seed)
            with self.lock():
                self.check(seed)
                if self.done.exists():
                    break
                hold=self.d/"watchdog-hold"
                forced=hold.exists()
                if forced:
                    hold.unlink()
                now=time.monotonic()
                expired=now-seed["start"]>=seed["ttl"]
                policy.tick(guard,now,forced or expired or not self.watchdog_current(now))
                anchor, ids = self.members()
                need(anchor, "startup anchor disappeared")
                if auditing and auditing.poll() is not None:
                    if auditing.returncode == 0:
                        audited = auditing_ids
                    else:
                        next_retry = now + 1.0
                    auditing = None
                if not ids:
                    audited = set()
                elif ids != audited and not auditing and now >= next_retry:
                    self.freeze(True)
                    auditing_ids = set(ids)
                    auditing = subprocess.Popen([sys.executable, str(Path(__file__).resolve()),"audit",
                                                "--state-dir",str(self.state),"--audit-ids",",".join(sorted(ids))],
                                               stdin=subprocess.DEVNULL,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
                active=policy.opened and not policy.frozen and ids==audited
                mode="expired" if expired else "running" if active else "frozen"
                target=quota_value(policy.budget)
                if not active and (last_state is None or last_state[0] == "running" or any((g / "cgroup.freeze").read_text().strip() != "1" for g in GROUPS.values())):
                    self.freeze(True)
                if any((group / "cpu.max").read_text().strip() != target for group in GROUPS.values()):
                    self.put("cpu.max",target)
                if active:
                    self.freeze(False)
                changed = last_state != (mode,policy.budget)
                if changed:
                    self.event(mode,policy.budget)
                    last_state=(mode,policy.budget)
                if changed or now - last_write >= .25:
                    store(self.beat,dict(t=now,mode=mode,budget=policy.budget,opened=policy.opened,cool_since=policy.cool,guard_counters=policy.last_running_counters),durable=False)
                    last_write = now
                # An intent expires quickly and is issued by a separate process
                # after checking health. Docker inspection never blocks sampling.
                req=self.d/"finish-request.json"
                if req.exists():
                    request=load(req)
                    if 0<=now-request["t"]<=6:
                        a,ids=self.members()
                        if request["kind"]=="release":
                            if active and a and set(request["ids"])==ids and len(ids)==len(TARGETS) and self.fresh(guard,now):
                                self.finish(seed,"healthy")
                        elif request["kind"] == "inconclusive" and active and a and ids == audited and self.fresh(guard, now):
                            self.finish(seed, "unconfirmed-no-rollback")
                        elif request["kind"]=="cancel" and a and not ids:
                            self.finish(seed,"cancelled-empty")
                        elif request['kind'] == 'cancel-prior' and active and a and set(request['ids']) == ids and len(ids) == len(TARGETS) and self.fresh(guard,now):
                            self.finish(seed, 'cancelled-prior')
            time.sleep(CHECK)

    def ready(self):
        seed, heartbeat = self.seed(), load(self.beat)
        now = time.monotonic()
        self.check(seed)
        need(not self.done.exists() and not (self.d / 'watchdog-hold').exists() and self.watchdog_current(now)
             and now - seed['start'] < seed['ttl'] and self.fresh(self.guard(seed), now)
             and 0 <= now - heartbeat['t'] < MAX_AGE and heartbeat['mode'] == 'running'
             and all((group / 'cgroup.freeze').read_text().strip() == '0'
                     and (group / 'cpu.max').read_text().strip() == quota_value(heartbeat['budget'])
                     for group in GROUPS.values()), 'startup currently fenced')


    def audit(self, ids):
        need(0 < len(ids) <= 6 and all(re.fullmatch(r'[0-9a-f]{64}', cid) for cid in ids), 'invalid application IDs')
        seed = self.seed()
        seen = set()
        for name, group in GROUPS.items():
            children = {path.name[7:-6] for path in group.iterdir()
                        if path.is_dir() and re.fullmatch(r'docker-[0-9a-f]{64}[.]scope', path.name)}
            for cid in children & ids:
                directory = ENGINE_CONFIG / cid
                need(directory.resolve() == directory and not directory.is_symlink(), 'linked engine metadata')
                config = load(directory / 'config.v2.json')
                host = load(directory / 'hostconfig.json')
                labels = config['Config']['Labels']
                service = labels.get('com.docker.compose.service')
                need(config['ID'] == cid and labels.get('com.docker.compose.project') == 'clarin'
                     and service in TARGET and PARENTS[service] == name and host['CgroupParent'] == name
                     and config['Image'] in (seed['prior_ids'][service], seed['new_ids'][service]), 'foreign or unexpected application scope')
                seen.add(cid)
        need(seen == ids, 'application audit incomplete')


    def healthy_ids(self, prior=False):
        seed = self.seed()
        before = load(self.state / 'live-before.json')['runtime']
        expected = seed['prior_ids'] if prior or (self.state / 'rollback-requested.json').exists() else seed['new_ids']
        ids = run('docker', 'ps', '--no-trunc', '--filter', 'label=com.docker.compose.project=clarin', '--format', '{{.ID}}').split()
        need(len(ids) == len(before) == 9, 'project membership differs')
        template = '{{.Id}}|{{index .Config.Labels "com.docker.compose.service"}}|{{.Image}}|{{.State.Status}}|{{with index .State "Health"}}{{index . "Status"}}{{else}}none{{end}}|{{.HostConfig.CgroupParent}}|{{.State.Pid}}'
        data = run('docker', 'inspect', '--format', template, *ids)
        found, names = set(), set()
        for line in data.splitlines():
            cid, name, image, status, health, parent, pid = line.split('|')
            need(name in before and name not in names and status == 'running', 'unknown or duplicate runtime service')
            names.add(name)
            if name not in TARGET:
                need(cid == before[name]['container'] and image == before[name]['image']
                     and parent == before[name]['resources']['CgroupParent'] and health in ('healthy','none'), 'sibling changed')
                continue
            need(parent == PARENTS[name] and image == expected[name] and health == 'healthy', 'target not healthy')
            need((PROC / str(int(pid)) / 'cgroup').read_text().strip() ==
                 '0::' + str(GROUPS[parent] / ('docker-' + cid + '.scope')).removeprefix('/sys/fs/cgroup'), 'target process misplaced')
            found.add(cid)
        need(names == set(before) and self.members() == (True, found), 'runtime membership incomplete')
        return sorted(found)


    def complete(self, kind):
        seed = self.seed()
        if (self.d / 'cleanup.json').exists():
            return
        if not self.done.exists():
            ids = [] if kind == 'inconclusive' else self.healthy_ids(prior=kind == 'cancel')
            self.ready()
            store(self.d / 'finish-request.json', dict(kind='cancel-prior' if kind == 'cancel' else kind, ids=ids, t=time.monotonic()))
            deadline = time.monotonic() + 6
            while time.monotonic() < deadline and not self.done.exists():
                time.sleep(.08)
            need(self.done.exists(), 'startup release not confirmed')
        self.check(seed)
        for name, group in GROUPS.items():
            need((group / 'cpu.max').read_text().strip() == seed['original_max'][name]
                 and (group / 'cgroup.freeze').read_text().strip() == seed['original_freeze'][name], 'original parent settings not restored')
        for name, unit in self.anchors.items():
            if self.unit_info(unit).get('LoadState') != 'not-found':
                need(self.anchor_owned(name, seed['anchor_owner']), 'foreign startup anchor')
                run('systemctl', 'stop', unit)
        self.remove_fence()
        run('systemctl', 'daemon-reload', timeout=35)
        if self.gate.exists():
            need(not self.gate.is_symlink() and self.gate.read_text() == seed['anchor_owner'],
                 'startup release gate edited')
            self.gate.unlink()
        for name, group in GROUPS.items():
            need(not (group / self.anchors[name]).exists(), 'startup anchor remains')
        store(self.d / 'cleanup.json', dict(limits_restored=True, anchors_removed=True, boot_fence_removed=True))



def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("action",choices=["arm","renew","monitor","watchdog","ready","release","cancel-empty","inconclusive","status","audit"])
    p.add_argument("--state-dir",type=Path,required=True)
    p.add_argument("--audit-ids",default="")
    p.add_argument("--guard-dir",type=Path)
    p.add_argument("--budget",type=float,choices=(*range(1,25),.5,.25,.125,.1),default=6)
    p.add_argument("--ttl",type=int,default=14400)
    args=p.parse_args()
    need(os.name=="posix" and os.geteuid()==0 and socket.gethostname().split(".")[0]=="srv2210725","wrong operating host")
    os.umask(0o077)
    secure(args.state_dir)
    need(300<=args.ttl<=43200,"invalid supervisor TTL")
    g=Supervisor(args.state_dir)
    if args.action=="arm":
        need(args.guard_dir is not None,"expected guard directory")
        g.arm(args.guard_dir,args.budget,args.ttl)
    elif args.action=="renew":
        need(args.guard_dir is not None,"expected fresh primary guard directory")
        g.renew(args.guard_dir,args.ttl)
    elif args.action in ("monitor","watchdog"):
        try:
            if args.action=="monitor":
                g.loop()
            else:
                g.watch()
        finally:
            g.emergency_hold()
    elif args.action=="ready":
        g.ready()
    elif args.action=="audit":
        g.audit(set(args.audit_ids.split(",")))
    elif args.action in ("release","cancel-empty","inconclusive"):
        g.complete("cancel" if args.action=="cancel-empty" else args.action)
    else:
        print(json.dumps(dict(supervisor=load(g.beat),released=g.done.exists(),
                              cleanup=(g.d/"cleanup.json").exists())))
        return
    print(json.dumps({"action":args.action,"ok":True}))


if __name__=="__main__":
    try:
        main()
    except Abort as e:
        print(json.dumps({"ok":False,"error":str(e)}),file=sys.stderr)
        sys.exit(1)
    except Exception as e:
        print(json.dumps({"ok":False,"error_type":type(e).__name__}),file=sys.stderr)
        sys.exit(1)
