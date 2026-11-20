package sshx

import (
	"io"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// AgentConn is a connection to the local ssh-agent: a unix socket on macOS and
// Linux, the OpenSSH named pipe (or an AF_UNIX socket) on Windows.
type AgentConn interface {
	io.ReadWriteCloser
}

// AgentAvailable reports whether an ssh-agent can be reached without keeping
// the connection.
func AgentAvailable() bool {
	c, err := DialAgent()
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// AgentKeys lists the public keys the local agent holds (nil when there is no agent).
func AgentKeys(timeout time.Duration) ([]*agent.Key, error) {
	c, err := DialAgent()
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if d, ok := c.(interface{ SetDeadline(time.Time) error }); ok && timeout > 0 {
		_ = d.SetDeadline(time.Now().Add(timeout))
	}
	type res struct {
		keys []*agent.Key
		err  error
	}
	ch := make(chan res, 1)
	go func() {
		k, err := agent.NewClient(c).List()
		ch <- res{k, err}
	}()
	select {
	case r := <-ch:
		return r.keys, r.err
	case <-time.After(timeout):
		return nil, errAgentTimeout
	}
}

type agentErr string

func (e agentErr) Error() string { return string(e) }

const errAgentTimeout = agentErr("ssh-agent не ответил вовремя")

// agentAuth offers the agent's keys. The agent is dialled lazily, only when the
// server actually asks for a public key, and the connection is closed a while
// after the handshake (signing happens right after the callback returns).
func agentAuth(mark func()) ssh.AuthMethod {
	if !agentConfigured() {
		return nil
	}
	return ssh.PublicKeysCallback(func() ([]ssh.Signer, error) {
		c, err := DialAgent()
		if err != nil {
			return nil, nil // no agent after all: let the next method try
		}
		time.AfterFunc(5*time.Minute, func() { c.Close() })
		if mark != nil {
			mark()
		}
		return agent.NewClient(c).Signers()
	})
}
