"""Run on each VPS under the migration CPU guard. Binary output is for the SSH relay only."""
import argparse
import datetime
import fcntl
import hashlib
import json
import os
from pathlib import Path
import socket
import sqlite3
import struct
import subprocess
import sys
import tempfile
import time
from urllib.parse import urlencode

import boto3
from boto3.s3.transfer import TransferConfig
from botocore.config import Config
from botocore.exceptions import ClientError


BUCKETS = ("clarin-media", "clarin-media-private")
NEW = "srv2210725"
OLD = "srv1095953"
ROOT = Path("/root/deploy/clarin/migrate-20261130/media")
HEADERS = ("ContentType", "ContentEncoding", "ContentDisposition", "ContentLanguage",
           "CacheControl", "Expires", "WebsiteRedirectLocation", "Metadata")
CHUNK = 512 * 1024
TRANSFER_BYTES_PER_SECOND = 4 * 1024 * 1024


class MigrationError(RuntimeError):
    """Only fixed local error codes may cross the SSH control channel."""


def require(ok, message):
    if not ok:
        raise MigrationError(message)


def compact(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":")).encode()


def docker(*args):
    return subprocess.check_output(["docker", *args], stderr=subprocess.DEVNULL, timeout=10)


def check_server_quota(pid, limit):
    # The MinIO server executes S3 I/O separately from the guarded SSH worker.
    parts = Path(f"/proc/{int(pid)}/cgroup").read_text().splitlines()
    lines = [s[3:] for s in parts if s.startswith("0::/")]
    require(len(lines) == 1, "server_cgroup_missing")
    root = Path("/sys/fs/cgroup")
    group = (root / lines[0].lstrip("/")).resolve()
    require(root in group.parents, "unexpected_server_cgroup")
    while group != root:
        setting = group / "cpu.max"
        if setting.is_file():
            cap, period = setting.read_text().split()
            if cap != "max" and 0 < int(cap) / int(period) <= limit + 0.00001:
                return
        group = group.parent
    raise MigrationError("server_cpu_limit_not_enforced")


def client(source):
    require(os.getuid() == 0 and socket.gethostname().split(".")[0] == (OLD if source else NEW), "unexpected_host")
    name = "clarin-minio" if source else "clarin-migration-minio"
    c = json.loads(docker("inspect", name))[0]
    check_server_quota(c["State"]["Pid"], 0.60 if source else 0.40)
    if source:
        app = json.loads(docker("inspect", "clarin-backend"))[0]
        vals = dict(i.split("=", 1) for i in app["Config"]["Env"] if "=" in i)
        require(vals.get("MINIO_BUCKET", BUCKETS[0]) == BUCKETS[0], "unexpected_application_bucket")
    else:
        require(c["Config"]["Labels"].get("io.clarin.migration.media") == "20261130"
                and c["Config"]["Labels"].get("traefik.enable")=="false"
                and set(c["NetworkSettings"]["Networks"]) == {"clarin-migration-media"}
                and not c["HostConfig"].get("PortBindings")
                and not any(c["NetworkSettings"].get("Ports",{}).values())
                and c["HostConfig"]["CgroupParent"] == "clarinbuild.slice"
                and any(m.get("Name") == "clarin_migration_minio_data" and m["Destination"] == "/data"
                        for m in c["Mounts"]), "staging_identity")
        require(json.loads(docker("network", "inspect", "clarin-migration-media"))[0]["Internal"], "staging_network")
    env = dict(i.split("=", 1) for i in c["Config"]["Env"] if "=" in i)
    ip = next(v["IPAddress"] for v in c["NetworkSettings"]["Networks"].values() if v.get("IPAddress"))
    return boto3.client("s3", endpoint_url=f"http://{ip}:9000", region_name="us-east-1",
                        aws_access_key_id=env["MINIO_ROOT_USER"], aws_secret_access_key=env["MINIO_ROOT_PASSWORD"],
                        config=Config(signature_version="s3v4", connect_timeout=10, read_timeout=120,
                                      retries={"max_attempts": 2, "mode": "standard"},
                                      s3={"addressing_style": "path"}))


