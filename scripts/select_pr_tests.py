"""Select existing unit-test projects from the complete pull request diff."""
import json
import os
import subprocess
from pathlib import Path

AUTH_CLIENTS = ("server/assistant", "server/auth", "server/management", "server/workflows")
SERVICES = (*AUTH_CLIENTS, "server/gateway")
STUDIO_APPS = ("studio/projects/host", "studio/projects/management",
               "studio/projects/platform-admin", "studio/projects/workflows")
GO = ("sdk/go-auth", "sdk/go-observability", *SERVICES, "tools/database-setup")
NODE = ("Website", "docs-site", "server/api-docs", "studio/libraries/platform", *STUDIO_APPS)

# Match a changed project once. Its consumers do not themselves count as edits.
DEPENDENTS = {
    "sdk/go-auth": AUTH_CLIENTS,
    "sdk/go-observability": SERVICES,
    "studio/libraries/platform": STUDIO_APPS,
    # The Go workflow tests consume the builder's invoice example.
    "studio/projects/workflows": ("server/workflows",),
    # The OpenAPI generator checks both services' committed contracts and routes.
    "server/auth": ("server/api-docs",),
    "server/workflows": ("server/api-docs",),
    "server/api-docs": ("server/auth", "server/workflows"),
}
PROJECTS = {p: (p, *DEPENDENTS.get(p, ())) for p in GO + NODE}
PROJECTS.update({
    "spec": ("server/workflows", "server/api-docs", "studio/projects/workflows",
             "studio/projects/management", "docs-site"),
    "examples": ("server/workflows", "studio/projects/workflows", "docs-site"),
    "docs": ("docs-site",),
})
PROJECTS["common/spec"] = ("server/assistant", *PROJECTS["spec"])
PROJECTS["common/examples"] = PROJECTS["examples"]
PROJECTS["common/deploy"] = PROJECTS["common/docs"] = ("server/workflows", "docs-site")
PROSE = {"README.md", "CONTRIBUTING.md", "CODE_OF_CONDUCT.md", "SECURITY.md"}


# Public guides can also include API contracts, examples and source downloads.
# Read the same exact paths as the docs build, including shared symlink targets.
DOCS_RULES = Path(__file__).resolve().parents[1] / "docs-site/Dockerfile.dockerignore"
DOCS_INPUTS = {
    rule[1:] for rule in DOCS_RULES.read_text().splitlines()
    if rule.startswith("!") and not rule.startswith("!docs-site/")
}


def select(paths):
    selected = set()
    for path in paths:
        if path in DOCS_INPUTS:
            selected.add("docs-site")
        if path in PROSE:
            continue
        for root, projects in PROJECTS.items():
            if path.startswith(root + "/"):
                selected.update(projects)
                break
        else:
            return GO, NODE, "Unmapped path or shared tooling"
    return ([p for p in GO if p in selected], [p for p in NODE if p in selected],
            "Changed projects and their consumers" if selected else "Prose only")


def plan(base_ref, base, head):
    if base_ref == "release":
        return GO, NODE, "Release validation"
    if not (base_ref and base and head):
        return GO, NODE, "Missing PR comparison data"
    try:
        # NUL separators preserve unusual names. A rename touches both projects.
        data = subprocess.check_output(
            ["git", "diff", "--name-only", "--no-renames", "-z", f"{base}...{head}", "--"],
            stderr=subprocess.PIPE,
        )
    except (OSError, subprocess.CalledProcessError):
        return GO, NODE, "Could not compare PR commits"
    if not data or not data.endswith(b"\0"):
        return GO, NODE, "Empty or incomplete diff"
    return select(os.fsdecode(path) for path in data[:-1].split(b"\0"))


if __name__ == "__main__":
    go, node, reason = plan(os.getenv("GITHUB_BASE_REF"), os.getenv("BASE_SHA"), os.getenv("HEAD_SHA"))
    with open(os.environ["GITHUB_OUTPUT"], "a") as output:
        print("go=" + json.dumps(go), file=output)
        print("node=" + json.dumps(node), file=output)
    with open(os.environ["GITHUB_STEP_SUMMARY"], "a") as summary:
        print(f"### {reason}\n", file=summary)
        print(f"Selected {len(go) + len(node)} of {len(GO) + len(NODE)} unit-test projects.\n", file=summary)
        for project in (*go, *node):
            print(f"`{project}`", file=summary)
