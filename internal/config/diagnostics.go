package config

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	js "github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
)

type issue struct {
	path   []string
	reason string
}

type issues []issue

func (i issue) String() string {
	var path string
	for _, part := range i.path {
		if _, err := strconv.Atoi(part); err == nil {
			path += "[" + part + "]"
			continue
		}
		if path != "" {
			path += "."
		}
		path += clean(part)
	}
	if path == "" {
		path = "root"
	}
	return path + ": " + clean(i.reason)
}

func (list issues) err() error {
	if len(list) == 0 {
		return nil
	}
	lines := []string{}
	for i, item := range list {
		if i == 50 {
			lines = append(lines, fmt.Sprintf("… and %d more errors", len(list)-i))
			break
		}
		lines = append(lines, item.String())
	}
	return errors.New(strings.Join(lines, "\n"))
}

func diagnose(root *field, data object) issues {
	list := schemaIssues(root.schema, data)
	paths := map[string]bool{}
	for _, problem := range list {
		paths[strings.Join(problem.path, "\x00")] = true
	}
	for _, p := range profileFor(root).Issues(data) {
		if paths[strings.Join(p.Path, "\x00")] {
			continue
		}
		list = append(list, issue{p.Path, strings.TrimPrefix(p.Message, strings.Join(p.Path, ".")+" ")})
	}
	return list
}

// Use schema constraints and instance paths only. Validator messages can
// include the rejected value, including secrets, even deep in a branch.
func schemaIssues(s *js.Schema, v any) issues {
	err := s.Validate(v)
	if err == nil {
		return nil
	}
	var root *js.ValidationError
	if !errors.As(err, &root) {
		return issues{{nil, "validation failed"}}
	}
	var list issues
	var visit func(*js.ValidationError)
	visit = func(e *js.ValidationError) {
		path := e.InstanceLocation
		add := func(msg string) { list = append(list, issue{path, msg}) }
		switch k := e.ErrorKind.(type) {
		case *kind.Required:
			for _, name := range k.Missing {
				list = append(list, issue{append(slices.Clone(path), name), "required field is missing"})
			}
		case *kind.AdditionalProperties:
			for _, name := range k.Properties {
				list = append(list, issue{append(slices.Clone(path), name), "unknown field · remove it or correct the name"})
			}
		case *kind.OneOf:
			if len(k.Subschemas) > 1 {
				add("multiple alternatives match · select only one")
			} else {
				add("choose one valid alternative")
			}
		case *kind.AnyOf:
			add("no alternative matches · check the selected type")
		case *kind.Type:
			add("expected " + strings.Join(k.Want, " or "))
		case *kind.Minimum:
			add("minimum " + k.Want.RatString())
		case *kind.Maximum:
			add("maximum " + k.Want.RatString())
		case *kind.MinLength:
			add(fmt.Sprintf("enter at least %d characters", k.Want))
		case *kind.MaxLength:
			add(fmt.Sprintf("enter at most %d characters", k.Want))
		case *kind.MinItems:
			add(fmt.Sprintf("add at least %d items", k.Want))
		case *kind.MaxItems:
			add(fmt.Sprintf("at most %d items allowed", k.Want))
		case *kind.UniqueItems:
			add(fmt.Sprintf("duplicate entries at indexes %d and %d", k.Duplicates[0], k.Duplicates[1]))
		case *kind.Enum:
			add("select a listed value")
		case *kind.Pattern:
			add("does not match the required pattern")
		default:
			if len(e.Causes) == 0 {
				add("validation failed (" + strings.Join(e.ErrorKind.KeywordPath(), "/") + ")")
			}
			for _, cause := range e.Causes {
				visit(cause)
			}
		}
	}
	visit(root)
	slices.SortFunc(list, func(a, b issue) int {
		if n := slices.CompareFunc(a.path, b.path, func(x, y string) int {
			xi, xe := strconv.Atoi(x)
			yi, ye := strconv.Atoi(y)
			if xe == nil && ye == nil {
				if d := cmp.Compare(xi, yi); d != 0 {
					return d
				}
			}
			if xe == nil && ye != nil {
				return -1
			}
			if xe != nil && ye == nil {
				return 1
			}
			return cmp.Compare(x, y)
		}); n != 0 {
			return n
		}
		return cmp.Compare(a.reason, b.reason)
	})
	return slices.CompactFunc(list, func(a, b issue) bool { return slices.Equal(a.path, b.path) && a.reason == b.reason })
}