def absent(e):
    return e.response["Error"]["Code"] in ("404", "NotFound", "NoSuchKey", "NoSuchBucket")


def buckets(s3, create_missing):
    verified={}
    for b in BUCKETS:
        try:
            s3.head_bucket(Bucket=b)
        except ClientError as e:
            if not create_missing or not absent(e):
                raise
            s3.create_bucket(Bucket=b)
        version=s3.get_bucket_versioning(Bucket=b)
        require(not version.get("Status") and not version.get("MFADelete"), "unsupported_bucket_versions")
        settings={"versioning":None,"mfa_delete":None}
        checks = (("get_bucket_policy", "NoSuchBucketPolicy"), ("get_bucket_cors", "NoSuchCORSConfiguration"),
                  ("get_bucket_lifecycle_configuration", "NoSuchLifecycleConfiguration"),
                  ("get_bucket_encryption", "ServerSideEncryptionConfigurationNotFoundError"),
                  ("get_object_lock_configuration", "ObjectLockConfigurationNotFoundError"),
                  ("get_bucket_replication", "ReplicationConfigurationNotFoundError"),
                  ("get_bucket_tagging", "NoSuchTagSet"))
        for method, allowed in checks:
            try:
                getattr(s3, method)(Bucket=b)
            except ClientError as e:
                if e.response["Error"]["Code"] == allowed:
                    settings[method]=None
                    continue
                raise
            raise MigrationError("unexpected_bucket_configuration_" + method)
        verified[b]=settings
    return verified


def identity(obj):
    return [obj["ETag"], obj.get("Size", obj.get("ContentLength")), int(obj["LastModified"].timestamp())]


def metadata(s3, b, key, obj):
    require(not obj.get("ServerSideEncryption") and not obj.get("SSECustomerAlgorithm")
            and obj.get("StorageClass", "STANDARD") == "STANDARD", "unsupported_storage_class_or_encryption")
    attrs = {h: obj[h] for h in HEADERS if h in obj}
    if "Expires" in attrs:
        attrs["Expires"] = attrs["Expires"].isoformat()
    tags = s3.get_object_tagging(Bucket=b, Key=key)["TagSet"]
    return [attrs, sorted((t["Key"], t["Value"]) for t in tags)]


def entries(s3):
    for b in BUCKETS:
        for page in s3.get_paginator("list_objects_v2").paginate(Bucket=b):
            for obj in page.get("Contents", []):
                yield b, obj["Key"], identity(obj)


def inventory(s3, final):
    records = []
    for b, key, sig in entries(s3):
        meta = None
        if final:
            h = s3.head_object(Bucket=b, Key=key, IfMatch=sig[0])
            require(identity(h) == sig, "source_changed_during_inventory")
            meta = hashlib.sha256(compact(metadata(s3, b, key, h))).hexdigest()
        records.append([b, key, sig, meta])
    sys.stdout.buffer.write(compact(records))


def open_state():
    ROOT.mkdir(mode=0o700, exist_ok=True)
    require(ROOT.resolve() == ROOT and ROOT.stat().st_uid == 0 and ROOT.stat().st_mode & 0o077 == 0, "private_state")
    path = ROOT / "verified.sqlite"
    require(not path.is_symlink(), "unsafe_checkpoint")
    db = sqlite3.connect(path)
    db.execute("PRAGMA journal_mode=WAL")
    db.execute("PRAGMA synchronous=FULL")
    db.executescript("""
        CREATE TABLE IF NOT EXISTS receipts(b TEXT,k TEXT,src TEXT,meta TEXT,sha TEXT,dst TEXT,
          PRIMARY KEY(b,k));
        CREATE TABLE IF NOT EXISTS pending(b TEXT,k TEXT,sha TEXT,PRIMARY KEY(b,k));
    """)
    return db


