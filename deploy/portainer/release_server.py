#!/usr/bin/env python3
"""Trusted operator installed separately from PR sources. Only explicit commands switch versions."""
from contextlib import contextmanager
from datetime import datetime, timezone
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tarfile
import time
from uuid import uuid4

from release_guard import (BASE, HOME, PARENT_STATE, Blocked, check, host, private, read, run, save,
                           production_admit as admit, production_monitor)
import manual_database as database
import manual_mirror as mirror
import manual_stack as stack
import release_manifest as rules
import remote
import release_guard as resources

ROOT = BASE / "releases/manual"
HISTORY = BASE / "historial"
SOURCE = BASE / "source"
BUNDLE = BASE / "qa-tools/mcp-events-build-9f4a24f"
ID = re.compile(r"\d{8}T\d{6}Z-[0-9a-f]{12}")
HEX = re.compile("[0-9a-f]{64}")
COMMANDS = ("analizar", "preparar", "publicar", "revertir")
LIMIT = 256 * 1024 * 1024


def utc():
    return datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")


def checkpoint(job, **fields):
    path = job / "receipt.json"
    old = read(path) if path.exists() else {}
    save(path, {**old, **fields, "updated": utc()})


@contextmanager
def phase(job, name):
    started = time.monotonic()
    checkpoint(job, phase=name)
    try:
        yield
    finally:
        durations = read(job / "receipt.json").get("seconds", {})
        durations[name] = round(time.monotonic() - started, 2)
        checkpoint(job, seconds=durations)


def job_path(key):
    check(ID.fullmatch(key), "invalid_receipt")
    return HISTORY / key


def unpack(package, source):
    """Never use archive paths as commands or accept links, traversal, devices or duplicates."""
    source.mkdir(mode=0o700)
    hashes = {}
    metadata = None
    size = 0
    with tarfile.open(package, "r|gz") as stream:
        for member in stream:
            name = member.name
            size += member.size
            check(member.isreg() and member.size >= 0 and size <= 4 * LIMIT and
                  len(hashes) < 50000 and name not in hashes and metadata is None,
                  "invalid_archive")
            if name == ".request.json":
                check(member.size < 16*1024**2, "oversize_inventory")
                metadata = json.load(stream.extractfile(member))
                continue
            check(remote.allowed(name) and name not in (".", ".."), "forbidden_candidate_file")
            target = source / name
            target.parent.mkdir(parents=True, exist_ok=True)
            content = stream.extractfile(member).read()
            with target.open("xb") as f:
                f.write(content)
            target.chmod(0o700 if member.mode & 0o100 else 0o600)
            hashes[name] = hashlib.sha256(content).hexdigest()
    check(metadata and metadata.pop("hashes") == hashes and bool(hashes) != ("reuse" in metadata),
          "incomplete_archive")
    return metadata, hashes


