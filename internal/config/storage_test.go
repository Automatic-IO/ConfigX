package config

import (
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func storageEditor(t *testing.T, data object) *editor {
	t.Helper()
	data["version"] = 1
	data["user-data"] = object{"hostname": "demo"}
	m := ubuntuEditor(t, data)
	openRow(t, m, "storage")
	return m
}

func TestStorageGuided(t *testing.T) {
	m := storageEditor(t, object{})
	for _, w := range []int{50, 80, 100, 150} {
		m.width = w
		v := ansi.Strip(m.View())
		if !strings.Contains(v, "Guided layout") || !strings.Contains(v, "Manual actions") || !strings.Contains(v, "erase") {
			t.Fatal(v)
		}
	}
	openRow(t, m, "layout")
	openRow(t, m, "name")
	press(m, "esc", "esc", "esc")
	if _, ok := m.data["storage"]; ok {
		t.Fatal("browsing wrote storage")
	}
	openRow(t, m, "storage")
	openRow(t, m, "layout")
	openRow(t, m, "name")
	press(m, "lvm", "enter")
	openRow(t, m, "match")
	openRow(t, m, "serial")
	press(m, "TEST-SERIAL", "enter", "esc")
	openRow(t, m, "sizing-policy")
	press(m, "all", "enter")
	openRow(t, m, "password")
	press(m, "private-passphrase")
	if strings.Contains(m.View(), "private-passphrase") {
		t.Fatal("visible passphrase")
	}
	press(m, "enter", "r")
	want := object{"layout": object{"name": "lvm", "match": object{"serial": "TEST-SERIAL"}, "sizing-policy": "all", "password": "private-passphrase"}}
	if !reflect.DeepEqual(m.data["storage"], want) || len(m.problems()) != 0 {
		t.Fatal("guided layout failed", m.problems())
	}
	if strings.Contains(m.View()+strings.Join(m.previewLines(), ""), "private-") {
		t.Fatal("storage secret exposed")
	}
	press(m, "esc")
	openRow(t, m, "storage")
	openRow(t, m, "layout")
	openRow(t, m, "name")
	press(m, "direct", "enter")
	if len(m.problems()) != 2 {
		t.Fatal("incompatible settings should be flagged")
	}
	press(m, "u")
	if !reflect.DeepEqual(m.data["storage"], want) {
		t.Fatal("lost original layout")
	}
}

func TestStorageManual(t *testing.T) {
	m := storageEditor(t, object{})
	openRow(t, m, "config")
	press(m, "a")
	openRow(t, m, "id")
	press(m, "disk0", "enter")
	if len(m.problems()) != 1 {
		t.Fatal("missing action type")
	}
	openRow(t, m, "type")
	press(m, "disk", "enter", "esc", "esc")
	if len(m.problems()) != 0 {
		t.Fatal(m.problems())
	}
	openRow(t, m, "layout")
	openRow(t, m, "name")
	press(m, "direct", "enter", "r", "s")
	if m.saved || len(m.problems()) != 1 {
		t.Fatal("mixed layout and manual actions")
	}
}

func TestStorageCustomMatch(t *testing.T) {
	original := object{"layout": object{"name": "direct", "match": []any{object{"serial": "TEST-SERIAL"}}}, "extension": true}
	m := storageEditor(t, object{"storage": original})
	openRow(t, m, "layout")
	openRow(t, m, "match")
	if m.section.key() != "match" || m.section.typ != "array" || len(m.rows) != 1 {
		t.Fatal("missing ordered match editor")
	}
	press(m, "enter")
	openRow(t, m, "serial")
	if m.box.Value() != "TEST-SERIAL" {
		t.Fatal("missing selector")
	}
	press(m, "esc", "esc", "esc")
	press(m, "esc", "esc", "r")
	if !reflect.DeepEqual(m.data["storage"], original) || strings.Contains(m.View(), "private-") {
		t.Fatal("custom storage changed or leaked")
	}
}

func TestStoragePathVisibility(t *testing.T) {
	const device = "/dev/nvme1n1"
	m := storageEditor(t, object{"storage": object{"layout": object{
		"name": "lvm", "password": "private-pass", "match": object{"path": device, "serial": "TEST-SERIAL"},
	}}})
	openRow(t, m, "layout")
	openRow(t, m, "match")
	selectRow(t, m, "path")
	if !strings.Contains(m.View(), device) {
		t.Fatal("missing device in target list")
	}
	press(m, "enter")
	if m.hideInput(m.pending) || m.box.Value() != device || strings.Contains(m.View(), "path · hidden") {
		t.Fatal("device path hidden or not loaded")
	}
	m.box.SetValue("/dev/vdb")
	if !strings.Contains(ansi.Strip(m.View()), "/dev/vdb") {
		t.Fatal("input masked")
	}
	press(m, "enter", "r")
	if !strings.Contains(strings.Join(m.summary(), "\n"), "/dev/vdb") {
		t.Fatal("changed path missing from review")
	}
	if strings.Contains(m.View()+strings.Join(m.previewLines(), "")+strings.Join(m.diff(), ""), "private-") {
		t.Fatal("private storage data exposed")
	}
	press(m, "esc")
	openRow(t, m, "storage")
	openRow(t, m, "layout")
	openRow(t, m, "match")
	openRow(t, m, "serial")
	if m.hideInput(m.pending) || m.box.Value() != "TEST-SERIAL" {
		t.Fatal("serial hidden")
	}
	press(m, "esc", "esc")
	openRow(t, m, "password")
	if !m.hideInput(m.pending) || m.box.Value() != "" {
		t.Fatal("password exposed")
	}
}

func TestManualStoragePathVisible(t *testing.T) {
	m := storageEditor(t, object{"storage": object{"config": []any{object{"type": "mount", "id": "home", "path": "/home"}}}})
	openRow(t, m, "config")
	press(m, "enter")
	openRow(t, m, "path")
	if m.hideInput(m.pending) || m.box.Value() != "/home" {
		t.Fatal("manual mount path hidden")
	}
}
