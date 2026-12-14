"""Passive production monitoring with a simulated cgroup and no real processes."""
from pathlib import Path
import json
import sys
import tempfile
import unittest
from unittest.mock import Mock, mock_open, patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import release_guard as monitor


def point(t, user=0, idle=0, wait=0, steal=0):
    return t, str(t), (user, 0, 0, idle, wait, 0, 0, steal)


class Accounting(unittest.TestCase):
    def test_aggregate_only_ignores_guest_and_cpu_rows(self):
        for row, expected in [("cpu 1 2 3 4 5 6 7 8 11 14", tuple(range(1, 9))),
                              ("cpu0 1 2 3 4 5 6 7 8", None), ("cpu 1 2 3", None),
                              ("cpu 1 2 3 4 5 6 -1 8", None)]:
            with patch.object(Path, "open", mock_open(read_data=row + "\ncpu1 9 9 9 9 9 9 9 9")):
                self.assertEqual(monitor._cpu_reading(), expected)

    def test_tick_weighted_and_informational_thresholds(self):
        metrics = monitor._ProductionSamples({})
        points = [point(0), point(1, 50, 30, 10, 10), point(2, 150, 30, 10, 10),
                  point(3, 160, 320, 10, 10), point(4, 215, 365, 10, 10)]
        for start, end in zip(points, points[1:]):
            self.assertTrue(metrics.record(start, end)["valid"])
        values = metrics.values
        self.assertEqual((values["samples"], values["total_ticks"], values["busy_ticks"]), (4, 600, 225))
        self.assertEqual((values["crossings55"], values["crossings60"]), (2, 1))
        self.assertEqual(values["cpu_peak"], 100)
        self.assertEqual(values["cpu_average"], 37.5)
        self.assertAlmostEqual(values["execution_average"], 100 * 215 / 600)
        self.assertAlmostEqual(values["nonidle_average"], 100 * 235 / 600)
        self.assertEqual((values["steal_peak"], values["iowait_peak"]), (10, 10))
        self.assertEqual(values["mode"], "running")

    def test_gaps_break_window_and_never_add_ticks(self):
        metrics = monitor._ProductionSamples({})
        for i in range(600):
            metrics.record(point(i, i), point(i + 1, i + 1))
        self.assertEqual(metrics.values["last_600"]["cpu_average"], 100)
        for end in (point(602, 601), point(601, 599), point(601, 600), (601, "601", None)):
            self.assertFalse(metrics.record(point(600, 600), end)["valid"])
        self.assertIsNone(metrics.values["last_600"])
        self.assertEqual(metrics.values["lost_measurements"], 4)
        self.assertEqual(metrics.values["total_ticks"], 600)
        self.assertEqual(metrics.values["samples"], 600)
        self.assertEqual(metrics.values["mode"], "running")


