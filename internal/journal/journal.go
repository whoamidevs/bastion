// Package journal is the append-only log of everything Bastion changed (GR-7).
package journal

import (
	"bufio"
	"encoding/json"
	"os"
	"sync"
	"time"
)

// Entry is one journal record.
type Entry struct {
	Time     time.Time `json:"time"`
	Server   string    `json:"server"`
	ServerID string    `json:"server_id"`
	Playbook string    `json:"playbook,omitempty"`
	RunID    string    `json:"run_id,omitempty"`
	Event    string    `json:"event"` // plan, apply, confirm, rollback, fail, connect, hostkey
	Detail   string    `json:"detail,omitempty"`
	Route    string    `json:"route,omitempty"`
}

// Journal appends JSONL entries to a file.
type Journal struct {
	path string
	mu   sync.Mutex
}

// Open returns a journal at path (created lazily).
func Open(path string) *Journal { return &Journal{path: path} }

// Append writes one entry.
func (j *Journal) Append(e Entry) error {
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	f, err := os.OpenFile(j.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}

// Read returns the last n entries (all if n <= 0), optionally filtered by server ID.
func (j *Journal) Read(serverID string, n int) ([]Entry, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	f, err := os.Open(j.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		if serverID != "" && e.ServerID != serverID {
			continue
		}
		out = append(out, e)
	}
	if n > 0 && len(out) > n {
		out = out[len(out)-n:]
	}
	return out, sc.Err()
}
