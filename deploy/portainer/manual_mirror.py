"""Promote verified sources under the caller's release lock and CPU guard.

Only manifest entries belong to the mirror. Never copy or enumerate its other
contents. A failed operation can be resumed with the same four arguments.
"""
import hashlib
import json
import os
from pathlib import Path
import re
import sys

if not Path(__file__).with_name("remote.py").is_file():
    sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "validation"))
else:
    sys.path.insert(0, str(Path(__file__).resolve().parent))
from remote import allowed, file_sha, physical, verify_release_source


MANIFEST = "deployment-manifest.json"


def _require(ok, message):
    if not ok:
        raise ValueError(message)


def _manifest(root):
    physical(root, True)
    value = json.loads(physical(root / MANIFEST).read_bytes())
    hashes = value["file_sha256"]
    _require(isinstance(hashes, dict) and hashes and sorted(hashes) == sorted(value["files"])
             and re.fullmatch("[0-9a-f]{40}", value["commit"])
             and re.fullmatch("[0-9a-f]{64}", value["source_sha256"])
             and re.fullmatch("[A-Za-z0-9][A-Za-z0-9_.-]{0,127}", value["build_version"])
             and value["build_version"] != "dev"
             and all(allowed(n) and re.fullmatch("[0-9a-f]{64}", h) for n, h in hashes.items()),
             "invalid_mirror_inventory")
    return value


def _verify(root, value):
    digest = hashlib.sha256()
    for name, expected in sorted(value["file_sha256"].items()):
        data = physical(root / name).read_bytes()
        _require(hashlib.sha256(data).hexdigest() == expected, "mirror_file_changed")
        digest.update(name.encode() + b"\0" + data)
    _require(digest.hexdigest() == value["source_sha256"], "mirror_projection_changed")


def verify_current(root: Path) -> dict:
    value = _manifest(root)
    _verify(root, value)
    _require(_manifest(root) == value, "mirror_manifest_changed")
    return value


