"""Bound only the old MinIO service while a guarded S3 read is active."""
import argparse
import fcntl
import json
import os
from pathlib import Path
import signal
import socket
import subprocess
import sys
import time


BASE = Path("/root/clarin-migrate-20261130")
GUARD = Path("/run/clarin-validation-migrate-01")
SNAPSHOT = BASE / "media-minio-cpu.json"


def require(test):
    if not test:
        raise RuntimeError("quota_identity_or_state")


def quota_path():
    c = json.loads(subprocess.check_output(["docker","inspect","clarin-minio"],
                                           stderr=subprocess.DEVNULL,timeout=10))[0]
    require(c["Name"]=="/clarin-minio" and c["State"]["Running"])
    pid = int(c["State"]["Pid"])
    groups = [line[3:] for line in Path(f"/proc/{pid}/cgroup").read_text().splitlines()
              if line.startswith("0::/")]
    require(len(groups)==1)
    path = (Path("/sys/fs/cgroup") / groups[0].lstrip("/") / "cpu.max").resolve()
    require(Path("/sys/fs/cgroup") in path.parents
            and path.parent.name in ("docker-"+c["Id"]+".scope",c["Id"]))
    return path


def write_quota(path, value):
    path.write_text(value+"\n")
    require(path.read_text().strip()==value)


def recover(path):
    if not SNAPSHOT.exists():
        return
    require(not SNAPSHOT.is_symlink() and SNAPSHOT.stat().st_mode & 0o077==0)
    state=json.loads(SNAPSHOT.read_bytes())
    saved=Path(state["path"])
    if saved.exists():
        require(saved==path and saved.stat().st_ino==state["inode"])
        value=saved.read_text().strip()
        require(value in (state["limited"],state["original"]))
        if value!=state["original"]:
            write_quota(saved,state["original"])
    SNAPSHOT.unlink()


def restore_on_eof(fd,lease_fd,path):
    # This sibling of the guarded job survives a killed SSH wrapper and a CPU
    # guard stop. It retains the exclusive lock until the exact quota is back.
    os.setsid()
    for sig in (signal.SIGHUP,signal.SIGINT,signal.SIGTERM):
        signal.signal(sig,signal.SIG_IGN)
    null=os.open(os.devnull,os.O_RDWR)
    for dest in (0,1,2):
        os.dup2(null,dest)
    os.close(null)
    try:
        while os.read(fd,1):
            pass
        recover(path)
        return 0
    finally:
        os.close(lease_fd)


def main():
    p=argparse.ArgumentParser()
    p.add_argument("action",choices=("inventory","send","check"))
    p.add_argument("--final",action="store_true")
    p.add_argument("--rehearse",action="store_true")
    p.add_argument("--direct",action="store_true")
    a=p.parse_args()
    os.umask(0o077)
    require(socket.gethostname().split(".")[0]=="srv1095953" and os.getuid()==0)
    lock=os.open(BASE/"media-minio-cpu.lock",os.O_RDWR|os.O_CREAT|os.O_NOFOLLOW,0o600)
    fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
    path=quota_path()
    recover(path)
    if a.action=="check":
        print("MinIO CPU restored: "+path.read_text().strip())
        return 0
    guard_state=json.loads((GUARD/"state.json").read_bytes())
    require(guard_state["mode"]=="running" and 0 <= time.monotonic()-guard_state["monotonic"]<=1.5)
    original=path.read_text().strip()
    cap,period=original.split()
    quota=int(period)*3//5
    if cap!="max":
        quota=min(quota,int(cap))
    burst=path.with_name("cpu.max.burst")
    require(quota>0 and (not burst.exists() or int(burst.read_text())==0))
    limited=f"{quota} {period}"
    read_end,write_end=os.pipe()
    watch=os.fork()
    if watch==0:
        os.close(write_end)
        try:
            code=restore_on_eof(read_end,lock,path)
        except BaseException:
            code=1
        os._exit(code)
    os.close(read_end)
    def stop(sig,frame):
        raise InterruptedError()
    for sig in (signal.SIGHUP,signal.SIGINT,signal.SIGTERM):
        signal.signal(sig,stop)
    job=None
    try:
        temp=SNAPSHOT.with_suffix(".tmp")
        temp.write_text(json.dumps({"path":str(path),"inode":path.stat().st_ino,
                                    "original":original,"limited":limited}))
        temp.replace(SNAPSHOT)
        write_quota(path,limited)
        require(not a.direct or a.action=="send")
        worker=BASE/("media_ssh.py" if a.direct else "media_sync.py")
        cmd=["python3",str(BASE/"cpu_guard.py"),"--state-dir",str(GUARD),"run","--",
             "python3",str(worker),a.action]
        if a.final:
            cmd.append("--final")
        if a.rehearse:
            require(a.action=="inventory" and not a.final)
            cmd.append("--rehearse")
        job=subprocess.Popen(cmd)
        return job.wait()
    finally:
        if job and job.poll() is None:
            job.terminate()
        os.close(write_end)
        _,status=os.waitpid(watch,0)
        require(os.waitstatus_to_exitcode(status)==0 and not SNAPSHOT.exists())
        os.close(lock)


if __name__=="__main__":
    try:
        sys.exit(main())
    except Exception:
        print("Media migration: quota_control_failed",file=sys.stderr)
        sys.exit(1)
