"""Compare the restored catalog's hashed object references to staged media."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import sqlite3

import media_sync as m


def resolve(records):
    return {hashlib.sha256(b.encode()+b"\x00"+k.encode()).hexdigest():size for b,k,size in records}


def audit(references,source,destination):
    counts={k:0 for k in ("catalog_distinct","catalog_active","active_absent_at_source",
                          "active_absent_only_at_destination","source_size_mismatch_active",
                          "destination_size_changed_active","inactive_absent_at_source")}
    counts["catalog_distinct"]=len(references)
    for key,ref in references.items():
        active=ref["active"]
        original=source.get(key)
        new=destination.get(key)
        if active:
            counts["catalog_active"]+=1
            if original is None:
                counts["active_absent_at_source"]+=1
                continue
            if new is None:
                counts["active_absent_only_at_destination"]+=1
            elif new!=original:
                counts["destination_size_changed_active"]+=1
            if ref["sizes"] and original not in ref["sizes"]:
                counts["source_size_mismatch_active"]+=1
        elif original is None:
            counts["inactive_absent_at_source"]+=1
    return counts


def main():
    os.umask(0o077)
    p=argparse.ArgumentParser()
    p.add_argument("catalog",type=Path)
    mode=p.add_mutually_exclusive_group()
    mode.add_argument("--final",action="store_true")
    mode.add_argument("--rehearsed",action="store_true")
    a=p.parse_args()
    name="frozen-inventory.json" if a.final else ("rehearsal-inventory.json" if a.rehearsed else "precopy-inventory.json")
    manifest=m.ROOT/name
    src=resolve((b,k,sig[1]) for b,k,sig,meta in json.loads(manifest.read_bytes()))
    with sqlite3.connect((m.ROOT/"verified.sqlite").as_uri()+"?mode=ro",uri=True) as db:
        dst=resolve(db.execute("SELECT b,k,json_extract(src,'$[1]') FROM receipts"))
    result=audit(json.loads(a.catalog.read_bytes()),src,dst)
    private=m.ROOT/("catalog-final-check.json" if a.final else "catalog-rehearsal-check.json")
    tmp=private.with_suffix(".tmp")
    tmp.write_bytes(m.compact(result))
    tmp.replace(private)
    print(json.dumps(result))


if __name__=="__main__":
    main()
