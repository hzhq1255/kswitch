package terminal

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hzhq1255/kubenav/internal/catalog"
	"github.com/hzhq1255/kubenav/internal/commands/directory"
	"github.com/hzhq1255/kubenav/internal/kube"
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
		a.writeProbeTable([]probeRow{{name: report.Name, id: report.ID, result: report.Result, err: err}})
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
	var cancelled error
	rows := make([]probeRow, 0, len(targets))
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
		rows = append(rows, probeRow{name: item.Name, id: item.ID, result: result, err: err})
		if err == nil && result.Status != kube.Available {
			err = a.probeStatusError(result.Status)
		}
		if firstFailure == nil {
			firstFailure = err
		}
	}
	a.writeProbeTable(rows)
	if cancelled != nil {
		if len(rows) == 0 {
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

type probeRow struct {
	name, id string
	result   kube.Result
	err      error
}

func (a app) writeProbeTable(rows []probeRow) {
	if len(rows) == 0 {
		return
	}
	headings := a.lang.text("NAME\tK8S VERSION\tIDENTITY\tREVIEW API")
	lines := make([][]string, 0, len(rows))
	names := make(map[string]int, len(rows))
	for _, row := range rows {
		names[probeCell(row.name)]++
	}
	for _, row := range rows {
		name := probeCell(row.name)
		if names[name] > 1 && row.id != "" {
			name += " (" + display(row.id) + ")"
		}
		identity := a.lang.text(row.result.Status)
		if row.err != nil {
			identity = a.lang.localize(row.err).Error()
		}
		lines = append(lines, []string{
			name, probeCell(row.result.Version), probeCell(identity), probeCell(probeReviewSummary(row.result.ReviewAttempts)),
		})
	}
	writeBoxTable(a.out, strings.Split(headings, "\t"), lines)
}

func probeCell(value string) string {
	if value == "" {
		return "—"
	}
	return display(value)
}

func probeReviewSummary(attempts []kube.ReviewAttempt) string {
	parts := make([]string, 0, len(attempts))
	for _, attempt := range attempts {
		status := "—"
		if attempt.HTTPStatus != 0 {
			status = strconv.Itoa(attempt.HTTPStatus)
		}
		parts = append(parts, attempt.Version+":"+status)
	}
	return strings.Join(parts, " → ")
}