def materialize(job, old):
    working = job / "candidate"
    meta, hashes = unpack(job / "source.tgz", working)
    check(meta["base"] == old["commit"] and re.fullmatch("[a-f0-9]{40}", meta["commit"])
          and type(meta["pr"]) is int and meta["pr"] > 0, "wrong_production_base")
    delta = set(meta["paths"])
    added = set(meta["added"])
    cached = None
    if "reuse" in meta:
        cached = read(job_path(meta["reuse"]) / "receipt.json")
        check(cached.get("finished") and (cached["action"], cached["status"]) in
              {("analizar", "analyzed"), ("preparar", "prepared")}
              and cached["id"] == meta["reuse"] and HEX.fullmatch(cached["candidate"])
              and all(cached[k] == meta[k] for k in ("base", "pr", "commit"))
              and cached["files"] == sorted(delta) and not cached["impact"]["blockers"],
              "unrelated_or_incomplete_receipt")
        working.rmdir()  # Metadata-only request. Never remove the cached source.
        working = ROOT / cached["candidate"] / "source"
        verified = remote.verify_release_source(working)
        hashes = verified["file_sha256"]
        checkpoint(job, reused=meta["reuse"])
    check(added <= delta and all(n in hashes and n not in old["file_sha256"]
          for n in added if n.startswith((rules.CHANGES, rules.MIGRATIONS))), "invalid_addition_inventory")
    notes = [read(working / n) for n in sorted(added) if rules.note(n)]
    selected = rules.impact(delta, added, notes)
    rules.review_sql(selected, lambda path: (working / path).read_bytes(),
                     pr=meta["pr"], base=old["commit"], commit=meta["commit"])
    check(meta["impact"] == selected and notes == meta["notes"], "manifest_disagreement")
    prior = old["file_sha256"]
    # A legacy projection may have omitted tests and QA-only config. No hidden
    # runtime change is admitted even when a client accidentally omits the delta.
    changed = {p for p in set(hashes) | set(prior) if hashes.get(p) != prior.get(p)}
    unexplained = sorted(p for p in changed - delta
                         if p.startswith(("backend/", "frontend/", "codex-bridge/", "offline-signer/", rules.CHANGES)))
    if unexplained:
        selected["blockers"].append("runtime_diff_outside_git_delta")
    if cached:
        source_sha = verified["source_sha256"]
    else:
        digest = hashlib.sha256()
        for name in sorted(hashes):
            digest.update(name.encode() + b"\0")
            digest.update((working / name).read_bytes())
        source_sha = digest.hexdigest()
    # Never trust the submitted SHA or the client's review alone. Recheck the
    # full source digest from the verified inventory, including on cache reuse.
    if "reviewed_sql_sha256" in selected:
        inventory_sha = hashlib.sha256(json.dumps(hashes, sort_keys=True).encode()).hexdigest()
        if source_sha != rules.NOTICE_SOURCE_SHA256 or inventory_sha != rules.NOTICE_INVENTORY_SHA256:
            selected["blockers"].append("reviewed_source_mismatch")
    commit = meta["commit"]
    version = "pr%d-%s" % (meta["pr"], commit[:12]) if "frontend" in selected["services"] else old["build_version"]
    manifest = dict(commit=commit, application_commit=commit, base_commit=meta["base"],
                    files=sorted(hashes), file_sha256=hashes, source_sha256=source_sha,
                    build_version=version)
    if not cached:
        save(working / mirror.MANIFEST, manifest)
        remote.verify_release_source(working)
    recipe = hashlib.sha256()
    for name in ("build.sh", "Dockerfile.backend", "Dockerfile.frontend", "buildkitd.toml", "remote.py"):
        recipe.update((HOME / name).read_bytes())
    key = hashlib.sha256((commit + meta["base"] + source_sha + version + recipe.hexdigest()).encode()).hexdigest()
    if cached:
        check(key == cached["candidate"] and source_sha == cached["source_sha256"] and verified == manifest
              and selected == cached["impact"], "cached_inputs_changed")
    root = private(private(ROOT) / key)
    if cached:
        check(working == root / "source", "unexpected_candidate_location")
    elif (root / "source").exists():
        check(remote.verify_release_source(root / "source") == manifest, "prepared_tree_changed")
        shutil.rmtree(working)
    else:
        working.rename(root / "source")
    (job / "source.tgz").unlink()
    checkpoint(job, pr=meta["pr"], commit=commit, base=meta["base"], version=version,
               impact=selected, source_sha256=source_sha, candidate=key,
               files=sorted(delta), unexplained=unexplained)
    return root, selected, manifest


