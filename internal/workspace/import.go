package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hzhq1255/kswitch/internal/catalog"
	"github.com/hzhq1255/kswitch/internal/kube"
	"github.com/hzhq1255/kswitch/internal/library"
	api "k8s.io/client-go/tools/clientcmd/api"
)

type SourceKind string

const (
	LocalFile   SourceKind = "file"
	LegacyFiles SourceKind = "legacy"
	SSHHost     SourceKind = "ssh"
)

type ImportSource struct {
	Kind    SourceKind
	Locator string // 本地路径或 SSH 目的地址
	Path    string // 远端文件路径
}

type Source struct {
	origin    catalog.Source
	suggested string
	read      func(context.Context, string) ([]byte, error)
	resolve   func(string) (string, error)
}

func (s Source) Label() string {
	if s.origin.Kind == string(SSHHost) {
		return s.origin.Locator + ":" + s.origin.Path
	}
	return s.origin.Locator
}

func (w Workspace) ImportSources(request ImportSource) ([]Source, error) {
	switch request.Kind {
	case LocalFile:
		path, err := w.Absolute(request.Locator)
		if err != nil {
			return nil, err
		}
		return []Source{localSource(path)}, nil
	case LegacyFiles:
		files, err := filepath.Glob(filepath.Join(w.home, ".kube", "config-*"))
		if err != nil {
			return nil, err
		}
		var sources []Source
		for _, path := range files {
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				source := localSource(path)
				source.suggested = strings.TrimPrefix(filepath.Base(path), "config-")
				sources = append(sources, source)
			}
		}
		if len(sources) == 0 {
			return nil, errors.New("no legacy config-* files found")
		}
		return sources, nil
	case SSHHost:
		source, err := sshSource(request.Locator, request.Path)
		if err != nil {
			return nil, err
		}
		return []Source{source}, nil
	default:
		return nil, errors.New("unknown source")
	}
}

func localSource(path string) Source {
	base := filepath.Base(path)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	if name == "" {
		name = base
	}
	return Source{
		origin:    catalog.Source{Kind: string(LocalFile), Locator: path},
		suggested: name,
		resolve: func(command string) (string, error) {
			if strings.ContainsRune(command, filepath.Separator) && !filepath.IsAbs(command) {
				return filepath.Join(filepath.Dir(path), command), nil
			}
			return command, nil
		},
		read: func(_ context.Context, reference string) ([]byte, error) {
			if reference == "" {
				reference = path
			} else if !filepath.IsAbs(reference) {
				reference = filepath.Join(filepath.Dir(path), reference)
			}
			return kube.ReadFile(reference)
		},
	}
}

// OpenSource 将凭据保留在应用层。界面只读取上下文名称和展示所需信息，不读取 kubeconfig 正文。
type OpenSource struct {
	source Source
	config *api.Config
}

func (s Source) Open(ctx context.Context) (OpenSource, error) {
	data, err := s.read(ctx, "")
	if err != nil {
		return OpenSource{}, err
	}
	config, err := kube.Parse(data)
	return OpenSource{s, config}, err
}

type SourceContext struct {
	Name    string
	Current bool
	Details kube.Details
	Problem error
}

func (s OpenSource) Contexts() []SourceContext {
	var contexts []SourceContext
	for _, name := range kube.Contexts(s.config) {
		details, err := kube.Describe(s.config, name)
		contexts = append(contexts, SourceContext{name, name == s.config.CurrentContext, details, err})
	}
	return contexts
}

type ImportProblem struct {
	Source, Context string
	Err             error
}

type ImportDraft struct {
	candidates []candidate
}

type candidate struct {
	entry   catalog.Entry
	data    []byte
	details kube.Details
}

func (d *ImportDraft) Add(ctx context.Context, opened OpenSource, contexts []string, metadata catalog.Metadata) []ImportProblem {
	contexts = uniqueContexts(contexts)
	source := opened.source
	var problems []ImportProblem
	for _, name := range contexts {
		data, details, err := kube.Single(opened.config, name, func(path string) ([]byte, error) {
			return source.read(ctx, path)
		}, source.resolve)
		if err != nil {
			problems = append(problems, ImportProblem{source.Label(), name, err})
			continue
		}
		entry := catalog.Entry{Digest: library.Digest(data), Context: name, Source: source.origin}
		entry.SetMetadata(metadata)
		if entry.Name == "" {
			entry.Name = source.suggested
			if len(contexts) > 1 {
				entry.Name += "/" + name
			}
		}
		d.candidates = append(d.candidates, candidate{entry, data, details})
	}
	return problems
}

