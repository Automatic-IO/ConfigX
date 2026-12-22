package config

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	js "github.com/santhosh-tekuri/jsonschema/v6"
)

// The active page and its ancestors are immutable between commits. Edits
// replace the maps along one path. History shares unchanged subtrees.
type snapshot struct {
	page
	stack []page
	data  object
}

func (m *editor) snapshot() snapshot {
	snap := snapshot{m.page, slices.Clone(m.stack), m.data}
	// Array row descriptors are derived and can dominate large histories.
	snap.rows = nil
	for i := range snap.stack {
		snap.stack[i].rows = nil
	}
	return snap
}
func (m *editor) restore(from, to *[]snapshot) {
	if len(*from) == 0 {
		m.message = "No more changes"
		return
	}
	*to = append(*to, m.snapshot())
	state := (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	m.page, m.stack, m.data = state.page, state.stack, state.data
	pos := m.cursor
	m.filter(m.query)
	m.cursor = min(pos, max(0, len(m.rows)-1))
	m.mode = browse
	m.pending = nil
	m.invalidate()
}

func index(i int) string { return strconv.Itoa(i) }
func (p page) list() []any {
	items := make([]any, len(p.values))
	for i := range items {
		items[i] = p.values[index(i)]
	}
	return items
}
func entries(items []any) object {
	values := make(object, len(items))
	for i, v := range items {
		values[index(i)] = v
	}
	return values
}

func (m *editor) commit(values object) {
	m.undo = append(m.undo, m.snapshot())
	if len(m.undo) > 50 {
		m.undo = slices.Clone(m.undo[1:])
	}
	m.redo = nil
	m.values = values
	pos := m.cursor
	m.filter(m.query)
	m.cursor = min(pos, max(0, len(m.rows)-1))
	p := m.page
	for i := len(m.stack) - 1; i >= 0; i-- {
		parent := &m.stack[i]
		parent.values = maps.Clone(parent.values)
		if p.section.typ == "array" {
			parent.values[p.section.key()] = p.list()
		} else {
			parent.values[p.section.key()] = p.values
		}
		p = *parent
	}
	m.data = p.values
	m.invalidate()
}

func (m *editor) set(key string, v any) {
	values := maps.Clone(m.values)
	values[key] = v
	m.commit(values)
}

func (m *editor) remove(f *field) {
	if f == nil || f.required || f.schema.ReadOnly {
		return
	}
	if m.section.typ == "array" {
		i, _ := strconv.Atoi(f.key())
		m.commit(entries(slices.Delete(m.list(), i, i+1)))
	} else {
		values := maps.Clone(m.values)
		delete(values, f.key())
		m.commit(values)
	}
	m.message = "Removed " + f.path
}

func (m *editor) arrange(k string) {
	f := m.current()
	if f == nil || m.section.typ != "array" || m.query != "" {
		return
	}
	i := m.cursor
	items := m.list()
	if k == "c" {
		items = slices.Insert(items, i+1, items[i])
		i++
	} else {
		j := i - 1
		if k == "J" {
			j = i + 1
		}
		if j < 0 || j >= len(items) {
			return
		}
		items[i], items[j] = items[j], items[i]
		i = j
	}
	m.commit(entries(items))
	m.cursor = i
}

func genericField(path string) *field {
	return &field{path: path, typ: "JSON", schema: &js.Schema{}, allowExtra: true}
}

func (f *field) member(key string) *field {
	template := f.extra
	path := strings.TrimPrefix(f.path+"."+key, ".")
	if f.typ == "array" {
		template = f.item
		path = f.path + "[" + key + "]"
	}
	if template == nil {
		template = genericField(path)
	}
	copy := *template
	copy.name = key
	if key == "password" || key == "token" {
		copy.secret = true
	}
	// Keep schema paths stable for nested profile metadata.
	if template.path == "" || !template.network && strings.HasSuffix(template.path, ".*") {
		copy.path = path
	}
	return &copy
}

func (p page) fields() []*field {
	if p.section.typ == "array" {
		rows := make([]*field, len(p.values))
		for i := range rows {
			rows[i] = p.section.member(index(i))
		}
		return rows
	}
	rows := slices.Clone(p.section.visible(p.values))
	if p.section.storage && strings.HasSuffix(p.section.path, "storage.config[]") {
		kind, _ := p.values["type"].(string)
		fields := strings.Fields("id type " + actionFields[kind])
		rows = slices.DeleteFunc(rows, func(f *field) bool { _, set := p.values[f.key()]; return !set && !slices.Contains(fields, f.key()) })
	}
	if p.section.storage && p.section.key() == "layout" {
		name, _ := p.values["name"].(string)
		rows = slices.DeleteFunc(rows, func(f *field) bool {
			_, set := p.values[f.key()]
			return !set && !layoutOption(f.key(), name)
		})
	}
	for _, k := range slices.Sorted(maps.Keys(p.values)) {
		if slices.ContainsFunc(rows, func(f *field) bool { return f.key() == k }) {
			continue
		}
		// Do not turn hidden conditional fields into untyped inputs.
		if p.section.when != nil {
			continue
		}
		extra := p.section.member(k)
		if !p.section.allowExtra {
			extra.unknown = true
			extra.secret = true
		}
		rows = append(rows, extra)
	}
	return rows
}

func (m *editor) add() tea.Cmd {
	if m.section.typ == "array" {
		if m.query != "" {
			m.filter("")
		}
		return m.begin(m.section.member(index(len(m.values))))
	}
	if m.section.allowExtra {
		return m.startBox(newKey, "", false)
	}
	m.message = "This section only accepts declared fields."
	return nil
}

func (m *editor) addKey(name string) tea.Cmd {
	if !m.section.network || m.section.key() != "access-points" {
		name = strings.TrimSpace(name)
	}
	if name == "" || clean(name) != name {
		m.message = "Enter a property name"
		return nil
	}
	if _, exists := m.values[name]; exists || slices.ContainsFunc(m.section.visible(m.values), func(f *field) bool { return f.key() == name }) {
		m.message = "This property already exists"
		return nil
	}
	m.mode = browse
	return m.begin(m.section.member(name))
}

func (f *field) alternatives() []*field {
	if len(f.branches) > 0 {
		return f.branches
	}
	if f.typ != "JSON" || f.schema.Enum != nil || f.schema.Const != nil {
		return nil
	}
	var alternatives []*field
	for _, typ := range []string{"string", "integer", "number", "boolean", "array", "object", "null"} {
		sub := *f
		sub.typ = typ
		alternatives = append(alternatives, &sub)
	}
	return alternatives
}

func (m *editor) branchLabel(f *field, i int, sub *field) string {
	if m.opts.envelope.cloud != nil {
		path := strings.TrimPrefix(strings.TrimPrefix(f.path, "autoinstall."), "user-data.")
		if labels := map[string][]string{
			"users":     {"Single user name", "Account list", "User mapping"},
			"users[]":   {"User name or default", "Name list", "Configure an account"},
			"runcmd[]":  {"Program and arguments", "Shell command", "Empty entry"},
			"bootcmd[]": {"Program and arguments", "Shell command", "Empty entry"},
		}[path]; i < len(labels) {
			return labels[i]
		}
		if strings.HasSuffix(path, "-commands[]") && sub.typ == "array" {
			return "Program and arguments"
		}
		if strings.HasSuffix(path, "-commands[]") && sub.typ == "string" {
			return "Shell command"
		}
	}
	if labels := m.profile.Alternatives[f.path]; i < len(labels) {
		return labels[i]
	}
	if sub.schema.Title != "" {
		return sub.schema.Title
	}
	if sub.schema.Const != nil {
		return fmt.Sprint(*sub.schema.Const)
	}
	if len(sub.schema.Required) > 0 {
		return sub.typ + " · " + strings.Join(sub.schema.Required, ", ")
	}
	if len(sub.children) > 0 {
		var names []string
		for _, child := range sub.children {
			names = append(names, child.key())
		}
		return sub.typ + " · " + strings.Join(names, ", ")
	}
	return sub.typ
}

func (m *editor) chooseBranch(parent *field, i int) tea.Cmd {
	chosen := *parent.alternatives()[i]
	chosen.name = parent.key()
	chosen.required = parent.required
	chosen.secret = chosen.secret || parent.secret
	chosen.path = parent.path
	m.mode = browse
	if chosen.typ == "object" && len(parent.schema.OneOf) > 0 {
		// Defer the replacement until the first edit. Esc alone preserves the
		// original branch. Keep properties shared by the two forms.
		values, _ := m.values[parent.key()].(object)
		if parent == m.root {
			values = m.data
		}
		if values != nil && chosen.schema.Validate(values) != nil {
			next := maps.Clone(values)
			for _, other := range parent.branches {
				if other.schema.Validate(values) != nil {
					continue
				}
				for _, key := range other.schema.Required {
					if chosen.schema.Properties[key] == nil && !slices.Contains(chosen.schema.Required, key) && !slices.Contains(parent.schema.Required, key) {
						delete(next, key)
					}
				}
			}
			if parent != m.root {
				m.stack = append(m.stack, m.page)
			}
			m.open(&chosen, next)
			m.pending = nil
			return nil
		}
	}
	if parent == m.root {
		m.open(&chosen, m.data)
		return nil
	}
	return m.beginTyped(&chosen)
}
