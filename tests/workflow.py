"""Exercise the actual terminal shortcuts using only disposable files."""
import io
from pathlib import Path
import subprocess
import tempfile

import pexpect
import yaml

cli = str(Path("./configx").resolve())
with tempfile.TemporaryDirectory() as work:
    source = Path(work) / "autoinstall.yaml"
    original = """#cloud-config
# keep this note
autoinstall:
  version: 1
  source:
    id: ubuntu-desktop
  identity:
    hostname: demo-host
    username: demo
"""
    source.write_text(original)
    destination = Path(work) / "completed.yaml"
    terminal = pexpect.spawn(cli, ["edit", "config", str(source)], cwd=work, encoding="utf8",
                             dimensions=(28, 120), timeout=12)
    log = io.StringIO()
    terminal.logfile_read = log
    if terminal.expect_exact(["CONFIGX", "\x1b[6n"]) == 1:
        terminal.send("\x1b]11;rgb:0000/0000/0000\x1b\\\x1b[1;1R")
        terminal.expect_exact("CONFIGX")

    def send(*keys):
        for key in keys:
            terminal.send(key)
            terminal.expect(pexpect.TIMEOUT, timeout=.08)

    enter = "\r"
    f6, f8 = "\x1b[17~", "\x1b[19~"
    secret = "sample-only-login-password"
    send(f8, "source", enter, enter)
    assert "Full Ubuntu Desktop" in log.getvalue()
    assert "Minimal Ubuntu Desktop" in log.getvalue()
    send("minimal", enter)
    send(f8, "identity", enter, "/", "password", enter, f6)
    assert "New login password" in log.getvalue()
    send(secret, enter, secret, enter)
    assert "Confirm login password" in log.getvalue()
    terminal.send("\x10")
    terminal.expect_exact("Verify login password")
    send(secret)
    terminal.send(enter)
    terminal.expect_exact("Password matches")
    send("\x06", "debconf-selections", enter, "\x1b[18~", "line1", enter, "line2", "\x13")
    terminal.send("r")
    terminal.expect_exact("Minimal Ubuntu Desktop · ubuntu-desktop-minimal")
    send("\x01", "\x15", str(destination), enter)
    terminal.send("s")
    terminal.expect(pexpect.EOF)
    terminal.close()
    assert terminal.exitstatus == 0
    assert secret not in log.getvalue()
    assert str(destination) in log.getvalue()
    assert source.read_text() == original
    result = destination.read_text()
    assert secret not in result and "# keep this note" in result
    assert result.startswith("#cloud-config\n# yaml-language-server:")
    data = yaml.safe_load(result)["autoinstall"]
    assert data["source"]["id"] == "ubuntu-desktop-minimal"
    assert data["identity"]["password"].startswith("$6$")
    assert data["debconf-selections"] == "line1\nline2"
    subprocess.run([cli, "validate", "config", "--ready", destination], check=True)
    print("Setup checklist, hash creation, global search, multiline edit and Save As passed")
