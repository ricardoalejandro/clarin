#!/usr/bin/env python3
"""Relay a private rehearsal snapshot between the two pinned SSH hosts."""
import argparse
import re
import shlex
import subprocess
import time


def ssh(host, base, action, tag):
    command = ['python3', base + '/cpu_guard.py', '--state-dir',
               '/run/clarin-validation-migrate-01', 'run', '--',
               'python3', base + '/postgres_rehearsal.py', action, tag]
    return ['ssh', '-T', '-o', 'BatchMode=yes', '-o', 'StrictHostKeyChecking=yes',
            '-o', 'HostKeyAlgorithms=ssh-ed25519', '-o', 'UpdateHostKeys=no',
            '-o', 'Compression=no', '-o', 'ServerAliveInterval=15',
            '-o', 'ServerAliveCountMax=4', host, shlex.join(command)]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('tag', type=lambda t: t if re.fullmatch(r'[a-z0-9]{4,24}',t)
                        else parser.error('Invalid rehearsal identifier'))
    parser.add_argument('--zstd',action='store_true',help='Transfer a prepared zstd archive and verify both digests')
    args = parser.parse_args()
    suffix='-zstd' if args.zstd else ''
    source = ssh('vps','/root/clarin-migrate-20261130','send'+suffix,args.tag)
    target = ssh('vps_kvm2','/root/deploy/clarin/migrate-20261130','receive'+suffix,args.tag)
    sender = subprocess.Popen(source,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE)
    try:
        receiver = subprocess.Popen(target,stdin=subprocess.PIPE,stdout=subprocess.DEVNULL)
        try:
            total = 0
            started = time.monotonic()
            while data := sender.stdout.read(128*1024):
                before = time.monotonic()
                receiver.stdin.write(data)
                total += len(data)
                time.sleep(max(0, before + len(data)/(3*1024**2) - time.monotonic()))
            receiver.stdin.close()
            if sender.wait() != 0 or receiver.wait() != 0:
                raise RuntimeError('Guarded SSH transfer failed; partial files are private')
            print('Verified private transfer:',total,'bytes in',round(time.monotonic()-started,1),'seconds')
        finally:
            if receiver.poll() is None:
                receiver.kill()
                receiver.wait()
    finally:
        if sender.poll() is None:
            sender.kill()
            sender.wait()


if __name__ == '__main__':
    main()
