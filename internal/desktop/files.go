package desktop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pkg/sftp"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"bastion/internal/journal"
)

// Files tab: an SFTP browser over the existing SSH session (same route, so a
// Tor server is browsed through Tor). One sftp client per session, opened lazily.

// FileEntry is one row of a directory listing.
type FileEntry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	IsDir   bool      `json:"is_dir"`
	IsLink  bool      `json:"is_link"`
	Perms   string    `json:"perms"`
	ModTime time.Time `json:"mod_time"`
}

// DirListing is a directory with its entries (directories first).
type DirListing struct {
	Path    string      `json:"path"`
	Parent  string      `json:"parent"`
	Home    string      `json:"home"`
	Entries []FileEntry `json:"entries"`
}

// FileContent is a (possibly truncated) text file for the viewer/editor.
type FileContent struct {
	Path      string `json:"path"`
	Text      string `json:"text"`
	Size      int64  `json:"size"`
	Truncated bool   `json:"truncated"`
	Binary    bool   `json:"binary"`
	Perms     string `json:"perms"`
}

// TransferEvent is the payload of "sftp:progress".
type TransferEvent struct {
	ServerID string `json:"server_id"`
	Kind     string `json:"kind"` // download | upload
	Path     string `json:"path"`
	Done     int64  `json:"done"`
	Total    int64  `json:"total"`
	Finished bool   `json:"finished"`
	Error    string `json:"error,omitempty"`
}

const maxTextFile = 512 * 1024

// sftpFor returns the session's sftp client, opening it on first use.
func (a *App) sftpFor(id string) (*sftp.Client, *session, error) {
	a.mu.Lock()
	s := a.sess(id)
	if s == nil || s.client == nil {
		a.mu.Unlock()
		return nil, nil, errors.New("сервер не подключён")
	}
	if s.sftp != nil {
		c := s.sftp
		a.mu.Unlock()
		return c, s, nil
	}
	ssh := s.client.Client
	a.mu.Unlock()
	c, err := sftp.NewClient(ssh, sftp.UseConcurrentReads(true), sftp.MaxPacket(32*1024))
	if err != nil {
		return nil, nil, fmt.Errorf("на сервере не включён SFTP (Subsystem sftp в sshd_config): %w", err)
	}
	a.mu.Lock()
	if s.sftp == nil {
		s.sftp = c
	} else { // someone raced us
		c.Close()
		c = s.sftp
	}
	a.mu.Unlock()
	return c, s, nil
}

func cleanRemote(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return path.Clean(p)
}

// ListDir lists a directory; an empty path means the login user's home.
func (a *App) ListDir(id, dir string) (DirListing, error) {
	c, _, err := a.sftpFor(id)
	if err != nil {
		return DirListing{}, err
	}
	home, _ := c.Getwd()
	if home == "" {
		home = "/"
	}
	dir = cleanRemote(dir)
	if dir == "" {
		dir = home
	}
	infos, err := c.ReadDir(dir)
	if err != nil {
		return DirListing{}, fmt.Errorf("не удалось открыть %s: %w", dir, humanFS(err))
	}
	out := DirListing{Path: dir, Parent: path.Dir(dir), Home: home}
	for _, fi := range infos {
		e := FileEntry{Name: fi.Name(), Path: path.Join(dir, fi.Name()), Size: fi.Size(), IsDir: fi.IsDir(), Perms: fi.Mode().Perm().String(), ModTime: fi.ModTime()}
		if fi.Mode()&os.ModeSymlink != 0 {
			e.IsLink = true
			if st, err := c.Stat(e.Path); err == nil {
				e.IsDir = st.IsDir()
				e.Size = st.Size()
			}
		}
		out.Entries = append(out.Entries, e)
	}
	sort.SliceStable(out.Entries, func(i, j int) bool {
		if out.Entries[i].IsDir != out.Entries[j].IsDir {
			return out.Entries[i].IsDir
		}
		return strings.ToLower(out.Entries[i].Name) < strings.ToLower(out.Entries[j].Name)
	})
	return out, nil
}

