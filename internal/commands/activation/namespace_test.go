package activation_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hzhq1255/kubenav/internal/catalog"
	"github.com/hzhq1255/kubenav/internal/commands/activation"
	"github.com/hzhq1255/kubenav/internal/kube"
	"github.com/hzhq1255/kubenav/internal/library"
)

func TestNamespaceSwitchPersistsIntoManagedEntry(t *testing.T) {
	home, store := namespaceFixture(t)
	data := namespaceConfig("https://cluster.example.invalid", "")
	entry := catalog.Entry{
		ID: strings.Repeat("a", 32), Name: "prod", Group: "grp", Description: "desc",
		Tags: []string{"prod"}, Context: "sample", Digest: library.Digest(data),
		Source: catalog.Source{Kind: "local-file", Locator: "/sources/sample.yaml"},
		Probe:  catalog.Probe{Status: kube.Available, Version: "v1.33.7"},
	}
	applyManaged(t, store, entry, data)
	environment := activation.New(home, store)
	if _, err := environment.SwitchDefault(entry.ID); err != nil {
		t.Fatal(err)
	}
	namespaces := activation.NewNamespace(home, store)

	change, err := namespaces.Switch("", "team-a")
	if err != nil {
		t.Fatal(err)
	}
	if change != (activation.NamespaceChange{Name: "prod", ID: entry.ID, Namespace: "team-a"}) {
		t.Fatalf("change = %+v", change)
	}

	fresh, stored := readManaged(t, store, entry.ID)
	if fresh.ID != entry.ID || !fresh.SameMetadata(entry) || fresh.Source != entry.Source {
		t.Fatalf("切换改动了条目身份或元信息: %+v", fresh)
	}
	if fresh.Digest == entry.Digest || fresh.Digest != library.Digest(stored) {
		t.Fatalf("digest = %s; want new digest matching stored data", fresh.Digest)
	}
	if fresh.Probe != entry.Probe {
		t.Fatalf("probe = %+v; want preserved %+v", fresh.Probe, entry.Probe)
	}
	_, details, err := kube.ParseManaged(stored, fresh.Context)
	if err != nil || details.Namespace != "team-a" {
		t.Fatalf("stored namespace = %q, %v; want team-a", details.Namespace, err)
	}
	current, err := environment.Current("")
	if err != nil || current.Managed == nil || current.Details.Namespace != "team-a" {
		t.Fatalf("当前生效配置 = %+v, %v; want managed entry in team-a", current, err)
	}

	// 切换到相同命名空间不重写配置，摘要保持不变。
	if _, err := namespaces.Switch("", "team-a"); err != nil {
		t.Fatal(err)
	}
	again, _ := readManaged(t, store, entry.ID)
	if again.Digest != fresh.Digest {
		t.Fatalf("重复切换改写了摘要: %s -> %s", fresh.Digest, again.Digest)
	}
}

