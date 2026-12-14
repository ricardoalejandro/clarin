#!/usr/bin/env python3
"""Save, apply, and restore the authorized temporary shared daemon CPU quotas.

Percentages are for ONE CPU. Parent actions bound and verify the combined
kernel quota of the approved services and infrastructure. Legacy per-service
actions preserve their systemd properties; delegated services can ignore those
properties, so they do not replace apply-parent and verify-parent.
No application configuration is touched.
"""
import argparse
import json
import os
from pathlib import Path
import platform
import subprocess

STATE = Path('/root/deploy/clarin/ops/daemon-limits.json')
UNITS = ('docker.service', 'containerd.service')
PARENT = 'clarin-provision.slice'
PARENT_GROUP = '/clarin.slice/clarin-provision.slice'
PARENT_STATE = Path('/root/deploy/clarin/ops/daemon-parent-limits.json')
CGROUP_ROOT = Path('/sys/fs/cgroup')
INFRA_CONTAINERS = ('clarin-traefik', 'clarin-portainer')


def ctl(*args):
    return subprocess.run(['systemctl', *args], check=True,
                          stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                          text=True).stdout.strip()


def current(unit):
    return ctl('show', unit, '-p', 'CPUQuotaPerSecUSec', '--value')


def quota_value(effective):
    if effective == 'infinity':
        return ''
    # systemd renders this D-Bus duration as e.g. 200ms or 1s 500ms.
    import re
    units = {'us': 1, 'ms': 1000, 's': 1000000, 'min': 60000000}
    parts = re.findall(r'([0-9.]+)(min|ms|us|s)', effective)
    if not parts or ''.join(n + u for n, u in parts) != effective.replace(' ', ''):
        raise ValueError('Cannot preserve the existing daemon quota')
    micros = sum(float(n) * units[u] for n, u in parts)
    return f'{micros / 10000:g}%'


def kernel_state(group):
    path = CGROUP_ROOT / group.lstrip('/')
    fields = (path / 'cpu.max').read_text().split()
    if len(fields) != 2 or not fields[1].isdigit() or int(fields[1]) <= 0:
        raise ValueError('Invalid kernel CPU quota')
    if fields[0] != 'max' and (not fields[0].isdigit() or int(fields[0]) <= 0):
        raise ValueError('Invalid kernel CPU quota')
    burst = path / 'cpu.max.burst'
    return {'quota': fields[0], 'period': int(fields[1]),
            'burst': int(burst.read_text()) if burst.exists() else 0}


def approved_infra_scopes():
    scopes = set()
    for name in INFRA_CONTAINERS:
        result = subprocess.run(['docker', 'inspect', '--format',
                '{{.Id}}|{{.Name}}|{{index .Config.Labels "com.docker.compose.project"}}', name],
                capture_output=True, text=True, timeout=20)
        if result.returncode:
            continue
        pieces = result.stdout.strip().split('|')
        if (len(pieces) != 3 or pieces[1] != '/' + name or pieces[2] != 'clarin-infra' or
                len(pieces[0]) != 64 or any(c not in '0123456789abcdef' for c in pieces[0])):
            raise ValueError('Infrastructure container ownership is unexpected')
        scopes.add('docker-' + pieces[0] + '.scope')
    return scopes


def validate_parent():
    group = ctl('show', PARENT, '-p', 'ControlGroup', '--value')
    if group != PARENT_GROUP or ctl('show', PARENT, '-p', 'Delegate', '--value') not in ('no', 'false'):
        raise ValueError('The daemon parent must be the expected nondelegated slice')
    path = CGROUP_ROOT / group.lstrip('/')
    for unit in UNITS:
        if ctl('show', unit, '-p', 'ControlGroup', '--value') != group + '/' + unit:
            raise ValueError('A daemon moved outside the approved parent')
    allowed = set(UNITS) | approved_infra_scopes()
    if any(child.is_dir() and child.name not in allowed for child in path.iterdir()):
        raise ValueError('The parent contains an unauthorized workload')
    if (path / 'cgroup.procs').read_text().strip():
        raise ValueError('The parent contains direct processes outside approved units')
    return group


def verify_parent_limit(percent):
    actual = kernel_state(PARENT_GROUP)
    if (actual['quota'] == 'max' or actual['burst'] != 0 or
            int(actual['quota']) / actual['period'] > percent / 100 + 0.000001):
        raise RuntimeError('The kernel did not enforce the requested parent quota')
    return actual


def verify_active_parent(state_file):
    if not state_file.exists():
        raise RuntimeError('An active parent quota snapshot is required')
    saved = json.loads(state_file.read_text())
    if (saved.get('kind') != 'parent_cpu_quota' or saved.get('unit') != PARENT or
            saved.get('control_group') != PARENT_GROUP):
        raise ValueError('Unexpected active parent quota snapshot')
    percent = saved.get('applied_one_core_percent')
    if percent is None:
        # Compatibility with the first parent snapshot; still verify the
        # actual kernel limit rather than trusting this property alone.
        value = quota_value(current(PARENT))
        if not value:
            raise RuntimeError('There is no effective parent quota to verify')
        percent = float(value.removesuffix('%'))
    if type(percent) not in (int, float) or not 1 <= percent <= 20:
        raise ValueError('Unexpected active parent budget')
    validate_parent()
    return verify_parent_limit(percent)


