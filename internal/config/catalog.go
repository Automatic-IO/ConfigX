package config

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Automatic-IO/ConfigX/profiles"
	js "github.com/santhosh-tekuri/jsonschema/v6"
)

type CatalogEntry struct {
	Path     string `json:"path"`
	Type     string `json:"type"`
	Control  string `json:"control"`
	Required bool   `json:"required,omitempty"`
	Branch   string `json:"branch,omitempty"`
}
type Catalog struct {
	Source   string            `json:"source"`
	Digest   string            `json:"sha256"`
	TopLevel int               `json:"top_level"`
	Modules  []string          `json:"modules,omitempty"`
	Rules    map[string]string `json:"profile_rules,omitempty"`
	Fields   []CatalogEntry    `json:"form_fields"`
}

// Inventory describes the actual compiled controls. Presence in the form
// is independent of runtime acceptance or test coverage.
func Inventory() ([]Catalog, error) {
	var result []Catalog
	for _, source := range []string{UbuntuSource, CloudSource} {
		raw, s, err := compile(source)
		if err != nil {
			return nil, err
		}
		var root *field
		var c Catalog
		if source == UbuntuSource {
			c.Source = ubuntuSchemaURL
			c.Digest = fmt.Sprintf("%x", sha256.Sum256(profiles.UbuntuSchema))
			root, err = fields(raw, raw, s, "", true, map[string]*field{}, map[*js.Schema]bool{})
			if err == nil {
				err = addUbuntuFields(root)
			}
		} else {
			c.Source = cloudSchemaURL
			c.Digest = fmt.Sprintf("%x", sha256.Sum256(profiles.CloudSchema))
			root, err = cloudForm("", map[string]*field{})
			if err == nil {
				err = addInstallerFields(root)
			}
			modules, _ := raw["allOf"].([]any)
			for _, entry := range modules {
				ref, _ := entry.(object)["$ref"].(string)
				c.Modules = append(c.Modules, ref)
			}
		}
		if err != nil {
			return nil, err
		}
		c.TopLevel = len(s.Properties)
		profile := profileFor(root)
		c.Rules = maps.Clone(profile.Rules)
		var walk func(*field, string)
		walk = func(f *field, branch string) {
			if f == nil {
				return
			}
			control := f.typ
			switch {
			case f.schema.ReadOnly:
				control = "read-only"
			case f.secret:
				control = "masked"
			case f.schema.Const != nil || profile.Fixed[f.path] != nil:
				control = "fixed"
			case len(f.branches) > 0:
				control = "alternative"
			case f.schema.Enum != nil || f.typ == "boolean":
				control = "select"
			case len(profile.Choices[f.path]) > 0:
				control = "suggest"
			case f.typ == "JSON":
				control = "type menu"
			case f.typ == "object" && len(f.children) == 0 && f.extra == nil:
				control = "open mapping"
			}
			if f.path != "" {
				c.Fields = append(c.Fields, CatalogEntry{f.path, f.typ, control, f.required, branch})
			}
			for _, child := range f.children {
				walk(child, branch)
			}
			walk(f.item, branch)
			walk(f.extra, branch)
			walk(f.wrapped, branch)
			for i, b := range f.branches {
				walk(b, branch+"/"+index(i))
			}
			walk(f.then, branch+"/then")
			walk(f.otherwise, branch+"/else")
		}
		walk(root, "")
		slices.SortStableFunc(c.Fields, func(a, b CatalogEntry) int { return strings.Compare(a.Path, b.Path) })
		result = append(result, c)
	}
	return result, nil
}
