package config

import (
	"bytes"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/Automatic-IO/ConfigX/profiles"
)

func TestProfileOutputOrdering(t *testing.T) {
	p := &profiles.Profile{
		OutputOrder: map[string][]string{"": {"missing", "label", "items"}, "items[]": {"name", "settings"}, "items[].settings": {"z"}},
	}
	var e envelope
	e.setOrder(p)
	data := object{"a2": true, "a10": nil, "label": "demo", "items": []any{
		object{"name": "second", "settings": object{"a": 1, "z": 2}, "extra": "x"},
		object{"name": "first", "before": false},
	}}
	const want = "label: demo\nitems:\n  - name: second\n    settings:\n      z: 2\n      a: 1\n    extra: x\n  - name: first\n    before: false\na10: null\na2: true\n"
	for range 3 {
		b, err := e.serialize(data, false)
		if err != nil || string(b) != want {
			t.Fatalf("unexpected order: %s (%v)", b, err)
		}
		roundTrip, err := decode("output", b)
		if err != nil || !reflect.DeepEqual(roundTrip, data) {
			t.Fatalf("values changed: %v", err)
		}
	}
}

func TestUbuntuOutputAcrossWriters(t *testing.T) {
	const input = `shutdown: poweroff
identity:
  password: $6$salt$synthetic
  username: demo
  hostname: demo-host
  realname: Demo
locale: en_US.UTF-8
version: 1
`
	const want = `version: 1
locale: en_US.UTF-8
identity:
  hostname: demo-host
  realname: Demo
  username: demo
  password: $6$salt$synthetic
shutdown: poweroff
`
	for _, cloud := range []bool{false, true} {
		root := editorRoot(t, UbuntuSource)
		data, err := decode("input", []byte(input))
		if err != nil {
			t.Fatal(err)
		}
		opts := Options{Input: fixture(t, input), Output: t.TempDir() + "/output.yaml", Batch: true, CloudConfig: cloud}
		opts.envelope.comment = ubuntuSchemaURL
		expected := schemaPrefix + ubuntuSchemaURL + "\n" + want
		if cloud {
			opts.envelope.key = "autoinstall"
			opts.envelope.comment = cloudSchemaURL
			expected = cloudModeline + "autoinstall:\n  " + strings.ReplaceAll(strings.TrimSuffix(want, "\n"), "\n", "\n  ") + "\n"
		}
		m := newEditor(root, data, opts)
		checkRows := func(want ...string) {
			t.Helper()
			for i, key := range want {
				if len(m.rows) <= i || m.rows[i].key() != key {
					t.Fatalf("expected %s at row %d", key, i)
				}
			}
		}
		checkRows("version", "locale", "keyboard", "timezone", "source", "identity")
		m.filter("command")
		checkRows("early-commands", "late-commands", "error-commands")
		m.filter("")
		openRow(t, m, "identity")
		checkRows("hostname", "realname", "username", "password", "groups")
		keypress(m, "esc")
		review := m.summary()
		for i, key := range []string{"version", "locale", "identity.hostname", "identity.realname", "identity.username", "identity.password", "shutdown"} {
			if i >= len(review) || !strings.HasPrefix(strings.TrimSpace(review[i]), key) {
				t.Fatalf("expected %s at review row %d", key, i)
			}
		}
		preview := strings.Join(m.previewLines(), "\n") + "\n"
		if preview != strings.Replace(expected, "$6$salt$synthetic", masked, 1) {
			t.Fatalf("preview: %s", preview)
		}
		if err := Generate(UbuntuSource, opts); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(opts.Output)
		if err != nil || string(b) != expected {
			t.Fatalf("saved: %s (%v)", b, err)
		}
		var draft *DraftSaved
		if err := m.opts.envelope.saveDraft(opts.Output, m.data); !errors.As(err, &draft) {
			t.Fatal(err)
		}
		d, err := os.ReadFile(draft.Path)
		if err != nil || !bytes.Equal(b, d) {
			t.Fatalf("draft and final differ: %v", err)
		}
	}
}

func TestCloudProfileOrderComposition(t *testing.T) {
	input := fixture(t, "#cloud-config\nhostname: live\nautoinstall:\n  user-data:\n    packages: [vim, curl]\n    hostname: target\n  locale: it_IT.UTF-8\n  version: 1\n")
	const want = cloudModeline + "autoinstall:\n  version: 1\n  locale: it_IT.UTF-8\n  user-data:\n    hostname: target\n    packages:\n      - vim\n      - curl\nhostname: live\n"
	for _, schema := range []string{CloudSource, UbuntuSource} {
		out := t.TempDir() + "/user-data"
		if err := Generate(schema, Options{Batch: true, Input: input, Output: out}); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(out)
		if err != nil || string(b) != want {
			t.Fatalf("%s: %s (%v)", schema, b, err)
		}
	}
}
