// Package profiles holds optional, schema-matched presentation and generation rules.
package profiles

import (
	"embed"
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

//go:embed */profile.yaml */choices.yaml
var files embed.FS

type Profile struct {
	Interactive                                []string
	OutputOrder                                map[string][]string          `yaml:"outputOrder"`
	ChoicesFile                                string                       `yaml:"choicesFile"`
	Choices                                    map[string]map[string]string `yaml:"-"`
	CloudConfigKey                             string                       `yaml:"cloudConfigKey"`
	Title                                      string
	Match, Suggested, Private, Inline, Visible []string
	Alternatives                               map[string][]string
	Fixed                                      map[string]any
	Hints, Rules                               map[string]string
	RequireAny                                 []string `yaml:"requireAny"`
	WarningUnless                              string   `yaml:"warningUnless"`
	Warning                                    string
}

var builtins = load()

func load() []*Profile {
	dirs, err := files.ReadDir(".")
	if err != nil {
		panic(err)
	}
	var result []*Profile
	for _, dir := range dirs {
		b, err := files.ReadFile(dir.Name() + "/profile.yaml")
		if err != nil {
			panic(err)
		}
		var p Profile
		dec := yaml.NewDecoder(strings.NewReader(string(b)))
		dec.KnownFields(true)
		if err := dec.Decode(&p); err != nil {
			panic(err)
		}
		if p.ChoicesFile != "" {
			data, err := files.ReadFile(p.ChoicesFile)
			if err != nil {
				panic(err)
			}
			if err := yaml.Unmarshal(data, &p.Choices); err != nil {
				panic(err)
			}
		}
		result = append(result, &p)
	}
	return result
}

func Match(keys []string) *Profile {
	for _, p := range builtins {
		if len(p.Match) > 0 && !slices.ContainsFunc(p.Match, func(k string) bool { return !slices.Contains(keys, k) }) {
			return p
		}
	}
	return &Profile{}
}

func (p *Profile) PrivatePath(path string) bool {
	for _, k := range p.Private {
		if path == k || strings.HasPrefix(path, k+".") || strings.HasPrefix(path, k+"[") {
			return true
		}
	}
	return false
}

func (p *Profile) Check(path string, v any) error {
	rule := p.Rules[path]
	if rule == "" {
		return nil
	}
	text, _ := v.(string)
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("%s is required", path)
	}
	switch rule {
	case "nonblank":
	case "password-hash":
		if !strings.HasPrefix(text, "$") || strings.Count(text, "$") < 3 || strings.HasSuffix(text, "$") || strings.ContainsAny(text, " \t\r\n") {
			return fmt.Errorf("%s needs a precomputed password hash, e.g. from openssl passwd -6", path)
		}
	default:
		return fmt.Errorf("unknown profile rule %q", rule)
	}
	return nil
}

type Issue struct {
	Path    []string
	Message string
}

func (p *Profile) Validate(data map[string]any) error {
	if issues := p.Issues(data); len(issues) > 0 {
		return fmt.Errorf("%s", issues[0].Message)
	}
	return nil
}

func (p *Profile) Issues(data map[string]any) []Issue {
	var issues []Issue
	if len(p.RequireAny) > 0 {
		found := false
		for _, key := range p.RequireAny {
			if section, _ := data[key].(map[string]any); len(section) > 0 {
				found = true
			}
		}
		if !found {
			issues = append(issues, Issue{[]string{p.RequireAny[0]}, fmt.Sprintf("configure %s before saving", strings.Join(p.RequireAny, " or provide non-empty "))})
		}
	}
	for _, path := range slices.Sorted(maps.Keys(p.Rules)) {
		parts := strings.Split(path, ".")
		if _, ok := data[parts[0]]; !ok {
			continue
		}
		var v any = data
		for _, key := range parts {
			obj, _ := v.(map[string]any)
			v = obj[key]
		}
		if err := p.Check(path, v); err != nil {
			issues = append(issues, Issue{parts, err.Error()})
		}
	}
	return issues
}

// UbuntuSchema is the offline snapshot of Canonical's Subiquity autoinstall-schema.json.
//
//go:embed ubuntu-autoinstall/subiquity.schema.json
var UbuntuSchema []byte

// CloudSchema is Canonical's cloud-init Draft 4 schema.
//
//go:embed cloud-init/schema.json
var CloudSchema []byte

// StorageForm supplies editor controls for Subiquity's open storage mapping.
//
//go:embed ubuntu-autoinstall/storage-form.json
var StorageForm []byte

// NetworkForm supplies Netplan controls for Ubuntu installer interfaces.
//
//go:embed ubuntu-autoinstall/network-form.json
var NetworkForm []byte
