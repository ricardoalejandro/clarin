#!/usr/bin/env python3
"""Isolated cleanup protection tests; execute only on the new Linux VPS."""
import contextlib
import copy
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch


HERE = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location('tested_build_cleanup', HERE / 'cleanup_build.py')
cleanup = importlib.util.module_from_spec(spec)
spec.loader.exec_module(cleanup)


def result(value='', status=0):
    return subprocess.CompletedProcess([], status, value, '')


class DockerFixture:
    def __init__(self, base):
        self.base = base
        self.calls = []
        self.current = [{'Name': '/clarin-validation-' + name,
                         'State': {'Running': True, 'Health': {'Status': 'healthy'}}}
                        for name in cleanup.SERVICES]
        self.builder = {'Name': '/' + cleanup.CONTAINER,
                        'Config': {'Labels': {cleanup.BUILDER_LABEL: 'true'}},
                        'HostConfig': {'CgroupParent': cleanup.SLICE},
                        'State': {'Running': True}}
        self.entry = True
        self.endpoint = 'unix://' + str(base / 'buildkit-socket/buildkitd.sock')
        self.volumes = {
            cleanup.CACHE_VOLUME: {'Name': cleanup.CACHE_VOLUME, 'Labels': {cleanup.BUILDER_LABEL: 'true'}},
            cleanup.LEGACY_VOLUME: {'Name': cleanup.LEGACY_VOLUME, 'Labels': None},
            'clarin_validation_postgres_data': {'Name': 'clarin_validation_postgres_data'},
            'clarin_portainer_data': {'Name': 'clarin_portainer_data'}}
        self.foreign_volume_references = set()
        self.image = {'Id': 'sha256:unit-buildkit-image'}
        self.image_referenced = False
        self.directory_references = []

    def __call__(self, *args, **kwargs):
        self.calls.append(args)
        if args[0] == 'inspect':
            if tuple(args[1:]) == tuple('clarin-validation-' + name for name in cleanup.SERVICES):
                return result(json.dumps(self.current))
            if args[1:] == (cleanup.CONTAINER,):
                return result(json.dumps([self.builder])) if self.builder else result(status=1)
            if args[1:] == ('synthetic-runtime',):
                return result(json.dumps(self.current + [{'Mounts': [
                    {'Type': 'bind', 'Source': str(path)} for path in self.directory_references]}]))
        if args[:2] == ('buildx', 'inspect'):
            if not self.entry:
                return result(status=1)
            return result('Name: clarin-validation\nDriver: remote\nEndpoint: ' + self.endpoint + '\n')
        if args[:2] == ('volume', 'inspect'):
            value = self.volumes.get(args[2])
            return result(json.dumps([value])) if value else result(status=1)
        if args[:2] == ('image', 'inspect'):
            return result(json.dumps([self.image])) if self.image else result(status=1)
        if args[:2] == ('ps', '-aq'):
            if len(args) == 2:
                return result('synthetic-runtime\n')
            selector = args[-1]
            if selector.startswith('volume='):
                name = selector.partition('=')[2]
                referenced = name in self.foreign_volume_references or (
                    name == cleanup.CACHE_VOLUME and self.builder is not None)
                return result('synthetic-reference\n' if referenced else '')
            if selector.startswith('ancestor='):
                return result('synthetic-reference\n' if self.image_referenced else '')
        if args[0] == 'stop' and args[-1] == cleanup.CONTAINER:
            self.builder['State']['Running'] = False
            return result()
        if args == ('rm', cleanup.CONTAINER):
            self.builder = None
            return result()
        if args == ('buildx', 'rm', cleanup.BUILDER):
            self.entry = False
            return result()
        if args[:2] == ('volume', 'rm'):
            self.volumes.pop(args[2])
            return result()
        if args[:2] == ('image', 'rm'):
            self.image = None
            return result()
        raise AssertionError('Unexpected Docker operation in isolated fixture')

    def mutations(self):
        return [args for args in self.calls if args[0] in ('stop', 'rm') or
                args[:2] in (('volume', 'rm'), ('image', 'rm'), ('buildx', 'rm'))]


