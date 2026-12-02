package catalog

import "testing"

func TestImportUsesSourceAndContextBeforeIdenticalContents(t *testing.T) {
	source := Source{Kind: "file", Locator: "/source"}
	existing := []Entry{
		{ID: "original", Source: source, Context: "shared", Digest: "before"},
		{ID: "copy", Source: Source{Kind: "file", Locator: "/copy"}, Context: "shared", Digest: "after"},
	}
	item := ImportCandidate{Source: source, Context: "shared", Digest: "after", Server: "https://test.example.invalid"}
	for _, tc := range []struct {
		refresh bool
		want    ImportDecision
	}{
		{false, ImportDecision{ImportUnchanged, ImportRequiresRefresh, "original", "before"}},
		{true, ImportDecision{ImportRefresh, ImportKeepMetadata, "original", "before"}},
	} {
		if got := PlanImport([]ImportCandidate{item}, existing, tc.refresh)[0]; got != tc.want {
			t.Fatalf("refresh=%t: got %+v, want %+v", tc.refresh, got, tc.want)
		}
	}
}
