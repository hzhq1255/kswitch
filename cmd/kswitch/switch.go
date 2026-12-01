package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/hzhq1255/kswitch/internal/kube"
	"github.com/hzhq1255/kswitch/internal/library"
)

func (a app) use(args []string) error {
	local := false
	if len(args) > 0 && (args[0] == "-e" || args[0] == "--env") {
		local, args = true, args[1:]
	}
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) > 1 {
		return flagSyntax
	}
	query := ""
	if len(args) == 1 {
		query = args[0]
	}
	item, err := a.choose(query)
	if err != nil {
		return err
	}
	switcher := func() error {
		return a.store.With(func(tx *library.Session) error {
			entry, err := find(tx, item.ID)
			if err != nil {
				return err
			}
			data, err := tx.Read(entry)
			if err != nil {
				return err
			}
			if _, err := kube.Managed(data); err != nil {
				return err
			}
			target := a.store.Path(entry.ID)
			if local {
				if strings.ContainsRune(target, os.PathListSeparator) {
					return errors.New("managed path cannot be represented as one KUBECONFIG entry")
				}
				// Only the zsh wrapper opts into the extra display line.
				// The raw path follows it and is never translated or sanitized.
				if a.shellWrapper {
					if _, err := fmt.Fprintf(a.out, "KSWITCH-ENV %s\n", fmt.Sprintf(a.lang.text("Switched (env): %s"), display(target))); err != nil {
						return err
					}
				}
				_, err := fmt.Fprintln(a.out, target)
				return err
			}
			if err := replaceDefault(a.defaultPath(), target); err != nil {
				return err
			}
			fmt.Fprintf(a.out, a.lang.text("Global default: %s (%s)\n"), display(entry.Name), entry.ID)
			return nil
		})
	}
	if local {
		return switcher()
	}
	return a.defaultLock(switcher)
}

func replaceDefault(path, target string) error {
	parent := filepath.Dir(path)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		// Symlink creates the absent entry atomically and refuses to overwrite a
		// file created by another process after Lstat.
		if err := os.Symlink(target, path); err != nil {
			return err
		}
		return syncDefault(path)
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return errors.New("default kubeconfig is not a symlink; preserve or move it yourself before switching")
	}
	if samePath(path, target) {
		return syncDefault(path)
	}
	id, err := library.NewID()
	if err != nil {
		return err
	}
	link := filepath.Join(parent, ".kswitch-link-"+id)
	if err := os.Symlink(target, link); err != nil {
		return err
	}
	defer os.Remove(link)
	info, err = os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return errors.New("default kubeconfig changed to a non-symlink; refusing to overwrite")
	}
	if err := os.Rename(link, path); err != nil {
		return err
	}
	return syncDefault(path)
}

// Make the default link (and the .kube directory entry) durable before an old
// global target can be removed. An absent .kube still requires syncing HOME.
func syncDefault(path string) error {
	parent := filepath.Dir(path)
	if err := syncDirectory(parent); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return syncDirectory(filepath.Dir(parent))
}

func syncDirectory(path string) error {
	dir, err := os.OpenFile(path, syscall.O_DIRECTORY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func resolvedPath(path string) string {
	if path == "" {
		return ""
	}
	// Resolve before making the path absolute: filepath.Abs cleans away
	// symlink/.., which the OS follows when client-go opens the original path.
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		absolute, _ := filepath.Abs(resolved)
		return absolute
	}
	if target, err := os.Readlink(path); err == nil {
		if !filepath.IsAbs(target) {
			prefix, _ := filepath.Split(path)
			target = prefix + target
		}
		path = target
	}
	parent, base := filepath.Split(path)
	if parent == "" {
		parent = "."
	}
	if resolved, err := filepath.EvalSymlinks(parent); err == nil {
		absolute, _ := filepath.Abs(filepath.Join(resolved, base))
		return absolute
	}
	return ""
}

func samePath(first, second string) bool {
	origin := resolvedPath(first)
	return origin != "" && origin == resolvedPath(second)
}

func (a app) managedOrigin(path string) string {
	origin := resolvedPath(path)
	if filepath.Dir(origin) != filepath.Join(a.store.Root, "configs") || filepath.Ext(origin) != ".yaml" {
		return ""
	}
	id := strings.TrimSuffix(filepath.Base(origin), ".yaml")
	if a.store.Path(id) != origin {
		return ""
	}
	return id
}

// Read the effective config and identify its entry in the same snapshot.
// The default lock pins the symlink; the library lock recovers any pending
// transaction before client-go reads a managed path.
func (a app) active() (active kube.Active, managed *library.Entry, err error) {
	err = a.defaultLock(func() error {
		env := os.Getenv("KUBECONFIG")
		sources := []string{a.defaultPath()}
		if env != "" {
			sources = filepath.SplitList(env)
		}
		mayUseLibrary := false
		for _, source := range sources {
			if source != "" && a.managedOrigin(source) != "" {
				mayUseLibrary = true
				break
			}
		}
		if !mayUseLibrary {
			active, err = kube.Current(a.defaultPath(), env)
			return err
		}
		return a.store.With(func(tx *library.Session) error {
			active, err = kube.Current(a.defaultPath(), env)
			if err != nil {
				return err
			}
			id := a.managedOrigin(active.Origins[0])
			if id == "" {
				return nil
			}
			for _, origin := range active.Origins[1:] {
				if a.managedOrigin(origin) != id {
					return nil
				}
			}
			item, lookupErr := find(tx, id)
			if lookupErr == nil {
				if _, readErr := tx.Read(item); readErr == nil {
					managed = &item
				}
			}
			return nil
		})
	})
	return active, managed, err
}

func (a app) current(prompt bool) error {
	active, item, err := a.active()
	if err != nil {
		return err
	}
	details := active.Details
	name := details.Context
	if item != nil {
		name = item.Name
	}
	if prompt {
		fmt.Fprintf(a.out, "%s\n%s\n%s\n", display(name), display(details.Context), display(details.Namespace))
		return nil
	}
	tr := a.lang.text
	fmt.Fprintf(a.out, tr("Context: %s\nAPI Server: %s\nUser: %s\nNamespace: %s\n"),
		display(details.Context), display(details.Server), display(details.User), display(details.Namespace))
	var sources []string
	for _, source := range active.Sources {
		if source != "" {
			sources = append(sources, display(source))
		}
	}
	fmt.Fprintf(a.out, tr("Config sources (precedence order): %s\nEffective context from: %s\nCluster from: %s\n"),
		strings.Join(sources, " : "), display(active.Origins[0]), display(active.Origins[1]))
	if len(active.Origins) > 2 {
		fmt.Fprintf(a.out, tr("User from: %s\n"), display(active.Origins[2]))
	}
	if item != nil {
		fmt.Fprintf(a.out, tr("Managed: %s (%s)\n"), display(name), item.ID)
	}
	return nil
}
