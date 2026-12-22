package config

import (
	"os"
	"strings"
	"testing"
)

func TestCloudInitDocument(t *testing.T) {
	out := fixture(t, "unchanged")
	opts := Options{Output: out, Batch: true, Set: []string{"hostname=demo", "package_update=true", `packages=["curl"]`}}
	if err := Generate(CloudSource, opts); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil || string(b) != cloudModeline+"hostname: demo\npackage_update: true\npackages:\n  - curl\n" {
		t.Fatalf("unexpected defaults or wrapper: %s (%v)", b, err)
	}
	if err := ValidateFile(CloudSource, out, true); err != nil {
		t.Fatal(err)
	}
	if err := Validate(CloudSource, fixture(t, "hostname: demo\n")); err == nil {
		t.Fatal("missing header accepted")
	}
	opts.Input = out
	opts.Set = []string{"password=private"}
	if err := Generate(CloudSource, opts); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal("password override not protected")
	}
	if after, _ := os.ReadFile(out); string(b) != string(after) {
		t.Fatal("replaced existing document")
	}
}

func TestCloudValidationLayers(t *testing.T) {
	const seed = "#cloud-config\nautoinstall:\n  version: 1\n  user-data:\n    timezone: Europe/Rome\n"
	for _, source := range []string{CloudSource, UbuntuSource} {
		for _, tc := range []struct{ body, want string }{
			{seed + "hostname: demo\n", ""},
			{seed + "hostname: [private]\n", "hostname"},
			{strings.Replace(seed, "version: 1", "version: 3", 1), "version"},
			{strings.Replace(seed, "Europe/Rome", "[private]", 1), "user-data.timezone"},
			{strings.Replace(seed, "timezone", "typo", 1), "user-data.typo"},
			{"#cloud-config\nautoinstall:\n  version: 1\n", "identity"},
		} {
			err := ValidateFile(source, fixture(t, tc.body), true)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private")) {
				t.Errorf("%s wanted %q, got %v", source, tc.want, err)
			}
		}
	}
	if err := Validate(UbuntuSource, fixture(t, "version: 1\nuser-data: {timezone: [invalid]}\n")); err == nil {
		t.Fatal("standalone target cloud-init was not checked")
	}
	out := fixture(t, "keep")
	if err := Generate(UbuntuSource, Options{Batch: true, Output: out, CloudConfig: true, Set: []string{`user-data={"typo":1}`}}); err == nil {
		t.Fatal("invalid nested data saved")
	}
	if b, _ := os.ReadFile(out); string(b) != "keep" {
		t.Fatal("destination replaced")
	}
}

func TestNestedCloudEditor(t *testing.T) {
	root := editorRoot(t, UbuntuSource)
	if err := addUbuntuFields(root); err != nil {
		t.Fatal(err)
	}
	o := Options{envelope: envelope{key: "autoinstall"}}
	if err := o.envelope.configure(UbuntuSource, root.schema); err != nil {
		t.Fatal(err)
	}
	m := newEditor(root, object{"version": 1}, o)
	openRow(t, m, "user-data")
	openRow(t, m, "hostname")
	press(m, "target-host", "enter", "esc", "r")
	if len(m.problems()) != 0 || m.data["user-data"].(object)["hostname"] != "target-host" {
		t.Fatal("target edit failed", m.problems())
	}
	for _, view := range []string{strings.Join(m.reviewRows(), ""), strings.Join(m.previewLines(), ""), strings.Join(m.diff(), "")} {
		if !strings.Contains(view, "target-host") {
			t.Fatal("missing nested hostname")
		}
	}
}

func TestCloudEditorPrivacy(t *testing.T) {
	form, err := cloudForm("", map[string]*field{})
	if err != nil {
		t.Fatal(err)
	}
	data := object{"users": []any{object{"name": "demo", "passwd": "private-hash"}}, "password": "private-password", "write_files": []any{object{"path": "/tmp/test", "content": "private-file"}}}
	m := newEditor(form, data, Options{envelope: envelope{cloudRoot: true}})
	if m.current().key() != "autoinstall" || len(m.rows) < 90 {
		t.Fatal("missing cloud modules")
	}
	press(m, "r")
	if strings.Contains(m.View()+strings.Join(m.previewLines(), "\n")+strings.Join(m.diff(), "\n"), "private-") {
		t.Fatal("cloud credentials visible")
	}
}

func TestCloudInstallerEditor(t *testing.T) {
	form, err := cloudForm("", map[string]*field{})
	if err != nil {
		t.Fatal(err)
	}
	if err := addInstallerFields(form); err != nil {
		t.Fatal(err)
	}
	_, form.schema, err = compile(CloudSource)
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{}
	if err := opts.envelope.configure(CloudSource, form.schema); err != nil {
		t.Fatal(err)
	}
	m := newEditor(form, object{"hostname": "outer", "autoinstall": object{"version": 1, "locale": "en_US.UTF-8"}}, opts)
	openRow(t, m, "autoinstall")
	openRow(t, m, "user-data")
	openRow(t, m, "hostname")
	press(m, "inner", "enter", "esc", "esc", "r")
	if len(m.problems()) != 0 {
		t.Fatal(m.problems())
	}
	b, err := m.opts.envelope.serialize(m.data, false)
	if err != nil || !strings.HasPrefix(string(b), "#cloud-config\nautoinstall:\n  version: 1\n") || !strings.Contains(string(b), "    hostname: inner\n") || !strings.Contains(string(b), "\nhostname: outer\n") {
		t.Fatal(string(b), err)
	}
	for _, view := range []string{strings.Join(m.previewLines(), "\n"), strings.Join(m.diff(), "\n")} {
		if !strings.Contains(view, "en_US.UTF-8") || !strings.Contains(view, "inner") {
			t.Fatal("installer locale and nested hostname should be visible")
		}
	}
	if !profileFor(form).PrivatePath("autoinstall.locale") {
		t.Fatal("shared cloud profile modified")
	}
	m.data["autoinstall"].(object)["user-data"].(object)["password"] = "private-password"
	m.invalidate()
	for _, view := range []string{strings.Join(m.reviewRows(), ""), strings.Join(m.previewLines(), ""), strings.Join(m.diff(), "")} {
		if strings.Contains(view, "private-password") {
			t.Fatal("nested password exposed")
		}
	}
}

func TestCloudWrapperPreserved(t *testing.T) {
	file := fixture(t, "#cloud-config\nhostname: live\nautoinstall:\n  version: 1\n  user-data: {hostname: target}\n")
	if err := Generate(UbuntuSource, Options{Batch: true, Output: file, Input: file, Set: []string{"locale=it_IT.UTF-8"}}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateFile(CloudSource, file, true); err != nil {
		t.Fatal(err)
	}
	value, err := read(file)
	if err != nil || value["hostname"] != "live" || value["autoinstall"].(object)["locale"] != "it_IT.UTF-8" {
		t.Fatal("wrapper or sibling lost", err)
	}
}
