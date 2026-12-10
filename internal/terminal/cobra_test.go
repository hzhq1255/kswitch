package terminal

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCobraUsePreservesRootShorthandAndPositionalFlags(t *testing.T) {
	env := isolate(t)
	t.Setenv("_KSWITCH_ZSH_WRAPPER", "")
	names := []string{"completion", "__completeNoDesc", "cur", "current", "use", "--help", "-e", "--env", "--", "--env=true"}
	for i, name := range names {
		source := filepath.Join(env.home, name+".yaml")
		put(t, source, config(fmt.Sprintf("https://cobra-%d.example.invalid", i), "synthetic-token"))
		invoke(t, "y\n", "import", "--no-edit", "--name", name, source)
	}
	paths := make(map[string]string, len(names))
	for _, entry := range entries(t, env.store) {
		paths[entry.Name] = env.store.Path(entry.ID)
	}
	defaultPath := filepath.Join(env.home, ".kube", "config")
	for _, tt := range []struct {
		args  []string
		name  string
		local bool
		pick  bool
	}{
		{args: []string{"completion"}, name: "completion"},
		{args: []string{"__completeNoDesc"}, name: "__completeNoDesc"},
		{args: []string{"cur"}, name: "cur"},
		{args: []string{"use", "current"}, name: "current"},
		{args: []string{"use", "--help"}, name: "--help"},
		{args: []string{"use", "--env=true"}, name: "--env=true"},
		{args: []string{"use", "--", "-e"}, name: "-e"},
		{args: []string{"use", "--", "--"}, name: "--"},
		{args: []string{"use", "-e", "-e"}, name: "-e", local: true},
		{args: []string{"use", "--env", "--env"}, name: "--env", local: true},
		{args: []string{"-e", "--", "--"}, name: "--", local: true},
		{args: []string{"--env", "use"}, name: "use", local: true},
		{args: []string{"use", "--"}, name: "use", pick: true},
		{name: "current", pick: true},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			var out, stderr bytes.Buffer
			input := ""
			if tt.pick {
				id := strings.TrimSuffix(filepath.Base(paths[tt.name]), ".yaml")
				input = id + "\n"
			}
			var before string
			if tt.local {
				var err error
				before, err = os.Readlink(defaultPath)
				if err != nil {
					t.Fatal(err)
				}
			}
			code := Execute(tt.args, strings.NewReader(input), &out, &stderr)
			if code != 0 || (!tt.pick && stderr.Len() != 0) {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, &out, &stderr)
			}
			link, err := os.Readlink(defaultPath)
			if err != nil {
				t.Fatal(err)
			}
			want := paths[tt.name]
			if tt.local {
				if out.String() != want+"\n" || link != before {
					t.Fatalf("session output = %q, default = %q, want path %q and unchanged default", &out, link, want)
				}
			} else if link != want || !strings.HasPrefix(out.String(), "Global default: "+tt.name+" (") {
				t.Fatalf("global output = %q, default = %q, want %q", &out, link, want)
			}
		})
	}
	if got := invoke(t, "", "current", "--prompt"); got != "current\nshared\nteam\n" {
		t.Errorf("current must take precedence over the entry: %q", got)
	}
}

func TestCurrentGettersUseEffectiveConfig(t *testing.T) {
	env := isolate(t)
	path := filepath.Join(env.home, "external.yaml")
	put(t, path, strings.Replace(config("https://external.example.invalid", "test-token"), "user: operator, ", "", 1))
	t.Setenv("KUBECONFIG", path)
	for _, tc := range []struct{ flag, want string }{
		{"--get-config-name", "shared\n"},
		{"--get-context", "shared\n"},
		{"--get-user", "\n"},
		{"--get-cluster", "cluster\n"},
		{"--get-namespace", "team\n"},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			var out, stderr bytes.Buffer
			code := Execute([]string{"current", tc.flag}, strings.NewReader(""), &out, &stderr)
			if code != 0 || out.String() != tc.want || stderr.Len() != 0 {
				t.Errorf("exit %d, stdout %q, stderr %q; want stdout %q", code, &out, &stderr, tc.want)
			}
		})
	}
	t.Setenv("KUBECONFIG", filepath.Join(env.home, "missing.yaml"))
	var out, stderr bytes.Buffer
	code := Execute([]string{"current", "--get-context"}, strings.NewReader(""), &out, &stderr)
	if code != 1 || out.Len() != 0 || stderr.Len() == 0 {
		t.Errorf("exit %d, stdout %q, stderr %q; want error only on stderr", code, &out, &stderr)
	}
}

func TestCobraCommandsPreserveSyntaxErrorsAndStreams(t *testing.T) {
	isolate(t)
	for _, args := range [][]string{
		{"current", "--help"},
		{"current", "--prompt=true"},
		{"current", "--", "--prompt"},
		{"current", "--prompt", "--"},
		{"current", "--get-context", "--get-user"},
		{"current", "--prompt", "--get-cluster"},
		{"current", "--get-config-name=true"},
		{"use", "name", "-e"},
		{"use", "-e", "name", "--env"},
		{"--", "name"},
		{"completion", "zsh"},
		{"__completeNoDesc", "extra"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var out, stderr bytes.Buffer
			if code := Execute(args, strings.NewReader(""), &out, &stderr); code != 1 ||
				out.Len() != 0 || stderr.String() != "kubenav: "+flagSyntax.Error()+"\n" {
				t.Errorf("exit %d, stdout %q, stderr %q", code, &out, &stderr)
			}
		})
	}
}
