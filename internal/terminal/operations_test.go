package terminal

import (
	"bytes"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hzhq1255/kubenav/internal/catalog"
	"github.com/hzhq1255/kubenav/internal/kube"
	"github.com/hzhq1255/kubenav/internal/library"
)

func TestProbePersistsManagedResultsAndListStaysOffline(t *testing.T) {
	env := isolate(t)
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path == "/version" {
			fmt.Fprint(w, `{"gitVersion":"v1.35.0"}`)
			return
		}
		switch r.Header.Get("Authorization") {
		case "Bearer test-rejected":
			w.WriteHeader(http.StatusUnauthorized)
			return
		case "Bearer test-allowed":
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(201)
		fmt.Fprint(w, `{"kind":"SelfSubjectReview","status":{"userInfo":{"username":"test-user"}}}`)
	}))
	defer server.Close()
	ca := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
	withTLS := func(token string) string {
		return strings.Replace(config(server.URL, token), "}\nusers:", ", certificate-authority-data: "+ca+"}\nusers:", 1)
	}
	for _, name := range []string{"rejected", "allowed"} {
		path := filepath.Join(env.home, name)
		put(t, path, withTLS("test-"+name))
		invoke(t, "y\n", "import", "--no-edit", path)
		if name == "rejected" {
			out, err := attempt("", "probe", "--all")
			if err == nil || err.Error() != "probe failed: authentication failed" || !strings.Contains(out, kube.Available) {
				t.Fatalf("single-target probe --all: %v\n%s", err, out)
			}
		}
	}
	requests.Store(0)
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"probe", "--all"}, strings.NewReader(""), &stdout, &stderr)
	if table := stdout.String(); code != 1 || stderr.String() != "kubenav: one or more checks did not succeed\n" ||
		!strings.HasPrefix(table, "┌") || !strings.HasSuffix(table, "┘\n") ||
		!strings.Contains(table, kube.Available) || !strings.Contains(table, kube.Authentication) ||
		!strings.Contains(table, kube.UnsupportedReview) || !strings.Contains(table, "v1:404 → v1beta1:404 → v1alpha1:404") {
		t.Fatalf("probe --all: code=%d stderr=%q\n%s", code, &stderr, table)
	}
	count := requests.Load()
	if count != 6 {
		t.Fatalf("probe did not run both checks and fall back for the unsupported review API: %d", count)
	}
	out := invoke(t, "", "ls", "--status", kube.Available)
	if !strings.Contains(out, "rejected") || !strings.Contains(out, "allowed") || !strings.Contains(out, "v1.35.0") ||
		strings.Contains(invoke(t, "", "ls", "--status", kube.Authentication), "rejected") || requests.Load() != count {
		t.Fatalf("list failed to show stored results without live requests: %s", out)
	}
	invoke(t, "", "use", "rejected")
	for _, args := range [][]string{{"probe"}, {"probe", "rejected"}} {
		out, err := attempt("", args...)
		if err == nil || err.Error() != "probe failed: authentication failed" || !strings.Contains(out, kube.Available) {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	invoke(t, "", "use", "allowed")
	invoke(t, "", "probe")
	if out := invoke(t, "", "probe", "allowed"); !strings.Contains(out, kube.Available) || !strings.Contains(out, kube.UnsupportedReview) {
		t.Fatalf("unsupported review API obscured the available service:\n%s", out)
	}
	outside := filepath.Join(env.home, "outside")
	put(t, outside, withTLS("test-outside"))
	previous := entries(t, env.store)
	t.Setenv("KUBECONFIG", outside)
	invoke(t, "", "probe")
	next := entries(t, env.store)
	if len(previous) != len(next) || !slices.EqualFunc(previous, next, func(a, b catalog.Entry) bool { return a.ID == b.ID && a.Probe == b.Probe }) {
		t.Fatal("probe of a library-external config modified the directory")
	}
}

func TestCurrentWaitsForAtomicDefaultSwitch(t *testing.T) {
	env := isolate(t)
	for _, name := range []string{"first", "second"} {
		source := filepath.Join(env.home, name)
		put(t, source, config("https://"+name+".example.invalid", "test-only"))
		invoke(t, "y\n", "import", "--no-edit", source)
	}
	invoke(t, "", "use", "first")
	all := entries(t, env.store)
	second := all[slices.IndexFunc(all, func(entry catalog.Entry) bool { return entry.Name == "second" })]
	type outcome struct {
		out string
		err error
	}
	done := make(chan outcome, 1)
	if err := library.Lock(filepath.Join(env.home, ".kswitch-default.guard"), func() error {
		go func() {
			out, err := attempt("", "current")
			done <- outcome{out, err}
		}()
		select {
		case result := <-done:
			return fmt.Errorf("current returned before default was stable: %v\n%s", result.err, result.out)
		case <-time.After(75 * time.Millisecond):
		}
		link := filepath.Join(env.home, ".kube", "next")
		if err := os.Symlink(env.store.Path(second.ID), link); err != nil {
			return err
		}
		return os.Rename(link, filepath.Join(env.home, ".kube", "config"))
	}); err != nil {
		t.Fatal(err)
	}
	result := <-done
	if result.err != nil || !strings.Contains(result.out, "Managed: second ("+second.ID+")") ||
		!strings.Contains(result.out, "https://second.example.invalid") {
		t.Fatalf("mismatched active entry: %v\n%s", result.err, result.out)
	}
}

func TestCurrentProbeRetainsIdentityAcrossSwitch(t *testing.T) {
	env := isolate(t)
	waiting, release := make(chan struct{}), make(chan struct{})
	var finish sync.Once
	unblock := func() { finish.Do(func() { close(release) }) }
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/version" {
			fmt.Fprint(w, `{"gitVersion":"v1.35.0"}`)
			return
		}
		close(waiting)
		select {
		case <-release:
			w.WriteHeader(201)
			fmt.Fprint(w, `{"kind":"SelfSubjectReview","status":{"userInfo":{"username":"test-user"}}}`)
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	defer unblock()
	ca := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
	first := filepath.Join(env.home, "first")
	second := filepath.Join(env.home, "second")
	put(t, first, strings.Replace(config(server.URL, "test-first"), "}\nusers:", ", certificate-authority-data: "+ca+"}\nusers:", 1))
	put(t, second, config("https://second.example.invalid", "test-second"))
	invoke(t, "y\n", "import", "--no-edit", first)
	invoke(t, "y\n", "import", "--no-edit", second)
	invoke(t, "", "use", "first")
	probed := make(chan error, 1)
	go func() {
		_, err := attempt("", "probe")
		probed <- err
	}()
	select {
	case <-waiting:
	case <-time.After(3 * time.Second):
		t.Fatal("current probe did not reach the original API")
	}
	invoke(t, "", "use", "second")
	unblock()
	if err := <-probed; err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries(t, env.store) {
		if (entry.Name == "first" && entry.Probe.Status != kube.Available) ||
			(entry.Name == "second" && !entry.Probe.Time.IsZero()) {
			t.Fatal("probe result was associated with the wrong generation")
		}
	}
}

func TestSymlinkParentTraversalDoesNotAssignManagedIdentity(t *testing.T) {
	env := isolate(t)
	managed := filepath.Join(env.home, "source")
	put(t, managed, config("https://managed.example.invalid", "test-managed"))
	invoke(t, "y\n", "import", "--no-edit", managed)
	before := entries(t, env.store)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/version" {
			fmt.Fprint(w, `{"gitVersion":"v1.35.0"}`)
		} else {
			w.WriteHeader(201)
			fmt.Fprint(w, `{"kind":"SelfSubjectReview","status":{"userInfo":{"username":"test-user"}}}`)
		}
	}))
	defer server.Close()
	ca := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
	other := filepath.Join(env.home, "outside")
	put(t, filepath.Join(other, "configs", before[0].ID+".yaml"),
		strings.Replace(config(server.URL, "test-external"), "}\nusers:", ", certificate-authority-data: "+ca+"}\nusers:", 1))
	if err := os.Mkdir(filepath.Join(other, "child"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(other, "child"), filepath.Join(env.store.Root, "jump")); err != nil {
		t.Fatal(err)
	}
	// filepath.Join 会消去这里要测试的软链接加 .. 路径。
	t.Setenv("KUBECONFIG", env.store.Root+"/jump/../configs/"+before[0].ID+".yaml")
	out := invoke(t, "", "current")
	if !strings.Contains(out, server.URL) || strings.Contains(out, "Managed:") {
		t.Fatalf("external configuration reported as managed:\n%s", out)
	}
	invoke(t, "", "probe")
	after := entries(t, env.store)
	if len(after) != 1 || after[0].Probe != before[0].Probe {
		t.Fatal("external probe altered managed history")
	}
}

