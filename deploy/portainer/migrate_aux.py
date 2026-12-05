#!/usr/bin/env python3
"""Transfer pinned runtime images and offline signer assets through a private SSH pipe.

Run each end on the corresponding VPS under its migration CPU guard. Export writes
only an archive to stdout. Receive stages and verifies it before import or use.
The Codex home is never part of an export.
"""
import argparse
import hashlib
import io
import json
import os
from pathlib import Path
import re
import shutil
import socket
import stat
import subprocess
import sys
import tarfile
import tempfile


IMAGES = {
    "offline-signer": "sha256:5cfb1bc1095d749b7b22f49c9e13a8b9eeb30a338d32b0a342edbda2e2d51851",
    "codex-bridge": "sha256:97cc3cf05d4dc214e17d80fcad642203bb37d23e093f3803d2fb04a9ce8fcf89",
}
MOUNTS = {
    "signer-data": ("clarin-offline-signer", "/data"),
    "signer-auth": ("clarin-offline-signer", "/auth"),
    "offline-artifacts": ("clarin-backend", "/run/clarin-offline-artifacts"),
}
STORE = Path("/var/lib/containerd/io.containerd.content.v1.content/blobs/sha256")
BASE = Path("/root/deploy/clarin/migrate-20261130/aux")


def docker(*args):
    return subprocess.check_output(["docker", *args], stderr=subprocess.DEVNULL, text=True).strip()


def archive_file(archive, name, size, stream):
    entry = tarfile.TarInfo(name)
    entry.mode = 0o600
    entry.size = size
    archive.addfile(entry, stream)


def archive_json(archive, name, value):
    raw = json.dumps(value, separators=(",", ":")).encode()
    archive_file(archive, name, len(raw), io.BytesIO(raw))


def blob_name(digest):
    if not re.fullmatch(r"sha256:[0-9a-f]{64}", digest):
        raise ValueError("Invalid image descriptor")
    return "blobs/sha256/" + digest[7:]


def descriptors(manifest):
    if manifest.get("mediaType") != "application/vnd.oci.image.manifest.v1+json":
        raise ValueError("Expected immutable OCI image manifest")
    return [manifest["config"], *manifest["layers"]]


def export_image(part):
    digest = IMAGES[part]
    if docker("inspect", "-f", "{{.Image}}", "clarin-" + part) != digest:
        raise ValueError("Running source image changed; review its identity")
    raw = (STORE / digest[7:]).read_bytes()
    if hashlib.sha256(raw).hexdigest() != digest[7:]:
        raise ValueError("Invalid source manifest")
    manifest = json.loads(raw)
    name = "docker.io/clarin-migration/" + part + ":origin"
    index = {"schemaVersion": 2, "mediaType": "application/vnd.oci.image.index.v1+json", "manifests": [{
        "mediaType": manifest["mediaType"], "digest": digest, "size": len(raw),
        "annotations": {"io.containerd.image.name": name, "org.opencontainers.image.ref.name": name},
        "platform": {"architecture": "amd64", "os": "linux"}}]}
    with tarfile.open(fileobj=sys.stdout.buffer, mode="w|") as arc:
        archive_json(arc, "oci-layout", {"imageLayoutVersion": "1.0.0"})
        archive_json(arc, "index.json", index)
        archive_file(arc, blob_name(digest), len(raw), io.BytesIO(raw))
        seen = {digest}
        for desc in descriptors(manifest):
            name = blob_name(desc["digest"])
            if desc["digest"] in seen:
                continue
            path = STORE / name.rsplit("/", 1)[-1]
            if path.is_symlink() or not path.is_file() or path.stat().st_size != desc["size"]:
                raise ValueError("Image layer unavailable")
            with path.open("rb") as f:
                archive_file(arc, name, desc["size"], f)
            seen.add(desc["digest"])


def verify_image(archive, part):
    with tarfile.open(archive, "r:") as arc:
        members = arc.getmembers()
        if len(members) > 128 or len(set(m.name for m in members)) != len(members):
            raise ValueError("Invalid OCI member list")
        if not all(m.isfile() for m in members):
            raise ValueError("Unexpected OCI member type")
        root = IMAGES[part]
        name = blob_name(root)
        if arc.getmember(name).size > 1024 * 1024 or arc.getmember("index.json").size > 8192:
            raise ValueError("Oversized OCI metadata")
        manifest = json.load(arc.extractfile(name))
        index = json.load(arc.extractfile("index.json"))
        descriptor, = index["manifests"]
        tag = "docker.io/clarin-migration/" + part + ":origin"
        if descriptor["digest"] != root or descriptor["annotations"] != {
                "io.containerd.image.name": tag, "org.opencontainers.image.ref.name": tag}:
            raise ValueError("Unexpected OCI reference")
        expected = {blob_name(r["digest"]): r["size"] for r in descriptors(manifest)}
        expected[name] = descriptor["size"]
        if {m.name for m in members} != {"oci-layout", "index.json", *expected}:
            raise ValueError("Unexpected OCI archive contents")
        for name, size in expected.items():
            with arc.extractfile(name) as stream:
                digest = hashlib.file_digest(stream, "sha256").hexdigest()
            if arc.getmember(name).size != size or digest != name.rsplit("/", 1)[1]:
                raise ValueError("OCI blob verification failed")


def file_record(path):
    st = path.lstat()
    if not stat.S_ISREG(st.st_mode) or st.st_nlink != 1 or os.listxattr(path):
        raise ValueError("Unsupported offline asset attributes")
    with path.open("rb") as f:
        digest = hashlib.file_digest(f, "sha256").hexdigest()
    return {"size": st.st_size, "uid": st.st_uid, "gid": st.st_gid,
            "mode": stat.S_IMODE(st.st_mode), "sha256": digest}


