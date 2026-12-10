"""Offline retention tests. All registry and GitHub mutations use fixtures."""
import contextlib
import importlib.util
import io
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
    return {"id": id_, "metadata": {"container": {"tags": list(tags)}}}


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

    def test_cli_removes_only_selected_artifacts_and_retries(self):
        releases = [release("1.0.0"), release("2.0.0", id=20)]
        assets = [{"id": 6, "name": "runloom-1.0.0.tgz"},
                  {"id": 7, "name": "runloom-ingress-1.0.0.tgz"},
                  {"id": 8, "name": "image-digests.tsv"}]
        repo = "repos/itsneel/runloom/releases"
        pkgs = {f"users/itsneel/packages/container/{name}/versions":
                [image(1, "1.0.0"), image(2, "2.0.0", "latest")]
                for name in ["runloom-worker", "charts%2Frunloom", "charts%2Frunloom-ingress"]}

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
             patch.object(prune.subprocess, "check_output", return_value="runloom-worker\n"), \
             patch.dict(os.environ, GITHUB_REPOSITORY="itsneel/runloom"), contextlib.redirect_stdout(io.StringIO()):
            args = ["prune", "--channel", "stable", "--keep", "1"]
            with patch.object(sys, "argv", args):
                prune.main()
            remove.assert_not_called()
            with patch.object(sys, "argv", args + ["--apply"]):
                prune.main()
                prune.main()
            self.assertEqual(remove.call_count, 5)
            self.assertEqual([a["id"] for a in assets], [8])
            self.assertEqual(len(releases), 2)


if __name__ == "__main__":
    unittest.main()
