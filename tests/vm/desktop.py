"""Generate and exercise a disposable Ubuntu Desktop Autoinstall seed."""
import argparse
import os
from pathlib import Path
import secrets
import subprocess
import tempfile
import time

import yaml


def run(*args, **kwargs):
    return subprocess.run(args, check=True, **kwargs)


def prepare(work, cli, schema):
    password_hash = work / "hash"
    with password_hash.open("xb") as out:
        run("openssl", "passwd", "-6", "-stdin", input=secrets.token_hex(32).encode() + b"\n",
            stdout=out)
    config = work / "autoinstall.yaml"
    run(cli, "generate", "--schema", schema, "--non-interactive",
        "--values", Path(__file__).with_suffix(".yaml"),
        "--set", "identity.hostname=cb-guest", "--set", "identity.username=cbdemo",
        "--secret-file", f"identity.password={password_hash}", "--output", config)
    run(cli, "validate", "--ready", "--schema", schema, config)
    user_data = work / "user-data"
    run(cli, "generate", "--schema", schema, "--values", config, "--non-interactive",
        "--cloud-config", "--output", user_data)
    run(cli, "validate", "--ready", "--schema", schema, user_data)
    seed = user_data.read_text()
    header = ("#cloud-config\n# yaml-language-server: $schema=https://raw.githubusercontent.com/"
              "canonical/cloud-init/main/cloudinit/config/schemas/schema-cloud-config-v1.json\n")
    if not seed.startswith(header) or seed.count("# yaml-language-server:") != 1:
        raise ValueError("expected exactly one cloud-init modeline after the header")
    # Ventoy's Linux hook splits metadata or expands variables for these markers.
    if "VENTOY_META_DATA_SPLIT" in seed or "$$VT_" in seed:
        raise ValueError("unexpected Ventoy template marker")
    if yaml.safe_load(seed) != {
        "autoinstall": yaml.safe_load(config.read_text())
    }:
        raise ValueError("cloud-config wrapper changed the generated values")
    (work / "meta-data").write_text("instance-id: cb-test-1\n")
    run("genisoimage", "-quiet", "-V", "cidata", "-J", "-r", "-o", "seed.iso",
        "user-data", "meta-data", cwd=work)


def milestones(work):
    serial = work / "serial.log"
    if not serial.exists():
        return set()
    log = serial.read_bytes().splitlines()
    # Ignore command echoes. An installer step must write a marker on its own line.
    return {line.strip() for line in log if line.strip().startswith(b"CB_")}


def boot(work, iso, timeout):
    if not iso.is_file():
        raise ValueError("expected a regular Ubuntu Desktop ISO file")
    run("xorriso", "-osirrox", "on", "-indev", iso,
        "-extract", "/casper/vmlinuz", work / "kernel",
        "-extract", "/casper/initrd", work / "initrd",
        "-extract", "/casper/install-sources.yaml", work / "sources")
    sources = yaml.safe_load((work / "sources").read_text())
    if not any(item["id"] == "ubuntu-desktop-minimal" for item in sources["sources"]):
        raise ValueError("ISO has no ubuntu-desktop-minimal source")
    run("qemu-img", "create", "-f", "qcow2", "target.qcow2", "40G", cwd=work)
    kvm = os.access("/dev/kvm", os.R_OK | os.W_OK)
    accel = "kvm" if kvm else "tcg,thread=multi"
    print(f"Booting isolated guest ({accel}). Timeout {timeout}s.", flush=True)
    command = [
        "qemu-system-x86_64", "-accel", accel, "-cpu", "host" if kvm else "max",
        "-smp", "4", "-m", "4096", "-nic", "none", "-display", "none", "-monitor", "none",
        "-serial", "file:serial.log", "-no-reboot",
        "-sandbox", "on,obsolete=deny,elevateprivileges=deny,spawn=deny,resourcecontrol=deny",
        "-drive", "file=target.qcow2,if=virtio,format=qcow2",
        "-drive", "file=" + str(iso).replace(",", ",,") + ",format=raw,media=cdrom,readonly=on",
        "-drive", "file=seed.iso,format=raw,media=cdrom,readonly=on",
        "-kernel", "kernel", "-initrd", "initrd",
        "-append", "autoinstall ds=nocloud console=tty0 console=ttyS0,115200n8 ---",
    ]
    deadline = time.monotonic() + timeout
    timed_out = False
    with subprocess.Popen(command, cwd=work) as guest:
        try:
            while guest.poll() is None:
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    timed_out = True
                    break
                try:
                    guest.wait(timeout=min(60, remaining))
                except subprocess.TimeoutExpired:
                    allocated = (work / "target.qcow2").stat().st_blocks // 2048
                    early = b"CB_INSTALLER_ACCEPTED" in milestones(work)
                    elapsed = round(time.monotonic() + timeout - deadline)
                    print(f"{elapsed}s, early command={early}, disk allocated={allocated} MiB",
                          flush=True)
        finally:
            if guest.poll() is None:
                guest.terminate()
                try:
                    guest.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    guest.kill()
                    guest.wait()
    markers = milestones(work)
    early = b"CB_INSTALLER_ACCEPTED" in markers
    late = b"CB_TARGET_VERIFIED" in markers
    failed = b"CB_INSTALL_FAILED" in markers
    print(f"Early command={early}, target identity and hostname={late}, error command={failed}")
    if guest.returncode or timed_out or failed or not (early and late):
        raise SystemExit("VM timed out" if timed_out else "Installer checks incomplete or failed")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--schema", default="builtin://ubuntu-autoinstall")
    group = parser.add_mutually_exclusive_group(required=True)
    group.add_argument("--prepare-only", action="store_true")
    group.add_argument("--iso", type=Path)
    parser.add_argument("--timeout", type=int, default=3600)
    args = parser.parse_args()
    os.umask(0o077)
    with tempfile.TemporaryDirectory(prefix="configx-vm-") as temp:
        work = Path(temp)
        prepare(work, Path("configx").resolve(), args.schema)
        print("Generated NoCloud seed and verified wrapper", flush=True)
        if args.iso:
            boot(work, args.iso.resolve(), args.timeout)


if __name__ == "__main__":
    main()