// ReadFile returns up to 512 KB of a file for the viewer.
func (a *App) ReadFile(id, p string) (FileContent, error) {
	c, _, err := a.sftpFor(id)
	if err != nil {
		return FileContent{}, err
	}
	p = cleanRemote(p)
	st, err := c.Stat(p)
	if err != nil {
		return FileContent{}, humanFS(err)
	}
	if st.IsDir() {
		return FileContent{}, errors.New("это папка")
	}
	f, err := c.Open(p)
	if err != nil {
		return FileContent{}, humanFS(err)
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, maxTextFile+1))
	if err != nil {
		return FileContent{}, humanFS(err)
	}
	fc := FileContent{Path: p, Size: st.Size(), Perms: st.Mode().Perm().String()}
	if len(buf) > maxTextFile {
		fc.Truncated = true
		buf = buf[:maxTextFile]
	}
	head := buf
	if len(head) > 8192 {
		head = head[:8192]
	}
	if bytes.IndexByte(head, 0) >= 0 || !utf8.Valid(buf) {
		fc.Binary = true
		return fc, nil
	}
	fc.Text = string(buf)
	return fc, nil
}

// WriteFile replaces a text file atomically (temp file + rename), keeping its mode.
func (a *App) WriteFile(id, p, text string) error {
	c, s, err := a.sftpFor(id)
	if err != nil {
		return err
	}
	p = cleanRemote(p)
	mode := os.FileMode(0o644)
	if st, err := c.Stat(p); err == nil {
		if st.IsDir() {
			return errors.New("это папка")
		}
		mode = st.Mode().Perm()
	}
	tmp := p + ".bastion-tmp"
	f, err := c.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return humanFS(err)
	}
	if _, err := f.Write([]byte(text)); err != nil {
		f.Close()
		_ = c.Remove(tmp)
		return humanFS(err)
	}
	if err := f.Close(); err != nil {
		_ = c.Remove(tmp)
		return humanFS(err)
	}
	_ = c.Chmod(tmp, mode)
	if err := c.PosixRename(tmp, p); err != nil {
		// Servers without posix-rename: fall back to remove + rename.
		_ = c.Remove(p)
		if err2 := c.Rename(tmp, p); err2 != nil {
			_ = c.Remove(tmp)
			return humanFS(err2)
		}
	}
	a.fileJournal(s, "запись файла "+p)
	return nil
}

// MakeDir creates a directory.
func (a *App) MakeDir(id, p string) error {
	c, s, err := a.sftpFor(id)
	if err != nil {
		return err
	}
	if err := c.Mkdir(cleanRemote(p)); err != nil {
		return humanFS(err)
	}
	a.fileJournal(s, "создана папка "+cleanRemote(p))
	return nil
}

// RenamePath renames or moves a file or directory.
func (a *App) RenamePath(id, from, to string) error {
	c, s, err := a.sftpFor(id)
	if err != nil {
		return err
	}
	from, to = cleanRemote(from), cleanRemote(to)
	if err := c.PosixRename(from, to); err != nil {
		if err2 := c.Rename(from, to); err2 != nil {
			return humanFS(err2)
		}
	}
	a.fileJournal(s, "переименовано "+from+" → "+to)
	return nil
}

// DeletePath removes a file, or a directory (recursively when asked).
func (a *App) DeletePath(id, p string, recursive bool) error {
	c, s, err := a.sftpFor(id)
	if err != nil {
		return err
	}
	p = cleanRemote(p)
	if p == "/" || p == "" {
		return errors.New("корень удалять нельзя")
	}
	st, err := c.Lstat(p)
	if err != nil {
		return humanFS(err)
	}
	if st.IsDir() && st.Mode()&os.ModeSymlink == 0 {
		if recursive {
			if err := c.RemoveAll(p); err != nil {
				return humanFS(err)
			}
		} else if err := c.RemoveDirectory(p); err != nil {
			return fmt.Errorf("папка не пуста или недоступна: %w", humanFS(err))
		}
	} else if err := c.Remove(p); err != nil {
		return humanFS(err)
	}
	a.fileJournal(s, "удалено "+p)
	return nil
}