def build(root, service, manifest, state):
    path = root / "artifacts" / (service + ".json")
    tag = "pr-" + root.name[:24]
    carrier = read(BUNDLE / "release-inputs.json")["carrier_image_id"]
    check(stack.DIGEST.fullmatch(carrier), "invalid_carrier")
    if not path.exists():
        spec = dict(PATH="/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", HOME="/root",
                    CLARIN_RELEASE_ROOT=str(root), CLARIN_RECIPE_ROOT=str(HOME), CLARIN_IMAGE_TAG=tag,
                    CLARIN_RELEASE_JOB=state.name.removeprefix("cpu-manual-"),
                    CLARIN_GUARD_STATE_DIR=str(state), CLARIN_PRODUCTION_MONITOR="1",
                    CLARIN_BUILDKIT_IMAGE=carrier, CLARIN_BUILDKIT_BUNDLE=str(BUNDLE / "buildkit-v0.35.1"))
        admit(state)
        with (root / (service + ".log")).open("ab") as log:
            subprocess.run(["bash", HOME / "build.sh", "--only", service], cwd="/", env=spec,
                           stdout=log, stderr=subprocess.STDOUT, check=True)
    proof = read(path)
    ref = "clarin-release/" + service + ":" + tag
    check(proof["image"] == ref and proof["service"] == service and proof["status"] == "loaded_and_verified"
          and proof["buildkit_image"] == carrier and HEX.fullmatch(proof["archive_sha256"])
          and proof["recipe_sha256"] == remote.file_sha(HOME / ("Dockerfile." + service))
          and all(proof[k] == manifest[k] for k in ("commit","source_sha256","build_version")),
          "invalid_image_receipt")
    image = json.loads(stack._docker("image","inspect",ref))[0]
    labels = image["Config"]["Labels"]
    check(image["Id"] == proof["image_id"] and labels["io.clarin.source-sha256"] == manifest["source_sha256"]
          and labels["org.opencontainers.image.revision"] == manifest["commit"]
          and labels["io.clarin.build-version"] == manifest["build_version"], "artifact_replaced")
    return proof


def activate(job, state, before, target, catalog):
    save(job / "live-before.json", before)
    save(job / "plan.json", target)
    def gate():
        admit(state)

    rollback = target.get("rollback", False)
    if not rollback and catalog:
        with phase(job, "migrate"):
            admit(state)
            check(stack.snapshot() == before, "drift_before_migration")
            checkpoint(job, migration_started=True)
            status = database.migrate(target["ids"]["backend"], catalog, "pending", lambda: admit(state))
            checkpoint(job, migrations=status)
    with phase(job, "startup"):
        gate()
        checkpoint(job, activation_requested=True)
        try:
            stack.apply(before, target, gate)
        except stack.UncertainActivation:
            # A lost PUT response is reconciled using reads only.
            checkpoint(job, uncertain_response=True)
        result = stack.verify(before, target, gate)
        if catalog and not rollback:
            verified = database.migrate(target["ids"]["backend"], catalog, "status", gate)
            check(all(m["status"] == "applied" for m in verified), "pending_after_activation")
        checkpoint(job, checks=result)
    checkpoint(job, runtime_verified=True)


