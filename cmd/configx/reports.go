package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/Automatic-IO/ConfigX/internal/config"
	"github.com/spf13/cobra"
)

func safe(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

func (out *output) validation(use string, tpl bool) *cobra.Command {
	c := &cobra.Command{Use: use, Short: "Check the schema and optionally deployment readiness"}
	var o config.Options
	s := source(c)
	ready := false
	if tpl {
		c.Short = "Check template syntax, defaults and fixed fields without loading answers"
		example(c, "validate template host.template.yaml")
	} else {
		target(c, &o)
		c.Flags().BoolVar(&ready, "ready", false, "Also check profile rules and unresolved deployment inputs")
		example(c, "validate config host.yaml --ready\n  configx validate config host.yaml --iso ubuntu.iso")
	}
	c.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return ask(cmd)
		}
		if err := required(cmd, args); err != nil {
			return err
		}
		schema, err := s.resolve()
		if err != nil {
			return err
		}
		if tpl {
			info, err := config.InspectDocument(schema, args[0], true)
			if err != nil {
				return err
			}
			return out.report(c, info, fmt.Sprintf("Template structure valid · %d inputs · fill to validate the final configuration", len(info.Inputs)))
		}
		check := "Schema passed · use --ready for deployment checks"
		if ready || o.ISO != "" || o.Release != "" {
			check = "Schema and profile checks passed"
		}
		if err := config.ValidateTarget(schema, args[0], ready, o.ISO, o.Release); err != nil {
			if !errors.Is(err, config.ErrSchemaRequired) && !errors.Is(err, os.ErrNotExist) && !strings.Contains(err.Error(), "unresolved placeholder") {
				return fmt.Errorf("%s: %w\nOpen the file with configx edit config FILE and press F5 to locate issues.", safe(args[0]), err)
			}
			return fmt.Errorf("%s: %w", safe(args[0]), err)
		}
		if o.ISO != "" {
			check += " · ISO sources checked"
		}
		if o.Release != "" {
			check += " · Ubuntu " + o.Release
		}
		return out.report(c, map[string]any{"file": args[0], "valid": true, "ready_checked": ready || o.ISO != "" || o.Release != "", "iso": o.ISO, "release": o.Release}, "Configuration valid. "+check)
	}
	return c
}

func (out *output) exportCommand(use, kind string) *cobra.Command {
	c := &cobra.Command{Use: use, Short: "Export a checked " + kind + " to a new file"}
	var dir, image, iso string
	var force bool
	var s *sourceFlags
	f := c.Flags()
	if kind == "config" || kind == "template" {
		s = source(c)
		f.StringVarP(&dir, "output", "o", "", "Destination file")
		f.BoolVarP(&force, "force", "f", false, "Allow replacement of a different destination file")
		name := "host.yaml"
		if kind == "template" {
			name = "host.template.yaml"
		}
		example(c, "export "+kind+" "+name+" -o backup/"+name)
	} else {
		c.Short = "Stage NoCloud user-data and meta-data in a new directory"
		f.StringVarP(&dir, "output", "o", "", "New staging directory")
		f.StringVar(&iso, "iso", "", "Check sources against a local Ubuntu ISO")
		example(c, "export nocloud host.yaml -o seed")
		if kind == "ventoy" {
			f.StringVar(&image, "image", "", "Volume-relative ISO path starting with /")
			c.Short = "Stage Ventoy autoinstall.yaml and ventoy.json in a new directory"
			example(c, "export ventoy host.yaml --image /iso/ubuntu.iso -o stage")
		}
	}
	c.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return ask(cmd)
		}
		if err := required(cmd, args); err != nil {
			return err
		}
		if terminal() && (dir == "" || kind == "ventoy" && image == "") {
			m := newLauncher(cmd)
			m.box.SetValue(args[0])
			m.advance()
			return runLauncher(cmd, m)
		}
		if dir == "" {
			return errors.New("choose a destination with --output PATH")
		}
		if s != nil {
			schema, err := s.resolve()
			if err != nil {
				return err
			}
			if err = config.CopyDocument(schema, args[0], dir, kind == "template", force); err != nil {
				return err
			}
			return out.report(c, map[string]string{"output": dir}, "Exported "+safe(dir))
		}
		if kind == "ventoy" && image == "" {
			return errors.New("supply the path on the Ventoy volume with --image /iso/ubuntu.iso")
		}
		if err := config.Export(args[0], dir, image, iso); err != nil {
			return err
		}
		files := []string{"user-data", "meta-data"}
		next := "Use both files together as a NoCloud seed."
		if image != "" {
			files = []string{"autoinstall.yaml", "ventoy.json"}
			next = "Merge the mapping into /ventoy/ventoy.json and place autoinstall.yaml alongside it. Select the template at boot."
		}
		for i, name := range files {
			files[i] = filepath.Join(dir, name)
		}
		return out.report(c, map[string]any{"files": files, "image": image}, "Staged "+safe(strings.Join(files, ", ")), next)
	}
	return c
}

