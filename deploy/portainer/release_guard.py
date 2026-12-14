"""Passive monitoring by default. CPU control requires a per-task budget."""
from collections import deque
from contextlib import contextmanager
from datetime import datetime, timezone
from pathlib import Path
import hashlib
import json
import os
import socket
import subprocess
import sys
import threading
import time

BASE = Path("/root/deploy/clarin")
HOME = Path(__file__).resolve().parent
GUARD = BASE / "ops/cpu_guard_balanced_20261207.py"
PIN = "af1218a16e8d4a0504d27f8d96f0469596837bb5a64f14ce2e38f24ae1daed5b"
GROUP = Path("/sys/fs/cgroup/clarinbuild.slice")
PARENT_STATE = BASE / "ops/daemon-parent-limits.json"
OWNER = Path("/run/clarin-preserve-work-owner.json")
MEMORY_HIGH = "4294967296"


class Blocked(Exception):
    """Messages are constants safe to report."""


def check(ok, reason):
    if not ok:
        raise Blocked(reason)


def read(path):
    check(path.resolve(strict=True) == path and path.is_file() and path.stat().st_nlink == 1,
          "invalid_file")
    return json.loads(path.read_bytes())


def private(path):
    path.mkdir(parents=True, exist_ok=True, mode=0o700)
    info = path.stat()
    check(path.resolve() == path and path.is_dir() and info.st_uid == os.geteuid()
          and not info.st_mode & 0o077, "private_directory_required")
    return path


def save(path, obj):
    tmp = path.with_suffix(".tmp." + os.urandom(6).hex())
    with tmp.open("x", encoding="utf-8") as f:
        os.chmod(tmp, 0o600)
        json.dump(obj, f, ensure_ascii=False, indent=2, sort_keys=True)
        f.flush()
        os.fsync(f.fileno())
    os.replace(tmp, path)


def host():
    os.umask(0o077)
    check(sys.platform == "linux" and os.geteuid() == 0 and socket.gethostname() == "srv2210725"
          and BASE.resolve(strict=True) == BASE, "wrong_server")


def run(*args, **kwargs):
    return subprocess.run(list(map(str, args)), check=True, stdout=subprocess.PIPE,
                          stderr=subprocess.PIPE, **kwargs).stdout


def memory(value):
    run("systemctl", "set-property", "--runtime", "clarinbuild.slice",
        "MemoryHigh=" + ("infinity" if value == "max" else value))
    check((GROUP / "memory.high").read_text().strip() == value, "memory_high_mismatch")


def _cpu_reading():
    try:
        with Path("/proc/stat").open(encoding="ascii") as stream:
            fields = stream.readline().split()
        if len(fields) >= 9 and fields[0] == "cpu" and all(x.isdigit() for x in fields[1:9]):
            return tuple(map(int, fields[1:9]))
    except (OSError, ValueError):
        pass
    return None


def _endpoint():
    ticks = _cpu_reading()
    return time.monotonic(), datetime.now(timezone.utc).isoformat(), ticks


def _percentages(busy, total, steal, iowait):
    return {key: 100 * value / total if total else None for key, value in
            (("cpu", busy), ("execution", busy - steal), ("steal", steal),
             ("iowait", iowait), ("nonidle", busy + iowait))}


