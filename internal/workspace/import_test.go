package workspace_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hzhq1255/kswitch/internal/catalog"
	"github.com/hzhq1255/kswitch/internal/library"
	"github.com/hzhq1255/kswitch/internal/workspace"
)

func TestImportPlanRejectsAStalePreviewWithoutWriting(t *testing.T) {
	home := t.TempDir()
	store, err := library.New(filepath.Join(home, "library"))
	if err != nil {
		t.Fatal(err)
	}
	w := workspace.New(home, store)
	config := []byte(`apiVersion: v1
kind: Config
current-context: first
clusters:
- name: cluster
  cluster:
    server: https://demo.example.invalid
contexts:
- name: first
  context: {cluster: cluster}
- name: second
  context: {cluster: cluster, namespace: another}
`)
	path := filepath.Join(home, "demo.yaml")
	if err := os.WriteFile(path, config, 0600); err != nil {
		t.Fatal(err)
	}
	sources, err := w.ImportSources(workspace.ImportSource{Kind: workspace.LocalFile, Locator: path})
	if err != nil {
		t.Fatal(err)
	}
	source, err := sources[0].Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	plan := func(contexts ...string) *workspace.ImportPlan {
		t.Helper()
		var draft workspace.ImportDraft
		if problems := draft.Add(t.Context(), source, contexts, catalog.Metadata{}); len(problems) != 0 {
			t.Fatalf("could not prepare contexts: %v", problems)
		}
		p, _, err := w.PlanImport(draft, false)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	stale := plan("first", "first", "second")
	items := stale.Items()
	if len(items) != 2 || items[0].Action != catalog.ImportAdd || items[1].Metadata.Name != "demo/second" {
		t.Fatalf("unexpected preview: %+v", items)
	}
	if entries, err := w.Entries(); err != nil || len(entries) != 0 {
		t.Fatalf("preview wrote entries: %v, %v", entries, err)
	}

	concurrent := plan("first")
	if err := concurrent.EditNew(0, catalog.Metadata{Name: "confirmed", Tags: []string{"keep"}}); err != nil {
		t.Fatal(err)
	}
	view := concurrent.Items()
	view[0].Metadata.Tags[0] = "mutated outside the plan"
	if count, err := concurrent.Commit(); err != nil || count != 1 {
		t.Fatalf("concurrent import: %d, %v", count, err)
	}
	if count, err := stale.Commit(); count != 0 || err == nil || !strings.Contains(err.Error(), "directory changed after preview") {
		t.Fatalf("stale import: %d, %v", count, err)
	}
	entries, err := w.Entries()
	if err != nil || len(entries) != 1 || entries[0].Context != "first" || entries[0].Name != "confirmed" ||
		len(entries[0].Tags) != 1 || entries[0].Tags[0] != "keep" {
		t.Fatalf("stale preview changed the library: %+v, %v", entries, err)
	}
}
