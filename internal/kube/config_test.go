package kube

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const multi = `apiVersion: v1
kind: Config
current-context: shared
clusters:
- name: cluster
  cluster:
    server: https://one.example.invalid
    certificate-authority: pki/ca.pem
- name: another
  cluster:
    server: https://two.example.invalid
users:
- name: operator
  user:
    tokenFile: auth/token
- name: other
  user:
    token: test-unused-token
contexts:
- name: shared
  context:
    cluster: cluster
    user: operator
    namespace: team
- name: other
  context:
    cluster: another
    user: other
`

func TestSingleContextEmbedsOnlyItsReferences(t *testing.T) {
	original, err := Parse([]byte(multi))
	if err != nil {
		t.Fatal(err)
	}
	var requested []string
	data, details, err := Single(original, "shared", func(path string) ([]byte, error) {
		requested = append(requested, path)
		return []byte("test-inline\n"), nil
	}, func(command string) (string, error) { return command, nil })
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(requested, []string{"pki/ca.pem", "auth/token"}) {
		t.Fatalf("file references: %v", requested)
	}
	config, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Managed(data); err != nil || got.Namespace != "team" || details.User != "operator" {
		t.Fatalf("managed details: %+v, %v", got, err)
	}
	if strings.Contains(string(data), "test-unused-token") || config.AuthInfos["operator"].Token != "test-inline" {
		t.Fatal("single-context config included unrelated or unresolved credentials")
	}
	if original.AuthInfos["operator"].TokenFile != "auth/token" {
		t.Fatal("source configuration was modified")
	}
}

func TestCurrentMergesFirstMapKeyAndTracksOrigins(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	left := `apiVersion: v1
kind: Config
current-context: shared
contexts:
- name: shared
  context: {cluster: cluster, user: operator, namespace: left}
users:
- name: operator
  user: {token: test-left}
`
	for path, data := range map[string]string{a: left, b: multi} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	active, err := NewEffectiveLoader().Current(filepath.Join(dir, "must-not-be-read"), strings.Join([]string{a, "", b}, string(os.PathListSeparator)))
	if err != nil {
		t.Fatal(err)
	}
	if active.Details.Namespace != "left" || active.Details.Server != "https://one.example.invalid" ||
		active.Config.AuthInfos["operator"].Token != "test-left" || !reflect.DeepEqual(active.Origins, []string{a, b, a}) {
		t.Fatalf("wrong effective context: %+v, origins %v", active.Details, active.Origins)
	}
}
