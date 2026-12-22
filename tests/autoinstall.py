"""Offline acceptance checks against an unmodified Subiquity schema.

Usage: python3 tests/autoinstall.py path/to/autoinstall-schema.json [--http]
Requires PyYAML, jsonschema, pexpect and a built ./configx.
"""
from concurrent.futures import ThreadPoolExecutor
import hashlib
import io
import time
import json
from pathlib import Path
import stat
import subprocess
import sys
import tempfile

import jsonschema
import pexpect
import yaml

CLI = str(Path("configx").resolve())
SCHEMA = Path(sys.argv[1]).resolve()
schema = json.loads(SCHEMA.read_text())
validator = jsonschema.Draft202012Validator(schema)
print("Schema SHA256", hashlib.sha256(SCHEMA.read_bytes()).hexdigest())

schema_source = str(SCHEMA)
if "--http" in sys.argv[2:]:
    from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
    from threading import Thread

    class SchemaHandler(BaseHTTPRequestHandler):
        def do_GET(self):
            if self.path != "/schema":
                self.send_error(404)
                return
            self.send_response(200)
            self.end_headers()
            self.wfile.write(SCHEMA.read_bytes())

        def log_message(self, *args):
            pass

    server = ThreadingHTTPServer(("127.0.0.1", 0), SchemaHandler)
    Thread(target=server.serve_forever, daemon=True).start()
    schema_source = f"http://127.0.0.1:{server.server_port}/schema"
    print("Serving schema at", schema_source)

# Synthetic schema fixtures only. These values are never sent to an installer.
SECRET = "$6$test$synthetic-hash"
TOKEN = "C" + "A" * 23
IDENTITY = dict(hostname="demo-host", username="demo", password=SECRET)
CASES = {
    "interactive-sections": ["storage"],
    "early-commands": ["true", ["echo", "test"]],
    "reporting": {"builtin": {"type": "print"}},
    "error-commands": [["echo", "failed"]],
    "user-data": {"preserve_hostname": True},
    "packages": ["vim", "git", "python3"],
    "debconf-selections": "test test/key string foo\n",
    "locale": "en_US.UTF-8",
    "refresh-installer": {"update": False},
    "kernel": {"flavor": "generic"},
    "kernel-crash-dumps": {"enabled": None},
    "keyboard": {"layout": "us", "toggle": None},
    "zdevs": [{"id": "0.0.1234", "enabled": True}],
    "source": {"search_drivers": False},
    "network": {"version": 2, "ethernets": {"eth0": {"dhcp4": True}}},
    "ubuntu-pro": {"token": TOKEN},
    "ubuntu-advantage": {"token": TOKEN},
    "proxy": None,
    "apt": {"mirror-selection": {"primary": ["country-mirror", {"uri": "https://example.org"}]},
            "disable_components": ["multiverse"]},
    "storage": {"layout": {"name": "direct"}},
    "identity": IDENTITY,
    "ssh": {"install-server": True, "authorized-keys": ["synthetic-key"]},
    "snaps": [{"name": "test", "classic": False}],
    "active-directory": {"domain-name": "example.org", "admin-name": "demo"},
    "codecs": {"install": False},
    "drivers": {"install": True},
    "oem": {"install": "auto"},
    "timezone": "Europe/Rome",
    "updates": "security",
    "late-commands": ["true"],
    "shutdown": "reboot",
}
assert set(schema["properties"]) == set(CASES) | {"version"}


def run(*args, valid=True):
    result = subprocess.run([CLI, *args, "--schema", schema_source], capture_output=True,
                            text=True, timeout=15, stdin=subprocess.DEVNULL)
    log = result.stderr + result.stdout
    assert SECRET not in log and TOKEN not in log
    assert result.returncode == (0 if valid else 1), log


def verify(expected):
    doc = yaml.safe_load(output.read_text())
    validator.validate(doc)
    assert json.dumps(doc, sort_keys=True) == json.dumps(expected, sort_keys=True)
    assert stat.S_IMODE(output.stat().st_mode) == 0o600
    run("validate", "config", str(output))


def batch(doc):
    values.write_text(json.dumps(doc))
    valid = validator.is_valid(doc)
    output.write_text("unchanged")
    run(*generate, "--non-interactive", "--from", str(values), valid=valid)
    if valid:
        verify(doc)
    else:
        assert output.read_text() == "unchanged"