def checkpoint_sig(sig):
    return compact(sig).decode()


def plan(s3, db, final, limit, rehearse=False, source_seconds=0.0):
    started=time.monotonic()
    ready = ROOT / "ready-for-handoff.json"
    ready.unlink(missing_ok=True)
    data = sys.stdin.buffer.read(128 * 1024 * 1024 + 1)
    require(len(data) <= 128 * 1024 * 1024, "inventory_too_large")
    records = json.loads(data)
    dest = {(b, k): sig for b, k, sig in entries(s3)}
    receipted = {(b, k): (src, meta, sha, dst) for b, k, src, meta, sha, dst in
                 db.execute("SELECT b,k,src,meta,sha,dst FROM receipts")}
    pending = {(b, k) for b, k in db.execute("SELECT b,k FROM pending")}
    aborted = 0
    for b in BUCKETS:
        staged = [u for page in s3.get_paginator("list_multipart_uploads").paginate(Bucket=b)
                  for u in page.get("Uploads",[])]
        for u in staged:
            require((b,u["Key"]) in pending, "unowned_multipart_in_staging")
            s3.abort_multipart_upload(Bucket=b,Key=u["Key"],UploadId=u["UploadId"])
            aborted += 1
        if staged:
            require(not s3.list_multipart_uploads(Bucket=b,MaxUploads=1).get("Uploads"),
                    "staging_multipart_cleanup_incomplete")
    keys = {(b, k) for b, k, _, _ in records}
    require(len(keys) == len(records) and all(b in BUCKETS for b, _ in keys), "invalid_source_inventory")
    require(set(dest) <= set(receipted) | pending, "unowned_destination_object")
    stale = set(dest) - keys
    # A removed source record is never published from staging by accident.
    # It needs an explicit review against the frozen manifest before cutover.
    require(not final or not stale, "review_staged_objects_absent_from_final_source")
    require(not final or {b for b,_ in keys} == set(BUCKETS), "unexpected_empty_source_bucket")
    work = []
    for b, k, src, meta in records:
        prior = receipted.get((b,k))
        d = dest.get((b,k))
        if prior and d and (b,k) not in pending:
            require(prior[3] == checkpoint_sig(d), "unexpected_staged_object_change")
            if prior[0] == checkpoint_sig(src) and (not (final or rehearse) or prior[1] == meta):
                if final or rehearse:
                    head = s3.head_object(Bucket=b, Key=k)
                    require(hashlib.sha256(compact(metadata(s3,b,k,head))).hexdigest() == meta,
                            "staged_metadata_differs")
                continue
        work.append([b,k,src,meta])
    name = "frozen-inventory.json" if final else ("rehearsal-inventory.json" if rehearse else "precopy-inventory.json")
    manifest = ROOT / name
    tmp = manifest.with_suffix(".tmp")
    with tmp.open("wb") as f:
        f.write(data)
    tmp.replace(manifest)
    result = {"objects": len(keys), "bytes": sum(r[2][1] for r in records), "remaining":len(work),
              "stale_in_staging":len(stale),"aborted_staging_multipart":aborted,
              "work": work[:limit] if limit else work}
    if not final and not rehearse:
        audit={k:v for k,v in result.items() if k!="work"}
        audit["inventory_sha256"]=hashlib.sha256(data).hexdigest()
        audit["compared_utc"]=datetime.datetime.now(datetime.timezone.utc).isoformat()
        target=ROOT/"precopy-list-check.json"
        temp=target.with_suffix(".tmp")
        temp.write_bytes(compact(audit))
        temp.replace(target)
    transfer = ROOT / "requested-objects.json"
    temp = transfer.with_suffix(".tmp")
    temp.write_bytes(compact(result["work"]))
    temp.replace(transfer)
    if final and not work:
        require(not pending and len(dest)==len(keys),"unverified_object_at_handoff")
        audit = {"inventory_sha256": hashlib.sha256(data).hexdigest(),
                 "remaining":0,"stale_in_staging":0,
                 "volume": "clarin_migration_minio_data", "objects":len(dest), "bytes":result["bytes"],
                 "verified_utc":datetime.datetime.now(datetime.timezone.utc).isoformat()}
        tmp = ready.with_suffix(".tmp")
        tmp.write_bytes(compact(audit))
        tmp.replace(ready)
    if rehearse:
        receipt=ROOT/"rehearsal-check.json"
        receipt.unlink(missing_ok=True)
        elapsed=round(time.monotonic()-started,1)
        audit={"live_source":True,"objects":len(keys),"bytes":result["bytes"],
               "remaining":len(work),"stale_in_staging":len(stale),"pending_verification":len(pending),
               "aborted_staging_multipart":aborted,"inventory_sha256":hashlib.sha256(data).hexdigest(),
               "source_inventory_seconds":source_seconds,"destination_comparison_seconds":elapsed,
               "scan_seconds":round(source_seconds+elapsed,1),
               "verified_utc":datetime.datetime.now(datetime.timezone.utc).isoformat()}
        scan=ROOT/"rehearsal-scan.json"
        tmp=scan.with_suffix(".tmp")
        tmp.write_bytes(compact(audit))
        tmp.replace(scan)
        if not work and not stale:
            require(not pending and len(dest)==len(keys),"unverified_object_at_rehearsal")
            tmp=receipt.with_suffix(".tmp")
            tmp.write_bytes(compact(audit))
            tmp.replace(receipt)
    sys.stdout.buffer.write(compact(result))