class CleanupProtectionTests(unittest.TestCase):
    @contextlib.contextmanager
    def fixture(self):
        with tempfile.TemporaryDirectory(prefix='clarin-build-cleanup-test-') as temporary:
            root = Path(temporary)
            base = root / 'deployment'
            for name in ('ops', 'logs', 'config', 'source', *cleanup.DIRECTORIES):
                (base / name).mkdir(parents=True, exist_ok=True)
            (base / 'ops/platform-state.json').write_text('{"phase":"cleaned"}')
            for name in ('runtime-portainer-verification.json', 'browser-smoke.json'):
                (base / 'logs' / name).write_text('{"ok":true}')
            (base / 'config/validation.env').write_text('SYNTHETIC=preserve-master\n')
            (base / 'source/main.go').write_text('package main\n')
            for name in cleanup.DIRECTORIES:
                (base / name / 'synthetic-artifact').write_text('temporary artifact\n')
            (base / 'source-0123456789abcdef.tar').write_text('synthetic archive\n')
            (base / 'source-user-backup.tar').write_text('preserve unrecognized archive\n')
            docker = DockerFixture(base)
            with patch.object(cleanup, 'BASE', base), patch.object(cleanup, 'docker', side_effect=docker):
                yield root, base, docker

    def test_cleanup_removes_only_verified_build_resources_and_preserves_runtime_data(self):
        with self.fixture() as (_, base, docker):
            before = (base / 'config/validation.env').read_bytes()
            output = cleanup.cleanup()
            self.assertTrue(output['ok'])
            self.assertTrue(docker.builder is None and not docker.entry)
            self.assertNotIn(cleanup.CACHE_VOLUME, docker.volumes)
            self.assertIn(cleanup.LEGACY_VOLUME, docker.volumes)
            self.assertIn('clarin_validation_postgres_data', docker.volumes)
            self.assertIn('clarin_portainer_data', docker.volumes)
            self.assertTrue(all(not (base / name).exists() for name in cleanup.DIRECTORIES))
            self.assertFalse((base / 'source-0123456789abcdef.tar').exists())
            self.assertTrue((base / 'source-user-backup.tar').is_file())
            self.assertTrue((base / 'source/main.go').is_file())
            self.assertTrue((base / 'config/validation.env').read_bytes() == before)
            self.assertTrue((base / 'logs/runtime-portainer-verification.json').is_file())
            self.assertEqual((base / 'logs/build-cleanup.json').stat().st_mode & 0o777, 0o600)
            stop_index = next(i for i, call in enumerate(docker.calls) if call[0] == 'stop')
            remove_index = docker.calls.index(('rm', cleanup.CONTAINER))
            self.assertLess(stop_index, remove_index)
            self.assertFalse(any('prune' in call or '--force' in call for call in docker.calls))

    def test_dry_run_keeps_containers_volumes_and_files(self):
        with self.fixture() as (_, base, docker):
            output = cleanup.cleanup(dry_run=True)
            self.assertTrue(output['dry_run'])
            self.assertEqual(docker.mutations(), [])
            self.assertTrue(all((base / name).is_dir() for name in cleanup.DIRECTORIES))
            self.assertFalse((base / 'logs/build-cleanup.json').exists())

    def test_unsuccessful_or_missing_reports_block_all_docker_operations(self):
        for name, body in (('ops/platform-state.json', '{"phase":"switched"}'),
                           ('logs/runtime-portainer-verification.json', '{"ok":false}'),
                           ('logs/browser-smoke.json', '{"ok":1}')):
            with self.subTest(name=name), self.fixture() as (_, base, docker):
                (base / name).write_text(body)
                with self.assertRaises(ValueError):
                    cleanup.cleanup()
                self.assertEqual(docker.calls, [])
        with self.fixture() as (_, base, docker):
            (base / 'logs/browser-smoke.json').unlink()
            with self.assertRaises(FileNotFoundError):
                cleanup.cleanup()
            self.assertEqual(docker.calls, [])

    def test_live_unhealthy_application_blocks_removal(self):
        with self.fixture() as (_, _, docker):
            docker.current[0]['State']['Health']['Status'] = 'unhealthy'
            with self.assertRaises(ValueError):
                cleanup.cleanup()
            self.assertEqual(docker.mutations(), [])

    def test_foreign_container_or_cache_ownership_blocks_removal(self):
        for target in ('container-label', 'container-cgroup', 'volume-label', 'builder-endpoint'):
            with self.subTest(target=target), self.fixture() as (_, base, docker):
                if target == 'container-label':
                    docker.builder['Config']['Labels'] = None
                elif target == 'container-cgroup':
                    docker.builder['HostConfig']['CgroupParent'] = 'another.slice'
                elif target == 'volume-label':
                    docker.volumes[cleanup.CACHE_VOLUME]['Labels'] = {}
                else:
                    docker.endpoint = 'unix:///another-builder/buildkitd.sock'
                with self.assertRaises(ValueError):
                    cleanup.cleanup()
                self.assertEqual(docker.mutations(), [])
                self.assertTrue((base / 'build-contexts').is_dir())

    def test_foreign_volume_and_image_references_preserve_resources(self):
        with self.fixture() as (_, _, docker):
            docker.foreign_volume_references.add(cleanup.CACHE_VOLUME)
            docker.image_referenced = True
            output = cleanup.cleanup()
            self.assertIn(cleanup.CACHE_VOLUME, docker.volumes)
            self.assertIsNotNone(docker.image)
            self.assertFalse(any(call[:2] in (('volume', 'rm'), ('image', 'rm')) for call in docker.calls))
            self.assertTrue(any(v.get('reason') == 'referenced' for v in output['preserved']))

    def test_symlink_target_and_source_archive_are_rejected_without_modifying_targets(self):
        for selected in ('build-contexts', 'source-0123456789abcdef.tar'):
            with self.subTest(selected=selected), self.fixture() as (root, base, docker):
                target = root / 'outside'
                target.mkdir()
                sentinel = target / 'preserve.txt'
                sentinel.write_text('preserve outside data\n')
                path = base / selected
                if path.is_dir():
                    import shutil
                    shutil.rmtree(path)
                else:
                    path.unlink()
                path.symlink_to(target, target_is_directory=True)
                with self.assertRaises(ValueError):
                    cleanup.cleanup()
                self.assertEqual(docker.mutations(), [])
                self.assertTrue(sentinel.is_file())

    def test_links_inside_temporary_dependencies_are_unlinked_without_following_them(self):
        with self.fixture() as (root, base, _):
            outside = root / 'external-package-data'
            outside.mkdir()
            (outside / 'preserve.txt').write_text('preserve external package data\n')
            (base / 'qa-tools/package-link').symlink_to(outside, target_is_directory=True)
            cleanup.cleanup()
            self.assertTrue((outside / 'preserve.txt').is_file())
            self.assertFalse((base / 'qa-tools').exists())

    def test_directory_and_archive_bind_references_are_preserved(self):
        with self.fixture() as (_, base, docker):
            artifact = base / 'build-artifacts/frontend.tar'
            artifact.write_text('synthetic Docker image export\n')
            docker.directory_references = [base / 'qa-tools', base / 'source-0123456789abcdef.tar', artifact]
            output = cleanup.cleanup()
            self.assertTrue((base / 'qa-tools/synthetic-artifact').is_file())
            self.assertTrue((base / 'source-0123456789abcdef.tar').is_file())
            self.assertTrue(artifact.is_file())
            self.assertFalse((base / 'build-contexts').exists())
            self.assertTrue(any(value.get('reason') == 'mounted_by_container' for value in output['preserved']))

    def test_docker_export_archives_are_removed_only_in_the_checked_artifact_directory(self):
        with self.fixture() as (_, base, _):
            for name in ('backend.tar', 'frontend.tar'):
                (base / 'build-artifacts' / name).write_text('synthetic Docker image export\n')
            protected = base / 'source/frontend.tar'
            protected.write_text('preserve source artifact\n')
            output = cleanup.cleanup()
            self.assertFalse((base / 'build-artifacts').exists())
            self.assertIn(str(base / 'build-artifacts'), output['removed']['directories'])
            self.assertTrue(protected.is_file())

    def test_path_outside_base_is_rejected(self):
        with self.fixture() as (root, _, docker):
            with self.assertRaises(ValueError):
                cleanup.checked_path(root / 'unrelated', 'directory')
            self.assertEqual(docker.calls, [])


if __name__ == '__main__':
    unittest.main(verbosity=2)
