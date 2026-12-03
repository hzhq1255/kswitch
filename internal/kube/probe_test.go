package kube

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestProbeClassifiesWithoutConflatingVersionAndIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, username, want string
		code                 int
	}{
		{"available", "test-user", Available, 201},
		{"anonymous", "system:anonymous", Authentication, 201},
		{"authentication", "", Authentication, 401},
		{"permission", "", Forbidden, 403},
		{"unsupported review", "", Unverified, 404},
		{"invalid identity response", "", Unverified, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer test-only" {
					t.Error("test kubeconfig bearer token was not used")
				}
				switch r.Method + " " + r.URL.Path {
				case "GET /prefix/version":
					fmt.Fprint(w, `{"gitVersion":"v1.33.7-test"}`)
				case "POST /prefix/apis/authentication.k8s.io/v1/selfsubjectreviews":
					w.WriteHeader(tc.code)
					fmt.Fprintf(w, `{"kind":"SelfSubjectReview","status":{"userInfo":{"username":%q}}}`, tc.username)
				default:
					t.Errorf("unexpected endpoint: %s %s", r.Method, r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer server.Close()
			ca := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
			input := strings.Replace(testProbeConfig(server.URL+"/prefix"), "}\nusers:", ", certificate-authority-data: "+ca+"}\nusers:", 1)
			config, err := Parse([]byte(input))
			if err != nil {
				t.Fatal(err)
			}
			if got := NewProber().Probe(context.Background(), config, time.Second); got.Status != tc.want || got.Version != "v1.33.7-test" {
				t.Fatalf("probe %+v; want %s with independent version", got, tc.want)
			}
		})
	}
}

func TestProbeTransportFailuresAndNoExec(t *testing.T) {
	tls := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("untrusted TLS certificate was accepted")
	}))
	tls.Config.ErrorLog = log.New(io.Discard, "", 0)
	tls.StartTLS()
	defer tls.Close()
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer slow.Close()
	defer close(release)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	refused := "http://" + listener.Addr().String()
	listener.Close()
	for _, tc := range []struct {
		name, url, want string
		limit           time.Duration
	}{
		{"TLS", tls.URL, TLSError, time.Second},
		{"timeout", slow.URL, Timeout, 150 * time.Millisecond},
		{"connection refused", refused, Network, time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config, err := Parse([]byte(testProbeConfig(tc.url)))
			if err != nil {
				t.Fatal(err)
			}
			if got := NewProber().Probe(context.Background(), config, tc.limit); got.Status != tc.want || got.Version != "" {
				t.Fatalf("probe %+v; want %s without version", got, tc.want)
			}
		})
	}
	data := strings.Replace(testProbeConfig(refused), "user: {token: test-only}", `user:
    exec:
      apiVersion: client.authentication.k8s.io/v1
      interactiveMode: Never
      command: test-command-must-not-run`, 1)
	config, err := Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if got := NewProber().Probe(context.Background(), config, time.Second); got.Status != ExternalAuth {
		t.Fatalf("exec was not gated: %+v", got)
	}
}

func testProbeConfig(server string) string {
	return fmt.Sprintf(`apiVersion: v1
kind: Config
current-context: test
clusters:
- name: test
  cluster: {server: %q}
users:
- name: test
  user: {token: test-only}
contexts:
- name: test
  context: {cluster: test, user: test}
`, server)
}
