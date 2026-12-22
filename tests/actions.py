"""Exercise action/context commands and reject obsolete invocations in isolation."""
import io
import json
from pathlib import Path
import subprocess
import tempfile

import pexpect
import yaml

cli = str(Path("configx").resolve())


def run(*args, ok=True):
    result = subprocess.run([cli, *args], cwd=work, text=True, capture_output=True,
                            stdin=subprocess.DEVNULL, timeout=15)
    assert (result.returncode == 0) == ok, (args, result.stderr)
    return result.stdout if ok else result.stderr


def start(*args, dimensions=(26, 120), log=None):
    child = pexpect.spawn(cli, list(args), cwd=work, encoding="utf8",
                          dimensions=dimensions, timeout=10)
    child.logfile_read = log
    if child.expect_exact(["ConfigX", "CONFIGX", "\x1b[6n"]) == 2:
        child.send("\x1b]11;rgb:0000/0000/0000\x1b\\\x1b[1;1R")
        child.expect_exact(["ConfigX", "CONFIGX"])
    return child


def finish(child):
    child.expect(pexpect.EOF)
    child.close()
    assert child.exitstatus == 0, child.before


with tempfile.TemporaryDirectory() as work:
    root = Path(work)
    for action, contexts in {
        "create": "config template",
        "edit": "config template",
        "validate": "config template ventoy",
        "inspect": "config template profile schema iso ventoy",
        "list": "profiles schemas templates",
        "export": "config template nocloud ventoy env",
    }.items():
        help_text = run(action, "--help")
        for context in contexts.split():
            assert context in help_text
            assert "Examples:" in run(action, context, "--help")
    assert "ConfigX" in run("version")
    assert run("--version")
    assert "ubuntu-autoinstall" in run("list", "profiles")
    assert "builtin://cloud-init" in run("list", "schemas")
    assert "identity.hostname" in run("inspect", "profile", "ubuntu-autoinstall",
                                      "--filter", "identity.hostname")
    assert run("list", "profiles", "--quiet") == ""
    assert "usage" in run("validate", "config", ok=False).lower()
    assert "non-interactive" not in run("edit", "config", "host.yaml", ok=False)
    args = ["create", "config", "-p", "ubuntu-autoinstall", "--non-interactive",
            "--set", 'user-data={"hostname":"demo"}']
    run(*args)
    config = root / "autoinstall.yaml"
    original = config.read_bytes()
    assert original.startswith(b"#cloud-config\n")
    assert "--force" in run(*args, ok=False)
    for cmd in (["generate", *args[2:]], ["edit", config.name], ["validate", config.name],
                ["export", config.name], ["template", config.name], ["inventory"],
                ["inspect-iso", "demo.iso"], ["check-ventoy", "."],
                [*args, "--values", config.name], [*args, "--cloud-config"]):
        run(*cmd, ok=False)
        assert config.read_bytes() == original
    run(*args, "-f", "--format", "standalone")
    assert not config.read_bytes().startswith(b"#cloud-config")
    run(*args, "-f", "--format", "media")
    assert yaml.safe_load(config.read_text()) == yaml.safe_load(original)
    config.write_bytes(original)
    run("create", "template", "--from", config.name, "--var", "user-data.hostname=HOST",
        "--non-interactive")
    tpl = root / "autoinstall.template.yaml"
    assert tpl.name in run("list", "templates")
    assert "HOST" in run("inspect", "template", tpl.name)
    assert "--force" not in run("create", "config", "-t", tpl.name, "--set",
                                "HOST=demo", "--non-interactive", ok=False)
    assert "unresolved" in run("validate", "config", tpl.name, "--ready", ok=False)
    assert "unresolved" in run("export", "nocloud", tpl.name, "-o", "unsafe", ok=False)
    assert not (root / "unsafe").exists()
    (root / ".env").write_text("invalid assignment\n")
    run("validate", "template", tpl.name)
    example = root / ".env.example"
    assert example.exists()
    run("export", "env", tpl.name, "-o", "explicit.env")
    assert example.read_bytes() == (root / "explicit.env").read_bytes()
    assert "# HOST=" in example.read_text() and "demo" not in example.read_text()
    run("export", "env", tpl.name, ok=False)
    assert example.stat().st_mode & 0o777 == 0o600
    child = start("export", "ventoy", config.name, "-o", "guided")
    child.expect_exact("Volume-relative ISO path")
    child.send("\x15/iso/test.iso\r")
    finish(child)
    assert "/iso/test.iso" in (root / "guided/ventoy.json").read_text()
    child = start("export", "nocloud", config.name)
    child.expect_exact("New staging directory")
    child.send("guided-seed\r")
    finish(child)
    assert (root / "guided-seed/meta-data").exists()
    run("export", "template", tpl.name, "-o", "share.template.yaml")
    run("export", "config", config.name, "-o", "share.yaml")
    run("export", "nocloud", config.name, "-o", "seed")
    run("export", "ventoy", config.name, "--image", "/iso/ubuntu.iso", "-o", "ventoy")
    assert "/iso/ubuntu.iso" in run("inspect", "ventoy", ".")
    assert "iso/ubuntu.iso" in run("validate", "ventoy", ".", ok=False)
    (root / ".env").write_text("HOST=lab\n")
    run("create", "config", "--template", tpl.name, "--non-interactive", "-o", "lab.yaml")
    assert "lab" in (root / "lab.yaml").read_text()
    assert json.loads(run("validate", "config", "lab.yaml", "--ready", "--json"))["ready_checked"]
    assert "lab" not in run("inspect", "config", "lab.yaml")
    for dimensions in [(16, 42), (20, 60), (24, 80), (32, 120)]:
        log = io.StringIO()
        child = start("create", "config", "-t", tpl.name, "-o", "cancel.yaml",
                      dimensions=dimensions, log=log)
        child.expect_exact("1 of 1 answered")
        child.send("\x13")
        child.expect_exact("INSTALLATION REVIEW")
        child.send("\x1bOR")
        child.expect_exact("CHANGES")
        child.send("\x1b")
        child.expect_exact("INSTALLATION REVIEW")
        child.send("\x03")
        child.expect_exact("Cancelled. No file written.")
        child.expect(pexpect.EOF)
        child.close()
        assert child.exitstatus == 1 and "--help" not in log.getvalue()
        assert not (root / "cancel.yaml").exists()
    log = io.StringIO()
    child = start("edit", "config", config.name, "--sensitive", "user-data.hostname", log=log)
    child.send("r")
    child.expect_exact("INSTALLATION REVIEW")
    child.send("\x03")
    child.expect(pexpect.EOF)
    child.close()
    assert child.exitstatus == 1 and "demo" not in log.getvalue()
    child = start("edit", "config", config.name, "-o", "copy.yaml")
    child.send("r")
    child.send("s")
    finish(child)
    assert (root / "copy.yaml").exists() and config.read_bytes() == original
    service = root / "service.template.yaml"
    service.write_text("# yaml-language-server: $schema=service.schema.json\nport: ${PORT:-8080}\n")
    (root / "service.schema.json").write_text('{"type":"object","properties":{"port":{"type":"integer"}}}')
    child = start("edit", "template", service.name)
    child.expect_exact("Edit template")
    for key in ["\r", "\x15", "${APP_PORT:-9090}", "\r", "\x13"]:
        child.send(key)
    finish(child)
    assert "${APP_PORT:-9090}" in service.read_text()
    child = start("create", "config", "-t", service.name, "-o", "result.yaml")
    child.expect_exact("Default")
    child.send("\x1b[19~")
    child.expect_exact("Full editor")
    child.send("\x1b[19~")
    child.expect_exact("Template answers restored")
    child.send("\x13")
    child.expect_exact("Schema checks passed")
    child.send("s")
    finish(child)
    assert yaml.safe_load((root / "result.yaml").read_text()) == {"port": 9090}
    (root / "unknown.yaml").write_text("port: 42\n")
    child = start("validate", "config", "unknown.yaml")
    child.expect_exact("Schema not detected")
    for key in ["j", "j", "\r", "service.schema.json", "\r"]:
        child.send(key)
    child.expect_exact("Configuration valid.")
    finish(child)
    print("Action discovery, format selection, safe writes, schema recovery and template editing passed")
