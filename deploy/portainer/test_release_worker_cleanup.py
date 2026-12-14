"""A killed worker must not leave production frozen or retry the stack PUT."""
from contextlib import nullcontext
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
        self.control = self.job / "startup-control"
        self.control.mkdir(parents=True)
        self.state = self.root / "logs" / ("cpu-manual-" + self.job.name)
        self.parent = self.root / "parent.json"
        server.save(self.job / "action.json", dict(action="publicar", cuota_compartida_autorizada=True,
                                                  package=None))
        server.checkpoint(self.job, status="running", activation_requested=True)
        server.save(self.parent, {"manual_owner": self.job.name})
        server.save(self.control / "original.json", {"guard": str(self.state)})
        self.enterContext(patch.object(server, "PARENT_STATE", self.parent))
        self.enterContext(patch.object(server, "monitored", return_value=nullcontext(self.state)))
        self.enterContext(patch.object(server, "guard", side_effect=subprocess.CalledProcessError(137, "worker")))
        self.admit = self.enterContext(patch.object(server, "admit"))
        self.sleep = self.enterContext(patch.object(server.time, "sleep"))
        self.run = self.enterContext(patch.object(server, "run"))
        self.apply = self.enterContext(patch.object(server.stack, "apply"))
        self.enterContext(patch.object(subprocess, "run", side_effect=AssertionError("unexpected process")))

    def mark_clean(self):
        server.save(self.control / "released.json", {"reason": "unconfirmed-no-rollback"})
        server.save(self.control / "cleanup.json", {"limits_restored": True})

    def test_owner_closes_admission_before_shared_restore_after_sigkill(self):
        def controlled(*args, **kwargs):
            if "inconclusive" in args:
                self.assertEqual(args[-1], self.job)
                self.mark_clean()
            elif "restore-parent" in args:
                self.assertFalse(guard.startup_pending(self.job))
            else:
                self.fail("Only admission cleanup and quota restoration are permitted")
        self.run.side_effect = controlled
        server.owner(self.job)
        self.assertEqual(self.run.call_count, 2)
        self.apply.assert_not_called()
        rec = server.read(self.job / "receipt.json")
        self.assertEqual(rec["status"], "unconfirmed")
        self.assertTrue(rec["startup_cleanup_recovered"])
        self.assertFalse(rec["startup_cleanup_pending"])

    def test_recovery_waits_for_guard_and_reconciles_lost_cleanup_response(self):
        self.admit.side_effect = [guard.Blocked("paused"), True]
        def lost_response(*args, **kwargs):
            self.mark_clean()
            raise subprocess.TimeoutExpired("inconclusive", 90)
        self.run.side_effect = lost_response
        server.recover_startup(self.job, self.state)
        self.sleep.assert_called_once()
        self.run.assert_called_once()
        self.apply.assert_not_called()

    def test_interrupted_finalization_after_release_needs_only_cleanup(self):
        server.save(self.control / "released.json", {"reason": "healthy"})
        self.run.side_effect = lambda *a, **k: self.mark_clean()
        server.recover_startup(self.job, self.state)
        self.admit.assert_not_called()
        self.run.assert_called_once()

    def test_foreign_guard_and_parent_untouched(self):
        server.save(self.control / "original.json", {"guard": "different"})
        server.save(self.parent, {"manual_owner": "different"})
        server.owner(self.job)
        self.run.assert_not_called()
        self.assertTrue(server.read(self.job / "receipt.json")["startup_cleanup_pending"])

    def test_no_startup_or_already_clean_is_inert(self):
        server.recover_startup(self.root / "never-armed", self.state)
        self.mark_clean()
        server.recover_startup(self.job, self.state)
        self.run.assert_not_called()

    def test_cleanup_requires_durable_confirmation(self):
        with patch.object(server.time, "monotonic", side_effect=[0., 1., 3.]):
            with self.assertRaisesRegex(guard.Blocked, "startup_cleanup_pending"):
                server.recover_startup(self.job, self.state, timeout=2)
        self.run.assert_called_once()
        self.assertTrue(guard.startup_pending(self.job))

    def test_primary_retained_if_controller_still_armed(self):
        self.guard_fixture()
        with self.assertRaisesRegex(guard.Blocked, "startup_cleanup_pending"):
            with guard.monitored(self.job):
                raise RuntimeError("worker interrupted")
        self.assertNotIn("stop", [call.args[1] for call in self.monitor.call_args_list])
        self.memory.assert_called_once_with("4294967296")

    def test_primary_and_task_memory_restored_after_controller_confirmation(self):
        self.guard_fixture()
        with guard.monitored(self.job):
            self.mark_clean()
        self.assertIn("stop", [call.args[1] for call in self.monitor.call_args_list])
        self.assertEqual(self.memory.call_args.args, ("max",))

    def guard_fixture(self):
        group = self.root / "group"
        group.mkdir()
        (self.root / "ops").mkdir()
        for name, value in {"cpu.max": "max 100000", "memory.high": "max", "cgroup.freeze": "0",
                            "cgroup.events": "populated 0"}.items():
            (group / name).write_text(value)
        self.enterContext(patch.multiple(guard, BASE=self.root, GROUP=group, host=MagicMock(), admit=MagicMock()))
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
