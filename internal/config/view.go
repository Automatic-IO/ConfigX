package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var (
	accent  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("44"))
	muted   = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	warning = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	active  = lipgloss.NewStyle().Bold(true).Background(lipgloss.Color("24")).Foreground(lipgloss.Color("231"))
)

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

func (m *editor) capacity() int { return max(2, m.height-10) }

// Inline only values that are safe to display in their entirety.
func (m *editor) inlinePreview(f *field, value any) string {
	if !slices.Contains(m.profile.Inline, f.path) || f.schema.Validate(value) != nil || !reflect.DeepEqual(value, m.redact(f, value)) {
		return ""
	}
	b, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(b)
}

func wrapInline(text string, width int) []string {
	if ansi.StringWidth(text) <= width {
		return []string{text}
	}
	// Break at JSON element boundaries first so an item stays intact.
	var pretty bytes.Buffer
	if json.Indent(&pretty, []byte(text), "", "  ") == nil {
		text = pretty.String()
	}
	return strings.Split(ansi.Hardwrap(text, max(1, width), false), "\n")
}

func (m *editor) status(f *field, values object) string {
	v, ok := values[f.key()]
	if !ok {
		if f.storage && f.key() == "match" {
			return "auto"
		}
		if f.required {
			return "! required"
		}
		if slices.Contains(m.profile.Suggested, f.path) {
			return "suggested"
		}
		return "—"
	}
	if f.unknown {
		return "! unknown"
	}
	if f.network && !f.secret && m.section.network && m.mode != review {
		return networkStatus(f, v)
	}
	if m.visibleField(f) || (m.mode != review && m.editableDetail(f)) {
		if !f.accepts(v) {
			return "! invalid"
		}
		return clean(fmt.Sprint(v))
	}
	if m.visibleBranch(f, v) {
		return clean(fmt.Sprint(v))
	}
	if f.storage && !f.secret {
		return f.storageStatus(v)
	}
	if f.secret || m.profile.PrivatePath(f.path) {
		return masked
	}
	if fixed, ok := m.profile.Fixed[f.path]; ok {
		if f.schema.Validate(v) != nil {
			return "! Enter to fix"
		}
		return fmt.Sprint(fixed) + " · fixed"
	}
	if v == nil {
		return "null"
	}
	if f.schema.Validate(v) != nil {
		return "! invalid"
	}
	if preview := m.inlinePreview(f, v); preview != "" {
		return preview
	}
	switch x := v.(type) {
	case object:
		return fmt.Sprintf("%d fields", len(x))
	case []any:
		return fmt.Sprintf("%d items", len(x))
	}
	if f.typ == "boolean" {
		if v == true {
			return "● On"
		}
		return "○ Off"
	}
	if f.complex() {
		return "configured"
	}
	return clean(fmt.Sprint(v))
}

func (m *editor) summary() []string {
	var rows []string
	var walk func(*field, object)
	walk = func(parent *field, data object) {
		fields := slices.Clone(parent.visible(data))
		m.opts.envelope.sortFields(parent, fields)
		for _, f := range fields {
			v, ok := data[f.key()]
			if !ok {
				continue
			}
			if obj, ok := v.(object); ok && len(f.children) > 0 && len(obj) > 0 {
				walk(f, obj)
				continue
			}
			if preview := m.inlinePreview(f, v); preview != "" {
				rows = append(rows, "  "+f.path)
				for _, part := range wrapInline(preview, m.width-6) {
					rows = append(rows, "    "+part)
				}
				continue
			}
			if parent.storage && parent.key() == "layout" && f.key() == "name" {
				if match, ok := data["match"]; !ok {
					rows = append(rows, warning.Render("  Auto disk selection · may erase the largest disk"))
				} else if rules, ok := match.(object); ok && len(rules) == 0 {
					rows = append(rows, warning.Render("  Empty match · may erase any disk"))
				}
			}
			rows = append(rows, fmt.Sprintf("  %-28s  %s", clean(f.path), m.status(f, data)))
		}
	}
	if len(m.root.branches) > 0 && len(m.stack) == 0 {
		walk(m.section, m.data)
	} else {
		walk(m.root, m.data)
	}
	return rows
}

