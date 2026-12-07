package terminal

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/hzhq1255/kswitch/internal/catalog"
	"github.com/hzhq1255/kswitch/internal/commands/importconfig"
	"github.com/spf13/cobra"
)

type names []string

func (n *names) String() string { return strings.Join(*n, ", ") }
func (n *names) Set(value string) error {
	*n = append(*n, value)
	return nil
}

type importRequest struct {
	source      importconfig.ImportSource
	metadata    catalog.Metadata
	contexts    names
	all, noEdit bool
	refresh     bool
}

func (a app) newImportCommand() *cobra.Command {
	return flagCommand("import [FILE]", "Select contexts, edit, preview, confirm", func(fs *flag.FlagSet) func([]string) error {
		var request importRequest
		legacy := fs.Bool("legacy", false, "Read old ~/.kube/config-* files")
		host := fs.String("ssh", "", "Read from a host using existing OpenSSH configuration")
		fs.StringVar(&request.source.Path, "remote-path", "", "Remote kubeconfig path (requires --ssh)")
		fs.BoolVar(&request.refresh, "refresh", false, "Refresh matching source and context in place")
		fs.BoolVar(&request.all, "all-contexts", false, "Import all contexts")
		fs.BoolVar(&request.noEdit, "no-edit", false, "Use initial metadata without editing; still confirm")
		fs.Var(&request.contexts, "context", "Select a context by name (repeatable)")
		fs.StringVar(&request.metadata.Name, "name", "", "Initial display name")
		fs.StringVar(&request.metadata.Group, "group", "", "Initial group")
		tags := fs.String("tags", "", "Comma-separated initial tags")
		fs.StringVar(&request.metadata.Description, "description", "", "Initial description")
		return func(args []string) error {
			if len(args) > 1 || (*legacy && (*host != "" || len(args) > 0)) ||
				(*host != "" && len(args) > 0) || (request.source.Path != "" && *host == "") ||
				(request.all && len(request.contexts) > 0) {
				return flagSyntax
			}
			switch {
			case *legacy:
				request.source.Kind = importconfig.LegacyFiles
			case *host != "":
				request.source.Kind, request.source.Locator = importconfig.SSHHost, *host
			case len(args) > 0 && args[0] != "":
				request.source.Kind, request.source.Locator = importconfig.LocalFile, args[0]
			}
			request.metadata.Tags = parseTags(*tags)
			return a.runImport(request)
		}
	})
}

func (a app) runImport(request importRequest) error {
	if request.source.Kind == "" {
		source, err := a.sourcePrompt()
		if err != nil {
			return err
		}
		request.source = source
	}
	draft, problems, err := collectImport(context.Background(), a.importer, request.source, request.metadata,
		importSelection{names: request.contexts, all: request.all, choose: a.chooseContexts})
	if err != nil {
		return err
	}
	plan, existing, err := a.importer.PlanImport(draft, request.refresh)
	if err != nil {
		return err
	}
	tr := a.lang.text
	if !request.noEdit {
		if err := editImport(plan, existing, func(context string, metadata *catalog.Metadata, values suggestions) error {
			fmt.Fprintf(a.console.out, tr("\nManagement info for %s\n"), display(context))
			return a.form(context, metadata, values)
		}); err != nil {
			return err
		}
	}
	writeImportPreview(a.console.out, a.lang, plan.Items(), problems)
	if !plan.HasChanges() {
		if len(problems) > 0 {
			return errors.New("no valid changes to import")
		}
		fmt.Fprintln(a.console.out, tr("No changes to write."))
		return nil
	}
	if err := a.console.confirm(tr("Write the previewed changes?")); err != nil {
		return err
	}
	count, err := plan.Commit()
	if err == nil {
		fmt.Fprintf(a.console.out, tr("Saved %d entries.\n"), count)
	}
	return err
}

type importSelection struct {
	names  []string
	all    bool
	choose func(string, []importconfig.SourceContext) ([]string, error)
}

type importSourceLister interface {
	ImportSources(importconfig.ImportSource) ([]importconfig.Source, error)
}

func collectImport(ctx context.Context, importer importSourceLister, input importconfig.ImportSource, metadata catalog.Metadata, selection importSelection) (importconfig.ImportDraft, []importconfig.ImportProblem, error) {
	draft := importconfig.NewImportDraft()
	sources, err := importer.ImportSources(input)
	if err != nil {
		return draft, nil, err
	}
	var problems []importconfig.ImportProblem
	for _, source := range sources {
		if err := ctx.Err(); err != nil {
			return draft, nil, err
		}
		opened, err := source.Open(ctx)
		if cancelled := ctx.Err(); cancelled != nil {
			return draft, nil, cancelled
		}
		if err != nil {
			problems = append(problems, importconfig.ImportProblem{Source: source.Label(), Err: err})
			continue
		}
		contexts := selection.names
		if len(contexts) == 0 {
			options := opened.Contexts()
			if !selection.all && len(options) > 1 {
				contexts, err = selection.choose(source.Label(), options)
				if err != nil {
					return draft, nil, err
				}
			} else {
				for _, option := range options {
					contexts = append(contexts, option.Name)
				}
			}
		}
		problems = append(problems, draft.Add(ctx, opened, contexts, metadata)...)
	}
	return draft, problems, ctx.Err()
}

func editImport(plan importconfig.ImportPlan, existing []catalog.Metadata, edit func(string, *catalog.Metadata, suggestions) error) error {
	var values suggestions
	for _, metadata := range existing {
		values.add(metadata)
	}
	for i, item := range plan.Items() {
		if item.Action != catalog.ImportAdd {
			continue
		}
		metadata := item.Metadata
		if err := edit(item.Context, &metadata, values); err != nil {
			return err
		}
		if err := plan.EditNew(i, metadata); err != nil {
			return err
		}
		values.add(metadata)
	}
	return nil
}

