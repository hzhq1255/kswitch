package terminal

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/hzhq1255/kubenav/internal/catalog"
	"github.com/hzhq1255/kubenav/internal/commands/activation"
	"github.com/hzhq1255/kubenav/internal/commands/directory"
	"github.com/hzhq1255/kubenav/internal/commands/importconfig"
	"github.com/hzhq1255/kubenav/internal/commands/probe"
	"github.com/hzhq1255/kubenav/internal/commands/transfer"
)

var errCancelled = errors.New("cancelled")

type app struct {
	console      console
	out          io.Writer
	environment  activation.Environment
	namespaces   activation.Namespace
	directory    directory.Directory
	importer     importconfig.Importer
	observation  probe.Observation
	transfer     transfer.Transfer
	terminal     bool
	lang         language
	shellWrapper bool
}

type console struct {
	in           *bufio.Reader
	out          io.Writer
	lang         language
	askFunc      func(string) (string, error)
	confirmFunc  func(string) error
	metadataFunc func(string, *catalog.Metadata, suggestions) error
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

// 避免文件名、远端数据或元数据中的控制字符影响终端。
func display(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return '�'
		}
		return r
	}, value)
}

// Execute 执行命令并将结果转换为 shell 退出码。
func Execute(args []string, in io.Reader, out, stderr io.Writer) int {
	err := run(args, in, out, stderr)
	if err == nil {
		return 0
	}
	fmt.Fprintln(stderr, "kubenav:", display(err.Error()))
	if errors.Is(err, errCancelled) {
		return 2
	}
	return 1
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
	// 保留旧目录，已有配置库与语言设置无需迁移。
	configRoot, err = filepath.Abs(filepath.Join(configHome, "kswitch"))
	if err != nil {
		return "", "", "", err
	}
	root = os.Getenv("KUBENAV_HOME")
	if root == "" {
		root = os.Getenv("KSWITCH_HOME")
	}
	if root == "" {
		root = configRoot
	}
	root, err = filepath.Abs(root)
	return home, configRoot, root, err
}
