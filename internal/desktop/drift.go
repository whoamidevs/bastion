package desktop

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"bastion/internal/sshx"
)

// Config watch: Bastion remembers the files that decide who can get in and
// what runs as root (SSH settings, keys, sudo, cron, users, services). After
// every change made through Bastion the copy is refreshed; any other change
// shows up as a warning with a diff on the next connect.
//
// The copies live in the Bastion config dir (0600). They are configuration
// files, but a crontab can contain a token — they never leave this computer.

// watchedGlobs are expanded by the server's shell.
const watchedGlobs = `/etc/ssh/sshd_config /etc/ssh/sshd_config.d/* /root/.ssh/authorized_keys /root/.ssh/authorized_keys2 /home/*/.ssh/authorized_keys /home/*/.ssh/authorized_keys2 /etc/sudoers /etc/sudoers.d/* /etc/crontab /etc/cron.d/* /var/spool/cron/crontabs/* /var/spool/cron/* /etc/passwd /etc/ld.so.preload /etc/pam.d/sshd /etc/systemd/system/*.service /etc/systemd/system/*.timer`

const maxWatchedSize = 256 * 1024

type baseFile struct {
	SHA  string `json:"sha"`
	Text string `json:"text,omitempty"`
	Big  bool   `json:"big,omitempty"` // too large or binary: only the hash is kept
}

type baseline struct {
	TakenAt time.Time           `json:"taken_at"`
	Files   map[string]baseFile `json:"files"`
}

// DriftChange is one watched file that differs from Bastion's copy.
type DriftChange struct {
	Path  string `json:"path"`
	Title string `json:"title"`
	Kind  string `json:"kind"` // changed | added | removed
	Diff  string `json:"diff,omitempty"`
	Note  string `json:"note,omitempty"`
}

// DriftView is the result of a config watch check.
type DriftView struct {
	BaselineAt time.Time     `json:"baseline_at"`
	Fresh      bool          `json:"fresh"` // no copy existed: it was just taken
	Watched    int           `json:"watched"`
	Changes    []DriftChange `json:"changes"`
	At         time.Time     `json:"at"`
}

// DriftEvent is "server:drift".
type DriftEvent struct {
	ID    string   `json:"id"`
	Paths []string `json:"paths"`
}

func (a *App) baselinePath(id string) string { return a.stateFile("baselines", id+".json") }

func (a *App) loadBaseline(id string) (*baseline, error) {
	b, err := os.ReadFile(a.baselinePath(id))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var bl baseline
	if err := json.Unmarshal(b, &bl); err != nil {
		return nil, err
	}
	if bl.Files == nil {
		bl.Files = map[string]baseFile{}
	}
	return &bl, nil
}

func (a *App) saveBaseline(id string, bl *baseline) error {
	b, err := json.Marshal(bl)
	if err != nil {
		return err
	}
	return writeFileAtomic(a.baselinePath(id), b)
}

// remoteHashes returns path → sha256 of every watched file that exists.
func (a *App) remoteHashes(id string) (map[string]string, error) {
	script := "sec hashes\nfor f in " + watchedGlobs + "; do [ -f \"$f\" ] && [ ! -L \"$f\" ] || continue; sha256sum \"$f\" 2>/dev/null; done\n"
	secs, err := a.probe(id, script, 60*time.Second)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, ln := range nonEmptyLines(secs["hashes"]) {
		sum, p, ok := strings.Cut(ln, "  ")
		if !ok || strings.HasPrefix(sum, "\\") || len(sum) != 64 {
			continue
		}
		out[p] = sum
	}
	if len(out) == 0 {
		return nil, errors.New("не удалось прочитать файлы настроек (нужны права root или sudo)")
	}
	return out, nil
}

// remoteContents fetches the given files (base64, size-capped).
func (a *App) remoteContents(id string, paths []string, hashes map[string]string) (map[string]baseFile, error) {
	out := map[string]baseFile{}
	if len(paths) == 0 {
		return out, nil
	}
	var b strings.Builder
	b.WriteString("sec files\nfor f in")
	for _, p := range paths {
		b.WriteString(" " + sshx.ShellQuote(p))
	}
	fmt.Fprintf(&b, "; do [ -f \"$f\" ] || continue; s=$(wc -c < \"$f\"); if [ \"$s\" -le %d ]; then printf '@@f %%s\\n' \"$f\"; base64 < \"$f\"; else printf '@@big %%s\\n' \"$f\"; fi; done\n", maxWatchedSize)
	secs, err := a.probe(id, b.String(), 90*time.Second)
	if err != nil {
		return nil, err
	}
	cur := ""
	var buf strings.Builder
	flush := func() {
		if cur == "" {
			return
		}
		data, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(buf.String(), "\n", ""))
		bf := baseFile{SHA: hashes[cur]}
		const emptySHA = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
		if err != nil || !utf8.Valid(data) || (len(data) == 0 && bf.SHA != "" && bf.SHA != emptySHA) {
			bf.Big = true // unreadable: keep only the hash rather than a wrong empty copy
		} else {
			bf.Text = string(data)
		}
		out[cur] = bf
		buf.Reset()
	}
	for _, ln := range strings.Split(secs["files"], "\n") {
		switch {
		case strings.HasPrefix(ln, "@@f "):
			flush()
			cur = strings.TrimPrefix(ln, "@@f ")
		case strings.HasPrefix(ln, "@@big "):
			flush()
			cur = ""
			p := strings.TrimPrefix(ln, "@@big ")
			out[p] = baseFile{SHA: hashes[p], Big: true}
		default:
			buf.WriteString(ln)
		}
	}
	flush()
	return out, nil
}

