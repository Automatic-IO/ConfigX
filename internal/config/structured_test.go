package config

import (
	"os"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func press(m *editor, keys ...string) {
	for _, key := range keys {
		keypress(m, key)
	}
}

func selectRow(t *testing.T, m *editor, key string) {
	t.Helper()
	if m.mode != browse {
		t.Fatalf("expected browser before %q, got mode %d (%s)", key, m.mode, m.message)
	}
	press(m, "home")
	for range m.rows {
		if m.current().key() == key {
			return
		}
		press(m, "down")
	}
	t.Fatalf("cannot find %s in %s", key, m.section.path)
}

func openRow(t *testing.T, m *editor, key string) {
	t.Helper()
	selectRow(t, m, key)
	press(m, "enter")
}

func TestStructuredEdits(t *testing.T) {
	root := editorRoot(t, fixture(t, `{
 "type":"object","properties":{
 "services":{"type":"array","items":{"type":"object","properties":{
 "name":{"type":"string"},"credential":{"type":"string","x-sensitive":true}
 },"required":["name","credential"]}},
 "label":{"type":["string","null"]},
 "features":{"type":"array","items":{"type":"string","enum":["alpha","beta","gamma"]}},
 "options":{"type":"object","additionalProperties":{"type":"integer"}}
 }}`))
	m := newEditor(root, object{}, Options{})
	m.Update(tea.WindowSizeMsg{Width: 132, Height: 26})
	openRow(t, m, "services")
	press(m, "a")
	openRow(t, m, "name")
	press(m, "api", "enter")
	if !strings.Contains(m.View(), "name: api") {
		t.Fatalf("missing live service preview\n%s", m.View())
	}
	openRow(t, m, "credential")
	press(m, "private-value")
	if strings.Contains(m.View(), "private-value") {
		t.Fatal("secret leaked while editing")
	}
	press(m, "enter", "esc", "c")
	if m.cursor != 1 {
		t.Fatal("duplicate did not get focus")
	}
	press(m, "enter")
	openRow(t, m, "name")
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	press(m, "worker", "enter", "esc", "K")
	want := []any{object{"name": "worker", "credential": "private-value"}, object{"name": "api", "credential": "private-value"}}
	if !reflect.DeepEqual(m.data["services"], want) {
		t.Fatal("nested duplicate mutated original or failed to reorder")
	}
	press(m, "d", "u")
	if !reflect.DeepEqual(m.data["services"], want) {
		t.Fatal("undo")
	}
	press(m, "U")
	if !reflect.DeepEqual(m.data["services"], want[1:]) {
		t.Fatal("redo")
	}
	press(m, "esc")
	selectRow(t, m, "label")
	press(m, "n")
	if value, ok := m.data["label"]; !ok || value != nil {
		t.Fatal("expected explicit null")
	}
	press(m, "up", "d")
	if _, ok := m.data["label"]; ok {
		t.Fatal("expected unset")
	}
	openRow(t, m, "features")
	press(m, "a", "gam", "enter", "a", "enter", "esc")
	if !reflect.DeepEqual(m.data["features"], []any{"gamma", "alpha"}) {
		t.Fatal("enum filtering")
	}
	openRow(t, m, "options")
	press(m, "a", "workers", "enter", "8", "enter", "esc")
	if !reflect.DeepEqual(m.data["options"], object{"workers": int64(8)}) {
		t.Fatal("dynamic property")
	}
	for _, keys := range [][]string{{}, {"tab", "down", "esc"}, {"f2"}, {"end"}, {"esc", "r"}} {
		press(m, keys...)
		if strings.Contains(m.View(), "private-value") {
			t.Fatal("secret leaked in preview or review")
		}
	}
	press(m, "s")
	if !m.saved {
		t.Fatal(m.message)
	}
}

func TestConditionalComposition(t *testing.T) {
	root := editorRoot(t, fixture(t, `{
 "type":"object",
 "allOf":[{"properties":{"port":{"type":"integer","minimum":1}}},{"properties":{"tls":{"type":"boolean"}}}],
 "if":{"required":["tls"],"properties":{"tls":{"const":true}}},
 "then":{"properties":{"cert":{"type":"string"}},"required":["cert"]},
 "else":{"properties":{"note":{"type":"string"}}}
 }`))
	m := newEditor(root, object{}, Options{})
	selectRow(t, m, "note")
	openRow(t, m, "port")
	press(m, "0", "enter")
	if m.mode != input {
		t.Fatal("invalid allOf value accepted")
	}
	press(m, "esc")
	openRow(t, m, "tls")
	press(m, "enter", "f5")
	if !strings.Contains(m.message, "cert") {
		t.Fatalf("missing validation error: %s", m.message)
	}
	press(m, "enter")
	if m.current().key() != "cert" {
		t.Fatal("validation jump missed conditional property")
	}
	press(m, "enter")
	press(m, "tls.pem", "enter", "r", "s")
	if !m.saved {
		t.Fatal(m.message)
	}
}

func TestUbuntuStructured(t *testing.T) {
	path := os.Getenv("AUTOINSTALL_SCHEMA")
	if path == "" {
		t.Skip("set AUTOINSTALL_SCHEMA to test Ubuntu structured editors")
	}
	root := editorRoot(t, path)
	m := newEditor(root, object{"version": 1, "identity": object{"hostname": "demo", "username": "demo", "password": "$6$salt$protected"}}, Options{})
	openRow(t, m, "identity")
	openRow(t, m, "groups")
	press(m, "enter", "a", "sudo", "enter", "a", "adm", "enter", "K", "esc")
	if !reflect.DeepEqual(m.data["identity"].(object)["groups"], []any{"adm", "sudo"}) {
		t.Fatal("group list")
	}
	openRow(t, m, "groups")
	press(m, "down", "enter")
	openRow(t, m, "append")
	press(m, "a", "docker", "enter", "esc")
	openRow(t, m, "override")
	press(m, "a", "wheel", "enter", "esc", "esc", "esc")
	if !reflect.DeepEqual(m.data["identity"].(object)["groups"], object{"append": []any{"docker"}, "override": []any{"wheel"}}) {
		t.Fatal("group branch")
	}
	openRow(t, m, "apt")
	openRow(t, m, "mirror-selection")
	openRow(t, m, "primary")
	press(m, "a", "enter", "a", "down", "enter")
	openRow(t, m, "uri")
	press(m, "https://mirror.example.org", "enter", "esc", "esc", "esc", "esc")
	primary := m.data["apt"].(object)["mirror-selection"].(object)["primary"]
	if !reflect.DeepEqual(primary, []any{"country-mirror", object{"uri": "https://mirror.example.org"}}) {
		t.Fatal("anyOf item selection")
	}
	openRow(t, m, "early-commands")
	press(m, "a", "down", "enter", "a", "echo", "enter", "a", "ok", "enter", "esc", "esc")
	if !reflect.DeepEqual(m.data["early-commands"], []any{[]any{"echo", "ok"}}) {
		t.Fatal("nested union array")
	}
	openRow(t, m, "snaps")
	press(m, "a")
	openRow(t, m, "name")
	press(m, "lxd", "enter", "esc", "esc")
	openRow(t, m, "network")
	press(m, "enter")
	openRow(t, m, "version")
	press(m, "2", "enter", "esc")
	openRow(t, m, "storage")
	press(m, "a", "layout", "enter", "object", "enter", "a", "name", "enter", "enter", "direct", "enter", "esc", "esc")
	if !reflect.DeepEqual(m.data["storage"], object{"layout": object{"name": "direct"}}) {
		t.Fatal("untyped mapping")
	}
	press(m, "f2")
	view := ansi.Strip(m.View())
	if strings.Contains(view, "protected") || strings.Contains(view, "direct") || strings.Contains(view, "echo") || !strings.Contains(view, "docker") {
		t.Fatalf("preview redaction or groups failed")
	}
	press(m, "esc", "r", "s")
	if !m.saved {
		t.Fatal(m.message)
	}
}

func TestLoadedBranchSwitch(t *testing.T) {
	root := editorRoot(t, fixture(t, `{"type":"object","properties":{
 "kernel":{"type":"object","properties":{"package":{"type":"string"},"flavor":{"type":"string"}},
 "oneOf":[{"type":"object","required":["package"]},{"type":"object","required":["flavor"]}]}}}`))
	data := object{"kernel": object{"package": "linux-old"}}
	m := newEditor(root, data, Options{})
	press(m, "enter", "down", "enter", "esc")
	if !reflect.DeepEqual(m.data, data) {
		t.Fatal("opening an alternative changed the document")
	}
	press(m, "enter", "down", "enter")
	openRow(t, m, "flavor")
	press(m, "generic", "enter", "esc")
	if !reflect.DeepEqual(m.data["kernel"], object{"flavor": "generic"}) {
		t.Fatalf("stale branch: %v", m.data)
	}
	press(m, "u")
	if !reflect.DeepEqual(m.data, data) {
		t.Fatal("undo failed to restore previous branch")
	}
	press(m, "U", "r", "s")
	if !m.saved {
		t.Fatal(m.message)
	}
}

func TestLargeListEditor(t *testing.T) {
	root := editorRoot(t, fixture(t, `{"type":"object","properties":{"packages":{"type":"array","items":{"type":"string"}}}}`))
	list := make([]any, 10000)
	for i := range list {
		list[i] = "base"
	}
	list[len(list)-1] = "last-item"
	m := newEditor(root, object{"packages": list}, Options{})
	press(m, "enter", "end", "c", "K", "d", "u", "U", "f2", "end")
	if !strings.Contains(m.View(), "last-item") {
		t.Fatal("preview cannot reach last entry")
	}
	press(m, "esc", "esc", "r", "s")
	if !m.saved || !reflect.DeepEqual(m.data["packages"], list) {
		t.Fatal("lost items during editing")
	}
}

func TestTopLevelAlternatives(t *testing.T) {
	root := editorRoot(t, fixture(t, `{"type":"object","oneOf":[
 {"title":"Local","properties":{"path":{"type":"string"}},"required":["path"]},
 {"title":"Remote","properties":{"url":{"type":"string"}},"required":["url"]}]}`))
	m := newEditor(root, object{}, Options{})
	press(m, "rem", "enter", "enter", "https://example.org", "enter", "r", "s")
	if !m.saved || m.data["url"] != "https://example.org" {
		t.Fatal("root selector did not create remote form")
	}
}

func TestRedactedPreview(t *testing.T) {
	root := editorRoot(t, fixture(t, `{"type":"object","properties":{
 "public":{"type":"string"},"metadata":{"type":"object"},
 "items":{"type":"array","items":{"type":"object","properties":{"key":{"type":"string","writeOnly":true}}}},
 "auth":{"oneOf":[{"type":"string","x-sensitive":true},{"type":"boolean"}]}
 }}`))
	doc := object{"public": "visible", "metadata": object{"other": "private-unknown"}, "auth": "private-branch", "items": []any{object{"key": "private-nested"}}}
	m := newEditor(root, doc, Options{})
	for _, w := range []int{32, 68, 95, 96, 118, 160} {
		m.Update(tea.WindowSizeMsg{Width: w, Height: 23})
		for _, key := range []string{"home", "f2", "esc", "r", "esc"} {
			press(m, key)
			view := ansi.Strip(m.View())
			if strings.Contains(view, "private-") {
				t.Fatal("sensitive value displayed")
			}
			if key == "f2" && !strings.Contains(view, "visible") {
				t.Fatal("missing public field")
			}
			for _, line := range strings.Split(view, "\n") {
				if ansi.StringWidth(line) > w {
					t.Fatalf("width %d overflow", w)
				}
			}
		}
	}
	if doc["auth"] != "private-branch" {
		t.Fatal("redaction modified the source data")
	}
}

func TestAnyOfKeepsCompatibleValues(t *testing.T) {
	root := editorRoot(t, fixture(t, `{"type":"object","properties":{
 "options":{"anyOf":[
 {"type":"object","properties":{"label":{"type":"string"}},"required":["label"]},
 {"type":"object","properties":{"port":{"type":"integer"}},"required":["port"]}]}}}`))
	data := object{"options": object{"label": "keep"}}
	m := newEditor(root, data, Options{})
	press(m, "enter", "down", "enter")
	openRow(t, m, "port")
	press(m, "8080", "enter", "r", "s")
	if !m.saved || !reflect.DeepEqual(m.data["options"], object{"label": "keep", "port": int64(8080)}) {
		t.Fatal("compatible fields were lost")
	}
}

func TestHistoryLimitAndNewEdit(t *testing.T) {
	root := editorRoot(t, fixture(t, `{"type":"object","properties":{"enabled":{"type":"boolean"}}}`))
	m := newEditor(root, object{}, Options{})
	for range 64 {
		press(m, " ")
	}
	if len(m.undo) != 50 || m.data["enabled"] != false {
		t.Fatal("history limit or toggle failed")
	}
	press(m, "u", "u", "u")
	if m.data["enabled"] != true {
		t.Fatal("undo failed")
	}
	press(m, "d", "U")
	if _, ok := m.data["enabled"]; ok {
		t.Fatal("redo not cleared on new edit")
	}
}
