#!/usr/bin/env python3
"""Run a QA build with private logs and a temporary CPU budget only on request."""
import argparse
import json
import os
from pathlib import Path
import subprocess
import time

BASE = Path('/root/deploy/clarin')


def report(value):
    path = BASE / 'logs/build-job.json'
    temporary = path.with_suffix('.tmp')
    temporary.write_text(json.dumps(value))
    os.chmod(temporary, 0o600)
    temporary.replace(path)


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument('--limitar-cpu', type=int, choices=range(5, 61), metavar='PORCENTAJE')
    parser.add_argument('--only', choices=('backend', 'frontend'))
    args = parser.parse_args()
    command = [str(BASE / 'ops/clarin-release'), 'qa', 'build']
    if args.limitar_cpu is not None:
        command += ['--limitar-cpu', str(args.limitar_cpu)]
    if args.only:
        command += ['--only', args.only]
    started = time.monotonic()
    report({'status': 'running', 'started_monotonic': started, 'only': args.only})
    with (BASE / 'logs/build-all.log').open('w') as output:
        result = subprocess.run(command, stdout=output,
                                stderr=subprocess.STDOUT, cwd=BASE)
    report({'status': 'completed', 'exit_code': result.returncode,
            'started_monotonic': started, 'finished_monotonic': time.monotonic(),
            'only': args.only})
    return result.returncode


if __name__ == '__main__':
    raise SystemExit(main())
