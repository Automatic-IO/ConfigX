package config

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func ubuntuEditor(t *testing.T, data object) *editor {
	t.Helper()
	root := editorRoot(t, UbuntuSource)
	if err := addUbuntuFields(root); err != nil {
		t.Fatal(err)
	}
	opts := Options{}
	if err := opts.envelope.configure(UbuntuSource, root.schema); err != nil {
		t.Fatal(err)
	}
	return newEditor(root, data, opts)
}

func TestGuidedNetplan(t *testing.T) {
	m := ubuntuEditor(t, object{"version": 1, "user-data": object{"hostname": "demo"}})
	openRow(t, m, "network")
	press(m, "esc")
	if _, ok := m.data["network"]; ok {
		t.Fatal("opening network wrote defaults")
	}
	openRow(t, m, "network")
	openRow(t, m, "renderer")
	press(m, "NetworkManager", "enter")
	openRow(t, m, "ethernets")
	press(m, "a", "enp1s0", "enter")
	openRow(t, m, "dhcp4")
	press(m, "down", "enter")
	openRow(t, m, "addresses")
	press(m, "a", "192.0.2.10/24", "enter", "esc")
	openRow(t, m, "routes")
	press(m, "a")
	openRow(t, m, "via")
	press(m, "192.0.2.1", "enter", "esc", "esc")
	openRow(t, m, "nameservers")
	openRow(t, m, "addresses")
	press(m, "a", "192.0.2.53", "enter", "esc", "esc", "esc", "esc")
	openRow(t, m, "wifis")
	press(m, "a", "wlp2s0", "enter")
	openRow(t, m, "dhcp4")
	press(m, "enter")
	openRow(t, m, "access-points")
	press(m, "a", "Test.SSID", "enter")
	openRow(t, m, "password")
	press(m, "synthetic-only")
	if strings.Contains(m.View(), "synthetic-only") {
		t.Fatal("password visible during input")
	}
	press(m, "enter", "r")
	if len(m.problems()) != 0 {
		t.Fatal(m.problems())
	}
	if strings.Contains(m.View()+strings.Join(m.previewLines(), "")+strings.Join(m.diff(), ""), "synthetic-only") {
		t.Fatal("password exposed")
	}
	b, err := m.opts.envelope.serialize(m.data, false)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decode("generated", b)
	if err != nil {
		t.Fatal(err)
	}
	want := object{"version": 2, "renderer": "NetworkManager", "ethernets": object{"enp1s0": object{"dhcp4": false, "addresses": []any{"192.0.2.10/24"}, "routes": []any{object{"to": "default", "via": "192.0.2.1"}}, "nameservers": object{"addresses": []any{"192.0.2.53"}}}}, "wifis": object{"wlp2s0": object{"dhcp4": true, "access-points": object{"Test.SSID": object{"password": "synthetic-only"}}}}}
	if !reflect.DeepEqual(got["network"], want) {
		t.Fatal("unexpected guided output", string(b))
	}
}

func TestReadinessParity(t *testing.T) {
	for _, bad := range []string{
		"storage: {layout: {name: direct}, config: []}",
		"storage: {layout: {name: direct, sizing-policy: scaled}}",
		"storage: {config: [{id: disk0}]}",
		"network: {version: 2, ethernets: {eth0: {addresses: [bad]}}}",
		"network: {network: {version: 2, ethernets: {eth0: {nameservers: {addresses: [bad]}}}}}",
		"network: {version: 2, wifis: {wlan0: {dhcp4: true}}}",
		"network: {version: 2, ethernets: {eth0: {routes: [{to: default, via: invalid}]}}}",
		"network: {version: 2, ethernets: {eth0: {routes: [{to: bogus, via: 192.0.2.1}]}}}",
	} {
		body := "version: 1\nuser-data: {hostname: demo}\n" + bad + "\n"
		data, err := decode("input", []byte(body))
		if err != nil {
			t.Fatal(err)
		}
		m := ubuntuEditor(t, data)
		list := m.problems()
		if len(list) == 0 {
			t.Fatal("no issue", bad)
		}
		press(m, "f5", "enter")
		if m.current() == nil || m.current().key() != list[0].path[len(list[0].path)-1] {
			t.Fatal("F5 missed", bad, m.message)
		}
		for _, src := range []string{UbuntuSource, CloudSource} {
			seed := body
			if src == CloudSource {
				seed = "#cloud-config\nautoinstall:\n  " + strings.ReplaceAll(body, "\n", "\n  ")
			}
			path := fixture(t, seed)
			if err := Validate(src, path); err != nil {
				t.Fatal("raw schema changed", err)
			}
			ready := ValidateFile(src, path, true)
			if ready == nil || !strings.Contains(ready.Error(), list[0].String()) {
				t.Fatal(bad, ready)
			}
			out := fixture(t, "unchanged")
			err := Generate(src, Options{Batch: true, Input: path, Output: out})
			if err == nil || err.Error() != ready.Error() {
				t.Fatal("batch mismatch", bad, err, ready)
			}
			if b, _ := os.ReadFile(out); string(b) != "unchanged" {
				t.Fatal("overwritten")
			}
		}
	}
}

func TestWrappedNetplanAndInstallationReview(t *testing.T) {
	data := object{
		"version": 1, "identity": object{"hostname": "demo", "username": "demo", "password": "$6$salt$protected"},
		"network":  object{"network": object{"version": 2, "ethernets": object{"enp1s0.5": object{"mtu": 1400}}}},
		"storage":  object{"layout": object{"name": "lvm", "match": object{"serial": "example-serial"}, "password": "protected-passphrase"}},
		"ssh":      object{"install-server": true, "allow-pw": false, "authorized-keys": []any{"ssh-ed25519 protected-key"}},
		"shutdown": "poweroff", "source": object{"id": "ubuntu-desktop-minimal"}}
	m := ubuntuEditor(t, data)
	openRow(t, m, "network")
	openRow(t, m, "network")
	openRow(t, m, "ethernets")
	openRow(t, m, "enp1s0.5")
	openRow(t, m, "dhcp4")
	press(m, "enter", "r")
	n, _ := netplan(m.data)
	dev := n["ethernets"].(object)["enp1s0.5"].(object)
	if dev["mtu"] != 1400 || dev["dhcp4"] != true || len(m.data["network"].(object)) != 1 {
		t.Fatal("lost nested settings")
	}
	review := strings.Join(m.reviewRows(), "\n")
	for _, want := range []string{"Match by serial example-serial", "passphrase configured", "DHCP", "Server enabled", "passwords disabled", "ubuntu-desktop-minimal", "Power off", "demo"} {
		if !strings.Contains(review, want) {
			t.Fatal("missing", want)
		}
	}
	if strings.Contains(review, "protected") {
		t.Fatal("private fields visible in installation review")
	}
}
