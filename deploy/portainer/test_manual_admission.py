"""Pure contracts and arm failures using synthetic cgroups and fake systemd."""
import copy
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock, patch

path = Path(__file__).with_name('manual_admission.py')
spec = importlib.util.spec_from_file_location('startup_events_contract', path)
s = importlib.util.module_from_spec(spec)
spec.loader.exec_module(s)


def raw(end=100., sequence=1, cpu=10., **changes):
    value = dict(mode='running', monotonic=end, samples=sequence, cpu_sum=sequence * cpu,
                 crossings55=0, crossings60=0, lost_measurements=0,
                 preserve_work=True, stable_since=0., latest=dict(interval=1., cpu=cpu))
    value.update(changes)
    return value


def record(end=100., sequence=1, cpu=10., **changes):
    return s.adapt_guard_state(raw(end, sequence, cpu, **changes), end + .1,
                               {'monitor': {'pid': 9}})


class GuardContract(unittest.TestCase):
    def test_current_complete_one_second_state_is_admitted(self):
        value = record()
        self.assertEqual((value['samples'], value['heartbeat'], value['cpu']), (1, 100., 10.))

    def test_stale_state_is_rejected(self):
        with self.assertRaises(s.Abort):
            s.adapt_guard_state(raw(), 101.11, {'monitor': {'pid': 9}})

    def test_future_state_is_rejected(self):
        with self.assertRaises(s.Abort):
            s.adapt_guard_state(raw(), 99.9, {'monitor': {'pid': 9}})

    def test_short_and_long_windows_are_rejected(self):
        for duration in (.5, .949, 1.101, float('nan')):
            value = raw(latest=dict(interval=duration, cpu=10.))
            with self.subTest(duration=duration), self.assertRaises(s.Abort):
                s.adapt_guard_state(value, 100.1, {'monitor': {'pid': 9}})

    def test_counter_booleans_and_negative_counts_are_rejected(self):
        for key in ('samples', 'crossings55', 'crossings60', 'lost_measurements'):
            for wrong in (True, -1):
                with self.subTest(key=key, wrong=wrong), self.assertRaises(s.Abort):
                    record(**{key: wrong})

    def test_invalid_cpu_is_rejected(self):
        for cpu in (-.1, 100.1, float('nan'), float('inf'), True):
            with self.subTest(cpu=cpu), self.assertRaises(s.Abort):
                record(cpu=cpu)

    def test_non_preserving_or_unanchored_samples_are_rejected(self):
        for changes in ({'preserve_work': False}, {'samples': 0}, {'latest': None}):
            with self.subTest(changes=changes), self.assertRaises(s.Abort):
                record(**changes)

    def test_paused_state_is_reported_for_fencing_not_admission(self):
        self.assertEqual(record(mode='paused')['mode'], 'paused')

    def test_only_the_existing_exclusive_parents_are_declared(self):
        self.assertEqual(set(s.PARENTS), {'backend', 'mcp-file-egress', 'frontend'})
        self.assertEqual(len(s.GROUPS), 2)
        self.assertEqual(s.PARENTS['backend'], s.PARENTS['mcp-file-egress'])
        self.assertNotEqual(s.PARENTS['backend'], s.PARENTS['frontend'])


