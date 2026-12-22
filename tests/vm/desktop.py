"""Generate and exercise a disposable Ubuntu Desktop Autoinstall seed."""
import argparse
import json
import os
from pathlib import Path
import secrets
import subprocess
import tempfile
import time

import yaml
import pexpect


def run(*args, **kwargs):
    return subprocess.run(args, check=True, **kwargs)


def prepare(work, cli, schema, source):
    password = secrets.token_hex(24)
    values = yaml.safe_load(Path(__file__).with_suffix(".yaml").read_text())
    values["source"]["id"] = source
    values["late-commands"].append("curtin in-target -- systemctl enable serial-getty@ttyS0.service")
    # Verify a real, authenticated shell independently of PS1 and terminal colours.
    values["late-commands"].append("""cat > /target/etc/profile.d/configx-test.sh <<'EOF'
if [ "$(id -un)" = cbdemo ] && [ "$(tty)" = /dev/ttyS0 ]; then
    echo CB_AUTHENTICATED
    if cloud-init status --wait; then
        echo CB_CLOUD_COMPLETE
    else
        echo CB_CLOUD_FAILED
    fi
fi
EOF""")
    (work / "values").write_text(yaml.safe_dump(values))
    password_hash = work / "hash"
    with password_hash.open("xb") as out:
        run("openssl", "passwd", "-6", "-stdin", input=password.encode() + b"\n",
            stdout=out)
    config = work / "autoinstall.yaml"
    run(cli, "create", "config", "--schema", schema, "--non-interactive",
        "--from", work / "values",
        "--set", "identity.hostname=cb-guest", "--set", "identity.username=cbdemo",
        "--secret-file", f"identity.password={password_hash}", "--output", config)
    run(cli, "validate", "config", "--ready", "--schema", schema, config)
    user_data = work / "user-data"
    run(cli, "create", "config", "--schema", schema, "--from", config, "--non-interactive",
        "--format", "cloud-config", "--output", user_data)
    run(cli, "validate", "config", "--ready", "--schema", schema, user_data)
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
    return password


def milestones(work):
    serial = work / "serial.log"
    if not serial.exists():
        return set()
    log = serial.read_bytes().splitlines()
    # Ignore command echoes. An installer step must write a marker on its own line.
    return {line.strip() for line in log if line.strip().startswith(b"CB_")}


def boot(work, iso, timeout, source, password):
    if not iso.is_file():
        raise ValueError("expected a regular Ubuntu Desktop ISO file")
    run("xorriso", "-osirrox", "on", "-indev", iso,
        "-extract", "/casper/vmlinuz", work / "kernel",
        "-extract", "/casper/initrd", work / "initrd",
        "-extract", "/casper/install-sources.yaml", work / "sources")
    sources = yaml.safe_load((work / "sources").read_text())
    catalog = sources if isinstance(sources, list) else sources["sources"]
    if not any(item["id"] == source for item in catalog):
        raise ValueError("ISO lacks selected source")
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

    # First boot with neither installer nor seed media attached.
    first = command[:command.index("-drive") + 2]
    first[first.index("file:serial.log")] = "stdio"
    print("Checking installed system login and cloud-init", flush=True)
    child = pexpect.spawn(first[0], first[1:], cwd=str(work), encoding="utf-8",
                          codec_errors="replace", timeout=min(timeout, 240), echo=False)
    try:
        child.expect("cb-guest login:")
        child.sendline("cbdemo")
        child.expect("Password:")
        child.sendline(password)
        child.expect_exact("CB_AUTHENTICATED")
        print("Authenticated serial login passed", flush=True)
        if child.expect_exact(["CB_CLOUD_COMPLETE", "CB_CLOUD_FAILED"]):
            raise SystemExit("cloud-init reported an error after login")
        print("Installed login and cloud-init passed")
    except (pexpect.TIMEOUT, pexpect.EOF):
        raise SystemExit("Installed login or cloud-init check failed") from None
    finally:
        child.close(force=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--schema", default="builtin://ubuntu-autoinstall")
    parser.add_argument("--source", help="Source ID (defaults to the ISO default)")
    group = parser.add_mutually_exclusive_group(required=True)
    group.add_argument("--prepare-only", action="store_true")
    group.add_argument("--iso", type=Path)
    parser.add_argument("--timeout", type=int, default=3600)
    args = parser.parse_args()
    os.umask(0o077)
    with tempfile.TemporaryDirectory(prefix="configx-vm-") as temp:
        work = Path(temp)
        cli = Path("configx").resolve()
        if args.iso:
            media = json.loads(subprocess.check_output([cli, "inspect", "iso", "--json", args.iso]))
            if not args.source:
                args.source = next(item["ID"] for item in media["Sources"] if item["Default"])
        password = prepare(work, cli, args.schema, args.source or "ubuntu-desktop-minimal")
        print("Generated NoCloud seed and verified wrapper", flush=True)
        if args.iso:
            boot(work, args.iso.resolve(), args.timeout, args.source, password)


if __name__ == "__main__":
    main()