def bindings(spec, data, prefix=""):
    """Build CLI arguments independently of configx's traversal."""
    args = []
    for key, value in data.items():
        field = spec["properties"][key]
        path = prefix + key
        if key in ("password", "token"):
            secret_file = Path(work) / path
            secret_file.write_text(value)
            args.extend(["--secret-file", f"{path}={secret_file}"])
        elif field.get("properties") and isinstance(value, dict):
            args.extend(bindings(field, value, path + "."))
        else:
            text = value if field.get("type") == "string" else json.dumps(value)
            args.extend(["--set", f"{path}={text}"])
    return args


with tempfile.TemporaryDirectory() as work:
    output = Path(work) / "out.yaml"
    values = Path(work) / "input.json"
    generate = ["create", "config", "--force", "--output", str(output)]
    for key, value in CASES.items():
        doc = {"version": 1, "identity": IDENTITY, key: value}
        validator.validate(doc)
        batch(doc)
        run(*generate, "--non-interactive", *bindings(schema, doc))
        verify(doc)
    print("Generated via flags and round-tripped all", len(CASES) + 1, "top-level properties")
    for extra in [
        {"network": {"network": {"version": 2}}},
        {"identity": dict(IDENTITY, groups=["sudo"])},
        {"identity": dict(IDENTITY, groups={"append": ["sudo"]})},
        {"oem": {"install": False}},
        {"kernel": {"package": "linux-generic"}},
        {"packages": [f"pkg-{i}" for i in range(10000)]},
    ]:
        doc = {"version": 1, "identity": IDENTITY, **extra}
        validator.validate(doc)
        batch(doc)
    print("Alternative branches and 10,000 package entries passed")
    invalid = [{}, {"version": 2}, {"version": "1"}, {"version": 1, "identity": {}},
               {"version": 1, "kernel": {"package": "linux", "flavor": "generic"}},
               {"version": 1, "network": {"version": 1}},
               {"version": 1, "packages": [1]},
               {"version": 1, "snaps": [{"classic": True}]},
               {"version": 1, "oem": {"install": "sometimes"}},
               {"version": 1, "ubuntu-pro": {"token": SECRET}}]
    for doc in invalid:
        assert not validator.is_valid(doc)
        if "identity" not in doc and doc:
            doc["identity"] = IDENTITY
        batch(doc)
    print(len(invalid), "invalid inputs rejected without replacing output")

    for rejected in [
        {"version": 1}, {"version": 1, "user-data": {}},
        {"version": 1, "packages": ["vim"]},
        {"version": 1, "identity": dict(IDENTITY, hostname="  ")},
        {"version": 1, "identity": dict(IDENTITY, username="")},
        {"version": 1, "identity": dict(IDENTITY, password="plaintext")},
    ]:
        validator.validate(rejected)
        values.write_text(json.dumps(rejected))
        run("validate", "config", str(values))
        run(*generate, "--non-interactive", "--from", str(values), valid=False)
        assert output.read_text() == "unchanged"
    run(*generate, "--non-interactive", "--set", "version=1", valid=False)
    assert output.read_text() == "unchanged"
    print("Schema-valid but incomplete inputs blocked")
    values.write_text(SECRET + "\n")
    run(*generate, "--non-interactive", "--set", "version=1",
        "--set", "identity.username=demo", "--set", "identity.hostname=demo-host",
        "--secret-file", f"identity.password={values}", "--set", "proxy=null",
        "--set", 'packages=["vim","git"]', "--set", "ssh.install-server=true",
        "--set", 'network={"version":2}', "--set", 'oem.install="auto"')
    verify({"version": 1, "identity": IDENTITY, "proxy": None, "packages": ["vim", "git"],
            "ssh": {"install-server": True}, "network": {"version": 2}, "oem": {"install": "auto"}})
    for name in ["identity.password", "ubuntu-pro.token", "ubuntu-advantage.token"]:
        run(*generate, "--non-interactive", "--set", "version=1", "--set", name+"="+SECRET,
            valid=False)

    run(*generate, "--non-interactive", "--set", "version=1",
        "--set", 'user-data={"id":9007199254740993}')
    verify({"version": 1, "user-data": {"id": 9007199254740993}})

    def publish(i):
        run(*generate, "--non-interactive", "--set", "version=1", "--set", f"locale=test-{i}",
            "--set", f"timezone=zone-{i}", "--from", str(values))

    values.write_text(json.dumps({"identity": IDENTITY}))
    with ThreadPoolExecutor(max_workers=8) as pool:
        list(pool.map(publish, range(64)))
    winner = yaml.safe_load(output.read_text())["locale"].split("-")[1]
    verify({"version": 1, "identity": IDENTITY, "locale": f"test-{winner}", "timezone": f"zone-{winner}"})
    assert not list(Path(work).glob(".configx-*"))
    print("Large integer and 64 competing writes passed")

    def terminal(*args, edit=False):
        operation = ["edit", "config", str(output)] if edit else generate
        child = pexpect.spawn(CLI, [*operation, "--schema", schema_source, *args],
                              encoding="utf8", timeout=5, dimensions=(26, 100))
        child.logfile_read = io.StringIO()
        # Emulate a terminal answering Bubble Tea's background/cursor query.
        if child.expect_exact(["CONFIGX", "\x1b[6n"]) == 1:
            child.send("\x1b]11;rgb:0000/0000/0000\x1b\\\x1b[1;1R")
            child.expect_exact("CONFIGX")
        return child

    def send(*keys):
        for key in keys:
            child.send(key)
            time.sleep(0.055)

    def finish(code):
        child.expect(pexpect.EOF)
        child.close()
        log = child.logfile_read.getvalue()
        assert SECRET not in log and TOKEN not in log and "plaintext" not in log
        assert child.exitstatus == code
        return log

    enter, esc, cancel = "\r", "\x1b", "\x03"
    identity_keys = ("j",) * 5 + (enter,)
    original = output.read_bytes()
    child = terminal()
    send(*identity_keys, enter, "demo-host", enter, esc, "r", "s", cancel)
    log = finish(1)
    assert "Incomplete" in log and output.read_bytes() == original

    child = terminal()
    send("r", "s", esc, *identity_keys, enter, "demo-host", enter,
         "j", enter, "demo", enter, enter, "plaintext", enter)
    child.expect_exact("precomputed password hash")
    send("\x15", SECRET, enter, esc, "/", "packages", enter, enter,
         "a", "vim", enter, "a", "git", enter, esc, esc, "/", "ssh", enter,
         enter, "/", "install-server", enter, enter, enter, "r")
    child.expect_exact("Replace existing file")
    assert output.read_bytes() == original
    send("s")
    finish(0)
    verify({"version": 1, "identity": IDENTITY, "packages": ["vim", "git"],
            "ssh": {"install-server": True}})

    original = output.read_bytes()
    for keys in [("r", cancel), (*identity_keys, enter, "other", enter, esc, "q")]:
        child = terminal("--from", str(output))
        send(*keys)
        finish(1)
        assert output.read_bytes() == original
    child = terminal("--from", str(output), "--dry-run")
    child.setwinsize(14, 42)
    send("/", "no-such-field", enter, esc)
    child.setwinsize(42, 140)
    send("r", "s")
    assert "No matches" in finish(0)
    assert output.read_bytes() == original
    child = terminal()
    send("/", "user-data", enter, "e", '{"users":["default"]}', enter, "r", "s")
    finish(0)
    verify({"version": 1, "user-data": {"users": ["default"]}})
    # Preview loaded groups and confirm the saved values in the review screen.
    for groups, visible in [
        (["adm", "docker"], "docker"),
        ({"append": ["audio"], "override": ["wheel"]}, "wheel"),
    ]:
        source = {"version": 1, "identity": dict(IDENTITY, groups=groups)}
        values.write_text(json.dumps(source))
        child = terminal("--from", str(values))
        send(*identity_keys, "j", "j", "j", "j")
        child.expect_exact(visible)
        send("e", "\x15", '["edited"]', esc, "r")
        child.expect_exact("REVIEW")
        child.expect_exact(visible)
        send("s")
        finish(0)
        verify(source)
    print("Group previews and cancelled edits passed for both groups forms")

    # Build both group formats through the selector and list editor, without JSON.
    values.write_text(json.dumps({"identity": IDENTITY}))
    child = terminal("--from", str(values))
    send(*identity_keys, "j", "j", "j", "j", enter)
    child.expect_exact("Group list")
    child.expect_exact("Append or override")
    send(enter, "a", "docker", enter, "a", "adm", enter, "K", "c", "d", "u", "U")
    send("\x1bOQ")
    child.expect_exact("Scroll")
    send(esc, "r", "s")
    finish(0)
    verify({"version": 1, "identity": dict(IDENTITY, groups=["adm", "docker"])})
    child = terminal("--from", str(output))
    send(*identity_keys, "j", "j", "j", "j", enter, "append", enter, enter,
         "a", "wheel", enter, esc, "j", enter, "a", "ops", enter, "r", "s")
    finish(0)
    verify({"version": 1, "identity": dict(IDENTITY, groups={"append": ["wheel"], "override": ["ops"]})})
    print("Structured group entry, switching, reorder, duplicate, delete, undo, redo and F2 passed")
    # Repair an invalid version loaded from disk, including on an in-place edit.
    output.write_text(json.dumps({"version": 6, "identity": IDENTITY}))
    child = terminal("--from", str(output))
    send("/", "version", enter, enter, "r", "s")
    assert "Restored version 1" in finish(0)
    verify({"version": 1, "identity": IDENTITY})

    # Deleting the only login configuration must disable saving again.
    original = output.read_bytes()
    child = terminal("--from", str(output))
    send("/", "identity", enter, "d", "r", "s", cancel)
    assert "Incomplete" in finish(1)
    assert output.read_bytes() == original
    print("TUI regression, identity, user-data, secrets, search, lists, resize, dry run and cancellation passed")

    # Standalone validation keeps the raw schema contract. Readiness adds
    # profile rules without generating or changing any values.
    output.write_text("version: 1\n")
    run("validate", "config", str(output))
    run("validate", "config", "--ready", str(output), valid=False)
    assert output.read_text() == "version: 1\n"
    f3, f5 = "\x1bOR", "\x1b[15~"
    broken = {"version": 1, "identity": IDENTITY, "packages": ["vim", 42]}
    output.write_text(json.dumps(broken))
    child = terminal(edit=True)
    send(f5)
    child.expect_exact("packages[1]")
    send(enter, enter, "git", enter, f3)
    child.expect_exact("CHANGES")
    child.expect_exact("packages[1]")
    assert json.loads(output.read_text()) == broken
    send(esc, "r", "s")
    finish(0)
    verify(dict(broken, packages=["vim", "git"]))
    run("validate", "config", "--ready", str(output))

    original = b"# keep comments on no-op\n" + output.read_bytes()
    output.write_bytes(original)
    child = terminal(edit=True)
    send(f3)
    child.expect_exact("No value changes")
    send(esc, "r", "s")
    finish(0)
    assert output.read_bytes() == original

    child = terminal(edit=True)
    send("j", enter, "it_IT.UTF-8", enter, "r")
    child.expect_exact("Replace existing file")
    output.write_bytes(original + b"# external change\n")
    send("s")
    assert "file changed while editing" in finish(1)
    assert output.read_bytes() == original + b"# external change\n"
    print("Readiness, F5 navigation, F3 diff, editing, no-op and concurrent modification passed")

    # Keep cloud-init siblings intact and out of the editor and diff.
    values.write_text(json.dumps({"identity": IDENTITY}))
    run(*generate, "--non-interactive", "--format", "cloud-config", "--from", str(values))
    seed = output.read_text()
    assert seed.startswith("#cloud-config\n")
    assert yaml.safe_load(seed) == {"autoinstall": {"version": 1, "identity": IDENTITY}}
    output.write_text(seed + 'custom: private-sibling-value\n')
    child = terminal(edit=True)
    send("j", enter, "it_IT.UTF-8", enter, f3, esc, "r", "s")
    assert "private-sibling-value" not in finish(0)
    assert output.read_text().startswith("#cloud-config\n")
    assert yaml.safe_load(output.read_text()) == {
        "autoinstall": {"version": 1, "identity": IDENTITY, "locale": "it_IT.UTF-8"},
        "custom": "private-sibling-value",
    }
    run("validate", "config", "--ready", str(output))
    print("Cloud-config generation and wrapped in-place edit passed")
