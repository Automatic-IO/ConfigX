"""Drive the installed-style network editor and optionally compile its output with Netplan."""
import io
import os
from pathlib import Path
import subprocess
import sys
import tempfile

import pexpect
import yaml

cli = str(Path(sys.argv[1] if len(sys.argv) > 1 else "./configx").resolve())
enter, esc = "\r", "\x1b"
secret = "demo-passphrase-only"

with tempfile.TemporaryDirectory() as work:
    path = Path(work, "autoinstall.yaml")
    path.write_text("#cloud-config\nautoinstall:\n  version: 1\n  user-data: {hostname: demo}\n"
                    "  storage: {layout: {name: direct, match: {path: /dev/vda}}}\n"
                    "  shutdown: poweroff\n")
    child = pexpect.spawn(cli, ["edit", "config", str(path)], cwd=work, encoding="utf8",
                          dimensions=(30, 110), timeout=10)
    child.logfile_read = io.StringIO()

    def send(*keys):
        for key in keys:
            child.send(key)
            # Drain intermediate repaints so a full PTY cannot combine
            # consecutive Escape presses into a single terminal sequence.
            if key == esc:
                child.expect(pexpect.TIMEOUT, timeout=0.1)

    if child.expect_exact(["CONFIGX", "\x1b[6n"]) == 1:
        child.send("\x1b]11;rgb:0000/0000/0000\x1b\\\x1b[1;1R")
        child.expect_exact("CONFIGX")
    send("/", "network", enter, enter)
    child.expect_exact("Ethernet")
    send("j", enter, enter, enter, "a", "enp1s0", enter)
    child.expect_exact("IPv4 DHCP")
    send(enter, "\x1b[B", enter, "j", enter, "a", "192.0.2.10/24", enter, esc,
         "j", enter, "a", enter, "192.0.2.1", enter, esc, esc,
         "j", enter, enter, "a", "192.0.2.53", enter, esc, esc, esc, esc)
    send("j", enter, "a", "wlp2s0", enter, enter, "a", "Test.SSID", enter)
    child.expect_exact("Wi-Fi password")
    send(enter, secret, enter, esc, esc, "j", enter, enter, "r")
    child.expect_exact("INSTALLATION REVIEW")
    child.expect_exact("Replace existing file")
    send("s")
    child.expect(pexpect.EOF)
    child.close()
    assert child.exitstatus == 0
    log = child.logfile_read.getvalue()
    assert secret not in log
    review = log.split("INSTALLATION REVIEW")[-1]
    assert "Test.SSID" not in review
    assert "/dev/vda" in review and "Power off" in review
    subnet = yaml.safe_load(path.read_text())["autoinstall"]["network"]
    assert subnet == {
        "version": 2, "renderer": "NetworkManager",
        "ethernets": {"enp1s0": {"dhcp4": False, "addresses": ["192.0.2.10/24"],
                                  "routes": [{"to": "default", "via": "192.0.2.1"}],
                                  "nameservers": {"addresses": ["192.0.2.53"]}}},
        "wifis": {"wlp2s0": {"dhcp4": True, "access-points": {"Test.SSID": {"password": secret}}}},
    }
    assert path.stat().st_mode & 0o777 == 0o600
    subprocess.run([cli, "validate", "config", "--ready", str(path)], check=True)
    print("Ethernet, Wi-Fi, secret masking, installation review and save passed")
    # Call only the generator. The netplan CLI also requests a host udev reload.
    generator = Path("/usr/lib/systemd/system-generators/netplan")
    configure = Path("/usr/libexec/netplan/configure")
    if generator.is_file() and configure.is_file():
        netdir = Path(work, "etc/netplan")
        netdir.mkdir(parents=True)
        config = netdir / "50-test.yaml"
        config.write_text(yaml.safe_dump({"network": subnet}))
        os.chmod(config, 0o600)
        dirs = [Path(work, "run/systemd", name) for name in
                ("generator", "generator.early", "generator.late")]
        for d in dirs:
            d.mkdir(parents=True)
        subprocess.run([generator, "--root-dir", work, *dirs], check=True, cwd=work)
        subprocess.run([configure, "--root-dir", work], check=True, cwd=work)
        assert len(list(Path(work, "run/NetworkManager/system-connections").glob("*.nmconnection"))) == 2
        print("Netplan generated two NetworkManager profiles in the temporary root")
