#!/usr/bin/env python3
"""Run a bounded build as a server job, with private logs and a final result."""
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
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--state-dir', required=True)
    parser.add_argument('--only', choices=('backend', 'frontend'))
    args = parser.parse_args()
    environment = dict(os.environ, CLARIN_GUARD_STATE_DIR=args.state_dir,
                       CLARIN_GUARD_SCRIPT=str(BASE / 'ops/cpu_guard.py'))
    command = ['bash', str(BASE / 'source/deploy/validation/build.sh')]
    if args.only:
        command += ['--only', args.only]
    started = time.monotonic()
    report({'status': 'running', 'started_monotonic': started, 'only': args.only})
    with (BASE / 'logs/build-all.log').open('w') as output:
        result = subprocess.run(command, env=environment, stdout=output,
                                stderr=subprocess.STDOUT, cwd=BASE / 'source')
    report({'status': 'completed', 'exit_code': result.returncode,
            'started_monotonic': started, 'finished_monotonic': time.monotonic(),
            'only': args.only})
    return result.returncode


if __name__ == '__main__':
    raise SystemExit(main())
