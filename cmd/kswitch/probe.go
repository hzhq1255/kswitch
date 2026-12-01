package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hzhq1255/kswitch/internal/kube"
	"github.com/hzhq1255/kswitch/internal/library"
)

func (a app) probe(args []string) error {
	fs := flags("probe")
	all := fs.Bool("all", false, "")
	timeout := fs.Duration("timeout", 5*time.Second, "")
	if fs.Parse(args) != nil || fs.NArg() > 1 || (*all && fs.NArg() > 0) || *timeout <= 0 || *timeout > time.Minute {
		return flagSyntax
	}
	var targets []library.Entry
	switch {
	case *all:
		var err error
		targets, err = a.entries()
		if err != nil {
			return err
		}
		if len(targets) == 0 {
			return errors.New("no entries to probe")
		}
	case fs.NArg() == 1:
		item, err := a.choose(fs.Arg(0))
		if err != nil {
			return err
		}
		targets = []library.Entry{item.Entry}
	default:
		active, item, err := a.active()
		if err != nil {
			return err
		}
		result := kube.Probe(context.Background(), active.Config, *timeout)
		if item == nil {
			a.probeLine(active.Details.Context, "", result)
		} else {
			a.probeLine(item.Name, item.ID, result)
			if err := a.saveProbe(*item, result); err != nil {
				return err
			}
		}
		if result.Status != kube.Available {
			return errors.New("current identity check did not succeed")
		}
		return nil
	}
	var failed bool
	for _, item := range targets {
		result, err := a.probeManaged(item.ID, *timeout)
		if err != nil {
			fmt.Fprintf(a.out, "%s (%s): %s\n", display(item.Name), item.ID, display(a.lang.text(err.Error())))
		} else {
			a.probeLine(item.Name, item.ID, result)
		}
		failed = failed || err != nil || result.Status != kube.Available
	}
	if failed {
		return errors.New("one or more identity checks did not succeed")
	}
	return nil
}

func (a app) probeManaged(id string, timeout time.Duration) (kube.Result, error) {
	var selected library.Entry
	var contents []byte
	err := a.store.With(func(tx *library.Session) error {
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
		result = kube.Probe(context.Background(), config, timeout)
	}
	return result, a.saveProbe(selected, result)
}

func (a app) saveProbe(selected library.Entry, result kube.Result) error {
	return a.store.With(func(tx *library.Session) error {
		fresh, err := find(tx, selected.ID)
		if err != nil {
			return err
		}
		if fresh.Digest != selected.Digest {
			return errors.New("config changed during probe; result not saved")
		}
		fresh.Probe = library.Probe{Time: time.Now().UTC(), Status: result.Status, Version: result.Version}
		return tx.Apply([]library.Change{{Entry: fresh}})
	})
}

func (a app) probeLine(name, id string, result kube.Result) {
	fmt.Fprint(a.out, display(name))
	if id != "" {
		fmt.Fprintf(a.out, " (%s)", id)
	}
	version := result.Version
	if version == "" {
		version = a.lang.text("not obtained")
	}
	fmt.Fprintf(a.out, a.lang.text(": %s | K8s version: %s\n"), a.lang.text(result.Status), version)
}
