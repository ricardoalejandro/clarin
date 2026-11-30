#!/usr/bin/env python3
"""Copy the existing upstream MinIO image only; never copy runtime volumes.

The user explicitly authorized temporary Docker quotas on the old VPS. The
old guard and quotas are always restored in finally; no old checkout is edited.
Run this orchestration on the local PC, not in either application container.
"""
import hashlib
import json
from pathlib import Path
import shlex
import subprocess
import time
import uuid

REPO = Path(__file__).resolve().parents[2]
OPTIONS = ['-o', 'BatchMode=yes', '-o', 'StrictHostKeyChecking=yes', '-o',
           'HostKeyAlgorithms=ssh-ed25519', '-o', 'UpdateHostKeys=no', '-o', 'ConnectTimeout=8']
IMAGE = 'sha256:14cea493d9a34af32f524e538b8346cf79f3321eff8e708c1e2960462bd8936e'
NEW_STATE = '/root/deploy/clarin/logs/cpu-portainer-20261129'


def ssh(host, args, check=True):
    result = subprocess.run(['ssh', *OPTIONS, host, shlex.join(args)],
                            stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
    if check and result.returncode:
        raise RuntimeError('SSH artifact operation failed on ' + host)
    return result


def main():
    token = uuid.uuid4().hex[:10]
    old = '/root/clarin-minio-transfer-' + token
    guard = old + '/artifact_guard.py'
    state = old + '/cpu'
    limits = old + '/limits.json'
    started, bounded = False, False
    exporter = importer = None
    if ssh('vps', ['hostname']).stdout.strip() != 'srv1095953':
        raise ValueError('Unexpected old VPS')
    source_id = ssh('vps', ['docker', 'image', 'inspect', 'minio/minio:latest',
                             '--format', '{{.Id}}']).stdout.strip()
    if source_id != IMAGE:
        raise ValueError('The existing upstream image changed')
    ssh('vps', ['mkdir', '-m', '700', old])
    subprocess.run(['scp', *OPTIONS, '-q',
                    str(REPO / 'deploy/validation/cpu_guard.py'),
                    str(REPO / 'deploy/validation/daemon_limits.py'),
                    str(REPO / 'deploy/portainer/artifact_guard.py'), 'vps:' + old + '/'], check=True)
    try:
        ssh('vps', ['python3', guard, '--state-dir', state, 'start', '--budget', '10'])
        started = True
        ssh('vps', ['python3', old + '/daemon_limits.py', 'apply', '--budget', '10', '--state-file', limits])
        bounded = True
        # Both guards must permit work before either stream is started.
        ssh('vps', ['python3', guard, '--state-dir', state, 'status'])
        ssh('vps_kvm2', ['python3', '/root/deploy/clarin/ops/cpu_guard.py', '--state-dir', NEW_STATE, 'status'])
        export_command = ['systemd-run', '--scope', '--quiet', '--slice=clarinartifacts.slice',
                          '--unit=clarin-artifact-export-' + token,
                          'docker', 'image', 'save', 'minio/minio:latest']
        import_command = ['systemd-run', '--scope', '--quiet', '--slice=clarinvalidation.slice',
                          '--unit=clarin-artifact-import-' + token, 'docker', 'image', 'load']
        exporter = subprocess.Popen(['ssh', *OPTIONS, 'vps', shlex.join(export_command)],
                                    stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        importer = subprocess.Popen(['ssh', *OPTIONS, 'vps_kvm2', shlex.join(import_command)],
                                    stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        digest, transferred = hashlib.sha256(), 0
        last_report = 0
        print(json.dumps({'image_only_transfer_started': True, 'source_image_id': IMAGE}), flush=True)
        while True:
            before = time.monotonic()
            block = exporter.stdout.read(256 * 1024)
            if not block:
                break
            importer.stdin.write(block)
            importer.stdin.flush()
            digest.update(block)
            transferred += len(block)
            if transferred - last_report >= 8 * 1024 * 1024:
                last_report = transferred
                print(json.dumps({'image_bytes_transferred': transferred}), flush=True)
            # At most 1 MiB/s; backpressure also limits old-daemon export I/O.
            time.sleep(max(0, len(block) / (1024 * 1024) - (time.monotonic() - before)))
        importer.stdin.close()
        importer.stdin = None
        _, _ = importer.communicate(timeout=180)
        exporter.communicate(timeout=60)
        if importer.returncode or exporter.returncode:
            raise RuntimeError('Image stream failed')
        actual = ssh('vps_kvm2', ['docker', 'image', 'inspect', 'minio/minio:latest',
                                 '--format', '{{.Id}}']).stdout.strip()
        if actual != IMAGE:
            raise ValueError('Imported upstream image identity mismatch')
        # A digest-shaped local identifier avoids reliance on removed registries.
        result = {'image_only_transfer_verified': True, 'image_id': actual,
                  'archive_sha256': digest.hexdigest(), 'archive_bytes': transferred}
        health = json.loads(ssh('vps', ['docker', 'exec', 'clarin-backend', 'wget',
                                       '-qO-', 'http://127.0.0.1:8080/health']).stdout)
        result['old_production_healthy'] = health.get('status') == 'healthy'
        print(json.dumps(result), flush=True)
    finally:
        for process in (exporter, importer):
            if process is not None and process.poll() is None:
                process.terminate()
                try:
                    process.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    process.kill()
        restored = True
        if bounded:
            restored = ssh('vps', ['python3', old + '/daemon_limits.py', 'restore',
                                   '--state-file', limits], check=False).returncode == 0
        if started:
            stopped = ssh('vps', ['python3', guard, '--state-dir', state, 'stop',
                                  '--terminate-work'], check=False)
            restored = restored and stopped.returncode == 0
            if stopped.returncode == 0:
                metrics = json.loads(stopped.stdout)
                print(json.dumps({'old_vps_cpu': {key: metrics[key] for key in
                    ('cpu_average', 'cpu_peak', 'sample_interval', 'crossings55',
                     'crossings60', 'lost_measurements', 'steal_peak', 'iowait_peak')}}), flush=True)
        print(json.dumps({'old_vps_temporary_limits_restored': restored}), flush=True)
        if not restored:
            raise RuntimeError('Old VPS temporary limits need restoration: ' + old)


if __name__ == '__main__':
    try:
        main()
    except Exception as error:
        print(json.dumps({'ok': False, 'error_type': type(error).__name__}), flush=True)
        raise SystemExit(1)
