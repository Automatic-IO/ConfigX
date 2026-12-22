package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func templateFile(t *testing.T, dir, name, data string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTemplateRoundTrip(t *testing.T) {
	dir := t.TempDir()
	const seed = `#cloud-config
# keep this note
autoinstall:
  version: 1
  identity:
    hostname: machine
    username: worker
    password: $6$salt$synthetic
  storage:
    layout:
      name: lvm
      match:
        serial: SSD
  packages:
    - curl
  late-commands:
    - 'echo ${HOME}'
`
	src := templateFile(t, dir, "base.yaml", seed)
	dst := filepath.Join(dir, "install.template.yaml")
	create := TemplateOptions{Create: true, Variables: []string{"identity.hostname=HOST", "storage.layout.match.serial=DISK", "packages[0]=PKG"}}
	if err := Template("", src, create, Options{Output: dst, Batch: true}); err == nil {
		t.Fatal("fixed password exported")
	}
	create.Variables = append(create.Variables, "identity.password=HASH")
	if err := Template("", src, create, Options{Output: dst, Batch: true}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(dst)
	if err != nil || !strings.HasPrefix(string(b), cloudModeline) || !strings.Contains(string(b), "# keep this note") || strings.Contains(string(b), "synthetic") || !strings.Contains(string(b), "$${HOME}") {
		t.Fatal("template lost metadata, embedded a credential or expanded shell text")
	}
	templateFile(t, dir, ".env", "HOST=from-file\nDISK=Drive1\nPKG=vim\nHASH='$6$salt$replacement'\n")
	t.Setenv("HOST", "from-system")
	if err := Template("", dst, TemplateOptions{}, Options{Batch: true, Env: true}); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "install.yaml")
	data, err := read(out)
	if err != nil {
		t.Fatal(err)
	}
	ai := data["autoinstall"].(object)
	id := ai["identity"].(object)
	if id["hostname"] != "from-file" || id["password"] != "$6$salt$replacement" || ai["late-commands"].([]any)[0] != "echo ${HOME}" || ai["packages"].([]any)[0] != "vim" {
		t.Fatal("wrong substitutions")
	}
	for _, path := range []string{out, src, dst} {
		if err := Template("", dst, TemplateOptions{}, Options{Batch: true, Output: path}); err == nil {
			t.Fatal("overwrote existing file")
		}
	}
	if bytes, _ := os.ReadFile(src); string(bytes) != seed {
		t.Fatal("source changed")
	}
}

func TestTemplateInputs(t *testing.T) {
	dir := t.TempDir()
	templateFile(t, dir, "service.schema.json", `{"type":"object","properties":{"port":{"type":"integer","minimum":1},"tls":{"type":"boolean"},"host":{"type":"string"},"note":{"type":"string"},"password":{"type":"string"}}}`)
	path := templateFile(t, dir, "service.template.yaml", `# yaml-language-server: $schema=service.schema.json
host: ${NAME}
note: hello-${NAME}-${NAME}-$${SHELL}
port: ${PORT:-8080}
tls: ${TLS}
password: ${SECRET}
`)
	t.Setenv("NAME", "system")
	t.Setenv("TLS", "false")
	templateFile(t, dir, ".env", "export NAME='file #1'\r\nTLS=true # yes\nSECRET='$6$literal$hash'\n")
	o := Options{Batch: true, Env: true, Set: []string{"NAME=host: #yaml\nother: value"}}
	if err := Template("", path, TemplateOptions{}, o); err != nil {
		t.Fatal(err)
	}
	data, err := read(filepath.Join(dir, "service.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	name := "host: #yaml\nother: value"
	if len(data) != 5 || data["host"] != name || data["note"] != "hello-"+name+"-"+name+"-${SHELL}" || data["tls"] != true || data["port"] != 8080 || data["password"] != "$6$literal$hash" {
		t.Fatal("type or escaping failure")
	}
	for _, bad := range []Options{{NoEnvFile: true}, {EnvFile: filepath.Join(dir, "missing")}, {Set: []string{"PORT=0"}}, {Set: []string{"SECRET=private-secret"}}, {Set: []string{"UNKNOWN=value"}}} {
		bad.Batch, bad.DryRun = true, true
		if err := Template("", path, TemplateOptions{}, bad); err == nil || strings.Contains(err.Error(), "private-secret") {
			t.Fatal("unsafe or missing error")
		}
	}
}

func TestEnvFileGeneration(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	schema := templateFile(t, dir, "schema.json", `{"type":"object","properties":{"optional":{"type":"object","properties":{"port":{"type":"integer","x-env":"APP_PORT"}}}}}`)
	t.Setenv("APP_PORT", "5678")
	templateFile(t, dir, ".env", "APP_PORT=1234\n")
	other := templateFile(t, dir, "other.env", "APP_PORT=9012\n")
	for _, tc := range []struct {
		o    Options
		want int
	}{
		{Options{}, 1234}, {Options{Env: true}, 1234}, {Options{Env: true, NoEnvFile: true}, 5678}, {Options{EnvFile: other}, 9012}, {Options{Set: []string{"optional.port=42"}}, 42},
	} {
		tc.o.Output, tc.o.Batch = "out.yaml", true
		if err := Generate(schema, tc.o); err != nil {
			t.Fatal(err)
		}
		v, err := read("out.yaml")
		if err != nil || v["optional"].(object)["port"] != tc.want {
			t.Fatal("wrong env precedence")
		}
	}
	if os.Getenv("APP_PORT") != "5678" {
		t.Fatal("changed process environment")
	}
	templateFile(t, dir, ".env", "APP_PORT=\"private-broken\n")
	if err := Generate(schema, Options{Batch: true, DryRun: true}); err == nil || strings.Contains(err.Error(), "private-broken") {
		t.Fatal("dotenv error leaked input")
	}
}

func TestTemplateForm(t *testing.T) {
	m := ubuntuEditor(t, object{"version": 1, "locale": "${LANGUAGE}", "identity": object{"hostname": "${HOST}", "username": "${USER}", "password": "${HASH}"}})
	if err := m.startTemplate(TemplateOptions{}); err != nil {
		t.Fatal(err)
	}
	if len(m.rows) != 4 {
		t.Fatal("wrong question count")
	}
	selectRow(t, m, "LANGUAGE")
	press(m, "enter")
	if m.mode != options {
		t.Fatal("missing locale options")
	}
	press(m, "en_US.UTF-8", "enter")
	selectRow(t, m, "HOST")
	press(m, "enter", "demo", "enter")
	press(m, "f9", templateFile(t, t.TempDir(), "custom.env", "HOST=other\nUSER=tester\nHASH='$6$salt$synthetic'\n"), "enter")
	if strings.Contains(m.View(), "synthetic") || m.data["identity"].(object)["hostname"] != "demo" {
		t.Fatal("secret exposed or manual answer replaced")
	}
	press(m, "ctrl+s")
	if m.mode != review || strings.Contains(m.View(), "synthetic") {
		t.Fatal("review failed", m.message)
	}
	press(m, "esc", "f8")
	if m.template != nil || m.current().key() != "version" {
		t.Fatal("full editor not restored")
	}
}

func TestTemplateRejections(t *testing.T) {
	dir := t.TempDir()
	schema := templateFile(t, dir, "test.json", `{"type":"object","properties":{"name":{"type":"string"},"count":{"type":"integer"},"token":{"type":"string"}}}`)
	for _, doc := range []string{"name: ${BAD-NAME}", "name: ${EMPTY", "name: ${X}\ncount: ${X}", "count: abc-${N}", "name: ${X}\ntoken: ${X}", "token: ${X:-private-default}", "name: ${X:-a}-${X:-b}", "${KEY}: value"} {
		path := templateFile(t, dir, "input.yaml", doc)
		err := Template(schema, path, TemplateOptions{}, Options{Batch: true, DryRun: true})
		if err == nil || strings.Contains(err.Error(), "private-default") {
			t.Fatal("missing or unsafe error")
		}
	}
}

func TestTemplateCancelAndOrdinaryEdit(t *testing.T) {
	data := object{"version": 1, "identity": object{"hostname": "fixed", "username": "demo", "password": "$6$salt$synthetic"}, "late-commands": []any{"echo ${HOME}"}}
	m := ubuntuEditor(t, data)
	openRow(t, m, "identity")
	press(m, "f10")
	if m.template == nil || strings.Contains(m.View(), "synthetic") {
		t.Fatal("missing author form or unmasked password")
	}
	press(m, " ", "esc")
	if m.template != nil || m.section.key() != "identity" || m.data["identity"].(object)["hostname"] != "fixed" || m.data["late-commands"].([]any)[0] != "echo ${HOME}" {
		t.Fatal("cancelling modified the input")
	}
}

func TestTemplateLocalEnvIsolation(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	templateFile(t, dir, ".env", "NAME=unrelated\n")
	t.Setenv("NAME", "system")
	other := t.TempDir()
	path := templateFile(t, other, "app.template.yaml", "name: ${NAME}\n")
	schema := templateFile(t, other, "app.schema.json", `{"type":"object","properties":{"name":{"type":"string"}}}`)
	if err := Template(schema, path, TemplateOptions{}, Options{Batch: true, DryRun: true}); err == nil {
		t.Fatal("read unrelated environment")
	}
	if err := Template(schema, path, TemplateOptions{}, Options{Batch: true, DryRun: true, Env: true}); err != nil {
		t.Fatal(err)
	}
	templateFile(t, other, ".env", "NAME=local\n")
	if err := Template(schema, path, TemplateOptions{}, Options{Batch: true, DryRun: true, NoEnvFile: true}); err == nil {
		t.Fatal("ignored opt-out")
	}
	if err := Template(schema, path, TemplateOptions{}, Options{Batch: true, Output: filepath.Join(dir, "other.yaml")}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("other.yaml")
	if err != nil || string(b) != "name: local\n" {
		t.Fatal("expected adjacent file only and no stale schema reference")
	}
}

func TestResumeTemplateAnswers(t *testing.T) {
	m := ubuntuEditor(t, object{"version": 1, "identity": object{"hostname": "${HOST:-demo}", "username": "worker", "password": "${HASH}"}})
	m.opts.envValues = map[string]string{"HASH": "$6$salt$synthetic", "UNUSED": "invisible"}
	if err := m.startTemplate(TemplateOptions{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.View(), "UNUSED") || strings.Contains(m.View(), "invisible") {
		t.Fatal("unused key handling")
	}
	press(m, "f8")
	m.data["locale"] = "fr_FR.UTF-8"
	m.data["identity"].(object)["hostname"] = "changed"
	press(m, "f8")
	if m.template == nil || m.template.answers["HOST"] != "changed" || m.template.sources["HOST"] != "Manual" || m.template.sources["HASH"] != "Env file" {
		t.Fatal(m.message)
	}
	selectRow(t, m, "HOST")
	press(m, "enter")
	m.box.SetValue("another")
	press(m, "enter")
	if m.data["locale"] != "fr_FR.UTF-8" || m.data["identity"].(object)["hostname"] != "another" {
		t.Fatal("edits lost")
	}
	press(m, "ctrl+s", "f3")
	if m.mode != changes || strings.Contains(m.View(), "synthetic") {
		t.Fatal("template diff")
	}
	press(m, "esc", "esc", "f8", "f8")
	if m.template == nil || m.template.answers["HOST"] != "another" {
		t.Fatal("repeated switch")
	}
}

func TestTemplateSwitchConflict(t *testing.T) {
	m := ubuntuEditor(t, object{"version": 1, "identity": object{"hostname": "${NAME:-demo}", "username": "${NAME:-demo}"}})
	if err := m.startTemplate(TemplateOptions{}); err != nil {
		t.Fatal(err)
	}
	press(m, "f8")
	m.data["identity"].(object)["hostname"] = "changed"
	press(m, "f8")
	if m.template != nil || !strings.Contains(m.message, "undo") || m.data["identity"].(object)["hostname"] != "changed" {
		t.Fatal("conflict lost")
	}
}
func TestTemplateSecretExpressionAndNestedPrivacy(t *testing.T) {
	m := ubuntuEditor(t, object{"version": 1, "identity": object{"password": "${LOGIN_HASH}"}, "user-data": object{"hostname": "labhost", "timezone": "Europe/Rome", "password": "synthetic-private", "users": []any{object{"name": "synthetic-user"}}}})
	for _, text := range []string{strings.Join(m.previewLines(), ""), strings.Join(m.diff(), ""), strings.Join(m.reviewRows(), "")} {
		if strings.Contains(text, "synthetic") || !strings.Contains(text, "labhost") || !strings.Contains(text, "Europe/Rome") {
			t.Fatalf("nested privacy: %s", text)
		}
	}
	if err := m.startTemplate(TemplateOptions{Edit: true}); err != nil {
		t.Fatal(err)
	}
	selectRow(t, m, "identity.password")
	if !strings.Contains(m.View(), "${LOGIN_HASH}") || strings.Contains(m.View(), "synthetic-private") {
		t.Fatal("credential expression", m.View())
	}
	press(m, "enter")
	m.box.SetValue("unsafe-raw-password")
	if strings.Contains(m.View(), "unsafe-raw-password") {
		t.Fatal("raw input shown")
	}
}

func TestEnvironmentExampleAndUnusedNames(t *testing.T) {
	dir := t.TempDir()
	schema := templateFile(t, dir, "app.json", `{"type":"object","properties":{"name":{"type":"string"},"password":{"type":"string","writeOnly":true},"token":{"type":"string"},"tag":{"type":"string"}}}`)
	path := templateFile(t, dir, "app.template.yaml", "name: ${NAME:-private-default}\ntag: ${NAME}\npassword: ${PASSWORD}\ntoken: ${TOKEN}\n")
	out := filepath.Join(dir, ".env.example")
	templateFile(t, dir, ".env", "STALE=private-stale\n")
	if err := ExportEnvExample(schema, path, out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil || strings.Contains(string(b), "private-") || strings.Count(string(b), "# NAME=") != 1 || !strings.Contains(string(b), "# PASSWORD=") {
		t.Fatal("example content")
	}
	var unused []string
	err = Template(schema, path, TemplateOptions{}, Options{Batch: true, DryRun: true, UnusedEnv: func(names []string) { unused = names }})
	if err == nil || !strings.Contains(err.Error(), "PASSWORD") || !strings.Contains(err.Error(), "TOKEN") || strings.Join(unused, ",") != "STALE" {
		t.Fatal("missing or unused inputs", err, unused)
	}
}
