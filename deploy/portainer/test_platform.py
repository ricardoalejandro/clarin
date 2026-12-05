#!/usr/bin/env python3
"""Run on the VPS: isolated platform safety tests; never invokes Docker.

All private-looking content below is synthetic. Failure assertions deliberately
avoid rendering file contents, auth bodies, or API tokens.
"""
import contextlib
import importlib.util
import io
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import MagicMock, patch

import yaml

HERE = Path(__file__).resolve().parent


def load_module(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


ops = load_module('clarin_platform_operations_tested', HERE / 'platform_ops.py')
api_module = load_module('clarin_portainer_api_tested', HERE / 'portainer_api.py')


def result(stdout='', returncode=0):
    return subprocess.CompletedProcess([], returncode, stdout=stdout, stderr='')


def absent_docker(*args, **kwargs):
    if args[0] == 'inspect' and len(args) == 7 and args[1].startswith('clarin-validation-'):
        return result(json.dumps([{'State': {'Running': True, 'Health': {'Status': 'healthy'}}}
                                  for _ in range(6)]))
    if args[0] in ('inspect', 'service'):
        return result(returncode=1)
    return result()


class PrepareTests(unittest.TestCase):
    def test_certificate_bytes_survive_without_old_routes_or_dashboard(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            source, target = root / 'old-traefik', root / 'new-traefik'
            dynamic = source / 'dynamic'
            certificates = dynamic / 'certificates'
            certificates.mkdir(parents=True)
            certificate = b'synthetic-public-certificate\n'
            private_key = b'synthetic-test-only-private-key\n'
            acme = b'{"synthetic":"certificate-state"}\n'
            (certificates / 'site.crt').write_bytes(certificate)
            (certificates / 'site.key').write_bytes(private_key)
            (dynamic / 'acme.json').write_bytes(acme)
            tls = {'certificates': [{
                'certFile': '/etc/dokploy/traefik/dynamic/certificates/site.crt',
                'keyFile': '/etc/dokploy/traefik/dynamic/certificates/site.key'}]}
            (dynamic / 'old-router.yml').write_text(yaml.safe_dump({
                'http': {'routers': {'old-ghost': {'rule': 'Host(`old.invalid`)'}}},
                'tls': tls}))
            (source / 'traefik.yml').write_text(yaml.safe_dump({
                'entryPoints': {'web': {'address': ':80'}, 'websecure': {'address': ':443'}},
                'api': {'dashboard': True}, 'accessLog': {},
                'providers': {'file': {'directory': '/old'}},
                'certificatesResolvers': {'letsencrypt': {'acme': {'storage': '/old/acme.json'}}}}))
            base = root / 'deployment'
            state = base / 'ops/platform-state.json'
            state.parent.mkdir(parents=True)
            state.write_text('{"phase":"prepared"}')
            translations = {'/etc/dokploy/traefik': source, '/etc/clarin/traefik': target}
            stdout = io.StringIO()
            with patch.object(ops, 'BASE', base), patch.object(ops, 'STATE', state), \
                    patch.object(ops, 'Path', side_effect=lambda value: translations.get(str(value), Path(value))), \
                    patch.object(ops, 'docker') as docker, contextlib.redirect_stdout(stdout):
                ops.prepare()
            docker.assert_not_called()
            self.assertTrue((target / 'dynamic/certificates/site.crt').read_bytes() == certificate)
            self.assertTrue((target / 'dynamic/certificates/site.key').read_bytes() == private_key)
            self.assertTrue((target / 'dynamic/acme.json').read_bytes() == acme)
            self.assertTrue((certificates / 'site.key').read_bytes() == private_key)
            self.assertFalse((target / 'dynamic/old-router.yml').exists())
            config = yaml.safe_load((target / 'traefik.yml').read_text())
            self.assertEqual(config['providers']['docker']['network'], 'clarin-proxy')
            self.assertEqual(config['providers']['file']['directory'], '/etc/traefik/dynamic')
            self.assertEqual(config['certificatesResolvers']['letsencrypt']['acme']['storage'],
                             '/etc/traefik/dynamic/acme.json')
            self.assertNotIn('api', config)
            self.assertNotIn('accessLog', config)
            preserved = yaml.safe_load((target / 'dynamic/preserved-tls.yml').read_text())
            self.assertEqual(set(preserved), {'tls'})
            self.assertTrue(preserved['tls']['certificates'][0]['keyFile'].startswith('/etc/traefik/'))
            for path in target.rglob('*'):
                self.assertEqual(path.stat().st_mode & 0o777, 0o700 if path.is_dir() else 0o600)
            self.assertFalse(private_key.decode().strip() in stdout.getvalue())

    def test_conflicting_tls_definitions_fail_before_new_static_configuration(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            source, target = root / 'old', root / 'new'
            (source / 'dynamic').mkdir(parents=True)
            for number in (1, 2):
                (source / f'dynamic/{number}.yml').write_text(yaml.safe_dump({
                    'tls': {'certificates': [{'certFile': f'/synthetic/{number}.crt'}]}}))
            base = root / 'deployment'
            state = base / 'state.json'
            base.mkdir()
            state.write_text('{"phase":"prepared"}')
            translations = {'/etc/dokploy/traefik': source, '/etc/clarin/traefik': target}
            with patch.object(ops, 'BASE', base), patch.object(ops, 'STATE', state), \
                    patch.object(ops, 'Path', side_effect=lambda value: translations.get(str(value), Path(value))), \
                    self.assertRaises(ValueError):
                ops.prepare()
            self.assertFalse((target / 'traefik.yml').exists())


class CleanupTests(unittest.TestCase):
    @contextlib.contextmanager
    def fixture(self, runtime_ok=True, browser_ok=True, images=(), volumes=()):
        with tempfile.TemporaryDirectory() as temporary:
            base = Path(temporary)
            (base / 'ops').mkdir()
            (base / 'logs').mkdir()
            state = base / 'ops/platform-state.json'
            state.write_text(json.dumps({'phase': 'switched', 'old_images': list(images)}))
            (base / 'logs/runtime-portainer-verification.json').write_text(json.dumps({'ok': runtime_ok}))
            (base / 'logs/browser-smoke.json').write_text(json.dumps({'ok': browser_ok}))
            stdout = io.StringIO()
            with patch.object(ops, 'BASE', base), patch.object(ops, 'STATE', state), \
                    patch.object(ops, 'OLD_VOLUMES', volumes), \
                    patch.object(ops, 'command', return_value=result()) as command, \
                    contextlib.redirect_stdout(stdout):
                yield base, state, command

    def test_cleanup_rejects_unswitched_platform_before_commands(self):
        with self.fixture() as (_, state, command), patch.object(ops, 'docker') as docker:
            value = json.loads(state.read_text())
            value['phase'] = 'prepared'
            state.write_text(json.dumps(value))
            with self.assertRaises(ValueError):
                ops.cleanup()
            command.assert_not_called()
            docker.assert_not_called()

    def test_live_unhealthy_clarin_blocks_removal_despite_successful_saved_reports(self):
        def fake(*args, **kwargs):
            if args[0] == 'inspect' and len(args) == 7:
                states = [{'State': {'Running': True, 'Health': {'Status': 'healthy'}}}
                          for _ in range(6)]
                states[0]['State']['Health']['Status'] = 'unhealthy'
                return result(json.dumps(states))
            return absent_docker(*args, **kwargs)
        with self.fixture(), patch.object(ops, 'docker', side_effect=fake) as docker, \
                self.assertRaises(ValueError):
            try:
                ops.cleanup()
            finally:
                self.assertFalse(any('rm' in call.args for call in docker.call_args_list))

    def test_cleanup_rejects_unverified_runtime_or_browser_before_docker_calls(self):
        for runtime_ok, browser_ok in ((False, True), (True, False), (False, False)):
            with self.subTest(runtime=runtime_ok, browser=browser_ok), \
                    self.fixture(runtime_ok, browser_ok) as (_, _, command), \
                    patch.object(ops, 'docker') as docker, self.assertRaises(ValueError):
                try:
                    ops.cleanup()
                finally:
                    docker.assert_not_called()
                    command.assert_not_called()

    def test_cleanup_rejects_running_old_service_before_removing_any_resources(self):
        def fake(*args, **kwargs):
            if args[:2] == ('service', 'inspect'):
                return result(json.dumps([{'Spec': {'Mode': {'Replicated': {'Replicas': 1}}}}]))
            return absent_docker(*args, **kwargs)
        with self.fixture(), patch.object(ops, 'docker', side_effect=fake) as docker, \
                self.assertRaises(ValueError):
            try:
                ops.cleanup()
            finally:
                self.assertFalse(any('rm' in call.args for call in docker.call_args_list))

    def test_cleanup_rejects_running_old_container(self):
        def fake(*args, **kwargs):
            if args[0] == 'inspect' and len(args) == 7:
                return absent_docker(*args, **kwargs)
            if args[0] == 'inspect':
                return result(json.dumps([{'State': {'Running': True}}]))
            return absent_docker(*args, **kwargs)
        with self.fixture(), patch.object(ops, 'docker', side_effect=fake) as docker, \
                self.assertRaises(ValueError):
            try:
                ops.cleanup()
            finally:
                self.assertFalse(any('rm' in call.args for call in docker.call_args_list))

    def test_shared_volume_reference_blocks_volume_removal(self):
        def fake(*args, **kwargs):
            if args[:2] == ('ps', '-aq') and args[-1] == 'volume=old-shared-volume':
                return result('another-container\n')
            return absent_docker(*args, **kwargs)
        with self.fixture(volumes=('old-shared-volume',)), \
                patch.object(ops, 'docker', side_effect=fake) as docker, self.assertRaises(ValueError):
            try:
                ops.cleanup()
            finally:
                self.assertFalse(any(call.args[:2] == ('volume', 'rm') for call in docker.call_args_list))

    def test_only_unreferenced_recorded_image_is_removed(self):
        def fake(*args, **kwargs):
            if args[:2] == ('image', 'inspect'):
                return result(json.dumps([{'Id': args[2]}]))
            if args[:2] == ('ps', '-aq') and args[-1] == 'ancestor=shared-image':
                return result('active-or-stopped-container\n')
            return absent_docker(*args, **kwargs)
        with self.fixture(images=('shared-image', 'unused-old-image')), \
                patch.object(ops, 'docker', side_effect=fake) as docker:
            ops.cleanup()
        removed = [call.args[2] for call in docker.call_args_list if call.args[:2] == ('image', 'rm')]
        self.assertEqual(removed, ['unused-old-image'])
        self.assertFalse(any(call.args[0] == 'system' for call in docker.call_args_list))

    def test_exclusive_old_volume_is_removed_only_after_reference_check(self):
        def fake(*args, **kwargs):
            if args[:2] == ('volume', 'inspect'):
                return result('{}')
            return absent_docker(*args, **kwargs)
        with self.fixture(volumes=('approved-old-volume',)), \
                patch.object(ops, 'docker', side_effect=fake) as docker:
            ops.cleanup()
        calls = [call.args for call in docker.call_args_list]
        checked = calls.index(('ps', '-aq', '--filter', 'volume=approved-old-volume'))
        removed = calls.index(('volume', 'rm', 'approved-old-volume'))
        self.assertLess(checked, removed)


class PortainerAPITests(unittest.TestCase):
    def test_stack_rejects_mixed_builds_with_identical_git_revision(self):
        content = (HERE / 'compose.json').read_text()
        release = '2026.11.30-005530-4d280332e691'
        older = '2026.11.29-231953-4d280332e691'
        with patch.object(api_module, 'image_version', side_effect=[release, older]), self.assertRaises(api_module.ReleaseMismatch):
            api_module.verify_image_versions(content, release)
        with patch.object(api_module, 'image_version', return_value=release) as version:
            api_module.verify_image_versions(content, release)
        self.assertEqual([call.args for call in version.call_args_list],
                         [('backend', 'clarin-validation/backend:4d280332'),
                          ('frontend', 'clarin-validation/frontend:4d280332')])

    def test_legacy_image_release_requires_exact_running_image(self):
        metadata = json.dumps({'id': 'selected', 'labels': None})
        for actual_id in ('unrelated', 'selected'):
            state = json.dumps({'running': True, 'started': '2026-11-30T00:00:00Z', 'path': '/app/clarin'})
            replies = [metadata, 'running-reference', actual_id, state, '{"version":"legacy-release"}']
            with patch.object(api_module, 'docker_output', side_effect=replies) as docker:
                if actual_id == 'unrelated':
                    with self.assertRaises(api_module.ReleaseMismatch):
                        api_module.image_version('backend', 'selected:tag')
                    self.assertEqual(docker.call_count, 3)
                else:
                    self.assertEqual(api_module.image_version('backend', 'selected:tag'), 'legacy-release')

    def test_stopped_backend_requires_an_unambiguous_banner_from_its_own_start(self):
        state = json.dumps({'running': False, 'started': '2026-11-30T00:00:00Z', 'path': '/app/clarin'})
        replies = [json.dumps({'id': 'same', 'labels': None}), 'same', 'same', state]
        banner = '2026/11/30 00:00:00 🚀 Clarin CRM vtest-release (built 2026-11-29T12:00:00Z)\n'.encode()
        for output, valid in [(banner, True), (b'unrelated message', False),
                              (banner+banner.replace(b'test-release', b'other-release'), False)]:
            with patch.object(api_module, 'docker_output', side_effect=replies), \
                    patch.object(api_module.subprocess, 'run', return_value=result(output)):
                if valid:
                    self.assertEqual(api_module.image_version('backend', 'same:tag'), 'test-release')
                else:
                    with self.assertRaises(api_module.ReleaseMismatch):
                        api_module.image_version('backend', 'same:tag')

    def bare_client(self):
        client = api_module.API.__new__(api_module.API)
        client.url = 'http://127.0.0.1:9000'
        client.token = None
        return client

    def test_login_rejects_readable_password_before_making_request(self):
        with tempfile.TemporaryDirectory() as temporary:
            password = Path(temporary) / 'password'
            password.write_text('synthetic-password-not-for-use')
            password.chmod(0o644)
            client = self.bare_client()
            client.request = MagicMock()
            with patch.object(api_module, 'PASSWORD', password), self.assertRaises(ValueError):
                client.login()
            client.request.assert_not_called()

    def test_login_rejects_password_symlink_before_making_request(self):
        with tempfile.TemporaryDirectory() as temporary:
            target = Path(temporary) / 'target'
            target.write_text('synthetic-password-not-for-use')
            target.chmod(0o600)
            password = Path(temporary) / 'password'
            password.symlink_to(target)
            client = self.bare_client()
            client.request = MagicMock()
            with patch.object(api_module, 'PASSWORD', password), self.assertRaises(ValueError):
                client.login()
            client.request.assert_not_called()

    @unittest.skipUnless(os.geteuid() == 0, 'Private login must run as root on the VPS')
    def test_login_uses_private_file_without_printing_password_or_token(self):
        with tempfile.TemporaryDirectory() as temporary:
            password = Path(temporary) / 'password'
            password.write_text('synthetic-password-not-for-use')
            password.chmod(0o600)
            client = self.bare_client()
            client.request = MagicMock(return_value={'jwt': 'synthetic-test-token'})
            stdout = io.StringIO()
            with patch.object(api_module, 'PASSWORD', password), contextlib.redirect_stdout(stdout):
                client.login()
            self.assertTrue(client.token == 'synthetic-test-token')
            self.assertEqual(client.request.call_args.args[:2], ('/api/auth', 'POST'))
            self.assertEqual(stdout.getvalue(), '')

    def test_http_error_body_is_saved_privately_and_never_rendered(self):
        client = self.bare_client()
        private_body = b'synthetic-private-api-body'
        error = api_module.urllib.error.HTTPError(client.url + '/api/test', 500,
                    'synthetic', {}, io.BytesIO(private_body))
        client.opener = MagicMock()
        client.opener.open.side_effect = error
        with tempfile.TemporaryDirectory() as temporary:
            base = Path(temporary)
            (base / 'logs').mkdir(mode=0o700)
            previous = base / 'logs/portainer-api-error-private.json'
            previous.write_bytes(b'previous-synthetic-error')
            previous.chmod(0o644)
            stdout, stderr = io.StringIO(), io.StringIO()
            with patch.object(api_module, 'BASE', base), contextlib.redirect_stdout(stdout), \
                    contextlib.redirect_stderr(stderr), self.assertRaises(RuntimeError) as raised:
                client.request('/api/test')
            self.assertFalse(private_body.decode() in str(raised.exception))
            self.assertEqual(stdout.getvalue(), '')
            self.assertEqual(stderr.getvalue(), '')
            saved = base / 'logs/portainer-api-error-private.json'
            self.assertTrue(saved.read_bytes() == private_body)
            self.assertEqual(saved.stat().st_mode & 0o777, 0o600)


if __name__ == '__main__':
    unittest.main(verbosity=2)
