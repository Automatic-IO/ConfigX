package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDetectBuiltins(t *testing.T) {
	for _, tc := range []struct{ path, body, want string }{
		{"autoinstall.yaml", "version: 1", UbuntuSource},
		{"copy.yml", "version: 1\nidentity: {}", UbuntuSource},
		{"draft", "version: 1", ""},
		{"user-data", "#cloud-config\r\nautoinstall: {version: 1}", UbuntuSource},
		{"autoinstall.yaml", "#cloud-config\nhostname: demo", CloudSource},
		{"copy.yaml", schemaPrefix + ubuntuSchemaURL + "\nversion: 1", UbuntuSource},
		{"copy.yaml", "#cloud-config\n" + schemaPrefix + cloudSchemaURL + "\nautoinstall: {version: 1}", UbuntuSource},
		{"copy.yaml", "script: |\n  " + schemaPrefix + ubuntuSchemaURL, ""},
	} {
		path := filepath.Join(t.TempDir(), tc.path)
		b := []byte(tc.body)
		data, err := decode(path, b)
		if err != nil {
			t.Fatal(err)
		}
		name, _, err := detectSchema(path, b, data)
		if name != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("%s: got %q (%v)", tc.body, name, err)
		}
	}
}

func TestSchemaCommentRoundTrip(t *testing.T) {
	for _, wrapped := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "copy.yaml")
		opts := Options{CloudConfig: wrapped, Batch: true, Output: path, Set: []string{`user-data={"hostname":"demo"}`}}
		if err := Generate(UbuntuSource, opts); err != nil {
			t.Fatal(err)
		}
		prefix := schemaPrefix + ubuntuSchemaURL + "\nversion: 1"
		if wrapped {
			prefix = cloudHeader + "\n" + schemaPrefix + cloudSchemaURL + "\nautoinstall:\n  version: 1"
		}
		if err := ValidateFile("", path, true); err != nil {
			t.Fatal(err)
		}
		if err := Generate(UbuntuSource, Options{Input: path, Output: path, Batch: true, Set: []string{"locale=it_IT.UTF-8"}}); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(path)
		if err != nil || !strings.HasPrefix(string(b), prefix) || strings.Count(string(b), schemaPrefix) != 1 {
			t.Fatal(string(b), err)
		}
	}
}

func TestDetectLocal(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	schema := write("service.schema.json", `{"type":"object","required":["port"],"properties":{"port":{"type":"integer"}}}`)
	if err := Validate("", write("service.yml", "port: 42")); err != nil {
		t.Fatal(err)
	}
	if err := Validate("", write("service.yaml", "port: wrong")); err == nil {
		t.Fatal("ignored schema")
	}
	path := filepath.Join(dir, "other.yaml")
	if err := Generate(schema, Options{Batch: true, Output: path, Set: []string{"port=80"}}); err != nil {
		t.Fatal(err)
	}
	if err := Validate("", path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fixture(t, "{}"), filepath.Join(dir, "link.json")); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"link.json", "../service.schema.json", "https://example.invalid/private.json", "file:///tmp/x.json", "missing.json", "service.schema.json\n" + schemaPrefix + "service.schema.json"} {
		path := write("service.yaml", schemaPrefix+ref+"\nport: 42")
		if err := Validate("", path); err == nil {
			t.Errorf("accepted %q", ref)
		}
		if err := Validate(schema, path); err != nil {
			t.Fatal("explicit schema must win", err)
		}
	}
}

func TestDefaultCommentPolicy(t *testing.T) {
	opts := Options{Output: filepath.Join(t.TempDir(), "service.yaml")}
	for _, tc := range []struct{ source, existing, want string }{
		{UbuntuSource, "", ubuntuSchemaURL},
		{CloudSource, "", cloudSchemaURL},
		{UbuntuSource, "original.json", "original.json"},
		{"https://example.invalid/schema.json?token=private", "", ""},
		{"https://example.invalid/schema.json", "", ""},
		{filepath.Join(filepath.Dir(opts.Output), "service.schema.json"), "", "service.schema.json"},
		{filepath.Join(t.TempDir(), "other.json"), "", ""},
	} {
		got, err := opts.outputComment(tc.source, false, tc.existing, nil)
		if err != nil || got != tc.want {
			t.Errorf("comment %q, want %q (%v)", got, tc.want, err)
		}
	}
}

func TestVentoyTemplateComment(t *testing.T) {
	input := "#cloud-config\n# retain this line\nautoinstall: {version: 1, user-data: {hostname: demo}}\n"
	path := fixture(t, input)
	opts := Options{Input: path, Output: path, Batch: true}
	for range 2 {
		if err := Generate(UbuntuSource, opts); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(path)
		if err != nil || string(b) != cloudModeline+strings.TrimPrefix(input, cloudHeader+"\n") {
			t.Fatal("unexpected template change", err)
		}
		if strings.Contains(string(b), "$$VT_") || strings.Contains(string(b), "VENTOY_META_DATA_SPLIT") {
			t.Fatal("unexpected Ventoy marker")
		}
	}
}
