package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestAllIssuesAndRepair(t *testing.T) {
	root := editorRoot(t, fixture(t, `{"type":"object","properties":{
 "services":{"type":"array","items":{"type":"object","required":["port","password"],"additionalProperties":false,
 "properties":{"port":{"type":"integer","minimum":1,"maximum":65535},"password":{"type":"string","minLength":20,"writeOnly":true}}}},
 "mode":{"enum":["a","b"]}}}`))
	data := object{"services": []any{object{"port": 0, "password": "private"}, object{"typo": "private"}}, "mode": "private"}
	m := newEditor(root, data, Options{baseline: data})
	list := m.problems()
	if len(list) != 6 {
		t.Fatalf("expected 6 issues: %v", list)
	}
	for range 10 {
		if diagnose(root, data).err().Error() != list.err().Error() {
			t.Fatal("unstable issue ordering")
		}
	}
	for _, part := range []string{"services[0].password", "services[0].port", "services[1].typo", "services[1].password", "services[1].port", "mode"} {
		if !strings.Contains(list.err().Error(), part) {
			t.Fatalf("missing issue for %s", part)
		}
	}
	if strings.Contains(list.err().Error(), "private") {
		t.Fatal("secret in validation")
	}
	press(m, "f5", "end", "enter")
	if m.current().key() != "typo" {
		t.Fatal("jump to unexpected key failed")
	}
	press(m, "d", "f5")
	if len(m.problems()) != 5 {
		t.Fatal("stale issue count")
	}
	press(m, "home", "down", "enter")
	if m.current().key() != "password" {
		t.Fatal("missing nested secret field")
	}
	press(m, "enter", "new-private-credential", "enter", "f3")
	if !strings.Contains(m.View(), "hidden value changed") || strings.Contains(m.View(), "private") {
		t.Fatal("diff leaked or missed secret change")
	}
	press(m, "esc", "u", "f5")
	if len(m.problems()) != 5 {
		t.Fatal("undo did not invalidate issues")
	}
	press(m, "esc", "U", "f5")
	if len(m.problems()) != 4 {
		t.Fatal("redo did not invalidate issues")
	}
}

func TestIssueAndChangeScrolling(t *testing.T) {
	root := editorRoot(t, fixture(t, `{"type":"object","properties":{"items":{"type":"array","items":{"type":"integer"}}}}`))
	list := make([]any, 10000)
	for i := range list {
		list[i] = "bad"
	}
	m := newEditor(root, object{"items": list}, Options{})
	if len(m.problems()) != len(list) || !strings.Contains(m.problems().err().Error(), "9950 more") {
		t.Fatal("missing or unbounded diagnostics")
	}
	for _, key := range []string{"f3", "f5"} {
		press(m, key, "end")
		for _, w := range []int{32, 60, 80, 120} {
			m.Update(tea.WindowSizeMsg{Width: w, Height: 16})
			view := ansi.Strip(m.View())
			if !strings.Contains(view, "items[9999]") {
				t.Fatalf("%s last row missing at width %d: %s", key, w, view)
			}
			for _, line := range strings.Split(view, "\n") {
				if ansi.StringWidth(line) > w {
					t.Fatalf("%s width overflow", key)
				}
			}
		}
		press(m, "esc")
	}
}

func TestEditPreservesSource(t *testing.T) {
	path := fixture(t, "# untouched\nport: 42\n")
	schema := fixture(t, `{"type":"object","properties":{"port":{"type":"integer"}}}`)
	o := Options{Input: path, Output: path, Batch: true}
	if err := Generate(schema, o); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(before), "# untouched") {
		t.Fatal("no-op rewrote file")
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	for i, tc := range []struct {
		path     string
		original []byte
	}{{path, []byte("stale")}, {link, before}} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			if err := (envelope{}).write(tc.path, object{"port": 1}, tc.original); err == nil {
				t.Fatal("expected write refusal")
			}
			b, err := os.ReadFile(path)
			if err != nil || string(b) != string(before) {
				t.Fatal("source changed")
			}
			if files, _ := filepath.Glob(filepath.Join(filepath.Dir(tc.path), ".configx-*")); len(files) != 0 {
				t.Fatal("temporary file left behind")
			}
		})
	}
}
