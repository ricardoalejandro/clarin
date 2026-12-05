"""Synthetic integrity and retry checks. Run only on the new VPS."""
import argparse
import contextlib
import datetime
import hashlib
import io
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
from botocore.exceptions import ClientError
import media_sync as m


T = datetime.datetime(2026,1,1,tzinfo=datetime.timezone.utc)
B = m.BUCKETS[1]
KEY = "synthetic/private/file"


class Fake:
    def __init__(self):
        self.objects={}
        self.parts={}

    def get_paginator(self,name):
        if name=="list_multipart_uploads":
            return argparse.Namespace(paginate=lambda Bucket:[self.list_multipart_uploads(Bucket)])
        raise AssertionError("unexpected paginator")

    def list_multipart_uploads(self,Bucket,MaxUploads=None):
        return {"Uploads":self.parts.get(Bucket,[])}

    def abort_multipart_upload(self,Bucket,Key,UploadId):
        self.parts[Bucket].remove({"Key":Key,"UploadId":UploadId})

    def head_object(self,Bucket,Key):
        if (Bucket,Key) not in self.objects:
            raise ClientError({"Error":{"Code":"NoSuchKey"}},"head")
        data,params=self.objects[Bucket,Key]
        return {"ContentLength":len(data),"ETag":'"multipart-2"',"LastModified":T,**params}

    def get_object(self,Bucket,Key):
        h=self.head_object(Bucket,Key)
        data=self.objects[Bucket,Key][0]
        h["Body"]=argparse.Namespace(iter_chunks=lambda s:[data],close=lambda:None)
        return h

    def get_object_tagging(self,**kw):
        return {"TagSet":[]}

    def upload_fileobj(self,body,b,k,ExtraArgs,Config):
        self.objects[b,k]=(body.read(),ExtraArgs)