func TestNamespaceSwitchRejectsUnmanagedConfig(t *testing.T) {
	home, store := namespaceFixture(t)
	namespaces := activation.NewNamespace(home, store)
	path := filepath.Join(home, "outside.yaml")
	original := testConfig("https://outside.example.invalid")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := namespaces.Switch(path, "team-a"); err == nil || !strings.Contains(err.Error(), "not a managed entry") {
		t.Fatalf("err = %v; want unmanaged refusal", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(original) {
		t.Fatal("unmanaged config was modified")
	}
}

func TestNamespaceSwitchRejectsInvalidName(t *testing.T) {
	home, store := namespaceFixture(t)
	data := namespaceConfig("https://cluster.example.invalid", "")
	entry := catalog.Entry{
		ID: strings.Repeat("b", 32), Name: "prod", Context: "sample", Digest: library.Digest(data),
	}
	applyManaged(t, store, entry, data)
	environment := activation.New(home, store)
	if _, err := environment.SwitchDefault(entry.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := activation.NewNamespace(home, store).Switch("", "Team_A"); err == nil {
		t.Fatal("非法命名空间未被拒绝")
	}
	fresh, _ := readManaged(t, store, entry.ID)
	if fresh.Digest != entry.Digest {
		t.Fatal("非法输入改写了配置")
	}
}

func TestNamespaceSwitchRefusesExternalEdit(t *testing.T) {
	home, store := namespaceFixture(t)
	data := namespaceConfig("https://cluster.example.invalid", "")
	entry := catalog.Entry{
		ID: strings.Repeat("c", 32), Name: "prod", Context: "sample", Digest: library.Digest(data),
	}
	applyManaged(t, store, entry, data)
	environment := activation.New(home, store)
	if _, err := environment.SwitchDefault(entry.ID); err != nil {
		t.Fatal(err)
	}

	racing := &racingStore{Store: store}
	racing.edit = func() {
		updated := namespaceConfig("https://cluster.example.invalid", "elsewhere")
		entry.Digest = library.Digest(updated)
		applyManaged(t, store, entry, updated)
	}
	// 读取生效条目后、写入事务前模拟其他进程改写条目。
	if _, err := activation.NewNamespace(home, racing).Switch("", "team-a"); err == nil ||
		!strings.Contains(err.Error(), "changed outside kubenav") {
		t.Fatalf("err = %v; want external edit refusal", err)
	}
	fresh, stored := readManaged(t, store, entry.ID)
	_, details, err := kube.ParseManaged(stored, fresh.Context)
	if err != nil || details.Namespace != "elsewhere" {
		t.Fatalf("被拒绝的切换覆盖了外部修改: %q, %v", details.Namespace, err)
	}
}

func TestNamespaceReportsChangedManagedConfig(t *testing.T) {
	home, store := namespaceFixture(t)
	data := namespaceConfig("https://cluster.example.invalid", "team-a")
	entry := catalog.Entry{
		ID: strings.Repeat("9", 32), Name: "alpha", Context: "sample", Digest: library.Digest(data),
	}
	applyManaged(t, store, entry, data)
	environment := activation.New(home, store)
	if _, err := environment.SwitchDefault(entry.ID); err != nil {
		t.Fatal(err)
	}
	// 模拟外部手改受管 YAML：内容仍合法，但目录记录中的摘要不再匹配。
	edited := namespaceConfig("https://cluster.example.invalid", "team-b")
	if err := os.WriteFile(store.Path(entry.ID), edited, 0600); err != nil {
		t.Fatal(err)
	}

	namespaces := activation.NewNamespace(home, store)
	for _, check := range []struct {
		name string
		call func() error
	}{
		{"switch", func() error { _, err := namespaces.Switch("", "team-a"); return err }},
		{"local candidates", func() error { _, err := namespaces.LocalCandidates(""); return err }},
		{"candidates", func() error { _, err := namespaces.Candidates("", time.Second); return err }},
	} {
		if err := check.call(); err == nil || !strings.Contains(err.Error(), "changed outside kubenav") {
			t.Fatalf("%s err = %v; want changed outside kubenav", check.name, err)
		}
	}

	// use 仍应报告摘要不匹配，而不是被新的命名空间错误掩盖。
	if _, err := environment.SwitchDefault(entry.ID); err == nil || !strings.Contains(err.Error(), "managed config digest mismatch") {
		t.Fatalf("use err = %v; want digest mismatch", err)
	}

	// current 仍能读取手改后的生效配置，只是不再认领为受管条目。
	current, err := environment.Current("")
	if err != nil || current.Managed != nil || current.Details.Namespace != "team-b" {
		t.Fatalf("current = %+v, %v; want external namespace team-b without managed entry", current, err)
	}

	// 真正库外配置仍按未受管拒绝。
	outside := filepath.Join(home, "outside.yaml")
	if err := os.WriteFile(outside, namespaceConfig("https://outside.example.invalid", "team-a"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := namespaces.Switch(outside, "team-a"); err == nil || !strings.Contains(err.Error(), "not a managed entry") {
		t.Fatalf("outside err = %v; want unmanaged refusal", err)
	}

	// 被拒绝的切换不得覆盖外部修改。
	after, err := os.ReadFile(store.Path(entry.ID))
	if err != nil || string(after) != string(edited) {
		t.Fatal("rejected namespace switch overwrote externally edited config")
	}
}

func TestNamespaceCandidatesOnlineExactServerList(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/namespaces" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"kind":"NamespaceList","metadata":{},"items":[
			{"metadata":{"name":"zeta"}},{"metadata":{"name":"alpha"}}]}`)
	}))
	defer server.Close()

	home, store := namespaceFixture(t)
	// 库内其他条目的命名空间不得并入在线列表。
	for i, spec := range []struct{ id, namespace string }{
		{"d", "ns-a"}, {"e", "ns-b"},
	} {
		data := namespaceConfig(fmt.Sprintf("https://entries-%d.example.invalid", i), spec.namespace)
		entry := catalog.Entry{
			ID: strings.Repeat(spec.id, 32), Name: spec.id, Context: "sample", Digest: library.Digest(data),
		}
		applyManaged(t, store, entry, data)
	}
	// 当前命名空间不在服务端列表中，也不得补在候选前面。
	data := namespaceConfig(server.URL, "team-a")
	entry := catalog.Entry{
		ID: strings.Repeat("a", 32), Name: "prod", Context: "sample", Digest: library.Digest(data),
	}
	applyManaged(t, store, entry, data)
	environment := activation.New(home, store)
	if _, err := environment.SwitchDefault(entry.ID); err != nil {
		t.Fatal(err)
	}

	counted := &countingStore{Store: store}
	candidates, err := activation.NewNamespace(home, counted).Candidates("", 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !candidates.Online || candidates.Reason != "" {
		t.Fatalf("candidates = %+v; want online without reason", candidates)
	}
	if want := "alpha,zeta"; strings.Join(candidates.Names, ",") != want {
		t.Fatalf("names = %v; want exactly %s", candidates.Names, want)
	}
	if requests.Load() != 1 {
		t.Fatalf("requests = %d; want 1", requests.Load())
	}
	// 在线路径不扫描库内命名空间，只保留读取生效条目所需的一次事务。
	if counted.transactions != 1 {
		t.Fatalf("library transactions = %d; want 1", counted.transactions)
	}
}

func TestNamespaceCandidatesOfflineUnion(t *testing.T) {
	home, store := namespaceFixture(t)
	for i, spec := range []struct{ id, namespace string }{
		{"d", "ns-a"}, {"e", "ns-b"}, {"f", "ns-b"},
	} {
		data := namespaceConfig(fmt.Sprintf("https://entries-%d.example.invalid", i), spec.namespace)
		entry := catalog.Entry{
			ID: strings.Repeat(spec.id, 32), Name: spec.id, Context: "sample", Digest: library.Digest(data),
		}
		applyManaged(t, store, entry, data)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	data := namespaceConfig("http://"+address, "live-ns")
	entry := catalog.Entry{
		ID: strings.Repeat("a", 32), Name: "prod", Context: "sample", Digest: library.Digest(data),
	}
	applyManaged(t, store, entry, data)
	environment := activation.New(home, store)
	if _, err := environment.SwitchDefault(entry.ID); err != nil {
		t.Fatal(err)
	}

	candidates, err := activation.NewNamespace(home, store).Candidates("", 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if candidates.Online || candidates.Reason != kube.Network {
		t.Fatalf("candidates = %+v; want offline with reason %q", candidates, kube.Network)
	}
	if candidates.Current != "live-ns" {
		t.Fatalf("current = %q; want live-ns", candidates.Current)
	}
	want := "default,live-ns,ns-a,ns-b"
	if strings.Join(candidates.Names, ",") != want {
		t.Fatalf("names = %v; want %s", candidates.Names, want)
	}
}

func TestNamespaceLocalCandidatesOfflineUnion(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()

	home, store := namespaceFixture(t)
	for i, spec := range []struct{ id, namespace string }{
		{"d", "ns-a"}, {"e", "ns-b"}, {"f", "ns-b"},
	} {
		data := namespaceConfig(fmt.Sprintf("https://entries-%d.example.invalid", i), spec.namespace)
		entry := catalog.Entry{
			ID: strings.Repeat(spec.id, 32), Name: spec.id, Context: "sample", Digest: library.Digest(data),
		}
		applyManaged(t, store, entry, data)
	}
	// 当前命名空间的服务器不可达，但本地候选不得尝试访问集群。
	data := namespaceConfig(server.URL, "live-ns")
	entry := catalog.Entry{
		ID: strings.Repeat("a", 32), Name: "prod", Context: "sample", Digest: library.Digest(data),
	}
	applyManaged(t, store, entry, data)
	environment := activation.New(home, store)
	if _, err := environment.SwitchDefault(entry.ID); err != nil {
		t.Fatal(err)
	}

	candidates, err := activation.NewNamespace(home, store).LocalCandidates("")
	if err != nil {
		t.Fatal(err)
	}
	if candidates.Online || candidates.Reason != "" {
		t.Fatalf("candidates = %+v; want offline without reason", candidates)
	}
	if candidates.Current != "live-ns" {
		t.Fatalf("current = %q; want live-ns", candidates.Current)
	}
	want := "default,live-ns,ns-a,ns-b"
	if strings.Join(candidates.Names, ",") != want {
		t.Fatalf("names = %v; want %s", candidates.Names, want)
	}
	if requests.Load() != 0 {
		t.Fatalf("requests = %d; want none for local candidates", requests.Load())
	}
}

func TestNamespaceLocalCandidatesRejectsUnmanagedConfig(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()
	home, store := namespaceFixture(t)
	live := filepath.Join(home, "live.yaml")
	if err := os.WriteFile(live, namespaceConfig(server.URL, "team-a"), 0600); err != nil {
		t.Fatal(err)
	}

	counted := &countingStore{Store: store}
	candidates, err := activation.NewNamespace(home, counted).LocalCandidates(live)
	if err == nil || !strings.Contains(err.Error(), "not a managed entry") {
		t.Fatalf("err = %v; want unmanaged refusal", err)
	}
	if len(candidates.Names) != 0 || candidates.Current != "" || candidates.Online || candidates.Reason != "" {
		t.Fatalf("candidates = %+v; want zero value on unmanaged config", candidates)
	}
	if requests.Load() != 0 || counted.transactions != 0 {
		t.Fatalf("requests = %d, transactions = %d; want no work for unmanaged config", requests.Load(), counted.transactions)
	}
}

func TestNamespaceCandidatesContextCancellationStopsList(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cancel bool
		want   error
	}{
		{"canceled", true, context.Canceled},
		{"deadline", false, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				select {
				case <-started:
				default:
					close(started)
				}
				<-r.Context().Done()
			}))
			defer server.Close()
			home, store := managedNamespaceFixture(t, namespaceConfig(server.URL, "team-a"), "d")

			ctx, cancel := context.WithCancel(context.Background())
			if !tc.cancel {
				cancel()
				ctx, cancel = context.WithTimeout(context.Background(), 300*time.Millisecond)
			}
			defer cancel()

			type result struct {
				candidates activation.NamespaceCandidates
				err        error
			}
			done := make(chan result, 1)
			go func() {
				candidates, err := activation.NewNamespace(home, store).CandidatesContext(ctx, "", 30*time.Second)
				done <- result{candidates, err}
			}()
			<-started
			if tc.cancel {
				cancel()
			}
			select {
			case got := <-done:
				if !errors.Is(got.err, tc.want) {
					t.Fatalf("err = %v; want %v", got.err, tc.want)
				}
				// 取消或截止时间不得回退到离线候选。
				if len(got.candidates.Names) != 0 || got.candidates.Current != "" || got.candidates.Online || got.candidates.Reason != "" {
					t.Fatalf("candidates = %+v; want zero value when canceled", got.candidates)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("CandidatesContext did not stop after cancellation")
			}
		})
	}
}

func TestNamespaceCandidatesReason(t *testing.T) {
	t.Run("authentication", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"message":"secret-body-marker"}`)
		}))
		defer server.Close()
		home, store := managedNamespaceFixture(t, namespaceConfig(server.URL, "team-a"), "a")
		candidates, err := activation.NewNamespace(home, store).Candidates("", time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if candidates.Online || candidates.Reason != kube.Authentication {
			t.Fatalf("candidates = %+v; want reason %q", candidates, kube.Authentication)
		}
		if strings.Contains(candidates.Reason, "secret-body-marker") {
			t.Fatal("response body leaked into the reason")
		}
		if strings.Join(candidates.Names, ",") != "default,team-a" {
			t.Fatalf("names = %v; want offline union", candidates.Names)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}))
		defer server.Close()
		home, store := managedNamespaceFixture(t, namespaceConfig(server.URL, "team-a"), "b")
		candidates, err := activation.NewNamespace(home, store).Candidates("", 150*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if candidates.Online || candidates.Reason != kube.Timeout {
			t.Fatalf("candidates = %+v; want reason %q", candidates, kube.Timeout)
		}
	})

	t.Run("external authentication is not executed", func(t *testing.T) {
		var requests atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			requests.Add(1)
		}))
		defer server.Close()
		home, store := managedNamespaceFixture(t, namespaceExecConfig(server.URL), "c")
		candidates, err := activation.NewNamespace(home, store).Candidates("", time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if candidates.Online || candidates.Reason != kube.ExternalAuth {
			t.Fatalf("candidates = %+v; want reason %q", candidates, kube.ExternalAuth)
		}
		if requests.Load() != 0 {
			t.Fatalf("requests = %d; want none for external authentication", requests.Load())
		}
	})
}

