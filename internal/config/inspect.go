package config

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
)

// DocumentInfo deliberately omits values, defaults and user-provided schema URLs.
type DocumentInfo struct {
	Format   string          `json:"format"`
	Profile  string          `json:"profile"`
	Sections []string        `json:"sections"`
	Inputs   []TemplateInput `json:"inputs,omitempty"`
}
type TemplateInput struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Field   string `json:"field"`
	Secret  bool   `json:"secret,omitempty"`
	Default bool   `json:"has_default,omitempty"`
}

func InspectDocument(schema, path string, template bool) (DocumentInfo, error) {
	var info DocumentInfo
	raw, err := os.ReadFile(path)
	if err != nil {
		return info, err
	}
	data, err := decode(path, raw)
	if err != nil {
		return info, err
	}
	if err = describeDocument(&info, schema, path, raw, data, template); err != nil {
		return info, err
	}
	return info, nil
}

func describeDocument(info *DocumentInfo, schema, path string, raw []byte, data object, template bool) error {
	if template {
		return generate(schema, Options{Input: path, Batch: true, DryRun: true, NoEnvFile: true, template: &TemplateOptions{inspect: info}, snapshot: raw}, true)
	}
	name, _, _, err := resolveSchema(schema, path, raw, data)
	if err != nil {
		return err
	}
	info.describe(name, data, hasCloudHeader(raw))
	return nil
}

func (info *DocumentInfo) describe(schema string, data object, cloud bool) {
	info.Format = "YAML"
	info.Profile = "custom"
	switch schema {
	case UbuntuSource:
		info.Profile = "ubuntu-autoinstall"
	case CloudSource:
		info.Profile = "cloud-init"
	}
	if cloud {
		info.Format = "cloud-config"
	}
	if inner, ok := data["autoinstall"].(object); ok && schema == UbuntuSource {
		data = inner
		if !cloud {
			info.Format = "installation media"
		}
	}
	info.Sections = slices.Sorted(maps.Keys(data))
}

// Check declarations without loading any environment or requiring answers.
// Constraints involving unresolved fields are checked on the rendered document.
func (m *editor) inspectTemplate(info *DocumentInfo) error {
	tmp := *m
	tmp.opts.Batch = true
	tmp.opts.Set = nil
	tmp.opts.Files = nil
	tmp.opts.Env = false
	tmp.opts.envValues = nil
	tmp.opts.template = &TemplateOptions{}
	if err := tmp.startTemplate(TemplateOptions{}); err != nil {
		return err
	}
	t := tmp.template
	inputs := map[string]bool{}
	for _, s := range t.slots {
		for _, p := range s.parts {
			if p.name != "" {
				inputs[s.path] = true
			}
		}
	}
	for _, f := range t.rows {
		_, has := t.defaults[f.key()]
		info.Inputs = append(info.Inputs, TemplateInput{f.key(), f.typ, clean(f.path), f.secret, has})
	}
	for _, issue := range schemaIssues(m.root.schema, tmp.data) {
		path, _, _ := strings.Cut(issue.String(), ": ")
		if inputs[path] && !strings.HasPrefix(issue.reason, "unknown field") {
			continue
		}
		if strings.Contains(issue.reason, "alternative") && slices.ContainsFunc(t.slots, func(s *templateSlot) bool {
			return path == "root" || strings.HasPrefix(s.path, path+".") || strings.HasPrefix(s.path, path+"[")
		}) {
			continue
		}
		return errors.New(issue.String())
	}
	return nil
}

// Runtime shell expressions belong to the target, not ConfigX. Do not
// expand them or reject them when checking ordinary deployment files.
func unresolved(v any, path string) error {
	switch x := v.(type) {
	case object:
		for _, k := range slices.Sorted(maps.Keys(x)) {
			if strings.Contains(k, "${") {
				return errors.New("unresolved placeholder in a mapping key")
			}
			switch joinPath(path, k) {
			case "early-commands", "late-commands", "error-commands", "autoinstall.early-commands", "autoinstall.late-commands", "autoinstall.error-commands", "bootcmd", "runcmd", "user-data.runcmd", "user-data.bootcmd", "autoinstall.user-data.runcmd", "autoinstall.user-data.bootcmd":
				continue
			}
			if err := unresolved(x[k], joinPath(path, k)); err != nil {
				return err
			}
		}
	case []any:
		for i, val := range x {
			if err := unresolved(val, path+"["+index(i)+"]"); err != nil {
				return err
			}
		}
	case string:
		if strings.Contains(x, "${") {
			return fmt.Errorf("%s: unresolved placeholder · fill the template with configx create config --template FILE", clean(path))
		}
	}
	return nil
}

// CopyDocument checks the same bytes that will be published.
func CopyDocument(schema, input, output string, template, force bool) error {
	b, err := os.ReadFile(input)
	if err != nil {
		return err
	}
	data, err := decode(input, b)
	if err != nil {
		return err
	}
	if template {
		err = describeDocument(&DocumentInfo{}, schema, input, b, data, true)
	} else {
		err = validateDocument(schema, input, b, true, "", "", nil)
	}
	if err != nil {
		return err
	}
	if dst, e := os.Stat(output); e == nil {
		if src, e := os.Stat(input); e == nil && os.SameFile(src, dst) {
			return errors.New("choose a destination different from the source")
		}
	}
	return publish(output, b, nil, !force)
}

func SchemaFields(source string) ([]string, error) {
	_, s, err := compile(source)
	if err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(s.Properties)), nil
}

// ExportEnvExample never reads bindings or copies values, including defaults.
// Commented assignments keep unset inputs distinct from explicit empty strings.
func ExportEnvExample(schema, input, output string) error {
	info, err := InspectDocument(schema, input, true)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# Copy to .env and uncomment assignments to supply values. Keep .env private.\n")
	for _, f := range info.Inputs {
		label := "required"
		if f.Default {
			label = "optional, template default"
		}
		if f.Secret {
			label = "secret, keep private"
		}
		fmt.Fprintf(&b, "\n# %s (%s)\n# %s=\n", f.Type, label, f.Name)
	}
	return publish(output, []byte(b.String()), nil, true)
}
