package config

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Keep the normal scalar widgets and preview navigation. The template list
// itself only accepts operations on its inputs, never structural edits.
func (m *editor) templateKey(key tea.KeyMsg) (bool, tea.Cmd) {
	t, k := m.template, key.String()
	if m.mode == envPath {
		if k == "esc" {
			m.closeInput()
			return true, nil
		}
		if k == "tab" {
			path, msg := CompletePath(m.box.Value())
			m.box.SetValue(path)
			m.box.CursorEnd()
			m.message = msg
			return true, nil
		}
		if k == "enter" {
			opts := m.opts
			opts.EnvFile = m.box.Value()
			opts.NoEnvFile = false
			if opts.EnvFile == "" {
				return true, nil
			}
			if err := opts.loadEnvFile(); err != nil {
				m.message = clean(err.Error())
				return true, nil
			}
			if err := t.bind(opts); err != nil {
				m.message = clean(err.Error())
				return true, nil
			}
			m.opts = opts
			t.render()
			m.invalidate()
			m.closeInput()
			m.focusUnanswered()
			m.message = "Loaded environment file · manual answers preserved"
			if len(t.unused) > 0 {
				m.message = "Unused .env entries: " + strings.Join(t.unused, ", ")
			}
			return true, nil
		}
		var cmd tea.Cmd
		m.box, cmd = m.box.Update(key)
		return true, cmd
	}
	if m.mode == savePath {
		if k == "esc" {
			m.closeInput()
			if !t.create {
				m.mode = review
			}
			return true, nil
		}
		cmd := m.toolKey(key)
		if m.mode == review && t.create {
			m.saved, m.opts.asTemplate = true, true
			return true, tea.Quit
		}
		return true, cmd
	}
	if m.mode == review {
		switch k {
		case "ctrl+a":
			if m.opts.DryRun {
				return true, nil
			}
			return true, m.startBox(savePath, m.opts.Output, false)
		case "esc", "s", "up", "down", "j", "k", "f3":
			return false, nil
		default:
			return true, nil
		}
	}
	if m.mode == input && t.create {
		switch k {
		case "esc":
			m.closeInput()
		case "enter":
			name := m.box.Value()
			if t.editing {
				v, err := templateExpression(m.pending, name)
				if err != nil {
					m.message = err.Error()
					return true, nil
				}
				t.answers[m.pending.key()] = v
			} else if !variableName.MatchString(name) {
				m.message = "Use letters, digits and underscores, starting with a letter or underscore"
				return true, nil
			}
			if !t.editing {
				t.answers[m.pending.key()] = name
			}
			t.render()
			m.invalidate()
			m.closeInput()
			m.cursor = min(len(m.rows)-1, m.cursor+1)
		default:
			var cmd tea.Cmd
			m.box, cmd = m.box.Update(key)
			return true, cmd
		}
		return true, nil
	}
	if m.mode == changes {
		return false, nil
	}
	if m.mode != browse {
		switch k {
		case "f1", "f3", "f5", "f7", "f8", "f9", "f10", "ctrl+f", "ctrl+o":
			return true, nil
		}
		return false, nil
	}
	f := m.current()
	switch k {
	case "esc":
		if t.original.opts.template == nil {
			w, h := m.width, m.height
			*m = *t.original
			m.Update(tea.WindowSizeMsg{Width: w, Height: h})
			return true, nil
		}
		return true, tea.Quit
	case "tab", "up", "down", "j", "k", "shift+tab", "home", "end", "pgdown", "pgup", "q":
		return false, nil
	case "f9":
		if !t.create {
			return true, m.startBox(envPath, m.opts.EnvFile, false)
		}
	case "enter", "right", " ":
		if t.editing {
			m.pending = f
			val := fmt.Sprint(t.answers[f.key()])
			hidden := m.hideInput(f)
			if hidden && !bareVariable(val) {
				val = ""
			}
			return true, m.startBox(input, val, hidden)
		}
		if t.create {
			name, ok := t.answers[f.key()].(string)
			if !ok {
				name = t.suggest(f)
			}
			if k == " " {
				if ok {
					delete(t.answers, f.key())
				} else {
					t.answers[f.key()] = name
				}
				t.render()
				m.invalidate()
				return true, nil
			}
			m.pending = f
			return true, m.startBox(input, name, false)
		}
		if m.loginPassword(f) && k != "right" {
			m.pending = f
			return true, m.startBox(passwordNew, "", true)
		}
		return true, m.beginTyped(f)
	case "ctrl+s", "r", "f5", "f8":
		if t.editing {
			if err := m.inspectTemplate(&DocumentInfo{}); err != nil {
				m.message = err.Error()
				return true, nil
			}
			if k == "f5" || k == "f8" {
				m.message = "Template structure checked"
				return true, nil
			}
			m.saved, m.opts.asTemplate = true, true
			return true, tea.Quit
		}
		if err := t.check(); err != nil {
			m.focusUnanswered()
			m.message = err.Error()
			return true, nil
		}
		if t.create {
			if k == "f5" || k == "f8" {
				m.message = "Variable names and credential bindings checked"
				return true, nil
			}
			return true, m.startBox(savePath, m.opts.Output, false)
		}
		if k == "f8" {
			m.suspended = t
			m.template = nil
			m.open(m.root, m.data)
			m.message = "Full editor · F8 returns to template inputs"
			return true, nil
		}
		if list := m.problems(); len(list) > 0 {
			m.message = list[0].String()
			return true, nil
		}
		if k == "f5" {
			m.message = "Schema and profile checks passed"
			return true, nil
		}
		m.mode = review
		m.scroll = 0
	}
	return true, nil
}

