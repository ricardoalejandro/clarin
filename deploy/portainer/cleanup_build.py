#!/usr/bin/env python3
"""Remove this deployment's verified build artifacts, never application data.

Run on the new VPS after platform cleanup and successful runtime/browser tests.
Unknown ownership or references preserve resources; no global prune is used.
"""
from __future__ import annotations

import argparse
import json
import os
from pathlib import Path
import platform
import re
import shutil
import stat
import subprocess


BASE = Path('/root/deploy/clarin')
BUILDER = 'clarin-validation'
CONTAINER = 'clarin-validation-buildkit'
CACHE_VOLUME = 'clarin_validation_buildkit_state'
LEGACY_VOLUME = 'buildx_buildkit_clarin-validation0_state'
BUILDKIT_IMAGE = 'moby/buildkit:buildx-stable-1'
BUILDER_LABEL = 'com.clarin.validation.builder'
SLICE = 'clarinbuild.slice'
DIRECTORIES = ('build-contexts', 'build-artifacts', 'qa-tools', 'buildkit-socket')
ARCHIVE_NAME = re.compile(r'source-[a-f0-9]{16}\.tar')
SERVICES = ('postgres', 'redis', 'minio', 'backend', 'frontend', 'task-preview-worker', 'mcp-file-egress')


def docker(*args, check=True):
    result = subprocess.run(['docker', *args], check=False, capture_output=True,
                            text=True, timeout=300)
    if check and result.returncode:
        raise RuntimeError('Docker cleanup operation failed')
    return result


def checked_path(path: Path, kind: str | None = None) -> Path:
    """Validate only this owned target and ancestors; rmtree never follows links."""
    path = path.absolute()
    base = BASE.absolute()
    if path == base or not path.is_relative_to(base):
        raise ValueError('Cleanup path leaves the dedicated deployment directory')
    for parent in (path, *path.parents):
        if parent.is_symlink():
            raise ValueError('Cleanup target or ancestor is a symlink')
    if not path.resolve().is_relative_to(base.resolve()):
        raise ValueError('Resolved cleanup path leaves the deployment directory')
    if path.exists():
        details = path.lstat()
        if details.st_uid != os.geteuid():
            raise ValueError('Cleanup target is owned by another user')
        if kind == 'directory' and not stat.S_ISDIR(details.st_mode):
            raise ValueError('Cleanup target is not a directory')
        if kind == 'file' and not stat.S_ISREG(details.st_mode):
            raise ValueError('Cleanup target is not a regular file')
    return path


def read_json(path: Path):
    checked_path(path, 'file')
    value = json.loads(path.read_text())
    if not isinstance(value, dict):
        raise ValueError('Verification state is invalid')
    return value


def inspect(kind: str, name: str):
    result = docker(kind, 'inspect', name, check=False) if kind != 'container' else docker('inspect', name, check=False)
    if result.returncode:
        return None
    values = json.loads(result.stdout)
    if not isinstance(values, list) or len(values) != 1:
        raise ValueError('Unexpected Docker inspection result')
    return values[0]


def referenced_volume(name: str) -> bool:
    return bool(docker('ps', '-aq', '--filter', 'volume=' + name).stdout.strip())


def referenced_image(image_id: str) -> bool:
    return bool(docker('ps', '-aq', '--filter', 'ancestor=' + image_id).stdout.strip())


def gates():
    if read_json(BASE / 'ops/platform-state.json').get('phase') != 'cleaned':
        raise ValueError('Successful platform cleanup is required first')
    for name in ('runtime-portainer-verification.json', 'browser-smoke.json'):
        if read_json(BASE / 'logs' / name).get('ok') is not True:
            raise ValueError('Successful runtime and browser reports are required')
    names = ['clarin-validation-' + name for name in SERVICES]
    values = json.loads(docker('inspect', *names).stdout)
    actual_names = {value.get('Name', '').lstrip('/') for value in values}
    if len(values) != len(names) or actual_names != set(names):
        raise ValueError('Expected every application container')
    for value in values:
        state = value.get('State', {})
        if not state.get('Running') or state.get('Health', {}).get('Status', 'healthy') != 'healthy':
            raise ValueError('Current application services must be healthy')


def builder_entry_owned():
    value = docker('buildx', 'inspect', BUILDER, check=False)
    text = value.stdout
    if not text.strip():
        return False
    endpoint = 'unix://' + str(BASE / 'buildkit-socket/buildkitd.sock')
    if not re.search(r'^Driver:\s+remote\s*$', text, re.M) or not re.search(
            r'^Endpoint:\s+' + re.escape(endpoint) + r'\s*$', text, re.M):
        raise ValueError('Existing builder points outside this deployment')
    return True


def bound_sources():
    names = docker('ps', '-aq').stdout.split()
    if not names:
        return []
    values = json.loads(docker('inspect', *names).stdout)
    return [Path(mount['Source']).resolve() for value in values
            for mount in value.get('Mounts', [])
            if mount.get('Type') == 'bind' and Path(mount.get('Source', '')).is_absolute()]


def overlaps_bind(path, sources):
    resolved = path.resolve()
    return any(resolved == source or resolved.is_relative_to(source) or
               source.is_relative_to(resolved) for source in sources)