class Lifecycle(unittest.TestCase):
    def setUp(self):
        self.home = Path(self.enterContext(tempfile.TemporaryDirectory())).resolve()
        self.job = self.home / "historial" / "example"
        self.job.mkdir(parents=True)
        (self.home / "ops").mkdir()
        self.group = self.home / "clarinbuild.slice"
        self.group.mkdir()
        self.events = self.group / "cgroup.events"
        self.events.write_text("populated 0\nfrozen 0\n")
        self.high = self.group / "memory.high"
        self.high.write_text("max")
        self.owner = self.home / "claim.json"
        self.state = self.home / "logs" / "cpu-manual-example"
        self.locking = Mock(LOCK_NB=4, LOCK_EX=2)
        self.enterContext(patch.dict(sys.modules, {"fcntl": self.locking}))
        self.enterContext(patch.multiple(monitor, BASE=self.home, GROUP=self.group, OWNER=self.owner))
        self.enterContext(patch.object(monitor, "host"))
        self.enterContext(patch.object(monitor, "private", side_effect=self.private))
        self.enterContext(patch.object(monitor, "guard", side_effect=AssertionError("QA invoked")))
        self.run = self.enterContext(patch.object(monitor, "run", side_effect=self.set_property))
        self.process = self.enterContext(patch.object(monitor.subprocess, "Popen"))
        self.process.return_value.poll.return_value = None
        self.enterContext(patch.object(monitor, "_endpoint", side_effect=[point(0), point(1, 100)]))
        self.enterContext(patch.object(monitor.time, "sleep"))
        self.enterContext(patch.object(monitor.threading, "Thread"))

    @staticmethod
    def private(path):
        path.mkdir(parents=True, exist_ok=True)
        return path

    def set_property(self, *args):
        self.assertEqual(args[:-1], ("systemctl", "set-property", "--runtime", "clarinbuild.slice"))
        self.assertTrue(args[-1].startswith("MemoryHigh="))
        setting = args[-1].split("=", 1)[1]
        self.high.write_text("max" if setting == "infinity" else setting)

    def test_stale_and_high_cpu_never_gate_a_release(self):
        with monitor.production_monitor(self.job) as state:
            self.assertEqual(state, self.state)
            self.assertEqual(self.high.read_text(), "4294967296")
            self.assertEqual(monitor.production_admit(state)["cpu_peak"], 100)
            self.assertEqual(monitor.read(self.owner)["state_dir"], str(state))
            self.assertEqual(self.locking.flock.call_args.args[1], 6)
        self.assertFalse(self.owner.exists())
        self.assertEqual(self.high.read_text(), "max")
        self.assertEqual(self.run.call_count, 2)
        self.assertEqual(self.process.call_args.args[0], ["mpstat", "-P", "ALL", "1"])
        self.assertEqual(self.process.call_args.kwargs["env"]["LC_ALL"], "C")
        self.process.return_value.terminate.assert_called_once()
        stats = monitor.read(self.job / "cpu.json")
        self.assertEqual(stats, monitor.read(state / "state.json"))
        self.assertEqual(stats["mode"], "finished")
        self.assertEqual(json.loads((state / "samples.jsonl").read_text())["cpu"], 100)

    def test_qa_is_passive_at_full_cpu_and_never_a_production_owner(self):
        with monitor.monitored(self.job) as state:
            self.assertEqual(monitor.admit(state)["cpu_peak"], 100)
            self.assertEqual(self.high.read_text(), "4294967296")
            self.assertIs(monitor.read(self.owner)["production"], False)
            with self.assertRaises(monitor.Blocked):
                monitor.production_admit(state)
        self.assertFalse(self.owner.exists())
        self.assertEqual(self.high.read_text(), "max")
        self.assertEqual(self.run.call_count, 2)

    def test_invalid_explicit_budget_never_touches_resources(self):
        for value in (True, 0, -1, 61, "20"):
            with self.assertRaisesRegex(monitor.Blocked, "invalid_budget"):
                with monitor.monitored(self.job, budget=value):
                    self.fail()
        self.run.assert_not_called()

    def test_memory_drift_fails_and_restores_original_numeric_setting(self):
        self.high.write_text("123456")
        with self.assertRaisesRegex(monitor.Blocked, "invalid_production_context"):
            with monitor.production_monitor(self.job) as state:
                self.high.write_text("0")
                monitor.production_admit(state)
        self.assertEqual(self.high.read_text(), "123456")
        self.assertEqual(monitor.read(self.job / "limits.json"), {"memory.high": "123456"})
        self.assertFalse(self.owner.exists())
        self.assertTrue((self.job / "cpu.json").is_file())

    def test_no_adoption_of_qa_or_existing_work(self):
        self.owner.write_text("{}")
        with self.assertRaisesRegex(monitor.Blocked, "busy_or_reused_guard"):
            with monitor.production_monitor(self.job):
                self.fail()
        self.assertEqual(self.owner.read_text(), "{}")
        self.owner.unlink()
        self.events.write_text("populated 1")
        with self.assertRaisesRegex(monitor.Blocked, "busy_or_reused_guard"):
            with monitor.production_monitor(self.job):
                self.fail()
        self.run.assert_not_called()

    def test_occupied_slice_on_exit_is_reported_without_leaking_memory_setting(self):
        with self.assertRaisesRegex(monitor.Blocked, "task_pending_cleanup"):
            with monitor.production_monitor(self.job):
                self.events.write_text("populated 1")
        self.assertEqual(self.high.read_text(), "max")

    def test_foreign_owner_is_never_removed(self):
        with self.assertRaisesRegex(monitor.Blocked, "production_owner_changed"):
            with monitor.production_monitor(self.job) as state:
                self.owner.write_text("{}")
                with self.assertRaisesRegex(monitor.Blocked, "invalid_production_context"):
                    monitor.production_admit(state)
        self.assertEqual(self.owner.read_text(), "{}")


if __name__ == "__main__":
    unittest.main()