// DownloadFile copies a remote file to the local disk. With an empty local
// path a native "save as" dialog asks where. Returns the local path ("" if cancelled).
func (a *App) DownloadFile(id, remote, local string) (string, error) {
	c, s, err := a.sftpFor(id)
	if err != nil {
		return "", err
	}
	remote = cleanRemote(remote)
	st, err := c.Stat(remote)
	if err != nil {
		return "", humanFS(err)
	}
	if st.IsDir() {
		return "", errors.New("скачать можно только файл")
	}
	if local == "" {
		local, err = runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: "Сохранить " + path.Base(remote), DefaultFilename: path.Base(remote)})
		if err != nil {
			return "", err
		}
		if local == "" {
			return "", nil
		}
	}
	src, err := c.Open(remote)
	if err != nil {
		return "", humanFS(err)
	}
	defer src.Close()
	dst, err := os.OpenFile(local, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	defer dst.Close()
	ev := TransferEvent{ServerID: s.server.ID, Kind: "download", Path: remote, Total: st.Size()}
	if err := a.copyWithProgress(context.Background(), dst, src, &ev); err != nil {
		return "", err
	}
	a.fileJournal(s, fmt.Sprintf("скачан %s (%d байт) → %s", remote, st.Size(), filepath.Base(local)))
	return local, nil
}

// UploadFile copies a local file into a remote directory. With an empty local
// path a native "open" dialog asks which. Returns the remote path ("" if cancelled).
func (a *App) UploadFile(id, remoteDir, local string) (string, error) {
	c, s, err := a.sftpFor(id)
	if err != nil {
		return "", err
	}
	if local == "" {
		local, err = runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: "Загрузить файл на " + s.server.Name})
		if err != nil {
			return "", err
		}
		if local == "" {
			return "", nil
		}
	}
	src, err := os.Open(local)
	if err != nil {
		return "", err
	}
	defer src.Close()
	lst, err := src.Stat()
	if err != nil {
		return "", err
	}
	if lst.IsDir() {
		return "", errors.New("загрузить можно только файл")
	}
	remote := path.Join(cleanRemote(remoteDir), filepath.Base(local))
	dst, err := c.OpenFile(remote, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return "", humanFS(err)
	}
	defer dst.Close()
	ev := TransferEvent{ServerID: s.server.ID, Kind: "upload", Path: remote, Total: lst.Size()}
	if err := a.copyWithProgress(context.Background(), dst, src, &ev); err != nil {
		return "", err
	}
	_ = c.Chmod(remote, lst.Mode().Perm())
	a.fileJournal(s, fmt.Sprintf("загружен %s (%d байт)", remote, lst.Size()))
	return remote, nil
}

// copyWithProgress streams src → dst and emits "sftp:progress" roughly every 256 KB.
func (a *App) copyWithProgress(ctx context.Context, dst io.Writer, src io.Reader, ev *TransferEvent) error {
	buf := make([]byte, 64*1024)
	var sinceEmit int64
	a.emit("sftp:progress", *ev)
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n, rerr := src.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				ev.Error, ev.Finished = werr.Error(), true
				a.emit("sftp:progress", *ev)
				return werr
			}
			ev.Done += int64(n)
			sinceEmit += int64(n)
			if sinceEmit >= 256*1024 {
				sinceEmit = 0
				a.emit("sftp:progress", *ev)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			ev.Error, ev.Finished = rerr.Error(), true
			a.emit("sftp:progress", *ev)
			return rerr
		}
	}
	ev.Finished = true
	a.emit("sftp:progress", *ev)
	return nil
}

func (a *App) fileJournal(s *session, detail string) {
	a.mu.Lock()
	sv, rt := s.server, s.route
	a.mu.Unlock()
	_ = a.journal.Append(journal.Entry{Server: sv.Name, ServerID: sv.ID, Event: "file", Detail: detail, Route: rt.String()})
}

// humanFS turns sftp status errors into plain words.
func humanFS(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), "no such file"):
		return errors.New("такого файла или папки нет")
	case errors.Is(err, os.ErrPermission) || strings.Contains(err.Error(), "permission denied"):
		return errors.New("нет прав: сервер не разрешает это пользователю сессии")
	}
	return err
}
