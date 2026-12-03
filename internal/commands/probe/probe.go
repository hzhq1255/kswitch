package probe

import (
	"context"
	"errors"
	"time"

	"github.com/hzhq1255/kswitch/internal/catalog"
	"github.com/hzhq1255/kswitch/internal/kube"
	"github.com/hzhq1255/kswitch/internal/library"
	"github.com/hzhq1255/kswitch/internal/managed"
)

type Observation interface {
	ProbeCurrent(ctx context.Context, env string, timeout time.Duration) (ProbeResult, error)
	ProbeEntry(ctx context.Context, id string, timeout time.Duration) (kube.Result, error)
}

type ProbeResult struct {
	ID, Name string
	kube.Result
}

type store interface {
	InTransaction(func(library.Transaction) error) error
}

type activeReader interface {
	ReadActive(env string) (kube.Active, *catalog.Entry, error)
}

type observation struct {
	store  store
	active activeReader
	prober kube.Prober
}

func New(store store, active activeReader) Observation {
	return observation{store: store, active: active, prober: kube.NewProber()}
}

func (o observation) ProbeCurrent(ctx context.Context, env string, timeout time.Duration) (ProbeResult, error) {
	if err := ctx.Err(); err != nil {
		return ProbeResult{}, err
	}
	active, entry, err := o.active.ReadActive(env)
	if err != nil {
		return ProbeResult{}, err
	}
	result := ProbeResult{Name: active.Details.Context, Result: o.prober.Probe(ctx, active.Config, timeout)}
	if err := ctx.Err(); err != nil {
		return ProbeResult{}, err
	}
	if entry == nil {
		return result, nil
	}
	result.ID, result.Name = entry.ID, entry.Name
	return result, o.saveProbe(ctx, *entry, result.Result)
}

func (o observation) ProbeEntry(ctx context.Context, id string, timeout time.Duration) (kube.Result, error) {
	if err := ctx.Err(); err != nil {
		return kube.Result{}, err
	}
	var selected catalog.Entry
	var contents []byte
	err := o.store.InTransaction(func(tx library.Transaction) error {
		var err error
		selected, err = managed.Find(tx, id)
		if err == nil {
			contents, err = tx.Read(selected)
		}
		return err
	})
	if err != nil {
		return kube.Result{}, err
	}
	config, _, err := kube.ParseManaged(contents, selected.Context)
	if err != nil {
		return kube.Result{}, err
	}
	result := o.prober.Probe(ctx, config, timeout)
	if err := ctx.Err(); err != nil {
		return kube.Result{}, err
	}
	return result, o.saveProbe(ctx, selected, result)
}

func (o observation) saveProbe(ctx context.Context, selected catalog.Entry, result kube.Result) error {
	return o.store.InTransaction(func(tx library.Transaction) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		fresh, err := managed.Find(tx, selected.ID)
		if err != nil {
			return err
		}
		if fresh.Digest != selected.Digest {
			return errors.New("config changed during probe; result not saved")
		}
		// 进入发布后以事务结果为准；迟到的取消不能改变提交结果。
		if err := ctx.Err(); err != nil {
			return err
		}
		fresh.Probe = catalog.Probe{Time: time.Now().UTC(), Status: result.Status, Version: result.Version}
		return tx.Apply([]library.Change{{Entry: fresh}})
	})
}
