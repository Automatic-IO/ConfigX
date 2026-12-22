package config

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
)

// TemplateOptions is only used by the explicit template workflow.
type TemplateOptions struct {
	Edit      bool
	inspect   *DocumentInfo
	Create    bool
	Variables []string
}

func Template(schema, path string, t TemplateOptions, o Options) error {
	if len(t.Variables) > 0 && !t.Create {
		return errors.New("--var requires create template")
	}
	o.Input, o.template = path, &t
	if t.Edit && o.Output == "" {
		o.Output = path
	}
	if o.Output == "" {
		o.Output = templateDestination(path, t.Create)
	}
	if o.SavedPath != nil {
		*o.SavedPath = o.Output
	}
	return generate(schema, o, true)
}

func templateDestination(path string, create bool) string {
	stem := strings.TrimSuffix(path, filepath.Ext(path))
	if create {
		return stem + ".template.yaml"
	}
	if base, ok := strings.CutSuffix(stem, ".template"); ok {
		return base + ".yaml"
	}
	return stem + ".rendered.yaml"
}

var variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z_0-9]*$`)
var separators = regexp.MustCompile(`[^A-Z0-9]+`)

type fragment struct {
	text, name string
	fallback   *string
}

// Parse only scalar values, never keys, shell commands or YAML source text.
// Escaped openers are consumed once. Answers are never parsed again.
func parseTemplate(s string) ([]fragment, error) {
	var parts []fragment
	for {
		i := strings.Index(s, "${")
		if i < 0 {
			if s != "" {
				parts = append(parts, fragment{text: s})
			}
			return parts, nil
		}
		if i > 0 && s[i-1] == '$' {
			parts = append(parts, fragment{text: s[:i-1] + "${"})
			s = s[i+2:]
			continue
		}
		if i > 0 {
			parts = append(parts, fragment{text: s[:i]})
		}
		token, tail, ok := strings.Cut(s[i+2:], "}")
		name, d, has := strings.Cut(token, ":-")
		if !ok || !variableName.MatchString(name) || strings.Contains(d, "${") {
			return nil, errors.New("invalid placeholder · use ${NAME}, ${NAME:-default} or $${ for literal text")
		}
		p := fragment{name: name}
		if has {
			p.fallback = &d
		}
		parts = append(parts, p)
		s = tail
	}
}

type templateSlot struct {
	path  string
	field *field
	value any
	set   func(any)
	parts []fragment
}

type templateForm struct {
	editing  bool
	sources  map[string]string
	unused   []string
	create   bool
	original *editor
	slots    []*templateSlot
	answers  object
	edited   map[string]bool
	rows     []*field
	defaults map[string]string
	// Each variable has a single prompt, even when used in many locations.
	variables map[string]*field
}

func (t *templateForm) render() {
	for _, s := range t.slots {
		if t.editing {
			s.set(t.answers[s.path])
			continue
		}
		if t.create {
			if name, ok := t.answers[s.path].(string); ok {
				s.set("${" + name + "}")
			} else if str, ok := s.value.(string); ok {
				s.set(strings.ReplaceAll(str, "${", "$${"))
			} else {
				s.set(s.value)
			}
			continue
		}
		if len(s.parts) == 1 && s.parts[0].name != "" {
			if value, ok := t.answers[s.parts[0].name]; ok {
				s.set(value)
			} else {
				s.set(s.value)
			}
			continue
		}
		var b strings.Builder
		for _, p := range s.parts {
			if p.name == "" {
				b.WriteString(p.text)
			} else if value, ok := t.answers[p.name]; ok {
				fmt.Fprint(&b, value)
			} else {
				b.WriteString("${" + p.name + "}")
			}
		}
		s.set(b.String())
	}
}

func (t *templateForm) check() error {
	if t.create {
		if len(t.answers) == 0 {
			return errors.New("select at least one field")
		}
		used := map[string]*field{}
		for _, f := range t.rows {
			name, ok := t.answers[f.key()].(string)
			if !ok {
				if f.secret {
					return fmt.Errorf("%s: replace the credential with a variable", clean(f.key()))
				}
				continue
			}
			if !variableName.MatchString(name) {
				return errors.New("invalid variable name")
			}
			if prev := used[name]; prev != nil && (prev.typ != f.typ || prev.secret != f.secret) {
				return fmt.Errorf("%s: incompatible field types or privacy", name)
			}
			used[name] = f
		}
	} else {
		var missing []string
		for _, f := range t.rows {
			if _, ok := t.answers[f.key()]; !ok {
				missing = append(missing, f.key())
			}
		}
		if len(missing) > 0 {
			return fmt.Errorf("%s: missing template inputs · supply --set or --secret-file, or fill .env", strings.Join(missing, ", "))
		}
	}
	return nil
}

func (t *templateForm) register(s *templateSlot) error {
	f := s.field
	if t.create {
		if t.variables[s.path] != nil {
			return fmt.Errorf("ambiguous template path %s", clean(s.path))
		}
		f.name = s.path
		t.variables[s.path] = f
		t.rows = append(t.rows, f)
		if t.editing {
			t.answers[s.path] = s.value
		}
		return nil
	}
	for _, p := range s.parts {
		if p.name == "" {
			continue
		}
		prompt := *f
		prompt.name = p.name
		prompt.required = true
		if len(s.parts) > 1 {
			if f.secret {
				return fmt.Errorf("%s: use a single placeholder for credentials", clean(s.path))
			}
			if f.typ != "string" {
				return fmt.Errorf("%s: interpolation requires a string field", clean(s.path))
			}
			// Validate the completed string, not an individual substring.
			prompt.schema = genericField(f.path).schema
		}
		if old := t.variables[p.name]; old != nil {
			if old.typ != prompt.typ || old.secret != prompt.secret {
				return fmt.Errorf("%s: incompatible field types or privacy", p.name)
			}
		} else {
			t.variables[p.name] = &prompt
			t.rows = append(t.rows, &prompt)
		}
		if p.fallback != nil {
			if prompt.secret {
				return fmt.Errorf("%s: secret defaults are disabled", p.name)
			}
			if old, ok := t.defaults[p.name]; ok && old != *p.fallback {
				return fmt.Errorf("%s: conflicting defaults", p.name)
			}
			t.defaults[p.name] = *p.fallback
		}
	}
	return nil
}

// Walk a private copy of the input. Bind slots to their actual containers
// so indices and keys containing dots never need to be parsed as paths.
func (m *editor) collectTemplate(f *field, path string, v any, set func(any)) error {
	t := m.template
	for _, b := range f.branches {
		if b.accepts(v) {
			f = b
			break
		}
	}
	switch x := v.(type) {
	case object:
		dest := maps.Clone(x)
		set(dest)
		children := map[string]*field{}
		for _, c := range f.visible(x) {
			children[c.key()] = c
		}
		keys := slices.Sorted(maps.Keys(x))
		order := m.opts.envelope.order[joinPath(m.opts.envelope.key, f.path)]
		slices.SortStableFunc(keys, func(a, b string) int { return compareKeys(order, a, b) })
		for _, k := range keys {
			if strings.Contains(k, "${") {
				return errors.New("template placeholders in mapping keys are unsupported")
			}
			c := children[k]
			if c == nil {
				c = f.member(k)
			}
			if err := m.collectTemplate(c, joinPath(path, k), x[k], func(a any) { dest[k] = a }); err != nil {
				return err
			}
		}
	case []any:
		dest := slices.Clone(x)
		set(dest)
		for i, item := range x {
			c := f.item
			if f.storage && f.key() == "match" && f.typ == "object" {
				c = f
			}
			if c == nil {
				c = f.member(index(i))
			}
			if err := m.collectTemplate(c, path+"["+index(i)+"]", item, func(a any) { dest[i] = a }); err != nil {
				return err
			}
		}
	default:
		str, _ := v.(string)
		if !t.create && !strings.Contains(str, "${") {
			return nil
		}
		copy := *f
		if copy.typ == "JSON" && len(copy.branches) == 0 {
			// Undeclared string values have no reliable type information.
			copy.typ = "string"
			copy.secret = true
			if _, strOK := v.(string); !strOK {
				return nil
			}
		}
		if copy.secret && t.create && (copy.schema.ReadOnly || copy.schema.Const != nil) {
			return fmt.Errorf("%s: cannot export a fixed credential", clean(path))
		}
		if copy.complex() || copy.schema.ReadOnly || copy.schema.Const != nil || copy.typ == "null" {
			if t.create {
				return nil
			}
			return fmt.Errorf("%s: expected an editable scalar", clean(path))
		}
		if _, fixed := m.profile.Fixed[f.path]; fixed {
			if t.create {
				return nil
			}
			return fmt.Errorf("%s: fixed by profile", clean(path))
		}
		if m.loginPassword(f) || (m.opts.envelope.cloud != nil && (f.key() == "passwd" || f.key() == "hashed_passwd")) {
			copy.secret = true
		}
		s := &templateSlot{path: path, field: &copy, value: v, set: set}
		if !t.create {
			parts, err := parseTemplate(str)
			if err != nil {
				return fmt.Errorf("%s: %w", clean(path), err)
			}
			s.parts = parts
		}
		if err := t.register(s); err != nil {
			return err
		}
		t.slots = append(t.slots, s)
	}
	return nil
}

func (t *templateForm) bind(o Options) error {
	set, err := overrides(o.Set)
	if err != nil {
		return err
	}
	files, err := overrides(o.Files)
	if err != nil {
		return err
	}
	for _, bindings := range []map[string]string{set, files} {
		for k := range bindings {
			if t.variables[k] == nil {
				return fmt.Errorf("unknown template input %q", k)
			}
		}
	}
	answers := object{}
	sources := map[string]string{}
	for _, f := range t.rows {
		name := f.key()
		if t.edited[name] {
			answers[name] = t.answers[name]
			sources[name] = "Manual"
			continue
		}
		text, ok := t.defaults[name]
		if ok {
			sources[name] = "Default"
		}
		if env, found := o.lookupEnv(name); found {
			text, ok = env, true
			sources[name] = "System"
			if _, found := o.envValues[name]; found {
				sources[name] = "Env file"
			}
		}
		if val, found := set[name]; found {
			if f.secret {
				return fmt.Errorf("%s: use --secret-file for credentials", name)
			}
			text, ok = val, true
			sources[name] = "Flag"
		}
		if file, found := files[name]; found {
			if !f.secret {
				return fmt.Errorf("%s: expected a sensitive field", name)
			}
			sources[name] = "Secret file"
			text, err = secretText(file, name)
			if err != nil {
				return err
			}
			ok = true
		}
		if ok {
			value, err := f.parse(text)
			if err != nil || f.schema.Validate(value) != nil {
				return fmt.Errorf("%s: invalid %s input from %s", name, f.typ, sources[name])
			}
			answers[name] = value
		}
	}
	t.unused = nil
	for name := range o.envValues {
		if t.variables[name] == nil {
			t.unused = append(t.unused, name)
		}
	}
	slices.Sort(t.unused)
	if o.Batch && len(t.unused) > 0 && o.UnusedEnv != nil {
		o.UnusedEnv(t.unused)
	}
	t.sources = sources
	clear(t.answers)
	maps.Copy(t.answers, answers)
	return nil
}

func (m *editor) startTemplate(opt TemplateOptions) error {
	if len(m.opts.envelope.source) > 1 {
		return errors.New("open the complete cloud document with configx create template --from FILE")
	}
	old := *m
	t := &templateForm{editing: opt.Edit, create: opt.Create || opt.Edit, original: &old, variables: map[string]*field{}, answers: object{}, edited: map[string]bool{}, defaults: map[string]string{}}
	m.template = t
	if err := m.collectTemplate(m.root, "", m.data, func(v any) { m.data = v.(object) }); err != nil {
		*m = old
		return err
	}
	if len(t.rows) == 0 {
		*m = old
		return errors.New("no customizable fields found")
	}
	if opt.Create {
		bindings, err := overrides(opt.Variables)
		if err != nil {
			return err
		}
		for path, name := range bindings {
			if t.variables[path] == nil || !variableName.MatchString(name) {
				return fmt.Errorf("invalid template binding for %q", path)
			}
			t.answers[path] = name
		}
		if !m.opts.Batch {
			for _, f := range t.rows {
				if f.secret && t.answers[f.key()] == nil {
					t.answers[f.key()] = t.suggest(f)
				}
			}
		}
	} else if !opt.Edit {
		if err := t.bind(m.opts); err != nil {
			return err
		}
	}
	if !opt.Edit {
		m.opts.envelope.exclusive = true
	}
	m.stack = nil
	m.page = page{section: m.root, rows: t.rows, values: t.answers}
	m.mode = browse
	m.focusUnanswered()
	if len(t.unused) > 0 {
		m.message = "Unused .env entries: " + strings.Join(t.unused, ", ")
	}
	t.render()
	m.invalidate()
	return nil
}

func (m *editor) focusUnanswered() {
	if m.template.create {
		return
	}
	for i := range m.rows {
		pos := (m.cursor + i) % len(m.rows)
		if _, ok := m.values[m.rows[pos].key()]; !ok {
			m.cursor = pos
			return
		}
	}
}

func (t *templateForm) suggest(f *field) string {
	name := strings.Trim(separators.ReplaceAllString(strings.ToUpper(f.key()), "_"), "_")
	if !variableName.MatchString(name) {
		name = "INPUT_" + name
	}
	used := map[string]bool{}
	for _, v := range t.answers {
		used[v.(string)] = true
	}
	base := name
	for i := 2; used[name]; i++ {
		name = base + "_" + index(i)
	}
	return name
}

// Rebind slots to a copy of the full editor's current document. Commit the
// switch only when every binding still has an unambiguous representation.
func (m *editor) resumeTemplate() error {
	t := m.suspended
	next := *m
	if err := next.startTemplate(TemplateOptions{Edit: true}); err != nil {
		return err
	}
	fields := map[string]*templateSlot{}
	for _, slot := range next.template.slots {
		fields[slot.path] = slot
	}
	answers := maps.Clone(t.answers)
	changed := map[string]bool{}
	conflict := func(path string) error {
		return fmt.Errorf("%s changed · undo with u or finish in full editor", clean(path))
	}
	for _, old := range t.slots {
		now := fields[old.path]
		if now == nil || now.field.secret != old.field.secret || now.field.typ != old.field.typ {
			return conflict(old.path)
		}
		if len(old.parts) == 1 && old.parts[0].name != "" {
			name := old.parts[0].name
			if !reflect.DeepEqual(now.value, t.answers[name]) {
				answers[name] = now.value
				changed[name] = true
			}
		}
	}
	// Repeated variables and interpolations must agree with the new answers.
	trial := *t
	trial.answers = answers
	trial.slots = nil
	for _, old := range t.slots {
		slot := *old
		slot.set = func(v any) { slot.value = v }
		trial.slots = append(trial.slots, &slot)
	}
	trial.render()
	for _, s := range trial.slots {
		if !reflect.DeepEqual(s.value, fields[s.path].value) {
			return conflict(s.path)
		}
	}
	for _, s := range t.slots {
		s.set = fields[s.path].set
	}
	for name := range changed {
		t.sources[name] = "Manual"
		t.edited[name] = true
	}
	t.answers = answers
	m.data = next.data
	m.undo, m.redo, m.stack = nil, nil, nil
	m.template, m.suspended = t, nil
	m.page = page{section: m.root, rows: t.rows, values: t.answers}
	m.invalidate()
	m.message = "Template answers restored · full editor changes kept"
	return nil
}
