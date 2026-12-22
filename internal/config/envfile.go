package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

func (o *Options) loadEnvFile() error {
	if o.NoEnvFile {
		return nil
	}
	path := o.EnvFile
	automatic := path == ""
	if automatic {
		path = ".env"
		if o.template != nil {
			path = filepath.Join(filepath.Dir(o.Input), path)
		}
	}
	info, err := os.Lstat(path)
	if automatic && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s: expected a regular environment file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	values := map[string]string{}
	scanner := bufio.NewScanner(f)
	for n := 1; scanner.Scan(); n++ {
		line := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\uFEFF"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, raw, ok := strings.Cut(strings.TrimPrefix(line, "export "), "=")
		name = strings.TrimSpace(name)
		value, valid := envValue(strings.TrimSpace(raw))
		if !ok || !variableName.MatchString(name) || !valid || !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
			return fmt.Errorf("%s:%d: invalid environment assignment", path, n)
		}
		values[name] = value
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("%s: cannot read environment file: %w", path, err)
	}
	o.envValues = values
	o.EnvFile = path
	return nil
}

// Values are data. Never evaluate shell syntax or expand dollar signs in hashes.
func envValue(s string) (string, bool) {
	if s == "" || (s[0] != '\'' && s[0] != '"') {
		if i := strings.IndexAny(s, "\r\n"); i >= 0 {
			return "", false
		}
		for i := 1; i < len(s); i++ {
			if s[i] == '#' && (s[i-1] == ' ' || s[i-1] == '\t') {
				return strings.TrimSpace(s[:i]), true
			}
		}
		return s, true
	}
	for i := 1; i < len(s); i++ {
		if s[0] == '"' && s[i] == '\\' {
			i++
			continue
		}
		if s[i] != s[0] {
			continue
		}
		if tail := strings.TrimSpace(s[i+1:]); tail != "" && !strings.HasPrefix(tail, "#") {
			return "", false
		}
		if s[0] == '\'' {
			return s[1:i], true
		}
		v, err := strconv.Unquote(s[:i+1])
		return v, err == nil
	}
	return "", false
}

func (o Options) lookupEnv(name string) (string, bool) {
	if v, ok := o.envValues[name]; ok {
		return v, true
	}
	if o.Env {
		return os.LookupEnv(name)
	}
	return "", false
}
