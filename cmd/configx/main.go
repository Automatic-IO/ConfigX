package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/Automatic-IO/ConfigX/internal/config"
	"github.com/spf13/cobra"
)

func main() {
	root := command()
	cmd, err := root.ExecuteC()
	if err == nil {
		return
	}
	if errors.Is(err, config.ErrCancelled) {
		if jsonMode, _ := cmd.Flags().GetBool("json"); jsonMode {
			json.NewEncoder(os.Stderr).Encode(map[string]any{"cancelled": true, "written": false})
		} else {
			fmt.Fprintln(os.Stderr, "Cancelled. No file written.")
		}
		os.Exit(1)
	}
	var draft *config.DraftSaved
	if errors.As(err, &draft) {
		fmt.Println("Saved incomplete draft:", draft.Path)
		fmt.Println("Resume with configx edit config FILE. The original destination is unchanged.")
		return
	}
	if jsonMode, _ := cmd.Flags().GetBool("json"); jsonMode {
		json.NewEncoder(os.Stderr).Encode(map[string]any{"ok": false, "error": err.Error()})
	} else {
		fmt.Fprintln(os.Stderr, "Error:", err)
		fmt.Fprintf(os.Stderr, "Run %s --help for usage and examples.\n", cmd.CommandPath())
	}
	os.Exit(1)
}

func defaultFilename(schema string) string {
	switch schema {
	case config.UbuntuSource:
		return "autoinstall.yaml"
	case config.CloudSource:
		return "user-data"
	}
	return "config.yaml"
}

func version() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		if info.Main.Version != "" && info.Main.Version != "(devel)" {
			return info.Main.Version
		}
		rev, dirty := "", ""
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" {
				rev = s.Value[:min(12, len(s.Value))]
			}
			if s.Key == "vcs.modified" && s.Value == "true" {
				dirty = "-modified"
			}
		}
		if rev != "" {
			return "dev-" + rev + dirty
		}
	}
	return "dev"
}

type output struct{ json, quiet, verbose bool }

func (out *output) report(cmd *cobra.Command, data any, lines ...string) error {
	if out.quiet {
		return nil
	}
	if out.json || len(lines) == 0 {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(data)
	}
	for _, line := range lines {
		fmt.Fprintln(cmd.OutOrStdout(), line)
	}
	return nil
}

func action(name, short string) *cobra.Command {
	return &cobra.Command{Use: name, Short: short, RunE: launch, Args: cobra.NoArgs, Example: "  configx " + name + " --help"}
}
func example(cmd *cobra.Command, s string) { cmd.Example = "  configx " + s }
func required(cmd *cobra.Command, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("provide one %s · usage: %s", strings.Fields(cmd.Use)[1], cmd.UseLine())
	}
	return nil
}

func init() { cobra.EnableCommandSorting = false }

