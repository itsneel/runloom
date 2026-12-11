"""Offline retention tests. All registry and GitHub mutations use fixtures."""
import contextlib
import importlib.util
import io
import json
import os
import sys
import unittest
from pathlib import Path
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("prune", Path(__file__).resolve().parents[1] / "prune-release-artifacts.py")
prune = importlib.util.module_from_spec(spec)
spec.loader.exec_module(prune)


def release(tag, **overrides):
    return {"id": 10, "tag_name": "v" + tag, "draft": False, "prerelease": "-" in tag, **overrides}


def image(id_, *tags):
    return {"id": id_, "name": f"sha256:{id_:064x}", "metadata": {"container": {"tags": list(tags)}}}


class RetentionTest(unittest.TestCase):
    def test_numeric_order_channel_and_minimum(self):
        tags = {"1.0.0", "1.0.0-rc.2", "1.0.0-rc.10", "1.0.0-preview.1", "1.1.0-rc.1", "dev"}
        self.assertEqual(prune.older_versions(tags, "rc", 2), {"1.0.0-rc.2"})
        with self.assertRaises(ValueError):
            prune.older_versions(tags, "rc", 0)

    def test_shared_latest_immutable_and_draft(self):
        releases = [release(f"1.0.{n}") for n in range(5)]
        releases += [release("0.1.0", immutable=True), release("2.0.0", draft=True)]
        versions = [image(1, "1.0.0", "latest"), image(2, "1.0.1", "1.0.4"),
                    image(3, "1.0.2"), image(4, "0.1.0"), image(5), image(6, "build-5-arm64")]
        expired, delete, shared = prune.plan(releases, {"app": versions}, "stable", 1, "1.0.3")
        self.assertEqual(expired, {"1.0.1", "1.0.2"})
        self.assertEqual(delete, [("app", 3, ["1.0.2"])])
        self.assertEqual(shared, [("app", ["1.0.1", "1.0.4"])])

    def test_preview_without_release_or_git_tag(self):
        p = "0.5.0-preview."
        versions = [image(1, p+"1"), image(2, p+"3"), image(3, "0.5.0-rc.1")]
        expired, delete, _ = prune.plan([], {"charts/runloom": versions}, "preview", 1, None)
        self.assertEqual(expired, {p+"1"})
        self.assertEqual(delete, [("charts/runloom", 1, [p+"1"])])

    def test_expired_index_only_loses_exclusive_builds(self):
        versions = [image(1, "1.0.0-preview.1"), image(2, "build-123-amd64"),
                    image(3, "build-123-arm64"), image(4, "2.0.0-rc.1"),
                    image(5), image(6, "build-999-amd64"),
                    image(7, "build-123-arm64", "manual-pin")]
        digests = {v["id"]: v["name"] for v in versions}
        graph = {digests[1]: {digests[2], digests[3], digests[7]},
                 digests[4]: {digests[5]}, digests[5]: {digests[3]}}
        deleting = [("app", 1, ["1.0.0-preview.1"])]
        with patch.object(prune, "manifest_children", side_effect=lambda _, d: graph.get(d, set())):
            self.assertEqual(prune.include_builds("app", versions, deleting),
                             [("app", 2, ["build-123-amd64"]), *deleting])
            # A retained index can also refer to the expired index itself.
            graph[digests[5]].add(digests[1])
            self.assertEqual(prune.include_builds("app", versions, deleting), [])

    def test_manifest_reader_fails_closed_and_accepts_both_index_formats(self):
        digest = image(1)["name"]
        for media in prune.INDEX_TYPES:
            manifest = {"mediaType": media, "manifests": [{"digest": digest}]}
            with patch.object(prune.subprocess, "check_output", return_value=json.dumps(manifest)):
                self.assertEqual(prune.manifest_children("app", digest), {digest})
        for manifest in [{"mediaType": "unknown"}, {"mediaType": next(iter(prune.INDEX_TYPES))}]:
            with patch.object(prune.subprocess, "check_output", return_value=json.dumps(manifest)):
                with self.assertRaises(ValueError):
                    prune.manifest_children("app", digest)

    def test_cli_removes_only_selected_artifacts_and_retries(self):
        releases = [release("1.0.0"), release("2.0.0", id=20)]
        assets = [{"id": 6, "name": "runloom-1.0.0.tgz"},
                  {"id": 7, "name": "runloom-ingress-1.0.0.tgz"},
                  {"id": 8, "name": "image-digests.tsv"}]
        repo = "repos/itsneel/runloom/releases"
        pkgs = {f"users/itsneel/packages/container/{name}/versions":
                [image(1, "1.0.0"), image(2, "2.0.0", "latest")]
                for name in ["runloom-worker", "charts%2Frunloom", "charts%2Frunloom-ingress"]}

        worker = pkgs["users/itsneel/packages/container/runloom-worker/versions"]
        worker.extend([image(3, "build-123-amd64"), image(4, "build-123-arm64")])
        graph = {image(1)["name"]: {image(3)["name"], image(4)["name"]}}

        def api(path, pages=False):
            url = path.split("?")[0]
            if url == repo: return releases
            if url == repo+"/latest": return releases[1]
            if url == repo+"/10/assets": return assets
            if pages: return pkgs[url]
            parent, id_ = url.rsplit("/", 1)
            return next(item for item in pkgs[parent] if item["id"] == int(id_))

        def delete(path):
            parent, id_ = path.rsplit("/", 1)
            items = assets if parent == repo+"/assets" else pkgs[parent]
            items[:] = [v for v in items if v["id"] != int(id_)]

        with patch.object(prune, "api", api), patch.object(prune, "delete", side_effect=delete) as remove, \
             patch.object(prune, "manifest_children", side_effect=lambda _, d: graph.get(d, set())), \
             patch.object(prune.subprocess, "check_output", return_value="runloom-worker\n"), \
             patch.dict(os.environ, GITHUB_REPOSITORY="itsneel/runloom"), contextlib.redirect_stdout(io.StringIO()):
            args = ["prune", "--channel", "stable", "--keep", "1"]
            with patch.object(sys, "argv", args):
                prune.main()
            remove.assert_not_called()
            with patch.object(sys, "argv", args + ["--apply"]):
                worker_list = "users/itsneel/packages/container/runloom-worker/versions"
                reads = 0
                def changed_inventory(path, pages=False):
                    nonlocal reads
                    if pages and path.split("?")[0] == worker_list:
                        reads += 1
                        if reads == 2:
                            return [*worker, image(99, "new-pin")]
                    return api(path, pages)
                with patch.object(prune, "api", changed_inventory):
                    with self.assertRaisesRegex(SystemExit, "Package versions changed"):
                        prune.main()
                remove.assert_not_called()
                # An interrupted apply leaves the index available to identify the second build.
                def interrupt(path):
                    if path.endswith("/4"):
                        raise RuntimeError("interrupted")
                    delete(path)
                remove.side_effect = interrupt
                with self.assertRaisesRegex(RuntimeError, "interrupted"):
                    prune.main()
                self.assertEqual({v["id"] for v in worker}, {1, 2, 4})
                remove.side_effect = delete
                prune.main()
                prune.main()
            self.assertEqual(remove.call_count, 8)
            self.assertEqual([a["id"] for a in assets], [8])
            self.assertEqual(len(releases), 2)


if __name__ == "__main__":
    unittest.main()