def reconcile_rehearsal(s3,db):
    # The preceding full metadata scan checked identical objects. Any delta
    # got the same streaming SHA-256 and metadata verification as the precopy.
    # Live traffic can continue; this receipt never authorizes production use.
    raw=(ROOT/"rehearsal-inventory.json").read_bytes()
    scan=json.loads((ROOT/"rehearsal-scan.json").read_bytes())
    require(scan["live_source"] and scan["inventory_sha256"]==hashlib.sha256(raw).hexdigest(),
            "rehearsal_snapshot_mismatch")
    rows=json.loads(raw)
    expected={(b,k):(checkpoint_sig(sig),meta) for b,k,sig,meta in rows}
    dst={(b,k):checkpoint_sig(sig) for b,k,sig in entries(s3)}
    proven={(b,k):(src,meta,recorded) for b,k,src,meta,recorded in
            db.execute("SELECT b,k,src,meta,dst FROM receipts")}
    require(len(expected)==len(rows) and set(expected)==set(dst)==set(proven)
            and not db.execute("SELECT 1 FROM pending LIMIT 1").fetchone(),"rehearsal_inventory_or_pending")
    require(all(meta and proven[key]==(sig,meta,dst[key]) for key,(sig,meta) in expected.items()),
            "rehearsal_receipt_differs")
    audit=dict(scan,delta_verified=scan["remaining"],remaining=0,stale_in_staging=0,pending_verification=0,
               reconciled_utc=datetime.datetime.now(datetime.timezone.utc).isoformat())
    target=ROOT/"rehearsal-check.json"
    temp=target.with_suffix(".tmp")
    temp.write_bytes(compact(audit))
    temp.replace(target)
    print(json.dumps(audit))


def frame(stream, value):
    data = compact(value)
    require(len(data) <= 1024*1024, "header_size")
    stream.write(struct.pack("!I", len(data)))
    stream.write(data)


def exact(stream, n):
    data = stream.read(n)
    require(len(data) == n, "incomplete_stream_retry")
    return data


def read_header(stream):
    length = struct.unpack("!I", exact(stream,4))[0]
    require(0 < length <= 1024*1024, "header_size")
    return json.loads(exact(stream,length))


