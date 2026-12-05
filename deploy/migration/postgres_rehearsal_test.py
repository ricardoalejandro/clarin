#!/usr/bin/env python3
"""Regression tests for the backup transport, including incomplete transfers."""
import hashlib
import io
import json
import os
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch

import postgres_rehearsal as rehearsal
import postgres_continuity as continuity
from postgres_checks import normalize_inventory, object_references


class PrivateTransportTests(unittest.TestCase):
    def wire(self, archive=b'PGDMP-example', corrupt=False):
        inventory = b'[]'
        manifest = json.dumps({
            'archive_sha256': hashlib.sha256(archive).hexdigest(),
            'inventory_sha256': hashlib.sha256(inventory).hexdigest()
        }).encode()
        parts = (manifest, inventory, b'X'+archive[1:] if corrupt else archive)
        return b''.join(len(p).to_bytes(8,'big')+p for p in parts)

    def receive(self, directory, data, compressed=False):
        with patch.object(rehearsal, 'require_task'), \
             patch.object(rehearsal.sys, 'stdin', SimpleNamespace(buffer=io.BytesIO(data))), \
             patch.object(rehearsal.shutil, 'disk_usage', return_value=SimpleNamespace(free=20*1024**3)):
            rehearsal.receive(directory, compressed)

    def test_compressed_stream_validates_both_digests(self):
        with tempfile.TemporaryDirectory() as src:
            src=Path(src)
            archive=b'PGDMP-example' * 120
            inventory=b'[]'
            manifest={'archive_sha256':hashlib.sha256(archive).hexdigest(),
                      'archive_bytes':len(archive),'inventory_sha256':hashlib.sha256(inventory).hexdigest()}
            (src/'source.json').write_text(json.dumps(manifest))
            (src/'inventory.json').write_bytes(inventory)
            (src/'clarin.dump').write_bytes(archive)
            with patch.object(rehearsal,'require_task'):
                rehearsal.compress(src)
            parts=[(src/name).read_bytes() for name in rehearsal.ZSTD_FILES]
            for index in (None,0,3):
                data=parts.copy()
                if index==0:
                    data[0]=json.dumps({**manifest,'archive_sha256':'0'*64}).encode()
                if index==3:
                    data[3]=b'X'+data[3][1:]
                wire=b''.join(len(p).to_bytes(8,'big')+p for p in data)
                with self.subTest(corrupt=index), tempfile.TemporaryDirectory() as dst:
                    p=Path(dst)
                    if index is None:
                        self.receive(p,wire,True)
                        self.assertEqual((p/'clarin.dump').read_bytes(),archive)
                        self.assertTrue((p/'received-zstd.json').is_file())
                    else:
                        with self.assertRaises(RuntimeError):
                            self.receive(p,wire,True)
                        self.assertFalse((p/'received.json').exists())

    def test_verified_transfer_is_immutable(self):
        with tempfile.TemporaryDirectory() as temp:
            p=Path(temp)
            self.receive(p,self.wire())
            self.assertTrue(json.loads((p/'received.json').read_text())['digests_match'])
            self.assertEqual((p/'clarin.dump').read_bytes(),b'PGDMP-example')
            with self.assertRaisesRegex(RuntimeError,'already exists'):
                self.receive(p,self.wire(archive=b'different'))
            self.assertEqual((p/'clarin.dump').read_bytes(),b'PGDMP-example')

    def test_invalid_stream_is_never_accepted_for_restore(self):
        data=self.wire()
        for payload in (data[:-1], data+b'excess', self.wire(corrupt=True), b'', (2**50).to_bytes(8,'big')):
            with self.subTest(length=len(payload)), tempfile.TemporaryDirectory() as temp:
                p=Path(temp)
                with self.assertRaises(RuntimeError):
                    self.receive(p,payload)
                self.assertFalse((p/'received.json').exists())

    def test_retry_finishes_only_after_existing_prefix_matches(self):
        with tempfile.TemporaryDirectory() as temp:
            p=Path(temp)
            with self.assertRaisesRegex(RuntimeError,'truncated'):
                self.receive(p,self.wire()[:-2])
            self.receive(p,self.wire())
            self.assertTrue((p/'received.json').is_file())
            self.assertEqual((p/'clarin.dump').read_bytes(),b'PGDMP-example')


