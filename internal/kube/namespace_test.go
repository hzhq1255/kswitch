package kube

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestValidateNamespace(t *testing.T) {
	for _, name := range []string{
		"default", "a", "a1", "a-b", "a--b", "kube-system", strings.Repeat("a", 63),
	} {
		if err := ValidateNamespace(name); err != nil {
			t.Errorf("ValidateNamespace(%q) = %v; want nil", name, err)
		}
	}
	for _, name := range []string{
		"", "Default", "-a", "a-", "a_b", "a.b", "a b", "a\nb", "ünicode", strings.Repeat("a", 64),
	} {
		if err := ValidateNamespace(name); err == nil {
			t.Errorf("ValidateNamespace(%q) = nil; want error", name)
		}
	}
}

func TestListNamespacesPaginatesAndSorts(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "Bearer test-only" {
			t.Error("test kubeconfig bearer token was not used")
		}
		if r.Method != http.MethodGet || r.URL.Path != "/prefix/api/v1/namespaces" {
			t.Errorf("unexpected endpoint: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		query := r.URL.Query()
		if query.Get("limit") != strconv.Itoa(namespacePageLimit) {
			t.Errorf("limit = %q; want %d", query.Get("limit"), namespacePageLimit)
		}
		switch query.Get("continue") {
		case "":
			fmt.Fprint(w, `{"kind":"NamespaceList","metadata":{"continue":"next-token"},
				"items":[{"metadata":{"name":"zeta"}},{"metadata":{"name":"alpha"}}]}`)
		case "next-token":
			fmt.Fprint(w, `{"kind":"NamespaceList","metadata":{},
				"items":[{"metadata":{"name":"beta"}},{"metadata":{"name":"alpha"}}]}`)
		default:
			t.Errorf("unexpected continue token %q", query.Get("continue"))
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	names, err := ListNamespaces(context.Background(), trustedProbeConfig(t, server, "/prefix"), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"alpha", "beta", "zeta"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("names = %v; want %v", names, want)
	}
	if requests.Load() != 2 {
		t.Fatalf("requests = %d; want 2 pages", requests.Load())
	}
}

func TestListNamespacesCapsCount(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		page, err := strconv.Atoi(r.URL.Query().Get("continue"))
		if err != nil {
			page = 0
		}
		var items strings.Builder
		for i := 0; i < namespacePageLimit; i++ {
			if i > 0 {
				items.WriteByte(',')
			}
			fmt.Fprintf(&items, `{"metadata":{"name":"ns-%02d-%03d"}}`, page, i)
		}
		// 服务端始终提供下一页，客户端必须按总条数上限停止请求。
		fmt.Fprintf(w, `{"kind":"NamespaceList","metadata":{"continue":"%d"},"items":[%s]}`, page+1, items.String())
	}))
	defer server.Close()

	names, err := ListNamespaces(context.Background(), trustedProbeConfig(t, server, ""), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != maxNamespaces {
		t.Fatalf("names = %d; want %d", len(names), maxNamespaces)
	}
	if requests.Load() != maxNamespaces/namespacePageLimit {
		t.Fatalf("requests = %d; want %d", requests.Load(), maxNamespaces/namespacePageLimit)
	}
}

func TestListNamespacesClassifiesFailures(t *testing.T) {
	t.Run("authentication", func(t *testing.T) {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"message":"secret-body-marker"}`)
		}))
		defer server.Close()
		_, err := ListNamespaces(context.Background(), trustedProbeConfig(t, server, ""), time.Second)
		var listErr ListError
		if !errors.As(err, &listErr) || listErr.Status != Authentication {
			t.Fatalf("err = %v; want %s", err, Authentication)
		}
		if strings.Contains(err.Error(), "secret-body-marker") {
			t.Fatal("response body leaked into the error")
		}
	})

	t.Run("timeout", func(t *testing.T) {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}))
		defer server.Close()
		_, err := ListNamespaces(context.Background(), trustedProbeConfig(t, server, ""), 150*time.Millisecond)
		var listErr ListError
		if !errors.As(err, &listErr) || listErr.Status != Timeout {
			t.Fatalf("err = %v; want %s", err, Timeout)
		}
	})

	t.Run("invalid response", func(t *testing.T) {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"items":[{"metadata":{"name":"valid"}}],"metadata":`)
		}))
		defer server.Close()
		_, err := ListNamespaces(context.Background(), trustedProbeConfig(t, server, ""), time.Second)
		var listErr ListError
		if !errors.As(err, &listErr) || listErr.Status != InvalidNamespaceList {
			t.Fatalf("err = %v; want %s", err, InvalidNamespaceList)
		}
	})

	t.Run("external authentication is not executed", func(t *testing.T) {
		var requests atomic.Int32
		server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			requests.Add(1)
		}))
		defer server.Close()
		data := strings.Replace(testProbeConfig(server.URL), "user: {token: test-only}", `user:
    exec:
      apiVersion: client.authentication.k8s.io/v1
      interactiveMode: Never
      command: test-command-must-not-run`, 1)
		config, err := Parse([]byte(data))
		if err != nil {
			t.Fatal(err)
		}
		_, err = ListNamespaces(context.Background(), config, time.Second)
		var listErr ListError
		if !errors.As(err, &listErr) || listErr.Status != ExternalAuth || requests.Load() != 0 {
			t.Fatalf("err = %v, requests = %d; want %s without networking", err, requests.Load(), ExternalAuth)
		}
	})
}
