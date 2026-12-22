package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/Automatic-IO/ConfigX/internal/config"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/term"
)

func terminal() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stderr.Fd()))
}
func ask(c *cobra.Command) error {
	if !terminal() && !c.HasSubCommands() {
		return fmt.Errorf("missing argument · usage: %s", c.UseLine())
	}
	return launch(c, nil)
}

func launch(cmd *cobra.Command, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("unknown context · see %s --help", cmd.CommandPath())
	}
	if !terminal() {
		return cmd.Help()
	}
	return runLauncher(cmd, newLauncher(cmd))
}
func runLauncher(cmd *cobra.Command, m *launcher) error {
	if _, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithOutput(os.Stderr)).Run(); err != nil {
		return err
	}
	if !m.ready {
		fmt.Fprintln(cmd.ErrOrStderr(), "Cancelled. No file written.")
		return nil
	}
	next := command()
	next.SetOut(cmd.OutOrStdout())
	next.SetErr(cmd.ErrOrStderr())
	next.SetArgs(m.arguments())
	return next.Execute()
}

type choice struct{ label, value string }
type screen struct {
	title   string
	choices []choice
	cursor  int
	box     textinput.Model
	field   string
}
type launcher struct {
	screen
	history []screen
	cmd     *cobra.Command
	ready   bool
	message string
	flags   []string
	width   int
}

func newLauncher(cmd *cobra.Command) *launcher {
	m := &launcher{cmd: cmd, width: 80}
	cmd.Flags().Visit(func(f *pflag.Flag) {
		if sf, ok := f.Value.(pflag.SliceValue); ok {
			for _, v := range sf.GetSlice() {
				m.flags = append(m.flags, "--"+f.Name+"="+v)
			}
		} else {
			m.flags = append(m.flags, "--"+f.Name+"="+f.Value.String())
		}
	})
	m.show(cmd)
	return m
}
func (m *launcher) show(c *cobra.Command) {
	m.cmd = c
	if c.HasSubCommands() {
		title := "Choose a context"
		if c == c.Root() {
			title = "Choose an action"
		}
		m.screen = screen{title: title, field: "command"}
		for _, sub := range c.Commands() {
			if sub.Hidden || sub.GroupID == "tools" || sub.Name() == "help" || sub.Name() == "completion" {
				continue
			}
			m.choices = append(m.choices, choice{fmt.Sprintf("%-12s %s", sub.Name(), sub.Short), sub.Name()})
		}
		return
	}
	switch c.CommandPath() {
	case "configx create config":
		m.screen = screen{title: "How would you like to start?", field: "source", choices: []choice{
			{"From a built-in profile", "profile"}, {"From a template", "template"}, {"From a JSON schema", "schema"}, {"From an existing configuration", "from"}, {"From an Ubuntu ISO", "iso"},
		}}
	case "configx create template":
		m.input("Configuration to turn into a template", "from", "")
	case "configx export env":
		m.input("Template file", "argument", "")
	case "configx inspect profile":
		m.profiles()
	case "configx inspect schema":
		m.input("Profile name, schema path or URL", "argument", "")
	case "configx inspect iso":
		m.input("Ubuntu ISO file", "argument", "")
	case "configx validate ventoy", "configx inspect ventoy":
		m.input("Mounted Ventoy directory", "argument", "")
	case "configx list templates":
		m.input("Directory to search", "argument", ".")
	default:
		if c.Parent().Name() == "list" {
			m.ready = true
			return
		}
		title := "Configuration file"
		if c.Name() == "template" {
			title = "Template file"
		}
		m.input(title, "argument", "")
	}
}

