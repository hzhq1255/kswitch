package terminal

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/hzhq1255/kubenav/internal/catalog"
	"github.com/hzhq1255/kubenav/internal/commands/importconfig"
	"github.com/hzhq1255/kubenav/internal/commands/transfer"
)

func (u *terminalUI) importSources() {
	u.runTask("Import", func() (string, error) {
		lang := u.backend.lang
		tr := lang.text
		index, err := interact(u, func(done func(int, error)) {
			u.pickDialog("Import source", []string{tr("Local kubeconfig file"), tr("Legacy ~/.kube/config-* files"), tr("SSH host")}, done)
		})
		if err != nil {
			return "", err
		}
		kind := [...]importconfig.SourceKind{importconfig.LocalFile, importconfig.LegacyFiles, importconfig.SSHHost}[index]
		source, err := readImportSource(kind, lang, u.ask)
		if err != nil {
			return "", err
		}
		importer := u.backend.importer
		var draft importconfig.ImportDraft
		var problems []importconfig.ImportProblem
		read := func(ctx context.Context) error {
			var err error
			draft, problems, err = collectImport(ctx, importer, source, catalog.Metadata{}, importSelection{
				choose: func(source string, contexts []importconfig.SourceContext) ([]string, error) {
					options := importContextOptions(lang, contexts)
					return interact(u, func(done func([]string, error)) {
						if err := ctx.Err(); err != nil {
							done(nil, err)
							return
						}
						u.contextDialog(source, options, done)
					})
				},
			})
			return err
		}
		if source.Kind == importconfig.SSHHost {
			err = u.cancellable("Import", read)
		} else {
			err = read(context.Background())
		}
		if err != nil {
			return "", err
		}
		plan, existing, err := importer.PlanImport(draft, false)
		if err != nil {
			return "", err
		}
		if err := editImport(plan, existing, u.editMetadata); err != nil {
			return "", err
		}
		return u.confirmImport("Import", plan, problems)
	})
}

func (u *terminalUI) refreshSource() {
	item, ok := u.selected()
	if !ok {
		return
	}
	u.runTask("Refresh source", func() (string, error) {
		var plan importconfig.ImportPlan
		var problems []importconfig.ImportProblem
		err := u.cancellable("Refresh source", func(ctx context.Context) error {
			var err error
			plan, problems, err = u.backend.importer.PlanRefresh(ctx, item.ID)
			return err
		})
		if err != nil {
			return "", err
		}
		return u.confirmImport("Refresh source", plan, problems)
	})
}

func (u *terminalUI) confirmImport(title string, plan importconfig.ImportPlan, problems []importconfig.ImportProblem) (string, error) {
	lang := u.backend.lang
	var preview strings.Builder
	writeImportPreview(&preview, lang, plan.Items(), problems)
	if !plan.HasChanges() {
		if len(problems) > 0 {
			return preview.String(), errors.New("no valid changes to import")
		}
		fmt.Fprintln(&preview, lang.text("No changes to write."))
		return preview.String(), nil
	}
	if err := u.confirm(title, preview.String(), "Write the previewed changes?"); err != nil {
		return "", err
	}
	before := make(map[string]struct{}, len(u.rows))
	for _, item := range u.rows {
		before[item.ID] = struct{}{}
	}
	count, err := plan.Commit()
	if err != nil {
		return "", err
	}
	u.focusCommitted(before, plan)
	return fmt.Sprintf(lang.text("Saved %d entries.\n"), count), nil
}

// focusCommitted 让随后的 reload 优先选中本次导入或刷新的条目。
func (u *terminalUI) focusCommitted(before map[string]struct{}, plan importconfig.ImportPlan) {
	for _, item := range plan.Items() {
		if item.ExistingID != "" {
			u.pendingFocus = item.ExistingID
			return
		}
	}
	fresh, err := u.backend.directory.Catalog()
	if err != nil {
		return
	}
	for _, entry := range fresh {
		if _, seen := before[entry.ID]; !seen {
			u.pendingFocus = entry.ID
			return
		}
	}
}

func (u *terminalUI) removeSelected() {
	item, ok := u.selected()
	if !ok {
		return
	}
	u.runTask("Delete", func() (string, error) {
		plan, err := u.backend.environment.PlanRemoval(item.ID, os.Getenv("KUBECONFIG"))
		var preview strings.Builder
		if plan != nil {
			writeRemovalPreview(&preview, u.backend.lang, plan.Preview(), err == nil)
		}
		if err != nil {
			return preview.String(), err
		}
		if err := u.confirm("Delete", preview.String(), "Delete this entry and its credential file?"); err != nil {
			return "", err
		}
		return "", plan.Commit()
	})
}

func (u *terminalUI) restore() {
	u.runTask("Restore", func() (string, error) {
		lang := u.backend.lang
		path, err := u.ask(lang.text("Backup input path"))
		if err != nil || path == "" {
			return "", cancelledIfEmpty(err)
		}
		root, err := u.ask(lang.text("Destination library (empty uses this library)"))
		if err != nil {
			return "", err
		}
		target, err := u.backend.transfer.Restore(path, root, func(preview transfer.RestorePreview) error {
			var text strings.Builder
			writeRestorePreview(&text, lang, preview)
			return u.confirm("Restore", text.String(), "Restore to this empty library?")
		})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf(lang.text("Restored library: %s\n"), display(target)), nil
	})
}
