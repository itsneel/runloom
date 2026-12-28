"""Exercise SDK publication and Go downloads using only disposable local Git repositories."""
import json
import os
import shutil
from pathlib import Path
import subprocess
import sys
import tempfile


ROOT = Path(__file__).resolve().parents[2]
PUBLISHER = ROOT / "scripts/release-go-sdks.py"


def exercise(temp):
    work = temp / "work"
    remote = temp / "remote.git"
    work.mkdir()
    env = {**os.environ, "GIT_ALLOW_PROTOCOL": "file", "GIT_CONFIG_NOSYSTEM": "1",
           "GIT_CONFIG_GLOBAL": str(temp / "gitconfig"), "GOPROXY": "direct",
           "GOSUMDB": "off", "GOWORK": "off", "GOTOOLCHAIN": "local",
           "GOMODCACHE": str(temp / "modcache")}
    env.pop("GITHUB_SHA", None)

    def run(*args, ok=True):
        result = subprocess.run(args, cwd=work, env=env, text=True, capture_output=True)
        if (result.returncode == 0) != ok:
            raise AssertionError(f"{args}: {result.stdout}{result.stderr}")
        return result.stdout.strip()

    def publish(action, ok=True):
        env["GITHUB_SHA"] = run("git", "rev-parse", "HEAD")
        return run(sys.executable, PUBLISHER, action, ok=ok)

    def refs():
        lines = run("git", "--git-dir", remote, "for-each-ref", "--format=%(refname:strip=2) %(objectname)", "refs/tags")
        return dict(line.split() for line in lines.splitlines())

    archive = temp / "source.tar"
    run("git", "-C", ROOT, "archive", "-o", archive, "HEAD", "sdk", "server/*/go.mod", "server/*/go.sum", "tools/*/go.mod", "tools/*/go.sum")
    run("tar", "-xf", archive)
    run("git", "init", "-q")
    run("git", "config", "user.name", "Release fixture")
    run("git", "config", "user.email", "release@example.invalid")
    run("git", "add", ".")
    run("git", "commit", "-qm", "Release fixture")
    run("git", "init", "--bare", "-q", remote)
    run("git", "remote", "add", "origin", remote)
    run("git", "config", "--global", f"url.{remote.as_uri()}.insteadOf", "https://github.com/itsneel/runloom")

    run(sys.executable, PUBLISHER, "publish", ok=False)
    env["GITHUB_SHA"] = "0" * 40
    run(sys.executable, PUBLISHER, "publish", ok=False)
    assert refs() == {}
    publish("check")
    assert refs() == {}
    hook = remote / "hooks/update"
    hook.write_text('#!/bin/sh\ncase "$1" in refs/tags/sdk/go-observability/*) exit 1;; esac\n')
    hook.chmod(0o755)
    publish("publish", ok=False)
    assert refs() == {}, "a rejected tag must leave all SDKs unpublished"
    hook.unlink()

    # Interleave a second release immediately before our first push. Its commit
    # differs, but its auth SDK directory is identical, so the tag is reusable.
    first_commit = run("git", "rev-parse", "HEAD")
    run("git", "commit", "--allow-empty", "-qm", "Concurrent application release")
    shim_dir = temp / "bin"
    shim_dir.mkdir()
    shim = shim_dir / "git"
    real_git = shutil.which("git")
    shim.write_text("""#!/bin/sh
if [ "$1" = push ] && [ -e "$RACE_MARKER" ]; then
    rm "$RACE_MARKER"
    for spec in "$@"; do
        case "$spec" in *:refs/tags/sdk/go-auth/*)
            "$REAL_GIT" push origin "$FIRST_COMMIT:${spec#*:}" || exit 1 ;;
        esac
    done
fi
exec "$REAL_GIT" "$@"
""")
    shim.chmod(0o755)
    marker = temp / "race"
    marker.touch()
    env.update(REAL_GIT=real_git, FIRST_COMMIT=first_commit, RACE_MARKER=str(marker),
               PATH=str(shim_dir) + os.pathsep + env["PATH"])
    publish("publish")
    assert not marker.exists()
    initial = refs()
    assert len(initial) == 4
    head = run("git", "rev-parse", "HEAD")
    for tag, sha in initial.items():
        assert sha == (first_commit if tag.startswith("sdk/go-auth/") else head)
    consumers = [path for root in ("server", "tools") for path in sorted((work / root).glob("*/go.mod"))]
    for directory in ("sdk/go-auth", "sdk/go-observability", "sdk/go-storage", "sdk/go-vault"):
        tag, = [name for name in initial if name.startswith(directory + "/")]
        module = f"github.com/itsneel/runloom/{directory}"
        version = tag.rsplit("/", 1)[1]
        info = json.loads(run("go", "mod", "download", "-json", module + "@" + version))
        # Check that real VCS downloads match every pinned consumer's committed checksums.
        found = False
        for gomod in consumers:
            requirements = json.loads(run("go", "mod", "edit", "-json", gomod))["Require"]
            if any(pin["Path"] == module for pin in requirements):
                sumfile = gomod.with_suffix(".sum")
                sums = sumfile.read_text().splitlines()
                for suffix, key in (("", "Sum"), ("/go.mod", "GoModSum")):
                    expected = f"{module} {version}{suffix} {info[key]}"
                    if expected not in sums:
                        raise AssertionError(
                            f"{sumfile.relative_to(work)}: missing or stale {module} {version}{suffix} checksum. "
                            "If SDK contents changed, bump the affected version in scripts/vendor-observability.mjs "
                            "and run node scripts/vendor-observability.mjs to refresh consumers."
                        )
                found = True
        assert found, module

    run("git", "commit", "--allow-empty", "-qm", "Next application release")
    publish("publish")
    assert refs() == initial, "an application release must reuse matching SDK tags"
    with (work / "sdk/go-auth/README.md").open("a") as readme:
        readme.write("\nSDK change\n")
    run("git", "commit", "-qam", "Change one SDK")
    publish("check", ok=False)
    publish("publish", ok=False)
    assert refs() == initial

    module = "github.com/itsneel/runloom/sdk/go-auth"
    for gomod in consumers:
        if module in gomod.read_text():
            run("go", "mod", "edit", "-require=" + module + "@v1.999.0-test.1", gomod)
    run("git", "commit", "-qam", "Bump the changed SDK pin")
    publish("check")
    publish("publish")
    expected = {**initial, "sdk/go-auth/v1.999.0-test.1": run("git", "rev-parse", "HEAD")}
    assert refs() == expected
    publish("publish")
    assert refs() == expected


with tempfile.TemporaryDirectory() as temp:
    exercise(Path(temp))
print("PASS SDK version tags, atomic publication, module downloads, checksum verification, conflicts and retries")
