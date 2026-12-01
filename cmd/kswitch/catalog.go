package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/hzhq1255/kswitch/internal/kube"
	"github.com/hzhq1255/kswitch/internal/library"
	"github.com/rivo/tview"
)

type app struct {
	console      console
	out          io.Writer
	home         string
	store        library.Store
	terminal     bool
	lang         language
	shellWrapper bool
}

type row struct {
	library.Entry
	kube.Details
	problem error
}

func (a app) entries() (entries []library.Entry, err error) {
	err = a.store.With(func(tx *library.Session) error {
		entries, err = tx.List()
		return err
	})
	return entries, err
}

func (a app) catalog() (rows []row, err error) {
	err = a.store.With(func(tx *library.Session) error {
		entries, err := tx.List()
		if err != nil {
			return err
		}
		for _, entry := range entries {
			data, problem := tx.Read(entry)
			item := row{Entry: entry, problem: problem}
			if problem == nil {
				item.Details, item.problem = kube.Managed(data)
			}
			rows = append(rows, item)
		}
		sort.SliceStable(rows, func(i, j int) bool {
			return strings.ToLower(rows[i].Name) < strings.ToLower(rows[j].Name)
		})
		return nil
	})
	return rows, err
}

func fuzzy(value, query string) bool {
	wanted := []rune(strings.ToLower(query))
	if len(wanted) == 0 {
		return true
	}
	for _, r := range strings.ToLower(value) {
		if r == wanted[0] {
			wanted = wanted[1:]
			if len(wanted) == 0 {
				return true
			}
		}
	}
	return false
}

func matching(rows []row, query string) []row {
	return slices.DeleteFunc(slices.Clone(rows), func(item row) bool {
		fields := append([]string{item.ID, item.Name, item.Group}, item.Tags...)
		for _, word := range strings.Fields(query) {
			if !slices.ContainsFunc(fields, func(field string) bool { return fuzzy(field, word) }) {
				return true
			}
		}
		return false
	})
}

func status(item row) string {
	if item.problem != nil {
		return "invalid config"
	}
	if item.Probe.Status == "" {
		return "not probed"
	}
	return item.Probe.Status
}

func (a app) list(query, group, probeStatus string) error {
	rows, err := a.catalog()
	if err != nil {
		return err
	}
	a.table(filterRows(rows, query, group, a.lang.canonicalProbeStatus(probeStatus)))
	return nil
}

func filterRows(rows []row, query, group, probeStatus string) []row {
	return slices.DeleteFunc(matching(rows, query), func(item row) bool {
		return (group != "" && !strings.EqualFold(group, item.Group)) || (probeStatus != "" && !strings.EqualFold(probeStatus, status(item)))
	})
}

func (a app) table(rows []row) {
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
			display(item.Server), display(version), display(tr(status(item))), display(context),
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

func (a app) choose(query string) (row, error) {
	rows, err := a.catalog()
	if err != nil {
		return row{}, err
	}
	if query != "" {
		for _, item := range rows {
			if item.ID == query {
				return item, nil
			}
		}
		exact := slices.DeleteFunc(slices.Clone(rows), func(item row) bool {
			return !strings.EqualFold(item.Name, query)
		})
		if len(exact) > 0 {
			rows = exact
		} else {
			rows = matching(rows, query)
		}
		if len(rows) == 1 {
			return rows[0], nil
		}
	}
	if len(rows) == 0 {
		return row{}, errors.New("no matching entries")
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
			return row{}, err
		}
		if answer == "" || answer == "q" {
			return row{}, errCancelled
		}
		if strings.HasPrefix(answer, "/") {
			for _, item := range matching(rows, answer[1:]) {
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
		return row{}, errors.New("invalid selection")
	}
}

func choiceLine(item row) string {
	return strings.Join(choiceFields(item), " | ")
}

func choiceFields(item row) []string {
	return []string{item.ID, display(item.Name), display(item.Group), display(strings.Join(item.Tags, ",")), display(item.Server)}
}

func (a app) chooseFzf(fzf string, rows []row) (row, error) {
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
		return row{}, errCancelled
	}
	if err != nil {
		return row{}, errors.New("fzf selection failed")
	}
	answer := strings.TrimSuffix(string(data), "\n")
	if index := slices.Index(lines, answer); index >= 0 {
		return rows[index], nil
	}
	return row{}, errors.New("invalid fzf selection")
}

func (a app) show(query string) error {
	item, err := a.choose(query)
	if err != nil {
		return err
	}
	a.showItem(item)
	return nil
}

func (a app) showItem(item row) {
	a.table([]row{item})
	a.writeDetails(a.out, item)
}

func (a app) writeDetails(out io.Writer, item row) {
	tr := a.lang.text
	source := item.Source.Locator
	if item.Source.Path != "" {
		source += ":" + item.Source.Path
	}
	fmt.Fprintf(out, tr("Cluster: %s\nDescription: %s\nSource: %s %s\nConfig: %s\n"),
		display(item.Cluster), display(item.Description), display(tr(item.Source.Kind)), display(source), display(a.store.Path(item.ID)))
	if item.problem != nil {
		fmt.Fprintln(out, tr("Config problem:"), display(tr(item.problem.Error())))
	}
	if !item.Probe.Time.IsZero() {
		fmt.Fprintln(out, tr("Last probed:"), item.Probe.Time.Format("2006-01-02 15:04:05 MST"))
	}
	if len(item.Dependencies) > 0 {
		fmt.Fprintln(out, tr("Dependencies:"), a.lang.dependencies(item.Dependencies))
	}
	if samePath(a.defaultPath(), a.store.Path(item.ID)) {
		fmt.Fprintln(out, tr("Global default: yes"))
	}
}

func (a app) edit(query string) error {
	item, err := a.choose(query)
	if err != nil {
		return err
	}
	entries, err := a.entries()
	if err != nil {
		return err
	}
	edited := item.Entry
	if err := a.form(&edited, entries); err != nil {
		return err
	}
	if err := a.console.confirm(fmt.Sprintf(a.lang.text("Save management info for %s?"), display(item.ID))); err != nil {
		return err
	}
	return a.store.With(func(tx *library.Session) error {
		updated, err := find(tx, item.ID)
		if err != nil {
			return err
		}
		if updated.Name != item.Name || updated.Group != item.Group || updated.Description != item.Description || !slices.Equal(updated.Tags, item.Tags) {
			return errors.New("management info changed after selection; re-run edit")
		}
		updated.Name, updated.Group, updated.Description, updated.Tags = edited.Name, edited.Group, edited.Description, edited.Tags
		return tx.Apply([]library.Change{{Entry: updated}})
	})
}

func find(tx *library.Session, id string) (library.Entry, error) {
	entries, err := tx.List()
	if err != nil {
		return library.Entry{}, err
	}
	for _, entry := range entries {
		if entry.ID == id {
			return entry, nil
		}
	}
	return library.Entry{}, errors.New("selected entry no longer exists")
}

func (a app) defaultPath() string { return filepath.Join(a.home, ".kube", "config") }

func (a app) defaultLock(fn func() error) error {
	// Library locks use the suffix .lock; keep the fixed global name outside
	// that namespace even when KSWITCH_HOME is overridden.
	return library.Lock(filepath.Join(a.home, ".kswitch-default.guard"), fn)
}
