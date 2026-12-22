"""Exercise the no-argument terminal launcher from outside the checkout."""
from pathlib import Path
import subprocess
import sys
import tempfile

import pexpect

cli = str(Path(sys.argv[1] if len(sys.argv) > 1 else "./configx").resolve())
schema = str(Path("profiles/ubuntu-autoinstall/subiquity.schema.json").resolve())


def start():
    child = pexpect.spawn(cli, cwd=work, encoding="utf8", timeout=6, dimensions=(26, 100))
    if child.expect_exact(["Choose an action", "\x1b[6n"]) == 1:
        child.send("\x1b]11;rgb:0000/0000/0000\x1b\\\x1b[1;1R")
        child.expect_exact("Choose an action")
    return child


def finish(child, code=0):
    child.expect(pexpect.EOF)
    child.close()
    assert child.exitstatus == code, child.before


with tempfile.TemporaryDirectory() as work:
    child = start()
    child.send("\x03")
    finish(child)
    assert not list(Path(work).iterdir())

    path = Path(work, "autoinstall.yaml")
    original = "version: 1\nuser-data:\n  timezone: Europe/Rome\n"
    path.write_text(original)
    for action in ("", "j", "jj"):
        child = start()
        for key in action + "\r\r":
            child.send(key)
        if not action:
            for key in "\r\r\r":
                child.send(key)
            child.expect_exact("autoinstall.yaml")
        else:
            child.expect_exact("Configuration file")
            child.send(path.name)
        child.send("\r")
        if action == "jj":
            child.expect_exact("Configuration valid.")
            finish(child)
        else:
            child.expect_exact("CONFIGX")
            child.send("\x03")
            finish(child, 1)
        assert path.read_text() == original

    child = start()
    for key in "\r\rjj\r":
        child.send(key)
    child.expect_exact("Schema path")
    child.send(schema + "\r")
    child.expect_exact("config.yaml")
    child.send("\x15autoinstall.yaml\r")
    child.expect_exact("CONFIGX")
    child.send("\x03")
    finish(child, 1)
    for args in ([], ["--help"]):
        assert "Usage:" in subprocess.check_output([cli, *args], stdin=subprocess.DEVNULL, text=True)
    print("Launcher create, edit, validate, custom schema, cancellation and help passed")

    # An incomplete review can only save a private sibling, never the existing target.
    child = start()
    for key in "\r" * 5:
        child.send(key)
    child.expect_exact("autoinstall.yaml")
    child.send("\r")
    child.expect_exact("CONFIGX")
    for key in ["j", "\r", "en_US.UTF-8", "\r", "\x13"]:
        child.send(key)
    child.expect_exact("Save draft")
    child.send("d")
    child.expect_exact("Saved incomplete draft:")
    finish(child)
    draft, = Path(work).glob("configx-draft-*.yaml")
    assert draft.stat().st_mode & 0o777 == 0o600
    header = ("#cloud-config\n# yaml-language-server: $schema=https://raw.githubusercontent.com/"
              "canonical/cloud-init/main/cloudinit/config/schemas/schema-cloud-config-v1.json\n")
    assert draft.read_text() == header + "autoinstall:\n  version: 1\n  locale: en_US.UTF-8\n"
    assert path.read_text() == original

    child = start()
    for key in ["j", "\r", "\r"]:
        child.send(key)
    child.expect_exact("Configuration file")
    child.send(draft.name + "\r")
    child.expect_exact("CONFIGX")
    for key in ["/", "user-data", "\r", "e", '{"users":["default"]}', "\r", "r", "s"]:
        child.send(key)
    finish(child)
    subprocess.run([cli, "validate", "config", "--ready", "--schema", "builtin://ubuntu-autoinstall",
                    str(draft)], check=True)
    assert "en_US.UTF-8" in draft.read_text()
    assert path.read_text() == original
    print("Private draft, resume, completion and original preservation passed")

    # The general cloud-init profile has a header and no installer wrapper.
    child = start()
    for key in "\r\r\rj\r\r":
        child.send(key)
    child.expect_exact("CONFIGX")
    for key in ["j", "\r", "cloud-host", "\r", "r", "s"]:
        child.send(key)
    finish(child)
    output = Path(work, "user-data")
    assert output.read_text() == header + "hostname: cloud-host\n"
    subprocess.run([cli, "validate", "config", "--ready", "--schema", "builtin://cloud-init", str(output)], check=True)
    print("Cloud-init generation and validation passed")

    # Edit the standalone fixture with the built-in Ubuntu form.
    child = start()
    for key in ["j", "\r", "\r", path.name, "\r"]:
        child.send(key)
    child.expect_exact("CONFIGX")
    for key in ["/", "storage", "\r", "\r"]:
        child.send(key)
    child.expect_exact("Guided layout")
    child.send("\r")
    child.expect_exact("Layout type")
    child.send("\r")
    child.expect_exact("Logical volumes")
    for key in ["lvm", "\r", "\r", "\r", "example-ssd", "\r", "\x1b"]:
        child.send(key)
    child.expect_exact("LVM root size")
    for key in ["j", "\r", "all", "\r", "r", "s"]:
        child.send(key)
    finish(child)
    assert "storage:\n  layout:\n    name: lvm\n    match:\n      serial: example-ssd\n    sizing-policy: all\n" in path.read_text()
    assert "timezone: Europe/Rome" in path.read_text()
    print("Guided storage, disk matching and LVM sizing passed")

    def edit(file, keys, *flags):
        child = pexpect.spawn(cli, ["edit", "config", str(file), *flags], cwd=work, encoding="utf8",
                              timeout=6, dimensions=(26, 100))
        if child.expect_exact(["CONFIGX", "\x1b[6n"]) == 1:
            child.send("\x1b]11;rgb:0000/0000/0000\x1b\\\x1b[1;1R")
            child.expect_exact("CONFIGX")
        for key in keys:
            child.send(key)
        finish(child)

    body = b"# keep me\r\nautoinstall: {version: 1, user-data: {hostname: demo}}\r\n"
    path.write_bytes(b"#cloud-config\r\n" + body)
    edit(path, ["r", "s"], "--schema-comment=false")
    assert path.read_bytes() == b"#cloud-config\r\n" + body
    edit(path, ["r", "s"])
    data = path.read_bytes()
    assert data.startswith(b"#cloud-config\r\n# yaml-language-server: $schema=https://")
    assert data.endswith(b"\r\n" + body)
    edit(path, ["j", "\r", "it_IT.UTF-8", "\r", "r", "s"])
    assert "locale: it_IT.UTF-8" in path.read_text()
    assert path.read_text().count("# yaml-language-server:") == 1
    subprocess.run([cli, "validate", "config", "--ready", str(path)], check=True)

    custom = Path(work, "service.yml")
    custom.write_text("port: 80\n")
    Path(work, "service.schema.json").write_text(
        '{"type":"object","properties":{"port":{"type":"integer"}}}')
    edit(custom, ["\r", "\x15", "8080", "\r", "r", "s"])
    assert custom.read_text() == "# yaml-language-server: $schema=service.schema.json\nport: 8080\n"
    renamed = custom.rename(Path(work, "renamed.yaml"))
    edit(renamed, ["\r", "\x15", "81", "\r", "r", "s"])
    assert renamed.read_text().endswith("service.schema.json\nport: 81\n")
    subprocess.run([cli, "validate", "config", str(renamed)], check=True)
    print("Schema detection, comment-only updates, custom edits and validation passed")
