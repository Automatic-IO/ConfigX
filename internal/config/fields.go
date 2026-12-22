package config

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	js "github.com/santhosh-tekuri/jsonschema/v6"
)

type field struct {
	storage, network, unknown, rawEditable bool
	path, typ, env                         string
	schema                                 *js.Schema
	fallback                               *any
	secret, required, nullable             bool
	children, branches                     []*field
	item, extra, wrapped                   *field
	name                                   string
	when                                   *js.Schema
	then, otherwise                        *field
	allowExtra                             bool
}

// Follow local pointers for UI metadata only. The compiled schema remains
// authoritative for validation, including sibling constraints on references.
func resolve(root, raw object, s *js.Schema) (object, *js.Schema, error) {
	seen := map[*js.Schema]bool{}
	for s.Ref != nil {
		ref, _ := raw["$ref"].(string)
		if seen[s] || !strings.HasPrefix(ref, "#/") {
			return nil, nil, errors.New("generation requires non-cyclic local JSON Pointer references")
		}
		seen[s] = true
		var target any = root
		for _, token := range strings.Split(ref[2:], "/") {
			m, _ := target.(object)
			target = m[strings.NewReplacer("~1", "/", "~0", "~").Replace(token)]
		}
		obj, ok := target.(object)
		if !ok {
			return nil, nil, errors.New("unsupported schema pointer")
		}
		merged := maps.Clone(obj)
		for _, k := range []string{"x-env", "x-sensitive"} {
			if v, ok := raw[k]; ok && !(k == "x-sensitive" && merged[k] == true) {
				merged[k] = v
			}
		}
		raw, s = merged, s.Ref
	}
	return raw, s, nil
}

func fields(root, raw object, s *js.Schema, path string, required bool, known map[string]*field, stack map[*js.Schema]bool) (*field, error) {
	f := &field{path: path, schema: s, required: required, secret: s.WriteOnly}
	raw, s, err := resolve(root, raw, s)
	if err != nil {
		return nil, err
	}
	f.fallback = f.schema.Default
	if f.fallback == nil {
		f.fallback = s.Default
	}
	if stack[s] {
		return nil, fmt.Errorf("%s: recursive forms unsupported", path)
	}
	stack[s] = true
	defer delete(stack, s)
	sensitive, ok := raw["x-sensitive"].(bool)
	if _, exists := raw["x-sensitive"]; exists && !ok {
		return nil, fmt.Errorf("%s: x-sensitive must be boolean", path)
	}
	key := path[strings.LastIndex(path, ".")+1:]
	f.secret = f.secret || s.WriteOnly || sensitive || key == "password" || key == "token"
	f.env, ok = raw["x-env"].(string)
	if _, exists := raw["x-env"]; exists && (!ok || f.env == "") {
		return nil, fmt.Errorf("%s: invalid x-env binding", path)
	}
	f.typ = "JSON"
	if s.Types != nil {
		types := s.Types.ToStrings()
		f.nullable = slices.Contains(types, "null")
		types = slices.DeleteFunc(types, func(t string) bool { return t == "null" })
		if len(types) == 0 && f.nullable {
			f.typ = "null"
		}
		if len(types) == 1 {
			f.typ = types[0]
		}
	}
	if err := f.expand(root, raw, s, known, stack); err != nil {
		return nil, err
	}
	if path == "" && f.typ != "object" {
		return nil, errors.New("generation requires an object root")
	}
	if f.secret && f.fallback != nil {
		return nil, fmt.Errorf("%s: sensitive defaults are disabled", path)
	}
	if f.secret && f.typ != "string" {
		return nil, fmt.Errorf("%s: sensitive fields must be strings", path)
	}
	if path != "" && len(f.children) == 0 {
		known[path] = f
	}
	if len(f.children) > 0 && (f.secret || f.env != "" || s.Default != nil) {
		return nil, fmt.Errorf("%s: set sensitivity, defaults and x-env on individual fields", path)
	}
	return f, nil
}

