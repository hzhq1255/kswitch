package directory

import (
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/hzhq1255/kswitch/internal/catalog"
	"github.com/hzhq1255/kswitch/internal/kube"
	"github.com/hzhq1255/kswitch/internal/library"
	"github.com/hzhq1255/kswitch/internal/managed"
)

// Directory 集中列表、详情与管理信息编辑使用的目录操作。
type Directory interface {
	Entries() ([]catalog.Entry, error)
	Catalog() ([]Item, error)
	Item(id string) (Item, error)
	ConfigPath(id string) string
	Edit(original catalog.Entry, updated catalog.Metadata) error
}

type entryStore interface {
	Path(string) string
	InTransaction(func(library.Transaction) error) error
}

type directory struct{ store entryStore }

func New(store entryStore) Directory { return directory{store: store} }

type Item struct {
	catalog.Entry
	Server, Cluster, User, Namespace string
	Dependencies                     []string
	ConfigProblem                    error
}

// Status 保留既有列表和筛选的优先级；历史观测仍在 Entry.Probe。
func (item Item) Status() string {
	if item.ConfigProblem != nil {
		return kube.Invalid
	}
	if item.Probe.Status == "" {
		return "not probed"
	}
	return item.Probe.Status
}

func (w directory) ConfigPath(id string) string { return w.store.Path(id) }

func (w directory) Entries() (entries []catalog.Entry, err error) {
	err = w.store.InTransaction(func(tx library.Transaction) error {
		entries, err = tx.List()
		return err
	})
	return entries, err
}

func (w directory) Catalog() (items []Item, err error) {
	err = w.store.InTransaction(func(tx library.Transaction) error {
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

func (w directory) Item(id string) (item Item, err error) {
	err = w.store.InTransaction(func(tx library.Transaction) error {
		entry, err := managed.Find(tx, id)
		if err != nil {
			return err
		}
		item = describeEntry(tx, entry)
		return nil
	})
	return item, err
}

func describeEntry(tx library.Transaction, entry catalog.Entry) Item {
	details, problem := managed.Inspect(tx, entry)
	return Item{
		Entry: entry, Server: details.Server, Cluster: details.Cluster, User: details.User,
		Namespace: details.Namespace, Dependencies: details.Dependencies, ConfigProblem: problem,
	}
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

func (w directory) Edit(original catalog.Entry, updated catalog.Metadata) error {
	if err := updated.Validate(); err != nil {
		return err
	}
	return w.store.InTransaction(func(tx library.Transaction) error {
		current, err := managed.Find(tx, original.ID)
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
