package config

import (
	"crypto/ed25519"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sergeymakinen/go-crypt/sha512"
	"golang.org/x/crypto/ssh"
)

func TestReadyRegressions(t *testing.T) {
	for _, bad := range []string{
		"storag: {}",
		"storage: {layout: {name: nonsense}}",
		"storage: {config: [{id: same, type: disk}, {id: same, type: disk}]}",
		"storage: {config: [{id: p, type: partition, device: missing}]}",
		"interactive-sections: [packages]",
		"interactive-sections: [bogus]",
		"network: {version: 2, bridges: {br0: {interfaces: [missing]}}}",
		"network: {version: 2, bonds: {a: {interfaces: [b]}, b: {interfaces: [a]}}}",
		"ssh: {authorized-keys: ['private-invalid']}"} {
		raw := "version: 1\nuser-data: {timezone: UTC}\n" + bad + "\n"
		path := fixture(t, raw)
		if err := Validate(UbuntuSource, path); err != nil {
			t.Fatal(err)
		}
		err := ValidateFile(UbuntuSource, path, true)
		if err == nil || strings.Contains(err.Error(), "private-invalid") {
			t.Fatal(bad, err)
		}
		if err := Generate(UbuntuSource, Options{Batch: true, DryRun: true, Input: path}); err == nil {
			t.Fatal("generated", bad)
		}
	}
}
func TestWorkflow(t *testing.T) {
	m := ubuntuEditor(t, object{"version": 1})
	press(m, "f8", "identity", "enter")
	if m.section.key() != "identity" {
		t.Fatal(m.View())
	}
	selectRow(t, m, "password")
	press(m, "f6", "password-one", "enter", "password-two", "enter")
	if m.mode != passwordNew || strings.Contains(m.View(), "password-one") {
		t.Fatal("password confirmation")
	}
	press(m, "demo-test", "enter", "demo-test", "enter")
	hash, _ := m.values["password"].(string)
	if !strings.HasPrefix(hash, "$6$") || sha512.Check(hash, "demo-test") != nil || strings.Contains(m.View(), hash) {
		t.Fatal("password not protected")
	}
	press(m, "ctrl+f", "debconf-selections", "enter", "f7", "one", "enter", "two", "ctrl+s")
	if m.data["debconf-selections"] != "one\ntwo" {
		t.Fatal("multiline editing failed", m.mode, m.message)
	}
	press(m, "ctrl+f", "keyboard.layout", "enter", "enter", "it", "enter")
	openRow(t, m, "variant")
	if m.mode != options || m.suggestions["nodeadkeys"] == "" && len(m.suggestions) < 2 {
		t.Fatal("missing variants")
	}
	press(m, "esc", "ctrl+f", "ssh.authorized-keys", "enter", "enter", "a", "ctrl+o")
	pub, _, _ := ed25519.GenerateKey(nil)
	key, _ := ssh.NewPublicKey(pub)
	path := fixture(t, string(ssh.MarshalAuthorizedKey(key)))
	press(m, path, "enter")
	if len(m.values) != 1 || !validKey(m.values["0"].(string)) {
		t.Fatal("public key import")
	}
}

