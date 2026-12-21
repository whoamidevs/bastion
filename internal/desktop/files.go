package desktop

import (
	"strconv"

	"bastion/internal/sshx"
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
	Owner   string    `json:"owner"`
	Group   string    `json:"group"`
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
	// Files and Index describe a batch (folder or several files): the event
	// is for file Index of Files; Done and Total count bytes of the whole batch.
	Files int `json:"files,omitempty"`
	Index int `json:"index,omitempty"`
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
	c, err := sftp.NewClient(ssh, sftp.UseConcurrentReads(true), sftp.UseConcurrentWrites(true), sftp.MaxPacket(32*1024))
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
// Over Tor every round trip costs up to a second, so the listing is fetched
// with ONE exec command (GNU find -printf, NUL-separated) and only falls back
// to SFTP ReadDir where find is missing. Symlink targets come from the same
// command (%Y), never from per-entry Stat calls.
func (a *App) ListDir(id, dir string) (DirListing, error) {
	a.mu.Lock()
	s := a.sess(id)
	if s == nil || s.client == nil {
		a.mu.Unlock()
		return DirListing{}, errors.New("сервер не подключён")
	}
	c, home := s.client, s.home
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if home == "" {
		home = a.remoteHome(ctx, s, c)
	}
	dir = cleanRemote(dir)
	if dir == "" {
		dir = home
	}
	out := DirListing{Path: dir, Parent: path.Dir(dir), Home: home}
	entries, err := listViaFind(ctx, c, dir)
	if err != nil {
		entries, err = a.listViaSFTP(id, dir)
		if err != nil {
			return DirListing{}, err
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	out.Entries = entries
	return out, nil
}

// remoteHome returns (and caches) the login user's home directory.
func (a *App) remoteHome(ctx context.Context, s *session, c *sshx.Client) string {
	a.mu.Lock()
	home := s.home
	a.mu.Unlock()
	if home != "" {
		return home
	}
	if r, err := c.Run(ctx, "printf %s \"$HOME\""); err == nil && strings.HasPrefix(strings.TrimSpace(r.Stdout), "/") {
		home = strings.TrimSpace(r.Stdout)
	} else {
		home = "/"
	}
	a.mu.Lock()
	s.home = home
	a.mu.Unlock()
	return home
}

// errFindUnavailable means the exec path cannot be used on this server.
var errFindUnavailable = errors.New("find -printf unavailable")

// listViaFind returns the entries of dir in one round trip.
func listViaFind(ctx context.Context, c *sshx.Client, dir string) ([]FileEntry, error) {
	// %y type, %Y type after following links, %s size, %T@ mtime, %m perms octal, %u owner, %g group, %f name
	cmd := "find -H " + sshx.ShellQuote(dir) + " -mindepth 1 -maxdepth 1 -printf '%y\\t%Y\\t%s\\t%T@\\t%m\\t%u\\t%g\\t%f\\0' 2>&1"
	r, err := c.Run(ctx, cmd)
	if err != nil {
		return nil, err
	}
	if r.Code != 0 && !strings.Contains(r.Stdout, "\x00") {
		msg := strings.TrimSpace(r.Stdout + r.Stderr)
		switch {
		case strings.Contains(msg, "Permission denied"):
			return nil, errors.New("нет прав: сервер не разрешает читать эту папку")
		case strings.Contains(msg, "No such file"):
			return nil, errors.New("такой папки нет")
		case strings.Contains(msg, "Not a directory"):
			return nil, errors.New("это файл, а не папка")
		}
		return nil, errFindUnavailable
	}
	out := []FileEntry{} // never nil: the UI expects an array even for an empty folder
	for _, rec := range strings.Split(r.Stdout, "\x00") {
		f := strings.SplitN(rec, "\t", 8)
		if len(f) != 8 {
			continue
		}
		e := FileEntry{Name: f[7], Path: path.Join(dir, f[7]), Owner: f[5], Group: f[6]}
		e.Size, _ = strconv.ParseInt(f[2], 10, 64)
		if sec, err := strconv.ParseFloat(f[3], 64); err == nil {
			e.ModTime = time.Unix(int64(sec), 0)
		}
		perm, _ := strconv.ParseUint(f[4], 8, 32)
		e.IsLink = f[0] == "l"
		e.IsDir = f[0] == "d" || (e.IsLink && f[1] == "d")
		e.Perms = permString(f[0], os.FileMode(perm))
		out = append(out, e)
	}
	return out, nil
}

// listViaSFTP is the portable fallback (several round trips, no symlink resolution).
func (a *App) listViaSFTP(id, dir string) ([]FileEntry, error) {
	c, _, err := a.sftpFor(id)
	if err != nil {
		return nil, err
	}
	infos, err := c.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("не удалось открыть %s: %w", dir, humanFS(err))
	}
	out := []FileEntry{}
	for _, fi := range infos {
		e := FileEntry{Name: fi.Name(), Path: path.Join(dir, fi.Name()), Size: fi.Size(), IsDir: fi.IsDir(), Perms: fi.Mode().String(), ModTime: fi.ModTime()}
		e.IsLink = fi.Mode()&os.ModeSymlink != 0
		if st, ok := fi.Sys().(*sftp.FileStat); ok {
			e.Owner, e.Group = strconv.Itoa(int(st.UID)), strconv.Itoa(int(st.GID))
		}
		out = append(out, e)
	}
	return out, nil
}

// permString renders "drwxr-xr-x" from a find type letter and octal mode bits.
func permString(kind string, perm os.FileMode) string {
	t := "-"
	switch kind {
	case "d":
		t = "d"
	case "l":
		t = "l"
	case "s":
		t = "s"
	case "p":
		t = "p"
	case "c":
		t = "c"
	case "b":
		t = "b"
	}
	return t + perm.Perm().String()[1:]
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
	defer a.touchWatched(id, cleanRemote(p))
	c, s, err := a.sftpFor(id)
	if err != nil {
		return err
	}
	p = cleanRemote(p)
	// A link (sites-enabled/x → sites-available/x) is edited where it points:
	// renaming the temp file over the link itself would turn it into a copy.
	p = resolveRemoteLink(c, p)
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
		// Servers without posix-rename: fall back to remove + rename. Once the
		// old file is gone the temp copy is the only one left, so it is never
		// deleted here — the error says where it is.
		if err := c.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			_ = c.Remove(tmp)
			return humanFS(err)
		}
		if err2 := c.Rename(tmp, p); err2 != nil {
			return fmt.Errorf("не удалось заменить файл, новое содержимое лежит в %s: %w", tmp, humanFS(err2))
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
	defer a.touchWatched(id, cleanRemote(from), cleanRemote(to))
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
	defer a.touchWatched(id, cleanRemote(p))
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
		local, err = runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: "Сохранить " + path.Base(remote), DefaultFilename: localName(path.Base(remote))})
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
	if mode, ok := uploadMode(local); ok {
		_ = c.Chmod(remote, mode)
	}
	a.fileJournal(s, fmt.Sprintf("загружен %s (%d байт)", remote, lst.Size()))
	return remote, nil
}

