package config

import (
	"errors"
	"strings"

	js "github.com/santhosh-tekuri/jsonschema/v6"
)

// Only built-ins opt into the additional schemas. A caller-supplied
// Subiquity schema may target a different version of cloud-init.
func (e *envelope) configure(source string, s *js.Schema) (err error) {
	switch source {
	case UbuntuSource:
		e.ubuntu = s
		_, e.cloud, err = compile(CloudSource)
	case CloudSource:
		e.cloudRoot = true
		e.cloud = s
		_, e.ubuntu, err = compile(UbuntuSource)
	}
	return err
}

func prefixed(list issues, prefix string) issues {
	for i := range list {
		list[i].path = append([]string{prefix}, list[i].path...)
	}
	return list
}

// Check the outer cloud document, the installer settings and target user-data
// independently. Do not interpret user-data as another installer.
func (e envelope) issues(root *field, data object, profile bool) issues {
	checkRoot := func(f *field, v object) issues {
		if profile {
			list := diagnose(f, v)
			if f.schema == e.cloud && e.cloud != nil {
				list = append(list, cloudIssues(v)...)
			}
			if f.schema == e.ubuntu {
				list = append(list, installerIssues(f, v)...)
				if source, ok := v["source"].(object); ok && e.mediaSources != nil {
					if id, ok := source["id"].(string); ok {
						if _, found := e.mediaSources[id]; !found {
							list = append(list, issue{[]string{"source", "id"}, "source unavailable on selected ISO"})
						}
					}
				}
			}
			return list
		}
		return schemaIssues(f.schema, v)
	}
	list := checkRoot(root, data)
	if e.cloud == nil {
		return list
	}
	installer := data
	if e.cloudRoot {
		var ok bool
		installer, ok = data["autoinstall"].(object)
		if !ok {
			return list
		}
		list = append(list, prefixed(checkRoot(&field{schema: e.ubuntu}, installer), "autoinstall")...)
	} else if e.key != "" && !e.media {
		outer := e.document(data, false)
		outerIssues := schemaIssues(e.cloud, outer)
		if profile {
			outerIssues = append(outerIssues, cloudIssues(outer)...)
		}
		for _, item := range outerIssues {
			// Subiquity already checked version and the installer mapping.
			if len(item.path) > 0 && item.path[0] == e.key {
				continue
			}
			list = append(list, issue{append([]string{"cloud-init"}, item.path...), item.reason})
		}
	}
	if nested, ok := installer["user-data"].(object); ok {
		extra := schemaIssues(e.cloud, nested)
		if profile {
			extra = append(extra, cloudIssues(nested)...)
		}
		extra = prefixed(extra, "user-data")
		if e.cloudRoot {
			extra = prefixed(extra, "autoinstall")
		}
		list = append(list, extra...)
	}
	return list
}

// Cloud-init declares empty top-level properties and describes them in
// allOf modules. Build a form from those modules, keeping the original
// schema for final validation. Defaults document cloud-init runtime behavior
// and must not enable modules simply because the user opened the form.
func cloudForm(path string, known map[string]*field) (*field, error) {
	raw, uri, err := schemaSource(CloudSource)
	if err != nil {
		return nil, err
	}
	defs, _ := raw["$defs"].(object)
	props, _ := raw["properties"].(object)
	modules, _ := raw["allOf"].([]any)
	if len(props) == 0 || len(modules) == 0 {
		return nil, errors.New("missing cloud-init form definitions")
	}
	for _, entry := range modules {
		link, _ := entry.(object)
		ref, _ := link["$ref"].(string)
		module, ok := defs[strings.TrimPrefix(ref, "#/$defs/")].(object)
		if !ok {
			return nil, errors.New("missing cloud-init module")
		}
		declared, _ := module["properties"].(object)
		for key, value := range declared {
			if current, ok := props[key].(object); ok && len(current) == 0 {
				props[key] = value
			}
		}
	}
	delete(raw, "allOf")
	stripDefaults(raw)
	raw["type"] = "object"
	_, s, err := compileResource(raw, uri)
	if err != nil {
		return nil, err
	}
	return fields(raw, raw, s, path, path == "", known, map[*js.Schema]bool{})
}

func stripDefaults(value any) {
	switch v := value.(type) {
	case object:
		delete(v, "default")
		for _, child := range v {
			stripDefaults(child)
		}
	case []any:
		for _, child := range v {
			stripDefaults(child)
		}
	}
}

// Attach after applying CLI overrides so --set user-data={...} stays valid.
func addUbuntuFields(root *field) error {
	for i, child := range root.children {
		switch child.key() {
		case "storage", "network":
			form, err := installerForm(child.path, child.key())
			if err != nil {
				return err
			}
			// Preserve the legacy nested Netplan spelling on existing files.
			if child.key() == "network" {
				nested, err := installerForm(child.path+".network", "network")
				if err != nil {
					return err
				}
				form.wrapped = nested
			}
			// The original schema still governs whole-section JSON edits.
			form.schema = child.schema
			root.children[i] = form
		case "user-data":
			form, err := cloudForm(child.path, map[string]*field{})
			if err != nil {
				return err
			}
			form.rawEditable = true
			root.children[i] = form
		}
	}
	return nil
}

// Bound the editor to the same three layers as validation. The target's
// user-data is a cloud document, never a new installer workflow.
func addInstallerFields(root *field) error {
	for i, child := range root.children {
		if child.key() != "autoinstall" {
			continue
		}
		raw, s, err := compile(UbuntuSource)
		if err != nil {
			return err
		}
		form, err := fields(raw, raw, s, child.path, false, map[string]*field{}, map[*js.Schema]bool{})
		if err != nil {
			return err
		}
		if err := addUbuntuFields(form); err != nil {
			return err
		}
		form.rawEditable = true
		root.children[i] = form
		break
	}
	return nil
}
