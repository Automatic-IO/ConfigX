"""Schema-only synthetic examples. Never deliver the combined document to a guest."""
import json
from pathlib import Path
import subprocess
import tempfile

import jsonschema
import yaml

schema = json.loads(Path("profiles/cloud-init/schema.json").read_text())
validator = jsonschema.validators.validator_for(schema)(schema)
cases = {
    "apk_repos": {"preserve_repositories": True},
    "apt": {"preserve_sources_list": True},
    "autoinstall": {"version": 1, "user-data": {"hostname": "installed"}},
    "bootcmd": [["echo", "hello"]],
    "byobu_by_default": "disable",
    "ca-certs": {"remove_defaults": False},
    "ca_certs": {"remove_defaults": False},
    "chef": {"directories": ["/tmp/test"]},
    "chpasswd": {"expire": True},
    "fan": {"config": "demo"},
    "keyboard": {"layout": "it"},
    "landscape": {"client": {"account_name": "demo", "computer_title": "demo"}},
    "lxd": {"init": {}},
    "locale": "it_IT.UTF-8",
    "mount_default_fields": ["none", "none", "auto", "defaults", "0", "0"],
    "mounts": [["/dev/vdb", "/mnt/demo"]],
    "packages": ["vim", ["curl", "1.0"]],
    "phone_home": {"url": "https://example.invalid/"},
    "power_state": {"mode": "poweroff"},
    "runcmd": ["echo demo", ["true"]],
    "snap": {"commands": ["install hello-world"]},
    "ssh": {"emit_keys_to_console": False},
    "ssh_authorized_keys": ["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"],
    "ssh_genkeytypes": ["ed25519"],
    "ssh_pwauth": False,
    "timezone": "UTC",
    "users": ["default", {"name": "demo", "lock_passwd": True}],
    "wireguard": None,
    "write_files": [{"path": "/etc/demo", "permissions": "0600", "content": "first\nsecond\n"}],
    "yum_repos": {"example": {"baseurl": "https://example.invalid/"}},
}
for key in schema["properties"]:
    if key not in cases:
        candidates = [True, {}, [], ["demo"], 1, "example", {"enabled": False}]
        cases[key] = next(v for v in candidates if validator.is_valid({key: v}))
assert set(cases) == set(schema["properties"])
validator.validate(cases)

with tempfile.TemporaryDirectory() as work:
    source, output = (Path(work) / name for name in ("source", "output"))
    for nested in (False, True):
        data = dict(cases)
        if nested:
            del data["autoinstall"]
            data = {"autoinstall": {"version": 1, "user-data": data}}
        source.write_text("#cloud-config\n" + yaml.safe_dump(data))
        builtin = "builtin://ubuntu-autoinstall" if nested else "builtin://cloud-init"
        subprocess.run(["./configx", "create", "config", "--force", "--schema", builtin, "--non-interactive",
                        "--from", source, "--output", output], check=True)
        assert yaml.safe_load(output.read_text()) == data
        subprocess.run(["./configx", "validate", "config", "--ready", output], check=True)
    print(f"Round-tripped {len(cases)} cloud-config keys and {len(cases)-1} nested keys")
