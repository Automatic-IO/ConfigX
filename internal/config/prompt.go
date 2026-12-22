package config

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/Automatic-IO/ConfigX/profiles"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"
)

type panel int

const (
	browse panel = iota
	passwordNew
	passwordConfirm
	passwordVerify
	helpPanel
	finder
	multiline
	isoPath
	savePath
	envPath
	keyPath
	input
	options
	search
	review
	newKey
	problems
	changes
	branches
)

type page struct {
	section *field
	values  object
	rows    []*field
	cursor  int
	query   string
}

type editor struct {
	template, suspended          *templateForm
	area                         textarea.Model
	guide                        bool
	paths                        []string
	pathIndex                    int
	firstPassword                string
	changeColumn                 int
	changeRows                   []string
	changeScroll                 int
	previousMode                 panel
	findings                     issues
	problemIndex                 int
	returnMode                   panel
	root                         *field
	data                         object
	opts                         Options
	profile                      *profiles.Profile
	undo, redo                   []snapshot
	pending                      *field
	optionSearch                 string
	suggestions                  map[string]string
	previewFull, previewFocus    bool
	previewCopy                  bool
	previewOffset, previewColumn int
	yamlLines                    []string

	page
	stack                         []page
	mode                          panel
	box                           textinput.Model
	choices                       []any
	choice, scroll, width, height int
	message                       string
	visible                       []string
	reveal                        bool
	revealID                      uint64
	saved, draft                  bool
}

var ErrCancelled = errors.New("cancelled, no file written")

func edit(root *field, data object, o *Options) error {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stderr.Fd())) {
		if o.template != nil && o.template.Edit || o.Input != "" && o.Input == o.Output {
			return errors.New("editing needs a terminal · use configx validate config FILE to check a file without editing")
		}
		return errors.New("interactive editor needs a terminal (use --non-interactive)")
	}
	m := newEditor(root, data, *o)
	if o.template != nil {
		if err := m.startTemplate(*o.template); err != nil {
			return err
		}
	}
	_, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion(), tea.WithOutput(os.Stderr)).Run()
	if err != nil {
		return err
	}
	if m.draft {
		return m.opts.envelope.saveDraft(o.Output, m.data)
	}
	if !m.saved {
		return ErrCancelled
	}
	o.asTemplate = m.opts.asTemplate
	o.Output = m.opts.Output
	o.envelope = m.opts.envelope
	final := maps.Clone(m.data)
	clear(data)
	maps.Copy(data, final)
	return nil
}

func newEditor(root *field, data object, o Options) *editor {
	m := &editor{root: root, data: data, opts: o, profile: profileFor(root), width: 80, height: 24}
	m.visible = m.profile.Visible
	if o.envelope.cloudRoot && o.envelope.ubuntu != nil {
		// Apply the installer policy to the embedded form without changing the
		// shared cloud-init profile or the privacy of target user-data.
		ubuntu := profileFor(&field{schema: o.envelope.ubuntu})
		profile := *m.profile
		profile.Private = slices.DeleteFunc(slices.Clone(profile.Private), func(path string) bool { return path == "autoinstall" })
		for _, path := range ubuntu.Private {
			profile.Private = append(profile.Private, "autoinstall."+path)
		}
		m.profile = &profile
		m.visible = slices.Clone(m.visible)
		for _, path := range ubuntu.Visible {
			m.visible = append(m.visible, "autoinstall."+path)
		}
	}
	m.opts.envelope.setOrder(m.profile)
	m.open(root, data)
	if len(root.branches) > 0 {
		m.begin(root)
	}
	return m
}

func (m *editor) Init() tea.Cmd { return nil }

func (f *field) key() string {
	if f.name != "" {
		return f.name
	}
	return f.path[strings.LastIndex(f.path, ".")+1:]
}

func (m *editor) open(f *field, values object) {
	m.page = page{section: f, values: values}
	m.filter("")
}

