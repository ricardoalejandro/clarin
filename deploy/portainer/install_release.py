#!/usr/bin/env python3
"""Install an independently reviewed operator revision. This never activates the application."""
import argparse
import base64
import hashlib
import inspect
import json
import subprocess
import sys

from clarin_release import SHA, SSH, git, resolve
from release_guard import Blocked, check

MODULES = {
    "portainer": ("release_server.py", "release_guard.py", "release_manifest.py", "manual_admission.py",
                   "manual_database.py", "manual_stack.py", "manual_mirror.py", "portainer_api.py",
                   "production_stack.py", "generate_config.py"),
    "validation": ("remote.py", "daemon_limits.py", "build.sh", "Dockerfile.frontend",
                   "Dockerfile.backend", "buildkitd.toml"),
}


def install(revision, blobs, digest):
    """Runs under the operator's pinned SSH session. No hooks or files from the mirror."""
    import base64
    import fcntl
    import hashlib
    import json
    import os
    from pathlib import Path
    import re
    import socket
    import subprocess
    import tempfile

    def require(valid):
        if not valid:
            raise SystemExit("No se pudo verificar la instalación del operador")

    os.umask(0o077)
    ops = Path("/root/deploy/clarin/ops")
    require(os.geteuid() == 0 and socket.gethostname() == "srv2210725" and ops.resolve(strict=True) == ops
            and re.fullmatch("[a-f0-9]{40}", revision))
    files = {name: base64.b64decode(b, validate=True) for name, b in blobs.items()}
    inventory = {name: hashlib.sha256(data).hexdigest() for name, data in files.items()}
    require(hashlib.sha256(json.dumps(inventory, sort_keys=True).encode()).hexdigest() == digest)
    target = ops / ("manual-" + digest)
    launcher = ops / "clarin-release"
    with (ops / "manual-release.lock").open("a") as file:
        fcntl.flock(file, fcntl.LOCK_EX | fcntl.LOCK_NB)
        require(not Path("/run/clarin-preserve-work-owner.json").exists())
        if not target.exists():
            candidate = Path(tempfile.mkdtemp(prefix=".manual-", dir=ops))
            for name, data in files.items():
                require(Path(name).name == name and name not in ("", ".", ".."))
                with (candidate / name).open("xb") as out:
                    out.write(data)
            candidate.rename(target)
        require(target.resolve(strict=True) == target and target.stat().st_uid == 0
                and not target.stat().st_mode & 0o077 and {p.name for p in target.iterdir()} == set(files))
        for name, data in files.items():
            path = target / name
            require(path.resolve(strict=True) == path and path.is_file() and path.stat().st_nlink == 1
                    and path.stat().st_uid == 0 and not path.stat().st_mode & 0o077 and path.read_bytes() == data)
        command = ["/usr/bin/python3", "-B", str(target / "release_server.py")]
        result = subprocess.run([*command, "estado"], cwd="/", capture_output=True, check=True)
        require(re.fullmatch("[a-f0-9]{40}", json.loads(result.stdout)["commit"]))
        subprocess.run(["/bin/bash", "-n", target / "build.sh"], check=True)
        require(not launcher.is_symlink())
        if launcher.exists():
            require(launcher.is_file() and launcher.stat().st_nlink == 1 and re.fullmatch(
                r'#!/bin/sh\nexec /usr/bin/python3 -B /root/deploy/clarin/ops/manual-[a-f0-9]{64}/release_server.py "\$@"\n',
                launcher.read_text()))
        with tempfile.NamedTemporaryFile(dir=ops, delete=False) as temp:
            temp.write(('#!/bin/sh\nexec ' + ' '.join(command) + ' "$@"\n').encode())
            os.fchmod(temp.fileno(), 0o700)
            temp.flush()
            os.fsync(temp.fileno())
        os.replace(temp.name, launcher)
    print(json.dumps(dict(operator=revision, sha256=digest, files=len(files))))


def payload(sha):
    check(SHA.fullmatch(sha) and resolve(sha) == sha, "full_operator_sha_required")
    data = {}
    for folder, names in MODULES.items():
        for name in names:
            path = "deploy/" + folder + "/" + name
            entry = git("ls-tree", sha, "--", path)
            check(entry.startswith((b"100644 blob ", b"100755 blob ")), "missing_operator_module")
            data[name] = git("show", sha + ":" + path).replace(b"\r\n", b"\n")
    hashes = {n: hashlib.sha256(b).hexdigest() for n, b in data.items()}
    digest = hashlib.sha256(json.dumps(hashes, sort_keys=True).encode()).hexdigest()
    blobs = {n: base64.b64encode(b).decode() for n, b in data.items()}
    program = inspect.getsource(install) + f"\ninstall({sha!r}, {blobs!r}, {digest!r})\n"
    return program.encode(), digest


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--sha", required=True)
    args = parser.parse_args()
    script, digest = payload(args.sha)
    result = subprocess.check_output([*SSH, "python3 -I -B -"], input=script)
    check(json.loads(result)["sha256"] == digest, "installed_operator_mismatch")
    print(result.decode().strip())


if __name__ == "__main__":
    try:
        main()
    except (Blocked, ValueError, OSError, subprocess.CalledProcessError) as error:
        sys.exit(str(error) if isinstance(error, Blocked) else "Operator installation not confirmed")
