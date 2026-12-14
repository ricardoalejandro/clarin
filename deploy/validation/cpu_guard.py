#!/usr/bin/env python3
"""CPU guard for this deployment only; run on the Linux VPS as root.

The dedicated cgroup limits task processes, including a BuildKit container whose
cgroup parent is SLICE. It does not limit Docker's shared daemon: callers must
separately arrange authorized daemon limits before image pull/load operations.
No application environment or command arguments are recorded in guard state.
"""
from __future__ import annotations

import argparse
from collections import deque
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import re
import signal
import subprocess
import sys
import time
import uuid

SLICE = "clarinbuild.slice"
MONITOR = "clarinvalidation-monitor.service"
WATCHDOG = "clarinvalidation-watchdog.service"
DEFAULT_STATE = Path("/run/clarin-validation")
INTERVAL = 1.0
MIN_INTERVAL = 0.95
MAX_INTERVAL = 1.10
STALE = MAX_INTERVAL
RESUME_SECONDS = 60.0


def systemctl(*args: str, check: bool = True) -> subprocess.CompletedProcess:
    return subprocess.run(["systemctl", *args], check=check,
                          stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)


def atomic_json(path: Path, value: dict) -> None:
    tmp = path.with_suffix(".tmp-" + str(os.getpid()))
    with tmp.open("w", encoding="utf-8") as stream:
        json.dump(value, stream, separators=(",", ":"))
    os.chmod(tmp, 0o600)
    tmp.replace(path)


def load_state(directory: Path) -> dict:
    return json.loads((directory / "state.json").read_text())


def fresh(state: dict) -> bool:
    end = state.get("monotonic") if isinstance(state, dict) else None
    return type(end) in (int, float) and 0 <= time.monotonic() - end <= STALE


def cgroup() -> Path:
    result = systemctl("show", SLICE, "-p", "ControlGroup", "--value", check=False)
    value = result.stdout.strip()
    if value != "/" + SLICE:
        raise RuntimeError("Dedicated deployment cgroup is unavailable")
    path = Path("/sys/fs/cgroup") / value.lstrip("/")
    if not path.is_dir():
        raise RuntimeError("Dedicated deployment cgroup is missing")
    return path


def freeze(enabled: bool) -> None:
    (cgroup() / "cgroup.freeze").write_text("1" if enabled else "0")


def kill_work() -> None:
    group = cgroup()
    (group / "cgroup.freeze").write_text("1")
    # cgroup.kill covers every descendant, including a Docker BuildKit scope.
    (group / "cgroup.kill").write_text("1")


def quota(percent: int | None) -> None:
    # This systemd version resets CPUQuota with an empty assignment.
    value = "" if percent is None else str(percent) + "%"
    systemctl("set-property", "--runtime", SLICE, "CPUQuota=" + value)
    verify_kernel_quota(percent)


def verify_kernel_quota(percent: int | float | None) -> dict:
    group = cgroup()
    maximum = group / "cpu.max"
    if not maximum.exists() and percent is None:
        return {"quota": "max", "controller_enabled": False}
    parts = maximum.read_text().split()
    if len(parts) != 2 or not parts[1].isdigit() or int(parts[1]) <= 0:
        raise RuntimeError("Invalid kernel task quota")
    burst_file = group / "cpu.max.burst"
    burst = int(burst_file.read_text()) if burst_file.exists() else 0
    if percent is None:
        if parts[0] != "max":
            raise RuntimeError("The kernel did not restore the task quota")
    elif (parts[0] == "max" or not parts[0].isdigit() or burst != 0 or
          int(parts[0]) / int(parts[1]) > percent / 100 + 0.000001):
        raise RuntimeError("The kernel did not enforce the task quota")
    return {"quota": parts[0], "period": int(parts[1]), "burst": burst}


