// Package workspace 编排 KSwitch 的应用操作，不处理终端输入、命令行解析或本地化输出。
package workspace

import (
	"errors"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/hzhq1255/kswitch/internal/catalog"
	"github.com/hzhq1255/kswitch/internal/kube"
	"github.com/hzhq1255/kswitch/internal/library"
)

type Workspace struct {
	home  string
	store library.Store
}

func New(home string, store library.Store) Workspace {
	return Workspace{home: home, store: store}
}

type Item struct {
	catalog.Entry
	kube.Details
	Problem error
}

func (item Item) Status() string {
	if item.Problem != nil {
		return kube.Invalid
	}
	if item.Probe.Status == "" {
		return "not probed"
	}
	return item.Probe.Status
}

func (w Workspace) ConfigPath(id string) string { return w.store.Path(id) }

func (w Workspace) DefaultID() string { return w.managedOrigin(w.defaultPath()) }

func (w Workspace) Entries() (entries []catalog.Entry, err error) {
	err = w.store.With(func(tx *library.Session) error {
		entries, err = tx.List()
		return err
	})
	return entries, err
}

func (w Workspace) Catalog() (items []Item, err error) {
	err = w.store.With(func(tx *library.Session) error {
		entries, err := tx.List()
		if err != nil {
			return err
		}
		for _, entry := range entries {
			items = append(items, describeEntry(tx, entry))
		}
		sort.SliceStable(items, func(i, j int) bool {
			return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
		})
		return nil
	})
	return items, err
}

func (w Workspace) Item(id string) (item Item, err error) {
	err = w.store.With(func(tx *library.Session) error {
		entry, err := find(tx, id)
		if err != nil {
			return err
		}
		item = describeEntry(tx, entry)
		return nil
	})
	return item, err
}

func describeEntry(tx *library.Session, entry catalog.Entry) Item {
	data, problem := tx.Read(entry)
	item := Item{Entry: entry, Problem: problem}
	if problem == nil {
		item.Details, item.Problem = kube.Managed(data)
	}
	return item
}

func Filter(items []Item, query, group, probeStatus string) []Item {
	words := strings.Fields(query)
	return slices.DeleteFunc(slices.Clone(items), func(item Item) bool {
		if (group != "" && !strings.EqualFold(group, item.Group)) ||
			(probeStatus != "" && !strings.EqualFold(probeStatus, item.Status())) {
			return true
		}
		return !item.Entry.Matches(words)
	})
}

func Candidates(items []Item, query string) []Item {
	if query == "" {
		return items
	}
	var exact []Item
	for _, item := range items {
		if item.ID == query {
			return []Item{item}
		}
		if strings.EqualFold(item.Name, query) {
			exact = append(exact, item)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return Filter(items, query, "", "")
}

func (w Workspace) Edit(original catalog.Entry, updated catalog.Metadata) error {
	if err := updated.Validate(); err != nil {
		return err
	}
	return w.store.With(func(tx *library.Session) error {
		current, err := find(tx, original.ID)
		if err != nil {
			return err
		}
		if !current.SameMetadata(original) {
			return errors.New("management info changed after selection; re-run edit")
		}
		current.SetMetadata(updated)
		return tx.Apply([]library.Change{{Entry: current}})
	})
}

func find(tx *library.Session, id string) (catalog.Entry, error) {
	entries, err := tx.List()
	if err != nil {
		return catalog.Entry{}, err
	}
	for _, entry := range entries {
		if entry.ID == id {
			return entry, nil
		}
	}
	return catalog.Entry{}, errors.New("selected entry no longer exists")
}

func (w Workspace) Absolute(path string) (string, error) {
	if strings.HasPrefix(path, "~/") {
		path = filepath.Join(w.home, path[2:])
	}
	return filepath.Abs(path)
}
