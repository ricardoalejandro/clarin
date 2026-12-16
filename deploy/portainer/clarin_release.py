#!/usr/bin/env python3
"""Manual client. Read only committed blobs, transport the exact requested tree over SSH."""
import argparse
import hashlib
import io
import json
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys
import tarfile
import tempfile

from release_guard import Blocked, check, save
import release_manifest as contract
HERE = Path(__file__).resolve().parent
REPO = HERE.parents[1]
sys.path.insert(0, str(HERE.parent / "validation"))
import remote

SERVER = "/root/deploy/clarin/ops/clarin-release"
SSH = ["ssh", *remote.SSH_OPTIONS, "vps_kvm2"]
SHA = re.compile("[0-9a-f]{40}")
HISTORY = REPO.parent / ".private" / "clarin-historial"
RECEIPT = re.compile("[0-9]{8}T[0-9]{6}Z-[0-9a-f]{12}")


def git(*args):
    return subprocess.check_output(["git", *args], cwd=REPO, stderr=subprocess.PIPE)


def resolve(ref):
    return git("rev-parse", "--verify", "--end-of-options", ref + "^{commit}").decode().strip()


def changes(base, target, *, pr=None):
    check(git("merge-base", base, target).decode().strip() == base, "divergent_history")
    diff = ["diff", "--no-renames", "-z", "--name-only", base, target]
    names = git(*diff).decode().strip("\0").split("\0") if base != target else []
    paths = sorted(filter(None, names))
    added = sorted(filter(None, git(*diff, "--diff-filter=A").decode().split("\0")))
    notes = [json.loads(git("show", target + ":" + path)) for path in added if contract.note(path)]
    selection = contract.impact(paths, set(added), notes)
    contract.review_sql(selection, lambda path: git("show", target + ":" + path),
                        pr=pr, base=base, commit=target)
    return dict(base=base, commit=target, paths=paths, added=added, notes=notes, impact=selection)


def pin(pr, sha):
    check(SHA.fullmatch(sha) and resolve(sha) == sha, "full_commit_required")
    # Includes squash/rebase merges via refs/heads/main, and the original head for open PRs.
    head = git("ls-remote", "origin", f"refs/pull/{pr}/head").decode().split()
    check(head and SHA.fullmatch(head[0]), "missing_pr")
    if head[0] != sha:
        check(git("merge-base", "origin/main", sha).decode().strip() == sha
              and git("rev-parse", head[0]+"^{tree}") == git("rev-parse", sha+"^{tree}"),
              "pr_tree_or_revision_changed")


def write_package(stream, request):
    target = request["commit"]
    if "reuse" in request:
        check(RECEIPT.fullmatch(request["reuse"]), "invalid_receipt")
        payload = json.dumps(dict(**request, hashes={}), sort_keys=True).encode()
        with tarfile.open(fileobj=stream, mode="w:gz") as archive:
            member = tarfile.TarInfo(".request.json")
            member.size = len(payload)
            archive.addfile(member, io.BytesIO(payload))
        return
    files = []
    for record in git("ls-tree", "-rz", target).split(b"\0"):
        if not record:
            continue
        props, raw = record.split(b"\t", 1)
        name = raw.decode()
        if remote.allowed(name):
            mode, kind, oid = props.decode().split()
            check(mode in ("100644","100755") and kind == "blob", "nonphysical_git_entry")
            files.append((name, oid, mode == "100755"))
        elif name.startswith("backend/pkg/database/migrations/"):
            raise Blocked("migration_excluded_by_packager")
    hashes = {}
    with tarfile.open(fileobj=stream, mode="w:gz", compresslevel=2) as archive:
        def add(name, data, executable=False):
            member = tarfile.TarInfo(name)
            member.size = len(data)
            member.mode = 0o700 if executable else 0o600
            archive.addfile(member, io.BytesIO(data))
        with subprocess.Popen(["git", "cat-file", "--batch"], cwd=REPO,
                              stdin=subprocess.PIPE, stdout=subprocess.PIPE) as batch:
            for name, oid, executable in sorted(files):
                batch.stdin.write(oid.encode() + b"\n")
                batch.stdin.flush()
                found, kind, size = batch.stdout.readline().split()
                check(found.decode() == oid and kind == b"blob", "unexpected_blob")
                data = batch.stdout.read(int(size))
                check(len(data) == int(size) and batch.stdout.read(1) == b"\n", "incomplete_blob")
                hashes[name] = hashlib.sha256(data).hexdigest()
                add(name, data, executable)
            batch.stdin.close()
            check(batch.wait() == 0, "git_read_failed")
        add(".request.json", json.dumps(dict(**request, hashes=hashes), sort_keys=True).encode())


