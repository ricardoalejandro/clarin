"""Read one historical CRM attachment through the production MinIO service identity."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import socket
import sqlite3
import sys
from urllib.parse import unquote, urlsplit

import boto3
from botocore.config import Config
from media_sync import docker
from postgres_rehearsal import PG


BASE = Path('/root/deploy/clarin/migrate-20261130')
PREFIX = '/api/media/file/'


def check(ok):
    if not ok:
        raise ValueError('historical_attachment_check')


def main(catalog):
    check(socket.gethostname() == 'srv2210725' and os.geteuid() == 0)
    check(catalog.resolve() == catalog and catalog.parent.parent == BASE / 'postgres'
          and catalog.name == 'object-references.json' and catalog.parent.name.startswith('final'))
    refs = json.loads(catalog.read_bytes())
    archived = json.loads((catalog.parent / 'restore.json').read_bytes())
    check(archived['final_candidate'] and archived['verified'])
    backend, pg, storage = json.loads(docker('inspect', 'clarin-validation-backend', 'clarin-validation-postgres',
                                             'clarin-validation-minio'))
    check(all(v['State']['Running'] for v in (backend, pg, storage)))
    for service, volume in [(pg, 'postgres_data'), (storage, 'minio_data')]:
        check(any(m.get('Type') == 'volume' and m.get('Name') == 'clarin_migration_' + volume
                  for m in service['Mounts']))
    env = dict(s.split('=', 1) for s in backend['Config']['Env'] if '=' in s)
    endpoint = urlsplit('http://' + env['MINIO_ENDPOINT'])
    check(endpoint.hostname == 'minio' and endpoint.port == 9000 and env['MINIO_USE_SSL'] == 'false')
    networks = storage['NetworkSettings']['Networks']
    peers = [networks[n]['IPAddress'] for n in backend['NetworkSettings']['Networks'].keys() & networks.keys()
             if n != 'clarin-proxy' and endpoint.hostname in (networks[n].get('Aliases') or [])]
    check(len(set(peers)) == 1 and peers[0] and env['MINIO_BUCKET'] == 'clarin-media')
    client = boto3.client('s3', endpoint_url='http://' + peers[0] + ':9000', region_name='us-east-1',
                          aws_access_key_id=env['MINIO_ACCESS_KEY'], aws_secret_access_key=env['MINIO_SECRET_KEY'],
                          config=Config(signature_version='s3v4', connect_timeout=5, read_timeout=10,
                                        retries={'max_attempts': 1}, s3={'addressing_style': 'path'}))
    # The sampled rows contain an object reference and its tenant boundary only. The query
    # completes and disconnects before the object is opened. No coordinates leave this host.
    rows = PG(pg['Name'].lstrip('/'), 'clarin_attachment_acceptance').query("""
        BEGIN READ ONLY;
        SET LOCAL statement_timeout='8s';
        SELECT json_build_array(account_id,media_url) FROM messages
        WHERE timestamp < now() - interval '1 day' AND media_url LIKE '/api/media/file/%'
        LIMIT 400;
        ROLLBACK;
    """, timeout=15)
    with sqlite3.connect((BASE / 'media/verified.sqlite').as_uri() + '?mode=ro', uri=True) as ledger:
        for line in rows.splitlines():
            account, url = json.loads(line)
            key = unquote(urlsplit(url).path[len(PREFIX):])
            if not key.startswith(account + '/') or key.split('/')[1] == '_private':
                continue
            evidence = refs.get(hashlib.sha256(b'clarin-media\0' + key.encode()).hexdigest())
            if not evidence or not evidence['active']:
                continue
            row = ledger.execute("SELECT sha, json_extract(src,'$[1]') FROM receipts WHERE b=? AND k=?",
                                 ('clarin-media', key)).fetchone()
            if not row or not 0 < row[1] <= 4 * 1024**2 or evidence['sizes'] and row[1] not in evidence['sizes']:
                continue
            obj = client.get_object(Bucket='clarin-media', Key=key)
            try:
                check(obj['ContentLength'] == row[1])
                h = hashlib.sha256()
                size = 0
                for block in obj['Body'].iter_chunks(256 * 1024):
                    h.update(block)
                    size += len(block)
                check(size == row[1] and h.hexdigest() == row[0])
            finally:
                obj['Body'].close()
            result = {'historical_message_attachment': True, 'active_restored_catalog': True,
                      'backend_service_credentials': True, 'content_sha256_and_size_match': True}
            print(json.dumps(result))
            return
    raise ValueError('historical_active_sample_unavailable')


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('catalog', type=Path)
    try:
        main(parser.parse_args().catalog)
    except Exception as exc:
        print('Historical attachment verification failed (' + type(exc).__name__ + ')', file=sys.stderr)
        raise SystemExit(1)
