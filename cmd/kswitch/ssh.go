package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/hzhq1255/kswitch/internal/kube"
	"github.com/hzhq1255/kswitch/internal/library"
)

const defaultRemote = "/root/.kube/config"

var sshHost = regexp.MustCompile(`^[A-Za-z0-9_.:@%+\[\]-]+$`)

func sshSource(host, remote string) (sourceInput, error) {
	if !sshHost.MatchString(host) || strings.HasPrefix(host, "-") {
		return sourceInput{}, errors.New("invalid SSH destination; use an OpenSSH host alias, address or user@host")
	}
	if remote == "" {
		remote = defaultRemote
	}
	if strings.ContainsAny(remote, "\x00\r\n") || (strings.HasPrefix(remote, "~") && !strings.HasPrefix(remote, "~/")) {
		return sourceInput{}, errors.New("invalid SSH path; use an absolute path or a path relative to the remote home")
	}
	remote = strings.TrimPrefix(remote, "~/")
	remote = path.Clean(remote)
	if remote == "." || remote == "/" {
		return sourceInput{}, errors.New("SSH path must specify a file")
	}
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		return sourceInput{}, errors.New("OpenSSH client executable not found")
	}
	source := sourceInput{
		source:    library.Source{Kind: "ssh", Locator: host, Path: remote},
		suggested: host,
		resolve: func(command string) (string, error) {
			// Absolute remote paths and PATH-based programs can be provisioned
			// locally. A relative remote program has no local source directory.
			if strings.ContainsRune(command, '/') && !path.IsAbs(command) {
				return "", errors.New("relative remote exec command is not portable; use a PATH command or an absolute path")
			}
			return command, nil
		},
		read: func(reference string) ([]byte, error) {
			switch {
			case reference == "":
				reference = remote
			case !path.IsAbs(reference):
				reference = path.Join(path.Dir(remote), reference)
			}
			return sshRead(ssh, host, reference)
		},
	}
	return source, nil
}

func sshRead(ssh, host, remote string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// OpenSSH passes its command through the remote user's shell. Quote the
	// file operand for that shell, and use redirection to avoid option parsing.
	remoteCommand := "cat < '" + strings.ReplaceAll(remote, "'", `'\''`) + "'"
	command := exec.CommandContext(ctx, ssh, "-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", "--", host, remoteCommand)
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
	command.WaitDelay = time.Second
	var data sshOutput
	command.Stdout = &data
	if err := command.Run(); err != nil {
		switch {
		case data.oversize:
			return nil, errors.New("remote file exceeds 16 MiB")
		case ctx.Err() != nil:
			return nil, errors.New("SSH read timed out")
		default:
			return nil, errors.New("SSH read failed; check host, authentication, host key and remote file permissions")
		}
	}
	return data.buf.Bytes(), nil
}

type sshOutput struct {
	buf      bytes.Buffer
	oversize bool
}

func (w *sshOutput) Write(data []byte) (int, error) {
	if w.buf.Len()+len(data) > kube.MaxConfigBytes {
		w.oversize = true
		return 0, errors.New("remote file exceeds limit")
	}
	return w.buf.Write(data)
}

func (a app) sourcePrompt() (kind, value string, err error) {
	var answer string
	if a.console.pickFunc != nil {
		tr := a.lang.text
		index, pickErr := a.console.pickFunc("Import source", []string{tr("Local kubeconfig file"), tr("Legacy ~/.kube/config-* files"), tr("SSH host")})
		if pickErr != nil {
			return "", "", pickErr
		}
		answer = []string{"local", "legacy", "ssh"}[index]
	} else {
		answer, err = a.console.ask(a.lang.text("Source: [1] local file, [2] old config-* files, [3] SSH, [q] cancel: "))
	}
	if err != nil {
		return "", "", err
	}
	switch answer {
	case "1", "local":
		value, err = a.console.ask(a.lang.text("Local kubeconfig path (empty to cancel): "))
		kind = "local"
	case "2", "legacy":
		return "legacy", "", nil
	case "3", "ssh":
		value, err = a.console.ask(a.lang.text("SSH alias, address or user@host (empty to cancel): "))
		kind = "ssh"
	case "", "q":
		return "", "", errCancelled
	default:
		return "", "", errors.New("unknown source")
	}
	if err == nil && value == "" {
		err = errCancelled
	}
	return kind, value, err
}

func (a app) sshPath() (string, error) {
	value, err := a.console.ask(fmt.Sprintf(a.lang.text("Remote kubeconfig path [%s] (/cancel to cancel): "), defaultRemote))
	if value == "/cancel" && err == nil {
		return "", errCancelled
	}
	return value, err
}
