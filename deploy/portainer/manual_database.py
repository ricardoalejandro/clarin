"""Compare the source, the immutable backend and the PostgreSQL migration log.

The release controller owns the host sampler, its admission callback and the
operator's approval. This module never starts an application server or seeds data.
"""
from __future__ import annotations

import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
from urllib.parse import parse_qsl, urlsplit

import manual_stack as stack
from release_guard import check, host

MIGRATION_ID = re.compile(r"[0-9]{12}_[a-z][a-z0-9_]*")
LABEL = "io.clarin.manual.migration"


def _sources(source):
    path = Path(source) / "backend" / "pkg" / "database"
    check(path.is_dir() and path.resolve() == path, "migration_source_directory_invalid")
    sql = path / "migrations"
    if not sql.exists():
        check(not sql.is_symlink() and not (path / "versioned.go").exists(), "missing_migration_catalog")
        return []
    check(sql.is_dir() and not sql.is_symlink(), "migration_directory_invalid")
    expected = []
    for file in sorted(sql.iterdir()):
        check(file.is_file() and not file.is_symlink() and file.stat().st_nlink == 1
              and file.suffix == ".sql" and MIGRATION_ID.fullmatch(file.stem)
              and (not expected or file.stem[:12] > expected[-1]["id"][:12]),
              "migration_file_or_sequence_invalid")
        data = file.read_bytes().replace(b"\r\n", b"\n")
        check(data.strip(), "empty_migration")
        expected.append(dict(id=file.stem, checksum=hashlib.sha256(data).hexdigest()))
    check(expected, "missing_migration_catalog")
    return expected


def _validated(raw, expected, action):
    try:
        rows = json.loads(raw)["migrations"]
        if not isinstance(rows, list) or len(rows) != len(expected):
            raise ValueError
        pending = False
        safe_rows = []
        for item, known in zip(rows, expected):
            check(MIGRATION_ID.fullmatch(item["id"]) and re.fullmatch("[0-9a-f]{64}", item["checksum"])
                  and (item["id"], item["checksum"]) == (known["id"], known["checksum"]),
                  "migration_catalog_mismatch")
            result = dict(id=item["id"], checksum=item["checksum"])
            if action != "catalog":
                status = item["status"]
                check(status in {"applied", "pending"} and not (pending and status == "applied")
                      and not (action == "pending" and status != "applied"), "migration_status_invalid")
                pending = status == "pending"
                result["status"] = status
            safe_rows.append(result)
        return safe_rows
    except (KeyError, ValueError, TypeError):
        # JSON and tool output can contain private data.
        raise stack.StackError("migration_response_invalid") from None


def _database():
    rows = stack._runtime()
    backend, postgres = rows["backend"], rows["postgres"]
    shared = set(backend["networks"]) & set(postgres["networks"])
    check(len(shared) == 1 and postgres["status"] == "running" and postgres["health"] == "healthy",
          "database_network_or_health_invalid")
    network = shared.pop()
    check(re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9._-]*", network)
          and network not in {"host", "none", "bridge", "clarin-proxy"}, "invalid_database_network")
    raw = stack._docker("container", "inspect", "--format", "{{json .Config.Env}}", backend["container"])
    matches = [s.partition("=")[2] for s in json.loads(raw) if s.startswith("DATABASE_URL=")]
    check(len(matches) == 1 and matches[0], "database_configuration_missing")
    try:
        url = urlsplit(matches[0])
        keys = {k.lower() for k, _ in parse_qsl(url.query)}
        check(url.scheme in ("postgres", "postgresql") and url.hostname == "postgres"
              and url.port in (None, 5432) and not keys.intersection({"host", "hostaddr", "port", "service"}),
              "unexpected_database_target")
    except ValueError:
        raise stack.StackError("invalid_database_configuration") from None
    return network, matches[0]


