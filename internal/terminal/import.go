package terminal

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/hzhq1255/kswitch/internal/catalog"
	"github.com/hzhq1255/kswitch/internal/workspace"
)

type names []string

func (n *names) String() string { return strings.Join(*n, ", ") }
func (n *names) Set(value string) error {
	*n = append(*n, value)
	return nil
}

type importRequest struct {
	source      workspace.ImportSource
	metadata    catalog.Metadata
	contexts    names
	all, noEdit bool
	refresh     bool
}

func (a app) importCommand(args []string) error {
	var request importRequest
	fs := flags("import")
	legacy := fs.Bool("legacy", false, "")
	host := fs.String("ssh", "", "")
	fs.StringVar(&request.source.Path, "remote-path", "", "")
	fs.BoolVar(&request.refresh, "refresh", false, "")
	fs.BoolVar(&request.all, "all-contexts", false, "")
	fs.BoolVar(&request.noEdit, "no-edit", false, "")
	fs.Var(&request.contexts, "context", "")
	fs.StringVar(&request.metadata.Name, "name", "", "")
	fs.StringVar(&request.metadata.Group, "group", "", "")
	tags := fs.String("tags", "", "")
	fs.StringVar(&request.metadata.Description, "description", "", "")
	if fs.Parse(args) != nil || fs.NArg() > 1 || (*legacy && (*host != "" || fs.NArg() > 0)) ||
		(*host != "" && fs.NArg() > 0) || (request.source.Path != "" && *host == "") ||
		(request.all && len(request.contexts) > 0) {
		return flagSyntax
	}
	switch {
	case *legacy:
		request.source.Kind = workspace.LegacyFiles
	case *host != "":
		request.source.Kind, request.source.Locator = workspace.SSHHost, *host
	case fs.Arg(0) != "":
		request.source.Kind, request.source.Locator = workspace.LocalFile, fs.Arg(0)
	}
	request.metadata.Tags = parseTags(*tags)
	return a.runImport(request)
}

func (a app) runImport(request importRequest) error {
	if request.source.Kind == "" {
		source, err := a.sourcePrompt()
		if err != nil {
			return err
		}
		request.source = source
	}
	draft, problems, err := a.collectImport(request)
	if err != nil {
		return err
	}
	plan, existing, err := a.workspace.PlanImport(draft, request.refresh)
	if err != nil {
		return err
	}
	tr := a.lang.text
	if !request.noEdit {
		var values suggestions
		for _, metadata := range existing {
			values.add(metadata)
		}
		for i, item := range plan.Items() {
			if item.Action != catalog.ImportAdd {
				continue
			}
			fmt.Fprintf(a.console.out, tr("\nManagement info for %s\n"), display(item.Context))
			metadata := item.Metadata
			if err := a.form(item.Context, &metadata, values); err != nil {
				return err
			}
			if err := plan.EditNew(i, metadata); err != nil {
				return err
			}
			values.add(metadata)
		}
	}
	if !a.renderImport(plan.Items(), problems) {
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

func (a app) collectImport(request importRequest) (workspace.ImportDraft, []workspace.ImportProblem, error) {
	var draft workspace.ImportDraft
	sources, err := a.workspace.ImportSources(request.source)
	if err != nil {
		return draft, nil, err
	}
	ctx := context.Background()
	var problems []workspace.ImportProblem
	for _, source := range sources {
		opened, err := source.Open(ctx)
		if err != nil {
			problems = append(problems, workspace.ImportProblem{Source: source.Label(), Err: err})
			continue
		}
		contexts := request.contexts
		if len(contexts) == 0 {
			options := opened.Contexts()
			if !request.all && len(options) > 1 {
				contexts, err = a.chooseContexts(source.Label(), options)
				if err != nil {
					return draft, nil, err
				}
			} else {
				for _, option := range options {
					contexts = append(contexts, option.Name)
				}
			}
		}
		problems = append(problems, draft.Add(ctx, opened, contexts, request.metadata)...)
	}
	return draft, problems, nil
}

func (a app) renderImport(items []workspace.ImportItem, problems []workspace.ImportProblem) bool {
	tr := a.lang.text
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
	fmt.Fprintln(a.console.out, "\n"+tr("Import preview"))
	for _, problem := range problems {
		label := problem.Source
		if problem.Context != "" {
			label += " [" + problem.Context + "]"
		}
		fmt.Fprintln(a.console.out, tr("invalid:"), display(label+": "+a.lang.localize(problem.Err).Error()))
	}
	hasChanges := false
	for _, item := range items {
		reason := tr(reasons[item.Reason])
		if item.ExistingID != "" {
			reason += " " + item.ExistingID
		}
		fmt.Fprintf(a.console.out, "%s: %s [%s] | %s | %s", tr(actions[item.Action]),
			display(item.Metadata.Name), display(item.Context), display(item.Server), reason)
		if item.Action == catalog.ImportAdd && item.ExistingServer {
			fmt.Fprint(a.console.out, " | "+tr("API Server also used by an existing entry"))
		}
		if len(item.Dependencies) > 0 {
			fmt.Fprintf(a.console.out, tr(" | dependencies: %s"), a.lang.dependencies(item.Dependencies))
		}
		fmt.Fprintln(a.console.out)
		hasChanges = hasChanges || item.Action == catalog.ImportAdd || item.Action == catalog.ImportRefresh
	}
	return hasChanges
}

func (a app) sourcePrompt() (workspace.ImportSource, error) {
	tr := a.lang.text
	var answer string
	var err error
	if a.console.pickFunc != nil {
		var index int
		index, err = a.console.pickFunc("Import source", []string{tr("Local kubeconfig file"), tr("Legacy ~/.kube/config-* files"), tr("SSH host")})
		if err == nil {
			answer = []string{"local", "legacy", "ssh"}[index]
		}
	} else {
		answer, err = a.console.ask(tr("Source: [1] local file, [2] old config-* files, [3] SSH, [q] cancel: "))
	}
	if err != nil {
		return workspace.ImportSource{}, err
	}
	var source workspace.ImportSource
	switch answer {
	case "1", "local":
		source.Kind = workspace.LocalFile
		source.Locator, err = a.console.ask(tr("Local kubeconfig path (empty to cancel): "))
	case "2", "legacy":
		return workspace.ImportSource{Kind: workspace.LegacyFiles}, nil
	case "3", "ssh":
		source.Kind = workspace.SSHHost
		source.Locator, err = a.console.ask(tr("SSH alias, address or user@host (empty to cancel): "))
	case "", "q":
		return source, errCancelled
	default:
		return source, errors.New("unknown source")
	}
	if err != nil {
		return source, err
	}
	if source.Locator == "" {
		return source, errCancelled
	}
	if source.Kind == workspace.SSHHost {
		source.Path, err = a.console.ask(fmt.Sprintf(tr("Remote kubeconfig path [%s] (/cancel to cancel): "), workspace.DefaultRemotePath))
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

func (a app) chooseContexts(source string, contexts []workspace.SourceContext) ([]string, error) {
	var options []contextOption
	for _, context := range contexts {
		details := context.Details
		label := strings.Join([]string{details.User, details.Server, details.Namespace}, " | ")
		if context.Problem != nil {
			label = a.lang.text("invalid:") + " " + a.lang.localize(context.Problem).Error()
		}
		options = append(options, contextOption{context.Name, label, context.Current})
	}
	if a.console.contextsFunc != nil {
		return a.console.contextsFunc(source, options)
	}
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
