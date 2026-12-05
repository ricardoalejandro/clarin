import hashlib
import io
import json
from pathlib import Path
import tarfile
import tempfile
import unittest
from unittest.mock import patch

import migrate_aux as aux


class AuxiliaryTransferTests(unittest.TestCase):
    def test_verifier_binds_tags_and_layer_bytes_to_source_manifest(self):
        key = lambda v: "sha256:" + hashlib.sha256(v).hexdigest()
        layer, config = b"known layer", b"known config"
        manifest = json.dumps({"mediaType": "application/vnd.oci.image.manifest.v1+json",
                               "config": {"digest": key(config), "size": len(config)},
                               "layers": [{"digest": key(layer), "size": len(layer)}]}).encode()
        tag = "docker.io/clarin-migration/offline-signer:origin"
        with tempfile.TemporaryDirectory() as d, patch.dict(aux.IMAGES, {"offline-signer": key(manifest)}):
            archive = Path(d) / "image.tar"
            for stored_tag, layer_bytes in [(tag, layer), (tag, layer[::-1]), ("other", layer)]:
                with tarfile.open(archive, "w") as tf:
                    aux.archive_json(tf, "oci-layout", {"imageLayoutVersion": "1.0.0"})
                    aux.archive_json(tf, "index.json", {"manifests": [{"digest": key(manifest),
                        "size": len(manifest), "annotations": {"org.opencontainers.image.ref.name": stored_tag,
                                                               "io.containerd.image.name": stored_tag}}]})
                    for digest, blob in ((key(layer), layer_bytes), (key(config), config), (key(manifest), manifest)):
                        aux.archive_file(tf, aux.blob_name(digest), len(blob), io.BytesIO(blob))
                if stored_tag == tag and layer_bytes == layer:
                    aux.verify_image(archive, "offline-signer")
                else:
                    with self.assertRaises(ValueError):
                        aux.verify_image(archive, "offline-signer")

    def test_unauthorized_volume_member_is_refused_before_extraction(self):
        with tempfile.TemporaryDirectory() as d, patch.object(aux, "BASE", Path(d)):
            archive = Path(d) / "invalid.tar"
            with tarfile.open(archive, "w") as tf:
                aux.archive_file(tf, "codex-home/auth.json", 1, io.BytesIO(b"x"))
                aux.archive_json(tf, "manifest.json", {**dict.fromkeys(aux.MOUNTS, {}),
                                                       "codex-home/auth.json": {"size": 1}})
            with self.assertRaises(ValueError):
                aux.receive_assets(archive)
            self.assertEqual({p.name for p in Path(d).iterdir()}, {"invalid.tar"})


if __name__ == "__main__":
    unittest.main()