def collect_mounts(root=None):
    records, sources = {}, {}
    for group, (container, dest) in MOUNTS.items():
        if root is None:
            mounts = json.loads(docker("inspect", "-f", "{{json .Mounts}}", container))
            m, = [m for m in mounts if m["Destination"] == dest]
            directory = Path(m["Source"])
        else:
            directory = root / group
        if directory.resolve() != directory or not directory.is_dir() or os.listxattr(directory):
            raise ValueError("Unsupported offline asset directory")
        st = directory.stat()
        records[group] = {"uid": st.st_uid, "gid": st.st_gid, "mode": stat.S_IMODE(st.st_mode)}
        for path in sorted(directory.iterdir()):
            name = group + "/" + path.name
            records[name] = file_record(path)
            sources[name] = path
    return records, sources


def export_assets():
    records, sources = collect_mounts()
    with tarfile.open(fileobj=sys.stdout.buffer, mode="w|") as arc:
        for name, path in sources.items():
            with path.open("rb") as f:
                archive_file(arc, name, records[name]["size"], f)
        archive_json(arc, "manifest.json", records)


def receive_assets(archive):
    with tarfile.open(archive, "r:") as arc, tempfile.TemporaryDirectory(dir=BASE) as staging:
        stage = Path(staging)
        members = arc.getmembers()
        if not all(m.isfile() for m in members) or len(members) > 160:
            raise ValueError("Unexpected offline archive entries")
        if arc.getmember("manifest.json").size > 32768:
            raise ValueError("Oversized asset manifest")
        records = json.load(arc.extractfile("manifest.json"))
        names = [m.name for m in members if m.name != "manifest.json"]
        if len(set(names)) + 1 != len(members) or set(records) != set(names) | set(MOUNTS):
            raise ValueError("Asset manifest mismatch")
        for group in MOUNTS:
            (stage / group).mkdir(mode=0o700)
        for name in names:
            parts = name.split("/")
            if len(parts) != 2 or parts[0] not in MOUNTS or parts[1] in ("", ".", ".."):
                raise ValueError("Invalid offline asset path")
            entry, spec = arc.getmember(name), records[name]
            if entry.size != spec["size"]:
                raise ValueError("Asset size mismatch")
            fn = stage / name
            with arc.extractfile(entry) as src, fn.open("xb") as out:
                shutil.copyfileobj(src, out)
            os.chown(fn, spec["uid"], spec["gid"])
            os.chmod(fn, spec["mode"])
        for group in MOUNTS:
            os.chown(stage / group, records[group]["uid"], records[group]["gid"])
            os.chmod(stage / group, records[group]["mode"])
        if collect_mounts(stage)[0] != records:
            raise ValueError("Offline asset digest or permissions differ")
        for group in MOUNTS:
            dest = BASE / group
            if dest.is_symlink():
                raise ValueError("Unsafe destination")
            if dest.exists():
                staged = stage / group
                fields = lambda p: (p.stat().st_uid, p.stat().st_gid, stat.S_IMODE(p.stat().st_mode))
                if fields(dest) != fields(staged) or {p.name: file_record(p) for p in dest.iterdir()} != {
                        p.name: file_record(p) for p in staged.iterdir()}:
                    raise ValueError("Existing offline assets differ, preserving them")
        for group in MOUNTS:
            if not (BASE / group).exists():
                (stage / group).rename(BASE / group)
    print(json.dumps({"verified_assets": len(names), "bytes": sum(records[n]["size"] for n in names)}))


def receive(part):
    if BASE.resolve() != BASE:
        raise ValueError("Unsafe migration directory")
    BASE.mkdir(mode=0o700, parents=True, exist_ok=True)
    if BASE.stat().st_mode & 0o077:
        raise ValueError("Migration workspace must be private")
    with tempfile.NamedTemporaryFile(dir=BASE) as f:
        transferred = 0
        while block := sys.stdin.buffer.read(262144):
            transferred += len(block)
            if transferred > 640 * 1024**2:
                raise ValueError("Transfer exceeds expected size")
            f.write(block)
        f.flush()
        if part == "offline-assets":
            receive_assets(f.name)
        else:
            verify_image(f.name, part)
            tag = "clarin-migration/" + part + ":origin"
            existing = subprocess.run(["docker", "image", "inspect", "-f", "{{.Id}}", tag],
                                      capture_output=True, text=True)
            if existing.returncode == 0 and existing.stdout.strip() != IMAGES[part]:
                raise ValueError("The reserved destination image tag is already in use")
            if existing.returncode != 0:
                docker("image", "load", "--input", f.name)
            if docker("image", "inspect", "-f", "{{.Id}}", tag) != IMAGES[part]:
                raise ValueError("Imported image identity differs")
            print(json.dumps({"verified_tag": tag, "image": IMAGES[part], "bytes": transferred}))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["export", "receive"])
    parser.add_argument("part", choices=[*IMAGES, "offline-assets"])
    args = parser.parse_args()
    os.umask(0o077)
    if os.geteuid() != 0 or socket.gethostname() != (
            "srv1095953" if args.action == "export" else "srv2210725"):
        raise ValueError("Unexpected migration host")
    if args.action == "receive":
        receive(args.part)
    elif args.part == "offline-assets":
        export_assets()
    else:
        export_image(args.part)


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        # The stream and any filenames/credential material remain private.
        print("Auxiliary transfer failed: " + type(error).__name__, file=sys.stderr)
        raise SystemExit(1)
