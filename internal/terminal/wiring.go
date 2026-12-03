package terminal

import (
	"github.com/hzhq1255/kswitch/internal/commands/activation"
	"github.com/hzhq1255/kswitch/internal/commands/directory"
	"github.com/hzhq1255/kswitch/internal/commands/importconfig"
	"github.com/hzhq1255/kswitch/internal/commands/probe"
	"github.com/hzhq1255/kswitch/internal/commands/transfer"
	"github.com/hzhq1255/kswitch/internal/library"
)

func newApp(home string, store library.Store) app {
	environment := activation.New(home, store)
	return app{
		environment: environment,
		directory:   directory.New(store),
		importer:    importconfig.New(home, store),
		observation: probe.New(store, environment),
		transfer:    transfer.New(home, store),
	}
}