func (m *editor) templateView(w int) string {
	t := m.template
	title, unit := "Customize template", "answered"
	foot := "Enter Edit   Ctrl+S Review   F5 Check   F8 Full editor"
	hint := "F9 Load .env   Tab Preview   F2 YAML   Esc Cancel"
	if t.create {
		title, unit = "Save as template", "variable"
		foot = "Space Toggle   Enter Rename   Ctrl+S Save   Esc Back"
		hint = "Check fixed values and comments for secrets before sharing"
	}
	if t.editing {
		title, unit = "Edit template", "fields"
		foot = "Enter Edit expression   F5 Check   Ctrl+S Save"
		hint = "Use ${NAME}, ${NAME:-default} or a fixed value · Esc Cancel"
	}
	var lines []string
	line := func(text string) { lines = append(lines, ansi.Truncate(text, w, "…")) }
	if w < 60 {
		if t.editing {
			foot = "Enter Edit   F5 Check   Ctrl+S Save"
			hint = "Esc Cancel · ${NAME} or fixed value"
		} else if t.create {
			foot = "Space Toggle  Enter Rename  Ctrl+S Save"
			hint = "Esc Back · Check secrets before sharing"
		} else {
			foot = "Enter Edit  F5 Check  Ctrl+S Review"
			hint = "F8 Full  F9 Env  F2 YAML  Esc Cancel"
		}
	}
	line(accent.Render(" CONFIGX   " + title))
	destination := clean(m.opts.Output)
	if !t.create && m.opts.EnvFile != "" {
		destination = "Env " + clean(m.opts.EnvFile) + " · " + destination
	}
	line(" " + destination)
	line(muted.Render(strings.Repeat("─", w)))
	line(fmt.Sprintf(" %d of %d %s", len(t.answers), len(t.rows), unit))
	h := m.capacity()
	start := max(0, min(m.cursor-h/2, len(m.rows)-h))
	for i := range h {
		if start+i >= len(m.rows) {
			line("")
			continue
		}
		f := m.rows[start+i]
		v, ok := t.answers[f.key()]
		status := "required"
		if t.editing {
			status = clean(fmt.Sprint(v))
			if m.hideInput(f) && !bareVariable(fmt.Sprint(v)) {
				status = masked
			}
		} else if t.create {
			status = "fixed"
			if ok {
				status = "${" + v.(string) + "}"
			} else if f.secret {
				status = "credential!"
			}
		} else if ok {
			status = clean(fmt.Sprint(v))
			if m.hideInput(f) {
				status = masked
			}
		}
		status = ansi.Truncate(status, max(8, w/2), "…")
		if !t.create && ok {
			status = ansi.Truncate(status, max(6, w/2-12), "…") + fmt.Sprintf("  %-11s", t.sources[f.key()])
		}
		name := ansi.Truncate(clean(f.key()), max(5, w-ansi.StringWidth(status)-6), "…")
		row := name + strings.Repeat(" ", max(1, w-ansi.StringWidth(name)-ansi.StringWidth(status)-4)) + status
		if start+i == m.cursor {
			line(active.Render("▸ " + row))
		} else {
			line("  " + row)
		}
	}
	f := m.current()
	if m.mode == input {
		label := " " + clean(f.key())
		if t.editing {
			label = " Expression or fixed " + f.typ
			if f.secret {
				label = " Placeholder only · ${NAME}"
			}
		} else if t.create {
			label = " Variable name"
		} else if m.hideInput(f) {
			label += " · hidden"
		}
		line(accent.Render(label))
		foot = m.box.View()
		if t.editing && m.hideInput(f) && bareVariable(m.box.Value()) {
			foot = "> " + m.box.Value()
		}
		hint = "Enter Apply   Esc Cancel"
	} else {
		desc := f.schema.Description
		if s := m.profile.Hints[f.path]; s != "" {
			desc = s
		}
		if t.editing && f.secret {
			desc = "Enter to rename the credential placeholder"
		} else if m.loginPassword(f) && !t.create {
			desc = "Enter New password · → Paste hash"
		}
		line(muted.Render(" " + clean(f.path+" · "+desc)))
	}
	line(muted.Render(strings.Repeat("─", w)))
	line(" " + foot)
	if m.message != "" {
		line(warning.Render(" " + clean(m.message)))
	} else {
		line(muted.Render(" " + hint))
	}
	return strings.Join(lines, "\n")
}

func bareVariable(s string) bool {
	name, ok := strings.CutPrefix(s, "${")
	return ok && strings.HasSuffix(name, "}") && variableName.MatchString(strings.TrimSuffix(name, "}"))
}

func templateExpression(f *field, text string) (any, error) {
	parts, err := parseTemplate(text)
	if err != nil {
		return nil, err
	}
	for _, p := range parts {
		if p.name != "" {
			if f.secret && (p.fallback != nil || len(parts) != 1) {
				return nil, fmt.Errorf("Use a single credential placeholder without a default")
			}
			return text, nil
		}
	}
	if f.secret {
		return nil, fmt.Errorf("Enter a credential placeholder such as ${PASSWORD}")
	}
	value, err := f.parse(text)
	if err != nil || f.schema.Validate(value) != nil {
		return nil, fmt.Errorf("Expected a valid %s or placeholder", f.typ)
	}
	return value, nil
}