func TestGlobalAndLibraryLocksDoNotCollide(t *testing.T) {
	env := isolate(t)
	t.Setenv("KUBENAV_HOME", filepath.Join(env.home, ".kswitch-default"))
	source := filepath.Join(env.home, "source")
	put(t, source, config("https://guards.example.invalid", "test-only"))
	invoke(t, "y\n", "import", "--no-edit", source)
	done := make(chan error, 1)
	go func() {
		_, err := attempt("", "use", "source")
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("switch blocked on its own global lock")
	}
	invoke(t, "", "current")
}

func TestRemovePreviewAndGlobalGuard(t *testing.T) {
	env := isolate(t)
	for _, name := range []string{"keep", "delete"} {
		path := filepath.Join(env.home, name)
		put(t, path, config("https://"+name+".example.invalid", "test-token"))
		invoke(t, "y\n", "import", "--no-edit", path)
	}
	all := entries(t, env.store)
	invoke(t, "", "use", "keep")
	if out, err := attempt("y\n", "rm", "keep"); err == nil || !strings.Contains(err.Error(), "global default") || strings.Contains(out, "[y/N]") {
		t.Fatalf("global removal guard: %v\n%s", err, out)
	}
	item := all[slices.IndexFunc(all, func(e catalog.Entry) bool { return e.Name == "delete" })]
	target := env.store.Path(item.ID)
	alias := filepath.Join(env.home, "shell-alias")
	if err := os.Symlink(target, alias); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", filepath.Join(env.home, "missing")+":"+alias)
	out, err := attempt("n\n", "rm", item.ID)
	if !errors.Is(err, errCancelled) || !strings.Contains(out, "KUBECONFIG references") || !strings.Contains(out, target) {
		t.Fatalf("cancellation or reference preview: %v\n%s", err, out)
	}
	if all := entries(t, env.store); len(all) != 2 {
		t.Fatal("cancelled delete changed directory")
	}
	invoke(t, "y\n", "rm", item.ID)
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removed credential file still present: %v", err)
	}
	if all := entries(t, env.store); len(all) != 1 || all[0].Name != "keep" {
		t.Fatal("delete affected the wrong entries")
	}
}