class AdmissionPolicy(unittest.TestCase):
    def opened(self):
        policy = s.Policy(6)
        policy.tick(record(100., 1), 100.1)
        policy.tick(record(101., 2), 101.1)
        self.assertFalse(policy.frozen)
        return policy

    def test_initial_open_requires_two_consecutive_complete_samples(self):
        policy = s.Policy(6)
        policy.tick(record(), 100.1)
        self.assertTrue(policy.frozen)
        policy.tick(record(101., 2), 101.1)
        self.assertFalse(policy.frozen)

    def test_repeated_sample_does_not_advance_initial_admission(self):
        policy = s.Policy(6)
        value = record()
        policy.tick(value, 100.1)
        policy.tick(value, 100.2)
        self.assertTrue(policy.frozen)

    def test_pause_and_stop_hold_immediately(self):
        for mode in ('paused', 'stopped'):
            policy = self.opened()
            policy.tick(record(102., 3, mode=mode), 102.1)
            self.assertTrue(policy.frozen)

    def test_missing_or_forced_observation_holds(self):
        for value, forced in ((None, False), (record(102., 3), True)):
            policy = self.opened()
            policy.tick(value, 102.1, forced)
            self.assertTrue(policy.frozen)

    def test_sequence_or_duration_gap_cannot_open(self):
        policy = s.Policy(6)
        policy.tick(record(), 100.1)
        policy.tick(record(102., 3), 102.1)
        self.assertTrue(policy.frozen)

    def test_primary_recovery_reopens_at_lower_budget(self):
        policy = self.opened()
        policy.tick(record(102., 3, cpu=61., mode='stopped', crossings55=1, crossings60=1), 102.1)
        policy.tick(record(163., 64, crossings55=1, crossings60=1, stable_since=163.), 163.1)
        self.assertTrue(policy.frozen)
        policy.tick(record(164., 65, crossings55=1, crossings60=1, stable_since=163.), 164.1)
        self.assertFalse(policy.frozen)
        self.assertLess(policy.budget, 6)

    def test_observer_hold_requires_primary_continuous_low_window(self):
        policy = self.opened()
        policy.tick(None, 102.)
        policy.tick(record(103., 4, stable_since=100.), 103.1)
        policy.tick(record(104., 5, stable_since=100.), 104.1)
        self.assertTrue(policy.frozen)
        policy.tick(record(164., 65, stable_since=100.), 164.1)
        policy.tick(record(165., 66, stable_since=100.), 165.1)
        self.assertFalse(policy.frozen)
        self.assertLess(policy.budget, 6)

    def test_no_automatic_upward_ramp(self):
        policy = self.opened()
        for number in range(3, 100):
            policy.tick(record(99. + number, number), 99.1 + number)
        self.assertEqual(policy.budget, 6)

    def test_minimum_budget_stays_fenced_after_observer_hold(self):
        policy = s.Policy(.1, True)
        policy.last_running_counters = [0, 0, 0]
        policy.tick(record(), 100.1)
        policy.tick(record(101., 2), 101.1)
        self.assertTrue(policy.frozen)


