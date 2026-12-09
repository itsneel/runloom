"""Exercise channel selection and tag deletion against a disposable Git origin."""
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parents[1] / "release-channel.py"


class ReleaseChannels(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.env = dict(os.environ, GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1",
                        GIT_ALLOW_PROTOCOL="file", GIT_TERMINAL_PROMPT="0")
        self.git("init", "--bare", "remote.git")
        self.git("init", "-b", "master", "repo")
        self.root /= "repo"
        self.git("remote", "add", "origin", "../remote.git")
        self.git("config", "user.email", "test@example.invalid")
        self.git("config", "user.name", "Test")
        self.git("commit", "--allow-empty", "-m", "workflow")
        self.sha = self.git("rev-parse", "HEAD")
        self.git("switch", "-c", "feature/preview")
        self.git("commit", "--allow-empty", "-m", "source")
        self.feature_sha = self.git("rev-parse", "HEAD")
        self.git("push", "origin", "master", "feature/preview")

    def git(self, *args):
        return subprocess.check_output(["git", *args], cwd=self.root, env=self.env,
                                       stderr=subprocess.PIPE, text=True).strip()

    def run_tool(self, action, **env):
        return subprocess.run([sys.executable, str(SCRIPT), action], cwd=self.root,
                              env=self.env | env, capture_output=True, text=True)

    def select(self, version, branch, preview=""):
        return self.run_tool("select", VERSION=version, GITHUB_REF=branch,
                             GITHUB_SHA=self.sha, PREVIEW_BRANCH=preview)

    def test_channels(self):
        for version, ref, branch, channel, sha in (
            ("1.2.3", "master", "", "stable", self.sha),
            ("1.2.3-rc.1", "release", "", "rc", self.sha),
            ("1.2.3-preview.0", "master", "feature/preview", "preview", self.feature_sha),
            ("1.2.3-preview.5", "release", "", "preview", self.sha),
        ):
            with self.subTest(version=version):
                result = self.select(version, "refs/heads/" + ref, branch)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(result.stdout.splitlines(), [f"channel={channel}", f"sha={sha}"])

    def test_rejections(self):
        for version, ref, preview in (
            ("1.2.3", "refs/heads/release", ""), ("1.2.3-rc.1", "refs/heads/master", ""),
            ("1.2.3", "refs/heads/master", "feature/preview"),
            ("1.2.3-rc.1", "refs/heads/release", "feature/preview"),
            ("1.2.3", "refs/heads/feature/preview", ""), ("1.2.3", "refs/tags/master", ""),
            ("1.2.3-beta.1", "refs/heads/release", ""), ("1.2.3-rc.01", "refs/heads/release", ""),
            ("1.2.3-preview.1", "refs/heads/master", "HEAD"),
            ("1.2.3-preview.1", "refs/heads/master", "feature/preview~1"),
            ("1.2.3-preview.1", "refs/heads/master", "missing"),
        ):
            with self.subTest(version=version, ref=ref, preview=preview):
                self.assertNotEqual(self.select(version, ref, preview).returncode, 0)

    def test_cleanup(self):
        keep = {"v1.2.3", "v1.2.3-rc.1", "sdk/go-auth/v1.2.3-preview.1",
                "v1.2.3-preview.01", "v1.2.3-preview.1-extra"}
        previews = {"v1.2.3-preview.1", "v2.0.0-preview.11"}
        for tag in keep | previews:
            self.git("tag", "-a", tag, "-m", "test")
        self.git("push", "origin", "--tags")

        def remote_tags():
            return {line.split("refs/tags/")[1] for line in
                    self.git("ls-remote", "--tags", "--refs", "origin").splitlines()}

        listed = self.run_tool("list-previews")
        self.assertEqual(listed.returncode, 0, listed.stderr)
        self.assertEqual(set(listed.stdout.splitlines()), previews)
        self.assertEqual(remote_tags(), keep | previews)
        deleted = self.run_tool("delete-previews")
        self.assertEqual(deleted.returncode, 0, deleted.stderr)
        self.assertEqual(remote_tags(), keep)
        self.assertEqual(self.run_tool("delete-previews").returncode, 0)


if __name__ == "__main__":
    unittest.main()