func (m *editor) detail(f *field, w int) []string {
	if f == nil {
		if m.query != "" {
			return []string{"No matches. Esc clears the filter."}
		}
		if m.section.network && m.section.schema.Description != "" {
			return strings.Split(ansi.Wrap(clean(m.section.schema.Description), max(10, w-2), ""), "\n")
		}
		return []string{"Empty · press a to add"}
	}
	desc := f.schema.Description
	if f.storage && f.key() == "match" {
		desc = "Enter edits the selector. Press o to use ordered fallback rules. " + desc
	}
	if m.profile.Hints[f.path] != "" {
		desc = m.profile.Hints[f.path]
	}
	if desc == "" {
		switch {
		case len(f.children) > 0:
			desc = "Open this section to edit its fields."
		case f.typ == "boolean":
			desc = "Space toggles the switch. Enter shows all choices."
		case f.stringList():
			desc = "Open the list and press a to add an item."
		case f.complex():
			desc = "Enter opens the editor. Use e for raw JSON on compound values."
		case f.secret:
			desc = "Hidden input. Leave blank to keep the current value."
		default:
			desc = "Press Enter to edit this " + f.typ + "."
		}
	}
	rows := []string{accent.Render(clean(m.displayPath(f))), ""}
	if slices.Contains(m.profile.Inline, f.path) && !f.secret {
		preview := m.inlinePreview(f, m.values[f.key()])
		if m.mode == input && m.box.Value() != "" {
			draft, err := f.parse(m.box.Value())
			if err == nil {
				preview = m.inlinePreview(f, draft)
			}
		}
		if preview != "" {
			rows = append(rows, wrapInline(preview, w)...)
			rows = append(rows, "")
		}
	}
	rows = append(rows, strings.Split(ansi.Wrap(clean(desc), max(10, w-2), ""), "\n")...)
	if len(f.children) > 0 && !f.storage && !f.network {
		rows = append(rows, "")
		children := slices.Clone(f.children)
		m.opts.envelope.sortFields(f, children)
		for _, child := range children {
			label := "  " + child.key()
			if child.required {
				label += " *"
			}
			rows = append(rows, muted.Render(clean(label)))
		}
	}
	return rows
}

