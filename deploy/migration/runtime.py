"""Stage the production configuration separately from the running validation stack.

The export is private JSON intended only for an SSH pipe into the destination.
Staging never starts a service. The mounted Portainer directory must exist.
"""
import argparse
import json
import os
from pathlib import Path
import socket
import subprocess
import sys
import tempfile

BASE = Path('/root/deploy/clarin/migrate-20261130')
LIVE = Path('/etc/clarin/validation')
APP = 'https://clarin.naperu.cloud'
MEDIA = 'https://media.clarin.naperu.cloud'
BACKEND = set("""
JWT_SECRET ADMIN_USER ADMIN_PASSWORD ADMIN_EMAIL CORS_ORIGINS
GOOGLE_CLIENT_ID GOOGLE_CLIENT_SECRET GOOGLE_REDIRECT_URI GEMINI_API_KEY GROQ_API_KEY
META_STUDIO_ENCRYPTION_KEY META_GRAPH_VERSION META_ADS_APP_ID META_SOCIAL_APP_ID META_SOCIAL_APP_SECRET META_SOCIAL_CONFIG_ID
WHATSAPP_CLOUD_APP_ID WHATSAPP_CLOUD_VERIFY_TOKEN WHATSAPP_CLOUD_APP_SECRET
WHATSAPP_CLOUD_CONFIG_ID WHATSAPP_CLOUD_GRAPH_VERSION WHATSAPP_CLOUD_TOKEN_ENCRYPTION_KEY
WHATSAPP_GROUP_CHATS_ENABLED WHATSAPP_GROUP_CHAT_ACCOUNTS WHATSAPP_NATIVE_FORWARDING_ENABLED
WHATSAPP_NATIVE_FORWARDING_DEVICE_IDS WHATSAPP_STATUS_ENABLED WHATSAPP_STATUS_SYNC_ENABLED
UTILITIES_VAULT_ACTIVE_KEY_ID UTILITIES_VAULT_MASTER_KEYS WORK_WHITEBOARD_VIEWS_ENABLED
EROS_ENABLED EROS_PROVIDER EROS_CODEX_BRIDGE_TOKEN EROS_CODEX_AUTH_MODE EROS_CODEX_MODEL
EROS_CODEX_REASONING_EFFORT EROS_MCP_ACCESS_TOKEN EROS_CODEX_BRIDGE_TIMEOUT
OFFLINE_V3_ENABLED OFFLINE_V3_TASK_WRITES_ENABLED OFFLINE_V3_SERVER_ORIGIN OFFLINE_V3_MIN_CLIENT_VERSION
OFFLINE_V4_ENABLED OFFLINE_V4_TASK_WRITES_ENABLED OFFLINE_V4_SERVER_ORIGIN OFFLINE_V5_ENABLED
OFFLINE_V5_PREPARE_ENABLED OFFLINE_V5_WRITES_ENABLED OFFLINE_V5_SERVER_ORIGIN
OFFLINE_V5_BLOB_SYNC_ENABLED OFFLINE_TERMINALS_ENABLED OFFLINE_CONTROL_ENABLED OFFLINE_ENROLLMENT_ENABLED
OFFLINE_SYNC_READ_ENABLED OFFLINE_WRITE_WHITEBOARDS_ENABLED OFFLINE_WRITE_TASKS_ENABLED
OFFLINE_WRITE_CONTACTS_ENABLED OFFLINE_WRITE_PROGRAMS_ENABLED OFFLINE_MIN_CLIENT_VERSION
OFFLINE_INSTALLER_PATH OFFLINE_INSTALLER_SHA256
""".split())
BRIDGE = set('EROS_CODEX_BRIDGE_TOKEN EROS_MCP_ACCESS_TOKEN EROS_CODEX_MODEL EROS_CODEX_REASONING_EFFORT EROS_CODEX_REQUEST_TIMEOUT_MS'.split())
SIGNER = set('OFFLINE_V3_SIGNING_KEY_VERSION OFFLINE_V3_SERVER_ORIGIN OFFLINE_V4_SERVER_ORIGIN'.split())
FIELDS = {'backend': BACKEND, 'codex-bridge': BRIDGE, 'offline-signer': SIGNER}


def require(ok, message):
    if not ok:
        raise ValueError(message)


def read_container(name):
    raw = subprocess.check_output(['docker', 'inspect', 'clarin-' + name], stderr=subprocess.PIPE)
    return dict(s.split('=', 1) for s in json.loads(raw)[0]['Config']['Env'] if '=' in s)


def validate(value):
    require(set(value) == set(FIELDS), 'Unexpected service configuration')
    for name, fields in FIELDS.items():
        require(set(value[name]) <= fields, 'Unexpected variable')
        for text in value[name].values():
            require(isinstance(text, str) and not any(ch in text for ch in '\r\n\0'), 'Invalid raw environment value')
    backend = value['backend']
    for key in ('JWT_SECRET', 'ADMIN_USER', 'ADMIN_PASSWORD', 'ADMIN_EMAIL', 'UTILITIES_VAULT_MASTER_KEYS',
                'UTILITIES_VAULT_ACTIVE_KEY_ID', 'GOOGLE_CLIENT_SECRET', 'GOOGLE_CLIENT_ID',
                'EROS_CODEX_BRIDGE_TOKEN', 'EROS_MCP_ACCESS_TOKEN'):
        require(bool(backend.get(key)), 'Missing essential production setting: ' + key)
    require(all(backend[key] == value['codex-bridge'].get(key) for key in
                ('EROS_CODEX_BRIDGE_TOKEN', 'EROS_MCP_ACCESS_TOKEN')), 'Bridge identity differs')
    require(backend['GOOGLE_REDIRECT_URI'].startswith(APP + '/'), 'Unexpected Google callback')
    require(APP in backend['CORS_ORIGINS'].split(','), 'Production origin missing from CORS')
    require(backend['UTILITIES_VAULT_ACTIVE_KEY_ID'] in json.loads(backend['UTILITIES_VAULT_MASTER_KEYS']),
            'Active vault key unavailable')


