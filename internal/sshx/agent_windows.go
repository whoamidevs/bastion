//go:build windows

package sshx

import (
	"errors"
	"net"
	"os"
	"strings"
	"syscall"
	"time"
)

// openSSHPipe is where the Windows "OpenSSH Authentication Agent" service
// (and Pageant 0.75+ with its OpenSSH option, and 1Password/Bitwarden agents) listens.
const openSSHPipe = `\\.\pipe\openssh-ssh-agent`

// agentConfigured: SSH_AUTH_SOCK is set or the OpenSSH agent pipe answers.
func agentConfigured() bool {
	if os.Getenv("SSH_AUTH_SOCK") != "" {
		return true
	}
	return AgentAvailable()
}

// DialAgent connects to SSH_AUTH_SOCK when set (a named pipe or an AF_UNIX
// socket) and otherwise to the OpenSSH agent pipe.
func DialAgent() (AgentConn, error) {
	sock := os.Getenv("SSH_AUTH_SOCK")
	if sock == "" {
		sock = openSSHPipe
	}
	if !strings.HasPrefix(sock, `\\.\pipe\`) && !strings.HasPrefix(sock, `//./pipe/`) {
		return net.DialTimeout("unix", sock, 2*time.Second)
	}
	var lastErr error
	for i := 0; i < 5; i++ {
		f, err := os.OpenFile(sock, os.O_RDWR, 0)
		if err == nil {
			return f, nil
		}
		lastErr = err
		// ERROR_PIPE_BUSY (231): every instance is serving another client.
		if errno, ok := errors.AsType[syscall.Errno](err); ok && errno == 231 {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		break
	}
	return nil, lastErr
}
