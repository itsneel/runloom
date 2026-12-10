"""Plan or apply Runloom retention to release image tags and chart packages."""
import argparse
import json
import os
import re
import subprocess
import sys
from urllib.parse import quote

VERSION = re.compile(r"(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-(rc|preview)\.(0|[1-9]\d*))?", re.ASCII)


def version_key(tag):
    match = VERSION.fullmatch(tag)
    if match is None:
        return None
    major, minor, patch, channel, sequence = match.groups()
    return (channel or "stable", int(major), int(minor), int(patch), int(sequence or 0))


def older_versions(tags, channel, keep):
    if keep < 1:
        raise ValueError("Keep at least one version in the selected channel")
    versions = sorted(((key, tag) for tag in tags if (key := version_key(tag)) and key[0] == channel),
                      reverse=True)
    return {tag for _, tag in versions[keep:]}


def api(path, pages=False):
    command = ["gh", "api"]
    if pages:
        command += ["--paginate", "--slurp"]
    result = json.loads(subprocess.check_output([*command, path]))
    return [item for page in result for item in page] if pages else result


def tags_of(item):
    return set(item["metadata"]["container"]["tags"])


def plan(releases, packages, channel, keep, latest):
    published = {r["tag_name"][1:] for r in releases if not r["draft"] and r["tag_name"].startswith("v")}
    candidates = set(published)
    protected = {latest}
    for versions in packages.values():
        for item in versions:
            tags = tags_of(item)
            candidates.update(t for t in tags if (key := version_key(t)) and key[0] == "preview")
            if "latest" in tags:
                protected.update(tags)
    for release in releases:
        if release["draft"] or release.get("immutable"):
            protected.add(release["tag_name"].removeprefix("v"))
    expired = older_versions(candidates, channel, keep) - protected
    deletions, shared = [], []
    for package, versions in packages.items():
        for item in versions:
            tags = tags_of(item)
            if not tags.intersection(expired):
                continue
            if tags <= expired:
                deletions.append((package, item["id"], sorted(tags)))
            else:
                shared.append((package, sorted(tags)))
    return expired, deletions, shared


def delete(path):
    subprocess.run(["gh", "api", "--method", "DELETE", "--silent", path], check=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--channel", choices=("stable", "rc", "preview"), required=True)
    parser.add_argument("--keep", type=int, required=True)
    parser.add_argument("--apply", action="store_true")
    args = parser.parse_args()
    if args.keep < 1:
        parser.error("--keep must be at least 1")
    repo = os.environ["GITHUB_REPOSITORY"]
    if repo != "itsneel/runloom":
        sys.exit("Expected the itsneel/runloom release repository")
    releases = api(f"repos/{repo}/releases?per_page=100", pages=True)
    latest = None
    if any(not r["draft"] and not r["prerelease"] for r in releases):
        latest = api(f"repos/{repo}/releases/latest")["tag_name"].removeprefix("v")
    names = subprocess.check_output(
        ["yq", "-r", ".images[].repository, .docs.image.repository", "charts/runloom/values.yaml"],
        text=True).splitlines()
    if not names or not all(re.fullmatch(r"runloom-[a-z0-9-]+", name) for name in names):
        sys.exit("Unexpected release image inventory")
    names += ["charts/runloom", "charts/runloom-ingress"]
    package_paths = {name: "users/itsneel/packages/container/" + quote(name, safe="") +
                     "/versions" for name in names}
    packages = {name: api(path + "?per_page=100", pages=True) for name, path in package_paths.items()}
    expired, deletions, shared = plan(releases, packages, args.channel, args.keep, latest)
    assets = []
    for release in releases:
        tag = release["tag_name"]
        version = tag.removeprefix("v")
        if tag != "v" + version or version not in expired or release["draft"]:
            continue
        expected = {f"runloom-{version}.tgz", f"runloom-ingress-{version}.tgz"}
        for asset in api(f"repos/{repo}/releases/{release['id']}/assets?per_page=100", pages=True):
            if asset["name"] in expected:
                assets.append((asset["id"], asset["name"]))
    print("Eligible versions:", ", ".join(sorted(expired)) or "none")
    for package, version_id, tags in deletions:
        print("Remove package version:", package, version_id, ", ".join(tags))
    for package, tags in shared:
        print("Preserve shared package version:", package, ", ".join(tags))
    for _, filename in assets:
        print("Remove release asset:", filename)
    if args.apply:
        for package, version_id, planned_tags in deletions:
            path = f"{package_paths[package]}/{version_id}"
            if tags_of(api(path)) != set(planned_tags):
                sys.exit(f"Tags changed for {package} version {version_id}. Re-run the preview.")
            delete(path)
        for asset_id, _ in assets:
            delete(f"repos/{repo}/releases/assets/{asset_id}")
    else:
        print("Dry run. No artifacts deleted.")


if __name__ == "__main__":
    main()