def send(s3):
    rows = json.load(sys.stdin)
    output = sys.stdout.buffer
    next_chunk = time.monotonic()
    for b, k, sig, meta in rows:
        require(b in BUCKETS and isinstance(k,str), "source_request")
        obj = s3.get_object(Bucket=b,Key=k,IfMatch=sig[0])
        try:
            require(identity(obj) == sig, "source_changed_retry")
            attrs = metadata(s3,b,k,obj)
            require(not meta or hashlib.sha256(compact(attrs)).hexdigest()==meta, "source_metadata_changed")
            frame(output,[b,k,sig,attrs])
            digest = hashlib.sha256()
            size = 0
            for chunk in obj["Body"].iter_chunks(CHUNK):
                size += len(chunk)
                require(size <= sig[1],"source_size_overrun")
                digest.update(chunk)
                # Bound both per-session SSH encryption processes and bursty reads
                # outside the migration slice. Accumulated idle time buys no burst.
                delay = next_chunk-time.monotonic()
                if delay > 0:
                    time.sleep(delay)
                output.write(chunk)
                next_chunk = max(time.monotonic(),next_chunk) + len(chunk)/TRANSFER_BYTES_PER_SECOND
            require(size == sig[1], "source_incomplete")
            output.write(digest.digest())
        finally:
            obj["Body"].close()
    frame(output,None)
    output.flush()


def verify_object(s3,b,k,size,attrs,digest):
    result = s3.get_object(Bucket=b,Key=k)
    d = hashlib.sha256()
    try:
        require(result["ContentLength"] == size and compact(metadata(s3,b,k,result)) == compact(attrs),
                "destination_metadata_or_size_differs")
        for chunk in result["Body"].iter_chunks(CHUNK):
            d.update(chunk)
    finally:
        result["Body"].close()
    require(d.hexdigest()==digest,"destination_content_differs")
    return identity(result)


