package config

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Export creates a new private staging directory. Never replace a live USB's configuration.
func Export(input, dir, image, iso string) error {
	if dir == "" {
		return errors.New("choose a new output directory with --output")
	}
	if image != "" && (!strings.HasPrefix(image, "/") || filepath.Clean(image) != image || !strings.HasSuffix(strings.ToLower(image), ".iso") || clean(image) != image) {
		return errors.New("expected an absolute Ventoy ISO path such as /iso/ubuntu.iso")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	done := false
	defer func() {
		if !done {
			os.Remove(dir)
		}
	}()
	name := "user-data"
	if image != "" {
		name = "autoinstall.yaml"
	}
	output := filepath.Join(dir, name)
	raw, err := os.ReadFile(input)
	if err != nil {
		return err
	}
	doc, err := decode(input, raw)
	if err != nil {
		return err
	}
	if err := unresolved(doc, ""); err != nil {
		return err
	}
	source := UbuntuSource
	if hasCloudHeader(raw) && doc["autoinstall"] == nil {
		if image != "" || iso != "" {
			return errors.New("Ubuntu installer configuration required")
		}
		source = CloudSource
	}
	// Work from a private snapshot so validation and export use identical bytes.
	snapshot := filepath.Join(dir, ".input")
	if err := os.WriteFile(snapshot, raw, 0600); err != nil {
		return err
	}
	defer os.Remove(snapshot)
	if err := Generate(source, Options{NoEnvFile: true, Input: snapshot, Output: output, Batch: true, CloudConfig: true, ISO: iso}); err != nil {
		return err
	}
	defer func() {
		if !done {
			os.Remove(output)
		}
	}()
	meta := "meta-data"
	info := []byte("instance-id: configx-" + rand.Text() + "\n")
	if image != "" {
		meta = "ventoy.json"
		info, err = json.MarshalIndent(object{"auto_install": []object{{"image": image, "template": "/ventoy/autoinstall.yaml", "autosel": 0, "timeout": 0}}}, "", "  ")
		if err != nil {
			return err
		}
	}
	if err = writeConfig(filepath.Join(dir, meta), info, nil); err != nil {
		return err
	}
	done = true
	return nil
}
