// Package update finds new versions of Bastion among the GitHub releases,
// downloads them, checks them and puts them in place of the running one.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	repo = "whoamidevs/bastion"
	// Feed answers with the newest published release; drafts and
	// pre-releases are not in it.
	Feed = "https://api.github.com/repos/" + repo + "/releases/latest"
	// Files are only ever taken from the releases of this repository.
	filesPrefix = "https://github.com/" + repo + "/releases/download/"

	maxFeed = 4 << 20
	maxFile = 1 << 30
)

// stall is how long a download may bring nothing before it is given up.
var stall = time.Minute

// Error is a failure explained for people.
type Error struct {
	Msg  string
	Hint string
	Raw  string
}

func (e *Error) Error() string { return strings.TrimSpace(e.Msg + " " + e.Hint) }

// Release is one published version.
type Release struct {
	Version string // without the "v"
	Notes   string // Markdown
	Page    string // its page on GitHub
	File    *File  // for this operating system; nil while it is not published
}

// File is what has to be downloaded for this operating system.
type File struct {
	Name   string
	URL    string
	Size   int64
	SHA256 string
}

// Supported reports whether Bastion can update itself on this system.
func Supported() bool { return fileName(runtime.GOOS, "0") != "" }

// fileName is how the release workflow names the file for a system.
func fileName(goos, version string) string {
	switch goos {
	case "windows":
		return "Bastion-Terminal-Setup-" + version + ".exe"
	case "darwin":
		return "Bastion-Terminal-" + version + "-macOS.zip"
	}
	return ""
}

// Latest asks for the newest release. An empty feed means GitHub; tests give
// the address of a server of their own.
func Latest(ctx context.Context, client *http.Client, feed string) (*Release, error) {
	return latest(ctx, client, feed, runtime.GOOS)
}

func latest(ctx context.Context, client *http.Client, feed, goos string) (*Release, error) {
	prefix := ""
	if feed == "" {
		feed, prefix = Feed, filesPrefix
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feed, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Bastion Terminal")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub: %s", resp.Status)
	}
	var r struct {
		Tag    string `json:"tag_name"`
		Body   string `json:"body"`
		Page   string `json:"html_url"`
		Assets []struct {
			Name   string `json:"name"`
			Size   int64  `json:"size"`
			Digest string `json:"digest"`
			URL    string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxFeed)).Decode(&r); err != nil {
		return nil, fmt.Errorf("GitHub: %w", err)
	}
	rel := &Release{Version: strings.TrimPrefix(r.Tag, "v"), Notes: r.Body, Page: r.Page}
	if _, pre, ok := parse(rel.Version); !ok || pre {
		return nil, fmt.Errorf("GitHub: непонятный номер версии %q", r.Tag)
	}
	for _, a := range r.Assets {
		sum, hasSum := strings.CutPrefix(a.Digest, "sha256:")
		// Without a checksum the file could not be checked, so it is not offered.
		if a.Name != fileName(goos, rel.Version) || !hasSum || len(sum) != 64 || a.Size <= 0 || a.Size > maxFile || !strings.HasPrefix(a.URL, prefix) {
			continue
		}
		rel.File = &File{Name: a.Name, URL: a.URL, Size: a.Size, SHA256: strings.ToLower(sum)}
	}
	return rel, nil
}

// parse reads "1.2.3" or "1.2.3-dev"; pre says that there is a suffix.
func parse(v string) (n [3]int, pre, ok bool) {
	v, _, pre = strings.Cut(strings.TrimPrefix(v, "v"), "-")
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return n, pre, false
	}
	for i, p := range parts {
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 || strconv.Itoa(x) != p {
			return n, pre, false
		}
		n[i] = x
	}
	return n, pre, true
}

// Newer reports whether version is newer than current. A build from source
// ("0.3.1-dev") usually has more in it than 0.3.1, so that is not newer.
func Newer(version, current string) bool {
	a, _, ok1 := parse(version)
	b, _, ok2 := parse(current)
	if !ok1 || !ok2 {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

// Download saves f in dir, which is emptied first, and checks its size and
// checksum. The client must have no overall timeout: a slow line is fine, one
// that brings nothing for a minute is not.
func Download(ctx context.Context, client *http.Client, f *File, dir string, progress func(done int64)) (string, error) {
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	errStall := errors.New("соединение замерло")
	idle := time.AfterFunc(stall, func() { cancel(errStall) })
	defer idle.Stop()

	path := filepath.Join(dir, f.Name)
	err := func() error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", "Bastion Terminal")
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("GitHub: %s", resp.Status)
		}
		out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer out.Close()
		sum := sha256.New()
		var done int64
		buf := make([]byte, 64<<10)
		for {
			n, rerr := resp.Body.Read(buf)
			if n > 0 {
				idle.Reset(stall)
				if done += int64(n); done > f.Size {
					return errDamaged
				}
				sum.Write(buf[:n])
				if _, err := out.Write(buf[:n]); err != nil {
					return err
				}
				progress(done)
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				return rerr
			}
		}
		if done != f.Size || hex.EncodeToString(sum.Sum(nil)) != f.SHA256 {
			return errDamaged
		}
		return out.Close()
	}()
	if err != nil {
		_ = os.RemoveAll(dir)
		if context.Cause(ctx) == errStall {
			err = errStall
		}
		return "", err
	}
	return path, nil
}

var errDamaged = &Error{
	Msg:  "Скачанный файл не совпал с опубликованным, поэтому он удалён и не установлен.",
	Hint: "Попробуйте ещё раз. Если повторится, скачайте новую версию со страницы на GitHub.",
}
