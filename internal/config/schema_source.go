package config

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Automatic-IO/ConfigX/profiles"
)

const maxSchemaBytes = 8 << 20

const CloudSource = "builtin://cloud-init"
const UbuntuSource = "builtin://ubuntu-autoinstall"

func schemaSource(source string) (object, string, error) {
	if source == CloudSource {
		raw, err := decode(source, profiles.CloudSchema)
		return raw, "https://configx.invalid/cloud-init", err
	}
	if source == UbuntuSource {
		raw, err := decode(source, profiles.UbuntuSchema)
		return raw, "https://configx.invalid/ubuntu-autoinstall", err
	}
	scheme, _, found := strings.Cut(source, "://")
	if !found || strings.Contains(scheme, "/") {
		raw, err := read(source)
		return raw, "https://configx.invalid/schema", err
	}
	u, err := url.Parse(source)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" ||
		(u.Scheme != "https" && u.Scheme != "http") {
		return nil, "", errors.New("expected a local schema path or HTTP(S) URL without credentials or fragment")
	}
	return fetchSchema(u, 20*time.Second)
}

func schemaRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > 5 || req.URL.User != nil || req.URL.Fragment != "" ||
		(req.URL.Scheme != "https" && req.URL.Scheme != "http") ||
		(via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme == "http") {
		return errors.New("schema redirect refused")
	}
	req.Header.Del("Referer")
	return nil
}

func fetchSchema(u *url.URL, timeout time.Duration) (object, string, error) {
	client := http.Client{Timeout: timeout, CheckRedirect: schemaRedirect}
	resp, err := client.Get(u.String())
	if err != nil {
		// Transport errors may contain signed URLs or other private parameters.
		if e, ok := err.(*url.Error); ok && e.Timeout() {
			return nil, "", errors.New("schema download timed out")
		}
		return nil, "", errors.New("schema download failed (check connectivity, TLS and redirects)")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("schema download failed: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSchemaBytes+1))
	if err != nil {
		return nil, "", errors.New("could not read remote schema")
	}
	if len(body) > maxSchemaBytes {
		return nil, "", errors.New("remote schema exceeds 8 MiB")
	}
	raw, err := decode("remote schema", body)
	return raw, resp.Request.URL.String(), err
}