def parent_operation(action, budget, state_file):
    if platform.node() != 'srv2210725':
        raise ValueError('Parent limits are authorized only on the intended VPS')
    if state_file == STATE:
        raise ValueError('The parent snapshot must not replace the daemon snapshots')
    if action == 'apply-parent':
        if state_file.exists():
            raise RuntimeError('Saved parent limits exist; restore them before applying again')
        group = validate_parent()
        saved = {'kind': 'parent_cpu_quota', 'unit': PARENT, 'control_group': group,
                 'effective': current(PARENT), 'kernel': kernel_state(group),
                 'applied_one_core_percent': budget}
        if os.environ.get("CLARIN_RELEASE_JOB"):
            saved["manual_owner"] = os.environ["CLARIN_RELEASE_JOB"]
        quota_value(saved['effective'])
        state_file.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        descriptor = os.open(state_file, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(descriptor, 'w') as stream:
            json.dump(saved, stream)
            stream.flush()
            os.fsync(stream.fileno())
        try:
            # --budget is COMBINED percent of one CPU for this whole parent.
            ctl('set-property', '--runtime', PARENT, f'CPUQuota={budget}%')
            actual = verify_parent_limit(budget)
        except Exception:
            # Keep the original snapshot if restoration needs attention.
            ctl('set-property', '--runtime', PARENT, 'CPUQuota=' + quota_value(saved['effective']))
            if current(PARENT) == saved['effective'] and kernel_state(group) == saved['kernel']:
                state_file.unlink()
            raise
        print(json.dumps({'parent': PARENT, 'parent_one_core_percent': budget,
                          'kernel_verified': True, 'kernel': actual}))
        return
    if action == 'restore-parent':
        if not state_file.exists():
            print(json.dumps({'parent': PARENT, 'temporary_parent_limit': False}))
            return
        saved = json.loads(state_file.read_text())
        if saved.get("manual_owner") != os.environ.get("CLARIN_RELEASE_JOB"):
            raise ValueError('Temporary quota belongs to a different operation')
        if (saved.get('kind') != 'parent_cpu_quota' or saved.get('unit') != PARENT or
                saved.get('control_group') != PARENT_GROUP):
            raise ValueError('Unexpected saved parent limits')
        if ctl('show', PARENT, '-p', 'ControlGroup', '--value') != PARENT_GROUP:
            raise ValueError('The parent control group changed')
        ctl('set-property', '--runtime', PARENT, 'CPUQuota=' + quota_value(saved['effective']))
        if current(PARENT) != saved['effective'] or kernel_state(PARENT_GROUP) != saved['kernel']:
            raise RuntimeError('Parent quota restoration verification failed')
        state_file.unlink()
        print(json.dumps({'parent': PARENT, 'parent_limit_restored': True,
                          'kernel_verified': True}))
        return
    if ctl('show', PARENT, '-p', 'ControlGroup', '--value') != PARENT_GROUP:
        raise ValueError('The parent control group changed')
    if action == 'verify-parent' and not state_file.exists():
        raise RuntimeError('An active parent quota snapshot is required')
    verified = state_file.exists()
    actual = verify_active_parent(state_file) if verified else kernel_state(PARENT_GROUP)
    print(json.dumps({'parent': PARENT, 'effective_property': current(PARENT),
                      'kernel_verified': verified, 'kernel': actual}))


def selftest():
    import contextlib
    import io
    import tempfile
    import unittest
    from unittest.mock import patch

    class QuotaTests(unittest.TestCase):
        def test_duration_to_quota_and_unlimited_reset(self):
            self.assertEqual(quota_value('infinity'), '')
            self.assertEqual(quota_value('250ms'), '25%')
            self.assertEqual(quota_value('1s 500ms'), '150%')
            with self.assertRaises(ValueError):
                quota_value('unrecognized')

        def test_restore_uses_empty_assignment_and_removes_verified_snapshot(self):
            with tempfile.TemporaryDirectory() as temporary:
                snapshot = Path(temporary) / 'quota.json'
                snapshot.write_text(json.dumps({unit: 'infinity' for unit in UNITS}))
                with patch(__name__ + '.STATE', snapshot), patch(__name__ + '.ctl') as command, \
                        patch(__name__ + '.current', return_value='infinity'), \
                        patch(__name__ + '.os.geteuid', return_value=0), \
                        contextlib.redirect_stdout(io.StringIO()):
                    main(['restore'])
                self.assertFalse(snapshot.exists())
                self.assertEqual([call.args for call in command.call_args_list], [
                    ('set-property', '--runtime', unit, 'CPUQuota=') for unit in UNITS])

        def test_parent_verification_rejects_property_without_kernel_cap(self):
            with patch(__name__ + '.kernel_state', return_value={'quota': 'max', 'period': 100000, 'burst': 0}):
                with self.assertRaises(RuntimeError):
                    verify_parent_limit(10)
            with patch(__name__ + '.kernel_state', return_value={'quota': '10000', 'period': 100000, 'burst': 0}):
                self.assertTrue(verify_parent_limit(10)['quota'] == '10000')
            with patch(__name__ + '.kernel_state', return_value={'quota': '20000', 'period': 100000, 'burst': 0}):
                with self.assertRaises(RuntimeError):
                    verify_parent_limit(10)

        def test_parent_restore_uses_separate_snapshot_and_kernel_verification(self):
            original = {'quota': 'max', 'period': 100000, 'burst': 0}
            with tempfile.TemporaryDirectory() as temporary:
                snapshot = Path(temporary) / 'parent.json'
                snapshot.write_text(json.dumps({'kind': 'parent_cpu_quota', 'unit': PARENT,
                    'control_group': PARENT_GROUP, 'effective': 'infinity', 'kernel': original}))
                with patch(__name__ + '.platform.node', return_value='srv2210725'), \
                        patch(__name__ + '.current', return_value='infinity'), \
                        patch(__name__ + '.kernel_state', return_value=original), \
                        patch(__name__ + '.ctl', return_value=PARENT_GROUP) as command, \
                        contextlib.redirect_stdout(io.StringIO()):
                    parent_operation('restore-parent', 10, snapshot)
                self.assertFalse(snapshot.exists())
                self.assertIn(('set-property', '--runtime', PARENT, 'CPUQuota='),
                              [call.args for call in command.call_args_list])

        def test_parent_rejects_unapproved_child_before_limiting(self):
            with tempfile.TemporaryDirectory() as temporary:
                root = Path(temporary)
                parent = root / PARENT_GROUP.lstrip('/')
                parent.mkdir(parents=True)
                (parent / 'unexpected.service').mkdir()
                (parent / 'cgroup.procs').write_text('')
                def properties(*args):
                    if 'Delegate' in args:
                        return 'no'
                    return PARENT_GROUP + '/' + args[1] if args[1] in UNITS else PARENT_GROUP
                with patch(__name__ + '.CGROUP_ROOT', root), \
                        patch(__name__ + '.ctl', side_effect=properties), \
                        patch(__name__ + '.approved_infra_scopes', return_value=set()), \
                        self.assertRaises(ValueError):
                    validate_parent()

        def test_parent_gate_requires_snapshot(self):
            with tempfile.TemporaryDirectory() as temporary:
                with self.assertRaises(RuntimeError):
                    verify_active_parent(Path(temporary) / 'missing.json')

    result = unittest.TextTestRunner(verbosity=2).run(
        unittest.defaultTestLoader.loadTestsFromTestCase(QuotaTests))
    return 0 if result.wasSuccessful() else 1


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action', choices=('apply', 'restore', 'status', 'selftest',
                                         'apply-parent', 'restore-parent', 'status-parent',
                                         'verify-parent'))
    parser.add_argument('--budget', type=int, default=5,
                        help='Quota per daemon, percent of one CPU (default: 5)')
    parser.add_argument('--state-file', type=Path)
    args = parser.parse_args(argv)
    state_file = args.state_file or (PARENT_STATE if args.action.endswith('-parent') else STATE)
    if args.action == 'selftest':
        raise SystemExit(selftest())
    if not 1 <= args.budget <= 20:
        parser.error('Daemon budget must be between 1 and 20 percent of one CPU')
    if os.geteuid() != 0:
        parser.error('Run as root on the new VPS')
    os.umask(0o077)
    if args.action.endswith('-parent'):
        parent_operation(args.action, args.budget, state_file)
        return
    if args.action == 'apply':
        state_file.parent.mkdir(parents=True, exist_ok=True)
        if state_file.exists():
            raise RuntimeError('Saved limits already exist; restore before applying again')
        saved = {unit: current(unit) for unit in UNITS}
        # Validate restoration before making any change.
        for value in saved.values():
            quota_value(value)
        descriptor = os.open(state_file, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(descriptor, 'w') as stream:
            json.dump(saved, stream)
            stream.flush()
            os.fsync(stream.fileno())
        try:
            for unit in UNITS:
                ctl('set-property', '--runtime', unit, f'CPUQuota={args.budget}%')
        except Exception:
            for unit, effective in saved.items():
                ctl('set-property', '--runtime', unit, 'CPUQuota=' + quota_value(effective))
            state_file.unlink()
            raise
    elif args.action == 'restore':
        if not state_file.exists():
            print('No temporary daemon quotas remain.')
            return
        saved = json.loads(state_file.read_text())
        if set(saved) != set(UNITS):
            raise ValueError('Unexpected saved daemon units')
        for unit, effective in saved.items():
            ctl('set-property', '--runtime', unit, 'CPUQuota=' + quota_value(effective))
            if current(unit) != effective:
                raise RuntimeError('Daemon quota restoration verification failed')
        state_file.unlink()
    print(json.dumps({unit: current(unit) for unit in UNITS}))


if __name__ == '__main__':
    try:
        main()
    except Exception as error:
        print('Daemon quota operation failed: ' + type(error).__name__)
        raise SystemExit(1)
