"""Select the immutable source commit and channel for a manual release."""
import argparse
import os
import re
import subprocess
import sys

NUMBER = r"(?:0|[1-9][0-9]*)"
VERSION = rf"{NUMBER}\.{NUMBER}\.{NUMBER}"
PREVIEW_TAG = re.compile(rf"refs/tags/v{VERSION}-preview\.{NUMBER}")


def git(*args):
    return subprocess.check_output(["git", *args], text=True).strip()


def select(version, ref, sha, preview_branch):
    if ref not in ("refs/heads/master", "refs/heads/release"):
        sys.exit("Run the workflow from master or release. Use preview_branch for a feature branch.")
    if len(version) > 128:
        sys.exit("Version exceeds the container tag length limit.")
    if re.fullmatch(rf"{VERSION}-preview\.{NUMBER}", version):
        if preview_branch and preview_branch != ref.removeprefix("refs/heads/"):
            # Full-history checkout fetches the repository branches. Never resolve a tag,
            # revision expression or the synthetic origin/HEAD remote-tracking alias.
            branch_ref = f"refs/remotes/origin/{preview_branch}"
            if (subprocess.run(["git", "check-ref-format", f"refs/heads/{preview_branch}"]).returncode
                    or preview_branch == "HEAD"):
                sys.exit("Invalid preview branch name.")
            sha = git("show-ref", "--verify", "--hash", branch_ref)
        return "preview", sha
    if preview_branch:
        sys.exit("preview_branch is only available for preview versions.")
    if re.fullmatch(VERSION, version) and ref == "refs/heads/master":
        return "stable", sha
    if re.fullmatch(rf"{VERSION}-rc\.{NUMBER}", version) and ref == "refs/heads/release":
        return "rc", sha
    sys.exit("Use X.Y.Z on master, X.Y.Z-rc.N on release, or X.Y.Z-preview.N for a preview.")


def clean(delete):
    lines = git("ls-remote", "--refs", "--tags", "origin", "refs/tags/v*-preview.*")
    previews = []
    for line in lines.splitlines():
        oid, ref = line.split("\t")
        if PREVIEW_TAG.fullmatch(ref):
            print(ref.removeprefix("refs/tags/"), flush=True)
            previews.append((oid, ref))
    if not previews:
        print("No preview tags on origin.")
    elif delete:
        leases = [f"--force-with-lease={ref}:{oid}" for oid, ref in previews]
        subprocess.run(["git", "push", "--atomic", *leases, "origin",
                        *(f":{ref}" for _, ref in previews)], check=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("select", "list-previews", "delete-previews"))
    action = parser.parse_args().action
    if action == "select":
        channel, sha = select(os.environ["VERSION"], os.environ["GITHUB_REF"],
                              os.environ["GITHUB_SHA"], os.environ.get("PREVIEW_BRANCH", ""))
        print(f"channel={channel}\nsha={sha}")
    else:
        clean(action == "delete-previews")
