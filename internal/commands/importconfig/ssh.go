package importconfig

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"path"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/hzhq1255/kswitch/internal/catalog"
	"github.com/hzhq1255/kswitch/internal/kube"
)

const DefaultRemotePath = "/root/.kube/config"

var sshHost = regexp.MustCompile(`^[A-Za-z0-9_.:@%+\[\]-]+$`)

func sshSource(host, remote string) (source, error) {
	if !sshHost.MatchString(host) || strings.HasPrefix(host, "-") {
		return source{}, errors.New("invalid SSH destination; use an OpenSSH host alias, address or user@host")
	}
	if remote == "" {
		remote = DefaultRemotePath
	}
	if strings.ContainsAny(remote, "\x00\r\n") || (strings.HasPrefix(remote, "~") && !strings.HasPrefix(remote, "~/")) {
		return source{}, errors.New("invalid SSH path; use an absolute path or a path relative to the remote home")
	}
	remote = strings.TrimPrefix(remote, "~/")
	remote = path.Clean(remote)
	if remote == "." || remote == "/" {
		return source{}, errors.New("SSH path must specify a file")
	}
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		return source{}, errors.New("OpenSSH client executable not found")
	}
	source := source{
		origin:    catalog.Source{Kind: string(SSHHost), Locator: host, Path: remote},
		suggested: host,
		resolve: func(command string) (string, error) {
			// 绝对路径和通过 PATH 查找的程序可在本机配置；远端相对路径没有对应的本地源目录。
			if strings.ContainsRune(command, '/') && !path.IsAbs(command) {
				return "", errors.New("relative remote exec command is not portable; use a PATH command or an absolute path")
			}
			return command, nil
		},
		read: func(ctx context.Context, reference string) ([]byte, error) {
			switch {
			case reference == "":
				reference = remote
			case !path.IsAbs(reference):
				reference = path.Join(path.Dir(remote), reference)
			}
			return sshRead(ctx, ssh, host, reference)
		},
	}
	return source, nil
}

func sshRead(ctx context.Context, ssh, host, remote string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	// OpenSSH 通过远端用户的 shell 执行命令。给文件路径加引号，并用重定向避免路径被当成命令选项。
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
