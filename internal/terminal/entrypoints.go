package terminal

import "fmt"

func (a app) tuiCommand(args []string) error {
	if len(args) != 0 {
		return flagSyntax
	}
	return a.tui()
}

// 补全允许尾随参数，但只有不带参数时绕过语言偏好。
func (a app) completeCommand(_ []string) error {
	entries, err := a.directory.Entries()
	if err != nil {
		return err
	}
	for _, entry := range entries {
		fmt.Fprintf(a.out, "%s\n%s\n", entry.ID, display(entry.Name))
	}
	return nil
}
