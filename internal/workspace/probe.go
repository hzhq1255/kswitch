package workspace

import (
	"context"
	"errors"
	"time"

	"github.com/hzhq1255/kswitch/internal/catalog"
	"github.com/hzhq1255/kswitch/internal/kube"
	"github.com/hzhq1255/kswitch/internal/library"
)

type ProbeResult struct {
	ID, Name string
	kube.Result
}

func (w Workspace) ProbeCurrent(ctx context.Context, env string, timeout time.Duration) (ProbeResult, error) {
	active, entry, err := w.active(env)
	if err != nil {
		return ProbeResult{}, err
	}
	result := ProbeResult{Name: active.Details.Context, Result: kube.Probe(ctx, active.Config, timeout)}
	if entry == nil {
		return result, nil
	}
	result.ID, result.Name = entry.ID, entry.Name
	return result, w.saveProbe(*entry, result.Result)
}

func (w Workspace) ProbeEntry(ctx context.Context, id string, timeout time.Duration) (kube.Result, error) {
	var selected catalog.Entry
	var contents []byte
	err := w.store.With(func(tx *library.Session) error {
		var err error
		selected, err = find(tx, id)
		if err == nil {
			contents, err = tx.Read(selected)
		}
		return err
	})
	if err != nil {
		return kube.Result{}, err
	}
	config, err := kube.Parse(contents)
	result := kube.Result{Status: kube.Invalid}
	if err == nil {
		result = kube.Probe(ctx, config, timeout)
	}
	return result, w.saveProbe(selected, result)
}

func (w Workspace) saveProbe(selected catalog.Entry, result kube.Result) error {
	return w.store.With(func(tx *library.Session) error {
		fresh, err := find(tx, selected.ID)
		if err != nil {
			return err
		}
		if fresh.Digest != selected.Digest {
			return errors.New("config changed during probe; result not saved")
		}
		fresh.Probe = catalog.Probe{Time: time.Now().UTC(), Status: result.Status, Version: result.Version}
		return tx.Apply([]library.Change{{Entry: fresh}})
	})
}
