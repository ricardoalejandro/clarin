"""Fence the original Compose application while retaining all containers and their volumes."""
import argparse
import json
import os
from pathlib import Path
import socket
import subprocess
import time


BASE = Path('/root/clarin-migrate-20261130')
SERVICES = ('frontend', 'task-preview-worker', 'backend', 'codex-bridge', 'offline-signer')
DATA = ('postgres', 'redis', 'minio')


def docker(*args):
    return subprocess.check_output(['docker', *args], text=True, stderr=subprocess.PIPE, timeout=240).strip()


def state():
    expected = {'clarin-' + n for n in SERVICES + DATA}
    found = set(docker('ps', '-a', '--filter', 'label=com.docker.compose.project=clarin',
                       '--format', '{{.Names}}').splitlines())
    if found != expected:
        raise RuntimeError('Original Compose inventory has changed')
    items = {}
    for name in SERVICES + DATA:
        item = json.loads(docker('inspect', 'clarin-' + name))[0]
        if item['Config']['Labels'].get('com.docker.compose.service') != name:
            raise RuntimeError('Original Compose service identity has changed')
        policy = item['HostConfig']['RestartPolicy']['Name']
        if name in SERVICES and policy not in ('no', 'unless-stopped'):
            raise RuntimeError('Restart policy cannot guarantee a durable stop')
        items[name] = {'id': item['Id'], 'running': item['State']['Running'], 'restart': policy}
    if not all(items[n]['running'] for n in DATA):
        raise RuntimeError('A production data service is unavailable')
    return items


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('action', choices=('inspect', 'stop', 'verify-stopped'))
    args = p.parse_args()
    if socket.gethostname() != 'srv1095953' or os.geteuid() != 0:
        raise RuntimeError('Unexpected source host or user')
    os.umask(0o077)
    initial = state()
    if args.action == 'inspect':
        print(json.dumps({'running_application_services': sum(initial[n]['running'] for n in SERVICES),
                          'data_services': len(DATA), 'durable_stop_supported': True}))
        return
    if args.action == 'stop':
        path = BASE / 'source-services-before-cut.json'
        if not path.exists():
            with path.open('x') as f:
                json.dump({'captured': time.time(), 'services': initial}, f)
                f.flush()
                os.fsync(f.fileno())
        saved = json.loads(path.read_text())['services']
        if any(saved[n]['id'] != initial[n]['id'] for n in SERVICES + DATA):
            raise RuntimeError('Original container identity has changed since cutover began')
        for name in SERVICES:
            if initial[name]['running']:
                docker('stop', '--time', '120', 'clarin-' + name)
    final = state()
    if any(final[n]['running'] for n in SERVICES):
        raise RuntimeError('Original application processes are still running')
    print(json.dumps({'writers_stopped': True, 'data_services_retained': True}))


if __name__ == '__main__':
    main()
