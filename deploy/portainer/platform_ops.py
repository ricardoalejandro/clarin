#!/usr/bin/env python3
"""Transition the authorized local VPS platform without exposing configuration.

Run only on srv2210725. Secrets stay in root-only files outside the source.
Removing old resources is a separate operation after successful verification.
"""
import argparse
import json
import os
from pathlib import Path
import platform
import re
import shutil
import subprocess
import time

BASE = Path('/root/deploy/clarin')
SOURCE = BASE / 'source'
STATE = BASE / 'ops/platform-state.json'
OLD_CONTAINERS = ('dokploy-traefik', 'clarin-ghost-cmuuzv-ghost-1',
                  'clarin-ghost-cmuuzv-db-1')
OLD_SERVICES = ('dokploy', 'dokploy-postgres')
OLD_VOLUMES = ('clarin-ghost-cmuuzv_ghost', 'clarin-ghost-cmuuzv_db',
               'dokploy', 'dokploy-postgres')
COMPOSE = SOURCE / 'deploy/portainer/infra.compose.json'


def command(args, check=True, timeout=60):
    result = subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                            text=True, timeout=timeout)
    if check and result.returncode:
        raise RuntimeError('Platform command failed: ' + args[0])
    return result


def docker(*args, check=True):
    return command(['docker', *args], check=check)