def effective_quota_argument(effective: str) -> str:
    if effective in ("", "infinity"):
        return ""
    units = {"us": 1, "ms": 1000, "s": 1000000, "min": 60000000}
    parts = re.findall(r"([0-9.]+)(min|ms|us|s)", effective)
    if not parts or "".join(n + unit for n, unit in parts) != effective.replace(" ", ""):
        raise ValueError("Cannot preserve the existing task quota")
    micros = sum(float(n) * units[unit] for n, unit in parts)
    return f"{micros / 10000:g}%"


def read_cpu() -> tuple[float, list[int]]:
    with Path("/proc/stat").open(encoding="ascii") as stream:
        line = stream.readline().split()
    if not line or line[0] != "cpu" or len(line) < 9:
        raise ValueError("Invalid aggregate /proc/stat sample")
    if not all(field.isdigit() for field in line[1:9]):
        raise ValueError("Invalid aggregate /proc/stat counters")
    values = list(map(int, line[1:9]))
    return time.monotonic(), values


def delta_cpu(previous: tuple, current: tuple) -> dict:
    elapsed = current[0] - previous[0]
    if not MIN_INTERVAL <= elapsed <= MAX_INTERVAL or any(
            len(row) != 8 or any(type(v) is not int or v < 0 for v in row)
            for row in (previous[1], current[1])):
        raise ValueError("Missing, stale, or invalid CPU interval")
    delta = [b - a for a, b in zip(previous[1], current[1])]
    total = sum(delta)
    if total <= 0 or min(delta) < 0:
        raise ValueError("Missing, stale, or invalid CPU interval")
    # guest/guest_nice are already included in user/nice; do not add them.
    busy = total - delta[3] - delta[4]
    return {"interval": elapsed, "total_ticks": total, "busy_ticks": busy,
            "steal_ticks": delta[7], "iowait_ticks": delta[4],
            "cpu": 100.0 * busy / total,
            "execution": 100.0 * (busy - delta[7]) / total,
            "idle": 100.0 * delta[3] / total,
            "iowait": 100.0 * delta[4] / total,
            "steal": 100.0 * delta[7] / total,
            "nonidle": 100.0 * (total - delta[3]) / total}


def averages(busy: int, total: int, steal: int, iowait: int) -> dict:
    return {name + "_average": 100.0 * ticks / total if total else None
            for name, ticks in (("cpu", busy), ("execution", busy - steal),
                                ("steal", steal), ("iowait", iowait),
                                ("nonidle", busy + iowait))}


class CPUStats:
    def __init__(self):
        self.values = {"samples": 0, "cpu_sum": 0.0, "crossings55": 0, "crossings60": 0,
                       "lost_measurements": 0, "sample_interval": INTERVAL,
                       "interval_min": None, "interval_max": None, "last_600": None,
                       **averages(0, 0, 0, 0)}
        for name in ("cpu", "execution", "iowait", "steal", "nonidle"):
            self.values[name + "_peak"] = 0.0
        self.counters = ("busy_ticks", "total_ticks", "steal_ticks", "iowait_ticks")
        self.values.update(dict.fromkeys(self.counters, 0))
        self.window = deque(maxlen=600)
        self.last_cpu = None

    def lost(self):
        self.values["lost_measurements"] += 1
        self.window.clear()
        self.values["last_600"] = None
        self.last_cpu = None

    def record(self, metrics, start_utc, end_utc):
        v = self.values
        v["samples"] += 1
        v["cpu_sum"] += metrics["cpu"]  # legacy diagnostic, averages use ticks
        interval = metrics["interval"]
        v["interval_min"] = min(v["interval_min"] or interval, interval)
        v["interval_max"] = max(v["interval_max"] or interval, interval)
        for name in ("cpu", "execution", "iowait", "steal", "nonidle"):
            v[name + "_peak"] = max(v[name + "_peak"], metrics[name])
        for threshold in (55, 60):
            if metrics["cpu"] >= threshold and (self.last_cpu is None or self.last_cpu < threshold):
                v["crossings" + str(threshold)] += 1
        self.last_cpu = metrics["cpu"]
        for name in self.counters:
            v[name] += metrics[name]
        v.update(averages(*(v[name] for name in self.counters)))
        self.window.append((start_utc, metrics))
        if len(self.window) == 600:
            totals = (sum(m[name] for _, m in self.window) for name in self.counters)
            v["last_600"] = {"start_utc": self.window[0][0], "end_utc": end_utc,
                             "samples": 600, "seconds": sum(m["interval"] for _, m in self.window),
                             **averages(*totals)}


