package main

import (
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hzhq1255/kswitch/internal/library"
)

func TestTUIAndCLIShareManagementOperations(t *testing.T) {
	env := isolate(t)
	bootstrap := filepath.Join(env.home, "bootstrap.yaml")
	put(t, bootstrap, config("https://switch.example.invalid", "test-bootstrap"))
	invoke(t, "y\n", "import", "--no-edit", bootstrap)
	source := filepath.Join(env.home, "source with spaces.yaml")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/version" {
			fmt.Fprint(w, `{"gitVersion":"v1.34.0"}`)
		} else {
			w.WriteHeader(201)
			fmt.Fprint(w, `{"kind":"SelfSubjectReview","status":{"userInfo":{"username":"test-user"}}}`)
		}
	}))
	defer server.Close()
	ca := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
	data := strings.Replace(config(server.URL, "test-tui"), "}\nusers:", ", certificate-authority-data: "+ca+"}\nusers:", 1)
	put(t, source, data)
	bundle := filepath.Join(env.home, "backup bundle.tar.gz")
	restored := filepath.Join(env.home, "alternate library")
	script := []string{
		"import", "1", source, "Lab entry", "test", "west", "from TUI", "y",
		"search west", "group test", "show Lab entry", "edit", "Renamed", "", "", "edited in TUI", "y",
		"probe", "status available", "use", "current", "backup " + bundle,
		"restore " + bundle, restored, "y", "use bootstrap", "rm Renamed", "y", "quit", "",
	}
	output := invoke(t, strings.Join(script, "\n"), "tui")
	for _, expected := range []string{"Cluster: cluster", "from TUI", "K8s version: v1.34.0",
		"Managed: Renamed", "Restore preview", "Restored library:", "Global default: bootstrap"} {
		if !strings.Contains(output, expected) {
			t.Fatalf("TUI missing %q; output:\n%s", expected, output)
		}
	}
	if strings.Contains(output, "kswitch:") {
		t.Fatalf("TUI operations returned an error:\n%s", output)
	}
	original := invoke(t, "", "ls")
	if strings.Contains(original, "Renamed") || !strings.Contains(original, "bootstrap") {
		t.Fatalf("CLI did not see TUI deletion:\n%s", original)
	}
	store, err := library.New(restored)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range entries(t, store) {
		if entry.Name == "Renamed" && entry.Description == "edited in TUI" && entry.Probe.Version == "v1.34.0" {
			found = true
		}
	}
	if !found {
		t.Fatal("restored catalog did not contain the TUI edit and probe")
	}
}
