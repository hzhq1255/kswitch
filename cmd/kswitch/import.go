package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/hzhq1255/kswitch/internal/kube"
	"github.com/hzhq1255/kswitch/internal/library"
)

type names []string

func (n *names) String() string { return strings.Join(*n, ", ") }
func (n *names) Set(value string) error {
	*n = append(*n, value)
	return nil
}

type sourceInput struct {
	source    library.Source
	suggested string
	read      func(string) ([]byte, error)
	resolve   func(string) (string, error)
}

func (s sourceInput) label() string {
	if s.source.Kind == "ssh" {
		return s.source.Locator + ":" + s.source.Path
	}
	return s.source.Locator
}

func localSource(path string) sourceInput {
	base := filepath.Base(path)
	suggested := strings.TrimSuffix(base, filepath.Ext(base))
	if suggested == "" {
		suggested = base
	}
	return sourceInput{
		source:    library.Source{Kind: "file", Locator: path},
		suggested: suggested,
		resolve: func(command string) (string, error) {
			if strings.ContainsRune(command, filepath.Separator) && !filepath.IsAbs(command) {
				return filepath.Join(filepath.Dir(path), command), nil
			}
			return command, nil
		},
		read: func(reference string) ([]byte, error) {
			if reference == "" {
				reference = path
			} else if !filepath.IsAbs(reference) {
				reference = filepath.Join(filepath.Dir(path), reference)
			}
			return kube.ReadFile(reference)
		},
	}
}

type candidate struct {
	entry   library.Entry
	data    []byte
	details kube.Details
}

type importDecision struct {
	action, id string
	previous   string
	text       string
}

var flagSyntax = errors.New("invalid arguments; see 'kswitch help'")

