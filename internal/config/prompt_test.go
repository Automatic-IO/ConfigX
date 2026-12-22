package config

import (
	"math/rand/v2"
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	js "github.com/santhosh-tekuri/jsonschema/v6"
)

func editorRoot(t *testing.T, path string) *field {
	t.Helper()
	raw, s, err := compile(path)
	if err != nil {
		t.Fatal(err)
	}
	root, err := fields(raw, raw, s, "", true, map[string]*field{}, map[*js.Schema]bool{})
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func keypress(m *editor, key string) {
	k := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	switch key {
	case "enter":
		k.Type = tea.KeyEnter
	case "f4":
		k.Type = tea.KeyF4
	case "esc":
		k.Type = tea.KeyEsc
	case "down":
		k.Type = tea.KeyDown
	case "up":
		k.Type = tea.KeyUp
	case "left":
		k.Type = tea.KeyLeft
	case "end":
		k.Type = tea.KeyEnd
	case "home":
		k.Type = tea.KeyHome
	case "tab":
		k.Type = tea.KeyTab
	case "backspace":
		k.Type = tea.KeyBackspace
	}
	m.Update(k)
}

func TestReviewAndCancel(t *testing.T) {
	root := editorRoot(t, example)
	const secret = "never-echo-123"
	data := object{"server": object{"port": 8080, "tls": false}, "database": object{"engine": "mysql", "username": "demo", "password": secret}}
	m := newEditor(root, data, Options{})
	for _, key := range []string{"enter", "down", "enter", secret, "left", "esc", "esc", "r", "enter", "esc", "r", "s"} {
		keypress(m, key)
		if strings.Contains(m.View(), secret) {
			t.Fatal("secret displayed")
		}
		if m.saved != (key == "s") {
			t.Fatal("expected explicit review and save")
		}
	}
}

func TestSubiquityEditor(t *testing.T) {
	path := os.Getenv("AUTOINSTALL_SCHEMA")
	if path == "" {
		t.Skip("set AUTOINSTALL_SCHEMA to run the full editor matrix")
	}
	root := editorRoot(t, path)
	if profileFor(root).Title == "" {
		t.Fatal("schema not recognized")
	}
	fresh := func() *editor { return newEditor(root, object{"version": 1}, Options{}) }
	m := fresh()
	openRow(t, m, "identity")
	for _, key := range []string{"enter", "6", "enter", "esc", "r", "s"} {
		keypress(m, key)
	}
	if m.saved || m.mode != review || !strings.Contains(m.View(), "Incomplete") {
		t.Fatal("incomplete configuration accepted")
	}
	m = fresh()
	count := 0
	var visit func()
	visit = func() {
		for i, f := range m.rows {
			m.cursor = i
			if m.current() != f {
				t.Fatalf("lost selection %s", f.path)
			}
			count++
			if f.complex() && len(f.children) == 0 {
				keypress(m, "e")
			} else {
				keypress(m, "enter")
			}
			if m.mode == branches {
				keypress(m, "enter")
			}
			if len(f.children) > 0 {
				visit()
				keypress(m, "esc")
			} else if f.path != "version" {
				if m.mode != input && m.mode != options {
					t.Fatalf("cannot edit %s", f.path)
				}
				if m.mode == options {
					keypress(m, "down")
					keypress(m, "up")
				}
				for _, size := range [][2]int{{32, 12}, {60, 16}, {80, 24}, {120, 40}} {
					m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					view := m.View()
					if strings.Count(view, "\n") >= size[1] {
						t.Fatalf("too tall %s", f.path)
					}
					for _, line := range strings.Split(view, "\n") {
						if ansi.StringWidth(line) > size[0] {
							t.Fatalf("too wide %s", f.path)
						}
					}
				}
				keypress(m, "esc")
			}
			if m.mode != browse || m.current() != f {
				t.Fatalf("could not return from %s", f.path)
			}
		}
	}
	visit()
	if len(m.data) != 1 {
		t.Fatal("browsing created optional sections")
	}
	t.Logf("visited %d schema entries", count)

	rng := rand.New(rand.NewPCG(1234, 5678))
	keys := []string{"enter", "esc", "esc", "up", "down", "left", "home", "end", "backspace", "tab", "/", "r", "d", "s", " ", "q", "x", "1", "null", "ü", "👨‍💻", "[]", "{}", "a", "c", "K", "J", "u", "U", "e", "f2", "f5", "0", "n"}
	for i := range 10000 {
		if i%100 == 0 {
			m = fresh()
		}
		if i%11 == 0 {
			m.Update(tea.WindowSizeMsg{Width: 20 + rng.IntN(145), Height: 12 + rng.IntN(40)})
		}
		k := keys[rng.IntN(len(keys))]
		prior := m.mode
		keypress(m, k)
		if m.saved {
			if prior != review || k != "s" || len(m.problems()) != 0 {
				t.Fatalf("invalid save on step %d", i)
			}
			m = fresh()
		}
		_ = m.View()
	}
}

// Exercise entry independently for each leaf. Combining every field in one
// document would create incompatible choices such as both kernel variants.
func TestAutoinstallFieldEntry(t *testing.T) {
	path := os.Getenv("AUTOINSTALL_SCHEMA")
	if path == "" {
		t.Skip("set AUTOINSTALL_SCHEMA for the Subiquity field matrix")
	}
	root := editorRoot(t, path)
	samples := map[string]string{
		"identity.password": "$6$salt$synthetic", "identity.groups": `{"append":["sudo"]}`,
		"network": `{"version":2}`, "oem.install": `"auto"`,
		"ubuntu-pro.token": "C" + strings.Repeat("A", 23), "ubuntu-advantage.token": "C" + strings.Repeat("A", 23),
		"proxy": "https://private.example.invalid", "keyboard.toggle": "null",
		"apt.disable_components":       `["multiverse"]`,
		"apt.mirror-selection.primary": `["country-mirror",{"uri":"https://example.org"}]`,
		"apt.preferences":              `[{"package":"demo","pin":"release a=stable","pin-priority":500}]`,
		"snaps":                        `[{"name":"demo"}]`, "storage": `{"layout":{"name":"direct"}}`,
		"reporting": `{"builtin":{"type":"print"}}`, "user-data": `{"users":["default"]}`,
		"ssh.authorized-keys": `["synthetic-key"]`, "packages": `["vim","git"]`,
	}
	count := 0
	var visit func(*field)
	visit = func(f *field) {
		if len(f.children) > 0 {
			for _, c := range f.children {
				visit(c)
			}
			return
		}
		if f.path == "version" {
			return
		}
		data := object{"version": 1, "identity": object{"hostname": "demo", "username": "demo", "password": "$6$salt$old"}}
		if strings.HasPrefix(f.path, "keyboard.") {
			data["keyboard"] = object{"layout": "us"}
		}
		m := newEditor(root, data, Options{})
		for _, part := range strings.Split(f.path, ".") {
			keypress(m, "home")
			for m.current() != nil && m.current().key() != part && m.cursor < len(m.rows)-1 {
				keypress(m, "down")
			}
			if m.current() == nil || m.current().key() != part {
				t.Fatalf("missing row %s", f.path)
			}
			if m.current().path == f.path && f.complex() {
				keypress(m, "e")
			} else {
				keypress(m, "enter")
			}
			if m.mode == branches {
				keypress(m, "enter")
			}
		}
		if m.mode == options {
			keypress(m, "up")
		} else if m.mode == input {
			value := samples[f.path]
			if value == "" {
				value = map[string]string{"array": "[]", "object": "{}", "string": "new-value"}[f.typ]
			}
			if value == "" {
				t.Fatalf("missing example for %s", f.path)
			}
			m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
			keypress(m, value)
			if (f.secret || m.profile.PrivatePath(f.path)) && strings.Contains(m.View(), value) {
				t.Fatalf("visible private input at %s", f.path)
			}
		} else {
			t.Fatalf("no edit mode for %s", f.path)
		}
		keypress(m, "enter")
		if m.mode != browse {
			t.Fatalf("%s: %s", f.path, m.message)
		}
		if _, ok := m.values[f.key()]; !ok {
			t.Fatalf("missing value for %s", f.path)
		}
		keypress(m, "r")
		keypress(m, "s")
		if !m.saved {
			t.Fatalf("%s failed review: %s", f.path, m.message)
		}
		count++
	}
	visit(root)
	t.Logf("entered and reviewed %d editable fields", count)
}

func TestGroupPreview(t *testing.T) {
	root := editorRoot(t, fixture(t, `{"type":"object","properties":{
 "version":{"type":"integer"},"storage":{},"interactive-sections":{},"early-commands":{},"user-data":{},
 "identity":{"type":"object","properties":{"groups":{"oneOf":[{"type":"array","items":{"type":"string"}},{"type":"object","properties":{"append":{"type":"array","items":{"type":"string"}},"override":{"type":"array","items":{"type":"string"}}}}]},"password":{"type":"string"}}}}}`))
	for _, tc := range []struct {
		value any
		json  string
	}{
		{[]any{"adm", "docker"}, `["adm","docker"]`},
		{[]any{}, `[]`},
		{object{"append": []any{"adm"}, "override": []any{"wheel"}}, `{"append":["adm"],"override":["wheel"]}`},
	} {
		id := object{"groups": tc.value, "password": "never-echo"}
		m := newEditor(root, object{"identity": id, "version": 1}, Options{})
		openRow(t, m, "identity")
		keypress(m, "end")
		if m.current().path != "identity.groups" {
			t.Fatal("expected groups")
		}
		if got := m.status(m.current(), id); got != tc.json {
			t.Fatalf("status %q", got)
		}
		keypress(m, "e")
		if m.box.Value() != tc.json {
			t.Fatal("existing groups not loaded")
		}
		m.box.SetValue(`["audio"]`)
		if !strings.Contains(strings.Join(m.detail(m.current(), 36), " "), "audio") {
			t.Fatal("missing draft preview")
		}
		keypress(m, "esc")
		keypress(m, "r")
		for _, w := range []int{32, 48, 80, 120} {
			m.Update(tea.WindowSizeMsg{Width: w, Height: 30})
			view := strings.ReplaceAll(ansi.Strip(m.View()), " ", "")
			if strings.Contains(view, "never-echo") || !strings.Contains(strings.ReplaceAll(view, "\n", ""), tc.json) {
				t.Fatalf("review failed at width %d", w)
			}
		}
		keypress(m, "esc")
		openRow(t, m, "identity")
		keypress(m, "end")
		keypress(m, "e")
		m.box.SetValue(`["audio"]`)
		keypress(m, "enter")
		keypress(m, "r")
		if !strings.Contains(m.View(), "audio") {
			t.Fatal("review still shows stale groups")
		}
	}
}

func TestGroupReviewScrolling(t *testing.T) {
	path := os.Getenv("AUTOINSTALL_SCHEMA")
	if path == "" {
		t.Skip("set AUTOINSTALL_SCHEMA for the Subiquity field matrix")
	}
	root := editorRoot(t, path)
	groups := make([]any, 100)
	for i := range groups {
		groups[i] = "developers"
	}
	groups[99] = "last"
	id := object{"groups": groups, "password": "$6$salt$hidden", "hostname": "demo", "username": "demo"}
	m := newEditor(root, object{"identity": id, "version": 1}, Options{})
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 16})
	keypress(m, "r")
	if strings.Contains(m.View(), "last") {
		t.Fatal("expected long list to span pages")
	}
	for range len(m.summary()) {
		keypress(m, "down")
	}
	if !strings.Contains(m.View(), "last") {
		t.Fatal("last group unreachable")
	}
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if !strings.Contains(m.View(), "last") {
		t.Fatal("lost preview after resize")
	}
	id["groups"] = object{"append": []any{"adm"}, "unknown": "do-not-show"}
	if strings.Contains(m.View(), "do-not-show") {
		t.Fatal("unexpected object property displayed")
	}
}

