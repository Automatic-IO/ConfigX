package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	js "github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

type object = map[string]any

func read(path string) (object, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return decode(path, b)
}

func decode(path string, b []byte) (object, error) {
	d := yaml.NewDecoder(bytes.NewReader(b))
	var doc yaml.Node
	var data object
	if d.Decode(&doc) != nil || d.Decode(new(yaml.Node)) != io.EOF || !compatible(&doc) || doc.Decode(&data) != nil || data == nil {
		return nil, fmt.Errorf("%s: expected one YAML or JSON object with string keys", path)
	}
	return data, nil
}

// Keep dates as strings and reject non-JSON YAML constructs before decoding.
func compatible(n *yaml.Node) bool {
	switch n.Kind {
	case yaml.AliasNode:
		return false
	case yaml.ScalarNode:
		switch n.ShortTag() {
		case "!!timestamp":
			n.Tag = "!!str"
		case "!!float":
			var v float64
			if n.Decode(&v) != nil || !finite(v) {
				return false
			}
		case "!!str", "!!null", "!!int", "!!bool":
		default:
			return false
		}
	}
	for i, c := range n.Content {
		if !compatible(c) || (n.Kind == yaml.MappingNode && i%2 == 0 && c.ShortTag() != "!!str") {
			return false
		}
	}
	return true
}

type offline struct{}

func (offline) Load(string) (any, error) { return nil, errors.New("external references disabled") }

func compile(path string) (object, *js.Schema, error) {
	raw, uri, err := schemaSource(path)
	if err != nil {
		return nil, nil, err
	}
	return compileResource(raw, uri)
}

func compileResource(raw object, uri string) (object, *js.Schema, error) {
	c := js.NewCompiler()
	c.UseLoader(offline{})
	if err := c.AddResource(uri, raw); err != nil {
		return nil, nil, errors.New("invalid schema resource")
	}
	s, err := c.Compile(uri)
	if err != nil {
		return nil, nil, errors.New("invalid JSON Schema or unresolved reference (external references disabled)")
	}
	return raw, s, nil
}

func Validate(schema, input string) error {
	return ValidateFile(schema, input, false)
}

func ValidateFile(schema, input string, withProfile bool) error {
	return ValidateTarget(schema, input, withProfile, "", "")
}
func ValidateTarget(schema, input string, withProfile bool, iso, release string) error {
	b, err := os.ReadFile(input)
	if err != nil {
		return err
	}
	return validateDocument(schema, input, b, withProfile, iso, release, nil)
}
func validateDocument(schema, input string, b []byte, withProfile bool, iso, release string, sources map[string]string) error {
	data, err := decode(input, b)
	if err != nil {
		return err
	}
	schema, _, s, err := resolveSchema(schema, input, b, data)
	if err != nil {
		return err
	}
	if schema == CloudSource && !hasCloudHeader(b) {
		return errors.New("cloud-init requires a #cloud-config header")
	}
	data, env, err := unwrap(b, data, profileFor(&field{schema: s}).CloudConfigKey)
	if err != nil {
		return err
	}
	if err := env.configure(schema, s); err != nil {
		return err
	}
	env.mediaSources = sources
	if err := env.target(iso, release); err != nil {
		return err
	}
	ready := withProfile || iso != "" || release != ""
	if ready {
		doc := data
		if env.key != "" {
			doc = env.document(data, false)
		}
		if err := unresolved(doc, ""); err != nil {
			return err
		}
	}
	return env.issues(&field{schema: s}, data, ready).err()
}

func (e envelope) write(path string, data any, original []byte) error {
	b, err := e.serialize(data, false)
	if err != nil {
		return errors.New("cannot encode configuration")
	}
	return publish(path, b, original, e.exclusive)
}

func writeConfig(path string, b, original []byte) error {
	return publish(path, b, original, false)
}
func publish(path string, b, original []byte, exclusive bool) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".configx-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if original != nil {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("destination removed or replaced, refusing to overwrite")
		}
		current, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(original, current) {
			return errors.New("file changed while editing, refusing to overwrite")
		}
	}
	if exclusive {
		// FAT-backed USB volumes may not support hard links.
		dst, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%s already exists · choose another output path: %w", path, os.ErrExist)
		}
		if err != nil {
			return err
		}
		_, writeErr := dst.Write(b)
		if err = errors.Join(writeErr, dst.Close()); err != nil {
			os.Remove(path)
		}
		return err
	}
	return os.Rename(f.Name(), path)
}

const draftPattern = "configx-draft-*.yaml"

// DraftSaved stops generation before validation and publication of the requested output.
// Callers must distinguish this result from a completed configuration.
type DraftSaved struct{ Path string }

func (d *DraftSaved) Error() string { return "saved incomplete draft: " + d.Path }

func (e envelope) saveDraft(output string, data any) error {
	b, err := e.serialize(data, false)
	if err != nil {
		return errors.New("cannot encode draft")
	}
	f, err := os.CreateTemp(filepath.Dir(output), draftPattern)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(b)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		os.Remove(f.Name())
		return err
	}
	return &DraftSaved{Path: f.Name()}
}
