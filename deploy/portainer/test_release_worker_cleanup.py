"""Uncertain production outcomes and cleanup of legacy QA supervision."""
from contextlib import nullcontext
import hashlib
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import MagicMock, patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import release_guard as guard
import release_server as server


class WorkerCleanup(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()
        self.job = self.root / "attempt"
        self.state = self.root / "logs" / ("cpu-manual-" + self.job.name)
        self.parent = self.root / "parent.json"
        self.job.mkdir()
        server.save(self.job / "action.json", dict(action="publicar", package=None))
        server.checkpoint(self.job, status="running")
        self.enterContext(patch.object(server, "PARENT_STATE", self.parent))
        self.enterContext(patch.object(server, "production_monitor", return_value=nullcontext(self.state)))
        self.admit = self.enterContext(patch.object(server, "admit"))
        self.run = self.enterContext(patch.object(server, "run"))
        self.apply = self.enterContext(patch.object(server.stack, "apply"))
        self.enterContext(patch.object(subprocess, "run", side_effect=AssertionError("unexpected process")))

    def test_owner_uses_no_cpu_quotas_and_never_retries_ambiguous_put(self):
        server.checkpoint(self.job, activation_requested=True)
        self.run.side_effect = subprocess.CalledProcessError(137, "worker")
        server.owner(self.job)
        self.run.assert_called_once()
        self.assertNotIn("CPUQuota", str(self.run.call_args))
        self.assertIn("--slice=clarinbuild.slice", self.run.call_args.args)
        self.assertNotIn("daemon_limits", str(self.run.call_args))
        self.apply.assert_not_called()
        self.assertEqual(server.read(self.job / "receipt.json")["status"], "unconfirmed")

    def test_owner_does_not_assume_worker_success(self):
        server.owner(self.job)
        self.run.assert_called_once()
        self.assertEqual(server.read(self.job / "receipt.json")["reason"], "worker_outcome_missing")

    def test_job_preserves_worker_status_and_reports_cpu_spikes(self):
        def worker(*args, **kwargs):
            server.checkpoint(self.job, status="prepared")
            server.save(self.job / "cpu.json", dict(cpu_peak=99, crossings60=20, lost_measurements=1))
        self.run.side_effect = worker
        server.owner(self.job)
        rec = server.read(self.job / "receipt.json")
        self.assertEqual(rec["status"], "prepared")
        self.assertEqual(rec["cpu"]["cpu_peak"], 99)

    def test_cleanup_on_early_failure(self):
        self.admit.side_effect = guard.Blocked("memory_high_mismatch")
        server.owner(self.job)
        self.run.assert_not_called()
        rec = server.read(self.job / "receipt.json")
        self.assertEqual(rec["status"], "failed")
        self.assertTrue(rec["finished"])

    def mark_clean(self):
        server.save(self.control / "released.json", {"reason": "healthy"})
        server.save(self.control / "cleanup.json", {"limits_restored": True})

    def test_primary_retained_if_controller_still_armed(self):
        self.guard_fixture()
        with self.assertRaisesRegex(guard.Blocked, "startup_cleanup_pending"):
            with guard.monitored(self.job, budget=22):
                raise RuntimeError("worker interrupted")
        self.assertNotIn("stop", [call.args[1] for call in self.monitor.call_args_list])
        self.memory.assert_called_once_with("4294967296")

    def test_primary_and_task_memory_restored_after_controller_confirmation(self):
        self.guard_fixture()
        with guard.monitored(self.job, budget=22):
            self.mark_clean()
        self.assertIn("stop", [call.args[1] for call in self.monitor.call_args_list])
        self.assertEqual(self.memory.call_args.args, ("max",))

    def guard_fixture(self):
        self.control = self.job / "startup-control"
        self.control.mkdir()
        server.save(self.control / "original.json", {"guard": str(self.state)})
        group = self.root / "group"
        group.mkdir()
        (self.root / "ops").mkdir()
        for name, value in {"cpu.max": "max 100000", "memory.high": "max", "cgroup.freeze": "0",
                            "cgroup.events": "populated 0"}.items():
            (group / name).write_text(value)
        controller = self.root / "ops" / "controller.py"
        controller.write_bytes(b"# test QA controller")
        self.enterContext(patch.multiple(guard, BASE=self.root, GROUP=group, GUARD=controller,
                        PIN=hashlib.sha256(controller.read_bytes()).hexdigest(), host=MagicMock(), admit=MagicMock()))
        self.enterContext(patch.dict(sys.modules, {"fcntl": MagicMock()}))
        self.enterContext(patch.object(subprocess, "Popen"))
        self.memory = self.enterContext(patch.object(guard, "memory"))
        def simulate(state, action, *args):
            if action == "start":
                state.mkdir(parents=True)
                server.save(state / "state.json", dict(samples=1))
        self.monitor = self.enterContext(patch.object(guard, "guard", side_effect=simulate))
        original_exists = Path.exists
        self.enterContext(patch.object(Path, "exists", lambda p:
            False if p.name == "clarin-preserve-work-owner.json" else original_exists(p)))


if __name__ == "__main__":
    unittest.main()
