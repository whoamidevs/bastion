package desktop

import (
	"cmp"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"bastion/internal/journal"
	"bastion/internal/sshx"
)

// «Очистка сервера» on the Stats tab: junk anywhere on the server (logs, caches,
// leftovers of updates) and, next to it, what the rest of the disk is taken by.
// Images and the build cache have a cleanup of their own on the Docker tab.

//go:embed server_cleanup.sh
var serverCleanupScript string

// junkKinds are the kinds of junk in the order they are cleaned, with the
// journal's wording. Each has a clean_<key> in the script.
var junkKinds = []struct{ key, what string }{
	{"containers", "логи контейнеров"},
	{"journal", "системный журнал"},
	{"oldlogs", "старые логи"},
	{"biglogs", "большие логи"},
	{"packages", "скачанные пакеты"},
	{"caches", "кеши программ"},
	{"crash", "отчёты о сбоях"},
	{"snaps", "старые версии snap"},
	{"unneeded", "ненужные пакеты"},
	{"tmp", "временные файлы"},
}

// JunkDetail is one line about what a kind of junk consists of.
type JunkDetail struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

// JunkItem is one kind of junk.
type JunkItem struct {
	Key     string       `json:"key"`
	Bytes   int64        `json:"bytes"`
	Count   int          `json:"count"`
	Details []JunkDetail `json:"details"` // the largest first
}

// DiskUse is something that takes space and is not junk.
type DiskUse struct {
	Kind  string `json:"kind"` // images | volumes | layers | docker | swap | dir
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
	// The largest images, volumes or containers in it.
	Details []JunkDetail `json:"details"`
}

// ServerJunk is what the scan found.
type ServerJunk struct {
	Busy      bool         `json:"busy"`
	Size      int64        `json:"size"`
	Used      int64        `json:"used"`
	Items     []JunkItem   `json:"items"`
	Docker    int64        `json:"docker"`     // images and cache the Docker tab can delete
	Volumes   []JunkDetail `json:"volumes"`    // volumes no container uses: shown, never deleted
	Held      []JunkDetail `json:"held"`       // deleted files a program keeps open
	Uses      []DiskUse    `json:"uses"`       // the largest first
	NoFolders bool         `json:"no_folders"` // the folders took too long to count
}

// ServerCleanupRequest is what the user ticked.
type ServerCleanupRequest struct {
	Keys     []string `json:"keys"`
	Packages []string `json:"packages"` // the unneeded packages that were shown
}

