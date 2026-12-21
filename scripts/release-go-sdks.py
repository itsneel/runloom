"""Check or publish the first-party Go module tags for the checked-out release."""
import argparse
import json
import os
from pathlib import Path
import subprocess
import sys


SDK_DIRS = ("sdk/go-auth", "sdk/go-observability", "sdk/go-storage", "sdk/go-vault")


def git(*args):
    return subprocess.check_output(["git", *args], text=True).strip()


def manifest(path):
    return json.loads(subprocess.check_output(["go", "mod", "edit", "-json", path]))


def sdk_tags():
    consumers = [manifest(path) for root in ("server", "tools") for path in sorted(Path(root).glob("*/go.mod"))]
    tags = {}
    for directory in SDK_DIRS:
        module = manifest(Path(directory) / "go.mod")["Module"]["Path"]
        versions = {pin["Version"] for consumer in consumers for pin in consumer.get("Require", [])
                    if pin["Path"] == module}
        if len(versions) != 1:
            sys.exit(f"Expected one version of {module} across the service and tool go.mod files, found {sorted(versions)}")
        version = versions.pop()
        tag = f"{directory}/{version}"
        git("check-ref-format", f"refs/tags/{tag}")
        tags[tag] = directory
    return tags


def missing_refs(tags, commit):
    lines = git("ls-remote", "--refs", "origin", *(f"refs/tags/{tag}" for tag in tags))
    existing = {line.split()[1] for line in lines.splitlines()}
    missing = []
    for tag, directory in tags.items():
        ref = f"refs/tags/{tag}"
        if ref not in existing:
            missing.append(ref)
            continue
        git("fetch", "--quiet", "--no-tags", "origin", ref)
        old_tree = git("rev-parse", "--verify", f"FETCH_HEAD^{{commit}}:{directory}")
        if old_tree != git("rev-parse", "--verify", f"{commit}:{directory}"):
            sys.exit(f"{tag} already identifies different SDK contents. Bump the SDK version in its consumers and refresh the vendor snapshots.")
        print(f"Reusing {tag}")
    return missing


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("check", "publish"))
    action = parser.parse_args().action
    commit = git("rev-parse", "HEAD")
    release_sha = os.environ.get("GITHUB_SHA")
    if action == "publish" and not release_sha:
        sys.exit("GITHUB_SHA is required to publish SDK tags.")
    if release_sha and release_sha != commit:
        sys.exit("The checkout must match the selected release commit.")
    tags = sdk_tags()
    missing = missing_refs(tags, commit)
    if action == "check":
        for ref in missing:
            print(f"Ready to publish {ref}")
        return
    while missing:
        push = subprocess.run(["git", "push", "--atomic", "origin", *(f"{commit}:{ref}" for ref in missing)])
        if push.returncode == 0:
            return
        # Another release can win the same immutable tags between lookup and push.
        # Re-read all tags after rejection before treating that race as success.
        still_missing = missing_refs(tags, commit)
        if not set(still_missing) < set(missing):
            sys.exit("SDK tags could not be published. Resolve the Git error and retry the release job.")
        missing = still_missing


if __name__ == "__main__":
    main()
