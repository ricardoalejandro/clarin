"""Temporary single-command SSH identity for direct old-to-new media transfer."""
import argparse
import base64
import datetime
import hashlib
import json
import os
from pathlib import Path
import re
import socket
import subprocess
import sys

import media_sync


BASE=Path(__file__).resolve().parent
DIR=BASE/"media-ssh"
HOST="179.236.90.70"
GUARD="/run/clarin-validation-migrate-01"
SECONDARY=Path("/root/.ssh/authorized_keys2")
RECEIVER=["/usr/bin/python3","-B",str(BASE/"cpu_guard.py"),"--state-dir",GUARD,"run","--",
          "/usr/bin/python3","-B",str(BASE/"media_sync.py"),"receive"]
PIN="SHA256:JEquTp/D99qz/X0rh0qwk0le7DcnImFWn0MnRb4THHo"


def key_parts(line):
    fields=line.strip().split()
    media_sync.require(len(fields) in (2,3) and fields[0]=="ssh-ed25519" and len(fields[1])<128,
                       "unexpected_key")
    raw=base64.b64decode(fields[1],validate=True)
    media_sync.require(len(raw)==51 and raw.startswith(b"\x00\x00\x00\x0bssh-ed25519\x00\x00\x00\x20"),"key_length")
    return " ".join(fields[:2]),raw


def init():
    if not (DIR/"id").exists() and not (DIR/"id.pub").exists():
        subprocess.run(["ssh-keygen","-q","-t","ed25519","-N","","-C","clarin-media-migration",
                        "-f",str(DIR/"id")],check=True,stdout=subprocess.DEVNULL)
    key,raw=key_parts(sys.stdin.read(1024))
    pin="SHA256:"+base64.b64encode(hashlib.sha256(raw).digest()).decode().rstrip("=")
    media_sync.require(pin==PIN,"destination_host_key")
    (DIR/"known_hosts").write_text(HOST+" "+key+"\n")


def grant():
    pub,_=key_parts(sys.stdin.read(1024))
    pinned=DIR/"authorized"
    if SECONDARY.exists():
        media_sync.require(not SECONDARY.is_symlink() and pinned.exists() and SECONDARY.samefile(pinned)
                           and (" "+pub+" ") in pinned.read_text(),"occupied_secondary_authorized_keys")
        match=re.search(r'expiry-time="([0-9]{14}Z)"',pinned.read_text())
        expiry=datetime.datetime.strptime(match[1],"%Y%m%d%H%M%SZ").replace(tzinfo=datetime.timezone.utc) if match else None
        media_sync.require(expiry and expiry>datetime.datetime.now(datetime.timezone.utc)+datetime.timedelta(minutes=30),
                           "retire_expiring_identity_first")
        return
    media_sync.require(not SECONDARY.is_symlink() and not pinned.exists(),"stale_grant")
    expiry=(datetime.datetime.now(datetime.timezone.utc)+datetime.timedelta(hours=6)).strftime("%Y%m%d%H%M%SZ")
    force=" ".join(RECEIVER)
    pinned.write_text(f'restrict,from="72.61.37.46",expiry-time="{expiry}",command="{force}" '
                      f'{pub} clarin-media-migration\n')
    # Exclusive hard link to the previously absent secondary key file. The
    # primary authorized_keys is never opened. Refuse to replace any existing file.
    os.link(pinned,SECONDARY)


def retire(source):
    if not source and SECONDARY.exists():
        pinned=DIR/"authorized"
        media_sync.require(not SECONDARY.is_symlink() and pinned.exists() and SECONDARY.samefile(pinned)
                           and len(pinned.read_text().splitlines())==1 and
                           pinned.read_text().endswith(" clarin-media-migration\n"),"unexpected_grant_at_retirement")
        SECONDARY.unlink()
    for name in (("id","id.pub","known_hosts") if source else ("authorized",)):
        (DIR/name).unlink(missing_ok=True)
    DIR.rmdir()


def send(final):
    ssh=["/usr/bin/ssh","-F","/dev/null","-T","-o","BatchMode=yes","-o","IdentitiesOnly=yes",
         "-o","StrictHostKeyChecking=yes","-o","UpdateHostKeys=no","-o","GlobalKnownHostsFile=/dev/null",
         "-o","HostKeyAlgorithms=ssh-ed25519","-o","ServerAliveInterval=10","-o","ServerAliveCountMax=3",
         "-o","ConnectTimeout=8","-o","UserKnownHostsFile="+str(DIR/"known_hosts"),"-i",str(DIR/"id"),
         "root@"+HOST,"receive"]
    sender=["/usr/bin/python3","-B",str(BASE/"media_sync.py"),"send"]+(["--final"] if final else [])
    with subprocess.Popen(ssh,stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL) as receiver:
        with subprocess.Popen(sender,stdout=receiver.stdin) as producer:
            receiver.stdin.close()
            result=receiver.stdout.read(4096)
            media_sync.require(producer.wait()==0 and receiver.wait()==0,"direct_stream_interrupted")
            safe=json.loads(result)
            print(json.dumps({"verified_objects":int(safe["verified_objects"]),
                              "verified_bytes":int(safe["verified_bytes"])}))


def main():
    p=argparse.ArgumentParser()
    p.add_argument("action",choices=("init","grant","send","retire"))
    p.add_argument("--final",action="store_true")
    a=p.parse_args()
    host=socket.gethostname().split(".")[0]
    source=host==media_sync.OLD
    media_sync.require(os.getuid()==0 and host in (media_sync.OLD,media_sync.NEW)
                       and (a.action=="retire" or source==(a.action in ("init","send"))),"unexpected_host")
    os.umask(0o077)
    DIR.mkdir(mode=0o700,exist_ok=True)
    media_sync.require(not DIR.is_symlink() and DIR.stat().st_uid==0 and DIR.stat().st_mode&0o077==0,"ssh_state")
    if a.action=="init": init()
    elif a.action=="grant": grant()
    elif a.action=="send": send(a.final)
    else: retire(source)


if __name__=="__main__":
    try:
        main()
    except Exception as error:
        code=str(error) if isinstance(error,media_sync.MigrationError) else type(error).__name__
        print("Media migration: "+code[:100],file=sys.stderr)
        raise SystemExit(1)
