package activation_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hzhq1255/kswitch/internal/catalog"
	"github.com/hzhq1255/kswitch/internal/commands/activation"
	"github.com/hzhq1255/kswitch/internal/commands/directory"
	"github.com/hzhq1255/kswitch/internal/commands/importconfig"
	"github.com/hzhq1255/kswitch/internal/commands/probe"
	"github.com/hzhq1255/kswitch/internal/library"
)

func TestManagedContextMismatchCannotBeUsedAsAnEntry(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.NotFound(w, r)
	}))
	defer server.Close()

	home := t.TempDir()
	store, err := library.New(filepath.Join(home, "library"))
	if err != nil {
		t.Fatal(err)
	}
	w := activation.New(home, store)
	data := testConfig(server.URL)
	entry := catalog.Entry{
		ID: strings.Repeat("a", 32), Name: "managed", Context: "sample", Digest: library.Digest(data),
		Probe: catalog.Probe{Status: "historical outcome"},
	}
	write := func(contents []byte) {
		t.Helper()
		if err := store.With(func(tx *library.Session) error {
			return tx.Apply([]library.Change{{Entry: entry, Data: contents}})
		}); err != nil {
			t.Fatal(err)
		}
	}
	write(data)
	if _, err := w.SwitchDefault(entry.ID); err != nil {
		t.Fatal(err)
	}
	// 只破坏目录记录，YAML 和摘要仍一致。
	entry.Context = "different"
	write(nil)

	item, err := directory.New(store).Item(entry.ID)
	if err != nil || item.ConfigProblem == nil || item.Probe.Status != entry.Probe.Status {
		t.Fatalf("受管配置异常和历史探测应分别保留: %+v, %v", item, err)
	}
	if _, err := w.ShellPath(entry.ID); err == nil {
		t.Fatal("会话切换接受了不匹配的 context")
	}
	if _, err := w.SwitchDefault(entry.ID); err == nil {
		t.Fatal("全局切换接受了不匹配的 context")
	}
	if _, err := probe.New(store, w).ProbeEntry(t.Context(), entry.ID, time.Second); err == nil || requests.Load() != 0 {
		t.Fatalf("指定探测应在请求前拒绝不匹配的 context: requests=%d, err=%v", requests.Load(), err)
	}
	current, err := w.Current("")
	if err != nil || current.Managed != nil || current.Details.Context != "sample" {
		t.Fatalf("仍应报告实际生效的 context，但不认领为库内条目: %+v, %v", current, err)
	}
}

func TestRefreshPlanStaysBoundToSelectedID(t *testing.T) {
	home := t.TempDir()
	store, err := library.New(filepath.Join(home, "library"))
	if err != nil {
		t.Fatal(err)
	}
	w := activation.New(home, store)
	source := filepath.Join(home, "sample.yaml")
	if err := os.WriteFile(source, testConfig("https://source.example.invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	add := func(digit string) catalog.Entry {
		t.Helper()
		data := testConfig("https://stored.example.invalid")
		entry := catalog.Entry{
			ID: strings.Repeat(digit, 32), Name: digit, Context: "sample", Digest: library.Digest(data),
			Source: catalog.Source{Kind: string(importconfig.LocalFile), Locator: source},
		}
		if err := store.With(func(tx *library.Session) error {
			return tx.Apply([]library.Change{{Entry: entry, Data: data}})
		}); err != nil {
			t.Fatal(err)
		}
		return entry
	}
	_ = add("a")
	selected := add("b")
	plan, problems, err := importconfig.New(home, store).PlanRefresh(t.Context(), selected.ID)
	if err != nil || len(problems) != 0 || !plan.HasChanges() || plan.Items()[0].ExistingID != selected.ID {
		t.Fatalf("刷新预览没有绑定所选 ID: %v, %v, %v", plan, problems, err)
	}
	remove, err := w.PlanRemoval(selected.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := remove.Commit(); err != nil {
		t.Fatal(err)
	}
	if count, err := plan.Commit(); count != 0 || err == nil {
		t.Fatalf("删除后的刷新应拒绝提交: count=%d, err=%v", count, err)
	}
	entries, err := directory.New(store).Entries()
	if err != nil || len(entries) != 1 || entries[0].ID == selected.ID || entries[0].Digest != selected.Digest {
		t.Fatalf("陈旧刷新改变了同来源条目: %v, %v", entries, err)
	}
	if _, _, err := importconfig.New(home, store).PlanRefresh(t.Context(), selected.ID); err == nil {
		t.Fatal("已删除条目不能重新规划刷新")
	}
}

func TestCancelledProbeLeavesHistoryUntouched(t *testing.T) {
	home := t.TempDir()
	store, err := library.New(filepath.Join(home, "library"))
	if err != nil {
		t.Fatal(err)
	}
	data := testConfig("https://source.example.invalid")
	entry := catalog.Entry{
		ID: strings.Repeat("a", 32), Name: "managed", Context: "sample", Digest: library.Digest(data),
		Probe: catalog.Probe{Status: "historic"},
	}
	if err := store.With(func(tx *library.Session) error {
		return tx.Apply([]library.Change{{Entry: entry, Data: data}})
	}); err != nil {
		t.Fatal(err)
	}
	w := activation.New(home, store)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := probe.New(store, w).ProbeEntry(ctx, entry.ID, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("probe err=%v, want context.Canceled", err)
	}
	item, err := directory.New(store).Item(entry.ID)
	if err != nil || item.Probe != entry.Probe {
		t.Fatalf("取消探测改写了历史: %+v, %v", item.Probe, err)
	}
}

func testConfig(server string) []byte {
	return []byte(fmt.Sprintf(`apiVersion: v1
kind: Config
current-context: sample
clusters:
- name: sample
  cluster: {server: %s}
contexts:
- name: sample
  context: {cluster: sample}
`, server))
}
