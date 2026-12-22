"""Exercise release packaging without creating tags or assets in the working repository."""
import hashlib
import pathlib
import subprocess
import tarfile
import tempfile

repo = pathlib.Path(__file__).resolve().parents[1]
tag = "v0.1.0"


def run(*args, ok=True, cwd=None):
    result = subprocess.run(args, cwd=cwd or clone, capture_output=True, text=True)
    if (result.returncode == 0) != ok:
        raise AssertionError((args, result.stdout, result.stderr))
    return result.stdout.strip()


with tempfile.TemporaryDirectory(prefix="configx-release-") as work:
    root = pathlib.Path(work)
    clone = root / "repo"
    run("git", "clone", "--quiet", "--no-local", "--no-tags", repo, clone, cwd=root)
    revision = run("git", "rev-parse", "HEAD")
    package = ("task", "release:package", f"TAG={tag}")
    # Tags here exist only in the temporary clone.
    run(*package, ok=False)
    for invalid in ("v1.2", "v01.0.0", "v1.2.3-rc1", "../bad"):
        run("task", "release:package", f"TAG={invalid}", ok=False)
    run("git", "tag", "v0.0.1", "HEAD^")
    run("task", "release:package", "TAG=v0.0.1", ok=False)
    run("git", "-c", "user.name=ConfigX Tests", "-c", "user.email=test@example.invalid",
        "tag", "-a", tag, "-m", "Local fixture")
    dirty = clone / "untracked.txt"
    dirty.write_text("uncommitted")
    run(*package, ok=False)
    dirty.unlink()
    for name in (".env", "user-data", "autoinstall.yaml", "examples/.env"):
        (clone / name).write_text("CONFIGX_RELEASE_CANARY=do-not-package\n")
    run(*package)
    assets = clone / "dist" / tag
    binary = f"configx-{tag}-linux-amd64"
    source = f"configx-{tag}-source"
    assert {p.name for p in assets.iterdir()} == {
        "SHA256SUMS", binary + ".tar.gz", source + ".tar.gz"}
    for stem in (binary, source):
        with tarfile.open(assets / (stem + ".tar.gz")) as archive:
            for member in archive:
                assert member.name.split("/")[0] == stem
                assert member.isdir() or member.isfile()
                if member.isfile():
                    assert b"CONFIGX_RELEASE_CANARY=do-not-package\n" not in archive.extractfile(member).read()
            archive.extractall(root, filter="data")
    exe = root / binary / "configx"
    assert run(exe, "version", cwd=root) == "ConfigX " + tag
    assert revision in (root / binary / "BUILD.txt").read_text()
    assert "CGO_ENABLED=0" in run("go", "version", "-m", exe)
    run("go", "build", "-mod=readonly", "-buildvcs=false", "-o", root / "rebuilt", "./cmd/configx",
        cwd=root / source)
    assert run(root / "rebuilt", "list", "profiles", cwd=root) == run(exe, "list", "profiles", cwd=root)
    first = (assets / "SHA256SUMS").read_bytes()
    run(*package, ok=False)
    assert (assets / "SHA256SUMS").read_bytes() == first
    saved = assets.rename(root / "first")
    run(*package)
    assert (assets / "SHA256SUMS").read_bytes() == first
    for line in first.decode().splitlines():
        digest, name = line.split()
        assert hashlib.sha256((assets / name).read_bytes()).hexdigest() == digest
    with (saved / (binary + ".tar.gz")).open("ab") as stream:
        stream.write(b"altered")
    run("sha256sum", "--strict", "-c", "SHA256SUMS", cwd=saved, ok=False)
    run("git", "tag", "-d", tag)
    run("task", "release:preview")
    assert (clone / "dist" / ("preview-" + revision[:12]) / "SHA256SUMS").is_file()
    assert not run("git", "status", "--porcelain")
    # Even committed private inputs must block a release, including nested files.
    private = clone / "local" / "autoinstall.yaml"
    private.parent.mkdir()
    private.write_text("test fixture only\n")
    run("git", "add", "-f", "local/autoinstall.yaml")
    run("git", "-c", "user.name=ConfigX Tests", "-c", "user.email=test@example.invalid",
        "commit", "-qm", "Fixture with local installer data")
    rejected = subprocess.run(["bash", "scripts/release.sh", "--preview"], cwd=clone,
                              text=True, capture_output=True)
    assert rejected.returncode and "review private or local files" in rejected.stderr
    assert not (clone / "dist" / ("preview-" + run("git", "rev-parse", "HEAD")[:12])).exists()
    print("Release guards, source rebuild, reproducibility, tamper detection and preview passed")
