"""Pipe configuration or a small Redis RDB between the pinned VPS aliases."""
import argparse
import shlex
import subprocess


def peer(host, script, action, final):
    base = '/root/clarin-migrate-20261130' if host == 'vps' else '/root/deploy/clarin/migrate-20261130'
    remote = ['python3', base + '/cpu_guard.py', '--state-dir', '/run/clarin-validation-migrate-01',
              'run', '--', 'python3', base + '/' + script, action]
    if final:
        remote.append('--final')
    return ['ssh', '-T', '-o', 'BatchMode=yes', '-o', 'StrictHostKeyChecking=yes',
            '-o', 'HostKeyAlgorithms=ssh-ed25519', '-o', 'UpdateHostKeys=no',
            '-o', 'ConnectTimeout=8', host, shlex.join(remote)]


if __name__ == '__main__':
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('resource', choices=('runtime', 'redis'))
    p.add_argument('--final', action='store_true')
    a = p.parse_args()
    if a.resource == 'runtime' and a.final:
        p.error('--final applies to Redis only')
    script = 'runtime.py' if a.resource == 'runtime' else 'redis_snapshot.py'
    action = 'stage' if a.resource == 'runtime' else 'receive'
    with subprocess.Popen(peer('vps', script, 'export', a.final), stdin=subprocess.DEVNULL,
                          stdout=subprocess.PIPE) as source:
        try:
            with subprocess.Popen(peer('vps_kvm2', script, action, a.final), stdin=source.stdout) as target:
                source.stdout.close()
                rc = target.wait(timeout=180)
        finally:
            if not source.stdout.closed:
                source.stdout.close()
        if rc or source.wait(timeout=30):
            raise SystemExit('Private transfer failed')
