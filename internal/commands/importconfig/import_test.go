package importconfig_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hzhq1255/kswitch/internal/catalog"
	"github.com/hzhq1255/kswitch/internal/commands/importconfig"
	"github.com/hzhq1255/kswitch/internal/library"
)

func TestImportPlanRejectsAStalePreviewWithoutWriting(t *testing.T) {
	home := t.TempDir()
	store, err := library.New(filepath.Join(home, "library"))
	if err != nil {
		t.Fatal(err)
	}
	importer := importconfig.New(home, store)
	entries := func() ([]catalog.Entry, error) {
		var entries []catalog.Entry
		err := store.InTransaction(func(tx library.Transaction) error {
			var err error
			entries, err = tx.List()
			return err
		})
		return entries, err
	}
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
	sources, err := importer.ImportSources(importconfig.ImportSource{Kind: importconfig.LocalFile, Locator: path})
	if err != nil {
		t.Fatal(err)
	}
	source, err := sources[0].Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	plan := func(contexts ...string) importconfig.ImportPlan {
		t.Helper()
		draft := importconfig.NewImportDraft()
		if problems := draft.Add(t.Context(), source, contexts, catalog.Metadata{}); len(problems) != 0 {
			t.Fatalf("could not prepare contexts: %v", problems)
		}
		p, _, err := importer.PlanImport(draft, false)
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
	if entries, err := entries(); err != nil || len(entries) != 0 {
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
	final, err := entries()
	if err != nil || len(final) != 1 || final[0].Context != "first" || final[0].Name != "confirmed" ||
		len(final[0].Tags) != 1 || final[0].Tags[0] != "keep" {
		t.Fatalf("stale preview changed the library: %+v, %v", final, err)
	}
}
