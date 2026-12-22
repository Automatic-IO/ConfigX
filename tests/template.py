"""Author and fill a private template through the terminal outside the repo."""
from pathlib import Path
import tempfile

import pexpect
import yaml

cli = str(Path("configx").resolve())


def start(*args):
    child = pexpect.spawn(cli, list(args), cwd=work, encoding="utf8", timeout=8,
                          dimensions=(26, 120))
    if child.expect_exact(["CONFIGX", "\x1b[6n"]) == 1:
        child.send("\x1b]11;rgb:0000/0000/0000\x1b\\\x1b[1;1R")
        child.expect_exact("CONFIGX")
    return child


def finish(child):
    child.expect(pexpect.EOF)
    child.close()
    assert child.exitstatus == 0, child.before


with tempfile.TemporaryDirectory() as work:
    src = Path(work, "host.yaml")
    src.write_text("""#cloud-config
autoinstall:
  version: 1
  identity:
    hostname: machine
    username: worker
    password: $6$salt$synthetic
""")
    original = src.read_bytes()
    child = start("edit", "config", src.name)
    child.send("\x1b[21~")  # F10
    child.expect_exact("Save as template")
    child.send(" ")
    child.expect_exact("${IDENTITY_HOSTNAME}")
    child.send("\x13")
    child.expect_exact("Save as a new file")
    child.send("\r")
    finish(child)
    template = Path(work, "host.template.yaml")
    assert "synthetic" not in template.read_text()
    assert src.read_bytes() == original
    Path(work, ".env").write_text("IDENTITY_PASSWORD='$6$salt$replacement'\n")
    child = start("create", "config", "--template", template.name, "-o", "result.yaml")
    child.expect_exact("1 of 2 answered")
    child.send("\r")
    child.send("target-host")
    child.send("\r")
    child.expect_exact("2 of 2 answered")
    child.send("\x13")
    child.expect_exact("INSTALLATION REVIEW")
    child.send("s")
    finish(child)
    result = yaml.safe_load(Path(work, "result.yaml").read_text())
    assert result["autoinstall"]["identity"] == {
        "hostname": "target-host", "username": "worker", "password": "$6$salt$replacement"
    }
    assert src.read_bytes() == original
