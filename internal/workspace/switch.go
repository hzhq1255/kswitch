package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/hzhq1255/kswitch/internal/catalog"
	"github.com/hzhq1255/kswitch/internal/kube"
	"github.com/hzhq1255/kswitch/internal/library"
	"github.com/hzhq1255/kswitch/internal/localfs"
)

func validatedEntry(tx *library.Session, id string) (catalog.Entry, error) {
	entry, err := find(tx, id)
	if err != nil {
		return catalog.Entry{}, err
	}
	data, err := tx.Read(entry)
	if err != nil {
		return catalog.Entry{}, err
	}
	_, err = kube.Managed(data)
	return entry, err
}

func (w Workspace) ShellPath(id string) (string, error) {
	path := w.store.Path(id)
	err := w.store.With(func(tx *library.Session) error {
		if _, err := validatedEntry(tx, id); err != nil {
			return err
		}
		if strings.ContainsRune(path, os.PathListSeparator) {
			return errors.New("managed path cannot be represented as one KUBECONFIG entry")
		}
		return nil
	})
	return path, err
}

func (w Workspace) SwitchDefault(id string) (entry catalog.Entry, err error) {
	err = w.defaultLock(func() error {
		return w.store.With(func(tx *library.Session) error {
			entry, err = validatedEntry(tx, id)
			if err != nil {
				return err
			}
			return replaceDefault(w.defaultPath(), w.store.Path(id))
		})
	})
	return entry, err
}

func replaceDefault(path, target string) error {
	parent := filepath.Dir(path)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		// 原子创建软链接；如果其他进程在 Lstat 之后创建了文件，不会覆盖它。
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

// 删除旧的全局目标前，先持久化默认软链接及 .kube 目录项。
// 即使 .kube 不存在，也要同步 HOME。
func syncDefault(path string) error {
	parent := filepath.Dir(path)
	if err := localfs.SyncDirectory(parent); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return localfs.SyncDirectory(filepath.Dir(parent))
}

func resolvedPath(path string) string {
	if path == "" {
		return ""
	}
	// 先解析软链接，再转绝对路径。filepath.Abs 会提前消去 symlink/..，
	// 而 client-go 打开原路径时由操作系统逐段解析。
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

func (w Workspace) managedOrigin(path string) string {
	origin := resolvedPath(path)
	if filepath.Dir(origin) != filepath.Join(w.store.Root, "configs") || filepath.Ext(origin) != ".yaml" {
		return ""
	}
	id := strings.TrimSuffix(filepath.Base(origin), ".yaml")
	if w.store.Path(id) != origin {
		return ""
	}
	return id
}

// 在同一个快照中读取实际生效的配置并识别所属条目。
// 全局锁防止软链接切换，库锁保证 client-go 读取受管路径前完成事务恢复。
func (w Workspace) active(env string) (active kube.Active, managed *catalog.Entry, err error) {
	err = w.defaultLock(func() error {
		sources := []string{w.defaultPath()}
		if env != "" {
			sources = filepath.SplitList(env)
		}
		mayUseLibrary := false
		for _, source := range sources {
			if source != "" && w.managedOrigin(source) != "" {
				mayUseLibrary = true
				break
			}
		}
		if !mayUseLibrary {
			active, err = kube.Current(w.defaultPath(), env)
			return err
		}
		return w.store.With(func(tx *library.Session) error {
			active, err = kube.Current(w.defaultPath(), env)
			if err != nil {
				return err
			}
			id := w.managedOrigin(active.Origins[0])
			if id == "" {
				return nil
			}
			for _, origin := range active.Origins[1:] {
				if w.managedOrigin(origin) != id {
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

type Current struct {
	Details                                  kube.Details
	Sources                                  []string
	ContextSource, ClusterSource, UserSource string
	Managed                                  *catalog.Entry
}

func (w Workspace) Current(env string) (Current, error) {
	active, entry, err := w.active(env)
	if err != nil {
		return Current{}, err
	}
	result := Current{
		Details: active.Details, Sources: active.Sources, Managed: entry,
		ContextSource: active.Origins[0], ClusterSource: active.Origins[1],
	}
	if len(active.Origins) > 2 {
		result.UserSource = active.Origins[2]
	}
	return result, nil
}

func (w Workspace) defaultPath() string { return filepath.Join(w.home, ".kube", "config") }

func (w Workspace) defaultLock(fn func() error) error {
	// 全局锁不使用库锁的 .lock 后缀，避免路径重合。
	return library.Lock(filepath.Join(w.home, ".kswitch-default.guard"), fn)
}
