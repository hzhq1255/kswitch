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

const (
	probeStatusColumn   = 2
	probeIdentityColumn = 3
)

func (a app) newProbeCommand() *cobra.Command {
	return flagCommand("probe [NAME|ID]", "Check API server availability", func(fs *flag.FlagSet) func([]string) error {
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
	return a.probeResultError(report.Result)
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
		if errors.Is(err, context.Canceled) && ctx.Err() != nil {
			cancelled = err
			break
		}
		rows = append(rows, probeRow{name: item.Name, id: item.ID, result: result, err: err})
		if err == nil {
			err = a.probeResultError(result)
		}
		if firstFailure == nil {
			firstFailure = err
		}
	}
	a.writeProbeTable(rows)
	if cancelled != nil && len(rows) == 0 {
		return cancelled
	}
	if firstFailure != nil {
		if len(targets) == 1 {
			return firstFailure
		}
		return errors.New("one or more checks did not succeed")
	}
	return nil
}

func (a app) probeResultError(result kube.Result) error {
	reason := result.Status
	if reason == kube.Available {
		if result.Identity != kube.Authentication {
			return nil
		}
		reason = result.Identity
	}
	return fmt.Errorf(a.lang.text("probe failed: %s"), a.lang.text(reason))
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
	headings := a.lang.text("NAME\tK8S VERSION\tSTATUS\tIDENTITY\tREVIEW API")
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
		status := a.lang.probeStatusText(row.result.Status)
		if row.err != nil {
			status = a.lang.localize(row.err).Error()
		}
		lines = append(lines, []string{
			name, probeCell(row.result.Version), probeCell(status),
			probeCell(a.lang.text(row.result.Identity)), probeCell(probeReviewSummary(row.result.ReviewAttempts)),
		})
	}
	var style boxCellStyle
	if colorEnabled(a.out) {
		style = func(row, column int, value string) string {
			return rows[row].cellStyle(column, value)
		}
	}
	writeBoxTable(a.out, strings.Split(headings, "\t"), lines, style)
}

func (l language) probeStatusText(status string) string {
	if l == simplifiedChinese {
		if text, ok := zhCNProbeStatus[status]; ok {
			return text
		}
	}
	return l.text(status)
}

func (row probeRow) cellStyle(column int, value string) string {
	if value == "—" {
		return sgrDim
	}
	switch column {
	case probeStatusColumn:
		if row.err == nil {
			switch row.result.Status {
			case kube.Available:
				return sgrGreen
			case kube.Authentication, kube.TLSError, kube.Network, kube.Timeout, kube.Invalid,
				kube.InvalidServiceResponse, kube.UnexpectedServiceStatus, kube.ExternalAuth:
				return sgrRed
			}
		}
	case probeIdentityColumn:
		switch row.result.Identity {
		case kube.Verified:
			return sgrGreen
		case kube.Authentication:
			return sgrRed
		case kube.Forbidden, kube.UnsupportedReview, kube.InvalidReviewResponse, kube.ReviewServerError,
			kube.UnexpectedReviewStatus, kube.Timeout, kube.Network, kube.TLSError:
			return sgrYellow
		}
	}
	return ""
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
