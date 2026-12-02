package terminal

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/hzhq1255/kswitch/internal/library"
)

func TestConcurrentSettingsInitialization(t *testing.T) {
	root := filepath.Join(t.TempDir(), ".config", "kswitch")
	const workers = 12
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			lang, err := loadLanguage(root)
			if err != nil || lang != simplifiedChinese {
				t.Errorf("loadLanguage = %v, %v", lang, err)
			}
		})
	}
	wg.Wait()
	path := filepath.Join(root, library.SettingsFilename)
	got, err := os.ReadFile(path)
	if err != nil || string(got) != defaultSettings {
		t.Fatalf("unexpected default settings: %q, %v", got, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("unexpected settings mode: %v, %v", info, err)
	}
	items, err := os.ReadDir(root)
	if err != nil || len(items) != 1 {
		t.Fatalf("initialization left extra files: %v, %v", items, err)
	}
}

func TestSettingsUseXDGAndKeepExistingFiles(t *testing.T) {
	env := isolate(t)
	xdg := filepath.Join(env.home, "preferences")
	t.Setenv("XDG_CONFIG_HOME", xdg)
	path := filepath.Join(xdg, "kswitch", library.SettingsFilename)
	if out := invoke(t, "", "__complete"); out != "" {
		t.Fatalf("unexpected completions for empty library: %q", out)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("shell completion created settings: %v", err)
	}
	if out := invoke(t, "", "help"); !strings.Contains(out, "查看实际生效的配置") || strings.Contains(out, "--lang") {
		t.Fatalf("unexpected help:\n%s", out)
	}
	assertUnchanged := func(want string) {
		t.Helper()
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Fatalf("settings were modified: %q, %v", got, err)
		}
	}
	assertUnchanged(defaultSettings)

	const existing = "{\n  \"language\": \"en\",\n  \"custom\": {\"keep\": true}\n}\n"
	put(t, path, existing)
	if out := invoke(t, "", "help"); !strings.Contains(out, "Show the effective kubeconfig") {
		t.Fatalf("did not apply saved language:\n%s", out)
	}
	assertUnchanged(existing)
	if out, err := attempt("", "tui"); err == nil || err.Error() != "tui requires an interactive terminal" {
		t.Fatalf("TUI did not pick saved English: %q, %v", out, err)
	}

	for _, malformed := range []string{`{"language":`, `{"language":"fr"}`, `null`} {
		put(t, path, malformed)
		if _, err := attempt("", "ls"); err == nil || !strings.Contains(err.Error(), library.SettingsFilename) {
			t.Fatalf("missing configuration error: %v", err)
		}
		assertUnchanged(malformed)
	}
	if _, err := os.Lstat(filepath.Join(env.root, library.SettingsFilename)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("KSWITCH_HOME unexpectedly contains preferences: %v", err)
	}
}

func TestSettingsDoNotFollowSymlink(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "original")
	put(t, target, `{"language":"en"}`)
	if err := os.Symlink(target, filepath.Join(root, library.SettingsFilename)); err != nil {
		t.Fatal(err)
	}
	if _, err := loadLanguage(root); err == nil {
		t.Fatal("settings loader followed a symbolic link")
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != `{"language":"en"}` {
		t.Fatalf("configured symlink target was modified: %q, %v", data, err)
	}
}
