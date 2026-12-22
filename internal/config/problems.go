package config

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

func (m *editor) problems() issues {
	if m.findings == nil {
		m.findings = m.opts.envelope.issues(m.root, m.data, true)
		if m.findings == nil {
			m.findings = issues{}
		}
	}
	return m.findings
}

func (m *editor) showProblems() {
	if m.mode != browse && m.mode != review {
		m.message = "Apply or cancel the pending edit before checking."
		return
	}
	list := m.problems()
	if len(list) == 0 {
		m.message = "Schema and profile checks passed"
		return
	}
	m.returnMode = m.mode
	m.mode = problems
	m.problemIndex = min(m.problemIndex, len(list)-1)
	m.message = list[m.problemIndex].String()
}

func (m *editor) problemKey(k string) {
	list := m.problems()
	switch k {
	case "up", "k":
		m.problemIndex = max(0, m.problemIndex-1)
	case "down", "j":
		m.problemIndex = min(len(list)-1, m.problemIndex+1)
	case "pgup":
		m.problemIndex = max(0, m.problemIndex-m.capacity())
	case "pgdown":
		m.problemIndex = min(len(list)-1, m.problemIndex+m.capacity())
	case "home":
		m.problemIndex = 0
	case "end":
		m.problemIndex = len(list) - 1
	case "esc", "f5":
		m.mode = m.returnMode
	case "enter":
		target := list[m.problemIndex]
		m.jump(target.path)
		m.message = target.String()
	}
}

func (m *editor) problemView() string {
	list := m.problems()
	w := max(20, m.width-2)
	h := m.capacity()
	var lines []string
	line := func(s string) { lines = append(lines, ansi.Truncate(s, w, "…")) }
	line(accent.Render(" CONFIGX   /   Validation"))
	line(fmt.Sprintf(" %d of %d issues   ·   Check the applied document", m.problemIndex+1, len(list)))
	line(muted.Render(strings.Repeat("─", w)))
	start := max(0, min(m.problemIndex-h/2, len(list)-h))
	for i := range h {
		n := start + i
		if n >= len(list) {
			line("")
			continue
		}
		if n == m.problemIndex {
			line(active.Render("▸ " + list[n].String() + " "))
		} else {
			line("  " + list[n].String())
		}
	}
	line(muted.Render(strings.Repeat("─", w)))
	for _, part := range strings.Split(ansi.Wrap(list[m.problemIndex].String(), w-2, ""), "\n") {
		if len(lines) >= m.height-3 {
			break
		}
		line(" " + part)
	}
	line(accent.Render(" Enter Go to field   ↑↓ Select   Esc Back"))
	return strings.Join(lines, "\n")
}

func (m *editor) jump(path []string) {
	m.mode = browse
	m.stack = nil
	m.open(m.root, m.data)
	for i, key := range path {
		row := slices.IndexFunc(m.rows, func(f *field) bool { return f.key() == key })
		if row < 0 {
			break
		}
		m.cursor = row
		f := m.current()
		// Highlight the nearest editable row. Never select a branch or
		// change the document on behalf of the user during navigation.
		if i == len(path)-1 || len(f.alternatives()) > 0 || f.schema.ReadOnly || f.schema.Const != nil {
			break
		}
		if f.typ != "array" && f.typ != "object" {
			break
		}
		m.beginTyped(f)
	}
}
