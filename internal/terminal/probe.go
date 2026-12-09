package terminal

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/hzhq1255/kswitch/internal/catalog"
	"github.com/hzhq1255/kswitch/internal/commands/directory"
	"github.com/hzhq1255/kswitch/internal/kube"
	"github.com/spf13/cobra"
)

const defaultProbeTimeout = 5 * time.Second

func (a app) newProbeCommand() *cobra.Command {
	return flagCommand("probe [NAME|ID]", "Probe the effective kubeconfig or managed entries", func(fs *flag.FlagSet) func([]string) error {
		all := fs.Bool("all", false, "Probe all managed entries instead of selecting one")
		timeout := fs.Duration("timeout", defaultProbeTimeout, "Probe timeout (greater than 0 and at most 1m)")
		return func(args []string) error {
			if len(args) > 1 || (*all && len(args) > 0) || *timeout <= 0 || *timeout > time.Minute {
				return flagSyntax
			}
			switch {
			case *all:
				return a.probeAll(context.Background(), *timeout)
			case len(args) == 1:
				item, err := a.choose(args[0])
				if err != nil {
					return err
				}
				return a.probeItem(context.Background(), item, *timeout)
			default:
				return a.probeCurrent(*timeout)
			}
		}
	})
}

func (a app) probeItem(ctx context.Context, item directory.Item, timeout time.Duration) error {
	return a.probeEntries(ctx, []catalog.Entry{item.Entry}, timeout)
}

func (a app) probeCurrent(timeout time.Duration) error {
	report, err := a.observation.ProbeCurrent(context.Background(), os.Getenv("KUBECONFIG"), timeout)
	if report.Status != "" {
		a.probeLine(report.Name, report.ID, report.Result)
	}
	if err != nil {
		return err
	}
	if report.Status != kube.Available {
		return a.probeStatusError(report.Status)
	}
	return nil
}

func (a app) probeAll(ctx context.Context, timeout time.Duration) error {
	targets, err := a.directory.Entries()
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		return errors.New("no entries to probe")
	}
	return a.probeEntries(ctx, targets, timeout)
}

func (a app) probeEntries(ctx context.Context, targets []catalog.Entry, timeout time.Duration) error {
	var firstFailure error
	var completed int
	var cancelled error
	for _, item := range targets {
		if err := ctx.Err(); err != nil {
			cancelled = err
			break
		}
		result, err := a.observation.ProbeEntry(ctx, item.ID, timeout)
		if errors.Is(err, context.Canceled) {
			cancelled = err
			break
		}
		if err != nil {
			fmt.Fprintf(a.out, "%s (%s): %s\n", display(item.Name), item.ID, display(a.lang.text(err.Error())))
		} else {
			a.probeLine(item.Name, item.ID, result)
			if result.Status != kube.Available {
				err = a.probeStatusError(result.Status)
			}
		}
		if firstFailure == nil {
			firstFailure = err
		}
		completed++
	}
	if cancelled != nil {
		if completed == 0 {
			return cancelled
		}
		fmt.Fprintln(a.out, a.lang.text("Probe canceled; completed results were kept."))
	}
	if firstFailure != nil {
		if len(targets) == 1 {
			return firstFailure
		}
		return errors.New("one or more identity checks did not succeed")
	}
	return nil
}

func (a app) probeStatusError(status string) error {
	return fmt.Errorf(a.lang.text("probe failed: %s"), a.lang.text(status))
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
