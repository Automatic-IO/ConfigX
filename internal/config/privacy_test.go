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