func command() *cobra.Command {
	root := &cobra.Command{Use: "configx", Short: "Create, customize and validate YAML configurations", Long: "Choose an action and a context, or run configx in a terminal for guided setup.", SilenceErrors: true, SilenceUsage: true, Args: cobra.NoArgs, RunE: launch, Version: version(),
		Example: "  configx create config --profile ubuntu-autoinstall\n  configx create config --template host.template.yaml\n  configx edit config host.yaml\n  configx validate config host.yaml --ready"}
	out := &output{}
	flags := root.PersistentFlags()
	flags.BoolVar(&out.json, "json", false, "Print a machine-readable result")
	flags.BoolVarP(&out.quiet, "quiet", "q", false, "Suppress success output")
	flags.BoolVarP(&out.verbose, "verbose", "v", false, "Show operation details on stderr")
	root.MarkFlagsMutuallyExclusive("quiet", "json", "verbose")
	root.PersistentPreRun = func(c *cobra.Command, args []string) {
		if out.verbose {
			fmt.Fprintln(c.ErrOrStderr(), "Running", c.CommandPath())
		}
	}
	root.SetFlagErrorFunc(func(c *cobra.Command, err error) error { return fmt.Errorf("%w\nUsage: %s", err, c.UseLine()) })
	root.AddGroup(&cobra.Group{ID: "actions", Title: "Actions:"}, &cobra.Group{ID: "tools", Title: "Utilities:"})
	root.SetHelpCommandGroupID("tools")
	root.SetCompletionCommandGroupID("tools")
	create := action("create", "Create a configuration or reusable template")
	edit := action("edit", "Edit a configuration or template")
	validate := action("validate", "Check a configuration, template or Ventoy volume")
	inspect := action("inspect", "Examine documents, profiles and installation media")
	list := action("list", "Discover profiles, schemas and local templates")
	export := action("export", "Copy a document or stage installation files")
	for _, c := range []*cobra.Command{create, edit, validate, inspect, list, export} {
		c.GroupID = "actions"
		root.AddCommand(c)
	}
	create.AddCommand(out.createConfig(), out.templates())
	edit.AddCommand(out.editCommand("config FILE", false), out.editCommand("template FILE", true))
	validate.AddCommand(out.validation("config FILE", false), out.validation("template FILE", true), out.ventoy(false))
	for _, name := range []string{"config", "template", "nocloud", "ventoy"} {
		export.AddCommand(out.exportCommand(name+" FILE", name))
	}
	export.AddCommand(out.envExample())
	out.discovery(inspect, list)
	for _, c := range []*cobra.Command{create, edit, validate, inspect, list, export} {
		var examples []string
		for _, sub := range c.Commands() {
			examples = append(examples, strings.Split(sub.Example, "\n")[0])
			if sub.Flags().Lookup("schema") != nil {
				withSchemaFallback(sub)
			}
		}
		c.Example = strings.Join(examples, "\n")
	}
	ver := &cobra.Command{Use: "version", Short: "Show the build version", GroupID: "tools", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		return out.report(c, map[string]string{"version": root.Version}, "ConfigX "+root.Version)
	}}
	example(ver, "version")
	root.AddCommand(ver)
	return root
}

type sourceFlags struct{ schema, profile string }

func source(cmd *cobra.Command) *sourceFlags {
	s := &sourceFlags{}
	f := cmd.Flags()
	f.StringVarP(&s.schema, "schema", "s", "", "JSON schema path, URL or builtin:// identifier")
	f.StringVarP(&s.profile, "profile", "p", "", "Built-in profile (ubuntu-autoinstall or cloud-init)")
	cmd.MarkFlagsMutuallyExclusive("schema", "profile")
	cmd.RegisterFlagCompletionFunc("profile", cobra.FixedCompletions([]string{"ubuntu-autoinstall", "cloud-init"}, cobra.ShellCompDirectiveNoFileComp))
	return s
}
func (s *sourceFlags) resolve() (string, error) {
	switch s.profile {
	case "":
		return s.schema, nil
	case "ubuntu-autoinstall":
		return config.UbuntuSource, nil
	case "cloud-init":
		return config.CloudSource, nil
	}
	return "", fmt.Errorf("unknown profile %q · run configx list profiles", s.profile)
}
func target(cmd *cobra.Command, o *config.Options) {
	cmd.Flags().StringVar(&o.ISO, "iso", "", "Check sources against a local Ubuntu ISO")
	cmd.Flags().StringVar(&o.Release, "release", "", "Ubuntu LTS target (24.04 or 26.04)")
}
func destination(cmd *cobra.Command, o *config.Options, help string) {
	cmd.Flags().StringVarP(&o.Output, "output", "o", "", help)
	cmd.Flags().StringArrayVar(&o.Sensitive, "sensitive", nil, "Treat a string field path as secret (repeatable)")
	o.SavedPath = &o.Output
}
func bindings(cmd *cobra.Command, o *config.Options) {
	f := cmd.Flags()
	f.StringArrayVar(&o.Set, "set", nil, "Supply path=value or template NAME=value (repeatable)")
	f.StringArrayVar(&o.Files, "secret-file", nil, "Read a secret from path=filename or NAME=filename")
	f.BoolVar(&o.Env, "from-env", false, "Use system variables for names missing from the environment file")
	f.StringVar(&o.EnvFile, "env-file", "", "Override .env beside the template or in the working directory for generation")
	f.BoolVar(&o.NoEnvFile, "no-env-file", false, "Skip automatic .env loading")
	cmd.MarkFlagsMutuallyExclusive("env-file", "no-env-file")
}
func dry(cmd *cobra.Command, o *config.Options) {
	cmd.Flags().BoolVarP(&o.DryRun, "dry-run", "n", false, "Check without writing (add --non-interactive for batch creation)")
}
func comments(cmd *cobra.Command, o *config.Options) {
	cmd.Flags().Bool("schema-comment", true, "Add a portable YAML language server schema reference")
	cmd.PreRun = func(c *cobra.Command, _ []string) {
		if c.Flags().Changed("schema-comment") {
			v, _ := c.Flags().GetBool("schema-comment")
			o.SchemaComment = &v
		}
	}
}