def receive(s3,db,expected):
    stream = sys.stdin.buffer
    completed = byte_count = 0
    while True:
        header = read_header(stream)
        if header is None:
            require(stream.read(1) == b"", "unexpected_trailing_data")
            break
        b,k,sig,attrs = header
        require(b in BUCKETS and isinstance(k,str) and 0 <= sig[1] <= 5*1024**4, "destination_request")
        planned=expected.pop((b,k),None)
        require(planned is not None and sig==planned[0] and
                (not planned[1] or hashlib.sha256(compact(attrs)).hexdigest()==planned[1]),
                "object_outside_the_selected_source_manifest")
        remain = sig[1]
        with tempfile.TemporaryFile(dir=ROOT) as body:
            d = hashlib.sha256()
            while remain:
                blk = exact(stream,min(CHUNK,remain))
                d.update(blk)
                body.write(blk)
                remain -= len(blk)
            require(d.digest() == exact(stream,32), "stream_checksum_mismatch")
            try: current = identity(s3.head_object(Bucket=b,Key=k))
            except ClientError as e:
                if not absent(e): raise
                current = None
            resumed = False
            if current:
                old = db.execute("SELECT dst FROM receipts WHERE b=? AND k=?",(b,k)).fetchone()
                if old != (checkpoint_sig(current),):
                    pending = db.execute("SELECT sha FROM pending WHERE b=? AND k=?",(b,k)).fetchone()
                    require(pending == (d.hexdigest(),), "unowned_or_divergent_destination")
                    dsig=verify_object(s3,b,k,sig[1],attrs,d.hexdigest())
                    resumed = True
            if not resumed:
                db.execute("INSERT OR REPLACE INTO pending VALUES(?,?,?)",(b,k,d.hexdigest()))
                db.commit()
                body.seek(0)
                args = dict(attrs[0])
                require(set(args) <= set(HEADERS), "invalid_metadata")
                if "Expires" in args:
                    args["Expires"] = datetime.datetime.fromisoformat(args["Expires"])
                if attrs[1]:
                    args["Tagging"] = urlencode(attrs[1])
                s3.upload_fileobj(body,b,k,ExtraArgs=args,Config=TransferConfig(
                    use_threads=False,max_concurrency=1,multipart_threshold=32*1024**2,multipart_chunksize=16*1024**2))
                dsig=verify_object(s3,b,k,sig[1],attrs,d.hexdigest())
        db.execute("INSERT OR REPLACE INTO receipts VALUES (?,?,?,?,?,?)",
                   (b,k,checkpoint_sig(sig),hashlib.sha256(compact(attrs)).hexdigest(),d.hexdigest(),checkpoint_sig(dsig)))
        db.execute("DELETE FROM pending WHERE b=? AND k=?",(b,k))
        db.commit()
        completed += 1
        byte_count += sig[1]
    print(json.dumps({"verified_objects":completed,"verified_bytes":byte_count}))


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser()
    parser.add_argument("action",choices=("inventory","send","plan","receive","status","audit-buckets","reconcile-rehearsal"))
    parser.add_argument("--final",action="store_true")
    parser.add_argument("--rehearse",action="store_true")
    parser.add_argument("--source-seconds",type=float,default=0.0)
    parser.add_argument("--limit",type=int,default=0)
    args=parser.parse_args()
    require(args.limit >= 0 and 0<=args.source_seconds<86400,"invalid_limit_or_duration")
    if args.action == "status":
        require(os.getuid()==0 and socket.gethostname().split(".")[0]==NEW,"unexpected_host")
        # Status remains available if an interrupted transfer stopped MinIO.
        with sqlite3.connect((ROOT/"verified.sqlite").as_uri()+"?mode=ro",uri=True) as db:
            count,size=db.execute("SELECT count(*),coalesce(sum(json_extract(src,'$[1]')),0) FROM receipts").fetchone()
            pending=db.execute("SELECT count(*) FROM pending").fetchone()[0]
        print(json.dumps({"verified_objects":count,"verified_bytes":size,"pending_verification":pending}))
        return
    source=(args.action in ("inventory","send") or args.action=="audit-buckets"
            and socket.gethostname().split(".")[0]==OLD)
    s3=client(source)
    settings=buckets(s3,create_missing=args.action in ("plan","receive"))
    if args.action=="audit-buckets":
        print(json.dumps({"buckets":settings,"role":"origin" if source else "staging",
                          "staging_has_no_published_ports":None if source else True}))
        return
    def check_writers():
        running=set(docker("ps","--format","{{.Names}}").decode().splitlines())
        require(not {"clarin-backend","clarin-task-preview-worker"} & running,"source_producers_still_running")
    if args.final and source:
        check_writers()
    if args.action=="inventory":
        inventory(s3,args.final or args.rehearse)
    elif args.action=="send": send(s3)
    else:
        db=open_state()
        try:
            with (ROOT/"transfer.lock").open("a") as lock:
                fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
                if args.action=="plan":
                    plan(s3,db,args.final,args.limit,args.rehearse,args.source_seconds)
                elif args.action=="reconcile-rehearsal":
                    reconcile_rehearsal(s3,db)
                else:
                    requested=ROOT/"requested-objects.json"
                    rows=json.loads(requested.read_bytes()) if requested.is_file() else []
                    require(len(rows)==len({(b,k) for b,k,_,_ in rows}),"duplicate_requested_object")
                    receive(s3,db,{(b,k):(sig,meta) for b,k,sig,meta in rows})
        finally: db.close()
    if args.final and source:
        check_writers()


if __name__=="__main__":
    try:
        main()
    except Exception as error:
        # SDK errors can include raw object keys, private hostnames or credentials.
        code=(str(error) if isinstance(error,MigrationError) else type(error).__name__)
        if not code.replace("_","").isalnum(): code=type(error).__name__
        print("Media migration: "+code[:100],file=sys.stderr)
        raise SystemExit(1)
