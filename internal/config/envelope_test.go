package config

import (
	"bytes"
	"os"
	"reflect"
	"strings"
	"testing"
)

const cloudModeline = cloudHeader + "\n" + schemaPrefix + cloudSchemaURL + "\n"

func TestCloudConfig(t *testing.T) {
	schema := fixture(t, `{"type":"object","properties":{
 "version":{"type":"integer","const":1},"identity":{"type":"object"},"storage":{"type":"object"},
 "early-commands":{"type":"array"},"interactive-sections":{"type":"array"},"user-data":{"type":"object"}},"required":["version"]}`)
	input := fixture(t, "version: 1\nuser-data: {users: [default]}\n")
	o := Options{Input: input, Output: input, Batch: true, CloudConfig: true}
	if err := Generate(schema, o); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(input)
	if err != nil || !bytes.HasPrefix(b, []byte(cloudModeline+"autoinstall:")) {
		t.Fatal("missing wrapper")
	}
	if err := ValidateFile(schema, input, true); err != nil {
		t.Fatal(err)
	}
	b = append(b, []byte("other: hidden-sibling\n")...)
	if err := os.WriteFile(input, b, 0600); err != nil {
		t.Fatal(err)
	}
	o.Set = []string{`early-commands=["true"]`}
	o.CloudConfig = false
	if err := Generate(schema, o); err != nil {
		t.Fatal(err)
	}
	b, err = os.ReadFile(input)
	if err != nil || bytes.Count(b, []byte("autoinstall:")) != 1 {
		t.Fatal("double wrapped")
	}
	doc, err := read(input)
	if err != nil || doc["other"] != "hidden-sibling" {
		t.Fatal("sibling lost")
	}
	inner, env, err := unwrap(b, doc, "autoinstall")
	if err != nil || !reflect.DeepEqual(inner["early-commands"], []any{"true"}) {
		t.Fatal("wrong mapping updated")
	}
	m := newEditor(editorRoot(t, schema), inner, Options{envelope: env})
	view := strings.Join(m.previewLines(), "\n")
	if !strings.HasPrefix(view, "#cloud-config") || strings.Contains(view, "hidden-sibling") || strings.Contains(view, "default") {
		t.Fatal("unsafe or missing preview")
	}
	if err := ValidateFile(schema, fixture(t, "#cloud-config\nversion: 1\n"), true); err == nil {
		t.Fatal("missing mapping accepted")
	}
	if err := Generate(example, Options{CloudConfig: true, Batch: true, DryRun: true}); err == nil {
		t.Fatal("unrelated schema accepted")
	}
}

func TestUbuntuVersionFirst(t *testing.T) {
	root := editorRoot(t, UbuntuSource)
	data := object{"version": 1, "locale": "en_US.UTF-8"}
	input := fixture(t, "locale: en_US.UTF-8\nversion: 1\nuser-data: {users: [default]}\n")
	for _, cloud := range []bool{false, true} {
		o := Options{Input: input, Output: t.TempDir() + "/output.yaml", Batch: true, CloudConfig: cloud}
		o.envelope.comment = ubuntuSchemaURL
		prefix := schemaPrefix + ubuntuSchemaURL + "\nversion: 1\nlocale: en_US.UTF-8"
		if cloud {
			o.envelope.key = "autoinstall"
			o.envelope.comment = cloudSchemaURL
			prefix = cloudModeline + "autoinstall:\n  version: 1\n  locale: en_US.UTF-8"
		}
		m := newEditor(root, data, o)
		if got := strings.Join(m.previewLines(), "\n"); got != prefix {
			t.Fatalf("preview: %s", got)
		}
		if err := Generate(UbuntuSource, o); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(o.Output)
		if err != nil || !strings.HasPrefix(string(b), prefix+"\n") {
			t.Fatalf("output: %s (%v)", b, err)
		}
	}
}
