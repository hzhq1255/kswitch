package main

import (
	"os"

	"github.com/hzhq1255/kubenav/internal/terminal"
)

func main() {
	os.Exit(terminal.Execute(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
