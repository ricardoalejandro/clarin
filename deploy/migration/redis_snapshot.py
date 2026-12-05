"""Transfer a private, self-verifying Redis snapshot and rehearse AOF startup."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import time

BASE = Path('/root/deploy/clarin/migrate-20261130')
LIMIT = 32 * 1024**2


def docker(*args):
    return subprocess.check_output(['docker', *args], stderr=subprocess.PIPE, timeout=90)


def require(ok, message):
    if not ok:
        raise ValueError(message)


def session_inventory(container, sock):
    # Hash inside Redis. Only key/value fingerprints and absolute expiry times
    # cross the local socket. The isolated server has no external writers.
    script = """local found = {}; local cursor = '0'
    repeat
      local page = redis.call('SCAN', cursor, 'COUNT', 100)
      cursor = page[1]
      for _,k in ipairs(page[2]) do
        local payload = redis.call('DUMP', k)
        if payload then found[redis.sha1hex(k)] = {redis.sha1hex(payload), redis.call('PEXPIRETIME', k)} end
      end
    until cursor == '0'
    return cjson.encode(found)"""
    value = docker('exec', container, 'redis-cli', '--raw', '-s', sock, 'EVAL_RO', script, '0')
    return json.loads(value)


def export(final):
    require(socket.gethostname() == 'srv1095953' and not sys.stdout.isatty(), 'Private source pipe required')
    if final:
        for c in ('clarin-backend', 'clarin-task-preview-worker'):
            require(docker('inspect', '-f', '{{.State.Running}}', c).strip() == b'false', 'Writers still running')
    # A dedicated Redis client asks the primary for a consistent RDB, including
    # absolute expiration timestamps. No commands or output contain session keys.
    data = docker('exec', 'clarin-redis', 'sh', '-ec',
        'umask 077; f=$(mktemp); trap \'rm -f "$f"\' EXIT; '
        'redis-cli --rdb "$f" >/dev/null 2>&1; redis-check-rdb "$f" >/dev/null 2>&1; cat "$f"')
    require(data.startswith(b'REDIS') and 9 < len(data) <= LIMIT, 'Unexpected RDB')
    sys.stdout.buffer.write(hashlib.sha256(data).hexdigest().encode() + b'\n' + data)


def receive(final):
    require(socket.gethostname() == 'srv2210725' and not sys.stdin.isatty(), 'Private destination pipe required')
    target = BASE / ('redis-final' if final else 'redis-rehearsal')
    require(target.resolve() == target, 'Unsafe Redis directory')
    digest = sys.stdin.buffer.readline(66).strip()
    data = sys.stdin.buffer.read(LIMIT + 1)
    require(data.startswith(b'REDIS') and len(data) <= LIMIT and
            digest == hashlib.sha256(data).hexdigest().encode(), 'Incomplete Redis snapshot')
    target.mkdir(mode=0o700, exist_ok=True)
    saved = target / 'dump.rdb'
    if not saved.exists():
        with tempfile.NamedTemporaryFile(dir=target, prefix='.rdb-', delete=False) as f:
            tmp = Path(f.name)
            f.write(data)
            f.flush()
            os.fsync(f.fileno())
        try:
            os.link(tmp, saved)
        except FileExistsError:
            pass
        finally:
            tmp.unlink()
    require(saved.resolve() == saved and saved.read_bytes() == data,
            'Existing snapshot differs; retain it before a new cutover')
    print(json.dumps({'rdb_digest_verified': True, 'bytes': len(data)}))


def verify_aof(final, expected=None):
    require(socket.gethostname() == 'srv2210725', 'Incorrect host')
    volume = 'clarin_migration_redis_' + ('data' if final else 'rehearsal')
    meta = json.loads(docker('volume', 'inspect', volume))[0]
    require(meta['Labels'].get('com.clarin.migration') == 'redis', 'Unexpected volume')
    require(not docker('ps', '-q', '--filter', 'volume=' + volume).strip(), 'Volume in use')
    image = docker('inspect', '-f', '{{.Image}}', 'clarin-validation-redis').decode().strip()
    name = 'clarin-migration-redis-aof-check'
    docker('run', '-d', '--name', name, '--pull=never', '--network=none',
           '--cgroup-parent=clarinbuild.slice', '--cpus=.1', '--memory=128m', '--restart=no',
           '--mount', 'type=volume,source=' + volume + ',target=/data', image,
           'redis-server', '--appendonly', 'yes', '--save', '', '--port', '0', '--unixsocket', '/tmp/check.sock')
    try:
        for _ in range(45):
            try:
                status = docker('exec', name, 'redis-cli', '-s', '/tmp/check.sock', 'INFO', 'persistence')
                if b'loading:0' in status and b'aof_enabled:1' in status:
                    break
            except subprocess.CalledProcessError:
                pass
            time.sleep(1)
        else:
            raise RuntimeError('Redis did not finish loading its AOF')
        logs = docker('logs', name)
        require(b'DB loaded from append only file' in logs, 'Redis did not confirm reading an AOF')
        count = int(docker('exec', name, 'redis-cli', '-s', '/tmp/check.sock', 'DBSIZE'))
        result = {'aof_restart_verified': True, 'unexpired_keys': count, 'volume': volume}
        if expected is not None:
            observed = session_inventory(name, '/tmp/check.sock')
            now = time.time_ns() // 1_000_000
            require(all(expected.get(k) == record for k, record in observed.items()), 'Restored Redis value or TTL differs')
            require(all(k in observed or 0 <= record[1] <= now for k, record in expected.items()),
                    'Unexpired Redis key missing')
            result['values_and_expiry_times_match'] = True
    finally:
        docker('stop', '-t', '15', name)
        docker('rm', name)
    directory = BASE / ('redis-final' if final else 'redis-rehearsal')
    result['snapshot_sha256'] = hashlib.sha256((directory / 'dump.rdb').read_bytes()).hexdigest()
    if expected is not None:
        with (directory / 'aof-check.tmp').open('w') as f:
            json.dump(result, f)
            f.flush()
            os.fsync(f.fileno())
        (directory / 'aof-check.tmp').replace(directory / 'aof-check.json')
    print(json.dumps(result))


def restore(final):
    require(socket.gethostname() == 'srv2210725', 'Incorrect host')
    source = BASE / ('redis-final' if final else 'redis-rehearsal')
    volume = 'clarin_migration_redis_data' if final else 'clarin_migration_redis_rehearsal'
    container = 'clarin-migration-redis-' + ('final' if final else 'rehearsal')
    require(source.resolve() == source and (source / 'dump.rdb').is_file(), 'Missing verified snapshot')
    existing = docker('volume', 'ls', '--format', '{{.Name}}').decode().splitlines()
    require(volume not in existing, 'Existing destination volume requires inspection')
    image = docker('inspect', '-f', '{{.Image}}', 'clarin-validation-redis').decode().strip()
    docker('volume', 'create', '--label', 'com.clarin.migration=redis', volume)
    docker('run', '-d', '--name', container, '--pull=never', '--network=none',
        '--cgroup-parent=clarinbuild.slice', '--cpus=.1', '--memory=128m', '--restart=no',
        '--mount', 'type=bind,source=' + str(source) + ',target=/seed,readonly',
        '--mount', 'type=volume,source=' + volume + ',target=/data', '--entrypoint', 'sh', image,
        '-ec', 'umask 077; cp /seed/dump.rdb /data/dump.rdb; redis-check-rdb /data/dump.rdb >/dev/null; '
        'exec docker-entrypoint.sh redis-server --save "" --appendonly no --port 0 --unixsocket /tmp/restore.sock')
    def cli(*args):
        return docker('exec', container, 'redis-cli', '--raw', '-s', '/tmp/restore.sock', *args).strip()
    for _ in range(120):
        try:
            if cli('PING') == b'PONG':
                break
        except subprocess.CalledProcessError:
            pass
        time.sleep(1)
    count = int(cli('DBSIZE'))
    expected = session_inventory(container, '/tmp/restore.sock')
    require(cli('CONFIG', 'SET', 'appendonly', 'yes') == b'OK', 'AOF initialization failed')
    for _ in range(120):
        state = cli('INFO', 'persistence')
        if all(v in state for v in (b'aof_enabled:1', b'aof_rewrite_in_progress:0', b'aof_last_bgrewrite_status:ok')):
            break
        time.sleep(1)
    else:
        raise RuntimeError('AOF rewrite incomplete')
    cli('SHUTDOWN', 'SAVE')
    require(docker('wait', container).strip() == b'0', 'Redis stopped uncleanly')
    docker('rm', container)
    verify_aof(final, expected)
    print(json.dumps({'isolated_redis_restored': True, 'aof_ready': True, 'keys_at_restore': count, 'volume': volume}))


if __name__ == '__main__':
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('action', choices=('export', 'receive', 'restore', 'verify-aof'))
    p.add_argument('--final', action='store_true')
    args = p.parse_args()
    os.umask(0o077)
    try:
        {'export': export, 'receive': receive, 'restore': restore, 'verify-aof': verify_aof}[args.action](args.final)
    except Exception as exc:
        print('Redis migration failed: ' + type(exc).__name__, file=sys.stderr)
        raise SystemExit(1)
