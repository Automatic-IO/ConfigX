package config

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

var setupLabels = map[string]string{
	"@media": "Installation media (optional ISO)", "@review": "Review and save",
	"identity": "Identity and login", "locale": "Language and locale", "keyboard": "Keyboard layout and variant",
	"source": "Installation source", "storage": "Storage and partitioning", "network": "Network interfaces",
	"ssh": "SSH and remote access", "packages": "Software packages", "user-data": "First boot · cloud-init",
	"write_files": "Create files", "users": "User accounts", "runcmd": "Run commands on first boot",
	"shutdown": "After installation", "timezone": "Time zone",
}

func (m *editor) startFinder(guide bool) tea.Cmd {
	m.guide = guide
	m.paths = nil
	m.pathIndex = 0
	seen := map[string]bool{}
	var visit func(*field)
	visit = func(f *field) {
		if f == nil {
			return
		}
		children := slices.Clone(f.children)
		m.opts.envelope.sortFields(f, children)
		for _, c := range children {
			if c.path == "version" && guide {
				continue
			}
			if !seen[c.path] {
				m.paths = append(m.paths, c.path)
				seen[c.path] = true
			}
			if !guide {
				visit(c)
			}
		}
		if !guide {
			visit(f.item)
			visit(f.extra)
			visit(f.wrapped)
			for _, alt := range f.branches {
				visit(alt)
			}
			visit(f.then)
			visit(f.otherwise)
		}
	}
	visit(m.root)
	if guide && m.opts.envelope.ubuntu != nil {
		if !m.opts.envelope.cloudRoot {
			m.paths = append([]string{"@media"}, m.paths...)
		}
		m.paths = append(m.paths, "@review")
	}
	return m.startBox(finder, "", false)
}

func (m *editor) results() []string {
	var out []string
	q := strings.ToLower(m.box.Value())
	for _, path := range m.paths {
		if strings.Contains(strings.ToLower(path+" "+setupLabels[path]), q) {
			out = append(out, path)
		}
	}
	return out
}

func (m *editor) resizeArea() {
	m.area.SetWidth(max(10, m.width-5))
	m.area.SetHeight(max(2, m.height-6))
}
func (m *editor) startArea() tea.Cmd {
	f := m.current()
	if m.mode == input {
		f = m.pending
	}
	if f == nil || f.secret || f.unknown || f.typ != "string" || f.schema.ReadOnly || f.schema.Enum != nil || f.schema.Const != nil {
		m.message = "Select editable text for multiline input"
		return nil
	}
	if m.hideInput(f) && !strings.HasSuffix(f.path, ".content") && !strings.HasSuffix(f.path, "commands[]") && !strings.HasSuffix(f.path, "cmd[]") && !strings.HasSuffix(f.path, "debconf-selections") {
		m.message = "Multiline editing unavailable for hidden fields"
		return nil
	}
	m.area = textarea.New()
	m.area.MaxHeight = 0
	m.resizeArea()
	value, _ := m.values[f.key()].(string)
	if m.hideInput(f) {
		value = ""
	} else if m.mode == input {
		value = m.box.Value()
	}
	m.area.SetValue(value)
	if m.area.Value() != value {
		m.message = "Text cannot be loaded without changes"
		return nil
	}
	m.mode = multiline
	m.pending = f
	return m.area.Focus()
}
func (m *editor) updateArea(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	m.area, cmd = m.area.Update(msg)
	return cmd
}

func (m *editor) toolKey(key tea.KeyMsg) tea.Cmd {
	k := key.String()
	if k == "esc" {
		previous := m.mode
		m.closeInput()
		m.area = textarea.Model{}
		if previous == savePath {
			m.mode = review
		}
		return nil
	}
	switch m.mode {
	case helpPanel:
		switch k {
		case "f1", "?":
			m.mode = browse
		case "up":
			m.scroll = max(0, m.scroll-1)
		case "down":
			m.scroll++
		}
		return nil
	case multiline:
		if k == "ctrl+s" {
			if m.area.Value() == "" && m.hideInput(m.pending) {
				m.message = "Esc keeps the existing value"
				return nil
			}
			m.apply(m.pending, m.area.Value())
			if m.mode == browse {
				m.area = textarea.Model{}
			}
			return nil
		}
		return m.updateArea(key)
	case finder:
		rows := m.results()
		switch k {
		case "down":
			m.pathIndex = min(m.pathIndex+1, max(0, len(rows)-1))
			return nil
		case "up":
			m.pathIndex = max(0, m.pathIndex-1)
			return nil
		case "enter":
			if len(rows) > 0 {
				path := rows[m.pathIndex]
				m.closeInput()
				if m.guide && path == "@media" {
					return m.startBox(isoPath, "", false)
				}
				if m.guide && path == "@review" {
					return m.handle(tea.KeyMsg{Type: tea.KeyCtrlS})
				}
				// Stop at the containing list, map or choice until the user picks an item.
				target, _, _ := strings.Cut(path, "[]")
				target, _, _ = strings.Cut(target, ".*")
				m.jump(strings.Split(target, "."))
				if m.current() != nil && m.current().path != path {
					m.message = "Select an item or branch for " + path
				}
				if m.guide && m.current() != nil && m.current().path == path {
					return m.begin(m.current())
				}
			}
			return nil
		default:
			m.pathIndex = 0
		}
	case isoPath, savePath, keyPath:
		path := m.box.Value()
		if k == "tab" {
			complete, msg := CompletePath(path)
			m.message = msg
			if complete != path {
				m.box.SetValue(complete)
				m.box.CursorEnd()
			}
			return nil
		}
		if k == "enter" && path != "" {
			if m.mode == keyPath {
				info, err := os.Stat(path)
				if err != nil || !info.Mode().IsRegular() || info.Size() > 65536 {
					m.message = "Select a public key file"
					return nil
				}
				b, err := os.ReadFile(path)
				if err != nil || !validKey(string(b)) {
					m.message = "Expected one SSH public key"
					return nil
				}
				m.apply(m.pending, strings.TrimSpace(string(b)))
				return nil
			}
			if m.mode == isoPath {
				if err := m.opts.envelope.target(path, m.opts.envelope.release); err != nil {
					m.message = clean(err.Error())
					return nil
				}
				m.invalidate()
				m.closeInput()
				m.message = "ISO loaded · choose source.id"
			} else {
				if _, err := os.Lstat(path); !os.IsNotExist(err) {
					m.message = "Choose a new file name"
					return nil
				}
				m.opts.Output = path
				m.closeInput()
				m.mode = review
			}
			return nil
		}
	}
	var cmd tea.Cmd
	m.box, cmd = m.box.Update(key)
	return cmd
}