func writeImportPreview(out io.Writer, lang language, items []importconfig.ImportItem, problems []importconfig.ImportProblem) {
	tr := lang.text
	actions := [...]string{
		catalog.ImportAdd: "add", catalog.ImportSkip: "skip",
		catalog.ImportRefresh: "refresh", catalog.ImportUnchanged: "unchanged",
	}
	reasons := [...]string{
		catalog.ImportNew:               "new entry",
		catalog.ImportIdentical:         "identical to",
		catalog.ImportSameBatch:         "identical to an earlier item in this import",
		catalog.ImportSameServerInBatch: "new entry; also uses an API Server shown above",
		catalog.ImportKeepMetadata:      "keep ID and management info:",
		catalog.ImportRequiresRefresh:   "source changed; use --refresh for",
	}
	fmt.Fprintln(out, "\n"+tr("Import preview"))
	for _, problem := range problems {
		label := problem.Source
		if problem.Context != "" {
			label += " [" + problem.Context + "]"
		}
		fmt.Fprintln(out, tr("invalid:"), display(label+": "+lang.localize(problem.Err).Error()))
	}
	for _, item := range items {
		reason := tr(reasons[item.Reason])
		if item.ExistingID != "" {
			reason += " " + item.ExistingID
		}
		fmt.Fprintf(out, "%s: %s [%s] | %s | %s", tr(actions[item.Action]),
			display(item.Metadata.Name), display(item.Context), display(item.Server), reason)
		if item.Action == catalog.ImportAdd && item.ExistingServer {
			fmt.Fprint(out, " | "+tr("API Server also used by an existing entry"))
		}
		if len(item.Dependencies) > 0 {
			fmt.Fprintf(out, tr(" | dependencies: %s"), lang.dependencies(item.Dependencies))
		}
		fmt.Fprintln(out)
	}
}

func (a app) sourcePrompt() (importconfig.ImportSource, error) {
	answer, err := a.console.ask(a.lang.text("Source: [1] local file, [2] old config-* files, [3] SSH, [q] cancel: "))
	if err != nil {
		return importconfig.ImportSource{}, err
	}
	var kind importconfig.SourceKind
	switch answer {
	case "1", "local":
		kind = importconfig.LocalFile
	case "2", "legacy":
		kind = importconfig.LegacyFiles
	case "3", "ssh":
		kind = importconfig.SSHHost
	case "", "q":
		return importconfig.ImportSource{}, errCancelled
	default:
		return importconfig.ImportSource{}, errors.New("unknown source")
	}
	return readImportSource(kind, a.lang, a.console.ask)
}

func readImportSource(kind importconfig.SourceKind, lang language, ask func(string) (string, error)) (importconfig.ImportSource, error) {
	tr := lang.text
	source := importconfig.ImportSource{Kind: kind}
	var err error
	switch kind {
	case importconfig.LocalFile:
		source.Locator, err = ask(tr("Local kubeconfig path (empty to cancel): "))
	case importconfig.LegacyFiles:
		return source, nil
	case importconfig.SSHHost:
		source.Locator, err = ask(tr("SSH alias, address or user@host (empty to cancel): "))
	}
	if err != nil {
		return source, err
	}
	if source.Locator == "" {
		return source, errCancelled
	}
	if source.Kind == importconfig.SSHHost {
		source.Path, err = ask(fmt.Sprintf(tr("Remote kubeconfig path [%s] (/cancel to cancel): "), importconfig.DefaultRemotePath))
		if source.Path == "/cancel" && err == nil {
			return source, errCancelled
		}
	}
	return source, err
}

type contextOption struct {
	name, detail string
	current      bool
}

func importContextOptions(lang language, contexts []importconfig.SourceContext) []contextOption {
	options := make([]contextOption, 0, len(contexts))
	for _, context := range contexts {
		details := context.Details
		label := strings.Join([]string{details.User, details.Server, details.Namespace}, " | ")
		if context.Problem != nil {
			label = lang.text("invalid:") + " " + lang.localize(context.Problem).Error()
		}
		options = append(options, contextOption{context.Name, label, context.Current})
	}
	return options
}

func (a app) chooseContexts(source string, contexts []importconfig.SourceContext) ([]string, error) {
	options := importContextOptions(a.lang, contexts)
	fmt.Fprintf(a.console.out, a.lang.text("\nSource: %s\n"), display(source))
	defaultChoice := ""
	var names []string
	for i, option := range options {
		mark := ""
		if option.current {
			mark = " *"
			defaultChoice = strconv.Itoa(i + 1)
		}
		fmt.Fprintf(a.console.out, "%d. %s%s | %s\n", i+1, display(option.name), mark, display(option.detail))
		names = append(names, option.name)
	}
	answer, err := a.console.ask(fmt.Sprintf(a.lang.text("Contexts (comma-separated numbers, all, q; default %s): "), defaultChoice))
	if err != nil {
		return nil, err
	}
	if answer == "" {
		answer = defaultChoice
	}
	switch answer {
	case "all", "a":
		return names, nil
	case "", "q":
		return nil, errCancelled
	}
	var chosen []string
	for _, part := range strings.Split(answer, ",") {
		number, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || number < 1 || number > len(names) {
			return nil, errors.New("invalid context selection")
		}
		if !slices.Contains(chosen, names[number-1]) {
			chosen = append(chosen, names[number-1])
		}
	}
	return chosen, nil
}