func (m *editor) filter(q string) {
	m.query = q
	m.rows = nil
	m.cursor = 0
	for _, f := range m.page.fields() {
		if strings.Contains(strings.ToLower(f.key()+" "+f.schema.Title), strings.ToLower(q)) {
			m.rows = append(m.rows, f)
		}
	}
	m.opts.envelope.sortFields(m.section, m.rows)
	if m.opts.Missing {
		for i, f := range m.rows {
			if _, ok := m.values[f.key()]; !ok && f.required {
				m.cursor = i
				break
			}
		}
	}
}

func (m *editor) current() *field {
	if len(m.rows) == 0 {
		return nil
	}
	return m.rows[m.cursor]
}

func (m *editor) startBox(mode panel, value string, secret bool) tea.Cmd {
	m.mode = mode
	m.box = textinput.New()
	m.box.Width = m.inputWidth()
	if secret {
		m.box.EchoMode = textinput.EchoPassword
	}
	m.box.SetValue(value)
	return m.box.Focus()
}

func (m *editor) begin(f *field) tea.Cmd {
	if f.unknown {
		m.message = "Unknown property · press d to remove it"
		return nil
	}
	if f.schema.ReadOnly {
		m.message = "This field is read-only."
		return nil
	}
	if fixed, ok := m.profile.Fixed[f.path]; ok {
		if f.schema.Validate(m.values[f.key()]) != nil {
			m.set(f.key(), fixed)
			m.message = fmt.Sprintf("Restored %s %v.", f.path, fixed)
		} else {
			m.message = "This field is fixed by the profile."
		}
		return nil
	}
	if alternatives := f.alternatives(); len(alternatives) > 0 {
		m.pending = f
		m.mode = branches
		m.suggestions = nil
		m.choices = nil
		m.choice = 0
		m.optionSearch = ""
		matched := false
		v, ok := m.values[f.key()]
		if f == m.root {
			v, ok = m.data, true
		}
		for i, sub := range alternatives {
			m.choices = append(m.choices, m.branchLabel(f, i, sub))
			if ok && !matched && sub.schema.Validate(v) == nil && sub.accepts(v) {
				m.choice = i
				matched = true
			}
		}
		return nil
	}
	return m.beginTyped(f)
}

func (f *field) accepts(v any) bool {
	switch v.(type) {
	case object:
		return f.typ == "object"
	case []any:
		return f.typ == "array"
	case bool:
		return f.typ == "boolean"
	case string:
		return f.typ == "string"
	case nil:
		return f.typ == "null"
	default:
		return f.typ == "integer" || f.typ == "number"
	}
}

func (m *editor) beginTyped(f *field) tea.Cmd {
	v, exists := m.values[f.key()]
	if _, ordered := v.([]any); ordered && f.storage && f.key() == "match" && f.typ == "object" {
		f = orderedMatches(f)
	}
	m.pending = f
	if (f.storage || f.network) && exists && !f.accepts(v) && f.complex() {
		m.message = "Custom format · e replaces the value as JSON · d removes it"
		return nil
	}
	if f.schema.Const != nil {
		m.apply(f, *f.schema.Const)
		return nil
	}
	if f.typ == "null" {
		m.apply(f, nil)
		return nil
	}
	if f.typ == "object" || f.typ == "array" {
		var values object
		if f.typ == "array" {
			items, _ := v.([]any)
			values = entries(items)
		} else {
			values, _ = v.(object)
			if values == nil {
				values = object{}
				if err := f.populate(values, Options{}, nil, nil); err != nil {
					m.message = err.Error()
					return nil
				}
			}
		}
		m.pending = nil
		m.stack = append(m.stack, m.page)
		m.open(f, values)
		return nil
	}
	m.suggestions = nil
	m.choices = nil
	if !f.secret {
		if f.schema.Enum != nil {
			m.choices = f.schema.Enum.Values
		} else if choices := m.suggestionsFor(f); len(choices) > 0 {
			m.suggestions = choices
			for _, code := range slices.Sorted(maps.Keys(m.suggestions)) {
				m.choices = append(m.choices, code)
			}
			if current, ok := v.(string); ok {
				if _, known := m.suggestions[current]; !known {
					m.choices = append(m.choices, current)
				}
			}
		} else if f.typ == "boolean" {
			m.choices = []any{true, false}
			if f.nullable {
				m.choices = append(m.choices, nil)
			}
		}
	}
	if len(m.choices) > 0 {
		m.mode = options
		m.choice = 0
		m.optionSearch = ""
		if !exists && isSourceID(f) && m.opts.envelope.defaultSource != "" {
			v, exists = m.opts.envelope.defaultSource, true
		}
		for i, c := range m.choices {
			if exists && fmt.Sprint(c) == fmt.Sprint(v) {
				m.choice = i
			}
		}
		return nil
	}
	return m.raw(f)
}

