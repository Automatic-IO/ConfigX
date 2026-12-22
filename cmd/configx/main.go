package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/Automatic-IO/ConfigX/internal/config"
	"github.com/spf13/cobra"
)

func main() {
	if err := command().Execute(); err != nil {
		var draft *config.DraftSaved
		if errors.As(err, &draft) {
			fmt.Println("Saved incomplete draft:", draft.Path)
			fmt.Println("Resume with Edit an existing configuration. The original destination is unchanged.")
			return
		}
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func defaultFilename(schema string) string {
	switch schema {
	case config.UbuntuSource:
		return "autoinstall.yaml"
	case config.CloudSource:
		return "user-data"
	default:
		return "config.yaml"
	}
}

func command() *cobra.Command {
	root := &cobra.Command{Use: "configx", Short: "Build YAML configurations from JSON Schema", SilenceErrors: true, SilenceUsage: true}
	root.Args = cobra.NoArgs
	root.RunE = launch
	var schema string
	var comment bool
	var o config.Options
	generate := &cobra.Command{Use: "generate", Short: "Edit configuration in a terminal or generate validated YAML in batch mode", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmd.Flags().Changed("output") {
				o.Output = defaultFilename(schema)
			}
			if cmd.Flags().Changed("schema-comment") {
				o.SchemaComment = &comment
			}
			o.SavedPath = &o.Output
			if err := config.Generate(schema, o); err != nil {
				return err
			}
			if o.DryRun {
				fmt.Fprintln(cmd.OutOrStdout(), "Configuration valid. No file written.")
			} else {
				fmt.Fprintln(cmd.OutOrStdout(), "Wrote", o.Output)
			}
			return nil
		}}
	f := generate.Flags()
	f.StringVar(&o.Input, "values", "", "Initial configuration (YAML or JSON)")
	f.StringVar(&o.Output, "output", "", "Destination (Ubuntu built-in: autoinstall.yaml, cloud-init built-in: user-data, otherwise config.yaml, replaced on success)")
	f.StringArrayVar(&o.Set, "set", nil, "Override a non-secret field with path=value (repeatable)")
	f.StringArrayVar(&o.Sensitive, "sensitive", nil, "Treat a string path as secret (repeatable)")
	f.StringArrayVar(&o.Files, "secret-file", nil, "Read a sensitive field from path=filename (repeatable)")
	f.BoolVar(&o.Media, "media", false, "Wrap the Ubuntu configuration for installation media without a cloud header")
	f.BoolVar(&o.CloudConfig, "cloud-config", false, "Wrap the output for cloud-init using the matching profile")
	f.BoolVar(&o.Env, "from-env", false, "Read schema x-env bindings")
	f.BoolVar(&o.Batch, "non-interactive", false, "Never prompt")
	f.BoolVar(&o.Missing, "only-missing", false, "Focus the first missing required field in each section")
	f.BoolVar(&o.DryRun, "dry-run", false, "Review without writing a file")
	var withProfile bool
	validate := &cobra.Command{Use: "validate FILE", Short: "Validate an existing file without applying defaults", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := config.ValidateTarget(schema, args[0], withProfile, o.ISO, o.Release); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Configuration valid.")
			return nil
		}}
	validate.Flags().BoolVar(&withProfile, "ready", false, "Also check the matching profile without applying defaults")
	var editOpts config.Options
	edit := &cobra.Command{Use: "edit FILE", Short: "Review and edit an existing YAML configuration in place", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("schema-comment") {
				editOpts.SchemaComment = &comment
			}
			editOpts.ISO, editOpts.Release = o.ISO, o.Release
			saved := args[0]
			editOpts.SavedPath = &saved
			if err := config.Edit(schema, args[0], editOpts); err != nil {
				return err
			}
			if editOpts.DryRun {
				fmt.Fprintln(cmd.OutOrStdout(), "Configuration valid. No file written.")
			} else {
				fmt.Fprintln(cmd.OutOrStdout(), "Configuration saved", saved)
			}
			return nil
		}}
	edit.Flags().BoolVar(&editOpts.DryRun, "dry-run", false, "Review without writing a file")
	edit.Flags().StringArrayVar(&editOpts.Sensitive, "sensitive", nil, "Treat a string path as secret (repeatable)")
	for _, sub := range []*cobra.Command{generate, validate, edit} {
		help := "builtin://ubuntu-autoinstall, builtin://cloud-init, local path or HTTP(S) URL"
		if sub != generate {
			help += " (default: detect from file)"
		}
		sub.Flags().StringVar(&o.ISO, "iso", "", "Read installation sources from a trusted Ubuntu ISO")
		sub.Flags().StringVar(&o.Release, "release", "", "Target Ubuntu LTS release (24.04 or 26.04)")
		sub.Flags().StringVar(&schema, "schema", "", help)
	}
	generate.MarkFlagRequired("schema")
	const commentHelp = "Add a YAML language server schema comment when available"
	generate.Flags().BoolVar(&comment, "schema-comment", true, commentHelp)
	edit.Flags().BoolVar(&comment, "schema-comment", true, commentHelp)
	inspect := &cobra.Command{Use: "inspect-iso ISO", Short: "List Ubuntu installation sources without mounting the ISO", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		media, err := config.InspectISO(args[0])
		if err != nil {
			return err
		}
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(media)
	}}
	var dir, image string
	export := &cobra.Command{Use: "export FILE", Short: "Stage NoCloud files or a Ventoy template and plugin configuration", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error { return config.Export(args[0], dir, image, o.ISO) }}
	export.Flags().StringVar(&dir, "output", "", "New directory to create")
	export.Flags().StringVar(&image, "ventoy-image", "", "ISO path relative to the Ventoy volume root, starting with /")
	export.Flags().StringVar(&o.ISO, "iso", "", "Check sources against the local ISO")
	catalog := &cobra.Command{Use: "inventory", Short: "Print built-in schema and editor field inventory as JSON", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		data, err := config.Inventory()
		if err != nil {
			return err
		}
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(data)
	}}
	var matchImage string
	check := &cobra.Command{Use: "check-ventoy VOLUME", Short: "Check Ubuntu ISO and template mappings on a mounted Ventoy volume", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		results, err := config.CheckVentoy(args[0], matchImage)
		for _, line := range results {
			fmt.Fprintln(cmd.OutOrStdout(), line)
		}
		return err
	}}
	check.Flags().StringVar(&matchImage, "image", "", "Check this exact volume-relative Ubuntu ISO path")
	root.AddCommand(generate, validate, edit, inspect, export, catalog, check)
	return root
}
