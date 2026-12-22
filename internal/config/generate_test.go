package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const example = "../../examples/config.schema.json"

func fixture(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestGenerate(t *testing.T) {
	t.Setenv("DB_PASSWORD", "ignored")
	t.Setenv("SERVER_PORT", "8888")
	const secret = "true # : multiline\nline two"
	o := Options{Batch: true, Env: true, Output: fixture(t, "old"), Input: fixture(t, `{"server":{"port":9001},"database":{"username":"owner"}}`), Files: []string{"database.password=" + fixture(t, secret+"\r\n")}, Set: []string{"server.tls=true"}}
	if err := Generate(example, o); err != nil {
		t.Fatal(err)
	}
	if err := Validate(example, o.Output); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(o.Output)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("expected private output")
	}
	data, err := read(o.Output)
	if err != nil {
		t.Fatal(err)
	}
	db := data["database"].(object)
	server := data["server"].(object)
	if db["password"] != secret || db["username"] != "owner" || db["engine"] != "postgresql" || server["port"] != 8888 || server["tls"] != true {
		t.Fatal("incorrect merge or types")
	}
	o.Set = []string{"server.port=9090"}
	if err := Generate(example, o); err != nil {
		t.Fatal(err)
	}
	data, err = read(o.Output)
	if err != nil || data["server"].(object)["port"] != 9090 {
		t.Fatal("flag must override environment")
	}
}

func TestNoWrite(t *testing.T) {
	t.Setenv("DB_PASSWORD", "valid-password")
	for name, o := range map[string]Options{
		"missing":            {},
		"invalid":            {Env: true, Set: []string{"server.port=0"}},
		"secret argument":    {Set: []string{"database.password=private-token"}},
		"unknown":            {Env: true, Set: []string{"server.typo=1"}},
		"malformed":          {Input: fixture(t, "private-token: [")},
		"multiple documents": {Input: fixture(t, "{}\n---\n{}")},
		"short secret":       {Files: []string{"database.password=" + fixture(t, "private")}},
		"dry run":            {DryRun: true, Env: true},
	} {
		t.Run(name, func(t *testing.T) {
			o.Batch = true
			o.Output = fixture(t, "original")
			err := Generate(example, o)
			if (err == nil) != o.DryRun || (err != nil && strings.Contains(err.Error(), "private")) {
				t.Fatal("unexpected success, failure, or exposed value")
			}
			if b, err := os.ReadFile(o.Output); err != nil || string(b) != "original" {
				t.Fatal("changed original")
			}
		})
	}
}

func TestJSONSchema(t *testing.T) {
	schema := fixture(t, `{"type":"object","required":["token"],"properties":{"token":{"type":"string","x-sensitive":true,"x-env":"TOKEN","pattern":"^a"}}}`)
	t.Setenv("TOKEN", "private")
	err := Generate(schema, Options{Env: true, Batch: true, DryRun: true})
	if err == nil || !strings.Contains(err.Error(), "pattern") || strings.Contains(err.Error(), "private") {
		t.Fatal("unsafe or missing validation error")
	}
	if Validate(example, fixture(t, "{}")) == nil {
		t.Fatal("validate must not fill missing values")
	}
}

func TestAutoinstallIdentity(t *testing.T) {
	const schema = "../../examples/autoinstall.schema.json"
	o := Options{Batch: true, Output: filepath.Join(t.TempDir(), "autoinstall.yaml"), Set: []string{"identity.hostname=demo-host", "identity.username=demo"}}
	if Generate(schema, o) == nil {
		t.Fatal("missing password accepted")
	}
	o.Files = []string{"identity.password=" + fixture(t, "$6$example$placeholder\n")}
	if err := Generate(schema, o); err != nil {
		t.Fatal(err)
	}
	doc, err := read(o.Output)
	if err != nil {
		t.Fatal(err)
	}
	identity := doc["identity"].(object)
	if doc["version"] != 1 || identity["hostname"] != "demo-host" || identity["username"] != "demo" || identity["password"] != "$6$example$placeholder" {
		t.Fatal("incorrect Autoinstall identity or version")
	}
}

func TestYAMLSchemaInput(t *testing.T) {
	schema := fixture(t, "type: object\nproperties:\n  name:\n    type: string\n")
	if err := Generate(schema, Options{Batch: true, DryRun: true, Set: []string{"name=demo"}}); err != nil {
		t.Fatal(err)
	}
}

func TestComplexFields(t *testing.T) {
	schema := fixture(t, `{
 "type":"object",
 "$defs":{"service":{"type":"object","properties":{
 "auth":{"type":"string","x-sensitive":true},
 "port":{"type":"integer","default":8080}}}},
 "properties":{
 "service":{"$ref":"#/$defs/service"},
 "optional":{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}},
 "proxy":{"type":["string","null"]},
 "flags":{"type":"array","items":{"type":"boolean"}},
 "choice":{"oneOf":[{"type":"boolean"},{"const":"auto"}]},
 "entries":{"type":"array","items":{"anyOf":[{"type":"integer"},{"type":"boolean"}]}},
 "code":{"type":"integer","allOf":[{"minimum":1},{"maximum":3}]},
 "custom":{"type":"string"}
 }}`)
	file := fixture(t, "private")
	o := Options{Batch: true, Output: fixture(t, ""), Sensitive: []string{"custom"},
		Files: []string{"custom=" + file, "service.auth=" + file},
		Set:   []string{"proxy=null", "flags=[true,false]", `choice="auto"`, "entries=[true,1]", "code=2"}}
	if err := Generate(schema, o); err != nil {
		t.Fatal(err)
	}
	doc, err := read(o.Output)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := doc["optional"]; ok {
		t.Fatal("created absent optional section")
	}
	if v, ok := doc["proxy"]; !ok || v != nil || doc["service"].(object)["port"] != 8080 || doc["custom"] != "private" {
		t.Fatal("lost defaults, null or binding")
	}
	for _, bad := range []string{"flags=[1]", "choice=5", "entries=[null]", "code=4", "custom=private", "service.auth=private", "flags=not-json"} {
		invalid := o
		invalid.Set = append(o.Set, bad)
		if err := Generate(schema, invalid); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("invalid override accepted or value disclosed")
		}
	}
}

func TestVersionOnlyCannotReplaceFile(t *testing.T) {
	schema := fixture(t, `{"type":"object","properties":{
 "version":{"type":"integer","minimum":1,"maximum":1},
 "identity":{"type":"object"},"user-data":{"type":"object"},
 "storage":{"type":"object"},"interactive-sections":{"type":"array"},"early-commands":{"type":"array"}}}`)
	dest := fixture(t, "version: 1\n")
	if err := Validate(schema, dest); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{nil, {"version=1"}, {"version=1", "user-data={}"}} {
		err := Generate(schema, Options{Batch: true, Output: dest, Set: args})
		if err == nil || !strings.Contains(err.Error(), "identity") {
			t.Fatal("version-only generation was not blocked")
		}
		if b, err := os.ReadFile(dest); err != nil || string(b) != "version: 1\n" {
			t.Fatal("destination changed")
		}
	}
}
