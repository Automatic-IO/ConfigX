package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/kdomanski/iso9660"
	"go.yaml.in/yaml/v3"
)

type Media struct {
	Label   string
	Sources []Source
}
type Source struct {
	ID      string
	Default bool
	Name    map[string]string
	Variant string
}

func InspectISO(path string) (Media, error) {
	var media Media
	file, err := os.Open(path)
	if err != nil {
		return media, err
	}
	defer file.Close()
	return inspectImage(file)
}
func inspectImage(file *os.File) (Media, error) {
	var media Media
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		return media, errors.New("select a regular ISO file")
	}
	image, err := iso9660.OpenImage(file)
	if err != nil {
		return media, err
	}
	label, err := image.Label()
	if err != nil {
		return media, err
	}
	media.Label = clean(strings.TrimSpace(label))
	node, err := image.RootDir()
	if err != nil {
		return media, err
	}
	for _, part := range []string{"casper", "install-sources.yaml"} {
		if !node.IsDir() || node.Size() > 16<<20 {
			return media, errors.New("invalid ISO directory")
		}
		children, err := node.GetChildren()
		if err != nil {
			return media, err
		}
		node = nil
		for _, child := range children {
			if strings.EqualFold(strings.ReplaceAll(child.Name(), "_", "-"), part) {
				node = child
				break
			}
		}
		if node == nil {
			return media, fmt.Errorf("Ubuntu ISO is missing %s", part)
		}
	}
	if node.IsDir() || node.Size() > 2<<20 {
		return media, errors.New("invalid installation source catalog")
	}
	raw, err := io.ReadAll(node.Reader())
	if err != nil {
		return media, err
	}
	return parseSources(media.Label, raw)
}

func parseSources(label string, raw []byte) (Media, error) {
	var m Media
	var catalog struct{ Sources []Source }
	if yaml.Unmarshal(raw, &catalog) != nil {
		if err := yaml.Unmarshal(raw, &catalog.Sources); err != nil {
			return m, errors.New("invalid installation sources")
		}
	}
	if len(catalog.Sources) == 0 {
		return m, errors.New("no installation sources")
	}
	seen := map[string]bool{}
	for _, src := range catalog.Sources {
		if seen[src.ID] || src.ID == "" || clean(src.ID) != src.ID {
			return m, errors.New("invalid or duplicate installation source")
		}
		seen[src.ID] = true
	}
	return Media{label, catalog.Sources}, nil
}

// Keep source IDs intact for serialization and distinguish the two desktop
// editions even when the ISO calls the full edition simply "Ubuntu Desktop".
var ubuntuSources = map[string]string{
	"ubuntu-desktop":         "Full Ubuntu Desktop",
	"ubuntu-desktop-minimal": "Minimal Ubuntu Desktop",
	"ubuntu-server":          "Ubuntu Server",
	"ubuntu-server-minimal":  "Minimized Ubuntu Server",
}

func (src Source) DisplayName() string {
	name := clean(src.Name["en"])
	if label := ubuntuSources[src.ID]; label != "" {
		name = label
	}
	if src.Default {
		name = strings.TrimSpace(name + " (default)")
	}
	return name
}

func (m Media) choices() map[string]string {
	out := map[string]string{}
	for _, src := range m.Sources {
		out[src.ID] = src.DisplayName()
	}
	return out
}

func (e *envelope) target(iso, release string) error {
	if iso == "" && release == "" {
		return nil
	}
	if e.ubuntu == nil {
		return errors.New("target options require built-in Ubuntu or cloud-init")
	}
	if release != "" && release != "24.04" && release != "26.04" {
		return errors.New("choose 24.04 or 26.04")
	}
	e.release = release
	if iso != "" {
		media, err := InspectISO(iso)
		if err != nil {
			return err
		}
		if release != "" && !strings.Contains(media.Label, release) {
			return errors.New("ISO label does not match target release")
		}
		e.mediaSources = media.choices()
		e.defaultSource = ""
		for _, src := range media.Sources {
			if src.Default {
				e.defaultSource = src.ID
				break
			}
		}
		e.label = media.Label
	}
	return nil
}
