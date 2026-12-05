#!/usr/bin/env python3
"""Compare the legacy and isolated signer identities and validate the installer."""

import hashlib
import json
import os
from pathlib import Path
import re
import socket
import subprocess
import sys
import time
import urllib.request

from migrate_aux import BASE, IMAGES


ENDPOINTS = ("/v1/public-key", "/v3/public-keys", "/v3/sync-public-keys", "/v4/public-keys")
ARTIFACTS = Path("/run/clarin-offline-artifacts")
SIGNER_ENV = ("OFFLINE_V3_SIGNING_KEY_VERSION", "OFFLINE_V4_SIGNING_KEY_VERSION",
              "OFFLINE_V3_SERVER_ORIGIN", "OFFLINE_V4_SERVER_ORIGIN")


def docker(*args):
    return subprocess.check_output(["docker", *args], stderr=subprocess.DEVNULL, text=True).strip()


def assert_ok(condition):
    if not condition:
        raise ValueError("Offline verification failed")


def read_public(pid):
    token = (Path("/proc") / str(pid) / "root/auth/token").read_text().strip()
    assert_ok(token)
    base = "http://127.0.0.1:8200"
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    with opener.open(base + "/health", timeout=4) as response:
        assert_ok(response.status == 200 and json.load(response)["status"] == "ok")
    public = {}
    for endpoint in ENDPOINTS:
        request = urllib.request.Request(base + endpoint, headers={"X-Clarin-Signer-Token": token})
        with opener.open(request, timeout=4) as response:
            record = json.load(response)
            assert_ok(record.get("keys") or record.get("public_key_pem"))
            canon = json.dumps(record, sort_keys=True, separators=(",", ":")).encode()
            public[endpoint] = hashlib.sha256(canon).hexdigest()
    return public


def signer_identity(container):
    pid = int(docker("inspect", "-f", "{{.State.Pid}}", container))
    assert_ok(pid > 1)
    return json.loads(subprocess.check_output(
        ["nsenter", "--target", str(pid), "--net", "--", sys.executable,
         str(Path(__file__).resolve()), "public", str(pid)], stderr=subprocess.DEVNULL))


def installer_reference(directory, name, expected):
    assert_ok(name == Path(name).name and Path(name).suffix.lower() == ".exe")
    executable = directory / name
    sidecar, = directory.glob("*.sha256")
    assert_ok(executable.is_file() and not executable.is_symlink() and not sidecar.is_symlink())
    assert_ok(sidecar.stat().st_size <= 4096)
    line, = sidecar.read_text().strip().splitlines()
    pieces = line.strip().split(maxsplit=1)
    assert_ok(re.fullmatch(r"[0-9a-fA-F]{64}", pieces[0]))
    if len(pieces) == 2:
        assert_ok(pieces[1].lstrip("*") == name)
    with executable.open("rb") as stream:
        assert_ok(stream.read(2) == b"MZ")
        stream.seek(0)
        actual = hashlib.file_digest(stream, "sha256").hexdigest()
    assert_ok(actual == pieces[0].lower() and (not expected or actual == expected.lower()))
    return actual


def source():
    signer = json.loads(docker("inspect", "clarin-offline-signer"))[0]
    backend = json.loads(docker("inspect", "clarin-backend"))[0]
    signer_env = dict(a.split("=", 1) for a in signer["Config"]["Env"])
    backend_env = dict(a.split("=", 1) for a in backend["Config"]["Env"])
    image = IMAGES["offline-signer"]
    assert_ok(signer["Image"] == image)
    installer = Path(backend_env["OFFLINE_INSTALLER_PATH"])
    assert_ok(installer.parent == ARTIFACTS)
    artifact_mount, = (m for m in backend["Mounts"] if m["Destination"] == str(ARTIFACTS))
    checksum = backend_env.get("OFFLINE_INSTALLER_SHA256", "")
    return {"signer_env": {k: signer_env[k] for k in SIGNER_ENV if k in signer_env},
            "identities": signer_identity("clarin-offline-signer"), "installer_name": installer.name,
            "installer_sha256": installer_reference(Path(artifact_mount["Source"]), installer.name, checksum)}


def destination(reference):
    assert_ok(set(reference["signer_env"]) <= set(SIGNER_ENV))
    assert_ok(docker("image", "inspect", "-f", "{{.Id}}", "clarin-migration/offline-signer:origin")
              == IMAGES["offline-signer"])
    installer_reference(BASE / "offline-artifacts", reference["installer_name"], reference["installer_sha256"])
    command = ["run", "-d", "--rm", "--pull=never", "--network=none", "--read-only",
               "--user=0:65532", "--cap-drop=ALL", "--security-opt=no-new-privileges",
               "--cgroup-parent=clarinbuild.slice", "--cpus=0.10", "--memory=96m"]
    for name in ("data", "auth"):
        command.extend(["--mount", f"type=bind,source={BASE}/signer-{name},target=/{name},readonly"])
    for key, value in reference["signer_env"].items():
        command.extend(["--env", key + "=" + value])
    container = docker(*command, "clarin-migration/offline-signer:origin")
    try:
        for _ in range(20):
            result = subprocess.run(["docker", "exec", container, "/offline-signer", "healthcheck"],
                                    stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            if result.returncode == 0:
                break
            time.sleep(0.25)
        assert_ok(result.returncode == 0)
        assert_ok(signer_identity(container) == reference["identities"])
    finally:
        subprocess.run(["docker", "stop", "-t", "1", container], stdout=subprocess.DEVNULL,
                       stderr=subprocess.DEVNULL, check=True)
    return {"isolated_signer_healthy": True, "matching_public_key_endpoints": len(ENDPOINTS),
            "installer_matches_original_and_checksum_file": True, "signatures_requested": 0}


if __name__ == "__main__":
    try:
        assert_ok(os.geteuid() == 0)
        if sys.argv[1:] == ["source"] and socket.gethostname() == "srv1095953":
            output = source()
        elif sys.argv[1:] == ["destination"] and socket.gethostname() == "srv2210725":
            output = destination(json.load(sys.stdin))
        elif len(sys.argv) == 3 and sys.argv[1] == "public":
            output = read_public(int(sys.argv[2]))
        else:
            raise ValueError("Unexpected verification mode or host")
        print(json.dumps(output))
    except Exception as error:
        print("Offline verification failed: " + type(error).__name__, file=sys.stderr)
        sys.exit(1)