func (m *editor) hideInput(f *field) bool {
	if (f.network && !f.complex()) || m.visibleField(f) || m.editableDetail(f) {
		return f.secret
	}
	return f.secret || m.profile.PrivatePath(f.path) || f.containsSecret()
}

func (m *editor) raw(f *field) tea.Cmd {
	m.pending = f
	v, exists := m.values[f.key()]
	initial := m.inlinePreview(f, v)
	hidden := m.hideInput(f)
	if exists && !hidden && !f.complex() && v != nil && f.accepts(v) {
		initial = fmt.Sprint(v)
	}
	return m.startBox(input, initial, hidden)
}

func (f *field) complex() bool    { return f.typ == "JSON" || f.typ == "array" || f.typ == "object" }
func (f *field) stringList() bool { return f.typ == "array" && f.item != nil && f.item.typ == "string" }

func (m *editor) apply(f *field, v any) {
	if err := m.profile.Check(f.path, v); err != nil {
		m.message = err.Error()
		return
	}
	if list := schemaIssues(f.schema, v); len(list) > 0 {
		m.message = f.path + ": " + list[0].reason
		return
	}
	pos := m.cursor
	if m.template != nil {
		m.template.edited[f.key()] = true
		m.template.sources[f.key()] = "Manual"
		m.template.answers[f.key()] = v
		m.template.render()
		m.invalidate()
		m.closeInput()
		m.cursor = min(m.cursor+1, len(m.rows)-1)
		m.focusUnanswered()
		return
	}
	if f.storage && f.key() == "type" && m.values["id"] == nil && strings.HasSuffix(m.section.path, "storage.config[]") {
		kind, _ := v.(string)
		values := maps.Clone(m.values)
		values["id"] = m.suggestedID(kind)
		values["type"] = v
		m.commit(values)
	} else {
		m.set(f.key(), v)
	}
	m.closeInput()
	m.cursor = max(0, min(pos+1, len(m.rows)-1))
	if m.section.typ == "array" {
		if i, err := strconv.Atoi(f.key()); err == nil && i < len(m.rows) {
			m.cursor = i
		}
	}
}

func (m *editor) closeInput() {
	m.firstPassword = ""
	m.reveal = false
	m.mode = browse
	m.box = textinput.Model{}
	m.pending = nil
	m.optionSearch = ""
}

func (m *editor) back() {
	if len(m.stack) == 0 {
		return
	}
	m.page = m.stack[len(m.stack)-1]
	m.stack = m.stack[:len(m.stack)-1]
	pos := m.cursor
	m.filter(m.query)
	m.cursor = min(pos, max(0, len(m.rows)-1))
}

