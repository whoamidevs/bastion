package desktop

// Files tab, part two: operations on several entries at once, folder
// transfers, permissions, archives, search and the "save with backup and
// syntax check" editor path. Simple file-system calls go through SFTP; things
// SFTP cannot do (copy, archives, du, find) run as ONE shell command each,
// which matters over Tor where every round trip is slow.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"gopkg.in/yaml.v3"

	"bastion/internal/sshx"
)

var errCancelled = errors.New("передача отменена")

// opTimeout bounds one shell operation (copy, archive, search…).
const opTimeout = 10 * time.Minute

// runOp runs a shell command for the Files tab and turns a failure into plain words.
func (a *App) runOp(id, cmd string, timeout time.Duration) (sshx.Result, error) {
	c, err := a.client(id)
	if err != nil {
		return sshx.Result{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	r, err := c.Run(ctx, cmd)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return r, errors.New("операция заняла слишком много времени и была остановлена")
		}
		return r, err
	}
	return r, nil
}

// opError explains a failed shell command, keeping the server's own words.
func opError(what string, r sshx.Result) error {
	msg := strings.TrimSpace(r.Stderr)
	if msg == "" {
		msg = strings.TrimSpace(r.Stdout)
	}
	switch {
	case strings.Contains(msg, "Permission denied") || strings.Contains(msg, "Operation not permitted"):
		return fmt.Errorf("%s: нет прав. Технически: %s", what, firstLine(msg))
	case strings.Contains(msg, "No space left"):
		return fmt.Errorf("%s: на сервере закончилось место на диске", what)
	case msg == "":
		return fmt.Errorf("%s: не получилось (код %d)", what, r.Code)
	}
	return fmt.Errorf("%s: %s", what, firstLine(msg))
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func quoteAll(paths []string) string {
	q := make([]string, len(paths))
	for i, p := range paths {
		q[i] = sshx.ShellQuote(p)
	}
	return strings.Join(q, " ")
}

// cleanPaths normalises a selection and refuses the root directory.
func cleanPaths(paths []string) ([]string, error) {
	var out []string
	for _, p := range paths {
		p = cleanRemote(p)
		if p == "" {
			continue
		}
		if p == "/" {
			return nil, errors.New("с корнем файловой системы так делать нельзя")
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, errors.New("ничего не выбрано")
	}
	return out, nil
}

// insideItself reports whether dest is src or lies inside it.
func insideItself(src, dest string) bool {
	return dest == src || strings.HasPrefix(dest, strings.TrimSuffix(src, "/")+"/")
}

// splitExt splits "a.tar.gz" into "a" and ".tar.gz" (double extensions kept together).
func splitExt(name string) (string, string) {
	lower := strings.ToLower(name)
	for _, ext := range []string{".tar.gz", ".tar.bz2", ".tar.xz", ".tar.zst"} {
		if strings.HasSuffix(lower, ext) && len(name) > len(ext) {
			return name[:len(name)-len(ext)], name[len(name)-len(ext):]
		}
	}
	ext := path.Ext(name)
	if ext == name { // ".bashrc"
		return name, ""
	}
	return strings.TrimSuffix(name, ext), ext
}

// freeName returns dir/base, or "base (копия).ext", "base (копия 2).ext"… when taken.
func freeName(exists func(string) bool, dir, base string) string {
	p := path.Join(dir, base)
	if !exists(p) {
		return p
	}
	stem, ext := splitExt(base)
	for i := 1; i < 1000; i++ {
		suffix := " (копия)"
		if i > 1 {
			suffix = fmt.Sprintf(" (копия %d)", i)
		}
		if p = path.Join(dir, stem+suffix+ext); !exists(p) {
			return p
		}
	}
	return path.Join(dir, fmt.Sprintf("%s-%d%s", stem, time.Now().Unix(), ext))
}

func remoteExists(c *sftp.Client) func(string) bool {
	return func(p string) bool {
		_, err := c.Lstat(p)
		return err == nil
	}
}

// ---------------------------------------------------------------------------
// Several entries at once

// DeletePaths removes files and folders (folders with everything inside).
func (a *App) DeletePaths(id string, paths []string) error {
	defer a.touchWatched(id, paths...)
	ps, err := cleanPaths(paths)
	if err != nil {
		return err
	}
	var failed []string
	for _, p := range ps {
		if err := a.DeletePath(id, p, true); err != nil {
			failed = append(failed, path.Base(p)+": "+err.Error())
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("не удалось удалить %d из %d: %s", len(failed), len(ps), strings.Join(failed, "; "))
	}
	return nil
}

// CopyPaths copies entries into destDir. A name that is already taken gets
// " (копия)", so copying into the same folder makes a duplicate.
func (a *App) CopyPaths(id string, paths []string, destDir string) error {
	ps, err := cleanPaths(paths)
	if err != nil {
		return err
	}
	destDir = cleanRemote(destDir)
	c, s, err := a.sftpFor(id)
	if err != nil {
		return err
	}
	var cmds []string
	for _, p := range ps {
		if insideItself(p, destDir) {
			return fmt.Errorf("нельзя скопировать «%s» внутрь самой себя", path.Base(p))
		}
		target := freeName(remoteExists(c), destDir, path.Base(p))
		cmds = append(cmds, "cp -pR "+sshx.ShellQuote(p)+" "+sshx.ShellQuote(target))
	}
	r, err := a.runOp(id, strings.Join(cmds, " && "), opTimeout)
	if err != nil {
		return err
	}
	if r.Code != 0 {
		return opError("копирование", r)
	}
	a.fileJournal(s, fmt.Sprintf("скопировано в %s: %s", destDir, strings.Join(ps, ", ")))
	return nil
}

// MovePaths moves entries into destDir. It never overwrites: a name that is
// already taken in destDir stops the move before anything changes.
func (a *App) MovePaths(id string, paths []string, destDir string) error {
	ps, err := cleanPaths(paths)
	if err != nil {
		return err
	}
	destDir = cleanRemote(destDir)
	c, s, err := a.sftpFor(id)
	if err != nil {
		return err
	}
	type move struct{ from, to string }
	var moves []move
	for _, p := range ps {
		if path.Dir(p) == destDir {
			continue // already there
		}
		if insideItself(p, destDir) {
			return fmt.Errorf("нельзя переместить «%s» внутрь самой себя", path.Base(p))
		}
		to := path.Join(destDir, path.Base(p))
		if remoteExists(c)(to) {
			return fmt.Errorf("в папке %s уже есть «%s» — переименуйте одно из них", destDir, path.Base(p))
		}
		moves = append(moves, move{p, to})
	}
	for _, m := range moves {
		if err := c.PosixRename(m.from, m.to); err != nil {
			// Another disk: SFTP cannot rename across file systems, mv can.
			r, rerr := a.runOp(id, "mv "+sshx.ShellQuote(m.from)+" "+sshx.ShellQuote(m.to), opTimeout)
			if rerr != nil {
				return rerr
			}
			if r.Code != 0 {
				return opError("перемещение «"+path.Base(m.from)+"»", r)
			}
		}
	}
	if len(moves) > 0 {
		a.fileJournal(s, fmt.Sprintf("перемещено в %s: %s", destDir, strings.Join(ps, ", ")))
	}
	return nil
}

var octalMode = regexp.MustCompile(`^[0-7]{3,4}$`)

// ChmodPaths sets permissions. With recursive, folders inside get mode and
// files inside get fileMode (empty fileMode = mode for everything).
func (a *App) ChmodPaths(id string, paths []string, mode, fileMode string, recursive bool) error {
	ps, err := cleanPaths(paths)
	if err != nil {
		return err
	}
	if !octalMode.MatchString(mode) {
		return errors.New("права записываются тремя цифрами от 0 до 7, например 644 или 755")
	}
	if fileMode == "" {
		fileMode = mode
	}
	if !octalMode.MatchString(fileMode) {
		return errors.New("права для файлов записываются тремя цифрами от 0 до 7, например 644")
	}
	_, s, err := a.sftpFor(id)
	if err != nil {
		return err
	}
	var cmd string
	if recursive {
		q := quoteAll(ps)
		cmd = fmt.Sprintf("find %s -type d -exec chmod %s {} + && find %s ! -type d ! -type l -exec chmod %s {} +", q, mode, q, fileMode)
	} else {
		cmd = "chmod " + mode + " " + quoteAll(ps)
	}
	r, err := a.runOp(id, cmd, opTimeout)
	if err != nil {
		return err
	}
	if r.Code != 0 {
		return opError("смена прав", r)
	}
	detail := fmt.Sprintf("права %s: %s", mode, strings.Join(ps, ", "))
	if recursive {
		detail = fmt.Sprintf("права папкам %s, файлам %s (со всем содержимым): %s", mode, fileMode, strings.Join(ps, ", "))
	}
	a.fileJournal(s, detail)
	return nil
}

// CreateFile makes a new empty file; it refuses to touch an existing one.
func (a *App) CreateFile(id, p string) error {
	c, s, err := a.sftpFor(id)
	if err != nil {
		return err
	}
	p = cleanRemote(p)
	f, err := c.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		if remoteExists(c)(p) {
			return errors.New("файл с таким именем уже есть")
		}
		return humanFS(err)
	}
	f.Close()
	a.fileJournal(s, "создан файл "+p)
	return nil
}

// DirSize returns the disk usage of a folder in bytes (du; approximate when
// some subfolders are not readable).
type DirSizeResult struct {
	Bytes   int64 `json:"bytes"`
	Partial bool  `json:"partial"` // some subfolders could not be read
}

func (a *App) DirSize(id, p string) (DirSizeResult, error) {
	p = cleanRemote(p)
	r, err := a.runOp(id, "du -sk "+sshx.ShellQuote(p), 3*time.Minute)
	if err != nil {
		return DirSizeResult{}, err
	}
	// "123<TAB>/path" — the number is the first field of the first line.
	fields := strings.Fields(firstLine(r.Stdout))
	if len(fields) == 0 {
		return DirSizeResult{}, opError("подсчёт размера", r)
	}
	kb, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		return DirSizeResult{}, opError("подсчёт размера", r)
	}
	return DirSizeResult{Bytes: kb * 1024, Partial: r.Code != 0}, nil
}

// ---------------------------------------------------------------------------
// Search

// SearchResult is what SearchFiles found.
type SearchResult struct {
	Entries   []FileEntry `json:"entries"`
	Truncated bool        `json:"truncated"` // more matches than shown
	TimedOut  bool        `json:"timed_out"` // the search was stopped, results are partial
}

const maxSearchResults = 500

// globEscape makes user text safe inside a find -iname pattern.
func globEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(`*?[]\`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// SearchFiles looks for names containing query (case-insensitive) in dir and
// below, on the same disk only (so /proc and network mounts are skipped).
func (a *App) SearchFiles(id, dir, query string) (SearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return SearchResult{}, errors.New("введите часть имени файла")
	}
	dir = cleanRemote(dir)
	c, err := a.client(id)
	if err != nil {
		return SearchResult{}, err
	}
	pattern := sshx.ShellQuote("*" + globEscape(query) + "*")
	// POSIX find only (no -printf), so it works on any server: the type comes
	// from two branches that print "d<TAB>path" or "f<TAB>path".
	cmd := fmt.Sprintf("find %s -xdev -mindepth 1 -iname %s \\( -type d -exec printf 'd\\t%%s\\0' {} + -o -exec printf 'f\\t%%s\\0' {} + \\) 2>/dev/null | head -c 4000000",
		sshx.ShellQuote(dir), pattern)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	r, err := c.Run(ctx, cmd)
	res := SearchResult{Entries: []FileEntry{}}
	if err != nil {
		if !errors.Is(err, context.DeadlineExceeded) {
			return res, err
		}
		res.TimedOut = true
	}
	for _, rec := range strings.Split(r.Stdout, "\x00") {
		kind, p, ok := strings.Cut(rec, "\t")
		if !ok || p == "" {
			continue
		}
		if len(res.Entries) == maxSearchResults {
			res.Truncated = true
			break
		}
		res.Entries = append(res.Entries, FileEntry{Name: path.Base(p), Path: p, IsDir: kind == "d"})
	}
	return res, nil
}

// ---------------------------------------------------------------------------
// Archives

// Compress packs entries of one folder into name.tar.gz next to them.
func (a *App) Compress(id string, paths []string, name string) (string, error) {
	ps, err := cleanPaths(paths)
	if err != nil {
		return "", err
	}
	dir := path.Dir(ps[0])
	names := make([]string, len(ps))
	for i, p := range ps {
		if path.Dir(p) != dir {
			return "", errors.New("в архив можно сложить только файлы из одной папки")
		}
		names[i] = "./" + path.Base(p) // "./" so a name starting with "-" is not an option
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = path.Base(ps[0])
		if len(ps) > 1 {
			name = "архив"
		}
	}
	if strings.Contains(name, "/") {
		return "", errors.New("имя архива не должно содержать «/»")
	}
	if !strings.HasSuffix(strings.ToLower(name), ".tar.gz") {
		name += ".tar.gz"
	}
	c, s, err := a.sftpFor(id)
	if err != nil {
		return "", err
	}
	target := freeName(remoteExists(c), dir, name)
	r, err := a.runOp(id, "tar -czf "+sshx.ShellQuote(target)+" -C "+sshx.ShellQuote(dir)+" "+quoteAll(names), opTimeout)
	if err != nil {
		return "", err
	}
	if r.Code != 0 {
		_ = c.Remove(target)
		return "", opError("архивация", r)
	}
	a.fileJournal(s, "создан архив "+target)
	return target, nil
}

// archiveKind returns "tar" or "zip" for supported archives, "" otherwise.
func archiveKind(name string) string {
	l := strings.ToLower(name)
	for _, ext := range []string{".tar.gz", ".tgz", ".tar.bz2", ".tbz2", ".tar.xz", ".txz", ".tar.zst", ".tar"} {
		if strings.HasSuffix(l, ext) {
			return "tar"
		}
	}
	if strings.HasSuffix(l, ".zip") {
		return "zip"
	}
	return ""
}

// Extract unpacks an archive into a new folder next to it, named after the
// archive, so its contents never mix with (or overwrite) existing files.
func (a *App) Extract(id, archive string) (string, error) {
	archive = cleanRemote(archive)
	kind := archiveKind(path.Base(archive))
	if kind == "" {
		return "", errors.New("это не архив, который умеет распаковывать Bastion Terminal (tar, tar.gz, tgz, tar.bz2, tar.xz, zip)")
	}
	c, s, err := a.sftpFor(id)
	if err != nil {
		return "", err
	}
	stem, _ := splitExt(path.Base(archive))
	if strings.HasSuffix(strings.ToLower(stem), ".tar") {
		stem = stem[:len(stem)-4]
	}
	target := freeName(remoteExists(c), path.Dir(archive), stem)
	qa, qt := sshx.ShellQuote(archive), sshx.ShellQuote(target)
	cmd := "mkdir " + qt + " && tar -xf " + qa + " -C " + qt
	if kind == "zip" {
		cmd = "command -v unzip >/dev/null 2>&1 || exit 127; mkdir " + qt + " && unzip -q " + qa + " -d " + qt
	}
	r, err := a.runOp(id, cmd, opTimeout)
	if err != nil {
		return "", err
	}
	if r.Code == 127 && kind == "zip" {
		return "", errors.New("на сервере нет программы unzip. Поставьте её командой «apt install unzip» во вкладке «Терминал»")
	}
	if r.Code != 0 {
		_, _ = a.runOp(id, "rm -rf "+qt, time.Minute)
		return "", opError("распаковка", r)
	}
	a.fileJournal(s, "распакован "+archive+" → "+target)
	return target, nil
}

// ---------------------------------------------------------------------------
// Transfers of several files and folders

type xferItem struct {
	remote, local string
	size          int64
}

// beginTransfer registers a cancellable transfer for the server. Several may
// run at once (a download while an upload is going); each removes only itself.
func (a *App) beginTransfer(id string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	a.mu.Lock()
	if a.xfers == nil {
		a.xfers = map[string]map[uint64]context.CancelFunc{}
	}
	if a.xfers[id] == nil {
		a.xfers[id] = map[uint64]context.CancelFunc{}
	}
	a.xferSeq++
	n := a.xferSeq
	a.xfers[id][n] = cancel
	a.mu.Unlock()
	return ctx, func() {
		cancel()
		a.mu.Lock()
		delete(a.xfers[id], n)
		if len(a.xfers[id]) == 0 {
			delete(a.xfers, id)
		}
		a.mu.Unlock()
	}
}

// CancelTransfer stops every running upload or download for the server.
func (a *App) CancelTransfer(id string) {
	a.mu.Lock()
	for _, cancel := range a.xfers[id] {
		cancel()
	}
	a.mu.Unlock()
}

func localExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// DownloadPaths copies files and whole folders to a local folder. With an
// empty localDir a native dialog asks where. Existing local files are never
// overwritten: a taken name gets " (копия)". Returns the local folder.
func (a *App) DownloadPaths(id string, paths []string, localDir string) (string, error) {
	ps, err := cleanPaths(paths)
	if err != nil {
		return "", err
	}
	c, s, err := a.sftpFor(id)
	if err != nil {
		return "", err
	}
	if localDir == "" {
		localDir, err = runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Куда сохранить", CanCreateDirectories: true})
		if err != nil {
			return "", err
		}
		if localDir == "" {
			return "", nil
		}
	}
	// Plan first: the total size makes the progress bar honest.
	var items []xferItem
	var dirs []string
	planned := map[string]bool{} // local paths already taken by this download
	skipped := 0
	for _, p := range ps {
		st, err := c.Stat(p)
		if err != nil {
			return "", fmt.Errorf("%s: %w", p, humanFS(err))
		}
		top := freeLocalPlanned(localDir, localName(path.Base(p)), planned)
		planned[fsKey(top)] = true
		if !st.IsDir() {
			items = append(items, xferItem{remote: p, local: top, size: st.Size()})
			continue
		}
		dirs = append(dirs, top)
		w := c.Walk(p)
		for w.Step() {
			if w.Err() != nil {
				skipped++
				continue
			}
			rel := strings.TrimPrefix(strings.TrimPrefix(w.Path(), p), "/")
			if rel == "" {
				continue
			}
			comps := localRel(rel)
			if len(comps) == 0 {
				continue
			}
			fi := w.Stat()
			switch {
			case fi.IsDir():
				// Folders that differ only in case merge into one on
				// Windows/macOS; the files inside are kept apart below.
				dirs = append(dirs, filepath.Join(append([]string{top}, comps...)...))
			case fi.Mode().IsRegular():
				parent := filepath.Join(append([]string{top}, comps[:len(comps)-1]...)...)
				local := filepath.Join(parent, comps[len(comps)-1])
				if planned[fsKey(local)] {
					// "Readme" and "README" in one folder: the second gets " (копия)".
					local = freeLocalPlanned(parent, comps[len(comps)-1], planned)
				}
				planned[fsKey(local)] = true
				items = append(items, xferItem{remote: w.Path(), local: local, size: fi.Size()})
			default:
				skipped++ // links, sockets, devices
			}
		}
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return "", err
		}
	}
	ctx, done := a.beginTransfer(id)
	defer done()
	ev := TransferEvent{ServerID: s.server.ID, Kind: "download", Files: len(items)}
	for _, it := range items {
		ev.Total += it.size
	}
	for i, it := range items {
		ev.Index, ev.Path = i+1, it.remote
		if err := a.downloadOne(ctx, c, it, &ev); err != nil {
			return "", fmt.Errorf("%s: %w", it.remote, err)
		}
	}
	ev.Finished = true
	a.emit("sftp:progress", ev)
	detail := fmt.Sprintf("скачано %d файлов (%d байт) → %s", len(items), ev.Total, localDir)
	if skipped > 0 {
		detail += fmt.Sprintf(", пропущено %d (ссылки или нет доступа)", skipped)
	}
	a.fileJournal(s, detail)
	return localDir, nil
}

// freeLocal is freeName for the local disk.
func freeLocal(dir, base string) string {
	return freeLocalPlanned(dir, base, nil)
}

// freeLocalPlanned is freeLocal that also avoids names this batch has already
// claimed but not yet written.
func freeLocalPlanned(dir, base string, planned map[string]bool) string {
	return filepath.FromSlash(freeName(func(p string) bool {
		lp := filepath.FromSlash(p)
		return planned[fsKey(lp)] || localExists(lp)
	}, filepath.ToSlash(dir), base))
}

func (a *App) downloadOne(ctx context.Context, c *sftp.Client, it xferItem, ev *TransferEvent) error {
	src, err := c.Open(it.remote)
	if err != nil {
		return humanFS(err)
	}
	defer src.Close()
	dst, err := os.OpenFile(it.local, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if err := a.copyChunks(ctx, dst, src, ev); err != nil {
		dst.Close()
		_ = os.Remove(it.local)
		return err
	}
	return dst.Close()
}

// UploadPaths copies local files and folders into remoteDir. With no locals a
// native dialog asks: several files, or one folder when pickDir is set.
// Files with the same name in remoteDir are replaced. Returns how many files went up.
func (a *App) UploadPaths(id, remoteDir string, locals []string, pickDir bool) (int, error) {
	c, s, err := a.sftpFor(id)
	if err != nil {
		return 0, err
	}
	remoteDir = cleanRemote(remoteDir)
	if len(locals) == 0 {
		if pickDir {
			d, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Загрузить папку на " + s.server.Name})
			if err != nil {
				return 0, err
			}
			if d != "" {
				locals = []string{d}
			}
		} else {
			locals, err = runtime.OpenMultipleFilesDialog(a.ctx, runtime.OpenDialogOptions{Title: "Загрузить файлы на " + s.server.Name})
			if err != nil {
				return 0, err
			}
		}
		if len(locals) == 0 {
			return 0, nil
		}
	}
	var items []xferItem
	var dirs []string
	for _, l := range locals {
		st, err := os.Stat(l)
		if err != nil {
			return 0, err
		}
		top := path.Join(remoteDir, filepath.Base(l))
		if !st.IsDir() {
			items = append(items, xferItem{remote: top, local: l, size: st.Size()})
			continue
		}
		err = filepath.WalkDir(l, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil // unreadable: skip
			}
			rel, _ := filepath.Rel(l, p)
			remote := path.Join(top, filepath.ToSlash(rel))
			if d.IsDir() {
				dirs = append(dirs, remote)
				return nil
			}
			if d.Type().IsRegular() {
				if fi, err := d.Info(); err == nil {
					items = append(items, xferItem{remote: remote, local: p, size: fi.Size()})
				}
			}
			return nil
		})
		if err != nil {
			return 0, err
		}
	}
	for _, d := range dirs {
		if err := c.MkdirAll(d); err != nil {
			return 0, fmt.Errorf("%s: %w", d, humanFS(err))
		}
	}
	ctx, done := a.beginTransfer(id)
	defer done()
	ev := TransferEvent{ServerID: s.server.ID, Kind: "upload", Files: len(items)}
	for _, it := range items {
		ev.Total += it.size
	}
	for i, it := range items {
		ev.Index, ev.Path = i+1, it.remote
		if err := a.uploadOne(ctx, c, it, &ev); err != nil {
			return i, fmt.Errorf("%s: %w", it.local, err)
		}
	}
	ev.Finished = true
	a.emit("sftp:progress", ev)
	a.fileJournal(s, fmt.Sprintf("загружено %d файлов (%d байт) в %s", len(items), ev.Total, remoteDir))
	return len(items), nil
}

func (a *App) uploadOne(ctx context.Context, c *sftp.Client, it xferItem, ev *TransferEvent) error {
	src, err := os.Open(it.local)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := c.OpenFile(it.remote, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return humanFS(err)
	}
	if err := a.copyChunks(ctx, dst, src, ev); err != nil {
		dst.Close()
		_ = c.Remove(it.remote)
		return err
	}
	if err := dst.Close(); err != nil {
		return humanFS(err)
	}
	if mode, ok := uploadMode(it.local); ok {
		_ = c.Chmod(it.remote, mode)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Saving configs safely

// SaveResult tells the editor what happened around a save.
type SaveResult struct {
	Backup      string `json:"backup,omitempty"`       // where the previous version was kept
	Check       string `json:"check,omitempty"`        // what was checked, in words
	CheckOK     *bool  `json:"check_ok,omitempty"`     // nil: no check for this file / tool missing
	CheckOutput string `json:"check_output,omitempty"` // the checker's own message
	Restored    bool   `json:"restored,omitempty"`     // the old version was put back automatically
}

// configCheck is how a known config file is validated after saving.
type configCheck struct {
	label string // human name of the check
	cmd   string // remote command; exit 127 = tool missing
	local func(text string) error
	// restore puts the old version back by itself on failure: a broken
	// sudoers file takes sudo away at once.
	restore bool
}

const sbinPath = "PATH=$PATH:/usr/sbin:/sbin:/usr/local/sbin; "

func requireTool(tool, cmd string) string {
	return sbinPath + "command -v " + tool + " >/dev/null 2>&1 || exit 127; " + cmd + " 2>&1"
}

// checkFor picks the syntax check for a file, nil when there is none.
func checkFor(p string) *configCheck {
	q := sshx.ShellQuote(p)
	base := path.Base(p)
	switch {
	case p == "/etc/sudoers" || strings.HasPrefix(p, "/etc/sudoers.d/"):
		return &configCheck{label: "проверка sudo (visudo)", cmd: requireTool("visudo", "visudo -c -f "+q), restore: true}
	case p == "/etc/ssh/sshd_config" || strings.HasPrefix(p, "/etc/ssh/sshd_config.d/"):
		return &configCheck{label: "проверка настроек SSH (sshd -t)", cmd: requireTool("sshd", "sshd -t")}
	case strings.HasPrefix(p, "/etc/nginx/"):
		return &configCheck{label: "проверка nginx (nginx -t)", cmd: requireTool("nginx", "nginx -t")}
	case strings.HasPrefix(p, "/etc/apache2/"):
		return &configCheck{label: "проверка Apache (apache2ctl configtest)", cmd: requireTool("apache2ctl", "apache2ctl configtest")}
	case strings.HasPrefix(p, "/etc/httpd/"):
		return &configCheck{label: "проверка Apache (apachectl configtest)", cmd: requireTool("apachectl", "apachectl configtest")}
	case strings.HasPrefix(p, "/etc/haproxy/"):
		return &configCheck{label: "проверка HAProxy", cmd: requireTool("haproxy", "haproxy -c -f /etc/haproxy/haproxy.cfg")}
	case p == "/etc/fstab":
		return &configCheck{label: "проверка списка дисков (findmnt --verify)", cmd: requireTool("findmnt", "findmnt --verify --tab-file "+q)}
	case base == "Caddyfile":
		return &configCheck{label: "проверка Caddy", cmd: requireTool("caddy", "caddy validate --adapter caddyfile --config "+q)}
	}
	switch strings.ToLower(path.Ext(base)) {
	case ".json":
		return &configCheck{label: "проверка JSON", local: func(t string) error {
			var v any
			return json.Unmarshal([]byte(t), &v)
		}}
	case ".yml", ".yaml":
		return &configCheck{label: "проверка YAML", local: func(t string) error {
			var v any
			return yaml.Unmarshal([]byte(t), &v)
		}}
	}
	return nil
}

// backupName maps /etc/nginx/nginx.conf to "etc__nginx__nginx.conf.20261118-201500".
func backupName(p string, t time.Time) string {
	return strings.ReplaceAll(strings.TrimPrefix(p, "/"), "/", "__") + "." + t.Format("20060102-150405")
}

// SaveFile writes a text file like WriteFile, but first keeps the previous
// version in ~/.bastion-backups on the server, and afterwards checks known
// config files (nginx, sshd, sudoers, JSON, YAML…). Backups live outside the
// config folders on purpose: nginx or sudo would read a copy left next to the
// original as a second config.
func (a *App) SaveFile(id, p, text string) (SaveResult, error) {
	c, s, err := a.sftpFor(id)
	if err != nil {
		return SaveResult{}, err
	}
	p = cleanRemote(p)
	var res SaveResult
	if old, err := readSmall(c, p); err == nil {
		cl, err := a.client(id)
		if err != nil {
			return res, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		home := a.remoteHome(ctx, s, cl)
		cancel()
		dir := path.Join(home, ".bastion-backups")
		if err := c.MkdirAll(dir); err == nil {
			_ = c.Chmod(dir, 0o700)
			b := path.Join(dir, backupName(p, time.Now()))
			if err := writeRemote(c, b, old, 0o600); err == nil {
				res.Backup = b
			}
		}
		if res.Backup == "" {
			return res, errors.New("не получилось сохранить резервную копию в ~/.bastion-backups, файл не изменён")
		}
	}
	if err := a.WriteFile(id, p, text); err != nil {
		return res, err
	}
	chk := checkFor(p)
	if chk == nil {
		return res, nil
	}
	res.Check = chk.label
	ok := true
	if chk.local != nil {
		if err := chk.local(text); err != nil {
			ok, res.CheckOutput = false, err.Error()
		}
	} else {
		r, err := a.runOp(id, chk.cmd, 2*time.Minute)
		switch {
		case err != nil:
			res.Check += " — не получилось запустить"
			res.CheckOutput = err.Error()
			return res, nil
		case r.Code == 127:
			res.Check += " — программы нет на сервере, проверка пропущена"
			return res, nil
		}
		ok = r.Code == 0
		res.CheckOutput = strings.TrimSpace(r.Stdout + r.Stderr)
	}
	res.CheckOK = &ok
	if !ok && chk.restore && res.Backup != "" {
		if err := a.RestoreBackup(id, res.Backup, p); err == nil {
			res.Restored = true
		}
	}
	return res, nil
}

// RestoreBackup puts a backup made by SaveFile back in place.
func (a *App) RestoreBackup(id, backup, p string) error {
	defer a.touchWatched(id, cleanRemote(p))
	c, s, err := a.sftpFor(id)
	if err != nil {
		return err
	}
	backup, p = cleanRemote(backup), cleanRemote(p)
	if !strings.Contains(backup, "/.bastion-backups/") {
		return errors.New("это не резервная копия Bastion Terminal")
	}
	old, err := readSmall(c, backup)
	if err != nil {
		return humanFS(err)
	}
	if err := a.WriteFile(id, p, string(old)); err != nil {
		return err
	}
	a.fileJournal(s, "возвращена прежняя версия "+p+" из "+backup)
	return nil
}

func readSmall(c *sftp.Client, p string) ([]byte, error) {
	f, err := c.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 8*maxTextFile))
	return b, err
}

func writeRemote(c *sftp.Client, p string, data []byte, mode os.FileMode) error {
	f, err := c.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return c.Chmod(p, mode)
}