def _sync_dir(folder):
    if os.name == "posix":
        fd = os.open(folder, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
        try:
            os.fsync(fd)
        finally:
            os.close(fd)


def _parents(root, name, create=False):
    current = physical(root, True)
    for component in Path(name).parts[:-1]:
        current /= component
        if not os.path.lexists(current):
            if not create:
                return
            current.mkdir(mode=0o700)
            _sync_dir(current.parent)
        physical(current, True)


def _copy(source, destination, name, expected):
    _parents(destination, name, create=True)
    file = physical(source / name)
    data = file.read_bytes()
    _require(hashlib.sha256(data).hexdigest() == expected, "mirror_copy_input_changed")
    target = destination / name
    with target.open("xb") as stream:
        target.chmod(0o700 if file.stat().st_mode & 0o100 else 0o600)
        stream.write(data)
        stream.flush()
        os.fsync(stream.fileno())


def _publish(staged, target, *, replace):
    # For additions an unrelated file must not be replaced even if it appears
    # between the collision check and rename. The VPS supports RENAME_NOREPLACE.
    if replace:
        os.replace(staged, target)
    elif sys.platform == "linux":
        import ctypes
        libc = ctypes.CDLL(None, use_errno=True)
        if libc.renameat2(-100, os.fsencode(staged), -100, os.fsencode(target), 1) != 0:
            raise OSError(ctypes.get_errno(), "exclusive_mirror_rename_failed")
    elif os.name == "nt":
        os.rename(staged, target)  # Windows rejects an existing destination.
    else:
        raise RuntimeError("exclusive_mirror_rename_unavailable")
    _sync_dir(target.parent)
    _sync_dir(staged.parent)


def _stage(root, source, history, expected, plan, updates):
    _require(verify_current(root) == expected, "mirror_snapshot_drift")
    old = expected["file_sha256"]
    for name in updates.keys() - old.keys():
        _parents(root, name)
        _require(not os.path.lexists(root / name), "unowned_mirror_collision")
    history.mkdir(mode=0o700, exist_ok=True)
    _require(not any(history.iterdir()), "history_not_empty")
    backup, pending = history / "source", history / "pending"
    for directory in (backup, pending, history / "retired"):
        directory.mkdir(mode=0o700)
    for name, sha in {**old, MANIFEST: plan["before"]}.items():
        _copy(root, backup, name, sha)
    _require(verify_release_source(backup) == expected, "history_verification_failed")
    for name, sha in {**updates, MANIFEST: plan["after"]}.items():
        _copy(source, pending, name, sha)
    for folder in (backup, pending):
        for subdir, _, _ in os.walk(folder, topdown=False):
            _sync_dir(subdir)
    with (history / "plan.tmp").open("x") as stream:
        json.dump(plan, stream)
        stream.flush()
        os.fsync(stream.fileno())
    _publish(history / "plan.tmp", history / "plan.json", replace=False)
    _sync_dir(history.parent)


def promote(root: Path, source: Path, history: Path, expected: dict) -> dict:
    """Publish the manifest last. A new history directory is required for reversal."""
    for directory in (root, source, history.parent):
        physical(directory, True)
    for tree in (root, source):
        _require(not tree.is_relative_to(history) and not history.is_relative_to(tree), "overlapping_history")
    _require(not source.is_relative_to(root) and not root.is_relative_to(source), "overlapping_source")
    if os.path.lexists(history):
        physical(history, True)
        if os.name == "posix":
            _require(not history.stat().st_mode & 0o077, "history_not_private")
    _require(root.stat().st_dev == history.parent.stat().st_dev, "history_requires_same_filesystem")
    target = verify_release_source(source)
    old, new = expected["file_sha256"], target["file_sha256"]
    updates = {name: sha for name, sha in new.items() if old.get(name) != sha}
    backup, pending, retired = history / "source", history / "pending", history / "retired"
    journal = history / "plan.json"
    resume = os.path.lexists(journal)
    plan = dict(root=str(root), source=str(source), before=file_sha((backup if resume else root) / MANIFEST),
                after=file_sha(source / MANIFEST))
    if resume:
        _require(json.loads(physical(journal).read_bytes()) == plan, "mirror_plan_changed")
        _require(verify_release_source(backup) == expected, "history_verification_failed")
    else:
        _stage(root, source, history, expected, plan, updates)
    physical(pending, True)
    physical(retired, True)
    _require(file_sha(root / MANIFEST) in {plan["before"], plan["after"]}, "mirror_manifest_drift")
    for name, sha in sorted(updates.items()):
        _parents(pending, name)
        _parents(root, name, create=True)
        path = root / name
        if not os.path.lexists(pending / name):
            _require(file_sha(path) == sha, "installed_file_changed")
            continue
        _require(file_sha(pending / name) == sha, "staged_file_changed")
        if name in old:
            _require(file_sha(path) == old[name], "mirror_update_conflict")
        else:
            _require(not os.path.lexists(path), "unowned_mirror_collision")
        _publish(pending / name, path, replace=name in old)
    for name in sorted(old.keys() - new.keys()):
        _parents(retired, name, create=True)
        if os.path.lexists(retired / name):
            _require(file_sha(retired / name) == old[name] and not os.path.lexists(root / name),
                     "retired_file_changed")
            continue
        _require(file_sha(root / name) == old[name], "mirror_removal_conflict")
        _publish(root / name, retired / name, replace=False)
    if os.path.lexists(pending / MANIFEST):
        _verify(root, target)
        _require(file_sha(root / MANIFEST) == plan["before"]
                 and file_sha(pending / MANIFEST) == plan["after"], "mirror_commit_conflict")
        _publish(pending / MANIFEST, root / MANIFEST, replace=True)
    _require(verify_current(root) == target, "mirror_commit_failed")
    return target