func (m *editor) form(w int) string {
	if m.template != nil && m.mode != options && m.mode != review {
		return m.templateView(w)
	}
	h := m.capacity()
	var lines []string
	line := func(s string) { lines = append(lines, ansi.Truncate(s, w, "…")) }
	title := "Configuration"
	if m.profile.Title != "" {
		title = m.profile.Title
	} else if m.root.schema.Title != "" {
		title = clean(m.root.schema.Title)
	}
	if m.opts.envelope.label != "" {
		title += " · " + m.opts.envelope.label
	}
	line(accent.Render(" CONFIGX") + "   " + title)
	destination := clean(m.opts.Output)
	if m.opts.DryRun {
		destination = "Dry run · no file will be written"
	} else if m.mode == review && len(m.problems()) > 0 {
		destination = "Draft only · " + clean(filepath.Join(filepath.Dir(m.opts.Output), draftPattern))
	} else if _, err := os.Lstat(m.opts.Output); err == nil {
		if m.opts.envelope.exclusive {
			destination += " · choose a new destination"
		} else {
			destination += "  ·  replaces existing file"
		}
	}
	if len(m.undo) > 0 {
		destination = "Unsaved · " + destination
	}
	line(muted.Render(" " + destination))
	line(muted.Render(strings.Repeat("─", w)))
	foot := "↑↓ Move   Enter Open   / Find   d Remove   Ctrl+S Review/save   q Quit"
	hint := "F1 Help   F2 YAML   F3 Diff   F5 Check   F8 Setup   F10 Template   u/U Undo/Redo"
	if w < 64 {
		foot = "↑↓ Move  Enter Edit  r Save…"
		hint = "F1 Help  F2 YAML  F3 Diff  F5 Check  F8 Setup"
	}
	if w < 45 {
		foot = "Enter Edit  r Review  / Find"
		hint = "F1 Help F2 YAML F3 Diff F5 Check"
	}
	if m.suspended != nil {
		hint = "F8 Template inputs  F3 Diff  F5 Check"
	}
	if m.mode == options || m.mode == branches {
		line(accent.Render(" "+clean(m.pending.path)) + "  ·  " + muted.Render("Type to search"))
		matches := m.matches()
		pos := slices.Index(matches, m.choice)
		start := max(0, min(pos-h/2, len(matches)-h))
		for j := range h {
			if len(matches) == 0 && j == 0 {
				line(" No matching choices")
				continue
			}
			if j+start >= len(matches) {
				line("")
				continue
			}
			i := matches[j+start]
			label := clean(m.choiceLabel(i))
			if m.choices[i] == nil {
				label = "null"
			}
			if m.pending.typ == "boolean" && m.mode == options {
				if label == "true" {
					label = "On   · true"
				} else if label == "false" {
					label = "Off  · false"
				}
			}
			if i == m.choice {
				line(active.Render("▸ " + label + " "))
			} else {
				line("  " + label)
			}
		}
		line(muted.Render(fmt.Sprintf(" %d matches   / %s", len(matches), clean(m.optionSearch))))
		foot = "↑↓ Choose   Enter Apply   Esc Back"
		hint = "Type to filter · Backspace to revise"
		if m.suggestions != nil {
			hint = "Ctrl+E Custom value   Type to filter"
		}
	} else if m.mode == review {
		heading := " REVIEW"
		if m.installer() != nil {
			heading = " INSTALLATION REVIEW"
		}
		line(accent.Render(heading) + "   " + muted.Render("Sensitive values hidden"))
		rows := m.reviewRows()
		offset := min(m.scroll, max(0, len(rows)-h))
		for i := range h {
			if i+offset < len(rows) {
				line(rows[i+offset])
			} else {
				line("")
			}
		}
		if list := m.problems(); len(list) > 0 {
			line(warning.Render(fmt.Sprintf(" Incomplete · %d issues · %s", len(list), list[0])))
			foot = "F5 Issues   F3 Changes   Esc Edit   ↑↓ Scroll   Ctrl+C Cancel"
			hint = "Resolve issues to finish the dry run."
			if !m.opts.DryRun {
				foot = "d Save draft & exit   F5 Issues   Esc Edit"
				hint = "Separate file · not ready for use"
			}
		} else {
			doc := m.data
			if m.opts.envelope.key != "" {
				doc = m.opts.envelope.document(m.data, false)
			}
			if err := unresolved(doc, ""); err != nil {
				line(warning.Render(" Deployment blocked · " + err.Error()))
			} else if m.profile.WarningUnless != "" && m.data[m.profile.WarningUnless] == nil {
				line(warning.Render(" " + m.profile.Warning))
			} else {
				status := " Schema checks passed"
				if m.installer() != nil {
					status += " · Profile passed"
				}
				line(accent.Render(status + " · No unresolved inputs"))
			}
			action := "Save"
			if m.opts.DryRun {
				action = "Finish dry run"
			} else if _, err := os.Lstat(m.opts.Output); err == nil {
				if m.opts.envelope.exclusive {
					action = "Save as…"
				} else {
					action = "Replace existing file"
				}
			}
			foot = "s " + action + "   Esc Edit   ↑↓ Scroll   Ctrl+C Cancel"
			hint = "F3 Changes   ·   Press s to confirm."
			if m.template != nil {
				hint = "F3 Changes   Ctrl+A Save as   s Confirm"
			} else if (m.opts.envelope.ubuntu != nil || m.opts.envelope.exclusive) && !m.opts.DryRun {
				hint = "F3 Changes   Ctrl+A Save as   s Confirm"
			}
		}
	} else {
		path := "Sections"
		if m.section.path != "" {
			path += "  /  " + clean(m.displayPath(m.section))
		}
		if m.query != "" {
			path += "  /  " + clean(m.query)
		}
		line(fmt.Sprintf(" %s   ·   %d of %d", path, min(m.cursor+1, len(m.rows)), len(m.rows)))
		left := w
		if w >= 70 {
			left = w * 53 / 100
		}
		f := m.current()
		detailWidth := w - 2
		if left < w {
			detailWidth = w - left - 4
		}
		detail := m.detail(f, detailWidth)
		actionLabels := m.storageLabels()
		offset := max(0, min(m.cursor-h/2, len(m.rows)-h))
		for i := range h {
			row := ""
			if i+offset < len(m.rows) {
				item := m.rows[i+offset]
				cursor := "  "
				if i+offset == m.cursor {
					cursor = "▸ "
				}
				name := clean(item.key())
				if (item.storage || item.network) && item.schema.Title != "" {
					name = clean(item.schema.Title)
				}
				if m.section.typ == "array" {
					idx, _ := strconv.Atoi(item.key())
					name = fmt.Sprintf("#%d", idx+1)
					if label := actionLabels[item.key()]; label != "" {
						name += " " + label
					}
				}
				if item.complex() {
					name += " ›"
				}
				limit := max(8, left/3)
				if m.visibleField(item) || slices.Contains(m.profile.Inline, item.path) {
					limit = max(limit, left-ansi.StringWidth(name)-5)
				}
				value := ansi.Truncate(m.status(item, m.values), limit, "…")
				row = cursor + ansi.Truncate(name, left-ansi.StringWidth(value)-4, "…")
				row += strings.Repeat(" ", max(1, left-ansi.StringWidth(row)-ansi.StringWidth(value)-1)) + value + " "
				if i+offset == m.cursor {
					row = active.Render(row)
				}
			}
			if left == w && (m.section.storage || m.section.network) && i > len(m.rows) && i-len(m.rows)-1 < len(detail) {
				row = detail[i-len(m.rows)-1]
			}
			if left < w {
				row += strings.Repeat(" ", max(0, left-ansi.StringWidth(row))) + muted.Render(" │ ")
				if i < len(detail) {
					row += detail[i]
				}
			}
			line(row)
		}
		switch m.mode {
		case input, search, newKey:
			label := "Search"
			if m.mode == newKey {
				label = "New property name"
				if m.section.network {
					switch m.section.key() {
					case "ethernets", "wifis":
						label = "Target interface name"
					case "access-points":
						label = "Wi-Fi network name (SSID)"
					}
				}
			}
			if m.mode == input {
				f = m.pending
				label = m.displayPath(f)
				if m.hideInput(f) {
					label += " · hidden"
				} else if f.stringList() {
					label += " · JSON list"
				} else if f.complex() {
					label += " · JSON"
				}
			}
			line(accent.Render(" " + clean(label)))
			foot = m.box.View()
			hint = "Enter Apply   Esc Discard   Ctrl+C Cancel"
			if m.mode == input && strings.HasSuffix(f.path, "authorized-keys[]") {
				hint = "Ctrl+O Import key   Enter Apply   Esc Discard"
			}
			if m.canReveal() {
				hint = "F4 Reveal   Enter Apply   Esc Discard"
				if m.loginPassword(f) {
					hint = "F6 New password   F4 Reveal   Enter Apply hash"
				} else if m.box.Value() == "" {
					if _, exists := m.values[f.key()]; exists {
						hint = "F4 Reveal saved value   Enter Keep   Esc Back"
					}
				}
			}
		default:
			if m.template == nil && m.loginPassword(m.current()) {
				line(accent.Render(" F6 New password   Ctrl+P Verify"))
			} else if m.section.network && m.section.extra != nil {
				label := "interface"
				if m.section.key() == "access-points" {
					label = "access point"
				}
				line(accent.Render(" a Add " + label + "   d Remove   Esc Back"))
			} else if m.section.typ == "array" {
				line(accent.Render(" a Add  c Copy  J/K Move  d Delete  0 Empty"))
			} else if len(m.stack) == 0 && len(m.root.branches) > 0 {
				line(accent.Render(" b Choose configuration type"))
			} else if len(m.rows) == 0 && m.query == "" {
				line(" a Add property · 0 Empty object · Esc Back")
			} else if len(m.rows) == 0 {
				line(" No matches. Esc clears the filter.")
			} else if m.section == m.root {
				if list := m.problems(); len(list) > 0 {
					line(warning.Render(fmt.Sprintf(" F5 · %d issues · %s", len(list), list[0])))
				} else {
					line(accent.Render(" Ready to review · press r"))
				}
			} else if m.section.storage && (m.section.key() == "layout" || m.section.key() == "storage") {
				line(warning.Render(" Installation can erase the target disk · verify the match"))
			} else if w < 70 && len(detail) > 2 {
				line(detail[2])
			} else {
				line(muted.Render(" * Required   ·   n Null   ·   e Raw JSON   ·   a Add"))
			}
		}
	}
	line(muted.Render(strings.Repeat("─", w)))
	if m.mode == review && w < 54 && len(m.problems()) == 0 {
		foot = strings.Split(foot, "   Esc")[0] + "   Esc Edit"
		hint = "F3 Changes  ↑↓ Scroll"
		if !m.opts.DryRun && (m.opts.envelope.ubuntu != nil || m.opts.envelope.exclusive) {
			hint += "  Ctrl+A Save as"
		}
	}
	line(" " + foot)
	if m.message != "" {
		line(warning.Render(" " + clean(m.message)))
	} else {
		line(muted.Render(" " + hint))
	}
	return strings.Join(lines, "\n")
}
