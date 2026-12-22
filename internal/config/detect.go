package config

import (
	"bytes"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	js "github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	schemaPrefix    = "# yaml-language-server: $schema="
	ubuntuSchemaURL = "https://raw.githubusercontent.com/canonical/subiquity/main/autoinstall-schema.json"
	cloudSchemaURL  = "https://raw.githubusercontent.com/canonical/cloud-init/main/cloudinit/config/schemas/schema-cloud-config-v1.json"
)

// Only inspect leading comments, never text inside YAML values.
func schemaHint(raw []byte) (string, error) {
	var hint string
	for line := range bytes.Lines(raw) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		if line[0] != '#' {
			break
		}
		if value, ok := bytes.CutPrefix(line, []byte(schemaPrefix)); ok {
			if hint != "" || len(value) == 0 {
				return "", errors.New("expected one nonempty schema comment · specify --schema")
			}
			hint = string(value)
		}
	}
	return hint, nil
}

// A document can select a nearby schema, never an arbitrary URL or a
// file outside its directory. OpenRoot also confines symlink resolution.
func nearbySchema(path, ref string) (object, error) {
	u, err := url.Parse(ref)
	if err != nil || u.Scheme != "" || u.Host != "" || u.RawQuery != "" || u.Fragment != "" || !filepath.IsLocal(u.Path) || !strings.EqualFold(filepath.Ext(u.Path), ".json") {
		return nil, errors.New("automatic schema references must be relative JSON files inside the YAML directory · use --schema for other sources")
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Stat(u.Path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("expected a regular JSON schema file")
	}
	f, err := root.Open(u.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxSchemaBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxSchemaBytes {
		return nil, errors.New("local schema exceeds 8 MiB")
	}
	return decode(u.Path, b)
}

var ErrSchemaRequired = errors.New("cannot detect schema · use --profile NAME or --schema PATH")

func detectSchema(path string, b []byte, data object) (string, object, error) {
	hint, err := schemaHint(b)
	if err != nil {
		return "", nil, err
	}
	switch hint {
	case ubuntuSchemaURL:
		if hasCloudHeader(b) {
			return "", nil, errors.New("cloud-config requires the cloud-init schema comment · use --schema to override")
		}
		return UbuntuSource, nil, nil
	case cloudSchemaURL:
		if !hasCloudHeader(b) {
			return CloudSource, nil, nil
		}
	case "":
	default:
		raw, err := nearbySchema(path, hint)
		return hint, raw, err
	}
	if hasCloudHeader(b) {
		// The modeline describes the outer document. Open the installer within it.
		if _, ok := data["autoinstall"]; ok {
			return UbuntuSource, nil, nil
		}
		return CloudSource, nil, nil
	}
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	if strings.EqualFold(ext, ".yaml") || strings.EqualFold(ext, ".yml") {
		ref := (&url.URL{Path: strings.TrimSuffix(base, ext) + ".schema.json"}).String()
		raw, err := nearbySchema(path, ref)
		if !errors.Is(err, os.ErrNotExist) {
			return ref, raw, err
		}
	}
	switch strings.ToLower(base) {
	case "autoinstall.yaml", "autoinstall.yml":
		return UbuntuSource, nil, nil
	}
	if ai, ok := data["autoinstall"].(object); ok && ai["version"] == 1 && len(data) == 1 {
		return UbuntuSource, nil, nil
	}
	if data["version"] == 1 {
		for _, key := range []string{"identity", "user-data", "interactive-sections", "early-commands", "late-commands", "refresh-installer"} {
			if _, ok := data[key]; ok {
				return UbuntuSource, nil, nil
			}
		}
	}
	return "", nil, ErrSchemaRequired
}

func resolveSchema(source, path string, b []byte, data object) (string, object, *js.Schema, error) {
	if source == "" {
		name, raw, err := detectSchema(path, b, data)
		if err != nil {
			return "", nil, nil, err
		}
		if raw != nil {
			obj, s, err := compileResource(raw, "https://configx.invalid/schema")
			return name, obj, s, err
		}
		source = name
	}
	obj, s, err := compile(source)
	return source, obj, s, err
}

func (o Options) outputComment(source string, detected bool, existing string, hintErr error) (string, error) {
	if o.Media {
		return "", nil
	}
	// Preserve existing modelines on edits, including when additions are disabled.
	if o.SchemaComment != nil && !*o.SchemaComment {
		return existing, nil
	}
	automatic := o.SchemaComment == nil
	if automatic && !o.CloudConfig && (existing != "" || hintErr != nil) {
		return existing, nil
	}
	if o.envelope.media {
		return "", nil
	}
	if o.envelope.key != "" || source == CloudSource {
		return cloudSchemaURL, nil
	}
	if source == UbuntuSource {
		return ubuntuSchemaURL, nil
	}
	if detected {
		return source, nil // Already relative to the YAML file.
	}
	if automatic && strings.Contains(source, "://") {
		return "", nil
	}
	ref, err := schemaReference(source, o.Output)
	if automatic && err != nil {
		return "", nil
	}
	return ref, err
}

func schemaReference(source, output string) (string, error) {
	if strings.Contains(source, "://") {
		u, err := url.Parse(source)
		if err != nil || u.User != nil || u.RawQuery != "" {
			return "", errors.New("cannot embed a private schema URL")
		}
		return source, nil
	}
	src, err := filepath.Abs(source)
	if err != nil {
		return "", err
	}
	dst, err := filepath.Abs(filepath.Dir(output))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(dst, src)
	if err != nil || !filepath.IsLocal(rel) || !strings.EqualFold(filepath.Ext(rel), ".json") {
		return "", errors.New("--schema-comment needs a JSON schema inside the output directory")
	}
	return (&url.URL{Path: filepath.ToSlash(rel)}).String(), nil
}

// Adding the first modeline alone need not reformat the user's YAML.
func insertSchemaComment(original []byte, ref string) []byte {
	first, _, _ := bytes.Cut(original, []byte("\n"))
	newline := "\n"
	if bytes.HasSuffix(first, []byte("\r")) {
		newline = "\r\n"
	}
	offset := 0
	if hasCloudHeader(original) {
		offset = len(first) + 1
	}
	out := bytes.Clone(original[:offset])
	out = append(out, schemaPrefix+ref+newline...)
	return append(out, original[offset:]...)
}

// Recompute a local reference for Save As. A stale relative path could
// select a different schema in the destination directory.
func (o *Options) rebaseTemplateComment(source string, detected bool) {
	if source == UbuntuSource || source == CloudSource || strings.Contains(source, "://") {
		return
	}
	if detected {
		ref, err := url.PathUnescape(source)
		if err != nil {
			o.envelope.comment = ""
			return
		}
		source = filepath.Join(filepath.Dir(o.Input), ref)
	}
	o.envelope.comment, _ = schemaReference(source, o.Output)
}
