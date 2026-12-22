package config

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRemoteSchema(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			http.Redirect(w, r, "/schema", 302)
		case "/schema":
			if r.Referer() != "" {
				t.Error("redirect leaked origin")
			}
			fmt.Fprint(w, `type: object
properties:
  count:
    $ref: '#/$defs/count'
$defs:
  count:
    type: integer`)
		case "/external":
			fmt.Fprint(w, `{"$ref":"other.json"}`)
		case "/loop":
			http.Redirect(w, r, "/loop", 302)
		case "/slow":
			<-r.Context().Done()
		case "/large":
			fmt.Fprint(w, strings.Repeat(" ", maxSchemaBytes+1))
		case "/invalid":
			fmt.Fprint(w, "<html>private</html>")
		case "/missing":
			http.Error(w, "private", 404)
		default:
			t.Errorf("unexpected fetch %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	path := fixture(t, "count: 1")
	if err := Validate(srv.URL+"/start?token=private", path); err != nil {
		t.Fatal(err)
	}
	if err := Validate(srv.URL+"/schema", fixture(t, "count: bad")); err == nil {
		t.Fatal("local reference ignored")
	}
	for endpoint, want := range map[string]string{
		"/external": "external references disabled", "/loop": "download failed", "/large": "8 MiB", "/invalid": "expected one", "/missing": "HTTP 404",
	} {
		t.Run(endpoint, func(t *testing.T) {
			err := Generate(srv.URL+endpoint+"?token=private", Options{Batch: true, Output: path})
			if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "private") {
				t.Fatalf("unexpected error %v", err)
			}
			if b, err := os.ReadFile(path); err != nil || string(b) != "count: 1" {
				t.Fatal("output changed")
			}
		})
	}
	u, _ := url.Parse(srv.URL + "/slow")
	if _, _, err := fetchSchema(u, 100*time.Millisecond); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatal(err)
	}
}

func TestSchemaURLs(t *testing.T) {
	for _, source := range []string{"ftp://host/private", "http://", "https://user:private@host/", "http://host/#private", "https://host/%zz"} {
		if _, _, err := schemaSource(source); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatalf("unexpected error %v", err)
		}
	}
	from := httptest.NewRequest("GET", "https://example.org", nil)
	to := httptest.NewRequest("GET", "http://example.org", nil)
	if schemaRedirect(to, []*http.Request{from}) == nil {
		t.Fatal("allowed HTTPS downgrade")
	}
}
