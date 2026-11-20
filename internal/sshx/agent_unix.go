//go:build !windows

package sshx

import (
	"errors"
	"net"
	"os"
	"time"
)

func agentConfigured() bool { return os.Getenv("SSH_AUTH_SOCK") != "" }

// DialAgent connects to the agent named by SSH_AUTH_SOCK.
func DialAgent() (AgentConn, error) {
	sock := os.Getenv("SSH_AUTH_SOCK")
	if sock == "" {
		return nil, errors.New("SSH_AUTH_SOCK не задан")
	}
	return net.DialTimeout("unix", sock, 2*time.Second)
}