class MediaIntegrity(unittest.TestCase):
    def setUp(self):
        temporary=tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root=Path(temporary.name)
        p=patch.object(m,"ROOT",self.root);p.start();self.addCleanup(p.stop)
        self.db=m.open_state();self.addCleanup(self.db.close)
        self.s=Fake()

    def frame(self,data,digest=None):
        wire=io.BytesIO()
        m.frame(wire,[B,KEY,['"source-4"',len(data),int(T.timestamp())],[{'ContentType':'application/test','Metadata':{'k':'v'}},[]]])
        wire.write(data);wire.write(digest if digest is not None else hashlib.sha256(data).digest());m.frame(wire,None)
        wire.seek(0)
        return wire

    def receive(self,wire):
        pos=wire.tell()
        header=m.read_header(wire)
        wire.seek(pos)
        with patch.object(m.sys,"stdin",argparse.Namespace(buffer=wire)),contextlib.redirect_stdout(io.StringIO()):
            m.receive(self.s,self.db,{(B,KEY):(header[2],None)})

    def test_multipart_etag_does_not_replace_full_hash_and_checkpoint(self):
        data=b"synthetic content"
        self.receive(self.frame(data))
        sha,metadata=self.db.execute("SELECT sha,meta FROM receipts").fetchone()
        self.assertEqual(sha,hashlib.sha256(data).hexdigest())
        self.assertEqual(self.s.objects[B,KEY][1]['Metadata'],{'k':'v'})
        self.assertEqual(self.db.execute("SELECT count(*) FROM pending").fetchone(),(0,))

    def test_wrong_source_digest_or_interrupted_stream_writes_no_object(self):
        for wire in (self.frame(b"xx",b"x"*32),io.BytesIO(self.frame(b"xx").getvalue()[:-40])):
            with self.assertRaises(RuntimeError): self.receive(wire)
            self.assertFalse(self.s.objects)
            self.assertEqual(self.db.execute("SELECT count(*) FROM receipts").fetchone(),(0,))

    def test_unknown_destination_never_overwritten(self):
        self.s.objects[B,KEY]=(b"original",{})
        with self.assertRaisesRegex(RuntimeError,"unowned"):
            self.receive(self.frame(b"replacement"))
        self.assertEqual(self.s.objects[B,KEY][0],b"original")

    def test_retry_after_put_and_before_receipt(self):
        data=b"the pending upload"
        self.receive(self.frame(data))
        self.db.execute("DELETE FROM receipts")
        self.db.execute("INSERT INTO pending VALUES(?,?,?)",(B,KEY,hashlib.sha256(data).hexdigest()))
        self.db.commit()
        self.receive(self.frame(data))
        self.assertEqual(self.db.execute("SELECT count(*) FROM receipts").fetchone(),(1,))

    def test_final_manifest_rejects_stale_and_unknown_objects(self):
        sig=['"e"',4,1]
        self.db.execute("INSERT INTO receipts VALUES(?,?,?,?,?,?)",(B,KEY,"s","m","x",m.checkpoint_sig(sig)))
        self.db.commit()
        src=argparse.Namespace(buffer=io.BytesIO(b'[]'))
        with patch.object(m.sys,"stdin",src),patch.object(m,"entries",return_value=[(B,KEY,sig)]):
            with self.assertRaisesRegex(RuntimeError,"absent_from_final"):
                m.plan(self.s,self.db,True,0)

    def test_cleanup_only_aborts_multipart_tracked_in_the_staging_ledger(self):
        self.s.parts[B]=[{"Key":KEY,"UploadId":"staging-synthetic"}]
        def trial():
            with patch.object(m.sys,"stdin",argparse.Namespace(buffer=io.BytesIO(b"[]"))), \
                 patch.object(m.sys,"stdout",argparse.Namespace(buffer=io.BytesIO())), \
                 patch.object(m,"entries",return_value=[]):
                m.plan(self.s,self.db,False,0)
        with self.assertRaisesRegex(RuntimeError,"unowned_multipart"):
            trial()
        self.assertEqual(len(self.s.parts[B]),1)
        self.db.execute("INSERT INTO pending VALUES(?,?,?)",(B,KEY,"sha"))
        self.db.commit()
        trial()
        self.assertEqual(self.s.parts[B],[])

    def test_final_handoff_contains_frozen_digest_and_only_aggregate_results(self):
        data=b"verified"
        self.receive(self.frame(data))
        sig=['"source-4"',len(data),int(T.timestamp())]
        meta,dsig=self.db.execute("SELECT meta,dst FROM receipts").fetchone()
        primary=m.BUCKETS[0]
        self.s.objects[primary,KEY]=self.s.objects[B,KEY]
        self.db.execute("INSERT INTO receipts SELECT ?,k,src,meta,sha,dst FROM receipts WHERE b=?",
                        (primary,B))
        self.db.commit()
        frozen=m.compact([[b,KEY,sig,meta] for b in m.BUCKETS])
        rows=[(b,KEY,json.loads(dsig)) for b in m.BUCKETS]
        with patch.object(m.sys,"stdin",argparse.Namespace(buffer=io.BytesIO(frozen))), \
             patch.object(m.sys,"stdout",argparse.Namespace(buffer=io.BytesIO())), \
             patch.object(m,"entries",return_value=rows):
            m.plan(self.s,self.db,True,0)
        result=json.loads((self.root/"ready-for-handoff.json").read_bytes())
        self.assertEqual(result["inventory_sha256"],hashlib.sha256(frozen).hexdigest())
        self.assertEqual([result[k] for k in ("objects","bytes","remaining","stale_in_staging")],
                         [2,len(data)*2,0,0])
        self.assertNotIn(KEY,str(result))

    def test_rehearsal_can_close_verified_delta_without_authorizing_handoff(self):
        self.receive(self.frame(b"live"))
        src,meta,dst=self.db.execute("SELECT src,meta,dst FROM receipts").fetchone()
        data=m.compact([[B,KEY,json.loads(src),meta]])
        (self.root/"rehearsal-inventory.json").write_bytes(data)
        (self.root/"rehearsal-scan.json").write_bytes(m.compact({
            "live_source":True,"inventory_sha256":hashlib.sha256(data).hexdigest(),"remaining":1}))
        with patch.object(m,"entries",return_value=[(B,KEY,json.loads(dst))]), \
             contextlib.redirect_stdout(io.StringIO()):
            m.reconcile_rehearsal(self.s,self.db)
        result=json.loads((self.root/"rehearsal-check.json").read_bytes())
        self.assertEqual((result["delta_verified"],result["remaining"]),(1,0))
        self.assertFalse((self.root/"ready-for-handoff.json").exists())
        with patch.object(m,"entries",return_value=[]),self.assertRaisesRegex(RuntimeError,"inventory"):
            m.reconcile_rehearsal(self.s,self.db)


if __name__=="__main__":
    unittest.main()
