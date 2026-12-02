package terminal

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/hzhq1255/kswitch/internal/catalog"
	"github.com/hzhq1255/kswitch/internal/kube"
	"github.com/hzhq1255/kswitch/internal/workspace"
)

const defaultProbeTimeout = 5 * time.Second

func (a app) probe(args []string) error {
	fs := flags("probe")
	all := fs.Bool("all", false, "")
	timeout := fs.Duration("timeout", defaultProbeTimeout, "")
	if fs.Parse(args) != nil || fs.NArg() > 1 || (*all && fs.NArg() > 0) || *timeout <= 0 || *timeout > time.Minute {
		return flagSyntax
	}
	switch {
	case *all:
		return a.probeAll(*timeout)
	case fs.NArg() == 1:
		item, err := a.choose(fs.Arg(0))
		if err != nil {
			return err
		}
		return a.probeItem(item, *timeout)
	default:
		return a.probeCurrent(*timeout)
	}
}

func (a app) probeItem(item workspace.Item, timeout time.Duration) error {
	return a.probeEntries([]catalog.Entry{item.Entry}, timeout)
}

func (a app) probeCurrent(timeout time.Duration) error {
	report, err := a.workspace.ProbeCurrent(context.Background(), os.Getenv("KUBECONFIG"), timeout)
	if report.Status != "" {
		a.probeLine(report.Name, report.ID, report.Result)
	}
	if err != nil {
		return err
	}
	if report.Status != kube.Available {
		return errors.New("current identity check did not succeed")
	}
	return nil
}

func (a app) probeAll(timeout time.Duration) error {
	targets, err := a.workspace.Entries()
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		return errors.New("no entries to probe")
	}
	return a.probeEntries(targets, timeout)
}

func (a app) probeEntries(targets []catalog.Entry, timeout time.Duration) error {
	var failed bool
	for _, item := range targets {
		result, err := a.workspace.ProbeEntry(context.Background(), item.ID, timeout)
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
