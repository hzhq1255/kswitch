package terminal

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/hzhq1255/kswitch/internal/commands/directory"
	"github.com/rivo/tview"
	"github.com/spf13/cobra"
)

func (a app) list(query, group, probeStatus string) error {
	rows, err := a.directory.Catalog()
	if err != nil {
		return err
	}
	a.table(directory.Filter(rows, query, group, a.lang.canonicalProbeStatus(probeStatus)))
	return nil
}

func (a app) table(rows []directory.Item) {
	tr := a.lang.text
	headings := tr("ID\tNAME\tGROUP\tTAGS\tAPI SERVER\tK8S VERSION (LAST)\tPROBE (LAST)\tCONTEXT\tUSER\tNAMESPACE")
	lines := [][]string{strings.Split(headings, "\t")}
	for _, item := range rows {
		version := item.Probe.Version
		if version == "" {
			version = "—"
		}
		lines = append(lines, []string{
			item.ID, display(item.Name), display(item.Group), display(strings.Join(item.Tags, ",")),
			display(item.Server), display(version), display(tr(item.Status())), display(item.Context),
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

func (a app) choose(query string) (directory.Item, error) {
	return a.chooseWithTitle(query, "Choose a context")
}

func (a app) chooseWithTitle(query, title string) (directory.Item, error) {
	rows, err := a.directory.Catalog()
	if err != nil {
		return directory.Item{}, err
	}
	rows = directory.Candidates(rows, query)
	if query != "" && len(rows) == 1 {
		return rows[0], nil
	}
	if len(rows) == 0 {
		return directory.Item{}, errors.New("no matching entries")
	}
	if a.terminal {
		item, err := a.chooseOnScreen(nil, rows, title)
		if !errors.Is(err, errSelectorUnavailable) {
			return item, err
		}
	}
	if query != "" {
		fmt.Fprintln(a.console.out, a.lang.text("Ambiguous match; choose a number or enter an ID."))
	}
	labels := a.choiceLabels(rows)
	numbers := make(map[string]int, len(rows))
	for i, item := range rows {
		numbers[item.ID] = i + 1
		fmt.Fprintf(a.console.out, "%d. %s\n", i+1, labels[i])
	}
	for {
		answer, err := a.console.ask(a.lang.text("Choose number or ID (/search, q to cancel): "))
		if err != nil {
			return directory.Item{}, err
		}
		if answer == "" || answer == "q" {
			return directory.Item{}, errCancelled
		}
		if strings.HasPrefix(answer, "/") {
			for _, item := range directory.Filter(rows, answer[1:], "", "") {
				number := numbers[item.ID]
				fmt.Fprintf(a.console.out, "%d. %s\n", number, labels[number-1])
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
		return directory.Item{}, errors.New("invalid selection")
	}
}

func choiceLine(item directory.Item) string {
	fields := []string{display(item.Name)}
	for _, value := range []string{item.Group, strings.Join(item.Tags, ", "), item.Server} {
		if strings.TrimSpace(value) != "" {
			fields = append(fields, display(value))
		}
	}
	return strings.Join(fields, " | ")
}

func (a app) choiceLabels(rows []directory.Item) []string {
	labels := make([]string, len(rows))
	counts := make(map[string]int, len(rows))
	for i, item := range rows {
		labels[i] = choiceLine(item)
		counts[labels[i]]++
	}

	// 只给显示内容相同的条目补充原上下文等信息；仍然相同则用原始编号区分。
	detailedCounts := make(map[string]int, len(rows))
	for i, item := range rows {
		if counts[labels[i]] > 1 {
			labels[i] += " | " + fmt.Sprintf(a.lang.text("Context: %s"), display(item.Context))
			if item.User != "" {
				labels[i] += " | " + fmt.Sprintf(a.lang.text("User: %s"), display(item.User))
			}
			if item.Namespace != "" {
				labels[i] += " | " + fmt.Sprintf(a.lang.text("Namespace: %s"), display(item.Namespace))
			}
		}
		detailedCounts[labels[i]]++
	}
	for i, label := range labels {
		if detailedCounts[label] > 1 {
			labels[i] += " | #" + strconv.Itoa(i+1)
		}
	}
	return labels
}

func (a app) show(query string) error {
	item, err := a.choose(query)
	if err != nil {
		return err
	}
	a.table([]directory.Item{item})
	a.writeDetails(a.out, item)
	return nil
}

func (a app) writeDetails(out io.Writer, item directory.Item) {
	tr := a.lang.text
	source := item.Source.Locator
	if item.Source.Path != "" {
		source += ":" + item.Source.Path
	}
	fmt.Fprintf(out, tr("Cluster: %s\nDescription: %s\nSource: %s %s\nConfig: %s\n"),
		display(item.Cluster), display(item.Description), display(tr(item.Source.Kind)), display(source), display(a.directory.ConfigPath(item.ID)))
	if item.ConfigProblem != nil {
		fmt.Fprintln(out, tr("Config problem:"), display(tr(item.ConfigProblem.Error())))
	}
	if !item.Probe.Time.IsZero() {
		fmt.Fprintln(out, tr("Last probed:"), item.Probe.Time.Format("2006-01-02 15:04:05 MST"))
	}
	if len(item.Dependencies) > 0 {
		fmt.Fprintln(out, tr("Dependencies:"), a.lang.dependencies(item.Dependencies))
	}
	if a.environment.DefaultID() == item.ID {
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

func (a app) editItem(item directory.Item) error {
	entries, err := a.directory.Entries()
	if err != nil {
		return err
	}
	var values suggestions
	for _, entry := range entries {
		values.add(entry.Metadata())
	}
	edited := item.Entry.Metadata()
	if err := a.form(item.Context, &edited, values); err != nil {
		return err
	}
	if err := a.console.confirm(fmt.Sprintf(a.lang.text("Save management info for %s?"), display(item.ID))); err != nil {
		return err
	}
	return a.directory.Edit(item.Entry, edited)
}

func (a app) newListCommand() *cobra.Command {
	return flagCommand("ls [QUERY]", "List, search and filter managed contexts", func(fs *flag.FlagSet) func([]string) error {
		group := fs.String("group", "", "Filter by group")
		probeStatus := fs.String("status", "", "Filter by status")
		return func(args []string) error {
			return a.list(strings.Join(args, " "), *group, *probeStatus)
		}
	})
}

func (a app) newShowCommand() *cobra.Command {
	return exactCommand("show [NAME|ID]", "Show config details", func(args []string) error {
		if len(args) > 1 {
			return flagSyntax
		}
		return a.show(strings.Join(args, ""))
	})
}

func (a app) newEditCommand() *cobra.Command {
	return exactCommand("edit [NAME|ID]", "Edit management info", func(args []string) error {
		if len(args) > 1 {
			return flagSyntax
		}
		return a.edit(strings.Join(args, ""))
	})
}