func (out *output) saved(c *cobra.Command, o config.Options, err error) error {
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			hint := "choose another destination with -o FILE"
			if c.Flags().Lookup("force") != nil && !c.Flags().Changed("template") {
				hint += " or use --force to replace it"
			}
			return fmt.Errorf("%s already exists · %s", safe(o.Output), hint)
		}
		return err
	}
	if o.DryRun {
		return out.report(c, map[string]bool{"valid": true, "written": false}, "Configuration valid. No file written.")
	}
	return out.report(c, map[string]string{"output": o.Output}, "Wrote "+o.Output)
}

func (out *output) createConfig() *cobra.Command {
	c := &cobra.Command{Use: "config", Short: "Create from a profile, template, existing file, ISO or schema", Args: cobra.NoArgs}
	example(c, "create config --profile ubuntu-autoinstall\n  configx create config -t host.template.yaml -o host.yaml\n  configx create config -s service.schema.json --non-interactive -o service.yaml")
	var o config.Options
	s := source(c)
	target(c, &o)
	destination(c, &o, "Output file (autoinstall.yaml, user-data or config.yaml by profile)")
	bindings(c, &o)
	dry(c, &o)
	comments(c, &o)
	f := c.Flags()
	batch := f.Bool("non-interactive", false, "Never prompt")
	force := f.BoolP("force", "f", false, "Allow batch generation to replace an existing configuration")
	f.StringVar(&o.Input, "from", "", "Start from an existing YAML or JSON file")
	tpl := f.StringP("template", "t", "", "Fill only the inputs in a template")
	format := f.String("format", "", "Ubuntu output: cloud-config, standalone or media")
	f.BoolVar(&o.Missing, "only-missing", false, "Focus missing required fields")
	c.MarkFlagsMutuallyExclusive("template", "from")
	for _, k := range []string{"force", "format", "only-missing", "schema-comment"} {
		c.MarkFlagsMutuallyExclusive("template", k)
	}
	c.RunE = func(cmd *cobra.Command, args []string) error {
		schema, err := s.resolve()
		if err != nil {
			return err
		}
		o.Batch = *batch || o.DryRun && !terminal()
		if *tpl != "" {
			if !out.quiet {
				o.UnusedEnv = func(names []string) {
					fmt.Fprintln(cmd.ErrOrStderr(), "Unused environment file entries:", strings.Join(names, ", "))
				}
			}
			err = config.Template(schema, *tpl, config.TemplateOptions{}, o)
			return out.saved(c, o, err)
		}
		if schema == "" && o.ISO != "" {
			schema = config.UbuntuSource
		}
		if schema == "" && o.Input == "" {
			if !o.Batch && terminal() {
				return launch(cmd, nil)
			}
			return errors.New("choose --profile, --schema, --template or --from · try configx create config -p ubuntu-autoinstall")
		}
		if *format != "" {
			switch *format {
			case "cloud-config":
				o.CloudConfig = true
			case "media":
				o.Media = true
			case "standalone":
				o.Standalone = true
			default:
				return errors.New("choose --format cloud-config, standalone or media")
			}
		} else if schema == config.UbuntuSource && o.Input == "" {
			o.CloudConfig = true
		}
		if o.Output == "" {
			o.Output = defaultFilename(schema)
		}
		o.Exclusive = o.Batch && !*force
		err = config.Generate(schema, o)
		return out.saved(c, o, err)
	}
	return c
}

