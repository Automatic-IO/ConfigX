package config

import (
	"encoding/json"

	"github.com/Automatic-IO/ConfigX/profiles"
	js "github.com/santhosh-tekuri/jsonschema/v6"
)

// The installer schema accepts open storage and network mappings. Attach controls
// only to the built-in editor, without changing CLI overrides or validation.
func installerForm(path, kind string) (*field, error) {
	src := profiles.StorageForm
	if kind == "network" {
		src = profiles.NetworkForm
	}
	var raw object
	if err := json.Unmarshal(src, &raw); err != nil {
		return nil, err
	}
	_, schema, err := compileResource(raw, "https://configx.invalid/"+kind+"-form.json")
	if err != nil {
		return nil, err
	}
	form, err := fields(raw, raw, schema, path, false, map[string]*field{}, map[*js.Schema]bool{})
	if err != nil {
		return nil, err
	}
	var mark func(*field)
	mark = func(f *field) {
		f.storage = kind == "storage"
		f.network = kind == "network"
		f.rawEditable = true
		for _, branch := range f.branches {
			mark(branch)
		}
		for _, c := range f.children {
			mark(c)
		}
		if f.extra != nil {
			mark(f.extra)
		}
		if f.item != nil {
			mark(f.item)
		}
	}
	mark(form)
	return form, nil
}