// takeBaseline stores the current state of every watched file.
func (a *App) takeBaseline(id string, hashes map[string]string) (*baseline, error) {
	paths := make([]string, 0, len(hashes))
	for p := range hashes {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	files, err := a.remoteContents(id, paths, hashes)
	if err != nil {
		return nil, err
	}
	for p, h := range hashes {
		if _, ok := files[p]; !ok {
			files[p] = baseFile{SHA: h, Big: true}
		}
	}
	bl := &baseline{TakenAt: time.Now(), Files: files}
	return bl, a.saveBaseline(id, bl)
}

// ConfigWatch compares the server's important files with Bastion's copy.
func (a *App) ConfigWatch(id string) (DriftView, error) {
	a.baseMu.Lock()
	defer a.baseMu.Unlock()
	hashes, err := a.remoteHashes(id)
	if err != nil {
		return DriftView{}, err
	}
	v := DriftView{Changes: []DriftChange{}, Watched: len(hashes), At: time.Now()}
	bl, err := a.loadBaseline(id)
	if err != nil {
		return v, err
	}
	if bl == nil {
		bl, err = a.takeBaseline(id, hashes)
		if err != nil {
			return v, err
		}
		v.Fresh, v.BaselineAt = true, bl.TakenAt
		a.setDrift(id, nil)
		return v, nil
	}
	v.BaselineAt = bl.TakenAt
	var changed []string
	for p, h := range hashes {
		if old, ok := bl.Files[p]; !ok || old.SHA != h {
			changed = append(changed, p)
		}
	}
	sort.Strings(changed)
	cur, err := a.remoteContents(id, changed, hashes)
	if err != nil {
		return v, err
	}
	for _, p := range changed {
		old, existed := bl.Files[p]
		now := cur[p]
		ch := DriftChange{Path: p, Title: watchedTitle(p), Kind: "changed", Note: watchedNote(p)}
		if !existed {
			ch.Kind = "added"
		}
		switch {
		case now.Big || old.Big:
			ch.Diff = ""
			if ch.Note == "" {
				ch.Note = "Файл большой или не текстовый — показать разницу нельзя, изменилось содержимое."
			}
		case existed:
			ch.Diff = unifiedDiff(old.Text, now.Text, "было "+p, "стало "+p)
		default:
			ch.Diff = unifiedDiff("", now.Text, "/dev/null", p)
		}
		v.Changes = append(v.Changes, ch)
	}
	var removed []string
	for p := range bl.Files {
		if _, ok := hashes[p]; !ok {
			removed = append(removed, p)
		}
	}
	sort.Strings(removed)
	for _, p := range removed {
		old := bl.Files[p]
		ch := DriftChange{Path: p, Title: watchedTitle(p), Kind: "removed", Note: watchedNote(p)}
		if !old.Big {
			ch.Diff = unifiedDiff(old.Text, "", p, "/dev/null")
		}
		v.Changes = append(v.Changes, ch)
	}
	paths := make([]string, 0, len(v.Changes))
	for _, c := range v.Changes {
		paths = append(paths, c.Path)
	}
	a.setDrift(id, paths)
	return v, nil
}

// setDrift stores the drifted paths on the session, journals new ones and
// tells the UI.
func (a *App) setDrift(id string, paths []string) {
	a.mu.Lock()
	s := a.sess(id)
	if s == nil {
		a.mu.Unlock()
		return
	}
	prev := map[string]bool{}
	for _, p := range s.drift {
		prev[p] = true
	}
	var fresh []string
	for _, p := range paths {
		if !prev[p] {
			fresh = append(fresh, p)
		}
	}
	s.drift = paths
	a.mu.Unlock()
	if len(fresh) > 0 {
		a.journalFor(id, "drift", "изменено не через Bastion Terminal: "+strings.Join(fresh, ", "))
	}
	if paths == nil {
		paths = []string{}
	}
	a.emit("server:drift", DriftEvent{ID: id, Paths: paths})
}

// DriftPaths returns the last known drifted paths (for the overview banner).
func (a *App) DriftPaths(id string) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.sess(id); s != nil && s.drift != nil {
		return append([]string{}, s.drift...)
	}
	return []string{}
}