def perform(job, state, args):
    admit(state)
    with phase(job, "preflight"):
        old = mirror.verify_current(SOURCE)
        before = stack.snapshot()
        if args.action != "revertir":
            check(old["build_version"] == before["version"], "source_and_stack_version_differ")
        save(job / "live-before.json", before)
        checkpoint(job, prior_ids=before["ids"], base=old["commit"])
    if args.action == "revertir":
        previous = job_path(args.receipt)
        rec = read(previous / "receipt.json")
        check(rec["action"] == "publicar" and rec.get("activation_requested")
              and rec["impact"]["compatible"] and old["commit"] in (rec["base"], rec["commit"]),
              "incompatible_or_unrelated_rollback")
        baseline, proposed = read(previous / "live-before.json"), read(previous / "plan.json")
        expected_version = baseline["version"] if old["commit"] == rec["base"] else proposed["version"]
        check(old["build_version"] == expected_version, "cannot_identify_rollback_mirror")
        target = stack.rollback_plan(baseline, proposed, before)
        checkpoint(job, reverses=args.receipt, pr=rec["pr"], commit=rec["base"], ids=target["ids"])
        previous_source = previous / "mirror/source"
        if old["commit"] != rec["base"]:
            check(mirror.verify_current(previous_source)["commit"] == rec["base"], "prior_source_missing")
        activate(job, state, before, target, [])
        if old["commit"] != rec["base"]:
            with phase(job, "mirror"):
                mirror.promote(SOURCE, previous_source, job / "mirror", old)
        return "reverted"
    with phase(job, "inventory"):
        root, selected, manifest = materialize(job, old)
    if args.action == "analizar" or selected["blockers"]:
        return "blocked" if selected["blockers"] else "analyzed"
    if not selected["services"]:
        return "no_runtime_change"
    check(stack._healthy(before["runtime"]), "unhealthy_baseline")
    proofs = {}
    for service in ("backend", "frontend"):
        if service not in selected["services"]:
            continue
        with phase(job, service):
            proofs[service] = build(root, service, manifest, state)
        checkpoint(job, images={n: {k:p[k] for k in ("image","image_id","archive_sha256")}
                                for n,p in proofs.items()})
    refs = {s: proof["image"] for s, proof in proofs.items()}
    refs["mcp-file-egress"] = refs["backend"]
    target = stack.plan(before, refs, manifest["build_version"])
    check(all(target["ids"][s] == p["image_id"] for s,p in proofs.items()), "image_id_changed")
    checkpoint(job, ids=target["ids"])
    with phase(job, "catalog"):
        gate = lambda: admit(state)
        image = target["ids"]["backend"]
        catalog = database.validate_catalog(root / "source", image, gate)
        rows = database.migrate(image, catalog, "status", gate)
        check({m["id"] for m in rows if m["status"] == "pending"} <= set(selected["migrations"]),
              "unexpected_pending_migrations")
        checkpoint(job, migrations=rows)
    if args.action == "preparar":
        return "prepared"
    check(args.action == "publicar", "manual_publication_required")
    activate(job, state, before, target, catalog)
    with phase(job, "mirror"):
        check(mirror.promote(SOURCE, root / "source", job / "mirror", old) == manifest, "mirror_update_failed")
    return "published"


def worker(job):
    args = argparse.Namespace(**read(job / "action.json"))
    state = BASE / "logs" / ("cpu-manual-" + job.name)
    check("/clarinbuild.slice/" in Path("/proc/self/cgroup").read_text(), "unguarded_worker")
    try:
        if args.package:
            with phase(job, "transfer"):
                receive(sys.stdin.buffer, job / "source.tgz", args.package)
        result = perform(job, state, args)
        checkpoint(job, status=result)
    except Exception as e:
        reason = str(e) if isinstance(e, (Blocked, stack.StackError)) else type(e).__name__
        uncertain = read(job / "receipt.json").get("activation_requested")
        checkpoint(job, status="unconfirmed" if uncertain else "failed", reason=reason)


def receive(stream, path, expected):
    checksum = hashlib.sha256()
    with path.open("xb") as out:
        while block := stream.read(65536):
            check(out.tell() + len(block) <= LIMIT, "oversized_transfer")
            out.write(block)
            checksum.update(block)
    check(checksum.hexdigest() == expected, "transfer_incomplete")


