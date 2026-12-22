package config

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestPreviewWheel(t *testing.T) {
	root := editorRoot(t, fixture(t, `{"type":"object","properties":{"items":{"type":"array","items":{"type":"string"}}}}`))
	items := make([]any, 40)
	for i := range items {
		items[i] = "entry-" + index(i)
	}
	m := newEditor(root, object{"items": items}, Options{})
	resize := func(w, h int) { m.Update(tea.WindowSizeMsg{Width: w, Height: h}) }
	wheel := func(x int, b tea.MouseButton) { m.Update(tea.MouseMsg{X: x, Y: 5, Button: b}) }
	resize(100, 16)
	wheel(62, tea.MouseButtonWheelDown)
	if m.previewOffset != 0 {
		t.Fatal("form scrolled preview")
	}
	wheel(63, tea.MouseButtonWheelDown)
	if m.previewOffset != 3 || m.previewFocus || m.cursor != 0 || !strings.Contains(m.View(), "4–14 / 41") {
		t.Fatal(m.View())
	}
	m.set("items", items[:30])
	resize(120, 20)
	if !strings.Contains(m.View(), "4–18 / 31") {
		t.Fatal("lost scroll on edit or resize")
	}
	press(m, "tab", "pgdown")
	if m.previewOffset != 16 {
		t.Fatal("page down did not stop at bottom")
	}
	wheel(110, tea.MouseButtonWheelUp)
	if m.previewOffset != 13 {
		t.Fatal("wheel up failed")
	}
	press(m, "esc", "r")
	wheel(110, tea.MouseButtonWheelDown)
	if m.previewOffset != 13 {
		t.Fatal("hidden preview moved")
	}
	press(m, "esc", "f2")
	resize(60, 20)
	wheel(5, tea.MouseButtonWheelDown)
	if m.previewOffset != 16 {
		t.Fatal("fullscreen wheel failed")
	}
	press(m, "home")
	wheel(5, tea.MouseButtonWheelUp)
	if m.previewOffset != 0 {
		t.Fatal("scrolled beyond top")
	}
	press(m, "end", "esc")
	m.set("items", items[:1])
	resize(100, 20)
	if !strings.Contains(m.View(), "1–2 / 2") || m.previewOffset != 0 {
		t.Fatal("shortened preview not clamped")
	}
}

func TestPreviewCopy(t *testing.T) {
	m := storageEditor(t, object{"storage": object{"layout": object{"name": "lvm", "password": "private-pass"}}})
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	press(m, "f2")
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	if cmd == nil || cmd() != tea.DisableMouse() {
		t.Fatal("terminal selection unavailable")
	}
	view := m.View()
	if strings.Contains(view, "private-pass") || !strings.Contains(view, masked) || !strings.Contains(view, "name: lvm") {
		t.Fatal("unexpected storage visibility")
	}
	for i, line := range m.previewLines() {
		if strings.Split(view, "\n")[i+2] != line {
			t.Fatal("copy mode should preserve indentation without line numbers")
		}
	}
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd == nil || cmd() != tea.EnableMouseCellMotion() || !m.previewFull || m.previewCopy {
		t.Fatal("expected to restore fullscreen preview and mouse wheel")
	}
}
