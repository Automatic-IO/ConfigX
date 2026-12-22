package config

import (
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// A profile can make a declared scalar visible within a private section.
// Explicit sensitivity and unknown properties always take precedence.
func (m *editor) visibleField(f *field) bool {
	declared := f.name == "" || (m.template != nil && m.template.variables[f.name] == f) || (f.storage && strings.HasSuffix(f.path, "[]"))
	return declared && !f.unknown && !f.complex() && slices.Contains(m.visible, f.path) && !f.containsSecret()
}

// A size can be an integer or a string. Only expose a matching
// scalar branch, never an entire object sharing the same path.
func (m *editor) visibleBranch(f *field, value any) bool {
	if len(f.branches) == 0 || f.unknown || f.containsSecret() {
		return false
	}
	return slices.ContainsFunc(f.branches, func(branch *field) bool {
		return m.visibleField(branch) && branch.accepts(value) && branch.schema.Validate(value) == nil
	})
}

// Walk declared properties only. Never copy arbitrary keys from a private
// mapping (for example Wi-Fi network names) into previews or diffs.
func (m *editor) privatePreview(f *field, value any) any {
	if f == nil || f.secret {
		return masked
	}
	if (m.visibleField(f) && f.accepts(value)) || m.visibleBranch(f, value) {
		return value
	}
	if !slices.ContainsFunc(m.visible, func(p string) bool { return strings.HasPrefix(p, f.path+".") || strings.HasPrefix(p, f.path+"[]") }) {
		return masked
	}
	switch v := value.(type) {
	case object:
		out := object{}
		for _, child := range f.visible(v) {
			if item, ok := v[child.key()]; ok {
				out[child.key()] = m.privatePreview(child, item)
			}
		}
		if len(out) > 0 {
			return out
		}
	case []any:
		if f.storage && f.key() == "match" && f.typ == "object" {
			f = orderedMatches(f)
		}
		if f.item != nil {
			out := make([]any, len(v))
			for i, x := range v {
				out[i] = m.privatePreview(f.item, x)
			}
			return out
		}
	}
	return masked
}

type concealMsg uint64

func (m *editor) canReveal() bool {
	return !m.previewFull && !m.previewFocus && m.mode == input && m.pending != nil && m.pending.typ == "string" && m.hideInput(m.pending)
}

func (m *editor) revealValue() (string, string) {
	if draft := m.box.Value(); draft != "" {
		return "Pending value", draft
	}
	saved, _ := m.values[m.pending.key()].(string)
	return "Saved value", saved
}

func (m *editor) revealField() tea.Cmd {
	if _, value := m.revealValue(); value == "" {
		m.message = "No value to reveal"
		return nil
	}
	m.reveal = true
	m.revealID++
	id := concealMsg(m.revealID)
	return tea.Tick(10*time.Second, func(time.Time) tea.Msg { return id })
}

// Render a read-only view, separate from the input buffer and YAML cache.
func (m *editor) revealView(width int) string {
	label, value := m.revealValue()
	return warning.Render(" F4 Hide · auto-hide in 10 seconds") + "\n" +
		accent.Render(" "+label+" · "+clean(m.displayPath(m.pending))) + "\n\n" +
		ansi.Hardwrap(clean(value), width, true)
}

// Use the same field policy for the target summary and the YAML preview.
func (m *editor) visibleStorage(storage object) object {
	parent := m.root
	if m.opts.envelope.cloudRoot {
		for _, child := range parent.children {
			if child.key() == "autoinstall" {
				parent = child
				break
			}
		}
	}
	for _, f := range parent.children {
		if f.key() == "storage" {
			visible, _ := m.privatePreview(f, storage).(object)
			return visible
		}
	}
	return nil
}

func (m *editor) visibleDiskMatch(storage object) object {
	layout, _ := m.visibleStorage(storage)["layout"].(object)
	match, _ := layout["match"].(object)
	return match
}
