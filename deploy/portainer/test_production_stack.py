import json
import hashlib
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

from production_stack import is_production, render, verify_final_data


class ProductionStackTests(unittest.TestCase):
    def test_first_deploy_requires_final_postgres_redis_and_exact_media_inventory(self):
        with TemporaryDirectory() as temp:
            root = Path(temp)
            pg = root / 'postgres/final123'
            pg.mkdir(parents=True)
            (pg / 'restore.json').write_text(json.dumps({'verified': True, 'final_candidate': True,
                'bootstrap_identity_matches': True, 'volume': 'clarin_migration_postgres_data'}))
            (root / 'redis-final').mkdir()
            (root / 'redis-final/dump.rdb').write_bytes(b'fixture')
            (root / 'redis-final/aof-check.json').write_text(json.dumps({'aof_restart_verified': True,
                'values_and_expiry_times_match': True, 'volume': 'clarin_migration_redis_data',
                'snapshot_sha256': hashlib.sha256(b'fixture').hexdigest()}))
            media = root / 'media'
            media.mkdir()
            (media / 'frozen-inventory.json').write_bytes(b'[]')
            (media / 'ready-for-handoff.json').write_text(json.dumps({'objects': 1, 'bytes': 1,
                'remaining': 0, 'stale_in_staging': 0, 'inventory_sha256': hashlib.sha256(b'[]').hexdigest()}))
            verify_final_data(root)
            (media / 'frozen-inventory.json').write_bytes(b'[[]]')
            with self.assertRaisesRegex(ValueError, 'inventory'):
                verify_final_data(root)
            (pg / 'restore.json').write_text('{}')
            with self.assertRaisesRegex(ValueError, 'PostgreSQL'):
                verify_final_data(root)

    def test_promotion_uses_preexisting_volumes_and_preserves_sandbox(self):
        before = json.loads(Path(__file__).with_name('compose.json').read_text())
        after = render(before)
        self.assertFalse(is_production(before))
        self.assertTrue(is_production(after))
        for name in ('postgres_data', 'redis_data', 'minio_data', 'whatsapp_sessions'):
            self.assertEqual(after['volumes'][name], {'external': True, 'name': 'clarin_migration_' + name})
        self.assertNotEqual(before['volumes']['mcp_file_socket']['name'], after['volumes']['mcp_file_socket']['name'])
        for name, service in after['services'].items():
            self.assertEqual(service['cgroup_parent'],'clarinvalidation-production.slice')
            if name == 'mcp-file-egress':
                self.assertNotIn('env_file', service)
            else:
                self.assertTrue(service['env_file'][0]['path'].startswith('/etc/clarin/validation/production/'))

    def test_signer_key_and_codex_session_stay_outside_the_backend(self):
        data = render(json.loads(Path(__file__).with_name('compose.json').read_text()))
        services = data['services']
        backend_binds = [m for m in services['backend']['volumes'] if isinstance(m, dict)]
        self.assertTrue(all(m['read_only'] for m in backend_binds))
        self.assertTrue(all('signer-data' not in m['source'] for m in backend_binds))
        self.assertEqual(services['codex-bridge']['volumes'], ['codex_home:/var/lib/codex'])
        self.assertEqual(services['offline-signer']['networks'], ['clarin-internal'])
        self.assertNotIn('ports', services['offline-signer'])

    def test_postgres_memory_is_scoped_to_production(self):
        validation = json.loads(Path(__file__).with_name('compose.json').read_text())
        production = render(validation)
        self.assertEqual(validation['services']['postgres']['mem_limit'], '512m')
        self.assertNotIn('memswap_limit', validation['services']['postgres'])
        self.assertEqual(production['services']['postgres']['mem_limit'], '1g')
        self.assertEqual(production['services']['postgres']['memswap_limit'], '1536m')
        for name, service in validation['services'].items():
            if name != 'postgres':
                for key in ('mem_limit', 'memswap_limit'):
                    self.assertEqual(production['services'][name].get(key), service.get(key))


if __name__ == '__main__':
    unittest.main()
