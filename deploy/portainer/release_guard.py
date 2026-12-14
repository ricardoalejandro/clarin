"""One monitored VPS operation. No changes to shared quotas without explicit authorization."""
from contextlib import contextmanager
from pathlib import Path
import hashlib
import json
import os
import socket
import subprocess
import sys
import time

BASE = Path("/root/deploy/clarin")
HOME = Path(__file__).resolve().parent
GUARD = BASE / "ops/cpu_guard_balanced_20261207.py"
PIN = "af1218a16e8d4a0504d27f8d96f0469596837bb5a64f14ce2e38f24ae1daed5b"
GROUP = Path("/sys/fs/cgroup/clarinbuild.slice")
PARENT_STATE = BASE / "ops/daemon-parent-limits.json"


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
          and BASE.resolve(strict=True) == BASE and GUARD.resolve(strict=True) == GUARD
          and hashlib.sha256(GUARD.read_bytes()).hexdigest() == PIN, "wrong_server_or_guard")


def run(*args, **kwargs):
    return subprocess.run(list(map(str, args)), check=True, stdout=subprocess.PIPE,
                          stderr=subprocess.PIPE, **kwargs).stdout


def memory(value):
    run("systemctl", "set-property", "--runtime", "clarinbuild.slice",
        "MemoryHigh=" + ("infinity" if value == "max" else value))
    check((GROUP / "memory.high").read_text().strip() == value, "memory_high_mismatch")


def guard(state, *args, **kwargs):
    return run("/usr/bin/python3", GUARD, "--state-dir", state, *args, **kwargs)


def admit(state):
    data = read(state / "state.json")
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
def monitored(job, budget=22):
    """Run owner outside the task slice so cleanup survives a dropped connection."""
    import fcntl
    host()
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
            check(5 <= budget <= 60, "invalid_budget")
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