func (out *output) templates() *cobra.Command {
	c := &cobra.Command{Use: "template", Short: "Select customizable fields from an existing configuration", Args: cobra.NoArgs}
	var o config.Options
	var t config.TemplateOptions
	s := source(c)
	destination(c, &o, "New template destination")
	f := c.Flags()
	f.StringArrayVar(&t.Variables, "var", nil, "Turn a field into a variable with path=NAME (repeatable)")
	f.BoolVar(&o.Batch, "non-interactive", false, "Use --var without opening the editor")
	envExample := f.Bool("env-example", true, "Create .env.example beside the template if absent")
	var path string
	t.Create = true
	f.StringVar(&path, "from", "", "Configuration to turn into a template")
	example(c, "create template --from host.yaml\n  configx create template --from host.yaml --var identity.hostname=HOST --var identity.password=HASH --non-interactive")
	c.RunE = func(cmd *cobra.Command, args []string) error {
		if path == "" {
			if terminal() && !o.Batch {
				return launch(cmd, nil)
			}
			return errors.New("supply the source configuration with --from FILE")
		}
		schema, err := s.resolve()
		if err != nil {
			return err
		}
		err = config.Template(schema, path, t, o)
		if err != nil || !*envExample {
			return out.saved(c, o, err)
		}
		examplePath := filepath.Join(filepath.Dir(o.Output), ".env.example")
		err = config.ExportEnvExample(schema, o.Output, examplePath)
		result := map[string]any{"output": o.Output, "env_example": examplePath, "env_example_created": err == nil}
		message := "Wrote " + safe(examplePath)
		if errors.Is(err, os.ErrExist) {
			message = "Kept existing " + safe(examplePath)
		} else if err != nil {
			return fmt.Errorf("wrote %s but could not generate %s: %w", safe(o.Output), safe(examplePath), err)
		}
		return out.report(c, result, "Wrote "+safe(o.Output), message)
	}
	return c
}

func (out *output) editCommand(use string, tpl bool) *cobra.Command {
	c := &cobra.Command{Use: use, Short: "Edit a configuration in place or save a new copy"}
	var o config.Options
	s := source(c)
	destination(c, &o, "Save to a new file instead of editing in place")
	if tpl {
		c.Short = "Edit placeholders, defaults and fixed values without loading answers"
		example(c, "edit template host.template.yaml")
	} else {
		target(c, &o)
		comments(c, &o)
		c.Flags().BoolVarP(&o.DryRun, "dry-run", "n", false, "Review without writing")
		example(c, "edit config host.yaml\n  configx edit config host.yaml -o copy.yaml")
	}
	c.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return ask(cmd)
		}
		if err := required(cmd, args); err != nil {
			return err
		}
		if !terminal() {
			context := "config"
			if tpl {
				context = "template"
			}
			return fmt.Errorf("editing needs a terminal · check the file with configx validate %s FILE", context)
		}
		schema, err := s.resolve()
		if err != nil {
			return err
		}
		if o.Output == "" {
			o.Output = args[0]
		}
		if tpl {
			err = config.Template(schema, args[0], config.TemplateOptions{Edit: true}, o)
		} else {
			err = config.Edit(schema, args[0], o)
		}
		return out.saved(c, o, err)
	}
	return c
}