def _run(image_id, action, admit):
    host()
    check(stack.DIGEST.fullmatch(image_id) and action in ("catalog", "status", "pending"),
          "immutable_backend_and_migration_command_required")
    stack._admitted(admit)
    network, url = ("none", None) if action == "catalog" else _database()
    # The command line only carries the variable name. Docker inherits the
    # value from this one child process. No application env file is mounted.
    env = {"PATH": "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
           "DOCKER_HOST": "unix:///var/run/docker.sock", "HOME": "/root", "LC_ALL": "C"}
    owner = os.urandom(16).hex()
    name = "clarin-migration-" + owner
    args = ["create", "--name", name, "--label", LABEL + "=" + owner, "--pull=never",
            "--entrypoint=/app/clarin", "--log-driver=none", "--network", network,
            "--cgroup-parent=clarinbuild.slice", "--cpus=0.10", "--memory=128m",
            "--memory-swap=128m", "--pids-limit=32", "--read-only", "--restart=no",
            "--cap-drop=ALL", "--security-opt=no-new-privileges", "--user=65532:65532"]
    if url:
        env["DATABASE_URL"] = url
        args.extend(["--env", "DATABASE_URL"])
    stack._admitted(admit)
    try:
        cid = stack._docker(*args, image_id, "migrate", action, env=env).decode().strip()
        check(re.fullmatch("[a-f0-9]{64}", cid), "migration_container_id_invalid")
        state = json.loads(stack._docker("container", "inspect", cid))[0]
        group = state["HostConfig"]
        check(state["Id"] == cid and state["Image"] == image_id and state["Config"]["Labels"][LABEL] == owner
              and group["CgroupParent"] == "clarinbuild.slice" and group["NetworkMode"] == network
              and group["NanoCpus"] == 100_000_000 and group["Memory"] == 128 * 1024**2
              and not group["Privileged"] and not state["Mounts"], "migration_container_limits_invalid")
        stack._admitted(admit)
        result = subprocess.run(["docker", "start", "--attach", cid], stdin=subprocess.DEVNULL,
                                stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=130)
        check(result.returncode == 0 and len(result.stdout) <= 4 * 1024**2,
              "migration_failed_check_status_before_retry")
        stack._admitted(admit)
        return result.stdout
    finally:
        # Reconcile even a lost docker create response. Never remove by name.
        owned = stack._docker("ps", "-aq", "--no-trunc", "--filter", "label=" + LABEL + "=" + owner).split()
        check(len(owned) <= 1, "migration_cleanup_ambiguous")
        if owned:
            ref = owned[0].decode()
            check(re.fullmatch("[a-f0-9]{64}", ref), "migration_cleanup_id_invalid")
            obj = json.loads(stack._docker("container", "inspect", ref))[0]
            check(obj["Id"] == ref and obj["Name"] == "/" + name and obj["Image"] == image_id
                  and obj["Config"]["Labels"][LABEL] == owner, "migration_cleanup_identity_changed")
            stack._docker("container", "rm", "--force", ref)


def validate_catalog(source: Path, image_id: str, admit=None):
    """Return the sanitized embedded catalog, or [] for a legacy source tree."""
    expected = _sources(source)
    if not expected:
        return []
    if admit is None:
        # An unguarded standalone call must never start Docker work.
        from release_guard import admit as guard_admit
        state = json.loads(Path("/run/clarin-preserve-work-owner.json").read_bytes())["state_dir"]
        admit = lambda: guard_admit(Path(state))
    return _validated(_run(image_id, "catalog", admit), expected, "catalog")


def migrate(image_id, expected, action, admit):
    """Production 'pending' is only for a publication explicitly requested by the operator."""
    check(action in ("status", "pending"), "invalid_migration_action")
    if not expected:
        return []
    current = _validated(_run(image_id, "status", admit), expected, "status")
    if action == "status" or all(item["status"] == "applied" for item in current):
        return current
    return _validated(_run(image_id, "pending", admit), expected, "pending")
