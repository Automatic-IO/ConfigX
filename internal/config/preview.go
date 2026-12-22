package config

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

const masked = "••••••"
const splitWidth = 80

func (f *field) containsSecret() bool {
	if f == nil {
		return false
	}
	if f.secret || f.item.containsSecret() || f.extra.containsSecret() || f.then.containsSecret() || f.otherwise.containsSecret() {
		return true
	}
	return slices.ContainsFunc(f.children, (*field).containsSecret) || slices.ContainsFunc(f.branches, (*field).containsSecret)
}

// Build a separate, redacted document. Unknown properties are masked, even
// if additionalProperties permits them in the serialized configuration.
func (m *editor) redact(f *field, v any) any {
	if f == nil || f.secret {
		return masked
	}
	if m.profile.PrivatePath(f.path) {
		return m.privatePreview(f, v)
	}
	if v == nil {
		return nil
	}
	if len(f.branches) > 0 {
		var match *field
		for _, sub := range f.branches {
			if sub.schema.Validate(v) == nil && sub.accepts(v) {
				if match != nil && f.containsSecret() {
					return masked
				}
				match = sub
			}
		}
		if match == nil {
			return masked
		}
		return m.redact(match, v)
	}
	switch x := v.(type) {
	case object:
		dest := object{}
		fields := map[string]*field{}
		for _, sub := range f.visible(x) {
			fields[sub.key()] = sub
		}
		for k, value := range x {
			if k == "password" || k == "token" {
				dest[k] = masked
				continue
			}
			child := fields[k]
			if child == nil {
				child = f.extra
			}
			dest[k] = m.redact(child, value)
		}
		return dest
	case []any:
		dest := make([]any, len(x))
		for i, value := range x {
			dest[i] = m.redact(f.item, value)
		}
		return dest
	}
	if f.containsSecret() {
		return masked
	}
	return v
}

func (m *editor) invalidate() {
	m.findings = nil
	m.yamlLines = nil
	m.previewColumn = 0
}

func (m *editor) previewLines() []string {
	if m.yamlLines == nil {
		b, err := m.opts.envelope.serialize(m.redact(m.root, m.data), true)
		if err != nil {
			return []string{"Cannot render YAML"}
		}
		m.yamlLines = strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
		m.clampPreview()
	}
	return m.yamlLines
}

func (m *editor) clampPreview() {
	if m.yamlLines != nil {
		m.previewOffset = min(max(0, m.previewOffset), max(0, len(m.yamlLines)-m.previewHeight()))
	}
}

// Return the first YAML column, or -1 while the preview is hidden.
// Rendering and mouse hit testing must agree at the split-width boundary.
func (m *editor) previewStart() int {
	if m.mode >= passwordNew && m.mode <= keyPath || m.reveal && m.canReveal() {
		return -1
	}
	if m.previewCopy || m.previewFull || m.previewFocus && m.width < splitWidth {
		return 0
	}
	if m.width < splitWidth || m.mode == review || m.mode == changes || m.mode == problems || ((m.section.storage || m.section.network) && !m.previewFocus) {
		return -1
	}
	width := m.width - 2
	left := width * 62 / 100
	if width >= 120 {
		left = max(74, left)
	}
	return left + 3
}

func (m *editor) previewMouse(event tea.MouseMsg) {
	if m.previewCopy || event.Button != tea.MouseButtonWheelUp && event.Button != tea.MouseButtonWheelDown {
		return
	}
	start := m.previewStart()
	if start < 0 || event.X < start || event.X >= m.width || event.Y < 0 || event.Y >= m.height {
		return
	}
	m.previewLines()
	const step = 3
	if event.Button == tea.MouseButtonWheelUp {
		m.previewOffset -= step
	} else {
		m.previewOffset += step
	}
	m.clampPreview()
}