func flags(command string) *flag.FlagSet {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func (a app) importCommand(args []string) error {
	tr := a.lang.text
	fs := flags("import")
	refresh := fs.Bool("refresh", false, "")
	legacy := fs.Bool("legacy", false, "")
	host := fs.String("ssh", "", "")
	remote := fs.String("remote-path", "", "")
	all := fs.Bool("all-contexts", false, "")
	noEdit := fs.Bool("no-edit", false, "")
	var selected names
	fs.Var(&selected, "context", "")
	name := fs.String("name", "", "")
	group := fs.String("group", "", "")
	tags := fs.String("tags", "", "")
	description := fs.String("description", "", "")
	if fs.Parse(args) != nil || fs.NArg() > 1 || (*legacy && (*host != "" || fs.NArg() > 0)) ||
		(*host != "" && fs.NArg() > 0) || (*remote != "" && *host == "") || (*all && len(selected) > 0) {
		return flagSyntax
	}
	path := fs.Arg(0)
	if !*legacy && *host == "" && path == "" {
		kind, value, err := a.sourcePrompt()
		if err != nil {
			return err
		}
		switch kind {
		case "legacy":
			*legacy = true
		case "local":
			path = value
		case "ssh":
			*host = value
			*remote, err = a.sshPath()
			if err != nil {
				return err
			}
		}
	}
	var sources []sourceInput
	switch {
	case *host != "":
		source, err := sshSource(*host, *remote)
		if err != nil {
			return err
		}
		sources = append(sources, source)
	case *legacy:
		files, err := filepath.Glob(filepath.Join(a.home, ".kube", "config-*"))
		if err != nil {
			return err
		}
		for _, path := range files {
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				source := localSource(path)
				source.suggested = strings.TrimPrefix(filepath.Base(path), "config-")
				sources = append(sources, source)
			}
		}
	default:
		path, err := a.absolute(path)
		if err != nil {
			return err
		}
		sources = append(sources, localSource(path))
	}
	if len(sources) == 0 {
		return errors.New("no legacy config-* files found")
	}
	var candidates []candidate
	var invalid []string
	for _, source := range sources {
		data, err := source.read("")
		if err != nil {
			invalid = append(invalid, source.label()+": "+tr(err.Error()))
			continue
		}
		config, err := kube.Parse(data)
		if err != nil {
			invalid = append(invalid, source.label()+": "+tr(err.Error()))
			continue
		}
		contexts := kube.Contexts(config)
		switch {
		case len(selected) > 0:
			contexts = nil
			for _, name := range selected {
				if !slices.Contains(contexts, name) {
					contexts = append(contexts, name)
				}
			}
		case !*all && len(contexts) > 1:
			options := make([]contextOption, 0, len(contexts))
			for _, context := range contexts {
				detail, err := kube.Describe(config, context)
				option := contextOption{name: context, current: context == config.CurrentContext}
				if err != nil {
					option.detail = tr("invalid:") + " " + tr(err.Error())
				} else {
					option.detail = strings.Join([]string{detail.User, detail.Server, detail.Namespace}, " | ")
				}
				options = append(options, option)
			}
			contexts, err = a.chooseContexts(source.label(), options)
			if err != nil {
				return err
			}
		}
		for _, context := range contexts {
			data, detail, err := kube.Single(config, context, source.read, source.resolve)
			if err != nil {
				invalid = append(invalid, fmt.Sprintf("%s [%s]: %s", source.label(), context, tr(err.Error())))
				continue
			}
			defaultName := source.suggested
			if *name != "" {
				defaultName = *name
			} else if len(contexts) > 1 {
				defaultName += "/" + context
			}
			meta := library.Entry{
				Digest: library.Digest(data), Context: context, Name: defaultName, Group: *group,
				Tags: parseTags(*tags), Description: *description, Source: source.source,
			}
			candidates = append(candidates, candidate{entry: meta, data: data, details: detail})
		}
	}
	rows, err := a.catalog()
	if err != nil {
		return err
	}
	var entries []library.Entry
	for _, row := range rows {
		entries = append(entries, row.Entry)
	}
	decisions := planImport(candidates, entries, *refresh)
	if !*noEdit {
		for i := range candidates {
			if decisions[i].action == "add" {
				fmt.Fprintf(a.console.out, tr("\nManagement info for %s\n"), display(candidates[i].entry.Context))
				if err := a.form(&candidates[i].entry, entries); err != nil {
					return err
				}
				entries = append(entries, candidates[i].entry)
			}
		}
	}
	fmt.Fprintln(a.console.out, "\n"+tr("Import preview"))
	for _, problem := range invalid {
		fmt.Fprintln(a.console.out, tr("invalid:"), display(problem))
	}
	writes := 0
	for i, item := range candidates {
		decision := decisions[i]
		reason := tr(decision.text)
		if decision.id != "" {
			reason += " " + decision.id
		}
		fmt.Fprintf(a.console.out, "%s: %s [%s] | %s | %s", tr(decision.action), display(item.entry.Name), display(item.entry.Context), display(item.details.Server), reason)
		if decision.action == "add" && slices.ContainsFunc(rows, func(row row) bool { return row.Server == item.details.Server }) {
			fmt.Fprint(a.console.out, " | "+tr("API Server also used by an existing entry"))
		}
		if len(item.details.Dependencies) > 0 {
			fmt.Fprintf(a.console.out, tr(" | dependencies: %s"), a.lang.dependencies(item.details.Dependencies))
		}
		fmt.Fprintln(a.console.out)
		if decision.action == "add" || decision.action == "refresh" {
			writes++
		}
	}
	if writes == 0 {
		if len(invalid) > 0 {
			return errors.New("no valid changes to import")
		}
		fmt.Fprintln(a.console.out, tr("No changes to write."))
		return nil
	}
	if err := a.console.confirm(tr("Write the previewed changes?")); err != nil {
		return err
	}
	return a.store.With(func(tx *library.Session) error {
		fresh, err := tx.List()
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(decisions, planImport(candidates, fresh, *refresh)) {
			return errors.New("directory changed after preview; re-run import")
		}
		var changes []library.Change
		for i, decision := range decisions {
			item := candidates[i]
			switch decision.action {
			case "add":
				if err := checkName(item.entry.Name); err != nil {
					return err
				}
				item.entry.ID, err = library.NewID()
				if err != nil {
					return err
				}
			case "refresh":
				index := slices.IndexFunc(fresh, func(e library.Entry) bool { return e.ID == decision.id })
				entry := fresh[index]
				entry.Digest = item.entry.Digest
				entry.Probe = library.Probe{}
				item.entry = entry
			default:
				continue
			}
			changes = append(changes, library.Change{Entry: item.entry, Data: item.data})
		}
		if err := tx.Apply(changes); err != nil {
			return err
		}
		fmt.Fprintf(a.console.out, tr("Saved %d entries.\n"), len(changes))
		return nil
	})
}

type contextOption struct {
	name, detail string
	current      bool
}