func (m *launcher) profiles() {
	m.screen = screen{title: "Choose a built-in profile", field: "profile", choices: []choice{{"Ubuntu Autoinstall", "ubuntu-autoinstall"}, {"Cloud-init", "cloud-init"}}}
}
func (m *launcher) input(title, field, value string) {
	b := textinput.New()
	b.Width = max(5, m.width-8)
	b.SetValue(value)
	b.CursorEnd()
	b.Focus()
	m.screen = screen{title: title, field: field, box: b}
}
func (s screen) value() string {
	if len(s.choices) > 0 {
		return s.choices[s.cursor].value
	}
	return s.box.Value()
}
func (m *launcher) arguments() []string {
	args := strings.Fields(m.cmd.CommandPath())[1:]
	args = append(args, m.flags...)
	var path string
	for _, s := range m.history {
		switch s.field {
		case "command", "source":
			continue
		case "argument":
			path = s.value()
		case "profile":
			if m.cmd.CommandPath() == "configx inspect profile" {
				path = s.value()
			} else {
				args = append(args, "--profile", s.value())
			}
		default:
			args = append(args, "--"+s.field, s.value())
		}
	}
	if path != "" {
		args = append(args, "--", path)
	}
	return args
}
func (m *launcher) has(flag string) bool {
	return m.cmd.Flags().Lookup(flag) != nil && m.cmd.Flags().Changed(flag)
}
func (m *launcher) output(name string) {
	if m.has("output") {
		m.ready = true
		return
	}
	m.input("Output file", "output", name)
}
func (m *launcher) advance() {
	s := m.screen
	v := s.value()
	if strings.TrimSpace(v) == "" {
		m.message = "Enter a value or press Esc to go back"
		return
	}
	m.history = append(m.history, s)
	switch s.field {
	case "command":
		for _, c := range m.cmd.Commands() {
			if c.Name() == v {
				m.show(c)
				return
			}
		}
	case "source":
		switch v {
		case "profile":
			m.profiles()
		case "template":
			m.input("Template file", "template", "")
		case "schema":
			m.input("Schema path or HTTP(S) URL", "schema", "")
		case "from":
			m.input("Existing configuration", "from", "")
		case "iso":
			m.input("Ubuntu ISO file", "iso", "")
		}
	case "fallback":
		if v == "custom" {
			m.input("Schema path or HTTP(S) URL", "resolved", "")
		} else {
			m.ready = true
		}
	case "resolved":
		m.ready = true
	case "profile":
		if m.cmd.Name() == "profile" {
			m.ready = true
			return
		}
		if v == "cloud-init" {
			m.output("user-data")
		} else if m.has("format") {
			m.output("autoinstall.yaml")
		} else {
			m.screen = screen{title: "Ubuntu output format", field: "format", choices: []choice{{"Cloud-config · Ventoy or NoCloud", "cloud-config"}, {"Standalone installer YAML", "standalone"}, {"Installation media wrapper", "media"}}}
		}
	case "format", "iso":
		m.output("autoinstall.yaml")
	case "schema":
		if m.cmd.CommandPath() == "configx create config" {
			m.output("config.yaml")
		} else {
			m.ready = true
		}
	case "from":
		if m.cmd.Name() == "config" {
			m.output("config.yaml")
		} else {
			m.ready = true
		}
	case "argument":
		if m.cmd.Parent().Name() == "export" && m.cmd.Name() != "env" {
			if m.cmd.Name() == "ventoy" && !m.has("image") {
				m.input("Volume-relative ISO path", "image", "/iso/ubuntu.iso")
				return
			}
			m.exportOutput()
			return
		}
		m.ready = true
	case "image":
		m.exportOutput()
	default:
		m.ready = true
	}
}
func (m *launcher) exportOutput() {
	if m.has("output") {
		m.ready = true
		return
	}
	label := "Destination file"
	if m.cmd.Name() == "ventoy" || m.cmd.Name() == "nocloud" {
		label = "New staging directory"
	}
	m.input(label, "output", "")
}
func (m *launcher) Init() tea.Cmd { return nil }
func (m *launcher) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch key := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = key.Width
		m.box.Width = max(5, key.Width-8)
	case tea.KeyMsg:
		m.message = ""
		switch key.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			if len(m.history) == 0 {
				return m, tea.Quit
			}
			m.screen = m.history[len(m.history)-1]
			m.box.Width = max(5, m.width-8)
			m.history = m.history[:len(m.history)-1]
			if m.field == "command" {
				m.cmd = m.cmd.Parent()
			}
			return m, nil
		case "enter":
			m.advance()
			if m.ready {
				return m, tea.Quit
			}
			return m, nil
		}
		if n := len(m.choices); n > 0 {
			switch key.String() {
			case "up", "k":
				m.cursor = (m.cursor + n - 1) % n
			case "down", "j":
				m.cursor = (m.cursor + 1) % n
			case "q":
				return m, tea.Quit
			}
			return m, nil
		}
		if key.String() == "tab" {
			path, msg := config.CompletePath(m.box.Value())
			m.message = msg
			m.box.SetValue(path)
			m.box.CursorEnd()
			return m, nil
		}
	}
	if len(m.choices) == 0 {
		var cmd tea.Cmd
		m.box, cmd = m.box.Update(msg)
		return m, cmd
	}
	return m, nil
}
func (m *launcher) View() string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n  ConfigX%s\n\n  %s\n\n", strings.ReplaceAll(strings.TrimPrefix(m.cmd.CommandPath(), "configx"), " ", " / "), m.title)
	if len(m.choices) > 0 {
		for i, item := range m.choices {
			prefix := "    "
			if i == m.cursor {
				prefix = "  › "
			}
			fmt.Fprintln(&b, prefix+item.label)
		}
		b.WriteString("\n  ↑ ↓ Move   Enter Select")
	} else {
		fmt.Fprintf(&b, "  %s\n\n  Enter Continue   Tab Complete path", m.box.View())
	}
	if m.message != "" {
		b.WriteString("\n  " + safe(m.message))
	}
	if m.width < 62 {
		b.WriteString("\n")
	}
	b.WriteString("   Esc Back   Ctrl+C Quit\n")
	lines := strings.Split(b.String(), "\n")
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, max(16, m.width-1), "…")
	}
	return strings.Join(lines, "\n")
}

// If a file has no usable hint, let interactive users recover without
// losing their original command, flags or selected path.
func withSchemaFallback(cmd *cobra.Command) {
	run := cmd.RunE
	cmd.RunE = func(c *cobra.Command, args []string) error {
		err := run(c, args)
		batch, _ := c.Flags().GetBool("non-interactive")
		if !errors.Is(err, config.ErrSchemaRequired) || batch || !terminal() {
			return err
		}
		m := &launcher{cmd: c, screen: screen{title: "Schema not detected · select a source", field: "fallback", choices: []choice{
			{"Ubuntu Autoinstall", config.UbuntuSource}, {"Cloud-init", config.CloudSource}, {"Custom schema from file or URL", "custom"},
		}}}
		if _, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithOutput(os.Stderr)).Run(); err != nil {
			return err
		}
		if !m.ready {
			return config.ErrCancelled
		}
		if err := c.Flags().Set("schema", m.value()); err != nil {
			return err
		}
		return run(c, args)
	}
}
