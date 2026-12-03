// Package managed 定义跨用例共用的受管条目读取和配置校验。
package managed

import (
	"errors"

	"github.com/hzhq1255/kswitch/internal/catalog"
	"github.com/hzhq1255/kswitch/internal/kube"
)

type entryLister interface {
	List() ([]catalog.Entry, error)
}

func Find(tx entryLister, id string) (catalog.Entry, error) {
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

type configReader interface {
	Read(catalog.Entry) ([]byte, error)
}

func Inspect(tx configReader, entry catalog.Entry) (kube.Details, error) {
	data, err := tx.Read(entry)
	if err != nil {
		return kube.Details{}, err
	}
	return kube.InspectManaged(data, entry.Context)
}