def private_report(value):
    path = checked_path(BASE / 'logs/build-cleanup.json', 'file')
    temporary = path.with_name('.build-cleanup-' + str(os.getpid()) + '.tmp')
    descriptor = os.open(temporary, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    try:
        with os.fdopen(descriptor, 'w') as stream:
            json.dump(value, stream, indent=2)
            stream.write('\n')
        temporary.replace(path)
    finally:
        temporary.unlink(missing_ok=True)


def cleanup(dry_run=False):
    gates()
    directories = [checked_path(BASE / name, 'directory') for name in DIRECTORIES]
    archives = []
    for path in BASE.glob('source-*.tar'):
        if ARCHIVE_NAME.fullmatch(path.name):
            archives.append(checked_path(path, 'file'))
    if not shutil.rmtree.avoids_symlink_attacks:
        raise RuntimeError('This Python build lacks safe directory removal')
    entry_owned = builder_entry_owned()
    builder = inspect('container', CONTAINER)
    if builder:
        if builder.get('Name', '').lstrip('/') != CONTAINER or \
                (builder.get('Config', {}).get('Labels') or {}).get(BUILDER_LABEL) != 'true' or \
                builder.get('HostConfig', {}).get('CgroupParent') != SLICE:
            raise ValueError('BuildKit container ownership is not verified')
    volume = inspect('volume', CACHE_VOLUME)
    if volume and (volume.get('Labels') or {}).get(BUILDER_LABEL) != 'true':
        raise ValueError('Build cache ownership is not verified')
    legacy = inspect('volume', LEGACY_VOLUME)
    # The historical docker-container driver created this volume without labels.
    # Its existence/name alone cannot authorize this helper to remove it.
    legacy_owned = bool(legacy and any(
        str(key).startswith('com.docker.buildx.') and value in
        (BUILDER, 'docker-container', 'true')
        for key, value in (legacy.get('Labels') or {}).items()))
    result = {'ok': True, 'dry_run': dry_run, 'removed': {
        'builder_entry': False, 'containers': [], 'volumes': [], 'images': [],
        'directories': [], 'archives': []}, 'preserved': []}
    if legacy and not legacy_owned:
        result['preserved'].append({'volume': LEGACY_VOLUME, 'reason': 'ownership_unverified'})
    if dry_run:
        result['planned'] = {'builder_entry': entry_owned, 'builder_container': bool(builder),
                             'cache_volume': bool(volume), 'legacy_volume': legacy_owned,
                             'directories': [str(p) for p in directories if p.exists()],
                             'archives': [str(p) for p in archives]}
        return result
    before = shutil.disk_usage('/').used
    if builder:
        if builder.get('State', {}).get('Running'):
            docker('stop', '--time', '15', CONTAINER)
        fresh = inspect('container', CONTAINER)
        if fresh and fresh.get('State', {}).get('Running'):
            raise ValueError('BuildKit did not stop')
        if fresh:
            docker('rm', CONTAINER)
            result['removed']['containers'].append(CONTAINER)
    if entry_owned:
        docker('buildx', 'rm', BUILDER)
        result['removed']['builder_entry'] = True
    for name, present, owned in ((CACHE_VOLUME, volume, True), (LEGACY_VOLUME, legacy, legacy_owned)):
        if not present or not owned:
            continue
        if referenced_volume(name):
            result['preserved'].append({'volume': name, 'reason': 'referenced'})
            continue
        docker('volume', 'rm', name)
        result['removed']['volumes'].append(name)
    image = inspect('image', BUILDKIT_IMAGE)
    if image:
        image_id = image['Id']
        if referenced_image(image_id):
            result['preserved'].append({'image': BUILDKIT_IMAGE, 'reason': 'referenced'})
        else:
            # Removing this named tag preserves any other user-created tags.
            docker('image', 'rm', BUILDKIT_IMAGE)
            result['removed']['images'].append(BUILDKIT_IMAGE)
            if inspect('image', image_id):
                result['preserved'].append({'image_id': image_id, 'reason': 'other_image_references'})
    sources = bound_sources()
    for path in directories:
        checked_path(path, 'directory')
        if path.exists():
            if overlaps_bind(path, sources):
                result['preserved'].append({'directory': str(path), 'reason': 'mounted_by_container'})
                continue
            shutil.rmtree(path)
            result['removed']['directories'].append(str(path))
    for path in archives:
        checked_path(path, 'file')
        if path.exists():
            if overlaps_bind(path, sources):
                result['preserved'].append({'archive': str(path), 'reason': 'mounted_by_container'})
                continue
            path.unlink()
            result['removed']['archives'].append(str(path))
    result['disk_used_before_bytes'] = before
    result['disk_used_after_bytes'] = shutil.disk_usage('/').used
    result['disk_recovered_bytes'] = before - result['disk_used_after_bytes']
    private_report(result)
    return result


def main():
    if os.geteuid() != 0 or platform.node() != 'srv2210725':
        raise ValueError('Run only as root on the authorized new VPS')
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--dry-run', action='store_true')
    args = parser.parse_args()
    print(json.dumps(cleanup(args.dry_run)))


if __name__ == '__main__':
    try:
        main()
    except Exception as error:
        print(json.dumps({'ok': False, 'error_type': type(error).__name__}), flush=True)
        raise SystemExit(1)
