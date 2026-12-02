package terminal

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/hzhq1255/kswitch/internal/workspace"
	"github.com/rivo/tview"
)

func (a app) list(query, group, probeStatus string) error {
	rows, err := a.workspace.Catalog()
	if err != nil {
		return err
	}
	a.table(workspace.Filter(rows, query, group, a.lang.canonicalProbeStatus(probeStatus)))
	return nil
}

func (a app) table(rows []workspace.Item) {
	tr := a.lang.text
	headings := tr("ID\tNAME\tGROUP\tTAGS\tAPI SERVER\tK8S VERSION (LAST)\tPROBE (LAST)\tCONTEXT\tUSER\tNAMESPACE")
	lines := [][]string{strings.Split(headings, "\t")}
	for _, item := range rows {
		version := item.Probe.Version
		if version == "" {
			version = "—"
		}
		context := item.Details.Context
		if context == "" {
			context = item.Entry.Context
		}
		lines = append(lines, []string{
			item.ID, display(item.Name), display(item.Group), display(strings.Join(item.Tags, ",")),
			display(item.Server), display(version), display(tr(item.Status())), display(context),
			display(item.User), display(item.Namespace),
		})
	}
	if a.lang == simplifiedChinese {
		writeWideTable(a.out, lines)
		return
	}
	w := tabwriter.NewWriter(a.out, 0, 2, 2, ' ', 0)
	for _, line := range lines {
		fmt.Fprintln(w, strings.Join(line, "\t"))
	}
	w.Flush()
}

func writeWideTable(out io.Writer, lines [][]string) {
	cellWidth := func(value string) int { return tview.TaggedStringWidth(tview.Escape(value)) }
	widths := make([]int, len(lines[0])-1)
	for _, line := range lines {
		for i := range widths {
			widths[i] = max(widths[i], cellWidth(line[i]))
		}
	}
	for _, line := range lines {
		for i, width := range widths {
			fmt.Fprint(out, line[i], strings.Repeat(" ", width-cellWidth(line[i])+2))
		}
		fmt.Fprintln(out, line[len(widths)])
	}
}

func (a app) choose(query string) (workspace.Item, error) {
	rows, err := a.workspace.Catalog()
	if err != nil {
		return workspace.Item{}, err
	}
	rows = workspace.Candidates(rows, query)
	if query != "" && len(rows) == 1 {
		return rows[0], nil
	}
	if len(rows) == 0 {
		return workspace.Item{}, errors.New("no matching entries")
	}
	if a.terminal && os.Getenv("KSWITCH_NO_FZF") == "" {
		if fzf, err := exec.LookPath("fzf"); err == nil {
			return a.chooseFzf(fzf, rows)
		}
	}
	if query != "" {
		fmt.Fprintln(a.console.out, a.lang.text("Ambiguous match; choose an ID or number."))
	}
	for i, item := range rows {
		fmt.Fprintf(a.console.out, "%d. %s\n", i+1, choiceLine(item))
	}
	for {
		answer, err := a.console.ask(a.lang.text("Choose number or ID (/search, q to cancel): "))
		if err != nil {
			return workspace.Item{}, err
		}
		if answer == "" || answer == "q" {
			return workspace.Item{}, errCancelled
		}
		if strings.HasPrefix(answer, "/") {
			for _, item := range workspace.Filter(rows, answer[1:], "", "") {
				fmt.Fprintln(a.console.out, choiceLine(item))
			}
			continue
		}
		for _, item := range rows {
			if item.ID == answer {
				return item, nil
			}
		}
		if index, err := strconv.Atoi(answer); err == nil && index >= 1 && index <= len(rows) {
			return rows[index-1], nil
		}
		return workspace.Item{}, errors.New("invalid selection")
	}
}

func choiceLine(item workspace.Item) string {
	return strings.Join(choiceFields(item), " | ")
}

func choiceFields(item workspace.Item) []string {
	return []string{item.ID, display(item.Name), display(item.Group), display(strings.Join(item.Tags, ",")), display(item.Server)}
}

func (a app) chooseFzf(fzf string, rows []workspace.Item) (workspace.Item, error) {
	lines := make([]string, 0, len(rows))
	for _, item := range rows {
		lines = append(lines, strings.Join(choiceFields(item), "\t"))
	}
	cmd := exec.Command(fzf, "--no-multi", "--delimiter=\t", "--nth=1,2,3,4")
	cmd.Env = slices.DeleteFunc(os.Environ(), func(value string) bool {
		return strings.HasPrefix(value, "FZF_DEFAULT_OPTS=") || strings.HasPrefix(value, "FZF_DEFAULT_OPTS_FILE=")
	})
	cmd.Stdin = strings.NewReader(strings.Join(lines, "\n") + "\n")
	cmd.Stderr = a.console.out
	data, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && (exit.ExitCode() == 1 || exit.ExitCode() == 130) {
		return workspace.Item{}, errCancelled
	}
	if err != nil {
		return workspace.Item{}, errors.New("fzf selection failed")
	}
	answer := strings.TrimSuffix(string(data), "\n")
	if index := slices.Index(lines, answer); index >= 0 {
		return rows[index], nil
	}
	return workspace.Item{}, errors.New("invalid fzf selection")
}

func (a app) show(query string) error {
	item, err := a.choose(query)
	if err != nil {
		return err
	}
	a.table([]workspace.Item{item})
	a.writeDetails(a.out, item)
	return nil
}

func (a app) writeDetails(out io.Writer, item workspace.Item) {
	tr := a.lang.text
	source := item.Source.Locator
	if item.Source.Path != "" {
		source += ":" + item.Source.Path
	}
	fmt.Fprintf(out, tr("Cluster: %s\nDescription: %s\nSource: %s %s\nConfig: %s\n"),
		display(item.Cluster), display(item.Description), display(tr(item.Source.Kind)), display(source), display(a.workspace.ConfigPath(item.ID)))
	if item.Problem != nil {
		fmt.Fprintln(out, tr("Config problem:"), display(tr(item.Problem.Error())))
	}
	if !item.Probe.Time.IsZero() {
		fmt.Fprintln(out, tr("Last probed:"), item.Probe.Time.Format("2006-01-02 15:04:05 MST"))
	}
	if len(item.Dependencies) > 0 {
		fmt.Fprintln(out, tr("Dependencies:"), a.lang.dependencies(item.Dependencies))
	}
	if a.workspace.DefaultID() == item.ID {
		fmt.Fprintln(out, tr("Global default: yes"))
	}
}

func (a app) edit(query string) error {
	item, err := a.choose(query)
	if err != nil {
		return err
	}
	return a.editItem(item)
}

func (a app) editItem(item workspace.Item) error {
	entries, err := a.workspace.Entries()
	if err != nil {
		return err
	}
	var values suggestions
	for _, entry := range entries {
		values.add(entry.Metadata())
	}
	edited := item.Entry.Metadata()
	if err := a.form(item.Entry.Context, &edited, values); err != nil {
		return err
	}
	if err := a.console.confirm(fmt.Sprintf(a.lang.text("Save management info for %s?"), display(item.ID))); err != nil {
		return err
	}
	return a.workspace.Edit(item.Entry, edited)
}
