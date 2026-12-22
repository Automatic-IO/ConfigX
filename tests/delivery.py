"""Cross-check staged NoCloud and Ventoy files without touching installation media."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

import yaml


def run(*args, **kwargs):
    return subprocess.run(args, check=True, **kwargs)


with tempfile.TemporaryDirectory() as work:
    root = Path(work)
    input_file = root / "install.yaml"
    input_file.write_text("""autoinstall:
  version: 1
  user-data:
    hostname: demo
    users: [default]
    packages: [vim]
    write_files:
      - path: /etc/demo
        content: |
          example
          file
    runcmd:
      - [echo, success]
""")
    expected = yaml.safe_load(input_file.read_text())
    for name in ("nocloud", "ventoy"):
        output = root / name
        image = "/iso/ubuntu.iso"
        args = ["./configx", "export", name, input_file, "--output", output]
        if name == "ventoy":
            args += ["--image", image]
        run(*args)
        if name == "ventoy":
            plugin = json.loads((output / "ventoy.json").read_text())
            entry, = plugin["auto_install"]
            assert entry["image"] == image and entry["autosel"] == 0
            seed = root / entry["template"].lstrip("/")
        else:
            assert yaml.safe_load((output / "meta-data").read_text())["instance-id"]
            seed = output / "user-data"
        assert seed.read_text().startswith("#cloud-config\n")
        assert yaml.safe_load(seed.read_text()) == expected
        assert seed.stat().st_mode & 0o077 == 0
        run("./configx", "validate", "config", "--ready", seed)
        if shutil.which("cloud-init"):
            run("cloud-init", "schema", "--config-file", seed)
    if shutil.which("genisoimage"):
        iso_dir = root / "iso"
        iso_dir.mkdir()
        catalog = root / "contents/casper"
        catalog.mkdir(parents=True)
        (catalog / "install-sources.yaml").write_text(
            "sources:\n"
            "  - {id: ubuntu-desktop, variant: desktop, name: {en: Ubuntu Desktop}}\n"
            "  - {id: ubuntu-desktop-minimal, variant: desktop, default: true}\n")
        demo = iso_dir / "ubuntu.iso"
        run("genisoimage", "-quiet", "-R", "-V", "Ubuntu 26.04 LTS amd64", "-o",
            demo, catalog.parent)
        listing = run("./configx", "inspect", "iso", demo, capture_output=True, text=True).stdout
        assert "ubuntu-desktop  Full Ubuntu Desktop" in listing
        assert "ubuntu-desktop-minimal  Minimal Ubuntu Desktop (default)" in listing
        run("./configx", "validate", "ventoy", root)
        run("./configx", "validate", "config", "--release", "26.04", "--iso", demo, input_file)
        result = subprocess.run(["./configx", "validate", "config", "--release", "24.04",
                                 "--iso", demo, input_file], capture_output=True)
        assert result.returncode and b"does not match" in result.stderr
        template = root / "ventoy/autoinstall.yaml"
        template.write_text(template.read_text().replace("version: 1", "version: 1\n  source: {id: missing}"))
        result = subprocess.run(["./configx", "validate", "ventoy", root], capture_output=True)
        assert result.returncode and b"source unavailable" in result.stderr
        template.unlink()
        template.symlink_to(input_file.resolve())
        result = subprocess.run(["./configx", "validate", "ventoy", root], capture_output=True)
        assert result.returncode
        print("Ventoy mapping, release, unavailable source and symlink checks passed")

    validator = os.environ.get("SUBIQUITY_VALIDATOR")
    if validator:
        script = Path(validator).resolve(strict=True)
        if os.getuid() == 0:
            raise SystemExit("Run Subiquity pre-validation as an ordinary user")
        run(script, root / "nocloud/user-data", cwd=script.parent.parent)
    else:
        print("SKIP Subiquity pre-validation (SUBIQUITY_VALIDATOR unset)")
    if shutil.which("cloud-init"):
        target = root / "installed"
        target.write_text("#cloud-config\n" + yaml.safe_dump(expected["autoinstall"]["user-data"]))
        run("cloud-init", "schema", "--config-file", target)
    else:
        print("SKIP external cloud-init comparison (cloud-init unavailable)")
    print("Staged NoCloud, Ventoy and first-boot cloud-config checks passed")