def owner(job):
    args = argparse.Namespace(**read(job / "action.json"))
    try:
        # Never adopt a pending shared limit or a frozen legacy operation.
        check(not PARENT_STATE.exists(), "legacy_quota_cleanup_pending")
        with production_monitor(job) as state:
            admit(state)
            run("systemd-run", "--quiet", "--pipe", "--wait", "--collect",
                "--unit=clarin-manual-worker-" + job.name, "--slice=clarinbuild.slice",
                "--property=UMask=0077", "--property=KillMode=control-group",
                "--working-directory=" + str(HOME), sys.executable, "-B", __file__, "_worker", job.name,
                stdin=sys.stdin.buffer if args.package else subprocess.DEVNULL)
            check(read(job / "receipt.json")["status"] != "running", "worker_outcome_missing")
    except Exception as e:
        rec = read(job / "receipt.json")
        checkpoint(job, status="unconfirmed" if rec.get("activation_requested") else "failed",
                   reason=str(e) if isinstance(e, Blocked) else type(e).__name__)
    if (job / "cpu.json").exists():
        d = read(job / "cpu.json")
        checkpoint(job, cpu={k:v for k,v in d.items() if k.endswith(("_average","_peak"))
                   or k in ("samples","lost_measurements","crossings55","crossings60","sample_interval")})
    checkpoint(job, finished=utc())


def qa_command(state, args, source):
    """QA never receives production build flags or recipes from the synchronized files."""
    carrier = read(BUNDLE / "release-inputs.json")["carrier_image_id"]
    check(stack.DIGEST.fullmatch(carrier), "invalid_carrier")
    bundle = BUNDLE / "buildkit-v0.35.1"
    env = ["env", "-i", "HOME=/root", "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
           f"CLARIN_QA_SOURCE_DIR={source}", f"CLARIN_QA_RECIPE_ROOT={HOME}",
           "CLARIN_IMAGE_TAG=" + state.name.removeprefix("cpu-manual-"),
           f"CLARIN_BUILDKIT_BUNDLE={bundle}", f"CLARIN_BUILDKIT_IMAGE={carrier}"]
    command = ["/bin/bash", str(HOME / "build.sh")]
    if args.limitar_cpu is not None:
        env.extend([f"CLARIN_GUARD_STATE_DIR={state}", f"CLARIN_GUARD_SCRIPT={resources.GUARD}",
                    f"CLARIN_COMPILE_BUDGET={args.limitar_cpu}"])
        command.append("--limitar-cpu")
    if args.only:
        command.extend(["--only", args.only])
    return env + command


def qa(argv):
    """Use the shared operation lock, private QA tree and one-shot CPU policy."""
    parser = argparse.ArgumentParser(prog="clarin-release qa", allow_abbrev=False)
    actions = parser.add_subparsers(dest="action", required=True)
    actions.add_parser("status")
    actions.add_parser("sync").add_argument("checksum")
    build_parser = actions.add_parser("build", allow_abbrev=False)
    build_parser.add_argument("--only", choices=("backend", "frontend", "offline-signer", "codex-bridge"))
    build_parser.add_argument("--limitar-cpu", type=int, choices=range(5, 61), metavar="PORCENTAJE")
    args = parser.parse_args(argv)
    if args.action == "status":
        group = resources.GROUP
        quota = group / "cpu.max"
        return dict(default_cpu_policy="observe", monitoring=resources.OWNER.exists(),
                    cpu_max=quota.read_text().strip() if quota.exists() else "max",
                    frozen=(group / "cgroup.freeze").read_text().strip() == "1")
    check(not PARENT_STATE.exists(), "legacy_quota_cleanup_pending")
    budget = getattr(args, "limitar_cpu", None)
    source = BASE / "qa/manual-source"
    check(source.parent.resolve() == source.parent and source.resolve() == source, "unsafe_qa_source")
    job = private(BASE / "logs" / ("qa-" + utc() + "-" + uuid4().hex[:12]))
    with resources.monitored(job, budget=budget) as state:
        resources.admit(state)
        if args.action == "sync":
            check(HEX.fullmatch(args.checksum), "invalid_qa_checksum")
            private(source)
            if any(source.iterdir()):
                remote.verify_release_source(source)
            package = job / "qa.tar"
            try:
                receive(sys.stdin.buffer, package, args.checksum)
                run("systemd-run", "--quiet", "--pipe", "--wait", "--collect", "--slice=clarinbuild.slice",
                    "--property=UMask=0077", "--property=KillMode=control-group", "--working-directory=/",
                    sys.executable, "-I", "-B", "-c", remote.EXTRACT_SCRIPT, package, source, args.checksum)
            finally:
                package.unlink(missing_ok=True)
            remote.verify_release_source(source)
        else:
            check(source.is_dir(), "qa_sync_required")
            remote.verify_release_source(source)
            command = qa_command(state, args, source)
            with (job / "build.log").open("xb") as log:
                if budget is None:
                    task = ["systemd-run", "--quiet", "--pipe", "--wait", "--collect", "--slice=clarinbuild.slice",
                            "--property=UMask=0077", "--property=KillMode=control-group", "--working-directory=/"]
                else:
                    task = [sys.executable, str(resources.GUARD), "--state-dir", str(state), "run", "--cwd", "/", "--"]
                subprocess.run(task + command, stdout=log, stderr=subprocess.STDOUT, check=True)
    metrics = read(job / "cpu.json")
    return dict(action=args.action, job=job.name, cpu_policy="observe" if budget is None else "limited",
                cpu={k: metrics.get(k) for k in ("cpu_average", "cpu_peak", "samples", "lost_measurements")})