// ServerCleanupScan looks for junk on the whole server and changes nothing.
func (a *App) ServerCleanupScan(id string) (ServerJunk, error) {
	c, err := a.client(id)
	if err != nil {
		return ServerJunk{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	r, err := c.RunInput(ctx, c.Sudo("sh -s"), []byte(serverCleanupScript+"\nscan\n"))
	if err != nil {
		return ServerJunk{}, err
	}
	if !strings.HasSuffix(strings.TrimSpace(r.Stdout), "@@@ end") {
		return ServerJunk{}, opError("Не удалось посмотреть, что занимает место", r)
	}
	return parseServerJunk(r.Stdout), nil
}

// ServerCleanup deletes the ticked kinds of junk.
func (a *App) ServerCleanup(id string, req ServerCleanupRequest) (CleanupResult, error) {
	calls, what := serverCleanupCalls(req)
	if len(calls) == 0 {
		return CleanupResult{}, errors.New("ничего не выбрано")
	}
	c, err := a.client(id)
	if err != nil {
		return CleanupResult{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	// In a session of its own, like the Docker cleanup: apt must not be killed halfway.
	script := serverCleanupScript + "\nrun() {\nclean_begin\n" + strings.Join(calls, "\n") + "\n}\nrun\nexit 0\n"
	r, err := c.RunInput(ctx, c.Sudo("if command -v setsid >/dev/null 2>&1; then exec setsid -w sh -s; else exec sh -s; fi"), []byte(script))
	entry := journal.Entry{ServerID: id, Event: "cleanup"}
	a.mu.Lock()
	if s := a.sess(id); s != nil {
		entry.Server = s.server.Name
	}
	a.mu.Unlock()
	if err != nil {
		entry.Detail = "очистка сервера: " + what + ": связь прервалась, результат неизвестен"
		_ = a.journal.Append(entry)
		return CleanupResult{}, &sshx.UserError{Msg: "Связь прервалась или сервер долго не отвечает. Очистка продолжается на сервере сама: через несколько минут посчитайте заново.", Raw: err.Error()}
	}
	if r.Code != 0 {
		entry.Detail = "очистка сервера: " + what + ": ошибка: " + strings.TrimSpace(r.Stderr)
		_ = a.journal.Append(entry)
		return CleanupResult{}, cryptError(r)
	}
	res := parseCleanupResult(r.Stdout)
	entry.Detail = fmt.Sprintf("очистка сервера: %s; освобождено %d МБ", what, res.Freed/1_000_000)
	if len(res.Errors) > 0 {
		entry.Detail += "; ошибки: " + strings.Join(res.Errors, "; ")
	}
	_ = a.journal.Append(entry)
	return res, nil
}

var debPackage = regexp.MustCompile(`^[a-z0-9][a-z0-9+.:-]*$`)

func serverCleanupCalls(req ServerCleanupRequest) (calls []string, what string) {
	var parts []string
	for _, k := range junkKinds {
		if !slices.Contains(req.Keys, k.key) {
			continue
		}
		call := "clean_" + k.key
		if k.key == "unneeded" {
			var pkgs []string
			for _, p := range req.Packages {
				if debPackage.MatchString(p) {
					pkgs = append(pkgs, p)
				}
			}
			if len(pkgs) == 0 {
				continue
			}
			call += " " + sshx.ShellQuote(strings.Join(pkgs, " "))
		}
		calls = append(calls, call)
		parts = append(parts, k.what)
	}
	return calls, strings.Join(parts, ", ")
}

func parseServerJunk(out string) ServerJunk {
	v := ServerJunk{Items: []JunkItem{}, Volumes: []JunkDetail{}, Held: []JunkDetail{}, Uses: []DiskUse{}}
	kb := func(s string) int64 {
		n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		return n * 1024
	}
	items := map[string]*JunkItem{}
	var item *JunkItem
	var dockerDisk, dockerKnown, images, spareImages int64
	whole := false
	parts := map[string][]JunkDetail{}
	big := func(x, y JunkDetail) int { return cmp.Compare(y.Bytes, x.Bytes) }
	sec := ""
	for _, ln := range strings.Split(out, "\n") {
		if s, ok := strings.CutPrefix(ln, "@@@ "); ok {
			sec = s
			v.Busy = v.Busy || s == "busy"
			continue
		}
		f := strings.Split(ln, "\t")
		if len(f) < 2 {
			continue
		}
		switch sec {
		case "disk":
			if len(f) == 3 { // size as the user can fill it: used + available
				v.Used = kb(f[1])
				v.Size = v.Used + kb(f[2])
			}
		case "junk":
			if f[0] == "item" && len(f) == 4 {
				item = &JunkItem{Key: f[1], Bytes: kb(f[2]), Details: []JunkDetail{}}
				item.Count, _ = strconv.Atoi(f[3])
				items[item.Key] = item
			} else if f[0] == "det" && len(f) >= 3 && item != nil {
				item.Details = append(item.Details, JunkDetail{Name: f[2], Bytes: kb(f[1])})
			}
		case "docker":
			if len(f) < 3 {
				continue
			}
			size, spare := dockerBytes(f[1]), dockerBytes(f[2])
			dockerKnown += size
			switch f[0] {
			case "Images":
				images = size
			case "Build Cache":
				v.Docker += spare
			case "Containers":
				v.Uses = append(v.Uses, DiskUse{Kind: "layers", Bytes: size})
			case "Local Volumes":
				v.Uses = append(v.Uses, DiskUse{Kind: "volumes", Bytes: size})
			}
		case "parts":
			if len(f) != 4 {
				continue
			}
			d := JunkDetail{Name: f[3], Bytes: dockerBytes(f[2])}
			if f[0] == "image" && f[1] == "0" {
				// Counted image by image, the way the Docker tab does it.
				if d.Bytes >= cleanupWorth {
					spareImages += d.Bytes
				}
			} else if f[1] == "0" && d.Bytes >= cleanupWorth {
				v.Volumes = append(v.Volumes, d)
			} else if d.Bytes >= 50*cleanupWorth {
				parts[f[0]] = append(parts[f[0]], d)
			}
		case "gone":
			if len(f) == 3 {
				v.Held = append(v.Held, JunkDetail{Name: f[2], Bytes: kb(f[0])})
			}
		case "swap":
			v.Uses = append(v.Uses, DiskUse{Kind: "swap", Name: f[1], Bytes: kb(f[0])})
		case "dockerdirs":
			dockerDisk += kb(f[0])
		case "dirs":
			p, n := f[1], kb(f[0])
			switch {
			case p == "/": // printed when every folder has been counted
				whole = true
			case strings.HasPrefix(p, "/var/") || (strings.Count(p, "/") == 1 && p != "/var"):
				v.Uses = append(v.Uses, DiskUse{Kind: "dir", Name: p, Bytes: n})
			}
		}
	}
	v.NoFolders = !whole
	v.Docker += spareImages
	v.Uses = append(v.Uses, DiskUse{Kind: "images", Bytes: images - spareImages})
	for _, k := range junkKinds {
		if it := items[k.key]; it != nil && it.Bytes >= cleanupWorth {
			v.Items = append(v.Items, *it)
		}
	}
	// What lies in Docker's folders beyond what Docker counts, logs aside.
	if it := items["containers"]; it != nil {
		dockerKnown += it.Bytes
	}
	if rest := dockerDisk - dockerKnown; dockerKnown > 0 && rest > 0 {
		v.Uses = append(v.Uses, DiskUse{Kind: "docker", Bytes: rest})
	}
	v.Uses = slices.DeleteFunc(v.Uses, func(u DiskUse) bool { return u.Bytes < 100*cleanupWorth })
	slices.SortStableFunc(v.Uses, func(x, y DiskUse) int { return cmp.Compare(y.Bytes, x.Bytes) })
	v.Uses = v.Uses[:min(10, len(v.Uses))]
	for i, u := range v.Uses {
		d := parts[map[string]string{"images": "image", "volumes": "volume", "layers": "layer"}[u.Kind]]
		slices.SortStableFunc(d, big)
		v.Uses[i].Details = append([]JunkDetail{}, d[:min(5, len(d))]...)
	}
	slices.SortStableFunc(v.Volumes, big)
	slices.SortStableFunc(v.Held, big)
	return v
}
