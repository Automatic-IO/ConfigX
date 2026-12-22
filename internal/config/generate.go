package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	js "github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
	"golang.org/x/term"
)

type Options struct {
	Standalone                  bool
	Exclusive                   bool
	snapshot                    []byte
	EnvFile                     string
	UnusedEnv                   func([]string)
	NoEnvFile                   bool
	envValues                   map[string]string
	template                    *TemplateOptions
	asTemplate                  bool
	Media                       bool    // Headerless installation-media wrapper.
	SavedPath                   *string // Optional destination selected by Save As.
	ISO, Release                string
	CloudConfig                 bool
	SchemaComment               *bool // nil adds a portable reference when available
	envelope                    envelope
	baseline                    object
	Input, Output               string
	Set, Files, Sensitive       []string
	Env, Batch, Missing, DryRun bool
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func (f field) parse(text string) (any, error) {
	if f.nullable && !f.secret && text == "null" {
		return nil, nil
	}
	switch f.typ {
	case "array", "object", "JSON":
		var value any
		// Decode like a values file so integers above 2^53 stay exact.
		b := []byte(text)
		var node yaml.Node
		if utf8.ValidString(text) && json.Valid(b) && yaml.Unmarshal(b, &node) == nil && compatible(&node) && node.Decode(&value) == nil {
			return value, nil
		}
	case "string":
		if utf8.ValidString(text) {
			return text, nil
		}
	case "boolean":
		if text == "true" || text == "false" {
			return text == "true", nil
		}
	case "integer":
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return n, nil
		}
	case "number":
		if n, err := strconv.ParseFloat(text, 64); err == nil && finite(n) {
			return n, nil
		}
	}
	return nil, fmt.Errorf("%s: expected %s", f.path, f.typ)
}

func overrides(args []string) (map[string]string, error) {
	m := map[string]string{}
	for _, arg := range args {
		k, v, ok := strings.Cut(arg, "=")
		if !ok || k == "" {
			return nil, errors.New("expected path=value")
		}
		m[k] = v
	}
	return m, nil
}

// Edit opens the exact input without merging schema defaults into it.
func Edit(schema, path string, opts Options) error {
	opts.Input = path
	if opts.Output == "" {
		opts.Output = path
	}
	return generate(schema, opts, true)
}

func Generate(schema string, o Options) error {
	return generate(schema, o, false)
}