func (a app) chooseContexts(source string, options []contextOption) ([]string, error) {
	if a.console.contextsFunc != nil {
		return a.console.contextsFunc(source, options)
	}
	fmt.Fprintf(a.console.out, a.lang.text("\nSource: %s\n"), display(source))
	defaultChoice := ""
	contexts := make([]string, 0, len(options))
	for i, option := range options {
		mark := ""
		if option.current {
			mark = " *"
			defaultChoice = strconv.Itoa(i + 1)
		}
		fmt.Fprintf(a.console.out, "%d. %s%s | %s\n", i+1, display(option.name), mark, display(option.detail))
		contexts = append(contexts, option.name)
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
		return contexts, nil
	case "", "q":
		return nil, errCancelled
	}
	var chosen []string
	for _, part := range strings.Split(answer, ",") {
		number, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || number < 1 || number > len(contexts) {
			return nil, errors.New("invalid context selection")
		}
		if !slices.Contains(chosen, contexts[number-1]) {
			chosen = append(chosen, contexts[number-1])
		}
	}
	return chosen, nil
}

func planImport(items []candidate, entries []library.Entry, refresh bool) []importDecision {
	result := make([]importDecision, len(items))
	for i, item := range items {
		result[i] = importDecision{action: "add", text: "new entry"}
		for _, e := range entries {
			if e.Source == item.entry.Source && e.Context == item.entry.Context {
				decision := importDecision{id: e.ID, previous: e.Digest}
				switch {
				case e.Digest == item.entry.Digest && !refresh:
					decision.action, decision.text = "skip", "identical to"
				case refresh:
					decision.action, decision.text = "refresh", "keep ID and management info:"
				default:
					decision.action, decision.text = "unchanged", "source changed; use --refresh for"
				}
				result[i] = decision
				break
			}
			if e.Digest == item.entry.Digest {
				result[i] = importDecision{action: "skip", id: e.ID, previous: e.Digest, text: "identical to"}
			}
		}
		if result[i].action == "add" {
			for j := range i {
				if items[j].entry.Digest == item.entry.Digest && (result[j].action == "add" || result[j].action == "refresh") {
					result[i] = importDecision{action: "skip", text: "identical to an earlier item in this import"}
					break
				}
				if items[j].details.Server == item.details.Server {
					result[i].text = "new entry; also uses an API Server shown above"
				}
			}
		}
	}
	return result
}

func parseTags(value string) []string {
	var tags []string
	for _, tag := range strings.Split(value, ",") {
		tag = strings.TrimSpace(tag)
		if tag != "" && !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}
	return tags
}

func (a app) absolute(path string) (string, error) {
	if strings.HasPrefix(path, "~/") {
		path = filepath.Join(a.home, path[2:])
	}
	return filepath.Abs(path)
}

func checkName(name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("name must not be empty")
	}
	return nil
}

func (a app) form(entry *library.Entry, entries []library.Entry) error {
	groups, tags := []string{}, []string{}
	for _, other := range entries {
		if other.Group != "" && !slices.Contains(groups, other.Group) {
			groups = append(groups, other.Group)
		}
		for _, tag := range other.Tags {
			if !slices.Contains(tags, tag) {
				tags = append(tags, tag)
			}
		}
	}
	if a.console.metadataFunc != nil {
		if err := a.console.metadataFunc(entry, groups, tags); err != nil {
			return err
		}
		return checkName(entry.Name)
	}
	fmt.Fprintln(a.console.out, a.lang.text("Enter keeps the value, - clears optional fields, /cancel cancels. Use ?text to find groups or tags."))
	var err error
	if entry.Name, err = a.field("Name", entry.Name, nil); err != nil {
		return err
	}
	if err = checkName(entry.Name); err != nil {
		return err
	}
	if entry.Group, err = a.field("Group", entry.Group, groups); err != nil {
		return err
	}
	value, err := a.field("Tags (comma-separated)", strings.Join(entry.Tags, ","), tags)
	if err != nil {
		return err
	}
	entry.Tags = parseTags(value)
	entry.Description, err = a.field("Description", entry.Description, nil)
	return err
}

func (a app) field(label, old string, suggestions []string) (string, error) {
	for {
		value, err := a.console.ask(fmt.Sprintf(a.lang.text("%s [%s]: "), a.lang.text(label), display(old)))
		if err != nil {
			return "", err
		}
		switch value {
		case "/cancel":
			return "", errCancelled
		case "":
			return old, nil
		case "-":
			return "", nil
		}
		if suggestions != nil && strings.HasPrefix(value, "?") {
			for _, option := range suggestions {
				if strings.Contains(strings.ToLower(option), strings.ToLower(value[1:])) {
					fmt.Fprintln(a.console.out, display(option))
				}
			}
			continue
		}
		return value, nil
	}
}