def private_json(path, value):
    path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    temporary = path.with_suffix('.tmp')
    descriptor = os.open(temporary, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(descriptor, 'w') as stream:
        json.dump(value, stream, indent=2)
    temporary.replace(path)


def disk_usage():
    value = shutil.disk_usage('/')
    return {'total': value.total, 'used': value.used, 'free': value.free}


def compose(*args):
    return docker('compose', '-f', str(COMPOSE), *args)


def prepare():
    import yaml
    if not STATE.exists():
        containers = json.loads(docker('inspect', *OLD_CONTAINERS).stdout)
        services = json.loads(docker('service', 'inspect', *OLD_SERVICES).stdout)
        # This private snapshot contains service environment; never print it.
        private_json(BASE / 'ops/old-platform-private.json',
                     {'containers': containers, 'services': services})
        state = {'phase': 'prepared', 'disk_before': disk_usage(),
                 'old_images': sorted({c['Image'] for c in containers} |
                    {s['Spec']['TaskTemplate']['ContainerSpec']['Image'] for s in services}),
                 'old_volumes': list(OLD_VOLUMES), 'old_containers': list(OLD_CONTAINERS),
                 'old_services': list(OLD_SERVICES)}
        private_json(STATE, state)
    source = Path('/etc/dokploy/traefik')
    target = Path('/etc/clarin/traefik')
    target.mkdir(mode=0o700, parents=True, exist_ok=True)
    dynamic = target / 'dynamic'
    dynamic.mkdir(mode=0o700, exist_ok=True)
    # Preserve certificate/key bytes, but do not carry Dokploy/Ghost routers.
    for name in ('acme.json', 'certificates'):
        original, destination = source / 'dynamic' / name, dynamic / name
        if original.is_dir() and not destination.exists():
            shutil.copytree(original, destination)
        elif original.is_file() and not destination.exists():
            shutil.copy2(original, destination)
    tls = {}
    for file in (source / 'dynamic').iterdir():
        if file.suffix.lower() not in ('.yml', '.yaml'):
            continue
        parsed = yaml.safe_load(file.read_text()) or {}
        if parsed.get('tls'):
            for key, value in parsed['tls'].items():
                if key in tls and tls[key] != value:
                    raise ValueError('Conflicting TLS configuration requires inspection')
                tls[key] = value
    if tls:
        text = yaml.safe_dump({'tls': tls}).replace('/etc/dokploy/traefik', '/etc/traefik')
        (dynamic / 'preserved-tls.yml').write_text(text)
    config = yaml.safe_load((source / 'traefik.yml').read_text())
    config['providers'] = {
        'docker': {'endpoint': 'unix:///var/run/docker.sock', 'exposedByDefault': False,
                   'watch': True, 'network': 'clarin-proxy'},
        'file': {'directory': '/etc/traefik/dynamic', 'watch': True}}
    config.pop('api', None)
    config.pop('accessLog', None)
    for resolver in config.get('certificatesResolvers', {}).values():
        if 'acme' in resolver:
            resolver['acme']['storage'] = '/etc/traefik/dynamic/acme.json'
    (target / 'traefik.yml').write_text(yaml.safe_dump(config, sort_keys=False))
    for file in target.rglob('*'):
        os.chmod(file, 0o700 if file.is_dir() else 0o600)
    os.chmod(target, 0o700)
    print(json.dumps({'prepared': True, 'certificates_preserved': True,
                      'old_platform_snapshot_private': True}))


def bootstrap():
    if not STATE.exists():
        raise ValueError('Prepare the platform first')
    compose('config', '--quiet')
    compose('up', '-d', '--no-build', 'portainer')
    print(json.dumps({'portainer_started': True, 'old_edge_still_running': True}))


def preload():
    config = json.loads((SOURCE / 'deploy/portainer/compose.json').read_text())
    for name in ('postgres', 'redis', 'minio'):
        value = config['services'][name]['image']
        match = re.fullmatch(r'\$\{[A-Z_]+:-(.+)\}', value)
        if not match or '@sha256:' not in match[1]:
            raise ValueError('Infrastructure images must be pinned by digest')
        cached = docker('image', 'inspect', match[1], check=False).returncode == 0
        if not cached:
            command(['docker', 'pull', match[1]], timeout=600)
        print(json.dumps({'preloaded': name, 'already_present': cached}), flush=True)


def switch():
    state = json.loads(STATE.read_text())
    # Require a working, initialized management API before moving public HTTPS.
    command(['python3', str(SOURCE / 'deploy/portainer/portainer_api.py'), 'status'])
    docker('service', 'scale', 'dokploy=0', 'dokploy-postgres=0')
    for name in OLD_CONTAINERS:
        result = docker('inspect', '--format', '{{.State.Running}}', name, check=False)
        if result.returncode == 0 and result.stdout.strip() == 'true':
            docker('stop', '--time', '15', name)
    compose('up', '-d', '--no-build', 'traefik')
    state['phase'] = 'switched'
    private_json(STATE, state)
    print(json.dumps({'new_edge_started': True, 'old_platform_stopped': True,
                      'old_data_preserved_until_verification': True}))


def cleanup():
    state = json.loads(STATE.read_text())
    if state.get('phase') != 'switched':
        raise ValueError('The platform must be switched before cleanup')
    report = json.loads((BASE / 'logs/runtime-portainer-verification.json').read_text())
    browser = json.loads((BASE / 'logs/browser-smoke.json').read_text())
    if report.get('ok') is not True or browser.get('ok') is not True:
        raise ValueError('Successful runtime and browser reports are required before cleanup')
    command(['python3', str(SOURCE / 'deploy/portainer/portainer_api.py'), 'status'])
    current = json.loads(docker('inspect', *('clarin-validation-' + name for name in
        ('postgres', 'redis', 'minio', 'backend', 'frontend', 'task-preview-worker'))).stdout)
    if len(current) != 6 or any(not c['State']['Running'] or
            c['State'].get('Health', {}).get('Status', 'healthy') != 'healthy' for c in current):
        raise ValueError('Current Clarín services must be healthy before cleanup')
    for name in OLD_SERVICES:
        result = docker('service', 'inspect', name, check=False)
        if result.returncode == 0:
            service = json.loads(result.stdout)[0]
            if service['Spec']['Mode'].get('Replicated', {}).get('Replicas') != 0:
                raise ValueError('An old service is unexpectedly running')
            docker('service', 'rm', name)
    for name in OLD_CONTAINERS:
        result = docker('inspect', name, check=False)
        if result.returncode == 0:
            container = json.loads(result.stdout)[0]
            if container['State']['Running']:
                raise ValueError('An old container is unexpectedly running')
            docker('rm', name)
    for volume in OLD_VOLUMES:
        if docker('ps', '-aq', '--filter', 'volume=' + volume).stdout.strip():
            raise ValueError('Old volume is still referenced; refusing removal')
        if docker('volume', 'inspect', volume, check=False).returncode == 0:
            docker('volume', 'rm', volume)
    # Remove only images recorded before this task, never a global prune.
    for image in state['old_images']:
        if docker('image', 'inspect', image, check=False).returncode == 0:
            image_id = json.loads(docker('image', 'inspect', image).stdout)[0]['Id']
            if docker('ps', '-aq', '--filter', 'ancestor=' + image_id).stdout.strip():
                continue
            docker('image', 'rm', image, check=False)
    services = docker('service', 'ls', '-q', check=False)
    if services.returncode == 0 and not services.stdout.strip():
        # All Swarm workloads belonged to the removed platform.
        nodes = docker('node', 'ls', '-q', check=False)
        if nodes.returncode == 0 and len(nodes.stdout.splitlines()) == 1:
            docker('swarm', 'leave', '--force')
    state['phase'] = 'cleaned'
    state['disk_after_platform_cleanup'] = disk_usage()
    private_json(STATE, state)
    print(json.dumps({'old_platform_removed': True, 'ghost_and_mysql_removed': True,
                      'disk_used_bytes': shutil.disk_usage('/').used}))


def status():
    names = docker('ps', '--format', '{{.Names}} | {{.Status}}').stdout
    print(names.strip())
    print(json.dumps({'phase': json.loads(STATE.read_text()).get('phase')
                       if STATE.exists() else 'not_prepared',
                      'disk_used_bytes': shutil.disk_usage('/').used}))


def main():
    if os.geteuid() != 0 or platform.node() != 'srv2210725':
        raise ValueError('Run only as root on the authorized new VPS')
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action', choices=('prepare', 'bootstrap', 'preload', 'switch', 'cleanup', 'status'))
    args = parser.parse_args()
    globals()[args.action]()


if __name__ == '__main__':
    try:
        main()
    except Exception as error:
        print(json.dumps({'ok': False, 'error_type': type(error).__name__}), flush=True)
        raise SystemExit(1)