def main():
    host()
    if sys.argv[1:2] == ["qa"]:
        return qa(sys.argv[2:])
    if len(sys.argv) == 3 and sys.argv[1] in ("_owner", "_worker"):
        job = job_path(sys.argv[2])
        check(read(job / "receipt.json")["status"] == "running", "cannot_replay_job")
        return (owner if sys.argv[1] == "_owner" else worker)(job)
    parser = argparse.ArgumentParser()
    parser.add_argument("action", choices=(*COMMANDS, "estado", "historial", "detalle"))
    parser.add_argument("receipt", nargs="?")
    parser.add_argument("--package")
    parser.add_argument("--confirmar-reversion", action="store_true")
    parser.add_argument("--qa")
    args = parser.parse_args()
    if args.action == "estado":
        m = read(SOURCE / mirror.MANIFEST)
        return dict(commit=m["commit"], version=m["build_version"],
                    monitoring=Path("/run/clarin-preserve-work-owner.json").exists())
    if args.action == "detalle":
        return read(job_path(args.receipt) / "receipt.json")
    if args.action == "historial":
        return [{k:r[k] for k in ("id","pr","action","status","phase","commit","updated") if k in r}
                for r in (read(p) for p in sorted(HISTORY.glob("*/receipt.json"), reverse=True))]
    if args.action == "revertir":
        check(args.confirmar_reversion and args.receipt and ID.fullmatch(args.receipt)
              and not args.package, "explicit_rollback_required")
    else:
        check(args.package and HEX.fullmatch(args.package), "missing_source_package")
        if args.action != "analizar":
            check(args.qa and re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9._-]{0,79}", args.qa), "qa_required")
    private(HISTORY)
    job = private(job_path(utc() + "-" + uuid4().hex[:12]))
    save(job / "action.json", vars(args))
    checkpoint(job, id=job.name, action=args.action, status="running", cpu_policy="observe", qa=args.qa, started=utc())
    run("systemd-run", "--quiet", "--pipe", "--wait", "--collect", "--unit=clarin-manual-" + job.name,
        "--property=UMask=0077", "--property=MemoryHigh=4G",
        sys.executable, "-B", __file__, "_owner", job.name,
        stdin=sys.stdin.buffer if args.package else subprocess.DEVNULL)
    rec = read(job / "receipt.json")
    check(rec.get("finished"), "pending_owner")
    return {k:v for k,v in rec.items() if k not in ("files", "unexplained")}


if __name__ == "__main__":
    try:
        print(json.dumps(main(), ensure_ascii=False))
    except Exception as e:
        sys.exit(str(e) if isinstance(e, Blocked) else "Inspect manual history before retrying")
