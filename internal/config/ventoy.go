package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

func volumePath(name string) (string, error) {
	if !strings.HasPrefix(name, "/") || name == "/" || name != path.Clean(name) || clean(name) != name {
		return "", errors.New("expected an absolute path within the Ventoy volume")
	}
	return name[1:], nil
}

func volumeFile(root *os.Root, name string) (*os.File, error) {
	rel, err := volumePath(name)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(rel)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("expected a regular file on the volume")
	}
	return root.Open(rel)
}

func volumeData(root *os.Root, name string) ([]byte, error) {
	f, err := volumeFile(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 8<<20+1))
	if len(raw) > 8<<20 {
		return nil, errors.New("Ventoy metadata or template exceeds 8 MiB")
	}
	return raw, err
}

func installationTemplates(value any) ([]string, error) {
	if name, ok := value.(string); ok {
		return []string{name}, nil
	}
	list, _ := value.([]any)
	var names []string
	for _, item := range list {
		name, ok := item.(string)
		if !ok {
			return nil, errors.New("expected template paths")
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, errors.New("no templates configured")
	}
	return names, nil
}

// CheckVentoy never mounts or boots media, follows remote schema hints or
// expands Ventoy macros. The mounted volume is the file resolution boundary.
func CheckVentoy(dir, selected string) ([]string, error) { return ventoyMappings(dir, selected, true) }
func InspectVentoy(dir, selected string) ([]string, error) {
	return ventoyMappings(dir, selected, false)
}
func ventoyMappings(dir, selected string, verify bool) ([]string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	raw, err := volumeData(root, "/ventoy/ventoy.json")
	if err != nil {
		return nil, fmt.Errorf("select the mounted volume root containing ventoy/ventoy.json: %w", err)
	}
	var plugin struct {
		Entries []struct {
			Image    string
			Template any
			AutoSel  *int
		} `json:"auto_install"`
	}
	if err = json.Unmarshal(raw, &plugin); err != nil {
		return nil, errors.New("invalid ventoy.json or auto_install list")
	}
	var results []string
	for _, entry := range plugin.Entries {
		if selected != "" && entry.Image != selected || selected == "" && !strings.Contains(strings.ToLower(entry.Image), "ubuntu") {
			continue
		}
		if !verify {
			paths, err := installationTemplates(entry.Template)
			if err != nil {
				return results, err
			}
			for _, name := range paths {
				results = append(results, clean(entry.Image)+" → "+clean(name))
			}
			continue
		}
		mediaFile, err := volumeFile(root, entry.Image)
		if err != nil {
			return results, err
		}
		media, err := inspectImage(mediaFile)
		mediaFile.Close()
		if err != nil {
			return results, err
		}
		templates, err := installationTemplates(entry.Template)
		if err != nil {
			return results, err
		}
		if entry.AutoSel != nil && (*entry.AutoSel < 0 || *entry.AutoSel > len(templates)) {
			return results, errors.New("autosel is outside the template list")
		}
		for _, name := range templates {
			seed, err := volumeData(root, name)
			if err != nil {
				return results, err
			}
			if !hasCloudHeader(seed) {
				return results, errors.New("expected an Ubuntu #cloud-config template")
			}
			if bytes.Contains(seed, []byte("$$VT_")) || bytes.Contains(seed, []byte("VENTOY_META_DATA_SPLIT")) {
				return results, errors.New("cannot statically validate dynamic or split Ventoy templates")
			}
			if err = validateDocument(UbuntuSource, name, seed, true, "", "", media.choices()); err != nil {
				return results, fmt.Errorf("%s: %w", name, err)
			}
			results = append(results, fmt.Sprintf("Checked %s · %s → %s", media.Label, entry.Image, name))
		}
		if entry.AutoSel != nil && *entry.AutoSel == 0 {
			results = append(results, "Select the template at boot · autosel 0 defaults to no template")
		}
	}
	if len(results) == 0 {
		return nil, errors.New("no matching Ubuntu auto_install image · use --image for a renamed ISO")
	}
	return results, nil
}