class CutoverProtectionTests(unittest.TestCase):
    def test_continuity_detects_requeued_sent_rows_and_repeated_peer_or_provider(self):
        sample=[['cut_outbound_count',8],['cut_campaign','c','completed',1,None],
                ['cut_recipient','r','c','peer','sent',200]]
        self.assertFalse(any(continuity.compare(sample,sample)[k] for k in continuity.ALERTS))
        changed=[['cut_outbound_count',10],['cut_campaign','c','running',4,None],
                 ['cut_recipient','r','c','peer','pending',None],
                 ['cut_recipient','s','c','peer','sent',222],['cut_recipient','t','c','peer','sent',223],
                 ['cut_outbound_duplicates','provider',2],['cut_webhook_duplicates','event',3]]
        report=continuity.compare(sample,changed)
        for name in ('tracked_sent_status_regressions','tracked_sent_timestamps_changed',
                     'additional_sends_to_previously_sent_peers','campaign_sent_counter_drift',
                     'completed_campaigns_reopened','new_outbound_duplicates'):
            self.assertEqual(report[name],1)
        self.assertEqual(report['new_webhook_duplicates'],2)
        self.assertEqual(report['outbound_rows_delta'],2)
        self.assertEqual(continuity.compare(sample,[['cut_outbound_count',0]])['tracked_sent_recipients_removed'],1)

    def test_vault_versions_are_covered_without_reading_wrapped_keys(self):
        pg=Mock()
        pg.query.return_value='[["historic",2]]'
        key='AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA='
        env={'UTILITIES_VAULT_ACTIVE_KEY_ID':'current','UTILITIES_VAULT_MASTER_KEYS':json.dumps({'current':key})}
        with self.assertRaisesRegex(ValueError,'coverage'):
            continuity.vault_coverage(pg,env)
        env['UTILITIES_VAULT_MASTER_KEYS']=json.dumps({'current':key,'historic':key})
        self.assertEqual(continuity.vault_coverage(pg,env),
                         {'vault_rows':2,'vault_required_versions':1,'vault_required_versions_covered':True,
                          'vault_active_key_configured':True})
        self.assertNotIn('wrapped_key',pg.query.call_args.args[0])

    def test_literal_array_normalization_preserves_values_order_and_predicate(self):
        source="CHECK (a = ANY ((ARRAY['ab'::character varying, 'b''b'::character varying])::text[]))"
        restored="CHECK (a = ANY (ARRAY[('ab'::character varying)::text, ('b''b'::character varying)::text]))"
        def canonical(predicate):
            return normalize_inventory([['constraint','public','t','c',predicate,True]])
        self.assertEqual(canonical(source),canonical(restored))
        for different in (restored.replace('ab','bb'),restored.replace('a =','b ='),
                          restored.replace('::text,','::name,'),restored.replace('ANY','ALL')):
            self.assertNotEqual(canonical(source),canonical(different))

    def test_object_fingerprints_follow_storage_bucket_routing(self):
        pg=Mock()
        rows=[('a/b/file',True,[20]),('a/_private/file',True,[12]),('a/../a/_private/file',False,None)]
        pg.query.return_value='\n'.join(json.dumps(row) for row in rows)
        actual=object_references(pg)
        for (key,active,sizes),bucket in zip(rows,('clarin-media','clarin-media-private','clarin-media-private')):
            tag=hashlib.sha256(bucket.encode()+b'\0'+key.encode()).hexdigest()
            self.assertEqual(actual[tag],{'active':active,'sizes':sizes or []})

    def test_final_snapshot_rejects_any_consumer_even_if_no_sql_connection(self):
        pg=Mock()
        with patch.object(rehearsal,'docker',return_value='clarin-postgres\nclarin-backend'):
            with self.assertRaisesRegex(RuntimeError,'workers still active'):
                rehearsal.source_writers_stopped(pg)
        pg.query.assert_not_called()

    def test_final_snapshot_checks_unexpected_clients_after_stopping_services(self):
        pg=Mock()
        with patch.object(rehearsal,'docker',return_value='clarin-postgres\nclarin-redis\nclarin-minio'):
            pg.query.return_value='2'
            with self.assertRaisesRegex(RuntimeError,'connections remain'):
                rehearsal.source_writers_stopped(pg)
            pg.query.return_value='0'
            rehearsal.source_writers_stopped(pg)


if __name__=='__main__':
    os.umask(0o077)
    unittest.main()