func TestNamespaceCandidatesRejectsUnmanagedConfig(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()
	home, store := namespaceFixture(t)
	live := filepath.Join(home, "live.yaml")
	if err := os.WriteFile(live, namespaceConfig(server.URL, "team-a"), 0600); err != nil {
		t.Fatal(err)
	}

	counted := &countingStore{Store: store}
	candidates, err := activation.NewNamespace(home, counted).Candidates(live, time.Second)
	if err == nil || !strings.Contains(err.Error(), "not a managed entry") {
		t.Fatalf("err = %v; want unmanaged refusal", err)
	}
	if len(candidates.Names) != 0 || candidates.Online || candidates.Reason != "" {
		t.Fatalf("candidates = %+v; want zero value on unmanaged config", candidates)
	}
	if requests.Load() != 0 || counted.transactions != 0 {
		t.Fatalf("requests = %d, transactions = %d; want no work for unmanaged config", requests.Load(), counted.transactions)
	}
}

// countingStore 统计候选计算对受管库的访问次数。
type countingStore struct {
	library.Store
	transactions int
}

func (s *countingStore) InTransaction(fn func(library.Transaction) error) error {
	s.transactions++
	return s.Store.InTransaction(fn)
}

// managedNamespaceFixture 写入并切换到单个受管条目，返回其生效配置所在的 HOME。
func managedNamespaceFixture(t *testing.T, data []byte, id string) (string, library.Store) {
	t.Helper()
	home, store := namespaceFixture(t)
	entry := catalog.Entry{
		ID: strings.Repeat(id, 32), Name: "prod", Context: "sample", Digest: library.Digest(data),
	}
	applyManaged(t, store, entry, data)
	if _, err := activation.New(home, store).SwitchDefault(entry.ID); err != nil {
		t.Fatal(err)
	}
	return home, store
}