func generate(schema string, o Options, editing bool) error {
	var b []byte
	data := object{}
	var err error
	if o.Input != "" {
		b = o.snapshot
		if b == nil {
			b, err = os.ReadFile(o.Input)
		}
		if err != nil {
			return err
		}
		data, err = decode(o.Input, b)
		if err != nil {
			return err
		}
	}
	auto := schema == ""
	schema, raw, s, err := resolveSchema(schema, o.Input, b, data)
	if err != nil {
		return err
	}
	if o.template != nil && schema == UbuntuSource && hasCloudHeader(b) && len(data) > 1 {
		// Include sibling cloud-init fields in the template walk.
		schema = CloudSource
		raw, s, err = compile(schema)
		if err != nil {
			return err
		}
	}
	known := map[string]*field{}
	var root *field
	if schema == CloudSource {
		root, err = cloudForm("", known)
		if err == nil {
			root.schema = s
		}
	} else {
		root, err = fields(raw, raw, s, "", true, known, map[*js.Schema]bool{})
	}
	if err != nil {
		return err
	}
	profile := profileFor(root)
	if o.CloudConfig && schema != CloudSource {
		if profile.CloudConfigKey == "" {
			return errors.New("this schema has no cloud-config profile")
		}
		o.envelope.key = profile.CloudConfigKey
	}
	if o.Standalone && schema != UbuntuSource {
		return errors.New("standalone format requires the Ubuntu profile")
	}
	if o.Media {
		if schema != UbuntuSource || o.CloudConfig {
			return errors.New("--format media requires the built-in Ubuntu profile")
		}
		o.envelope.key = "autoinstall"
		o.envelope.media = true
	}
	var original []byte
	o.baseline = object{}
	if o.Input != "" {
		if editing && schema == CloudSource && !hasCloudHeader(b) {
			return errors.New("cloud-init requires a #cloud-config header")
		}
		if editing || o.Output == o.Input {
			original = b
		}
		inner, wrapper, err := unwrap(b, data, profile.CloudConfigKey)
		if err != nil {
			return err
		}
		if wrapper.key != "" {
			o.envelope = wrapper
			if o.CloudConfig {
				o.envelope.media = false
			}
			if o.Media {
				if len(wrapper.source) > 1 {
					return errors.New("installation media cannot include sibling cloud-init settings")
				}
				o.envelope.media = true
			}
		}
		if o.Standalone {
			if len(wrapper.source) > 1 {
				return errors.New("standalone output would discard cloud-init settings")
			}
			o.envelope = envelope{}
		}
		data = inner
		if editing {
			// Editor commits use copy-on-write. A shallow clone keeps the input
			// mapping separate when edit copies the final root back into data.
			o.baseline = maps.Clone(data)
		} else if !o.Batch || original != nil {
			o.baseline, err = decode(o.Input, b)
			if err == nil && wrapper.key != "" {
				o.baseline, _ = o.baseline[wrapper.key].(object)
			}
			if err != nil {
				return err
			}
		}
	}
	if err := o.envelope.configure(schema, s); err != nil {
		return err
	}
	if err := o.envelope.target(o.ISO, o.Release); err != nil {
		return err
	}
	if original != nil && !o.CloudConfig || hasCloudHeader(original) {
		o.envelope.notes = notes(original)
	}
	o.envelope.preserveHeader = !o.Media && original != nil && hasCloudHeader(original)
	hint, hintErr := schemaHint(original)
	o.envelope.comment, err = o.outputComment(schema, auto, hint, hintErr)
	if err != nil {
		return err
	}
	o.envelope.setOrder(profile)
	var nestedSensitive []string
	for _, path := range o.Sensitive {
		if (schema == UbuntuSource && strings.HasPrefix(path, "user-data.")) || (schema == CloudSource && strings.HasPrefix(path, "autoinstall.user-data.")) {
			nestedSensitive = append(nestedSensitive, path)
			continue
		}
		f := known[path]
		if f == nil || f.typ != "string" {
			return fmt.Errorf("%s: expected a declared string field", path)
		}
		if f.fallback != nil {
			return fmt.Errorf("%s: sensitive defaults are disabled", f.path)
		}
		f.secret = true
	}
	if !editing || o.template != nil && !o.template.Create && !o.template.Edit && o.template.inspect == nil {
		if err := o.loadEnvFile(); err != nil {
			return err
		}
	}
	if o.Exclusive || o.template != nil && !o.template.Edit || editing && o.Input != o.Output {
		original = nil
		o.envelope.exclusive = true
	}
	if !editing {
		if err := o.populateFields(root, known, data); err != nil {
			return err
		}
		for k, v := range profile.Fixed {
			if _, ok := data[k]; !ok {
				data[k] = v
			}
		}
	}
	// An already complete headless dry run needs no review. Writes always
	// require either explicit batch mode or confirmation in the editor.
	headlessCheck := o.DryRun && o.Missing && !term.IsTerminal(int(os.Stdin.Fd()))
	interactive := !o.Batch && !headlessCheck
	if interactive || o.template != nil || len(nestedSensitive) > 0 {
		switch schema {
		case UbuntuSource:
			err = addUbuntuFields(root)
		case CloudSource:
			err = addInstallerFields(root)
		}
		if err != nil {
			return err
		}
	}
	// Nested cloud fields only exist after the installer form is expanded.
	for _, path := range nestedSensitive {
		f := root
		for _, name := range strings.Split(path, ".") {
			idx := slices.IndexFunc(f.children, func(child *field) bool { return child.key() == name })
			if idx < 0 {
				return fmt.Errorf("%s: expected a declared string field", path)
			}
			f = f.children[idx]
		}
		if f.typ != "string" || f.fallback != nil {
			return fmt.Errorf("%s: expected a declared string field without a default", path)
		}
		f.secret = true
	}
	if o.template != nil && o.template.inspect != nil {
		info := o.template.inspect
		info.describe(schema, data, hasCloudHeader(b))
		if o.envelope.media {
			info.Format = "installation media"
		}
		return newEditor(root, data, o).inspectTemplate(info)
	}
	if o.template != nil && o.Batch {
		m := newEditor(root, data, o)
		if err := m.startTemplate(*o.template); err != nil {
			return err
		}
		if err := m.template.check(); err != nil {
			return err
		}
		data = m.data
		o.asTemplate = o.template.Create
	} else if interactive {
		previous := o.Output
		if err := edit(root, data, &o); err != nil {
			return err
		}
		if previous != o.Output {
			o.envelope.exclusive = true
			original = nil
			if o.SavedPath != nil {
				*o.SavedPath = o.Output
			}
		}
	}
	if o.template != nil || o.asTemplate || editing && o.Output != o.Input {
		o.rebaseTemplateComment(schema, auto)
	}
	if o.asTemplate {
		if o.DryRun {
			return nil
		}
		return o.envelope.write(o.Output, data, original)
	}
	if err := o.envelope.issues(root, data, true).err(); err != nil {
		return err
	}
	if o.DryRun {
		return nil
	}
	needsHeader := (o.CloudConfig || schema == CloudSource) && !hasCloudHeader(original)
	if original != nil && !o.Media && !needsHeader && reflect.DeepEqual(o.baseline, data) {
		if hint == o.envelope.comment {
			return nil
		}
		if hint == "" && hintErr == nil {
			return writeConfig(o.Output, insertSchemaComment(original, o.envelope.comment), original)
		}
	}
	return o.envelope.write(o.Output, data, original)
}

