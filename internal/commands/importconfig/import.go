package importconfig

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
	"github.com/hzhq1255/kswitch/internal/localfs"
	"github.com/hzhq1255/kswitch/internal/managed"
	api "k8s.io/client-go/tools/clientcmd/api"
)

type Importer interface {
	ImportSources(ImportSource) ([]Source, error)
	PlanImport(ImportDraft, bool) (ImportPlan, []catalog.Metadata, error)
	PlanRefresh(context.Context, string) (ImportPlan, []ImportProblem, error)
}

type transactionStore interface {
	InTransaction(func(library.Transaction) error) error
}

func New(home string, store transactionStore) Importer {
	return importer{home: home, store: store}
}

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

type Source interface {
	Label() string
	Open(context.Context) (OpenSource, error)
}

type source struct {
	origin    catalog.Source
	suggested string
	read      func(context.Context, string) ([]byte, error)
	resolve   func(string) (string, error)
}

// importer 管理来源、导入计划和按稳定 ID 刷新。
type importer struct {
	home  string
	store transactionStore
}

func (s source) Label() string {
	if s.origin.Kind == string(SSHHost) {
		return s.origin.Locator + ":" + s.origin.Path
	}
	return s.origin.Locator
}

func (i importer) ImportSources(request ImportSource) ([]Source, error) {
	switch request.Kind {
	case LocalFile:
		path, err := localfs.Absolute(i.home, request.Locator)
		if err != nil {
			return nil, err
		}
		return []Source{localSource(path)}, nil
	case LegacyFiles:
		files, err := filepath.Glob(filepath.Join(i.home, ".kube", "config-*"))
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

func localSource(path string) source {
	base := filepath.Base(path)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	if name == "" {
		name = base
	}
	return source{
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
type OpenSource interface {
	Contexts() []SourceContext
	prepare(context.Context, []string, catalog.Metadata) ([]candidate, []ImportProblem)
}

type openSource struct {
	source source
	config *api.Config
}

func (s source) Open(ctx context.Context) (OpenSource, error) {
	data, err := s.read(ctx, "")
	if err != nil {
		return nil, err
	}
	config, err := kube.Parse(data)
	if err != nil {
		return nil, err
	}
	return openSource{s, config}, nil
}

type SourceContext struct {
	Name    string
	Current bool
	Details kube.Details
	Problem error
}

func (s openSource) Contexts() []SourceContext {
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

type ImportDraft interface {
	Add(context.Context, OpenSource, []string, catalog.Metadata) []ImportProblem
	items() []candidate
}

type importDraft struct {
	candidates []candidate
}

func NewImportDraft() ImportDraft { return &importDraft{} }

func (d *importDraft) items() []candidate { return d.candidates }

type candidate struct {
	entry   catalog.Entry
	data    []byte
	details kube.Details
}

func (d *importDraft) Add(ctx context.Context, opened OpenSource, contexts []string, metadata catalog.Metadata) []ImportProblem {
	candidates, problems := opened.prepare(ctx, contexts, metadata)
	d.candidates = append(d.candidates, candidates...)
	return problems
}

func (opened openSource) prepare(ctx context.Context, contexts []string, metadata catalog.Metadata) ([]candidate, []ImportProblem) {
	contexts = uniqueContexts(contexts)
	source := opened.source
	var problems []ImportProblem
	var candidates []candidate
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
		candidates = append(candidates, candidate{entry, data, details})
	}
	return candidates, problems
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

type ImportPlan interface {
	Items() []ImportItem
	HasChanges() bool
	EditNew(int, catalog.Metadata) error
	Commit() (int, error)
}

type importPlan struct {
	store           transactionStore
	candidates      []candidate
	decisions       []catalog.ImportDecision
	refresh         bool
	target          *catalog.Entry
	existingServers map[string]bool
}

func (i importer) PlanImport(draft ImportDraft, refresh bool) (ImportPlan, []catalog.Metadata, error) {
	plan := &importPlan{store: i.store, candidates: slices.Clone(draft.items()), refresh: refresh}
	var metadata []catalog.Metadata
	err := i.store.InTransaction(func(tx library.Transaction) error {
		entries, err := tx.List()
		if err != nil {
			return err
		}
		plan.decisions = planImport(plan.candidates, entries, refresh)
		// 同 API 地址仅用于预览提示，不参与写入判定。
		if slices.ContainsFunc(plan.decisions, func(d catalog.ImportDecision) bool { return d.Action == catalog.ImportAdd }) {
			plan.existingServers = make(map[string]bool, len(entries))
			for _, entry := range entries {
				details, err := managed.Inspect(tx, entry)
				if err == nil {
					plan.existingServers[details.Server] = true
				}
			}
		}
		slices.SortStableFunc(entries, func(a, b catalog.Entry) int {
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		})
		for _, entry := range entries {
			metadata = append(metadata, entry.Metadata())
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return plan, metadata, nil
}

func (i importer) PlanRefresh(ctx context.Context, id string) (ImportPlan, []ImportProblem, error) {
	var target catalog.Entry
	if err := i.store.InTransaction(func(tx library.Transaction) error {
		var err error
		target, err = managed.Find(tx, id)
		return err
	}); err != nil {
		return nil, nil, err
	}
	var source source
	switch SourceKind(target.Source.Kind) {
	case LocalFile:
		source = localSource(target.Source.Locator)
	case SSHHost:
		var err error
		source, err = sshSource(target.Source.Locator, target.Source.Path)
		if err != nil {
			return nil, nil, err
		}
	default:
		return nil, nil, errors.New("This entry has no supported import source.")
	}
	plan := &importPlan{store: i.store, target: &target}
	opened, err := source.Open(ctx)
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if err != nil {
		return plan, []ImportProblem{{Source: source.Label(), Err: err}}, nil
	}
	var draft importDraft
	problems := draft.Add(ctx, opened, []string{target.Context}, target.Metadata())
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	plan.candidates = draft.candidates
	if len(plan.candidates) != 0 {
		plan.decisions = []catalog.ImportDecision{{
			Action: catalog.ImportRefresh, Reason: catalog.ImportKeepMetadata,
			ID: target.ID, PreviousDigest: target.Digest,
		}}
	}
	return plan, problems, nil
}

func (p *importPlan) HasChanges() bool {
	return slices.ContainsFunc(p.decisions, func(d catalog.ImportDecision) bool {
		return d.Action == catalog.ImportAdd || d.Action == catalog.ImportRefresh
	})
}

func (p *importPlan) Items() []ImportItem {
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

func (p *importPlan) EditNew(index int, metadata catalog.Metadata) error {
	if index < 0 || index >= len(p.candidates) || p.decisions[index].Action != catalog.ImportAdd {
		return errors.New("management info can only be edited for new entries")
	}
	if err := metadata.Validate(); err != nil {
		return err
	}
	p.candidates[index].entry.SetMetadata(metadata)
	return nil
}

func (p *importPlan) Commit() (int, error) {
	var count int
	err := p.store.InTransaction(func(tx library.Transaction) error {
		fresh, err := tx.List()
		if err != nil {
			return err
		}
		if p.target != nil {
			index := slices.IndexFunc(fresh, func(e catalog.Entry) bool { return e.ID == p.target.ID })
			if index < 0 || fresh[index].Digest != p.target.Digest ||
				fresh[index].Context != p.target.Context || fresh[index].Source != p.target.Source {
				return errors.New("directory changed after preview; re-run import")
			}
		} else if !slices.Equal(p.decisions, planImport(p.candidates, fresh, p.refresh)) {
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