// copyWithProgress streams src → dst and emits "sftp:progress" about ten times a second.
func (a *App) copyWithProgress(ctx context.Context, dst io.Writer, src io.Reader, ev *TransferEvent) error {
	if err := a.copyChunks(ctx, dst, src, ev); err != nil {
		return err
	}
	ev.Finished = true
	a.emit("sftp:progress", *ev)
	return nil
}

// progressEvery keeps a fast transfer from flooding the window with updates:
// on Windows each one waits for the thread that also draws the window.
const progressEvery = 100 * time.Millisecond

// copyChunks is copyWithProgress without the final "finished" event, for batches.
//
// The copying itself is left to pkg/sftp, which keeps many requests on the way
// at once. A loop of "read a piece, write it, wait for the answer" moves one
// packet per round trip: about 1 MB/s to a server 30 ms away, however fast the
// line is.
func (a *App) copyChunks(ctx context.Context, dst io.Writer, src io.Reader, ev *TransferEvent) error {
	a.emit("sftp:progress", *ev)
	m := &meter{ctx: ctx, ev: ev, emit: func() { a.emit("sftp:progress", *ev) }}
	var err error
	if to, ok := dst.(*sftp.File); ok {
		m.r = src
		if f, ok := src.(interface{ Stat() (os.FileInfo, error) }); ok {
			if st, err := f.Stat(); err == nil {
				m.size = st.Size()
			}
		}
		_, err = to.ReadFrom(m)
	} else if from, ok := src.(*sftp.File); ok {
		m.w = dst
		_, err = from.WriteTo(m)
	} else {
		m.r = src
		_, err = io.CopyBuffer(dst, struct{ io.Reader }{m}, make([]byte, 64*1024))
	}
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		err = errCancelled
		ev.Error = "передача отменена"
	} else {
		ev.Error = err.Error()
	}
	ev.Finished = true
	a.emit("sftp:progress", *ev)
	return err
}

// meter counts the bytes that pass and reports them now and then. It stands in
// for the local side of a transfer: as the reader of an upload or the writer
// of a download. pkg/sftp calls it from one goroutine, in file order.
type meter struct {
	ctx     context.Context
	r       io.Reader
	w       io.Writer
	size    int64 // of the local file being uploaded; 0 when unknown
	ev      *TransferEvent
	emit    func()
	emitted time.Time
}

// Size tells pkg/sftp how much is coming, so that it sends pieces ahead.
func (m *meter) Size() int64 { return m.size }

func (m *meter) Read(p []byte) (int, error) {
	if m.ctx.Err() != nil {
		return 0, errCancelled
	}
	n, err := m.r.Read(p)
	m.add(n)
	return n, err
}

func (m *meter) Write(p []byte) (int, error) {
	if m.ctx.Err() != nil {
		return 0, errCancelled
	}
	n, err := m.w.Write(p)
	m.add(n)
	return n, err
}

func (m *meter) add(n int) {
	m.ev.Done += int64(n)
	if now := time.Now(); n > 0 && now.Sub(m.emitted) >= progressEvery {
		m.emitted = now
		m.emit()
	}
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

// resolveRemoteLink follows symlinks (up to 16 hops) and returns the path of
// the file they lead to; p itself when it is not a link. ReadLink is used
// rather than RealPath: not every SFTP server resolves links in realpath.
func resolveRemoteLink(c *sftp.Client, p string) string {
	for i := 0; i < 16; i++ {
		lst, err := c.Lstat(p)
		if err != nil || lst.Mode()&os.ModeSymlink == 0 {
			return p
		}
		t, err := c.ReadLink(p)
		if err != nil || t == "" {
			return p
		}
		if !path.IsAbs(t) {
			t = path.Join(path.Dir(p), t)
		}
		p = path.Clean(t)
	}
	return p
}
