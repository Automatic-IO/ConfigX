package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/Automatic-IO/ConfigX/internal/config"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func launch(cmd *cobra.Command, _ []string) error {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stderr.Fd())) {
		return cmd.Help()
	}
	m := &launcher{box: textinput.New()}
	if _, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithOutput(os.Stderr)).Run(); err != nil {
		return err
	}
	if !m.ready {
		return nil
	}
	// Reuse the subcommands' validation, defaults and success messages.
	next := command()
	next.SetArgs(m.arguments())
	return next.Execute()
}

type step int

const (
	actionStep step = iota
	sourceStep
	schemaStep
	fileStep
)

const (
	inspectAction = 3
	ventoyAction  = 4
	isoAction     = 5
)

var actions = []string{"Create a configuration", "Edit an existing configuration", "Validate a configuration", "Inspect Ubuntu ISO", "Check mounted Ventoy drive", "Create from Ubuntu ISO"}

type sourceChoice struct {
	label, schema string
	wrap, media   bool
}

var sources = []sourceChoice{
	{"Ubuntu Autoinstall (cloud-config)", config.UbuntuSource, true, false},
	{"Ubuntu Autoinstall (standalone)", config.UbuntuSource, false, false},
	{"Cloud-init", config.CloudSource, false, false},
	{"Custom schema from file or URL", "", false, false},
	{"Ubuntu Autoinstall (installation media wrapper)", config.UbuntuSource, false, true},
}

type launcher struct {
	step                    step
	action, source          int
	schema, iso, completion string
	box                     textinput.Model
	ready                   bool
}

func (m *launcher) arguments() []string {
	path := m.box.Value()
	switch m.action {
	case inspectAction:
		return []string{"inspect-iso", "--", path}
	case ventoyAction:
		return []string{"check-ventoy", "--", path}
	case isoAction:
		return []string{"generate", "--schema", config.UbuntuSource, "--cloud-config", "--iso", m.iso, "--output", path}
	}
	args := []string{[]string{"generate", "edit", "validate"}[m.action], "--schema", m.schema}
	switch m.action {
	case 0:
		if sources[m.source].media {
			args = append(args, "--media")
		}
		if sources[m.source].wrap {
			args = append(args, "--cloud-config")
		}
		return append(args, "--output", path)
	case 2:
		args = append(args, "--ready")
	}
	return append(args, "--", path)
}

func (m *launcher) Init() tea.Cmd { return nil }

func (m *launcher) menu() ([]string, *int) {
	if m.step == actionStep {
		return actions, &m.action
	}
	var items []string
	for _, source := range sources {
		items = append(items, source.label)
	}
	return items, &m.source
}

func (m *launcher) input(s step, value string) tea.Cmd {
	m.step = s
	m.box.SetValue(value)
	m.box.CursorEnd()
	return m.box.Focus()
}

func (m *launcher) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch key := msg.(type) {
	case tea.WindowSizeMsg:
		m.box.Width = max(5, key.Width-6)
	case tea.KeyMsg:
		m.completion = ""
		switch key.String() {
		case "tab":
			if m.step >= schemaStep {
				path, msg := config.CompletePath(m.box.Value())
				m.completion = msg
				m.box.SetValue(path)
				m.box.CursorEnd()
				return m, nil
			}
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			switch m.step {
			case actionStep:
				return m, tea.Quit
			case sourceStep:
				m.step = actionStep
			case schemaStep:
				if m.action == isoAction {
					m.step = actionStep
					return m, nil
				}
				m.schema = m.box.Value()
				m.step = sourceStep
			case fileStep:
				if m.action == isoAction {
					return m, m.input(schemaStep, m.iso)
				}
				if m.action >= inspectAction {
					m.step = actionStep
					return m, nil
				}
				if sources[m.source].schema == "" {
					return m, m.input(schemaStep, m.schema)
				}
				m.step = sourceStep
			}
			return m, nil
		case "enter":
			switch m.step {
			case actionStep:
				if m.action == isoAction {
					return m, m.input(schemaStep, m.iso)
				}
				if m.action >= inspectAction {
					return m, m.input(fileStep, "")
				}
				m.step = sourceStep
			case sourceStep:
				if sources[m.source].schema == "" {
					if m.schema == config.UbuntuSource || m.schema == config.CloudSource {
						m.schema = ""
					}
					return m, m.input(schemaStep, m.schema)
				}
				m.schema = sources[m.source].schema
				return m, m.input(fileStep, defaultFilename(m.schema))
			case schemaStep:
				if strings.TrimSpace(m.box.Value()) != "" {
					if m.action == isoAction {
						m.iso = m.box.Value()
						return m, m.input(fileStep, defaultFilename(config.UbuntuSource))
					}
					m.schema = m.box.Value()
					return m, m.input(fileStep, defaultFilename(m.schema))
				}
			case fileStep:
				if strings.TrimSpace(m.box.Value()) != "" {
					m.ready = true
					return m, tea.Quit
				}
			}
			return m, nil
		}
		if m.step <= sourceStep {
			items, idx := m.menu()
			switch key.String() {
			case "up", "k":
				*idx = (*idx + len(items) - 1) % len(items)
			case "down", "j":
				*idx = (*idx + 1) % len(items)
			case "q":
				return m, tea.Quit
			}
			return m, nil
		}
	}
	if m.step >= schemaStep {
		var cmd tea.Cmd
		m.box, cmd = m.box.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *launcher) View() string {
	var b strings.Builder
	b.WriteString("\n  ConfigX\n\n")
	if m.step != actionStep {
		fmt.Fprintf(&b, "  %s\n\n", actions[m.action])
	}
	if m.step <= sourceStep {
		items, idx := m.menu()
		for i, item := range items {
			prefix := "    "
			if i == *idx {
				prefix = "  › "
			}
			fmt.Fprintln(&b, prefix+item)
		}
		if m.step == sourceStep && m.action != 0 {
			b.WriteString("\n  Ubuntu detects the file format and preserves it.\n")
		}
		b.WriteString("\n  ↑ ↓ Move   Enter Select")
	} else {
		label := "Schema path or HTTP(S) URL"
		if m.action == isoAction && m.step == schemaStep || m.action == inspectAction {
			label = "Ubuntu ISO file"
		} else if m.action == ventoyAction {
			label = "Mounted Ventoy directory"
		} else if m.action == isoAction {
			label = "Output file (saving replaces an existing file)"
		} else if m.step == fileStep {
			fmt.Fprintf(&b, "  %s\n", sources[m.source].label)
			label = []string{"Output file (saving replaces an existing file)", "File to edit", "File to validate with profile checks"}[m.action]
		}
		fmt.Fprintf(&b, "  %s\n  %s\n\n  Enter Continue   Tab Complete path", label, m.box.View())
		if m.completion != "" {
			fmt.Fprint(&b, "\n  "+m.completion)
		}
	}
	b.WriteString("   Esc Back   Ctrl+C Quit\n")
	return b.String()
}
