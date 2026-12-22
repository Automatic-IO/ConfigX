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
	press(m, "private-serial", "enter", "esc")
	openRow(t, m, "sizing-policy")
	press(m, "all", "enter")
	openRow(t, m, "password")
	press(m, "private-passphrase")
	if strings.Contains(m.View(), "private-passphrase") {
		t.Fatal("visible passphrase")
	}
	press(m, "enter", "r")
	want := object{"layout": object{"name": "lvm", "match": object{"serial": "private-serial"}, "sizing-policy": "all", "password": "private-passphrase"}}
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
	original := object{"layout": object{"name": "direct", "match": []any{object{"serial": "private-serial"}}}, "extension": true}
	m := storageEditor(t, object{"storage": original})
	openRow(t, m, "layout")
	openRow(t, m, "match")
	if m.section.key() != "layout" || !strings.Contains(m.message, "Custom format") {
		t.Fatal("would replace existing match list")
	}
	press(m, "esc", "esc", "r")
	if !reflect.DeepEqual(m.data["storage"], original) || strings.Contains(m.View(), "private-") {
		t.Fatal("custom storage changed or leaked")
	}
}
