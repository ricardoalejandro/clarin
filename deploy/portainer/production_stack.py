"""Render the production stack using the verified migration volumes."""
import copy
import hashlib
import json


PRIVATE = '/etc/clarin/validation/production'
AUX = '/root/deploy/clarin/migrate-20261130/aux'


def mount(source, target, readonly=False):
    return {'type': 'bind', 'source': AUX + '/' + source, 'target': target,
            'read_only': readonly, 'bind': {'create_host_path': False}}


def render(source):
    stack = copy.deepcopy(source)
    services = stack['services']
    # Compose counts RAM and swap together for memswap_limit.
    services['postgres'].update(mem_limit='1g', memswap_limit='1536m')
    services['frontend']['healthcheck'] = {
        'test': ['CMD', 'wget', '-q', '-T', '15', '-O', '/dev/null',
                 'http://127.0.0.1:3000/offline-v5/manifest.json'],
        'interval': '30s', 'timeout': '20s', 'start_period': '90s', 'retries': 8,
    }
    for name, service in services.items():
        if name != 'mcp-file-egress':
            service['env_file'] = [{'path': PRIVATE + '/' + name + '.env', 'format': 'raw'}]
    stack['volumes']['mcp_file_socket']['name'] = 'clarin_production_mcp_file_socket'
    for volume in ('postgres_data', 'redis_data', 'minio_data', 'whatsapp_sessions'):
        stack['volumes'][volume] = {'external': True, 'name': 'clarin_migration_' + volume}
    stack['volumes']['codex_home'] = {'external': True, 'name': 'clarin_migration_codex_home'}
    for name, memory, cpu in [('offline-signer', '96m', 0.10), ('codex-bridge', '768m', 0.35)]:
        services[name] = {
            'image': 'clarin-migration/' + name + ':origin', 'pull_policy': 'never',
            'restart': 'unless-stopped', 'cgroup_parent': 'clarinvalidation.slice',
            'env_file': [{'path': PRIVATE + '/' + name + '.env', 'format': 'raw'}],
            'networks': ['clarin-internal'], 'mem_limit': memory, 'cpus': cpu,
            'logging': copy.deepcopy(services['backend']['logging']),
        }
    services['offline-signer'].update({
        'user': '0:65532', 'read_only': True, 'cap_drop': ['ALL'],
        'security_opt': ['no-new-privileges:true'], 'tmpfs': ['/tmp:size=16m,mode=1777'],
        'volumes': [mount('signer-data', '/data'), mount('signer-auth', '/auth')],
        'healthcheck': {'test': ['CMD', '/offline-signer', 'healthcheck'],
                        'interval': '15s', 'timeout': '7s', 'retries': 8},
    })
    services['codex-bridge'].update({'volumes': ['codex_home:/var/lib/codex'],
        'healthcheck': {'test': ['CMD-SHELL',
            'wget -q --spider --header="Authorization: Bearer $$EROS_CODEX_BRIDGE_TOKEN" http://127.0.0.1:8787/live'],
            'interval': '30s', 'timeout': '15s', 'retries': 5}})
    services['backend']['volumes'].extend([
        mount('signer-auth', '/run/clarin-offline-signer', True),
        mount('offline-artifacts', '/run/clarin-offline-artifacts', True),
    ])
    services['backend']['depends_on'].update({
        'offline-signer': {'condition': 'service_healthy'},
        'codex-bridge': {'condition': 'service_started'},
    })
    for service in services.values():
        service['cgroup_parent']='clarinvalidation-production.slice'
    return stack


def is_production(stack):
    return stack.get('volumes', {}).get('postgres_data', {}).get('name') == 'clarin_migration_postgres_data'


def verify_final_data(directory):
    candidates = []
    for path in (directory / 'postgres').glob('final*/restore.json'):
        record = json.loads(path.read_text())
        if (record.get('verified') and record.get('final_candidate') and record.get('bootstrap_identity_matches')
                and record.get('volume') == 'clarin_migration_postgres_data'):
            candidates.append(path)
    if len(candidates) != 1:
        raise ValueError('Verified final PostgreSQL restoration is required')
    redis = json.loads((directory / 'redis-final/aof-check.json').read_text())
    redis_digest = hashlib.sha256((directory / 'redis-final/dump.rdb').read_bytes()).hexdigest()
    if (not redis.get('aof_restart_verified') or not redis.get('values_and_expiry_times_match')
            or redis.get('volume') != 'clarin_migration_redis_data'
            or redis.get('snapshot_sha256') != redis_digest):
        raise ValueError('Verified final Redis AOF is required')
    media = json.loads((directory / 'media/ready-for-handoff.json').read_text())
    with (directory / 'media/frozen-inventory.json').open('rb') as stream:
        inventory_hash = hashlib.file_digest(stream, 'sha256').hexdigest()
    if (media.get('remaining') != 0 or media.get('stale_in_staging') != 0 or not media.get('objects')
            or not media.get('bytes') or media.get('inventory_sha256') != inventory_hash):
        raise ValueError('Verified final media inventory is required')