func uniqueContexts(contexts []string) []string {
	seen := make(map[string]bool, len(contexts))
	unique := make([]string, 0, len(contexts))
	for _, name := range contexts {
		if !seen[name] {
			seen[name] = true
			unique = append(unique, name)
		}
	}
	return unique
}

type ImportItem struct {
	Context, Server, ExistingID string
	Metadata                    catalog.Metadata
	Action                      catalog.ImportAction
	Reason                      catalog.ImportReason
	ExistingServer              bool
	Dependencies                []string
}

type ImportPlan struct {
	store           library.Store
	candidates      []candidate
	decisions       []catalog.ImportDecision
	refresh         bool
	existingServers map[string]bool
}

func (w Workspace) PlanImport(draft ImportDraft, refresh bool) (*ImportPlan, []catalog.Metadata, error) {
	rows, err := w.Catalog()
	if err != nil {
		return nil, nil, err
	}
	var entries []catalog.Entry
	var metadata []catalog.Metadata
	servers := make(map[string]bool, len(rows))
	for _, item := range rows {
		entries = append(entries, item.Entry)
		metadata = append(metadata, item.Entry.Metadata())
		servers[item.Server] = true
	}
	// SQLite 按 ID 返回条目。预览采用相同顺序，避免目录未变时计划也被判为过期。
	slices.SortFunc(entries, func(a, b catalog.Entry) int { return strings.Compare(a.ID, b.ID) })
	return &ImportPlan{
		store: w.store, candidates: slices.Clone(draft.candidates), decisions: planImport(draft.candidates, entries, refresh),
		refresh: refresh, existingServers: servers,
	}, metadata, nil
}

func (p *ImportPlan) Items() []ImportItem {
	items := make([]ImportItem, 0, len(p.candidates))
	for i, item := range p.candidates {
		decision := p.decisions[i]
		items = append(items, ImportItem{
			Context: item.entry.Context, Server: item.details.Server, ExistingID: decision.ID,
			Metadata: item.entry.Metadata(), Action: decision.Action, Reason: decision.Reason,
			ExistingServer: p.existingServers[item.details.Server],
			Dependencies:   slices.Clone(item.details.Dependencies),
		})
	}
	return items
}

func (p *ImportPlan) EditNew(index int, metadata catalog.Metadata) error {
	if index < 0 || index >= len(p.candidates) || p.decisions[index].Action != catalog.ImportAdd {
		return errors.New("management info can only be edited for new entries")
	}
	if err := metadata.Validate(); err != nil {
		return err
	}
	p.candidates[index].entry.SetMetadata(metadata)
	return nil
}

func (p *ImportPlan) Commit() (int, error) {
	var count int
	err := p.store.With(func(tx *library.Session) error {
		fresh, err := tx.List()
		if err != nil {
			return err
		}
		if !slices.Equal(p.decisions, planImport(p.candidates, fresh, p.refresh)) {
			return errors.New("directory changed after preview; re-run import")
		}
		var changes []library.Change
		for i, decision := range p.decisions {
			item := p.candidates[i]
			switch decision.Action {
			case catalog.ImportAdd:
				if err := item.entry.Metadata().Validate(); err != nil {
					return err
				}
				item.entry.ID, err = library.NewID()
				if err != nil {
					return err
				}
			case catalog.ImportRefresh:
				index := slices.IndexFunc(fresh, func(e catalog.Entry) bool { return e.ID == decision.ID })
				entry := fresh[index]
				entry.ReplaceConfig(item.entry.Digest)
				item.entry = entry
			default:
				continue
			}
			changes = append(changes, library.Change{Entry: item.entry, Data: item.data})
		}
		if err := tx.Apply(changes); err != nil {
			return err
		}
		count = len(changes)
		return nil
	})
	return count, err
}

func planImport(items []candidate, entries []catalog.Entry, refresh bool) []catalog.ImportDecision {
	input := make([]catalog.ImportCandidate, 0, len(items))
	for _, item := range items {
		input = append(input, catalog.ImportCandidate{
			Source: item.entry.Source, Context: item.entry.Context, Digest: item.entry.Digest, Server: item.details.Server,
		})
	}
	return catalog.PlanImport(input, entries, refresh)
}