func TestSSHImportResolvesRemoteFilesAndPreservesOldEntryOnFailure(t *testing.T) {
	env := isolate(t)
	remote := filepath.Join(env.home, "mock-remote")
	bindir := filepath.Join(env.home, "mock-bin")
	trace := filepath.Join(env.home, "ssh-trace")
	t.Setenv("PATH", bindir)
	t.Setenv("KS_TEST_REMOTE", remote)
	t.Setenv("KS_TEST_SSH_TRACE", trace)
	exe := filepath.Join(bindir, "ssh")
	put(t, exe, `#!/bin/sh
set -eu
[ "$#" -eq 8 ] && [ "$1" = -T ] && [ "$6" = -- ] && [ "$7" = deploy@master-alias ]
printf '%s\n' "$8" >> "$KS_TEST_SSH_TRACE"
cd "$KS_TEST_REMOTE"
export PATH=/usr/bin:/bin
printf '%s\n' test-diagnostic-secret >&2
exec /bin/sh -c "$8"
`)
	if err := os.Chmod(exe, 0700); err != nil {
		t.Fatal(err)
	}
	relative := "project 'space'/config;touch injected"
	input := filepath.Join(remote, relative)
	configWithCA := strings.Replace(config("https://ssh.example.invalid", "test-ssh"), "cluster: {server: \"https://ssh.example.invalid\"}", `
  cluster:
    server: https://ssh.example.invalid
    certificate-authority: certificates/my-ca`, 1)
	put(t, input, configWithCA)
	certPath := filepath.Join(filepath.Dir(input), "certificates", "my-ca")
	put(t, certPath, "test-mock-ca")
	args := []string{"import", "--no-edit", "--ssh", "deploy@master-alias", "--remote-path", "~/" + relative}
	out := invoke(t, "y\n", args...)
	if strings.Contains(out, "test-diagnostic-secret") {
		t.Fatal("SSH stderr was unexpectedly exposed")
	}
	first := entries(t, env.store)
	if len(first) != 1 || first[0].Source.Kind != "ssh" || first[0].Source.Path != relative {
		t.Fatal("SSH source metadata not preserved")
	}
	data, err := os.ReadFile(env.store.Path(first[0].ID))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := kube.Parse(data)
	if err != nil || len(parsed.Clusters["cluster"].CertificateAuthorityData) == 0 || parsed.Clusters["cluster"].CertificateAuthority != "" {
		t.Fatal("remote certificate was not embedded")
	}
	if _, err := os.Stat(filepath.Join(remote, "injected")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("remote shell interpreted the source path")
	}
	if err := os.Remove(certPath); err != nil {
		t.Fatal(err)
	}
	args = append([]string{args[0], "--refresh"}, args[1:]...)
	if output, err := attempt("y\n", args...); err == nil || !strings.Contains(output, "cannot read referenced certificate authority") ||
		strings.Contains(output, "test-diagnostic-secret") {
		t.Fatalf("failed remote refresh: %v\n%s", err, output)
	}
	retained, err := os.ReadFile(env.store.Path(first[0].ID))
	if err != nil || library.Digest(data) != library.Digest(retained) || len(entries(t, env.store)) != 1 {
		t.Fatal("failed SSH refresh modified the existing entry")
	}
	if _, err := os.Stat(trace); err != nil {
		t.Fatal("fake SSH command was not exercised")
	}
}

func TestSSHReadRejectsOversizeOutput(t *testing.T) {
	env := isolate(t)
	bin := filepath.Join(env.home, "bin")
	mock := filepath.Join(bin, "ssh")
	put(t, mock, fmt.Sprintf("#!/bin/sh\nexec /usr/bin/head -c %d /dev/zero\n", kube.MaxConfigBytes+1))
	if err := os.Chmod(mock, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	out, err := attempt("", "import", "--no-edit", "--ssh", "test-host", "--remote-path", "/test-config")
	if err == nil || !strings.Contains(out, "exceeds 16 MiB") || len(entries(t, env.store)) != 0 {
		t.Fatalf("SSH limit did not stop import: %v\n%s", err, out)
	}
}