func TestActionReferencePicker(t *testing.T) {
	m := storageEditor(t, object{})
	openRow(t, m, "config")
	for _, kind := range []string{"disk", "partition"} {
		press(m, "a")
		openRow(t, m, "type")
		press(m, kind, "enter")
		if m.values["id"] != kind+"-0" {
			t.Fatal("automatic id", m.values)
		}
		if kind == "partition" {
			openRow(t, m, "device")
			if m.mode != options || len(m.choices) != 1 || m.choices[0] != "disk-0" {
				t.Fatal("wrong choices", m.choices)
			}
			press(m, "enter")
		}
		press(m, "esc")
	}
}
func TestMediaRoundTripAndExport(t *testing.T) {
	path := fixture(t, "# notes\nautoinstall:\n  version: 1 # keep\n  user-data: {timezone: UTC}\n")
	if err := ValidateFile("", path, true); err != nil {
		t.Fatal(err)
	}
	if err := Generate(UbuntuSource, Options{Input: path, Output: path, Set: []string{"locale=en_US.UTF-8"}, Batch: true}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if hasCloudHeader(b) || !strings.Contains(string(b), "# notes") || !strings.Contains(string(b), "# keep") {
		t.Fatal(string(b))
	}
	if Validate(UbuntuSource, fixture(t, string(b)+"other: true\n")) == nil {
		t.Fatal("media siblings accepted")
	}
	for _, img := range []string{"", "/iso/demo.iso"} {
		dir := filepath.Join(t.TempDir(), "stage")
		if err := Export(path, dir, img, ""); err != nil {
			t.Fatal(err)
		}
		name, meta := "user-data", "meta-data"
		if img != "" {
			name, meta = "autoinstall.yaml", "ventoy.json"
		}
		if _, err := os.Stat(filepath.Join(dir, meta)); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, name)
		if err := ValidateFile(CloudSource, file, true); err != nil {
			t.Fatal(err)
		}
		if Export(path, dir, img, "") == nil {
			t.Fatal("replaced existing destination")
		}
	}
}
func TestInventoryAndSources(t *testing.T) {
	data, err := Inventory()
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 2 || data[0].TopLevel != 32 || data[1].TopLevel != 99 || len(data[1].Modules) != 57 {
		t.Fatal("schema changed")
	}
	for _, c := range data {
		seen := map[string]bool{}
		for _, f := range c.Fields {
			if !strings.ContainsAny(f.Path, ".[") {
				seen[f.Path] = true
			}
		}
		if len(seen) != c.TopLevel {
			t.Fatal("missing controls", len(seen))
		}
	}
	media, err := parseSources("demo", []byte("sources: [{id: minimal, default: true}]"))
	if err != nil {
		t.Fatal(err)
	}
	m := ubuntuEditor(t, object{"version": 1, "user-data": object{"timezone": "UTC"}, "source": object{"id": "unknown"}})
	m.opts.envelope.mediaSources = media.choices()
	if len(m.problems()) != 1 {
		t.Fatal(m.problems())
	}
	openRow(t, m, "source")
	openRow(t, m, "id")
	press(m, "minimal", "enter")
	if len(m.problems()) != 0 {
		t.Fatal(m.problems())
	}
}

func TestManualPlanAndGlobalFind(t *testing.T) {
	actions := []any{
		object{"id": "disk0", "type": "disk", "serial": "TEST-123", "ptable": "gpt"},
		object{"id": "p1", "type": "partition", "device": "disk0", "size": -1},
		object{"id": "fs1", "type": "format", "volume": "p1", "fstype": "ext4"},
		object{"id": "root", "type": "mount", "device": "fs1", "path": "/"},
	}
	m := storageEditor(t, object{"storage": object{"config": actions}})
	openRow(t, m, "config")
	m.width = 144
	for _, label := range []string{"TEST-123", "p1 ← disk0", "fs1 ← p1", "root ← fs1"} {
		if !strings.Contains(m.View(), label) {
			t.Fatal("missing", label)
		}
	}
	if len(m.problems()) != 0 {
		t.Fatal(m.problems())
	}
	press(m, "ctrl+f", "write_files[].content")
	if len(m.results()) == 0 {
		t.Fatal("nested field missing")
	}
	press(m, "enter")
	if m.current().key() != "write_files" {
		t.Fatal("did not locate containing list")
	}
}