func (m *editor) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch key := msg.(type) {
	case concealMsg:
		if uint64(key) == m.revealID {
			m.reveal = false
		}
	case tea.MouseMsg:
		m.previewMouse(key)
	case tea.WindowSizeMsg:
		pinned := m.mode == changes && m.changeScroll > 0 && m.changeScroll+m.capacity() >= len(m.changeRows)
		m.width, m.height = key.Width, key.Height
		if pinned {
			m.changeScroll = max(0, len(m.changeRows)-m.capacity())
		}
		if m.mode == multiline {
			m.resizeArea()
		}
		m.box.Width = m.inputWidth()
		m.clampPreview()
		m.previewColumn = 0
	case tea.KeyMsg:
		if key.Type == tea.KeyCtrlC {
			return m, tea.Quit
		}
		m.message = ""
		return m, m.handle(key)
	default:
		if m.mode == multiline {
			return m, m.updateArea(msg)
		}
		if m.mode == input || m.mode == search || m.mode == newKey {
			var cmd tea.Cmd
			m.box, cmd = m.box.Update(msg)
			return m, cmd
		}
	}
	return m, nil
}

func (m *editor) handle(key tea.KeyMsg) tea.Cmd {
	k := key.String()
	if m.mode >= passwordNew && m.mode <= passwordVerify {
		return m.passwordKey(key)
	}
	if k == "ctrl+p" && m.mode == browse && m.template == nil && !m.previewFocus && !m.previewFull && m.loginPassword(m.current()) {
		return m.verifyLoginPassword(m.current())
	}
	if k == "f6" && (m.template == nil || !m.template.create) && !m.previewFocus && !m.previewFull && (m.mode == input || m.mode == browse) && m.loginPassword(m.current()) {
		m.pending = m.current()
		m.reveal = false
		return m.startBox(passwordNew, "", true)
	}
	if m.reveal {
		m.reveal = false
		if key.Type == tea.KeyF4 || k == "esc" {
			return nil
		}
	}
	if key.Type == tea.KeyF4 && (m.template == nil || !m.template.create) && m.canReveal() {
		return m.revealField()
	}
	if m.template != nil && !m.previewFocus && !m.previewFull && k != "f2" {
		if handled, cmd := m.templateKey(key); handled {
			return cmd
		}
	}
	if m.mode >= helpPanel && m.mode <= keyPath {
		return m.toolKey(key)
	}
	if !m.previewFocus && !m.previewFull {
		if m.mode == review && k == "ctrl+a" && !m.opts.DryRun && (m.opts.envelope.ubuntu != nil || m.opts.envelope.exclusive) {
			return m.startBox(savePath, m.opts.Output, false)
		}
		if m.mode == browse {
			switch k {
			case "f10":
				if m.opts.template == nil && !m.opts.DryRun {
					if err := m.startTemplate(TemplateOptions{Create: true}); err != nil {
						m.message = err.Error()
					} else {
						m.opts.Output = templateDestination(m.opts.Output, true)
					}
				}
				return nil
			case "f1", "?":
				m.mode = helpPanel
				m.scroll = 0
				return nil
			case "ctrl+f", "f8":
				if k == "f8" && m.suspended != nil {
					if err := m.resumeTemplate(); err != nil {
						m.message = err.Error()
					}
					return nil
				}
				return m.startFinder(k == "f8")
			case "f9":
				if m.opts.envelope.ubuntu != nil {
					return m.startBox(isoPath, "", false)
				}
			}
		}
		if k == "ctrl+o" && m.mode == input && (strings.HasSuffix(m.pending.path, "ssh.authorized-keys[]") || strings.HasSuffix(m.pending.path, "ssh_authorized_keys[]")) {
			return m.startBox(keyPath, "", false)
		}
		if k == "f7" && (m.mode == input || m.mode == browse) {
			return m.startArea()
		}
	}
	if m.previewCopy {
		switch k {
		case "esc", "c", "tab", "shift+tab", "f2":
			m.previewCopy = false
			return tea.EnableMouseCellMotion
		}
		m.previewKey(k)
		return nil
	}
	if k == "f2" {
		m.previewFull = !m.previewFull
		m.previewFocus = false
		return nil
	}
	if m.previewFull || m.previewFocus {
		if k == "c" {
			m.previewCopy = true
			m.previewColumn = 0
			return tea.DisableMouse
		}
		m.previewKey(k)
		return nil
	}
	if m.mode == changes {
		m.changeKey(k)
		return nil
	}
	if k == "f3" && (m.mode == browse || m.mode == review) {
		m.previousMode = m.mode
		m.mode = changes
		m.changeColumn = 0
		m.changeRows = m.diff()
		m.changeScroll = 0
		return nil
	}
	if m.mode == problems {
		m.problemKey(k)
		return nil
	}
	if k == "f5" {
		m.showProblems()
		return nil
	}
	if k == "esc" {
		if m.mode != browse {
			m.closeInput()
			return nil
		}
		if m.query != "" {
			m.filter("")
		} else {
			m.back()
		}
		return nil
	}
	switch m.mode {
	case review:
		switch k {
		case "up", "k":
			m.scroll = max(0, m.scroll-1)
		case "down", "j":
			m.scroll = min(m.scroll+1, max(0, len(m.reviewRows())-m.capacity()))
		case "d":
			if !m.opts.DryRun && len(m.problems()) > 0 {
				m.draft = true
				return tea.Quit
			}
		case "s":
			if m.opts.envelope.exclusive && !m.opts.DryRun {
				if _, err := os.Lstat(m.opts.Output); !os.IsNotExist(err) {
					return m.startBox(savePath, m.opts.Output, false)
				}
			}
			if len(m.problems()) > 0 {
				m.message = "Incomplete · F5 shows all issues"
				return nil
			}
			m.saved = true
			return tea.Quit
		}
	case input, search, newKey:
		if k != "enter" {
			var cmd tea.Cmd
			m.box, cmd = m.box.Update(key)
			return cmd
		}
		text := m.box.Value()
		if m.mode == newKey {
			return m.addKey(text)
		}
		if m.mode == search {
			m.filter(text)
			m.closeInput()
			return nil
		}
		f := m.pending
		if text == "" {
			if _, exists := m.values[f.key()]; f.required && !exists {
				m.message = "A value is required. Esc goes back."
				return nil
			}
			m.closeInput()
			return nil
		}
		v, err := f.parse(text)
		if err != nil {
			m.message = err.Error()
			return nil
		}
		m.apply(f, v)
	case options, branches:
		if m.suggestions != nil {
			switch k {
			case "ctrl+e":
				if m.optionSearch != "" {
					return m.startBox(input, m.optionSearch, false)
				}
				return m.raw(m.pending)
			case " ":
				return m.filterChoices(" ")
			}
		}
		matches := m.matches()
		pos := slices.Index(matches, m.choice)
		switch k {
		case "down", "right", "tab", "up", "left", "shift+tab":
			if len(matches) > 0 {
				delta := 1
				if k == "up" || k == "left" || k == "shift+tab" {
					delta = -1
				}
				m.choice = matches[(pos+len(matches)+delta)%len(matches)]
			}
		case "enter", " ":
			if pos < 0 {
				m.message = "No match · Backspace to revise"
				return nil
			}
			if m.mode == branches {
				return m.chooseBranch(m.pending, m.choice)
			}
			m.apply(m.pending, m.choices[m.choice])
		default:
			if k == "backspace" {
				if r := []rune(m.optionSearch); len(r) > 0 {
					m.optionSearch = string(r[:len(r)-1])
				}
			} else if key.Type == tea.KeyRunes {
				return m.filterChoices(string(key.Runes))
			}
			return m.filterChoices("")
		}
	case browse:
		f := m.current()
		switch k {
		case "o":
			if f != nil && f.storage && f.key() == "match" && f.typ == "object" {
				if rule, ok := m.values[f.key()].(object); ok {
					m.set(f.key(), []any{rule})
				}
				return m.beginTyped(orderedMatches(f))
			}
		case "b":
			if len(m.stack) == 0 && len(m.root.branches) > 0 {
				return m.begin(m.root)
			}
		case "q":
			return tea.Quit
		case "left", "backspace":
			m.back()
		case "/":
			return m.startBox(search, m.query, false)
		case "u", "ctrl+z":
			m.restore(&m.undo, &m.redo)
		case "U", "ctrl+y":
			m.restore(&m.redo, &m.undo)
		case "r", "ctrl+s":
			for len(m.stack) > 0 {
				m.back()
			}
			m.mode = review
			m.scroll = 0
		case "tab":
			if m.width >= splitWidth && !m.section.storage && !m.section.network {
				m.previewFocus = true
			} else {
				m.previewFull = true
			}
		case "up", "k", "shift+tab":
			m.cursor = max(0, m.cursor-1)
		case "down", "j":
			m.cursor = max(0, min(m.cursor+1, len(m.rows)-1))
		case "pgdown", "end":
			m.cursor = max(0, len(m.rows)-1)
		case "pgup", "home":
			m.cursor = 0
		case "enter", "right", " ":
			if k == " " && f != nil && f.typ == "boolean" && !f.schema.ReadOnly {
				value, _ := m.values[f.key()].(bool)
				m.apply(f, !value)
				return nil
			}
			if f != nil {
				return m.begin(f)
			}
			if len(m.rows) == 0 && m.query == "" {
				return m.add()
			}
		case "e":
			if f != nil && !f.unknown && f.complex() && !f.schema.ReadOnly && (len(f.children) == 0 || f.rawEditable) {
				return m.raw(f)
			}
		case "n":
			if f != nil && f.nullable && !f.schema.ReadOnly {
				m.apply(f, nil)
			}
		case "d", "delete":
			m.remove(f)
		case "a":
			return m.add()
		case "c", "J", "K":
			m.arrange(k)
		case "0":
			if len(m.stack) > 0 && len(m.values) == 0 {
				m.commit(object{})
				m.message = "Empty collection applied"
			}
		}
	}
	return nil
}