func (o Options) populateFields(root *field, known map[string]*field, data object) error {
	set, err := overrides(o.Set)
	if err != nil {
		return err
	}
	files, err := overrides(o.Files)
	if err != nil {
		return err
	}
	for _, f := range known {
		if _, ok := set[f.path]; ok && f.secret {
			return fmt.Errorf("%s: use --secret-file for sensitive fields", f.path)
		}
		if _, ok := files[f.path]; ok && !f.secret {
			return fmt.Errorf("%s: expected a sensitive field", f.path)
		}
	}
	for _, group := range []map[string]string{set, files} {
		for path := range group {
			if known[path] == nil {
				return fmt.Errorf("unknown override path %q", path)
			}
		}
	}
	return root.populate(data, o, set, files)
}

func (f *field) bound(o Options, set, files map[string]string) bool {
	if _, ok := set[f.path]; ok {
		return true
	}
	if _, ok := files[f.path]; ok {
		return true
	}
	if f.env != "" {
		if _, ok := o.lookupEnv(f.env); ok {
			return true
		}
	}
	for _, child := range f.children {
		if child.bound(o, set, files) {
			return true
		}
	}
	return false
}

func (f *field) populate(data object, o Options, set, files map[string]string) error {
	for _, child := range f.children {
		key := strings.TrimPrefix(child.path, f.path+".")
		if len(child.children) == 0 {
			if err := child.fill(data, key, o, set, files); err != nil {
				return err
			}
			continue
		}
		current, exists := data[key]
		nested, ok := current.(object)
		if exists && !ok {
			if !child.bound(o, set, files) {
				continue
			}
			return fmt.Errorf("%s: expected object", child.path)
		}
		if !exists {
			if !child.required && !child.bound(o, set, files) {
				continue
			}
			nested = object{}
		}
		if err := child.populate(nested, o, set, files); err != nil {
			return err
		}
		data[key] = nested
	}
	return nil
}

func (f field) fill(parent object, key string, o Options, set, files map[string]string) error {
	value, exists := parent[key]
	text, provided := set[f.path]
	if path, ok := files[f.path]; ok {
		var err error
		text, err = secretText(path, f.path)
		if err != nil {
			return err
		}
		provided = true
	}
	if !provided && f.env != "" {
		text, provided = o.lookupEnv(f.env)
	}
	if provided {
		v, err := f.parse(text)
		if err != nil {
			return err
		}
		value, exists = v, true
	}
	if !exists && f.fallback != nil {
		value, exists = *f.fallback, true
	}
	if exists {
		parent[key] = value
	}
	return nil
}

func secretText(path, name string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("%s: cannot read secret file", name)
	}
	value := string(b)
	if before, ok := strings.CutSuffix(value, "\n"); ok {
		value = strings.TrimSuffix(before, "\r")
	}
	return value, nil
}