func TestCloudReadyRules(t *testing.T) {
	for _, bad := range []string{"users: [{name: demo}, {name: demo}]", "write_files: [{path: relative}]", "ssh_authorized_keys: [invalid]"} {
		if err := ValidateFile(CloudSource, fixture(t, "#cloud-config\n"+bad+"\n"), true); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func TestGenerateMedia(t *testing.T) {
	out := fixture(t, "unchanged")
	opts := Options{Media: true, Batch: true, Input: fixture(t, "version: 1\nuser-data: {timezone: UTC}\n"), Output: out}
	if err := Generate(UbuntuSource, opts); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	if !strings.HasPrefix(string(b), "autoinstall:\n  version: 1\n") {
		t.Fatal(string(b))
	}
	if err := ValidateFile("", out, true); err != nil {
		t.Fatal(err)
	}
	opts.Input = fixture(t, "#cloud-config\nhostname: live\nautoinstall: {version: 1, user-data: {timezone: UTC}}\n")
	if Generate(UbuntuSource, opts) == nil {
		t.Fatal("lost sibling data")
	}
	opts.CloudConfig = true
	if Generate(UbuntuSource, opts) == nil {
		t.Fatal("conflicting delivery flags")
	}
}

func TestDesktopSourceReview(t *testing.T) {
	const full = "ubuntu-desktop"
	const minimal = "ubuntu-desktop-minimal"
	media := Media{Sources: []Source{{ID: full, Name: map[string]string{"en": "Ubuntu Desktop"}}, {ID: minimal, Default: true}}}
	for _, attached := range []bool{false, true} {
		m := ubuntuEditor(t, object{"version": 1, "source": object{"id": full}})
		m.width = 100
		if attached {
			m.opts.envelope.mediaSources = media.choices()
			m.opts.envelope.defaultSource = minimal
		}
		review := func() string { return strings.Join(m.reviewRows(), "\n") }
		if !strings.Contains(review(), "Full Ubuntu Desktop · "+full) {
			t.Fatal(review())
		}
		openRow(t, m, "source")
		openRow(t, m, "id")
		if m.mode != options || !strings.HasPrefix(m.choiceLabel(m.choice), "Full Ubuntu Desktop") {
			t.Fatal(m.View())
		}
		press(m, "minimal", "enter")
		if !strings.Contains(review(), "Minimal Ubuntu Desktop · "+minimal) {
			t.Fatal(review())
		}
		m.opts.Sensitive = []string{"source.id"}
		selectRow(t, m, "id")
		m.current().secret = true
		if strings.Contains(review(), "Minimal Ubuntu Desktop") || strings.Contains(review(), minimal) {
			t.Fatal(review())
		}
	}
	m := ubuntuEditor(t, object{"version": 1})
	m.width = 100
	m.opts.envelope.mediaSources = media.choices()
	m.opts.envelope.defaultSource = minimal
	if !strings.Contains(strings.Join(m.reviewRows(), "\n"), "Minimal Ubuntu Desktop (default)") {
		t.Fatal(m.reviewRows())
	}
	openRow(t, m, "source")
	openRow(t, m, "id")
	if len(m.choices) != 2 || m.choices[m.choice] != minimal {
		t.Fatal(m.choices, m.choice)
	}
	press(m, "esc", "esc")
	if strings.Contains(strings.Join(m.reviewRows(), "\n"), "Full Ubuntu Desktop") {
		t.Fatal(m.reviewRows())
	}
}

func TestVerifyLoginPassword(t *testing.T) {
	hash, err := sha512.NewHash("test-only", sha512.MinRounds)
	if err != nil {
		t.Fatal(err)
	}
	m := ubuntuEditor(t, object{"version": 1, "identity": object{"password": hash}})
	openRow(t, m, "identity")
	selectRow(t, m, "password")
	for _, tc := range []struct{ password, key, want string }{
		{"wrong-entry", "enter", "Password does not match"},
		{"test-only", "esc", ""},
		{"test-only", "enter", "Password matches"},
	} {
		press(m, "ctrl+p", tc.password)
		if m.mode != passwordVerify || strings.Contains(m.View(), tc.password) || strings.Contains(m.View(), hash) {
			t.Fatal("verification exposed a secret or failed to start")
		}
		press(m, tc.key)
		if m.mode != browse || m.message != tc.want || m.values["password"] != hash || m.box.Value() != "" || m.pending != nil {
			t.Fatal("verification changed state", m.mode, m.message)
		}
	}
	for _, invalid := range []string{"", "!", "$6$invalid", strings.Replace(hash, "rounds=1000$", "rounds=999999999$", 1)} {
		m.values["password"] = invalid
		press(m, "ctrl+p")
		if m.mode != browse || m.message == "" {
			t.Fatal("invalid or excessive hash accepted")
		}
	}
}