def summary(value):
    """Keep technical IDs only. Snapshots, user text and environment never leave the VPS log."""
    fields = {
        "id": RECEIPT, "reverses": RECEIPT, "reused": RECEIPT, "base": SHA, "commit": SHA,
        "source_sha256": r"[0-9a-f]{64}", "candidate": r"[0-9a-f]{64}",
        "version": r"[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}",
        "action": "analizar|preparar|publicar|revertir", "cpu_policy": "observe",
        "status": "running|blocked|failed|unconfirmed|analyzed|prepared|published|reverted|no_runtime_change",
        "phase": "[a-z_]{2,32}", "reason": "[a-zA-Z0-9_]{2,100}",
        **{k: r"[0-9]{8}T[0-9]{6}Z" for k in ("started", "updated", "finished")},
    }
    safe = {k: value[k] for k, pattern in fields.items()
            if isinstance(value.get(k), str) and re.fullmatch(pattern, value[k])}
    for k in ("pr", "monitoring", "activation_requested", "uncertain_response", "runtime_verified",
              "migration_started", "startup_cleanup_pending", "startup_cleanup_recovered"):
        if type(value.get(k)) in (int, bool):
            safe[k] = value[k]
    for section in ("cpu", "seconds", "checks"):
        if section in value:
            safe[section] = {k: v for k, v in value[section].items()
                             if re.fullmatch("[a-z0-9_]{1,48}", k) and type(v) in (float, int, bool)}
    for section in ("prior_ids", "ids"):
        if section in value:
            safe[section] = {k: v for k, v in value[section].items()
                             if re.fullmatch("[a-z0-9-]{1,48}", k) and re.fullmatch("sha256:[0-9a-f]{64}", v)}
    if "impact" in value:
        safe["impact"] = {k: [v for v in value["impact"][k] if re.fullmatch("[a-z0-9_-]{1,128}", v)]
                          for k in ("services", "migrations", "blockers")}
        if value["impact"].get("reviewed_sql_sha256") == contract.NOTICE_SQL_SHA256:
            safe["impact"]["reviewed_sql_sha256"] = contract.NOTICE_SQL_SHA256
    if "migrations" in value:
        safe["migrations"] = [{k: row[k] for k in ("id", "checksum", "status")}
                              for row in value["migrations"] if contract.SQL.fullmatch(row["id"])
                              and re.fullmatch("[a-f0-9]{64}", row["checksum"]) and row["status"] in ("pending", "applied")]
    return safe


def archive(receipt):
    check(RECEIPT.fullmatch(receipt["id"]), "invalid_receipt")
    for path in (HISTORY.parent, HISTORY):
        path.mkdir(mode=0o700, exist_ok=True)
        check(path.resolve(strict=True) == path and path.is_dir() and not path.is_symlink()
              and not path.is_relative_to(REPO) and (os.name == "nt" or not path.stat().st_mode & 0o077),
              "private_history_required")
    save(HISTORY / (receipt["id"] + ".json"), receipt)


def execute(*args, body=None):
    output = subprocess.check_output([*SSH, shlex.join([SERVER, *args])], stdin=body)
    raw = json.loads(output)
    value = [summary(item) for item in raw] if args[0] == "historial" else summary(raw)
    print(json.dumps(value, indent=2, ensure_ascii=False))
    if isinstance(value, dict) and "id" in value and value.get("finished"):
        try:
            archive(value)
        except (Blocked, OSError):
            print("Copia local pendiente. Consulta detalle con el ID. No repitas la operación.", file=sys.stderr)
    return value


def confirmed(cmd, receipt):
    expected = {"analizar": "analyzed", "preparar": "prepared", "publicar": "published", "revertir": "reverted"}
    if not receipt.get("finished") or receipt.get("action") != cmd:
        return False
    if cmd in ("publicar", "preparar") and receipt.get("status") == "no_runtime_change":
        return True
    if receipt.get("status") != expected[cmd]:
        return False
    return cmd not in ("publicar", "revertir") or (
        receipt.get("runtime_verified") is True and receipt.get("checks", {}).get("healthy") is True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    actions = parser.add_subparsers(dest="command", required=True)
    verify = actions.add_parser("validar")
    verify.add_argument("--base", required=True)
    verify.add_argument("--ref", default="HEAD")
    verify.add_argument("--pr", type=int, help="PR number for revision-specific SQL review")
    for command in ("analizar","preparar","publicar"):
        p = actions.add_parser(command)
        p.add_argument("pr", type=int)
        p.add_argument("--sha", required=True)
        p.add_argument("--reutilizar", help="ID of the verified analysis or preparation for this exact PR and SHA")
        if command != "analizar":
            p.add_argument("--qa", required=True, help="Reference of the reviewed QA for this SHA")
    actions.add_parser("historial")
    actions.add_parser("estado")
    for command in ("detalle", "revertir"):
        p = actions.add_parser(command)
        p.add_argument("receipt")
        if command == "revertir":
            p.add_argument("--confirmar-reversion", action="store_true", required=True)
    args = parser.parse_args()
    cmd = args.command
    if cmd == "validar":
        result = changes(resolve(args.base), resolve(args.ref), pr=args.pr)["impact"]
        print(json.dumps(result, ensure_ascii=False, indent=2))
        return int(bool(result["blockers"]))
    if cmd in ("estado", "historial"):
        execute(cmd)
    elif cmd in ("detalle", "revertir"):
        check(RECEIPT.fullmatch(args.receipt), "invalid_receipt")
        flags = ["--confirmar-reversion"] if cmd == "revertir" else []
        result = execute(cmd, args.receipt, *flags)
        if cmd == "revertir":
            return int(not confirmed(cmd, result))
    else:
        check(args.pr > 0, "invalid_pr_number")
        pin(args.pr, args.sha)
        base = execute("estado")["commit"]
        check(SHA.fullmatch(base), "invalid_mirror_revision")
        request = dict(pr=args.pr, **changes(base, args.sha, pr=args.pr))
        if args.reutilizar:
            request["reuse"] = args.reutilizar
        flags = []
        if cmd != "analizar":
            check(args.qa and re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9._-]{0,79}", args.qa),
                  "qa_reference_required")
            flags.extend(["--qa", args.qa])
        with tempfile.TemporaryFile() as body:
            write_package(body, request)
            body.seek(0)
            digest = hashlib.file_digest(body, "sha256").hexdigest()
            body.seek(0)
            receipt = execute(cmd, "--package", digest, *flags, body=body)
            return int(not confirmed(cmd, receipt))
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (Blocked, ValueError, OSError, subprocess.CalledProcessError) as exc:
        sys.exit(str(exc) if isinstance(exc, Blocked) else "Command failed. Inspect private history before retry.")