// AcceptChanges takes the current state of the given files (all drifted files
// when paths is empty) as the new reference.
func (a *App) AcceptChanges(id string, paths []string) error {
	if len(paths) == 0 {
		paths = a.DriftPaths(id)
	}
	if err := a.rebaseline(id, paths); err != nil {
		return err
	}
	a.journalFor(id, "drift-accept", "приняты изменения: "+strings.Join(paths, ", "))
	left := []string{}
	acc := map[string]bool{}
	for _, p := range paths {
		acc[p] = true
	}
	for _, p := range a.DriftPaths(id) {
		if !acc[p] {
			left = append(left, p)
		}
	}
	a.setDrift(id, left)
	return nil
}

// rebaseline refreshes Bastion's copy of the given files.
func (a *App) rebaseline(id string, paths []string) error {
	a.baseMu.Lock()
	defer a.baseMu.Unlock()
	bl, err := a.loadBaseline(id)
	if err != nil || bl == nil {
		return err // no copy yet: the next check takes a full one
	}
	hashes, err := a.remoteHashes(id)
	if err != nil {
		return err
	}
	cur, err := a.remoteContents(id, paths, hashes)
	if err != nil {
		return err
	}
	for _, p := range paths {
		if _, ok := hashes[p]; !ok {
			delete(bl.Files, p)
			continue
		}
		if f, ok := cur[p]; ok {
			bl.Files[p] = f
		} else {
			bl.Files[p] = baseFile{SHA: hashes[p], Big: true}
		}
	}
	return a.saveBaseline(id, bl)
}

// rebaselinePaths is rebaseline for changes Bastion itself just made (file
// editor, key removal); errors are not interesting to anyone.
func (a *App) rebaselinePaths(id string, paths []string) { _ = a.rebaseline(id, paths) }

// rebaselineAfterRun refreshes the copy after a playbook changed the server,
// except files that had already been changed by someone else before the run:
// those keep warning until the user accepts them.
func (a *App) rebaselineAfterRun(id string) {
	a.baseMu.Lock()
	bl, err := a.loadBaseline(id)
	a.baseMu.Unlock()
	if err != nil || bl == nil {
		return
	}
	hashes, err := a.remoteHashes(id)
	if err != nil {
		return
	}
	keep := map[string]bool{}
	for _, p := range a.DriftPaths(id) {
		keep[p] = true
	}
	var paths []string
	for p, h := range hashes {
		if old, ok := bl.Files[p]; (!ok || old.SHA != h) && !keep[p] {
			paths = append(paths, p)
		}
	}
	for p := range bl.Files {
		if _, ok := hashes[p]; !ok && !keep[p] {
			paths = append(paths, p)
		}
	}
	if len(paths) > 0 {
		_ = a.rebaseline(id, paths)
	}
}

// checkDriftQuietly runs after connect: it only reports, never fails loudly.
func (a *App) checkDriftQuietly(id string) {
	time.Sleep(3 * time.Second)
	if _, err := a.client(id); err != nil {
		return
	}
	_, _ = a.ConfigWatch(id)
}

func watchedTitle(p string) string {
	switch {
	case strings.HasPrefix(p, "/etc/ssh/"):
		return "Настройки SSH"
	case strings.Contains(p, "authorized_keys"):
		u := "root"
		if strings.HasPrefix(p, "/home/") {
			u = strings.SplitN(strings.TrimPrefix(p, "/home/"), "/", 2)[0]
		}
		return "Ключи входа пользователя " + u
	case strings.HasPrefix(p, "/etc/sudoers"):
		return "Права администратора (sudo)"
	case strings.HasPrefix(p, "/var/spool/cron"):
		return "Задачи по расписанию пользователя " + path.Base(p)
	case strings.Contains(p, "cron"):
		return "Задачи по расписанию"
	case p == "/etc/passwd":
		return "Список пользователей"
	case p == "/etc/ld.so.preload":
		return "Библиотеки, которые подгружаются во все программы"
	case strings.HasPrefix(p, "/etc/pam.d/"):
		return "Проверка входа (PAM) для SSH"
	case strings.HasPrefix(p, "/etc/systemd/"):
		return "Служба " + path.Base(p)
	}
	return p
}

func watchedNote(p string) string {
	switch {
	case p == "/etc/ld.so.preload":
		return "Этот файл почти никогда не нужен. Его использует вредоносное ПО, чтобы прятаться от администратора — проверьте, кто его создал."
	case strings.Contains(p, "authorized_keys"):
		return "Ключи входа решают, кто может зайти на сервер. Если вы не добавляли этот ключ, удалите его во вкладке «Пользователи»."
	case strings.HasPrefix(p, "/etc/sudoers"):
		return "Права администратора: кто может выполнять команды от root."
	}
	return ""
}

// isWatched reports whether a remote path is one of the watched files.
func isWatched(p string) bool {
	for _, g := range strings.Fields(watchedGlobs) {
		if ok, _ := path.Match(g, p); ok {
			return true
		}
	}
	return false
}

// touchWatched refreshes the copy for files Bastion's file manager changed.
func (a *App) touchWatched(id string, paths ...string) {
	var w []string
	for _, p := range paths {
		if isWatched(p) {
			w = append(w, p)
		}
	}
	if len(w) > 0 {
		go a.rebaselinePaths(id, w)
	}
}
