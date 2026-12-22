package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestCommands(t *testing.T) {
	const schema = "../../examples/config.schema.json"
	const secret = "example-only-password"
	t.Setenv("DB_PASSWORD", secret)
	output := filepath.Join(t.TempDir(), "service.yaml")
	run := func(args ...string) {
		t.Helper()
		c := command()
		var b bytes.Buffer
		c.SetOut(&b)
		c.SetErr(&b)
		c.SetArgs(args)
		if err := c.Execute(); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(b.String(), secret) {
			t.Fatal("secret printed")
		}
	}
	run("create", "config", "--schema", schema, "--from-env", "--non-interactive", "--output", output, "--set", "server.port=9090", "--set", "server.tls=true")
	run("validate", "config", "--schema", schema, output)
	b, err := os.ReadFile(output)
	if err != nil || !bytes.Contains(b, []byte("port: 9090")) || !bytes.Contains(b, []byte("tls: true")) {
		t.Fatal("missing overrides")
	}
	run("create", "config", "--schema", schema, "--from", output, "--only-missing", "--dry-run")
}

func TestConfigxCompletion(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		c := command()
		var out bytes.Buffer
		c.SetOut(&out)
		c.SetArgs([]string{"completion", shell})
		if err := c.Execute(); err != nil {
			t.Fatal(shell, err)
		}
		if !strings.Contains(out.String(), "configx") {
			t.Errorf("%s completion missing configx", shell)
		}
	}
}

func TestUbuntuDefaultFilename(t *testing.T) {
	for _, wrapped := range []bool{false, true} {
		t.Chdir(t.TempDir())
		args := []string{"create", "config", "--non-interactive", "--schema", "builtin://ubuntu-autoinstall", "--set", `user-data={"hostname":"demo"}`}
		if !wrapped {
			args = append(args, "--format", "standalone")
		}
		cmd := command()
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile("autoinstall.yaml")
		prefix := "# yaml-language-server: $schema=https://raw.githubusercontent.com/canonical/subiquity/"
		if wrapped {
			prefix = "#cloud-config\n# yaml-language-server: $schema=https://raw.githubusercontent.com/canonical/cloud-init/"
		}
		if err != nil || !bytes.HasPrefix(b, []byte(prefix)) || bytes.Count(b, []byte("# yaml-language-server:")) != 1 {
			t.Fatalf("wrapped=%v: %s (%v)", wrapped, b, err)
		}
	}
}

func TestActionLauncher(t *testing.T) {
	for _, tc := range []struct {
		keys []string
		want string
	}{
		{[]string{"enter", "enter", "enter", "enter", "enter", "enter"}, "create config --profile ubuntu-autoinstall --format cloud-config --output autoinstall.yaml"},
		{[]string{"enter", "enter", "j", "enter", "host.template.yaml", "enter"}, "create config --template host.template.yaml"},
		{[]string{"j", "enter", "enter", "host.yaml", "enter"}, "edit config -- host.yaml"},
		{[]string{"j", "enter", "esc", "k", "enter", "enter", "j", "j", "enter", "local.json", "enter", "enter"}, "create config --schema local.json --output config.yaml"},
	} {
		m := newLauncher(command())
		for _, key := range tc.keys {
			msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
			switch key {
			case "enter":
				msg.Type = tea.KeyEnter
			case "esc":
				msg.Type = tea.KeyEsc
			}
			m.Update(msg)
		}
		if !m.ready || strings.Join(m.arguments(), " ") != tc.want {
			t.Fatalf("got %v, want %s", m.arguments(), tc.want)
		}
	}
}