class ArmCleanup(unittest.TestCase):
    def intercept(self, mocked):
        value = mocked.start()
        self.addCleanup(mocked.stop)
        return value

    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        groups = {k: self.root / k for k in s.GROUPS}
        for folder in groups.values():
            folder.mkdir()
            (folder / "cpu.max").write_text("max 100000")
            (folder / "cgroup.freeze").write_text("0")
        self.intercept(patch.multiple(s, GROUPS=groups, TARGETS=s.TARGETS, TARGET=s.TARGET,
                                      PARENTS=s.PARENTS, secure=Mock(), primary_guard=Mock(return_value=record())))
        self.digest = "sha256:" + "2" * 64
        names = list(s.TARGETS) + ["other" + str(i) for i in range(6)]
        rows = {n: dict(container="container-" + n, image="old",
                        resources={"CgroupParent": s.PARENTS.get(n, "other")}) for n in names}
        before = dict(runtime=rows, content=json.dumps({"services": rows}), ids=dict.fromkeys(names))
        plan = dict(changed=list(s.TARGETS), images=dict.fromkeys(names, "image"),
                    ids=dict.fromkeys(names, self.digest))
        s.store(self.root / "plan.json", plan)
        s.store(self.root / "live-before.json", before)
        self.supervisor = sup = s.Supervisor(self.root)
        sup.gate = self.root / "test.gate"
        sup.configs = {k: self.root / (k + ".d") / "90-clarin-attempt.conf" for k in groups}
        sup.fence = "[Unit]\nAssertPathExists=" + str(sup.gate) + "\n"
        expected = {rows[n]["container"] for n in s.TARGETS}
        sup.members = Mock(side_effect=[(False, expected), (True, expected)])
        self.units = {}
        self.stopped = []
        self.intercept(patch.object(s, "run", self.command))
        sup.unit = self.launch
        sup.start_units = Mock(side_effect=s.Abort("no supervision"))
        original = Path.read_text
        def local_read(path, *args, **kwargs):
            if path == Path("/proc/sys/kernel/random/boot_id"):
                return "synthetic-boot"
            return original(path, *args, **kwargs)
        self.intercept(patch.object(Path, "read_text", local_read))

    def launch(self, unit, cmd, *args):
        parent = next(x.split("=", 1)[1] for x in args if x.startswith("--slice="))
        marker = next(x.split("=", 1)[1] for x in args if x.startswith("--description="))
        self.units[unit] = dict(LoadState="loaded", Description=marker,
                                ControlGroup=str(s.GROUPS[parent] / unit))

    def command(self, *args, **kwargs):
        if args[:3] == ("docker", "image", "inspect"):
            return self.digest
        if args[:2] == ("systemctl", "show"):
            info = self.units.get(args[-1], dict(LoadState="not-found"))
            return "\n".join(k + "=" + v for k, v in info.items())
        if args[:2] == ("systemctl", "stop"):
            self.stopped.append(args[-1])
            del self.units[args[-1]]
            return ""
        self.assertEqual(args, ("systemctl", "daemon-reload"))
        return ""

    def failure(self):
        with self.assertRaises(s.Abort):
            self.supervisor.arm(self.root, 12, 300)

    def clean(self):
        sup = self.supervisor
        self.assertFalse(sup.gate.exists())
        self.assertFalse(any(p.exists() for p in sup.configs.values()))
        self.assertTrue(s.load(sup.d / "cleanup.json")["arm_failed"])

    def test_partial_anchor_creation_checks_owner_even_if_launch_times_out(self):
        def fail_second(unit, *args):
            self.launch(unit, *args)
            if len(self.units) == 2:
                raise s.Abort("launch timed out")
        self.supervisor.unit = fail_second
        self.failure()
        self.assertEqual(set(self.stopped), set(self.supervisor.anchors.values()))
        self.assertFalse(self.supervisor.base.exists())
        self.clean()

    def test_same_unit_name_and_group_with_foreign_marker_never_stopped(self):
        def foreign(unit, *args):
            self.launch(unit, *args)
            if len(self.units) == 2:
                self.units[unit]["Description"] = "someone else"
        self.supervisor.unit = foreign
        self.failure()
        self.assertEqual(len(self.stopped), 1)
        self.assertEqual([u["Description"] for u in self.units.values()], ["someone else"])
        self.clean()

    def test_original_record_without_supervisors_is_closed(self):
        self.failure()
        self.assertTrue(self.supervisor.base.exists())
        self.assertTrue(self.supervisor.done.exists())
        self.assertEqual(set(self.stopped), set(self.supervisor.anchors.values()))
        self.clean()
        self.supervisor.complete("inconclusive")

    def test_live_supervisor_or_altered_limits_preserve_protection(self):
        self.units[self.supervisor.watchunit] = dict(LoadState="loaded")
        self.failure()
        self.assertFalse(self.stopped)
        self.assertFalse(self.supervisor.done.exists())
        self.assertTrue(self.supervisor.gate.exists())
        self.assertTrue(all(p.exists() for p in self.supervisor.configs.values()))

    def test_unexpected_quota_prevents_unattended_cleanup(self):
        def change():
            (next(iter(s.GROUPS.values())) / "cpu.max").write_text("12000 100000")
            raise s.Abort("changed externally")
        self.supervisor.start_units = change
        self.failure()
        self.assertFalse(self.stopped)
        self.assertTrue(self.supervisor.gate.exists())

    def test_foreign_existing_dropin_untouched(self):
        folder = list(self.supervisor.configs.values())[1].parent
        folder.mkdir()
        other = folder / "90-clarin-existing.conf"
        other.write_text("untouched")
        self.failure()
        self.assertEqual(other.read_text(), "untouched")
        self.assertFalse(self.stopped)
        self.clean()

    def test_replaced_fence_is_not_removed(self):
        path = next(iter(self.supervisor.configs.values()))
        def replace(unit, *args):
            path.write_text("another owner")
            raise s.Abort("conflict")
        self.supervisor.unit = replace
        self.failure()
        self.assertEqual(path.read_text(), "another owner")
        self.assertFalse(self.stopped)


if __name__ == '__main__':
    unittest.main()
