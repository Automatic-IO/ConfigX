"""Check the inventory against pinned schemas, optionally comparing Canonical main."""
import argparse
import collections
import hashlib
import json
from pathlib import Path
import subprocess
import urllib.request

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--upstream", action="store_true")
args = parser.parse_args()
catalog = [json.loads(subprocess.check_output(["./configx", "inspect", "profile", name, "--json"]))
           for name in ("ubuntu-autoinstall", "cloud-init")]
lock = json.loads(Path("profiles/schemas.lock.json").read_text())
failed = []
for path, pin in lock.items():
    raw = (Path("profiles") / path).read_bytes()
    item = next(p for p in catalog if p["source"] == pin["source"])
    schema = json.loads(raw)
    expected = set(schema["properties"])
    fields = item["form_fields"]
    actual = {f["path"].split(".")[0].split("[")[0] for f in fields}
    if expected != actual:
        failed.append(f"{path} missing {expected-actual}, extra {actual-expected}")
    if hashlib.sha256(raw).hexdigest() != pin["sha256"] or item["sha256"] != pin["sha256"]:
        failed.append(f"{path} check embedded schema and lock")
    print(path, len(expected), "top-level keys,", len(item.get("modules", [])), "modules")
    print("Form nodes including repeated branches:", dict(collections.Counter(f["control"] for f in fields)))
    if args.upstream:
        for version in (pin["revision"], "main"):
            url = pin["source"].replace("/main/", f"/{version}/")
            with urllib.request.urlopen(url, timeout=30) as response:
                data = response.read()
            if hashlib.sha256(data).hexdigest() != pin["sha256"]:
                upstream = set(json.loads(data)["properties"])
                failed.append(f"{path} differs from {version}, added {upstream-expected}, removed {expected-upstream}")
if failed:
    raise SystemExit("\n".join(failed))
