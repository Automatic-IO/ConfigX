package config

import (
	"strings"
	"testing"
)

func TestRevealOnlyActiveString(t *testing.T) {
	const saved = "$6$salt$synthetic-saved"
	const draft = "$6$salt$synthetic-draft"
	id := object{"hostname": "demo", "username": "demo", "password": saved}
	m := ubuntuEditor(t, object{"version": 1, "identity": id})
	openRow(t, m, "identity")
	openRow(t, m, "password")
	hidden := func() {
		t.Helper()
		text := m.View() + strings.Join(m.previewLines(), "") + strings.Join(m.diff(), "") + strings.Join(m.reviewRows(), "")
		if strings.Contains(text, "synthetic-") {
			t.Fatal("secret visible outside reveal")
		}
	}
	hidden()
	press(m, "f4")
	if !strings.Contains(m.View(), saved) || m.box.Value() != "" {
		t.Fatal("saved value was not revealed read-only")
	}
	first := concealMsg(m.revealID)
	press(m, "f4")
	hidden()
	press(m, draft, "f4")
	m.Update(first)
	if !strings.Contains(m.View(), draft) || strings.Contains(m.View(), saved) {
		t.Fatal("wrong value revealed or stale timeout")
	}
	m.Update(concealMsg(m.revealID))
	hidden()
	press(m, "f4", "f2")
	hidden()
	press(m, "f2")
	hidden()
	press(m, "f4", "esc")
	if m.mode != input || m.box.Value() != draft {
		t.Fatal("hiding lost the draft")
	}
	press(m, "esc", "r")
	hidden()
	if m.data["identity"].(object)["password"] != saved {
		t.Fatal("revealing changed saved data")
	}
}

func TestStorageFieldPrivacy(t *testing.T) {
	data := object{"storage": object{
		"layout": object{"name": "lvm", "password": "secret-pass", "match": object{"model": "sample-model", "vendor": "sample-vendor", "serial": "sample-serial", "path": "/dev/vdb", "secret-key": "secret-extra"}},
		"config": []any{object{"type": "disk", "serial": "manual-serial", "path": "/dev/vdc", "key": "secret-key"}},
	}}
	m := storageEditor(t, data)
	for _, view := range []string{strings.Join(m.previewLines(), "\n"), strings.Join(m.diff(), "\n")} {
		for _, want := range []string{"lvm", "sample-model", "sample-vendor", "sample-serial", "manual-serial", "/dev/vdb", "/dev/vdc"} {
			if !strings.Contains(view, want) {
				t.Fatalf("missing %s", want)
			}
		}
		if strings.Contains(view, "secret-") {
			t.Fatal("private storage extensions or password exposed")
		}
	}
	selectRow(t, m, "layout")
	press(m, "e", "f4")
	if m.reveal || strings.Contains(m.View(), "secret-") {
		t.Fatal("raw object revealed")
	}
	press(m, "esc", "enter")
	openRow(t, m, "match")
	for _, key := range []string{"model", "vendor", "serial", "path"} {
		openRow(t, m, key)
		if m.hideInput(m.pending) || m.box.Value() == "" {
			t.Fatal("expected editable field", key)
		}
		press(m, "esc")
	}
}

func TestSchemaSensitivityWins(t *testing.T) {
	root := editorRoot(t, fixture(t, `{"type":"object","properties":{"pin":{"type":"string","writeOnly":true},"code":{"type":"string","x-sensitive":true}}}`))
	m := newEditor(root, object{"pin": "protected", "code": "protected"}, Options{})
	m.visible = []string{"pin", "code"}
	for _, key := range m.visible {
		openRow(t, m, key)
		if !m.hideInput(m.pending) || strings.Contains(m.View(), "protected") {
			t.Fatal("visibility overrode sensitivity")
		}
		press(m, "f4")
		if !strings.Contains(m.View(), "protected") {
			t.Fatal("missing explicit reveal")
		}
		press(m, "f4", "esc")
	}
}

func TestInstallerSettingsVisibility(t *testing.T) {
	m := ubuntuEditor(t, object{
		"storage": object{
			"layout": object{"name": "lvm", "sizing-policy": "all", "ptable": "gpt", "match": []any{object{"ssd": true, "size": "largest"}}, "reset-partition": "6G", "recovery-key": object{"live-location": "private-location"}},
			"config": []any{object{"type": "raid", "devices": []any{"disk-member"}, "raidlevel": 5, "size": "42G", "key": "private-key", "options": "private-option", "extra_options": []any{"private-extra"}}, object{"type": "partition", "size": 12345}},
			"swap":   object{"size": 98765}, "grub": object{"install_devices": []any{"/dev/vda"}},
		},
		"network":    object{"network": object{"version": 2, "renderer": "networkd", "wifis": object{"private-device": object{"access-points": object{"private-ssid": object{"password": "private-wifi"}}}}}},
		"ubuntu-pro": object{"token": "private-token"}, "proxy": "private-proxy", "late-commands": []any{"private-script"},
	})
	for _, view := range []string{strings.Join(m.previewLines(), "\n"), strings.Join(m.diff(), "\n")} {
		for _, want := range []string{"gpt", "largest", "6G", "disk-member", "42G", "12345", "98765", "/dev/vda", "networkd", "raidlevel", "sizing-policy", "ssd"} {
			if !strings.Contains(view, want) {
				t.Errorf("missing %s", want)
			}
		}
		if strings.Contains(view, "private-") {
			t.Fatal("private data exposed")
		}
	}
	openRow(t, m, "storage")
	openRow(t, m, "layout")
	selectRow(t, m, "reset-partition")
	if m.status(m.current(), m.values) != "6G" {
		t.Fatal("mixed-type size hidden")
	}
}

// A new storage field must be classified explicitly. The editor keeps
// unclassified fields private until the profile has been reviewed.
func TestStorageScalarVisibilityPolicy(t *testing.T) {
	m := storageEditor(t, object{})
	private := map[string]bool{
		"storage.layout.password":                     true,
		"storage.layout.recovery-key.live-location":   true,
		"storage.layout.recovery-key.backup-location": true,
		"storage.config[].key":                        true,
		"storage.config[].keyfile":                    true,
		"storage.config[].spec":                       true,
		"storage.config[].options":                    true,
		"storage.config[].extra_options[]":            true,
		"storage.config[].tcp_addr":                   true,
		"storage.config[].tcp_port":                   true,
	}
	seen := map[string]bool{}
	var visit func(*field)
	visit = func(f *field) {
		if !f.complex() {
			seen[f.path] = true
			if m.visibleField(f) == private[f.path] {
				t.Errorf("review visibility for %s (%s)", f.path, f.typ)
			}
		}
		for _, sub := range f.children {
			visit(sub)
		}
		for _, sub := range f.branches {
			visit(sub)
		}
		if f.item != nil {
			visit(f.item)
		}
	}
	visit(m.section)
	for _, path := range m.visible {
		if strings.HasPrefix(path, "storage.") && !seen[path] {
			t.Errorf("unknown visibility rule %s", path)
		}
	}
	for path := range private {
		if !seen[path] {
			t.Errorf("unknown private field %s", path)
		}
	}
}
