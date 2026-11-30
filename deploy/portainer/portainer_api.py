#!/usr/bin/env python3
"""Manage this Portainer instance from the VPS without printing credentials."""
import argparse
import json
import os
from pathlib import Path
import subprocess
import time
import urllib.error
import urllib.parse
import urllib.request

from generate_config import resolve_template

SOURCE = Path('/root/deploy/clarin/source')
BASE = Path('/root/deploy/clarin')
PASSWORD = Path('/etc/clarin/portainer/admin-password')
STATE = BASE / 'ops/portainer-state.json'


class API:
    def __init__(self):
        result = subprocess.run(['docker', 'inspect', 'clarin-portainer'],
                                capture_output=True, text=True, check=True)
        container = json.loads(result.stdout)[0]
        address = container['NetworkSettings']['Networks']['clarin-proxy']['IPAddress']
        self.url = 'http://' + address + ':9000'
        self.opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
        self.token = None

    def request(self, path, method='GET', value=None):
        headers = {'Content-Type': 'application/json'}
        if self.token:
            headers['Authorization'] = 'Bearer ' + self.token
        data = json.dumps(value).encode() if value is not None else None
        request = urllib.request.Request(self.url + path, data, headers, method=method)
        try:
            with self.opener.open(request, timeout=300) as response:
                raw = response.read()
                return json.loads(raw) if raw else None
        except urllib.error.HTTPError as error:
            # Keep potentially sensitive Compose errors out of stdout/stderr.
            raw = error.read()
            private = BASE / 'logs/portainer-api-error-private.json'
            descriptor = os.open(private, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
            os.fchmod(descriptor, 0o600)
            with os.fdopen(descriptor, 'wb') as stream:
                stream.write(raw)
            raise RuntimeError('Portainer API HTTP ' + str(error.code)) from None

    def login(self):
        details = PASSWORD.stat()
        if PASSWORD.is_symlink() or details.st_mode & 0o077 or details.st_uid != 0:
            raise ValueError('Portainer password must be private and owned by root')
        result = self.request('/api/auth', 'POST',
                              {'Username': 'admin', 'Password': PASSWORD.read_text()})
        self.token = result['jwt']

    def environment(self):
        values = self.request('/api/endpoints')
        local = [v for v in values if v.get('URL') == 'unix:///var/run/docker.sock']
        if len(local) != 1:
            raise ValueError('Expected exactly one local Docker environment')
        return local[0]['Id']


def save_state(value):
    descriptor = os.open(STATE, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(descriptor, 'w') as stream:
        json.dump(value, stream)


class ReleaseMismatch(ValueError):
    """Message contains only the service name and public recovery instructions."""


def docker_output(*args):
    return subprocess.check_output(['docker', *args], text=True, stderr=subprocess.PIPE, timeout=20).strip()


def image_version(service, image):
    metadata = json.loads(docker_output('image', 'inspect', '--format',
        '{"id":{{json .Id}},"labels":{{json (index .Config "Labels")}}}', image))
    label = (metadata['labels'] or {}).get('io.clarin.build-version')
    if label:
        return label
    # Images from the initial deployment have no release label. Read a
    # running instance only if Docker identifies it as the selected image.
    container = 'clarin-validation-' + service
    running_image = docker_output('inspect', '--format', '{{.Image}}', container)
    if docker_output('image', 'inspect', '--format', '{{.Id}}', running_image) != metadata['id']:
        raise ReleaseMismatch(service + ' has no verified build version; rebuild the selected image')
    if service == 'backend':
        version = docker_output('exec', container, 'wget', '-qO-', 'http://127.0.0.1:8080/api/version')
        return json.loads(version)['version']
    manifest = docker_output('exec', container, 'cat', '/app/public/offline-v5/manifest.json')
    return json.loads(manifest)['build_id']


def verify_image_versions(content, expected):
    services = json.loads(content)['services']
    if not expected or expected == 'dev':
        raise ReleaseMismatch('Missing application release in the source manifest')
    for service in ('backend', 'frontend'):
        # The stack is deployed below with Env=[], so Compose uses its defaults.
        image = resolve_template(services[service]['image'], {})
        if image_version(service, image) != expected:
            raise ReleaseMismatch(service + ' image differs from the source release; rebuild before deploying')


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action', choices=('status', 'deploy', 'restart', 'file-check'))
    args = parser.parse_args()
    api = API()
    api.login()
    endpoint = api.environment()
    version = api.request('/api/status').get('Version')
    stacks = api.request('/api/stacks')
    matching = [s for s in stacks if s['Name'] == 'clarin' and s['EndpointId'] == endpoint]
    if len(matching) > 1:
        raise ValueError('Duplicate Clarín stacks')
    if args.action == 'deploy':
        content = (SOURCE / 'deploy/portainer/compose.json').read_text()
        verify_image_versions(content, json.loads((SOURCE / 'deployment-manifest.json').read_text())['build_version'])
        if matching:
            stack = api.request('/api/stacks/' + str(matching[0]['Id']) +
                 '?endpointId=' + str(endpoint), 'PUT',
                 {'StackFileContent': content, 'Env': [], 'PullImage': False, 'Prune': False})
        else:
            stack = api.request('/api/stacks/create/standalone/string?endpointId=' +
                                str(endpoint), 'POST',
                                {'Name': 'clarin', 'StackFileContent': content, 'Env': []})
        # Deployments are asynchronous in current Portainer. The caller still
        # verifies actual container health and UI after this accepted response.
        if not isinstance(stack, dict) or 'Id' not in stack:
            deadline = time.monotonic() + 90
            while time.monotonic() < deadline:
                matching = [s for s in api.request('/api/stacks')
                            if s['Name'] == 'clarin' and s['EndpointId'] == endpoint]
                if len(matching) == 1:
                    break
                time.sleep(1)
            if len(matching) != 1:
                raise ValueError('Deployment accepted without a readable stack')
            stack = matching[0]
        save_state({'endpoint_id': endpoint, 'stack_id': stack['Id'], 'version': version})
        print(json.dumps({'accepted': True, 'stack_id': stack['Id'], 'endpoint_id': endpoint}))
        return
    if args.action in ('restart', 'file-check'):
        if not matching:
            raise ValueError('Clarín stack is missing')
        stack = matching[0]
        suffix = '?endpointId=' + str(endpoint)
        if args.action == 'restart':
            api.request('/api/stacks/' + str(stack['Id']) + '/stop' + suffix, 'POST')
            deadline = time.monotonic() + 120
            while time.monotonic() < deadline:
                current = api.request('/api/stacks/' + str(stack['Id']))
                if current.get('Status') == 2:
                    break
                time.sleep(1)
            else:
                raise RuntimeError('Stack stop did not finish')
            api.request('/api/stacks/' + str(stack['Id']) + '/start' + suffix, 'POST')
            print(json.dumps({'restart_requested': True, 'stack_id': stack['Id']}))
        else:
            saved = api.request('/api/stacks/' + str(stack['Id']) + '/file')
            actual = json.loads(saved['StackFileContent'])
            expected = json.loads((SOURCE / 'deploy/portainer/compose.json').read_text())
            if actual != expected:
                raise ValueError('Panel Compose does not match the local source')
            print(json.dumps({'editable_stack_file_matches_source': True}))
        return
    print(json.dumps({'authenticated': True, 'version': version, 'endpoint_id': endpoint,
                      'clarin_stack_present': bool(matching),
                      'clarin_stack_type': matching[0]['Type'] if matching else None,
                      'clarin_stack_status': matching[0]['Status'] if matching else None}))


if __name__ == '__main__':
    try:
        main()
    except ReleaseMismatch as error:
        print(json.dumps({'ok': False, 'error': str(error)}), flush=True)
        raise SystemExit(1)
    except Exception as error:
        print(json.dumps({'ok': False, 'error_type': type(error).__name__}), flush=True)
        raise SystemExit(1)