// racingStore 在指定的事务调用前执行一次外部改写，用于测试读取与写入之间的窗口。
type racingStore struct {
	library.Store
	edit  func()
	calls int
}

func (s *racingStore) InTransaction(fn func(library.Transaction) error) error {
	s.calls++
	if s.calls == 2 && s.edit != nil {
		s.edit()
	}
	return s.Store.InTransaction(fn)
}

func namespaceFixture(t *testing.T) (string, library.Store) {
	t.Helper()
	home := t.TempDir()
	store, err := library.New(filepath.Join(home, "library"))
	if err != nil {
		t.Fatal(err)
	}
	return home, store
}

func applyManaged(t *testing.T, store library.Store, entry catalog.Entry, data []byte) {
	t.Helper()
	if err := store.With(func(tx *library.Session) error {
		return tx.Apply([]library.Change{{Entry: entry, Data: data}})
	}); err != nil {
		t.Fatal(err)
	}
}

func readManaged(t *testing.T, store library.Store, id string) (catalog.Entry, []byte) {
	t.Helper()
	var entry catalog.Entry
	var data []byte
	err := store.With(func(tx *library.Session) error {
		entries, err := tx.List()
		if err != nil {
			return err
		}
		for _, item := range entries {
			if item.ID != id {
				continue
			}
			entry = item
			data, err = tx.Read(item)
			return err
		}
		return fmt.Errorf("entry %s not found", id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return entry, data
}

func namespaceExecConfig(server string) []byte {
	return []byte(fmt.Sprintf(`apiVersion: v1
kind: Config
current-context: sample
clusters:
- name: sample
  cluster: {server: %s}
contexts:
- name: sample
  context: {cluster: sample, user: exec-user}
users:
- name: exec-user
  user:
    exec:
      apiVersion: client.authentication.k8s.io/v1
      interactiveMode: Never
      command: test-command-must-not-run
`, server))
}

func namespaceConfig(server, namespace string) []byte {
	context := "cluster: sample"
	if namespace != "" {
		context += ", namespace: " + namespace
	}
	return []byte(fmt.Sprintf(`apiVersion: v1
kind: Config
current-context: sample
clusters:
- name: sample
  cluster: {server: %s}
contexts:
- name: sample
  context: {%s}
`, server, context))
}