class _ProductionSamples:
    """Count each valid interval once. Invalid endpoints break the rolling window."""
    counters = ("busy_ticks", "total_ticks", "steal_ticks", "iowait_ticks")

    def __init__(self, owner):
        self.window = deque(maxlen=600)
        self.values = dict(owner=owner, mode="running", sample_interval=1.0, samples=0,
                           cpu_sum=0.0, lost_measurements=0, crossings55=0, crossings60=0,
                           latest=None, interval_min=None, interval_max=None, last_600=None)
        self.values.update(dict.fromkeys(self.counters, 0))
        for key in _percentages(0, 0, 0, 0):
            self.values[key + "_average"] = None
            self.values[key + "_peak"] = 0.0

    def record(self, start, end):
        interval = end[0] - start[0]
        v = self.values
        previous = v["latest"]
        v.update(monotonic=end[0], utc=end[1], latest=None)
        row = dict(start_utc=start[1], end_utc=end[1], monotonic=end[0], interval=interval)
        delta = [b - a for a, b in zip(start[2] or (), end[2] or ())]
        if not (0.95 <= interval <= 1.10 and len(delta) == 8 and min(delta) >= 0 and sum(delta)):
            self.window.clear()
            v["last_600"] = None
            v["lost_measurements"] += 1
            return dict(row, valid=False)
        total = sum(delta)
        busy = total - delta[3] - delta[4]
        ticks = (busy, total, delta[7], delta[4])
        values = _percentages(*ticks)
        v["samples"] += 1
        v["cpu_sum"] += values["cpu"]
        v["interval_min"] = min(v["interval_min"] or interval, interval)
        v["interval_max"] = max(v["interval_max"] or interval, interval)
        for key, count in zip(self.counters, ticks):
            v[key] += count
        for key, value in _percentages(*(v[k] for k in self.counters)).items():
            v[key + "_average"] = value
            v[key + "_peak"] = max(v[key + "_peak"], values[key])
        for level in (55, 60):
            if values["cpu"] >= level and (previous is None or previous["cpu"] < level):
                v["crossings" + str(level)] += 1
        latest = dict(values, interval=interval, idle=100 * delta[3] / total,
                      **dict(zip(self.counters, ticks)))
        v["latest"] = latest
        self.window.append((start[1], interval, ticks))
        if len(self.window) == self.window.maxlen:
            totals = map(sum, zip(*(m[2] for m in self.window)))
            v["last_600"] = dict(start_utc=self.window[0][0], end_utc=end[1], samples=600,
                                 seconds=sum(m[1] for m in self.window),
                                 **{k+"_average": p for k, p in _percentages(*totals).items()})
        return {**row, "valid": True, **latest}


@contextmanager
def _sample_production(job, state, owner):
    stats = _ProductionSamples(owner)
    stop = threading.Event()
    with (state / "samples.jsonl").open("x", encoding="ascii") as series, (job / "mpstat.txt").open("x") as log:
        def measure(start):
            time.sleep(max(0, start[0] + 1 - time.monotonic()))
            end = _endpoint()
            series.write(json.dumps(stats.record(start, end)) + "\n")
            series.flush()
            save(state / "state.json", stats.values)
            return end

        def observe(start):
            try:
                while not stop.is_set():
                    start = measure(start)
            except OSError:
                stats.values["recording_error"] = True

        mp = subprocess.Popen(["mpstat", "-P", "ALL", "1"], stdout=log,
                              env={**os.environ, "LC_ALL": "C"})
        try:
            baseline = measure(_endpoint())
            worker = threading.Thread(target=observe, args=(baseline,), name="production-samples")
            worker.start()
            try:
                yield
            finally:
                stop.set()
                worker.join()
        finally:
            stats.values["mpstat_interrupted"] = mp.poll() is not None
            if mp.poll() is None:
                mp.terminate()
                try:
                    mp.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    mp.kill()
                    mp.wait()
            stats.values["mode"] = "finished"
            save(state / "state.json", stats.values)
            save(job / "cpu.json", stats.values)


def production_admit(state):
    return _passive_admit(state, production=True)


def _passive_admit(state, production):
    """Check operation ownership and memory independently of all CPU readings."""
    check(state.parent == BASE / "logs" and state.name.startswith("cpu-manual-")
          and state.is_dir() and private(state) == state, "invalid_production_context")
    owner = read(OWNER)
    data = read(state / "state.json")
    check(owner.get("production") is production and owner["state_dir"] == str(state)
          and owner == data.get("owner") and data["mode"] == "running"
          and (GROUP / "memory.high").read_text().strip() == MEMORY_HIGH,
          "invalid_production_context")
    return data


def _empty_slice():
    return (GROUP.resolve(strict=True) == GROUP and
            "populated 0" in (GROUP / "cgroup.events").read_text().splitlines())


def production_monitor(job):
    return _passive_monitor(job, production=True)


@contextmanager
def _passive_monitor(job, production):
    """Serialize production with QA. Only the task slice's MemoryHigh is modified."""
    import fcntl
    host()
    check(job.is_dir() and private(job) == job, "invalid_release_job")
    state = BASE / "logs" / ("cpu-manual-" + job.name)
    with (BASE / "ops/manual-release.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        check(not os.path.lexists(state) and not os.path.lexists(OWNER) and _empty_slice(),
              "busy_or_reused_guard")
        private(state)
        owner = dict(production=production, state_dir=str(state), pid=os.getpid(), nonce=os.urandom(16).hex())
        with OWNER.open("x", encoding="ascii") as claim:
            json.dump(owner, claim)
        try:
            check(_empty_slice(), "busy_or_reused_guard")
            original = (GROUP / "memory.high").read_text().strip()
            check(original == "max" or original.isdigit(), "invalid_memory_high")
            save(job / "limits.json", {"memory.high": original})
            try:
                memory(MEMORY_HIGH)
                with _sample_production(job, state, owner):
                    _passive_admit(state, production)
                    yield state
            finally:
                try:
                    check(_empty_slice(), "task_pending_cleanup")
                finally:
                    memory(original)
        finally:
            check(read(OWNER) == owner, "production_owner_changed")
            OWNER.unlink()