func (m *editor) filterChoices(text string) tea.Cmd {
	m.optionSearch += text
	if filtered := m.matches(); len(filtered) > 0 {
		m.choice = filtered[0]
	}
	return nil
}

func isSourceID(f *field) bool {
	return f != nil && strings.TrimPrefix(f.path, "autoinstall.") == "source.id"
}

func (m *editor) choiceLabel(i int) string {
	value := fmt.Sprint(m.choices[i])
	if m.pending != nil && m.pending.network && (m.pending.key() == "dhcp4" || m.pending.key() == "dhcp6") {
		if value == "true" {
			return "On   · automatic addressing"
		}
		return "Off  · configure addresses manually"
	}
	if m.pending != nil && m.pending.storage {
		if label := m.pending.storageChoice(value); label != "" {
			return value + "  ·  " + label
		}
	}
	if label := m.suggestions[value]; label != "" {
		if isSourceID(m.pending) {
			return label + "  ·  " + value
		}
		return value + "  ·  " + label
	}
	return value
}

func (m *editor) matches() []int {
	var matches []int
	q := strings.ToLower(m.optionSearch)
	var secondary []int
	for i := range m.choices {
		label := strings.ToLower(m.choiceLabel(i))
		if (m.suggestions != nil || m.pending != nil && m.pending.storage) && !strings.HasPrefix(label, q) && strings.Contains(label, q) {
			secondary = append(secondary, i)
		} else if strings.Contains(label, q) {
			matches = append(matches, i)
		}
	}
	return append(matches, secondary...)
}
func (m *editor) inputWidth() int {
	w := m.width - 2
	if m.width >= splitWidth && !m.section.storage && !m.section.network {
		w = w * 62 / 100
	}
	return max(8, w-8)
}