func (m *editor) previewKey(k string) {
	m.previewLines()
	switch k {
	case "tab", "esc", "shift+tab":
		m.previewFocus = false
		m.previewFull = false
	case "j", "down":
		m.previewOffset++
	case "k", "up":
		m.previewOffset--
	case "pgdown":
		m.previewOffset += m.previewHeight()
	case "pgup":
		m.previewOffset -= m.previewHeight()
	case "home":
		m.previewOffset = 0
		m.previewColumn = 0
	case "end":
		m.previewOffset = len(m.yamlLines)
	case "right":
		for _, line := range m.previewLines() {
			if ansi.StringWidth(line) > m.previewColumn+10 {
				m.previewColumn += 10
				break
			}
		}
	case "left":
		m.previewColumn = max(0, m.previewColumn-10)
	}
	m.clampPreview()
}

func (m *editor) previewHeight() int { return max(1, m.height-5) }

func highlight(s string) string {
	if strings.Contains(s, masked) {
		return warning.Render(s)
	}
	if k, v, ok := strings.Cut(s, ":"); ok {
		return accent.Render(k) + ":" + v
	}
	if strings.HasPrefix(strings.TrimSpace(s), "- ") {
		prefix, rest, _ := strings.Cut(s, "- ")
		return prefix + accent.Render("- ") + rest
	}
	return s
}

func (m *editor) preview(width int) []string {
	text := m.previewLines()
	h := m.previewHeight()
	start := min(m.previewOffset, max(0, len(text)-h))
	title := fmt.Sprintf(" YAML  ·  %d–%d / %d", start+1, min(start+h, len(text)), len(text))
	if m.previewCopy {
		title = " Copy · Drag to select · Ctrl+Shift+C · Esc Back"
	}
	focus := m.previewFocus || m.previewFull
	style := accent
	if focus {
		style = active
	}
	lines := []string{style.Render(ansi.Truncate(title, width, "…")), muted.Render(strings.Repeat("─", width))}
	for i := range h {
		row := ""
		if n := start + i; n < len(text) {
			raw := clean(text[n])
			row = ansi.Cut(raw, m.previewColumn, ansi.StringWidth(raw))
			if !m.previewCopy {
				row = muted.Render(fmt.Sprintf("%4d  ", n+1)) + highlight(ansi.Truncate(row, max(1, width-6), "…"))
			}
		}
		lines = append(lines, ansi.Truncate(row, width, "…"))
	}
	help := "Wheel ↕  Tab Focus  F2 Full"
	if focus {
		help = "c Copy  ↑↓ Scroll  ←→ Pan  Esc Back"
	}
	if m.previewCopy {
		help = "↑↓ Scroll  ←→ Pan  Esc Back · Only visible text is selected"
	}
	lines = append(lines, muted.Render(strings.Repeat("─", width)), ansi.Truncate(help, width, "…"))
	return lines
}

func (m *editor) View() string {
	width := max(20, m.width-2)
	if m.mode >= helpPanel && m.mode <= keyPath {
		return m.toolView(width)
	}
	if m.mode >= passwordNew && m.mode <= passwordVerify {
		title := "New login password"
		if m.mode == passwordConfirm {
			title = "Confirm login password"
		} else if m.mode == passwordVerify {
			title = "Verify login password"
		}
		return accent.Render(" "+title) + "\n\n " + m.box.View() + "\n\n " + m.message + "\n Enter Continue   Esc Cancel"
	}
	if m.reveal && m.canReveal() {
		return m.revealView(width)
	}
	start := m.previewStart()
	if start == 0 {
		return strings.Join(m.preview(width), "\n")
	}
	if m.mode == changes {
		return m.changeView()
	}
	if m.mode == problems {
		return m.problemView()
	}
	if start < 0 {
		return m.form(width)
	}
	left := start - 3
	form := strings.Split(m.form(left), "\n")
	pane := m.preview(width - left - 3)
	for i := range pane {
		if i >= len(form) {
			form = append(form, "")
		}
		form[i] += strings.Repeat(" ", max(0, left-ansi.StringWidth(form[i]))) + muted.Render(" │ ") + pane[i]
	}
	return strings.Join(form, "\n")
}