def guard(state, *args, **kwargs):
    return run("/usr/bin/python3", GUARD, "--state-dir", state, *args, **kwargs)


def admit(state):
    data = read(state / "state.json")
    if (data.get("owner") or {}).get("production") is False:
        return _passive_admit(state, production=False)
    latest = data.get("latest") or {}
    budget = data.get("budget_one_core_percent", 0)
    q, period = (GROUP / "cpu.max").read_text().split()
    check(data["mode"] == "running" and 0 <= time.monotonic() - data["monotonic"] <= 1.10
          and 0.95 <= latest.get("interval", 0) <= 1.10 and 0 <= latest.get("cpu", 100) < 55
          and not any((state / k).exists() for k in ("lost", "fatal", "closing"))
          and 0 < int(q) * 100 <= budget * int(period) and budget <= 60
          and (GROUP / "memory.high").read_text().strip() == "4294967296"
          and (GROUP / "cgroup.freeze").read_text().strip() == "0", "guard_not_ready")
    return data


def startup_pending(job):
    """The independent startup watchdog still needs its primary CPU sampler."""
    directory = job / "startup-control"
    if not os.path.lexists(directory / "original.json"):
        return False
    try:
        return (not (directory / "released.json").is_file() or
                read(directory / "cleanup.json").get("limits_restored") is not True)
    except (Blocked, OSError, ValueError, AttributeError):
        return True


@contextmanager
def monitored(job, *, budget=None):
    """Observe QA unless the caller explicitly requested a temporary budget."""
    if budget is None:
        with _passive_monitor(job, production=False) as state:
            yield state
        return
    check(type(budget) is int and 5 <= budget <= 60, "invalid_budget")
    import fcntl
    host()
    check(GUARD.resolve(strict=True) == GUARD and hashlib.sha256(GUARD.read_bytes()).hexdigest() == PIN,
          "wrong_qa_guard")
    with (BASE / "ops/manual-release.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        state = BASE / "logs" / ("cpu-manual-" + job.name)
        check(not state.exists() and not Path("/run/clarin-preserve-work-owner.json").exists()
              and "populated 0" in (GROUP / "cgroup.events").read_text(), "busy_or_reused_guard")
        previous = {k: (GROUP / k).read_text().strip() for k in ("cpu.max", "memory.high", "cgroup.freeze")}
        check(previous["cgroup.freeze"] == "0", "existing_freeze")
        save(job / "limits.json", previous)
        active = False
        try:
            memory("4294967296")
            guard(state, "start", "--budget", str(budget), "--preserve-work")
            active = True
            admit(state)
            guard(state, "verify")
            with (job / "mpstat.txt").open("x") as log:
                mp = subprocess.Popen(["mpstat", "-P", "ALL", "1"], stdout=log,
                                      env={**os.environ, "LC_ALL": "C"})
                try:
                    yield state
                finally:
                    mp.terminate()
                    mp.wait(timeout=5)
        finally:
            # Stopping the primary while deployment parents are armed causes
            # their independent watchdog to freeze the application indefinitely.
            check(not active or not startup_pending(job), "startup_cleanup_pending_guard_retained")
            try:
                if active:
                    check("populated 0" in (GROUP / "cgroup.events").read_text(), "task_pending_cleanup")
                    guard(state, "stop")
                    save(job / "cpu.json", read(state / "state.json"))
            finally:
                if "populated 0" in (GROUP / "cgroup.events").read_text():
                    memory(previous["memory.high"])
                    check(all((GROUP / k).read_text().strip() == v for k,v in previous.items()),
                          "task_limits_not_restored")


@contextmanager
def authorized_parent(approved, job):
    """One explicit shared budget per operator request. Never adopt another snapshot."""
    check(approved and not PARENT_STATE.exists(), "explicit_shared_budget_required")
    cmd = ("/usr/bin/python3", HOME / "daemon_limits.py")
    env = dict(os.environ, CLARIN_RELEASE_JOB=job.name)
    run(*cmd, "apply-parent", "--budget", "20", env=env)
    try:
        run(*cmd, "verify-parent")
        yield
    finally:
        run(*cmd, "restore-parent", env=env)