func TestUbuntuChoices(t *testing.T) {
	m := newEditor(editorRoot(t, UbuntuSource), object{"version": 1, "locale": "en_US.UTF-8"}, Options{})
	openRow(t, m, "locale")
	if m.mode != options || m.choices[m.choice] != "en_US.UTF-8" {
		t.Fatal("current locale not selected")
	}
	press(m, "italian", " ", "(Italy)")
	if !strings.Contains(m.View(), "it_IT.UTF-8") {
		t.Fatal(m.View())
	}
	press(m, "enter")
	if m.data["locale"] != "it_IT.UTF-8" {
		t.Fatal(m.data)
	}
	openRow(t, m, "timezone")
	press(m, "rome", "enter")
	if m.data["timezone"] != "Europe/Rome" {
		t.Fatal(m.data)
	}
	openRow(t, m, "keyboard")
	openRow(t, m, "layout")
	press(m, "it", "enter", "esc")
	if m.data["keyboard"].(object)["layout"] != "it" {
		t.Fatal(m.data)
	}
	openRow(t, m, "locale")
	press(m, "custom-locale", "enter")
	if m.mode != options || m.data["locale"] != "it_IT.UTF-8" {
		t.Fatal("unmatched search applied")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlE})
	press(m, "enter")
	openRow(t, m, "locale")
	if m.choices[m.choice] != "custom-locale" {
		t.Fatal("custom locale lost")
	}
	press(m, "esc")
	openRow(t, m, "updates")
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlE})
	if m.mode != options || m.suggestions != nil {
		t.Fatal("schema enum bypassed")
	}
}

func TestDraftReview(t *testing.T) {
	root := editorRoot(t, UbuntuSource)
	for _, dry := range []bool{false, true} {
		m := newEditor(root, object{"version": 1}, Options{Output: "autoinstall.yaml", DryRun: dry})
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
		if m.mode != review || strings.Contains(m.View(), "Save draft") == dry {
			t.Fatal(m.View())
		}
		press(m, "s")
		if m.saved || m.draft {
			t.Fatal("normal save bypassed readiness")
		}
		press(m, "d")
		if m.saved || m.draft == dry {
			t.Fatal("unexpected draft decision")
		}
	}
}
