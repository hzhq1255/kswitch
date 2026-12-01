package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/hzhq1255/kswitch/internal/library"
)

var errCancelled = errors.New("cancelled")

type console struct {
	in           *bufio.Reader
	out          io.Writer
	lang         language
	askFunc      func(string) (string, error)
	confirmFunc  func(string) error
	pickFunc     func(string, []string) (int, error)
	contextsFunc func(string, []contextOption) ([]string, error)
	metadataFunc func(*library.Entry, []string, []string) error
}

func (c console) ask(prompt string) (string, error) {
	if c.askFunc != nil {
		return c.askFunc(prompt)
	}
	fmt.Fprint(c.out, prompt)
	line, err := c.in.ReadString('\n')
	if err != nil && (err != io.EOF || line == "") {
		if err == io.EOF {
			return "", errCancelled
		}
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func (c console) confirm(prompt string) error {
	if c.confirmFunc != nil {
		return c.confirmFunc(prompt)
	}
	answer, err := c.ask(prompt + c.lang.text(" [y/N] "))
	if err != nil {
		return err
	}
	if !strings.EqualFold(answer, "y") && !strings.EqualFold(answer, "yes") && !(c.lang == simplifiedChinese && answer == "是") {
		return errCancelled
	}
	return nil
}

// Never allow terminal control codes from filenames, remote data or metadata.
func display(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return '�'
		}
		return r
	}, value)
}

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "kswitch:", display(err.Error()))
		if errors.Is(err, errCancelled) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

func paths() (home, configRoot, root string, err error) {
	home, err = os.UserHomeDir()
	if err != nil {
		return "", "", "", err
	}
	configHome := os.Getenv("XDG_CONFIG_HOME")
	if configHome == "" {
		configHome = filepath.Join(home, ".config")
	}
	configRoot, err = filepath.Abs(filepath.Join(configHome, "kswitch"))
	if err != nil {
		return "", "", "", err
	}
	root = os.Getenv("KSWITCH_HOME")
	if root == "" {
		root = configRoot
	}
	root, err = filepath.Abs(root)
	return home, configRoot, root, err
}