// Compile the presentation tree separately from the validator. Compound
// values remain addressable as one CLI override even when edited in pieces.
func (f *field) expand(root, raw object, s *js.Schema, known map[string]*field, stack map[*js.Schema]bool) error {
	path := f.path
	nested := func(raw any, sub *js.Schema, path string) (*field, error) {
		obj, _ := raw.(object)
		return fields(root, obj, sub, path, false, map[string]*field{}, stack)
	}
	f.allowExtra = s.AdditionalProperties != false
	if (len(s.Properties) > 0 || path == "") && s.Types == nil {
		f.typ = "object"
	}
	props, _ := raw["properties"].(object)
	for _, key := range slices.Sorted(maps.Keys(s.Properties)) {
		if key == "" || strings.ContainsAny(key, ".=") {
			return errors.New("generation requires nonempty property names without dots or equals signs")
		}
		child, _ := props[key].(object)
		sub, err := fields(root, child, s.Properties[key], strings.TrimPrefix(path+"."+key, "."), slices.Contains(s.Required, key), known, stack)
		if err != nil {
			return err
		}
		f.children = append(f.children, sub)
	}
	item := s.Items2020
	if item == nil {
		item, _ = s.Items.(*js.Schema)
	}
	var err error
	if item != nil {
		f.item, err = nested(raw["items"], item, path+"[]")
		if err != nil {
			return err
		}
	}
	if extra, ok := s.AdditionalProperties.(*js.Schema); ok {
		f.extra, err = nested(raw["additionalProperties"], extra, path+".*")
		if err != nil {
			return err
		}
	}
	for _, part := range []struct {
		name    string
		schemas []*js.Schema
	}{{"allOf", s.AllOf}, {"oneOf", s.OneOf}, {"anyOf", s.AnyOf}} {
		sources, _ := raw[part.name].([]any)
		for i, sub := range part.schemas {
			branch, err := nested(sources[i], sub, path)
			if err != nil {
				return err
			}
			if part.name == "allOf" {
				f.merge(branch)
				continue
			}
			if branch.typ == "JSON" && f.typ != "JSON" {
				branch.typ = f.typ
			}
			if branch.typ == "object" {
				branch.merge(f)
			}
			f.branches = append(f.branches, branch)
		}
	}
	if s.If != nil {
		f.when = s.If
		if s.Then != nil {
			f.then, err = nested(raw["then"], s.Then, path)
			if err != nil {
				return err
			}
		}
		if s.Else != nil {
			f.otherwise, err = nested(raw["else"], s.Else, path)
			if err != nil {
				return err
			}
		}
	}
	// Conditions can refine sensitivity of an already declared field.
	for _, part := range []*field{f.then, f.otherwise} {
		if part == nil {
			continue
		}
		for _, sub := range part.children {
			for _, base := range f.children {
				if base.key() == sub.key() && sub.secret {
					base.secret = true
				}
			}
		}
	}
	if s.Types != nil && f.typ == "JSON" && len(f.branches) == 0 {
		for _, typ := range s.Types.ToStrings() {
			if typ == "null" {
				continue
			}
			branch := *f
			branch.typ = typ
			branch.branches = nil
			f.branches = append(f.branches, &branch)
		}
	}
	for _, child := range f.children {
		if slices.Contains(s.Required, child.key()) {
			child.required = true
		}
		if len(child.children) == 0 {
			known[child.path] = child
		}
	}
	return nil
}

func (f *field) merge(other *field) {
	if f.typ == "JSON" {
		f.typ = other.typ
	}
	if f.item == nil {
		f.item = other.item
	}
	f.secret = f.secret || other.secret
	f.allowExtra = f.allowExtra && other.allowExtra
	for _, c := range other.children {
		i := slices.IndexFunc(f.children, func(v *field) bool { return v.key() == c.key() })
		if i < 0 {
			copy := *c
			copy.required = copy.required || slices.Contains(f.schema.Required, c.key())
			f.children = append(f.children, &copy)
		} else {
			f.children[i].secret = f.children[i].secret || c.secret
			f.children[i].required = f.children[i].required || c.required
		}
	}
}

func (f *field) visible(data object) []*field {
	if f.wrapped != nil {
		if _, ok := data["network"]; ok {
			return []*field{f.wrapped}
		}
	}
	if f.when == nil {
		return f.children
	}
	part := f.otherwise
	if f.when.Validate(data) == nil {
		part = f.then
	}
	if part == nil {
		return f.children
	}
	rows := slices.Clone(f.children)
	for i, c := range rows {
		if slices.Contains(part.schema.Required, c.key()) {
			copy := *c
			copy.required = true
			rows[i] = &copy
		}
	}
	for _, c := range part.children {
		if !slices.ContainsFunc(rows, func(v *field) bool { return v.key() == c.key() }) {
			rows = append(rows, c)
		}
	}
	return rows
}
