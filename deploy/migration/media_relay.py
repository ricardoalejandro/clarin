"""Transfer only Clarín media through the two authenticated SSH aliases.

The PC holds inventory in memory. Object contents travel in an anonymous pipe
between the SSH processes. The two MinIO root credentials stay on their hosts.
"""
import argparse
import json
import subprocess
import sys
import time


SSH = ["ssh", "-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
       "-o", "HostKeyAlgorithms=ssh-ed25519", "-o", "UpdateHostKeys=no",
       "-o", "Compression=no", "-o", "ConnectTimeout=10",
       "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=4"]
DIRS = {"vps":"/root/clarin-migrate-20261130","vps_kvm2":"/root/deploy/clarin/migrate-20261130"}
GUARD = "/run/clarin-validation-migrate-01"


def command(host, action, *options):
    d = DIRS[host]
    if host=="vps":
        return [*SSH,host," ".join(["python3",d+"/media_quota.py",action,*options])]
    return [*SSH,host," ".join(["python3",d+"/cpu_guard.py","--state-dir",GUARD,"run","--",
                                "python3",d+"/media_sync.py",action,*options])]


def error_message(data):
    for line in data.decode("utf-8","replace").splitlines():
        if line.startswith("Media migration: "):
            reason=line.removeprefix("Media migration: ")
            if reason.replace("_","").isalnum() and len(reason)<101:
                return reason
    return "check_cpu_guard_or_ssh"


def control(host, action, stdin, *options):
    p = subprocess.run(command(host,action,*options),input=stdin,capture_output=True)
    if p.returncode:
        raise RuntimeError(host+" "+action+" "+error_message(p.stderr))
    return p.stdout


def direct_access(enable):
    def ssh(host,cmd,data=None):
        result=subprocess.run([*SSH,host,cmd],input=data,capture_output=True,timeout=30)
        if result.returncode:
            raise RuntimeError(host+" direct_channel "+error_message(result.stderr))
        return result.stdout

    old=DIRS["vps"]
    new=DIRS["vps_kvm2"]
    if enable:
        host_key=ssh("vps_kvm2","cat /etc/ssh/ssh_host_ed25519_key.pub")
        ssh("vps","python3 "+old+"/media_ssh.py init",host_key)
        identity=ssh("vps","cat "+old+"/media-ssh/id.pub")
        ssh("vps_kvm2","python3 "+new+"/media_ssh.py grant",identity)
        print("Single-command SSH identity installed")
        return
    errors=[]
    for host,folder in (("vps_kvm2",new),("vps",old)):
        try:
            ssh(host,"python3 "+folder+"/media_ssh.py retire")
        except (OSError,RuntimeError,subprocess.TimeoutExpired):
            errors.append(host)
    if errors:
        raise RuntimeError("direct_channel_retirement_failed_on_"+"_".join(errors))
    print("Single-command SSH identity retired on both hosts")


def stream(work,final,direct):
    # Child stdout is consumed by the second ssh's stdin without PowerShell
    # text encoding, logs, or a recoverable local intermediate file.
    options=["--final"] if final else []
    if direct:
        safe=json.loads(control("vps","send",json.dumps(work,separators=(",",":")).encode(),
                                *options,"--direct"))
        if safe["verified_objects"]!=len(work):
            raise RuntimeError("incomplete_verified_count")
        print(json.dumps(safe),flush=True)
        return
    reader = subprocess.Popen(command("vps","send",*options),stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.PIPE)
    writer = None
    try:
        target=command("vps_kvm2","receive")
        writer = subprocess.Popen(target,stdin=reader.stdout,
                                  stdout=subprocess.PIPE,stderr=subprocess.PIPE)
        reader.stdout.close()
        try:
            reader.stdin.write(json.dumps(work,separators=(",",":")).encode())
        except BrokenPipeError:
            pass
        reader.stdin.close()
        data,write_errors=writer.communicate()
        read_errors=reader.stderr.read()
        read_rc=reader.wait()
        if writer.returncode or read_rc:
            raise RuntimeError("stream source="+error_message(read_errors)+" destination="+error_message(write_errors))
        result=json.loads(data)
        if result["verified_objects"]!=len(work):
            raise RuntimeError("incomplete_verified_count")
        print(json.dumps(result),flush=True)
    finally:
        for process in (reader,writer):
            if process is not None and process.poll() is None:
                process.kill()
                process.wait()


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    mode=parser.add_mutually_exclusive_group()
    mode.add_argument("--final",action="store_true",help="Requires application writers stopped; checks every object's metadata and tags")
    mode.add_argument("--rehearse",action="store_true",help="Time metadata scans with the live source and without issuing a final receipt")
    mode.add_argument("--open-channel",action="store_true",help="Install a fresh six-hour, source-IP and receiver-restricted identity")
    mode.add_argument("--close-channel",action="store_true",help="Remove the task-specific authorization and key on both hosts")
    parser.add_argument("--limit",type=int,default=0,help="Transfer at most this many objects in this run")
    parser.add_argument("--inventory-only",action="store_true")
    parser.add_argument("--direct",action="store_true",help="Use the single-command SSH identity directly between both VPS")
    args=parser.parse_args()
    if args.open_channel or args.close_channel:
        direct_access(args.open_channel)
        return
    if args.limit<0:parser.error("limit must be nonnegative")
    extra=["--final"] if args.final else (["--rehearse"] if args.rehearse else [])
    started=time.monotonic()
    inventory=control("vps","inventory",None,*extra)
    sample=["--source-seconds",str(round(time.monotonic()-started,1))] if args.rehearse else []
    plan=json.loads(control("vps_kvm2","plan",inventory,*extra,*sample,"--limit",str(args.limit)))
    work=plan.pop("work")
    plan["inventory_and_comparison_seconds"]=round(time.monotonic()-started,1)
    print(json.dumps(plan),flush=True)
    if work and not args.inventory_only:
        stream(work,args.final,args.direct)
        if args.final and not args.limit:
            check=json.loads(control("vps_kvm2","plan",inventory,"--final"))
            if check["remaining"] or check["stale_in_staging"]:
                raise RuntimeError("final_handoff_incomplete")
            print(json.dumps({"ready_for_handoff":True,"objects":check["objects"],"bytes":check["bytes"]}),flush=True)


if __name__=="__main__":
    try:
        main()
    except (RuntimeError,OSError,ValueError) as error:
        print(str(error) if type(error) is RuntimeError else type(error).__name__,file=sys.stderr)
        raise SystemExit(1)
