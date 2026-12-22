"""Run each available Ubuntu LTS Desktop and Server target in isolation."""
import argparse
import json
from pathlib import Path
import subprocess
import sys

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("images", type=Path, nargs="+")
parser.add_argument("--inspect-only", action="store_true")
parser.add_argument("--require-all", action="store_true", help="Fail if any target ISO is missing")
args = parser.parse_args()
targets = {(release, edition): [] for release in ("24.04", "26.04") for edition in ("desktop", "server")}
for image in args.images:
    media = json.loads(subprocess.check_output(["./configx", "inspect", "iso", "--json", image]))
    label = media["Label"]
    for (release, edition), images in targets.items():
        if release not in label or "amd64" not in label.lower():
            continue
        choices = [item for item in media["Sources"]
                   if item["Variant"] == edition or item["ID"].startswith("ubuntu-" + edition)]
        if choices:
            source = next((item for item in choices if item["Default"]), choices[0])
            images.append((image, source["ID"]))

failed = False
for (release, edition), images in targets.items():
    if not images:
        print("SKIP missing ISO", release, edition)
        failed |= args.require_all
    for image, source in images:
        print("Inspect" if args.inspect_only else "Boot", release, edition, image, source, flush=True)
        if not args.inspect_only:
            result = subprocess.run([sys.executable, Path(__file__).with_name("desktop.py"),
                                     "--iso", image, "--source", source])
            failed |= result.returncode != 0
            print("PASS" if result.returncode == 0 else "FAIL", release, edition)
if not any(targets.values()):
    raise SystemExit("No supported Ubuntu ISO found")
sys.exit(int(failed))