func (m *editor) toolView(w int) string {
	var rows []string
	h := max(2, m.height-6)
	switch m.mode {
	case helpPanel:
		rows = append(rows, "Field help", "")
		rows = append(rows, m.detail(m.current(), w)...)
		rows = append(rows, "", "Ctrl+F  Find a field anywhere", "F8  Setup checklist · Enter opens a section", "F9  Load an Ubuntu ISO · Tab completes paths", "F10  Save as template · choose fields to customize", "F6  Create password at identity.password or users[].passwd", "Ctrl+P  Verify a login password on the selected field", "Ctrl+O  Import an SSH public key while entering a key", "F7  Multiline text · Ctrl+S applies", "F2  YAML preview · c  Select and copy in preview", "F3  Changes · F4  Reveal", "F5  Find and repair issues", "a  Add · d  Delete · u/U  Undo/redo", "r  Review · s  Save · d  Save incomplete draft", "Ctrl+A  Save as a new file from Ubuntu review")
		m.scroll = min(m.scroll, max(0, len(rows)-h))
		rows = rows[m.scroll:min(len(rows), m.scroll+h)]
	case multiline:
		label := "Multiline · " + clean(m.pending.path)
		if m.hideInput(m.pending) {
			label += " · Visible replacement · saved text hidden"
		}
		return accent.Render(ansi.Truncate(label, w, "…")) + "\n" + m.area.View() + "\n" + m.message + "\nCtrl+S Apply   Esc Discard"
	case envPath, isoPath, savePath, keyPath:
		title := "Ubuntu ISO file"
		if m.mode == envPath {
			title = "Load an environment file"
		}
		if m.mode == keyPath {
			title = "Import SSH public key file"
		}
		if m.mode == savePath {
			title = "Save as a new file"
		}
		rows = []string{title, m.box.View(), "Tab Complete path   Enter Select", m.message}
	case finder:
		title := "Find a field"
		if m.guide {
			title = "Setup · ✓ configured · – unset"
		}
		matches := m.results()
		rows = []string{accent.Render(title), m.box.View()}
		start := max(0, min(m.pathIndex-h/2, len(matches)-h))
		for i := start; i < min(start+h, len(matches)); i++ {
			path := matches[i]
			label := path
			if m.guide {
				if name := setupLabels[path]; name != "" && m.opts.envelope.cloud != nil {
					label = name
				}
				prefix := "– "
				if _, ok := m.data[path]; ok {
					prefix = "✓ "
				}
				if path == "@media" {
					if m.opts.envelope.label != "" {
						prefix = "✓ "
						label += " · " + m.opts.envelope.label
					}
				}
				if path == "@review" {
					prefix = "→ "
				}
				for _, issue := range m.problems() {
					if len(issue.path) > 0 && issue.path[0] == path {
						prefix = "! "
						break
					}
				}
				label = prefix + label
			}
			if i == m.pathIndex {
				label = active.Render("▸ " + label)
			} else {
				label = "  " + label
			}
			rows = append(rows, label)
		}
		rows = append(rows, fmt.Sprintf("%d results · ↑↓ Select · Enter Open", len(matches)))
	}
	rows = append(rows, "Esc Back")
	for i, s := range rows {
		rows[i] = ansi.Truncate(s, w, "…")
	}
	return strings.Join(rows, "\n")
}

// CompletePath offers filesystem hints without touching any selected file.
func CompletePath(input string) (string, string) {
	dir, base := filepath.Split(input)
	entries, err := os.ReadDir(filepath.Clean(dir))
	if err != nil {
		return input, "Cannot read directory"
	}
	var matches []string
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, base) || clean(name) != name || base == "" && strings.HasPrefix(name, ".") {
			continue
		}
		if entry.IsDir() {
			name += "/"
		}
		matches = append(matches, name)
	}
	if len(matches) == 0 {
		return input, "No matching files"
	}
	if len(matches) == 1 {
		return dir + matches[0], ""
	}
	prefix := matches[0]
	for _, name := range matches[1:] {
		for !strings.HasPrefix(name, prefix) {
			_, n := utf8.DecodeLastRuneInString(prefix)
			prefix = prefix[:len(prefix)-n]
		}
	}
	return dir + prefix, strings.Join(matches[:min(8, len(matches))], "   ")
}
