"""Check project rules and the actual GitHub output format with a disposable Git history."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

SCRIPTS = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(SCRIPTS))
from select_pr_tests import GO, NODE, select


class ProjectRules(unittest.TestCase):
    def check(self, paths, go=(), node=()):
        modules, projects, _ = select(paths)
        self.assertCountEqual(modules, go)
        self.assertCountEqual(projects, node)

    def test_project_boundaries_and_multiple_changes(self):
        for project in GO + NODE:
            go, node, _ = select([project + "/file"])
            self.assertIn(project, go + node)
        self.check(["README.md"])
        self.check(["e2e/api/client_test.go"], go=["e2e/api"])
        self.check(["Website/src/app.ts"], node=["Website"])
        self.check(["docs-site/content/intro.md", "docs/intro.md"], node=["docs-site"])
        self.check(["server/management/service.go"], go=["server/management"])
        self.check(["studio/projects/management/a.css", "studio/projects/management/b.ts",
                    "README.md", "tools/database-setup/main.go"],
                   go=["tools/database-setup"], node=["studio/projects/management"])

    def test_webhook_sdks_are_independent(self):
        self.check(["sdk/go-webhooks/verify.go"], go=["sdk/go-webhooks"])
        self.check(["sdk/node-webhooks/verify.mjs"], node=["sdk/node-webhooks", "docs-site"])
        self.check(["sdk/node-webhooks/test.mjs"], node=["sdk/node-webhooks"])

    def test_public_docs_inputs(self):
        self.check(["CONTRIBUTING.md"], node=["docs-site"])
        self.check(["server/assistant/api/openapi.yaml"], go=["server/assistant"], node=["docs-site"])
        self.check(["sdk/go-auth/README.md"], go=["sdk/go-auth", "server/assistant", "server/auth", "server/management", "server/workflows", "server/gateway", "tools/runloom-operator"], node=["docs-site"])

    def test_operator_is_independent(self):
        self.check(["tools/runloom-operator/internal/rotation/check.go"], go=["tools/runloom-operator"])

    def test_shared_consumers(self):
        clients = ["server/assistant", "server/auth", "server/management", "server/workflows"]
        self.check(["sdk/go-auth/auth.go"], go=["sdk/go-auth", *clients, "server/gateway", "tools/runloom-operator"])
        self.check(["sdk/go-storage/mongodb/client.go"], go=["sdk/go-storage", *clients])
        self.check(["sdk/go-vault/codec.go"],
                   go=["sdk/go-vault", "server/workflows", "tools/runloom-operator"])
        self.check(["sdk/go-observability/go.mod"],
                   go=["sdk/go-observability", *clients, "server/gateway"])
        self.check(["studio/libraries/platform/src/button.ts"], node=[
            "studio/libraries/platform", "studio/projects/host", "studio/projects/workflows",
            "studio/projects/management", "studio/projects/platform-admin",
        ])
        self.check(["studio/projects/workflows/src/example.json"],
                   go=["server/workflows"], node=["studio/projects/workflows"])

    def test_contracts(self):
        for service in ("server/auth", "server/workflows"):
            self.check([service + "/internal/api/routes.go"], go=[service], node=["server/api-docs"])
        for service, name in (("auth", "platform"), ("workflows", "consumer"), ("workflows", "studio")):
            self.check([f"server/{service}/internal/api/{name}.openapi.json"],
                       go=[f"server/{service}", "server/gateway"], node=["docs-site", "server/api-docs"])
        self.check(["server/api-docs/studio/paths/debugger.json"],
                   go=["server/auth", "server/gateway", "server/workflows"],
                   node=["docs-site", "server/api-docs"])
        self.check(["server/api-docs/build.mjs"], go=["server/auth", "server/workflows"],
                   node=["docs-site", "server/api-docs"])
        self.assertNotIn("server/assistant", select(["spec/schedule.schema.json"])[0])
        self.check(["spec/workflow.schema.json"], go=["server/assistant", "server/workflows"], node=[
            "server/api-docs", "studio/projects/workflows", "studio/projects/management", "docs-site",
        ])

    def test_unmapped_and_ci_changes_select_everything(self):
        self.assertEqual((len(GO), len(NODE)), (13, 9))
        for path in ["Website-new/index.html", ".github/workflows/pr-unit-tests.yml",
                     "scripts/select_pr_tests.py", ".nvmrc", "server/new-project/main.go"]:
            self.check(["Website/src/app.ts", path], GO, NODE)


class PullRequestDiff(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.env = dict(os.environ, GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1")
        self.git("init", "-b", "parent")
        self.git("config", "user.name", "CI")
        self.git("config", "user.email", "ci@example.test")
        self.write("Website/old name", "old")
        self.write("server/gateway/remove.go", "remove")
        self.parent = self.commit()

    def git(self, *args):
        return subprocess.check_output(["git", *args], cwd=self.root, env=self.env, text=True).strip()

    def write(self, path, text):
        target = self.root / path
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(text)

    def commit(self):
        self.git("add", "-A")
        self.git("commit", "-qm", "change")
        return self.git("rev-parse", "HEAD")

    def compare(self, base, head, branch="parent"):
        output = self.root / ".git/output"
        output.write_text("")
        env = dict(self.env, GITHUB_BASE_REF=branch, BASE_SHA=base, HEAD_SHA=head,
                   GITHUB_OUTPUT=str(output), GITHUB_STEP_SUMMARY=str(self.root / ".git/summary"))
        subprocess.run([sys.executable, str(SCRIPTS / "select_pr_tests.py")],
                       cwd=self.root, env=env, check=True)
        return {k: json.loads(v) for k, v in
                (line.split("=", 1) for line in output.read_text().splitlines())}

    def test_full_stack_diff_includes_old_names_and_deletions(self):
        self.git("switch", "-qc", "child")
        self.git("rm", "-q", "server/gateway/remove.go")
        self.commit()
        self.write("docs-site/insert\nname", "old")
        self.git("rm", "-q", "Website/old name")
        head = self.commit()
        self.git("switch", "-q", "parent")
        self.write("server/auth/only-on-parent.go", "unrelated")
        base = self.commit()
        self.assertEqual(self.compare(base, head),
                         {"go": ["server/gateway"], "node": ["Website", "docs-site"]})

    def test_empty_matrices_and_fallbacks(self):
        self.write("README.md", "documentation")
        head = self.commit()
        self.assertEqual(self.compare(self.parent, head), {"go": [], "node": []})
        full = {"go": list(GO), "node": list(NODE)}
        self.assertEqual(self.compare(self.parent, head, "release"), full)
        self.assertEqual(self.compare(self.parent, self.parent), full)
        self.assertEqual(self.compare("0" * 40, head), full)
        self.assertEqual(self.compare("", head), full)

    def test_large_diff_keeps_late_paths(self):
        for i in range(301):
            self.write(f"Website/assets/{i}.txt", "asset")
        self.write("studio/projects/management/app.css", "body {}")
        self.assertEqual(self.compare(self.parent, self.commit()),
                         {"go": [], "node": ["Website", "studio/projects/management"]})


if __name__ == "__main__":
    unittest.main()