def export_config():
    require(socket.gethostname() == 'srv1095953' and not sys.stdout.isatty(),
            'Run only through the private SSH stream on the source')
    value = {}
    for name, fields in FIELDS.items():
        env = read_container(name)
        if name == 'backend':
            require(env['PUBLIC_URL'] == APP and env['MINIO_PUBLIC_URL'] == MEDIA, 'Unexpected source identity')
        value[name] = {k: env[k] for k in fields if k in env}
    validate(value)
    json.dump(value, sys.stdout)


def private_file(path, data):
    require(path.parent.resolve() == path.parent and not path.is_symlink(), 'Unsafe target')
    fd, tmp = tempfile.mkstemp(dir=path.parent, prefix='.production-')
    try:
        with os.fdopen(fd, 'wb') as stream:
            stream.write(data)
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(tmp, path)
    finally:
        Path(tmp).unlink(missing_ok=True)


def read_env(path):
    require(path.resolve() == path and not path.stat().st_mode & 0o077, 'Unsafe validation environment')
    return dict(line.split('=', 1) for line in path.read_text().splitlines() if line)


def hold_eros():
    require(socket.gethostname() == 'srv2210725', 'Use destination host')
    path = LIVE / 'production/backend.env'
    current = read_env(path)
    require(current.get('EROS_ENABLED') in ('true', 'false'), 'Invalid Eros setting')
    require(path.stat().st_uid == 0, 'Production environment requires root ownership')
    original = path.read_bytes()
    lines = original.splitlines(keepends=True)
    indices = [i for i, line in enumerate(lines) if line.startswith(b'EROS_ENABLED=')]
    require(len(indices) == 1, 'Expected one Eros setting')
    i = indices[0]
    lines[i] = lines[i].replace(b'EROS_ENABLED=true', b'EROS_ENABLED=false', 1)
    updated = b''.join(lines)
    if original != updated:
        private_file(path, updated)
    require(path.read_bytes() == updated and read_env(path)['EROS_ENABLED'] == 'false', 'Could not hold Eros')
    print(json.dumps({'production_eros_enabled': False, 'other_settings_unchanged': True}))


def stage():
    require(socket.gethostname() == 'srv2210725' and not sys.stdin.isatty(), 'Use destination SSH pipe')
    raw = sys.stdin.buffer.read(1024 * 1024)
    require(len(raw) < 1024 * 1024, 'Unexpected input size')
    value = json.loads(raw)
    validate(value)
    target = LIVE / 'production'
    require(target.resolve() == target and BASE.resolve() == BASE, 'Unsafe configuration directory')
    target.mkdir(mode=0o700, exist_ok=True)
    require(target.stat().st_uid == 0 and not target.stat().st_mode & 0o077, 'Private directory required')
    configs = {name: read_env(LIVE / (name + '.env')) for name in
               ('backend', 'task-preview-worker', 'postgres', 'minio', 'redis', 'frontend')}
    backend = configs['backend']
    require(backend.get('TURNSTILE_SITE_KEY') and backend.get('TURNSTILE_SECRET_KEY')
            and backend.get('LOGIN_TURNSTILE_REQUIRED') == 'true', 'Restore Turnstile before staging')
    backend.update(value['backend'])
    # A migration refresh must preserve the feature state chosen on this host.
    existing_backend = target / 'backend.env'
    if existing_backend.exists():
        deployed = read_env(existing_backend).get('EROS_ENABLED')
        require(deployed in ('true', 'false'), 'Invalid staged Eros setting')
        backend['EROS_ENABLED'] = deployed
    backend.update(PUBLIC_URL=APP, MINIO_PUBLIC_URL=MEDIA, MEDIA_SOCKS5_PROXY='', KOMMO_OUTBOX_ENABLED='false',
                   EROS_CODEX_BRIDGE_URL='http://codex-bridge:8787', EROS_MCP_BASE_URL='http://backend:8081/mcp',
                   OFFLINE_SIGNER_ADDRESS='http://offline-signer:8200', OFFLINE_SIGNER_TOKEN_FILE='/run/clarin-offline-signer/token')
    worker = configs['task-preview-worker']
    for key in ('JWT_SECRET', 'ADMIN_USER', 'ADMIN_PASSWORD', 'ADMIN_EMAIL', 'PUBLIC_URL', 'MINIO_PUBLIC_URL'):
        worker[key] = backend[key]
    configs['codex-bridge'] = dict(value['codex-bridge'], PORT='8787', CODEX_HOME='/var/lib/codex',
                                   EROS_MCP_BASE_URL='http://backend:8081/mcp')
    configs['offline-signer'] = value['offline-signer']
    for name, settings in configs.items():
        lines = ''.join(k + '=' + v + '\n' for k, v in settings.items())
        private_file(target / (name + '.env'), lines.encode())
    print(json.dumps({'production_envs_staged': len(configs), 'backend_and_worker_admin_match': True}))


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action', choices=('export', 'stage', 'hold-eros'))
    action = parser.parse_args().action
    try:
        os.umask(0o077)
        require(os.geteuid() == 0, 'Root required')
        {'export': export_config, 'stage': stage, 'hold-eros': hold_eros}[action]()
    except Exception as error:
        print('Production configuration failed: ' + type(error).__name__, file=sys.stderr)
        sys.exit(1)