class Policy:
    def __init__(self, budget: int = 10):
        self.mode = "starting"
        self.budget = budget
        self.cool_since: float | None = None
        self.stable_since: float | None = None

    def lost(self) -> str:
        self.mode, self.cool_since = "stopped", None
        self.stable_since = None
        return "kill"

    def sample(self, cpu: float, now: float) -> str | None:
        if cpu >= 40.0:
            self.stable_since = None
        elif self.stable_since is None:
            self.stable_since = now
        if cpu >= 60.0:
            self.cool_since = None
            if self.mode != "stopped":
                self.mode = "stopped"
                return "kill"
            return None
        if cpu >= 55.0:
            self.cool_since = None
            if self.mode in ("starting", "running"):
                self.mode = "paused"
                return "pause"
            return None
        if self.mode == "starting":
            if cpu >= 40.0:
                return None
            self.mode = "running"
            return "ready"
        if self.mode in ("paused", "stopped"):
            if cpu >= 40.0:
                self.cool_since = None
            elif self.cool_since is None:
                self.cool_since = now
            elif now - self.cool_since >= RESUME_SECONDS and self.budget > 1:
                self.budget = max(1, self.budget // 2)
                self.mode, self.cool_since = "running", None
                self.stable_since = now
                return "resume"
        return None

    def budget_rejection(self, percent: int, now: float) -> str | None:
        if type(percent) is not int or not 5 <= percent <= 60:
            return "budget_out_of_range"
        if percent <= self.budget:
            return None
        if self.mode != "running":
            return "guard_not_running"
        if self.stable_since is None or now - self.stable_since < RESUME_SECONDS:
            return "continuous_low_cpu_window_required"
        if percent - self.budget > 20:
            return "increase_exceeds_twenty_points"
        return None

    def changed_budget(self, percent: int, now: float) -> None:
        increased = percent > self.budget
        self.budget = percent
        if increased:
            # A second increase needs its own complete stable window.
            self.stable_since = now


def event(directory: Path, name: str, **values) -> None:
    with (directory / "events.jsonl").open("a", encoding="utf-8") as stream:
        stream.write(json.dumps({"monotonic": time.monotonic(), "utc": datetime.now(timezone.utc).isoformat(), "event": name,
                                 **values}, separators=(",", ":")) + "\n")


def monitor(directory: Path, budget: int) -> int:
    policy = Policy(budget)
    stats = CPUStats()
    previous, previous_utc = None, None
    next_read = time.monotonic()
    stopping = False

    def terminate(_signal, _frame):
        nonlocal stopping
        stopping = True

    signal.signal(signal.SIGTERM, terminate)
    signal.signal(signal.SIGINT, terminate)
    while not stopping:
        time.sleep(max(0.0, next_read - time.monotonic()))
        action, metrics, current = None, None, None
        end_utc = datetime.now(timezone.utc).isoformat()
        try:
            current = read_cpu()
            end_utc = datetime.now(timezone.utc).isoformat()
            if (directory / "lost").exists():
                (directory / "lost").unlink()
                policy.lost()
                stats.lost()
                kill_work()
                event(directory, "watchdog_gap")
                previous = None
            if previous is None:
                # A new anchor after startup or a gap cannot authorize any work.
                previous, previous_utc = current, end_utc
                next_read = current[0] + INTERVAL
                atomic_json(directory / "state.json", {
                    "mode": policy.mode, "monotonic": current[0], "utc": end_utc,
                    "latest": None, "budget_one_core_percent": policy.budget,
                    "stable_since": policy.stable_since, "cool_since": policy.cool_since,
                    **stats.values})
                continue
            metrics = delta_cpu(previous, current)
            action = policy.sample(metrics["cpu"], current[0])
            if action == "pause":
                freeze(True)
            elif action == "kill":
                kill_work()
            elif action == "resume":
                quota(policy.budget)
                freeze(False)
            elif action == "ready":
                freeze(False)
            request_path = directory / "budget-request.json"
            if request_path.exists():
                request = json.loads(request_path.read_text())
                request_path.unlink()
                rejection = policy.budget_rejection(request.get("percent"), current[0])
                requested_at = request.get("monotonic")
                if (type(requested_at) not in (int, float) or
                        not 0 <= current[0] - requested_at <= 10):
                    rejection = "request_expired"
                if rejection is None:
                    quota(request["percent"])
                    policy.changed_budget(request["percent"], current[0])
                    event(directory, "budget_changed", budget=policy.budget)
                else:
                    event(directory, "budget_rejected", reason=rejection)
                atomic_json(directory / "budget-result.json", {
                    "request_id": request.get("request_id"), "accepted": rejection is None,
                    "reason": rejection, "budget_one_core_percent": policy.budget})
            stats.record(metrics, previous_utc, end_utc)
        except Exception as exc:
            metrics = None
            stats.lost()
            action = policy.lost()
            kill_work()
            event(directory, "invalid_sample", error=type(exc).__name__)
        now = current[0] if current is not None else time.monotonic()
        next_read = now + INTERVAL
        state = {"mode": policy.mode, "budget_one_core_percent": policy.budget,
                 "monotonic": now, "utc": end_utc, "cool_since": policy.cool_since,
                 "stable_since": policy.stable_since,
                 "latest": metrics, **stats.values}
        atomic_json(directory / "state.json", state)
        with (directory / "samples.jsonl").open("a", encoding="utf-8") as stream:
            stream.write(json.dumps({"monotonic": now, "start_utc": previous_utc, "end_utc": end_utc,
                                     "valid": metrics is not None,
                                     **(metrics or {})}) + "\n")
        previous, previous_utc = current, end_utc
        if action:
            event(directory, action, budget=policy.budget)
    return 0


def watchdog(directory: Path) -> int:
    last_failure = False
    while not (directory / "closing").exists():
        try:
            state = load_state(directory)
            healthy = fresh(state)
        except (OSError, ValueError):
            healthy = False
        if not healthy and not last_failure:
            kill_work()
            (directory / "lost").touch(mode=0o600)
            event(directory, "watchdog_stale_kill")
        last_failure = not healthy
        time.sleep(0.05)
    return 0


def start(directory: Path, budget: int) -> int:
    if not 5 <= budget <= 60:
        raise ValueError("Budget must be 5..60 percent of one CPU")
    if any(systemctl("is-active", unit, check=False).returncode == 0
           for unit in (MONITOR, WATCHDOG)):
        raise RuntimeError("Guard is already running; use status")
    directory.mkdir(mode=0o700, parents=True, exist_ok=True)
    os.chmod(directory, 0o700)
    if (directory / "state.json").exists():
        raise RuntimeError("State already exists; preserve it and use a new directory")
    original = systemctl("show", SLICE, "-p", "CPUQuotaPerSecUSec", "--value",
                         check=False).stdout.strip()
    original_argument = effective_quota_argument(original)
    created_units: list[str] = []
    quota_installed = False
    try:
        atomic_json(directory / "original-quota.json", {"effective": original})
        # Only an inert task starts before the quota is installed.
        subprocess.run(["systemd-run", "--quiet", "--wait", "--collect",
                        "--unit=clarinvalidation-bootstrap", "--slice=" + SLICE,
                        "--property=CPUQuota=1%", "/usr/bin/true"], check=True)
        quota_installed = True
        quota(budget)
        freeze(True)
        atomic_json(directory / "state.json", {"mode": "starting", "monotonic": time.monotonic()})
        for name in ("samples.jsonl", "events.jsonl"):
            (directory / name).touch(mode=0o600)
        script = str(Path(__file__).resolve())
        for unit, command in ((MONITOR, "monitor"), (WATCHDOG, "watchdog")):
            args = ["systemd-run", "--quiet", "--collect", "--unit=" + unit,
                    "--property=Restart=no", sys.executable, script,
                    "--state-dir", str(directory), command]
            if command == "monitor":
                args += ["--budget", str(budget)]
            created_units.append(unit)
            subprocess.run(args, check=True)
        deadline = time.monotonic() + 8
        while time.monotonic() < deadline:
            state = load_state(directory)
            if state.get("samples", 0) >= 4 and state["mode"] == "running":
                print(json.dumps(state))
                return 0
            time.sleep(0.1)
        raise RuntimeError("Baseline is unavailable or above the start threshold")
    except Exception:
        cleanup_failed_start(directory, created_units, original_argument, quota_installed)
        raise


def cleanup_failed_start(directory: Path, created_units: list[str],
                         original_argument: str, quota_installed: bool) -> None:
    failures: list[str] = []
    (directory / "closing").touch(mode=0o600)
    if quota_installed:
        try:
            kill_work()
        except Exception:
            failures.append("task_stop")
    for unit in created_units:
        stopped = systemctl("stop", unit, check=False)
        if stopped.returncode and systemctl("is-active", unit, check=False).returncode == 0:
            failures.append("unit_stop")
    if quota_installed:
        try:
            systemctl("set-property", "--runtime", SLICE, "CPUQuota=" + original_argument)
            freeze(False)
        except Exception:
            failures.append("quota_restore")
    state = load_state(directory) if (directory / "state.json").exists() else {}
    state.update(mode="failed_start", cleanup_errors=failures, monotonic=time.monotonic())
    atomic_json(directory / "state.json", state)
    if failures:
        raise RuntimeError("CPU guard startup cleanup was incomplete")


def budget_request(directory: Path, percent: int) -> int:
    if not 5 <= percent <= 60:
        raise ValueError("Budget must be 5..60 percent of one CPU")
    state = load_state(directory)
    if not fresh(state):
        raise RuntimeError("Guard measurement is stale")
    request_id = uuid.uuid4().hex
    atomic_json(directory / "budget-request.json", {
        "percent": percent, "monotonic": time.monotonic(), "request_id": request_id})
    deadline = time.monotonic() + 5
    while time.monotonic() < deadline:
        result_path = directory / "budget-result.json"
        if result_path.exists():
            result = json.loads(result_path.read_text())
            if result.get("request_id") == request_id:
                print(json.dumps(result))
                return 0 if result["accepted"] else 75
        time.sleep(0.1)
    raise RuntimeError("Budget request was not acknowledged by the monitor")


def status(directory: Path) -> int:
    state = load_state(directory)
    state["fresh"] = fresh(state)
    print(json.dumps(state))
    return 0 if state["fresh"] and state["mode"] == "running" else 75


def verify_runtime_quota(directory: Path) -> int:
    state = load_state(directory)
    if not fresh(state):
        raise RuntimeError("Guard measurement is stale")
    actual = verify_kernel_quota(state["budget_one_core_percent"])
    parent_state = Path("/root/deploy/clarin/ops/daemon-parent-limits.json")
    parent_verified = False
    if parent_state.exists():
        import importlib.util
        helper = Path(__file__).with_name("daemon_limits.py")
        spec = importlib.util.spec_from_file_location("clarin_daemon_quota_verifier", helper)
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        module.verify_active_parent(parent_state)
        parent_verified = True
    print(json.dumps({"kernel_verified": True, "task_kernel": actual,
                      "budget_one_core_percent": state["budget_one_core_percent"],
                      "parent_kernel_verified": parent_verified, "mode": state["mode"]}))
    return 0


def run(directory: Path, command: list[str], cwd: str | None) -> int:
    if command and command[0] == "--":
        command = command[1:]
    if not command:
        raise ValueError("A task command is required")
    state = load_state(directory)
    if not (fresh(state) and state["mode"] == "running"):
        raise RuntimeError("Guard prevents starting new work")
    unit = "clarinvalidation-task-" + uuid.uuid4().hex[:12]
    args = ["systemd-run", "--quiet", "--wait", "--pipe", "--collect",
            "--unit=" + unit, "--slice=" + SLICE,
            "--property=KillMode=control-group", "--property=CPUWeight=1"]
    if cwd:
        args += ["--working-directory=" + str(Path(cwd).resolve())]
    return subprocess.run(args + command).returncode


def stop(directory: Path, terminate_work: bool) -> int:
    # Close the watchdog first; keep metrics on disk for the final report.
    (directory / "closing").touch(mode=0o600)
    if terminate_work:
        kill_work()
    for unit in (WATCHDOG, MONITOR):
        systemctl("stop", unit, check=False)
    original = directory / "original-quota.json"
    if original.exists():
        argument = effective_quota_argument(json.loads(original.read_text())["effective"])
        systemctl("set-property", "--runtime", SLICE, "CPUQuota=" + argument)
    else:
        quota(None)
    freeze(False)
    state = load_state(directory)
    state["mode"] = "finished"
    atomic_json(directory / "state.json", state)
    print(json.dumps(state))
    return 0


def selftest() -> int:
    import unittest

    class GuardTests(unittest.TestCase):
        def test_host_aggregate_ignores_guest_and_cpu_rows(self):
            from unittest.mock import mock_open, patch
            content = "cpu 20 1 9 50 5 2 3 10 7 1\ncpu0 1 2 3 4 5 6 7 8\n"
            with patch.object(Path, "open", mock_open(read_data=content)):
                _, counters = read_cpu()
            row = delta_cpu((0.0, [0] * 8), (1.0, counters))
            self.assertEqual(row["cpu"], 45.0)
            self.assertEqual(row["execution"], 35.0)
            self.assertEqual(row["nonidle"], 50.0)
            self.assertEqual(row["steal"], 10.0)
            self.assertEqual(row["iowait"], 5.0)

        def test_invalid_and_expired_intervals_fail_closed(self):
            for duration in (0.95, 1.0, 1.10):
                self.assertEqual(delta_cpu((0, [0]*8), (duration, [1]*8))["interval"], duration)
            for current in ((0.5, [1] * 8), (0.949, [1]*8), (1.101, [1]*8),
                            (float("nan"), [1]*8), (1, [0]*8), (1, [-1]*8),
                            (1, [1]*7), (1, [1]*9), (1, [None]*8)):
                with self.assertRaises(ValueError):
                    delta_cpu((0.0, [0] * 8), current)
            with self.assertRaises(ValueError):
                delta_cpu((0, [2]*8), (1, [1, 5, 5, 5, 5, 5, 5, 5]))
            from unittest.mock import mock_open, patch
            for content in ("cpu0 1 1 1 1 1 1 1 1", "cpu 1 1 1", "cpu 1 -1 1 1 1 1 1 1"):
                with patch.object(Path, "open", mock_open(read_data=content)), self.assertRaises(ValueError):
                    read_cpu()

        def test_weighted_averages_threshold_crossings_and_ten_minute_gaps(self):
            stats = CPUStats()
            for i in range(600):
                counts = [25, 0, 0, 40, 0, 0, 0, 35] if i % 2 else [0, 0, 0, 20, 0, 0, 0, 0]
                stats.record(delta_cpu((i, [0]*8), (i+1, counts)), i, i+1)
            for metrics in (stats.values, stats.values["last_600"]):
                self.assertEqual(metrics["cpu_average"], 50.0)
                self.assertAlmostEqual(metrics["execution_average"], 100 * 25 / 120)
                self.assertEqual(metrics["samples"], 600)
            self.assertEqual(stats.values["crossings55"], 300)
            self.assertEqual(stats.values["crossings60"], 300)
            self.assertEqual(stats.values["last_600"]["start_utc"], 0)
            self.assertEqual(stats.values["last_600"]["end_utc"], 600)
            stats.lost()
            self.assertIsNone(stats.values["last_600"])
            self.assertEqual(stats.values["lost_measurements"], 1)
            self.assertEqual(stats.values["cpu_average"], 50.0)

        def test_monitor_kills_on_steal_stale_window_and_unreadable_counters(self):
            from unittest.mock import patch
            import tempfile
            now = [0.0]
            def sleep(seconds):
                now[0] += seconds
            counts = [
                (0, [0]*8), (1, [10, 0, 0, 90, 0, 0, 0, 0]),
                (2, [25, 0, 0, 135, 0, 0, 0, 40]),  # 55% incl. steal
                (3, [40, 0, 0, 175, 0, 0, 0, 85]),  # 60% incl. steal
                (4.2, [41, 0, 0, 280, 0, 0, 0, 85]), None]
            handlers = {}
            def read():
                row = counts.pop(0)
                if row is None:
                    handlers[signal.SIGTERM](None, None)
                    raise OSError("synthetic unavailable sample")
                now[0] = row[0]
                return row
            with tempfile.TemporaryDirectory() as tmp, \
                    patch(__name__ + ".signal.signal", side_effect=handlers.__setitem__), \
                    patch(__name__ + ".read_cpu", side_effect=read), \
                    patch(__name__ + ".time.monotonic", side_effect=lambda: now[0]), \
                    patch(__name__ + ".time.sleep", side_effect=sleep), \
                    patch(__name__ + ".freeze") as frozen, patch(__name__ + ".kill_work") as killed:
                monitor(Path(tmp), 10)
                report = load_state(Path(tmp))
                self.assertEqual(report["mode"], "stopped")
                self.assertEqual(report["samples"], 3)
                self.assertEqual(report["lost_measurements"], 2)
                self.assertEqual(report["crossings55"], 1)
                self.assertEqual(report["crossings60"], 1)
                self.assertEqual(report["cpu_peak"], 60)
                self.assertEqual(report["execution_peak"], 15)
                self.assertEqual(killed.call_count, 3)
                self.assertEqual([c.args for c in frozen.call_args_list], [(False,), (True,)])

        def test_pause_stop_and_continuous_cooldown(self):
            policy = Policy(50)
            self.assertEqual(policy.sample(10, 0), "ready")
            self.assertEqual(policy.sample(55, 1), "pause")
            self.assertEqual(policy.sample(60, 2), "kill")
            policy.sample(30, 3)
            self.assertIsNone(policy.sample(40, 62))
            policy.sample(30, 63)
            self.assertIsNone(policy.sample(30, 122.9))
            self.assertEqual(policy.sample(30, 123), "resume")
            self.assertEqual(policy.budget, 25)
            policy.lost()
            self.assertEqual(policy.mode, "stopped")
            self.assertIsNone(policy.cool_since)

        def test_unlimited_quota_is_reset_with_empty_assignment(self):
            from unittest.mock import patch
            with patch(__name__ + ".systemctl") as command, \
                    patch(__name__ + ".verify_kernel_quota") as verify:
                quota(None)
            command.assert_called_once_with("set-property", "--runtime", SLICE, "CPUQuota=")
            verify.assert_called_once_with(None)
            self.assertEqual(effective_quota_argument("infinity"), "")
            self.assertEqual(effective_quota_argument("250ms"), "25%")

        def test_kernel_quota_rejects_ignored_or_excessive_cap(self):
            import tempfile
            from unittest.mock import patch
            with tempfile.TemporaryDirectory() as temporary:
                group = Path(temporary)
                (group / "cpu.max.burst").write_text("0")
                with patch(__name__ + ".cgroup", return_value=group):
                    (group / "cpu.max").write_text("max 100000")
                    with self.assertRaises(RuntimeError):
                        verify_kernel_quota(10)
                    (group / "cpu.max").write_text("20000 100000")
                    with self.assertRaises(RuntimeError):
                        verify_kernel_quota(10)
                    (group / "cpu.max").write_text("10000 100000")
                    self.assertEqual(verify_kernel_quota(10)["quota"], "10000")
                    (group / "cpu.max.burst").write_text("1000")
                    with self.assertRaises(RuntimeError):
                        verify_kernel_quota(10)

        def test_budget_increases_require_separate_stable_windows(self):
            policy = Policy(10)
            policy.sample(10, 0)
            self.assertEqual(policy.budget_rejection(30, 59.9), "continuous_low_cpu_window_required")
            self.assertIsNone(policy.budget_rejection(30, 60))
            self.assertEqual(policy.budget_rejection(31, 60), "increase_exceeds_twenty_points")
            policy.changed_budget(30, 60)
            self.assertEqual(policy.budget_rejection(50, 119.9), "continuous_low_cpu_window_required")
            self.assertIsNone(policy.budget_rejection(5, 61))
            policy.sample(40, 120)
            self.assertEqual(policy.budget_rejection(50, 180), "continuous_low_cpu_window_required")

        def test_failed_start_stops_only_created_units_and_restores_quota(self):
            import tempfile
            from unittest.mock import patch, MagicMock
            with tempfile.TemporaryDirectory() as temporary:
                directory = Path(temporary)
                with patch(__name__ + ".systemctl", return_value=MagicMock(returncode=0)) as command, \
                        patch(__name__ + ".kill_work") as kill, patch(__name__ + ".freeze") as thaw:
                    cleanup_failed_start(directory, [WATCHDOG], "", True)
                kill.assert_called_once_with()
                thaw.assert_called_once_with(False)
                self.assertEqual(command.call_args_list[0].args, ("stop", WATCHDOG))
                self.assertEqual(command.call_args_list[1].args,
                                 ("set-property", "--runtime", SLICE, "CPUQuota="))
                self.assertEqual(load_state(directory)["mode"], "failed_start")

    suite = unittest.defaultTestLoader.loadTestsFromTestCase(GuardTests)
    return 0 if unittest.TextTestRunner(verbosity=2).run(suite).wasSuccessful() else 1


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--state-dir", type=Path, default=DEFAULT_STATE)
    sub = parser.add_subparsers(dest="command", required=True)
    for name in ("start", "monitor"):
        sub.add_parser(name).add_argument("--budget", type=int, required=True)
    sub.add_parser("budget").add_argument("--percent", type=int, required=True)
    sub.add_parser("watchdog")
    sub.add_parser("status")
    sub.add_parser("verify")
    sub.add_parser("selftest")
    sub.add_parser("stop").add_argument("--terminate-work", action="store_true")
    task = sub.add_parser("run")
    task.add_argument("--cwd")
    task.add_argument("args", nargs=argparse.REMAINDER)
    args = parser.parse_args()
    if args.command == "selftest":
        return selftest()
    if os.geteuid() != 0:
        raise RuntimeError("Run this deployment guard as root on the VPS")
    os.umask(0o077)
    directory = args.state_dir.resolve()
    if args.command == "start":
        return start(directory, args.budget)
    if args.command == "monitor":
        return monitor(directory, args.budget)
    if args.command == "watchdog":
        return watchdog(directory)
    if args.command == "status":
        return status(directory)
    if args.command == "verify":
        return verify_runtime_quota(directory)
    if args.command == "run":
        return run(directory, args.args, args.cwd)
    if args.command == "budget":
        return budget_request(directory, args.percent)
    return stop(directory, args.terminate_work)


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except Exception as error:
        # Never render command arguments, subprocess outputs, or file contents.
        print("CPU guard: " + type(error).__name__ + ": " + str(error)
              if not isinstance(error, subprocess.CalledProcessError)
              else "CPU guard: system operation failed", file=sys.stderr)
        raise SystemExit(1)
