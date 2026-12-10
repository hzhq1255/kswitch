package terminal

import (
	"github.com/hzhq1255/kubenav/internal/commands/activation"
	"github.com/hzhq1255/kubenav/internal/commands/directory"
	"github.com/hzhq1255/kubenav/internal/commands/importconfig"
	"github.com/hzhq1255/kubenav/internal/commands/probe"
	"github.com/hzhq1255/kubenav/internal/commands/transfer"
	"github.com/hzhq1255/kubenav/internal/library"
)

func newApp(home string, store library.Store) app {
	environment := activation.New(home, store)
	return app{
		environment: environment,
		namespaces:  activation.NewNamespace(home, store),
		directory:   directory.New(store),
		importer:    importconfig.New(home, store),
		observation: probe.New(store, environment),
		transfer:    transfer.New(home, store),
	}
}