func (out *output) ventoy(inspect bool) *cobra.Command {
	c := &cobra.Command{Use: "ventoy VOLUME", Short: "Check Ubuntu images and templates on a mounted Ventoy volume"}
	fn := config.CheckVentoy
	example(c, "validate ventoy /mnt/Ventoy --image /iso/ubuntu.iso")
	if inspect {
		fn = config.InspectVentoy
		c.Short = "Show Ubuntu auto_install mappings without opening images"
		example(c, "inspect ventoy /mnt/Ventoy")
	}
	image := c.Flags().String("image", "", "Exact image path on the volume, including renamed ISOs")
	c.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return ask(cmd)
		}
		if err := required(cmd, args); err != nil {
			return err
		}
		lines, err := fn(args[0], *image)
		if err != nil {
			return err
		}
		if !inspect {
			lines = append(lines, "Static checks passed · boot and installation untested")
		}
		return out.report(c, lines, lines...)
	}
	return c
}

func (out *output) iso() *cobra.Command {
	c := &cobra.Command{Use: "iso ISO", Short: "List Ubuntu installation sources without mounting the image"}
	example(c, "inspect iso ubuntu.iso")
	c.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return ask(cmd)
		}
		if err := required(cmd, args); err != nil {
			return err
		}
		media, err := config.InspectISO(args[0])
		if err != nil {
			return err
		}
		lines := []string{safe(media.Label)}
		for _, src := range media.Sources {
			label := safe(src.ID + "  " + src.Name["en"])
			if src.Default {
				label += " (default)"
			}
			lines = append(lines, label)
		}
		return out.report(c, media, lines...)
	}
	return c
}

var builtins = []struct {
	Name        string `json:"name"`
	Source      string `json:"source"`
	Description string `json:"description"`
}{
	{"ubuntu-autoinstall", config.UbuntuSource, "Ubuntu unattended installation"},
	{"cloud-init", config.CloudSource, "First-boot cloud provisioning"},
}

