"""Plan or apply Runloom retention to release image tags and chart packages."""
import argparse
import json
import os
import re
import subprocess
import sys
from concurrent.futures import ThreadPoolExecutor
from urllib.parse import quote

VERSION = re.compile(r"(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-(rc|preview)\.(0|[1-9]\d*))?", re.ASCII)
BUILD_TAG = re.compile(r"build-[0-9]+-(?:amd64|arm64)")
DIGEST = re.compile(r"sha256:[a-f0-9]{64}")
INDEX_TYPES = {
    "application/vnd.oci.image.index.v1+json",
    "application/vnd.docker.distribution.manifest.list.v2+json",
}
IMAGE_TYPES = {
    "application/vnd.oci.image.manifest.v1+json",
    "application/vnd.docker.distribution.manifest.v2+json",
}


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


def manifest_children(package, digest):
    if not DIGEST.fullmatch(digest):
        raise ValueError(f"Unexpected manifest digest for {package}: {digest}")
    ref = f"ghcr.io/itsneel/{package}@{digest}"
    manifest = json.loads(subprocess.check_output(["docker", "buildx", "imagetools", "inspect", "--raw", ref]))
    media_type = manifest.get("mediaType")
    if media_type in IMAGE_TYPES:
        return set()
    if media_type not in INDEX_TYPES or not isinstance(manifest.get("manifests"), list):
        raise ValueError(f"Cannot determine manifest references for {ref}")
    children = {entry["digest"] for entry in manifest["manifests"]}
    if not all(DIGEST.fullmatch(child) for child in children):
        raise ValueError(f"Invalid child manifest in {ref}")
    return children


def include_builds(package, versions, deletions):
    """Match build versions by digest and protect the full graph of every retained index."""
    builds = {item["name"]: item for item in versions
              if tags_of(item) and all(BUILD_TAG.fullmatch(tag) for tag in tags_of(item))}
    if not builds or not deletions:
        return deletions

    expired_ids = {version_id for _, version_id, _ in deletions}
    expired = {item["name"] for item in versions if item["id"] in expired_ids}
    digests = [item["name"] for item in versions]
    with ThreadPoolExecutor(max_workers=6) as pool:
        children = dict(zip(digests, pool.map(lambda digest: manifest_children(package, digest), digests)))

    # Runloom promotes single-platform builds as direct children of the release index.
    matching = {child for digest in expired for child in children[digest] if child in builds}
    protected = set(digests) - expired - matching
    pending = list(protected)
    while pending:
        digest = pending.pop()
        if digest not in children:
            children[digest] = manifest_children(package, digest)
        for child in children[digest] - protected:
            protected.add(child)
            pending.append(child)

    # Keep the expiring index available for discovery until both build deletions succeed.
    # A retry can still inspect the raw index after one platform has been removed.
    result = [(package, builds[digest]["id"], sorted(tags_of(builds[digest])))
              for digest in sorted(matching - protected)]
    retained_ids = {item["id"] for item in versions if item["name"] in protected}
    return result + [entry for entry in deletions if entry[1] not in retained_ids]


def package_snapshot(versions):
    return {item["id"]: (item["name"], tags_of(item)) for item in versions}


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
    expanded = []
    check_inventory = []
    for name, versions in packages.items():
        selected = [entry for entry in deletions if entry[0] == name]
        if selected and not name.startswith("charts/"):
            selected = include_builds(name, versions, selected)
            if any(BUILD_TAG.fullmatch(tag) for _, _, tags in selected for tag in tags):
                check_inventory.append(name)
        expanded.extend(selected)
    deletions = expanded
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
        # Release and prune jobs share a concurrency group. Also catch external registry
        # changes between planning and applying, including newly added retaining indexes.
        for name in check_inventory:
            current = api(package_paths[name] + "?per_page=100", pages=True)
            if package_snapshot(current) != package_snapshot(packages[name]):
                sys.exit(f"Package versions changed for {name}. Re-run the preview.")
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
