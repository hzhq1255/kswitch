package terminal

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRootCommandRouting(t *testing.T) {
	env := isolate(t)
	t.Setenv("_KSWITCH_ZSH_WRAPPER", "")
	source := filepath.Join(env.home, "source.yaml")
	put(t, source, config("https://registry.example.invalid", "test-token"))
	invoke(t, "y\n", "import", "--no-edit", "--name", "ls", source)
	entry := entries(t, env.store)[0]

	help := invoke(t, "", "help")
	for _, part := range []string{"KubeNav", "kubenav import", "--context", "repeatable", "kubenav probe", "--timeout", "$XDG_CONFIG_HOME/kswitch/config.json"} {
		if !strings.Contains(help, part) {
			t.Errorf("help missing %q: %q", part, help)
		}
	}
	for _, name := range []string{"help", "--help", "-h"} {
		if got := invoke(t, "", name, "ignored"); got != help {
			t.Errorf("%s: unexpected help: %q", name, got)
		}
	}
	if got := invoke(t, "", "ls"); !strings.Contains(got, entry.ID) || strings.Contains(got, "Global default:") {
		t.Errorf("registered command must take precedence over an entry named ls: %q", got)
	}
	for _, args := range [][]string{{"-e", "ls"}, {"--env", "ls"}, {"use", "--env", "ls"}} {
		if got := invoke(t, "", args...); got != env.store.Path(entry.ID)+"\n" {
			t.Errorf("%v: unexpected session path: %q", args, got)
		}
	}
	if got := invoke(t, "", "__complete", "ignored"); got != entry.ID+"\nls\n" {
		t.Errorf("completion with trailing arguments: %q", got)
	}
	for _, tt := range []struct {
		args []string
		code int
	}{
		{nil, 2},
		{[]string{"-unknown"}, 1},
		{[]string{"unknown", "extra"}, 1},
		{[]string{"ls", "--unknown"}, 1},
		{[]string{"show", "ls", "extra"}, 1},
		{[]string{"edit", "ls", "extra"}, 1},
		{[]string{"rm", "ls", "extra"}, 1},
		{[]string{"backup"}, 1},
		{[]string{"current", "--prompt", "extra"}, 1},
		{[]string{"tui", "extra"}, 1},
	} {
		var out, stderr bytes.Buffer
		if got := Execute(tt.args, strings.NewReader("q\n"), &out, &stderr); got != tt.code {
			t.Errorf("%v: exit code = %d, want %d; stderr: %s", tt.args, got, tt.code, &stderr)
		}
	}
	if _, err := os.Lstat(filepath.Join(env.home, ".kube", "config")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("routing checks must not change the global default: %v", err)
	}
}

func TestRootShellDataBypassesLanguageOnlyForExactCalls(t *testing.T) {
	env := isolate(t)
	source := filepath.Join(env.home, "effective.yaml")
	put(t, source, config("https://prompt.example.invalid", "test-token"))
	t.Setenv("KUBECONFIG", source)
	put(t, env.settingsPath, `{`)

	if got := invoke(t, "", "__command_metadata", "flags", "use"); got != "-e\n--env\n" {
		t.Errorf("unexpected completion metadata: %q", got)
	}

	if got := invoke(t, "", "__complete"); got != "" {
		t.Errorf("completion of empty library: %q", got)
	}
	if got := invoke(t, "", "current", "--prompt"); got != "shared\nshared\nteam\n" {
		t.Errorf("unexpected prompt data: %q", got)
	}
	for _, args := range [][]string{{"__complete", "extra"}, {"current", "--prompt", "extra"}, {"current"}, {"-e"}, {"help"}} {
		if _, err := attempt("", args...); err == nil || !strings.Contains(err.Error(), "invalid settings JSON") {
			t.Errorf("%v must read language preferences: %v", args, err)
		}
	}
}