func (out *output) discovery(inspect, list *cobra.Command) {
	inspect.AddCommand(out.iso(), out.ventoy(true))
	for _, kind := range []string{"config", "template"} {
		c := &cobra.Command{Use: kind + " FILE", Short: "Show " + kind + " metadata without field values"}
		s := source(c)
		example(c, "inspect "+kind+" host.yaml")
		c.RunE = func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return ask(cmd)
			}
			if err := required(cmd, args); err != nil {
				return err
			}
			schema, err := s.resolve()
			if err != nil {
				return err
			}
			info, err := config.InspectDocument(schema, args[0], kind == "template")
			if err != nil {
				return err
			}
			lines := []string{info.Profile + " · " + info.Format, "Sections  " + safe(strings.Join(info.Sections, ", "))}
			for _, input := range info.Inputs {
				label := "required"
				if input.Default {
					label = "default"
				}
				if input.Secret {
					label = "secret"
				}
				lines = append(lines, fmt.Sprintf("  %-22s  %-8s  %-9s  %s", input.Name, input.Type, label, input.Field))
			}
			return out.report(c, info, lines...)
		}
		inspect.AddCommand(c)
	}
	for _, kind := range []string{"profile", "schema"} {
		c := &cobra.Command{Use: kind + " NAME", Short: "Describe a built-in " + kind}
		if kind == "schema" {
			c.Use = "schema SOURCE"
			c.Short = "List top-level fields of a built-in, local or remote schema"
		}
		example(c, "inspect "+kind+" ubuntu-autoinstall")
		filter := c.Flags().String("filter", "", "Only show matching field paths")
		c.RunE = func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return ask(cmd)
			}
			if err := required(cmd, args); err != nil {
				return err
			}
			for i, b := range builtins {
				if args[0] != b.Name && args[0] != b.Source {
					continue
				}
				catalogs, err := config.Inventory()
				if err != nil {
					return err
				}
				cat := catalogs[i]
				var fields []config.CatalogEntry
				lines := []string{b.Name + " · " + b.Description, fmt.Sprintf("%d top-level properties · %d modules", cat.TopLevel, len(cat.Modules)), cat.Source}
				if kind == "profile" {
					lines = append(lines, "Default output  "+defaultFilename(b.Source))
				}
				for _, field := range cat.Fields {
					if *filter != "" && !strings.Contains(field.Path, *filter) {
						continue
					}
					fields = append(fields, field)
					if *filter != "" || !strings.ContainsAny(field.Path, ".[") && field.Branch == "" {
						lines = append(lines, fmt.Sprintf("  %-36s %s", field.Path, field.Control))
					}
				}
				cat.Fields = fields
				return out.report(c, cat, lines...)
			}
			if kind == "profile" {
				return errors.New("unknown profile · run configx list profiles")
			}
			names, err := config.SchemaFields(args[0])
			if err != nil {
				return err
			}
			lines := []string{"Schema fields"}
			for _, name := range names {
				if strings.Contains(name, *filter) {
					lines = append(lines, safe(name))
				}
			}
			return out.report(c, lines[1:], lines...)
		}
		inspect.AddCommand(c)
		l := &cobra.Command{Use: kind + "s", Short: "List built-in " + kind + "s", Args: cobra.NoArgs}
		example(l, "list "+kind+"s")
		l.RunE = func(cmd *cobra.Command, args []string) error {
			var lines []string
			for _, b := range builtins {
				label := b.Name
				if kind == "schema" {
					label = b.Source
				}
				lines = append(lines, fmt.Sprintf("%-32s %s", label, b.Description))
			}
			return out.report(l, builtins, lines...)
		}
		list.AddCommand(l)
	}
	templates := &cobra.Command{Use: "templates [DIRECTORY]", Short: "List *.template.yaml and *.template.yml files (default current directory)", Args: cobra.MaximumNArgs(1)}
	example(templates, "list templates ./examples")
	templates.RunE = func(c *cobra.Command, args []string) error {
		dir := "."
		if len(args) > 0 {
			dir = args[0]
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		files := []string{}
		for _, e := range entries {
			name := strings.ToLower(e.Name())
			if e.Type().IsRegular() && (strings.HasSuffix(name, ".template.yaml") || strings.HasSuffix(name, ".template.yml")) {
				files = append(files, filepath.Join(dir, e.Name()))
			}
		}
		label := "local templates"
		if len(files) == 1 {
			label = "local template"
		}
		lines := []string{fmt.Sprintf("%d %s", len(files), label)}
		for _, name := range files {
			lines = append(lines, safe(name))
		}
		return out.report(c, files, lines...)
	}
	list.AddCommand(templates)
}

func (out *output) envExample() *cobra.Command {
	c := &cobra.Command{Use: "env FILE", Short: "Generate a value-free .env.example beside a template"}
	s := source(c)
	dest := c.Flags().StringP("output", "o", "", "New example file (default .env.example next to the template)")
	example(c, "export env host.template.yaml")
	c.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return ask(cmd)
		}
		if err := required(cmd, args); err != nil {
			return err
		}
		schema, err := s.resolve()
		if err != nil {
			return err
		}
		path := *dest
		if path == "" {
			path = filepath.Join(filepath.Dir(args[0]), ".env.example")
		}
		if err = config.ExportEnvExample(schema, args[0], path); err != nil {
			return err
		}
		return out.report(cmd, map[string]string{"output": path}, "Wrote "+safe(path), "Copy to .env and uncomment the variables you want to set.")
	}
	return c
}
