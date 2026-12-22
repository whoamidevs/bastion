package desktop

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"bastion/internal/journal"
	"bastion/internal/sshx"
)

// «Очистка места» on the Docker tab: images no container uses, the build cache
// and, the usual culprit, old versions piling up in a registry that runs on the
// server itself. Volumes and containers are never touched.

//go:embed docker_cleanup.sh
var cleanupScript string

// cleanupKeeps are the choices for "how many last versions to keep".
var cleanupKeeps = []int{1, 2, 3, 5, 10}

// cleanupWorth is the size below which something is not worth a line.
const cleanupWorth = 1_000_000

// CleanupImage is one image without containers.
type CleanupImage struct {
	ID      string   `json:"id"`
	Refs    []string `json:"refs"` // every tag it has, empty for none
	Bytes   int64    `json:"bytes"`
	Created string   `json:"created"`
	Hold    string   `json:"hold,omitempty"` // coolify | fresh: better left alone
}

// CleanupRepo is what happens to one repository of a registry.
type CleanupRepo struct {
	Repo     string   `json:"repo"`
	Kept     []string `json:"kept"`     // newest first
	Remove   []string `json:"remove"`   // newest first
	Untagged int      `json:"untagged"` // builds whose tag has moved on
	Bytes    int64    `json:"bytes"`    // freed when only this repository is cleaned
}

// CleanupPlan is the registry's cleanup for one "keep the last N".
type CleanupPlan struct {
	Keep  int           `json:"keep"`
	Repos []CleanupRepo `json:"repos"` // only those with something to delete
}

// CleanupRegistry is a Docker registry running in a container here.
type CleanupRegistry struct {
	Container string        `json:"container"`
	Total     int64         `json:"total"`
	Garbage   int64         `json:"garbage"` // layers nothing refers to any more
	Plans     []CleanupPlan `json:"plans"`
}

// CleanupView is everything that can be deleted.
type CleanupView struct {
	Busy       bool              `json:"busy"` // a cleanup is running there right now
	Images     []CleanupImage    `json:"images"`
	ImagesErr  bool              `json:"images_err"` // Docker could not count them
	Cache      int64             `json:"cache"`
	Registries []CleanupRegistry `json:"registries"`
}

// CleanupRepoPick is one repository to clean with the versions the user saw.
type CleanupRepoPick struct {
	Repo string   `json:"repo"`
	Tags []string `json:"tags"`
}

// CleanupRegistryPick is the choice for one registry. Without repositories
// only the layers nothing refers to are deleted.
type CleanupRegistryPick struct {
	Container string            `json:"container"`
	Repos     []CleanupRepoPick `json:"repos"`
}

// CleanupRequest is what the user ticked.
type CleanupRequest struct {
	Images     []string              `json:"images"` // tags, or the ID of an image without them
	Cache      bool                  `json:"cache"`
	Keep       int                   `json:"keep"`
	Registries []CleanupRegistryPick `json:"registries"`
}

// CleanupResult is what came out of it.
type CleanupResult struct {
	Freed  int64    `json:"freed"`
	Errors []string `json:"errors"`
}

// DockerCleanupScan looks for what can be deleted and changes nothing.
func (a *App) DockerCleanupScan(id string) (CleanupView, error) {
	c, err := a.client(id)
	if err != nil {
		return CleanupView{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	r, err := c.RunInput(ctx, c.Sudo("sh -s"), []byte(cleanupScript+"\nscan\n"))
	if err != nil {
		return CleanupView{}, err
	}
	if !strings.HasSuffix(strings.TrimSpace(r.Stdout), "@@@ end") {
		return CleanupView{}, opError("Не удалось посмотреть, что занимает место в Docker", r)
	}
	return parseCleanup(r.Stdout), nil
}

// DockerCleanup deletes what the user ticked. The server is looked at again
// first: what came into use since then stays.
func (a *App) DockerCleanup(id string, req CleanupRequest) (CleanupResult, error) {
	now, err := a.DockerCleanupScan(id)
	if err != nil {
		return CleanupResult{}, &sshx.UserError{Msg: "Очистка не началась, ничего не удалено: сервер не ответил.", Raw: err.Error()}
	}
	if now.Busy {
		return CleanupResult{}, errors.New("очистка на этом сервере уже идёт. Подождите, пока она закончится")
	}
	calls, what := cleanupCalls(now, req)
	if len(calls) == 0 {
		return CleanupResult{}, errors.New("удалять уже нечего: посчитайте заново")
	}
	c, err := a.client(id)
	if err != nil {
		return CleanupResult{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	// In a session of its own: giving up waiting must not kill it halfway,
	// with the registry stopped.
	r, err := c.RunInput(ctx, c.Sudo("if command -v setsid >/dev/null 2>&1; then exec setsid -w sh -s; else exec sh -s; fi"), []byte(cleanupRun(calls)))
	entry := journal.Entry{ServerID: id, Event: "docker"}
	a.mu.Lock()
	if s := a.sess(id); s != nil {
		entry.Server = s.server.Name
	}
	a.mu.Unlock()
	if err != nil {
		entry.Detail = "очистка: " + what + ": связь прервалась, результат неизвестен"
		_ = a.journal.Append(entry)
		return CleanupResult{}, &sshx.UserError{Msg: "Связь прервалась или сервер долго не отвечает. Очистка продолжается на сервере сама: через несколько минут посчитайте заново.", Raw: err.Error()}
	}
	if r.Code != 0 {
		entry.Detail = "очистка: " + what + ": ошибка: " + strings.TrimSpace(r.Stderr)
		_ = a.journal.Append(entry)
		return CleanupResult{}, cryptError(r)
	}
	res := parseCleanupResult(r.Stdout)
	entry.Detail = fmt.Sprintf("очистка: %s; освобождено %d МБ", what, res.Freed/1_000_000)
	if len(res.Errors) > 0 {
		entry.Detail += "; ошибки: " + strings.Join(res.Errors, "; ")
	}
	_ = a.journal.Append(entry)
	return res, nil
}

// cleanupRun is the whole script: a function, so that the shell has read all of
// it before the first command runs.
func cleanupRun(calls []string) string {
	return cleanupScript + "\nrun() {\nclean_begin\n" + strings.Join(calls, "\n") + "\n}\nrun\nexit 0\n"
}

var (
	cleanupRef  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:/@-]*$`)
	cleanupRepo = regexp.MustCompile(`^[a-z0-9]+([._/-]+[a-z0-9]+)*$`)
	cleanupTag  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
)

// cleanupCalls turns the choice into calls of the script's functions. Only what
// is both ticked and still unneeded gets in. what is the journal's wording.
func cleanupCalls(now CleanupView, req CleanupRequest) (calls []string, what string) {
	var parts []string
	ticked := map[string]bool{}
	for _, ref := range req.Images {
		ticked[ref] = cleanupRef.MatchString(ref)
	}
	n := 0
	for _, im := range now.Images {
		call, ok := fmt.Sprintf("clean_image %d", im.Bytes), true
		for _, ref := range im.targets() {
			ok = ok && ticked[ref] // a tag the user has not seen: someone needs it again
			call += " " + sshx.ShellQuote(ref)
		}
		if ok {
			calls = append(calls, call)
			n++
		}
	}
	if n > 0 {
		parts = append(parts, fmt.Sprintf("образов без контейнеров: %d", n))
	}
	if req.Cache && now.Cache > 0 {
		calls = append(calls, "clean_cache")
		parts = append(parts, "кеш сборки")
	}
	for _, pick := range req.Registries {
		for _, reg := range now.Registries {
			if reg.Container != pick.Container || !dockerName.MatchString(reg.Container) {
				continue
			}
			var plan CleanupPlan
			for _, p := range reg.Plans {
				if p.Keep == req.Keep {
					plan = p
				}
			}
			var repos, tags []string
			for _, want := range pick.Repos {
				for _, r := range plan.Repos {
					if r.Repo != want.Repo || !cleanupRepo.MatchString(r.Repo) {
						continue
					}
					seen := map[string]bool{}
					for _, t := range want.Tags {
						seen[t] = true
					}
					k := 0
					for _, t := range r.Remove {
						if seen[t] && cleanupTag.MatchString(t) {
							tags = append(tags, r.Repo+":"+t)
							k++
						}
					}
					repos = append(repos, r.Repo)
					parts = append(parts, fmt.Sprintf("старых версий %s: %d", r.Repo, k+r.Untagged))
				}
			}
			if len(repos) == 0 && (len(pick.Repos) > 0 || reg.Garbage == 0) {
				continue
			}
			if len(repos) == 0 {
				parts = append(parts, "остатки в хранилище образов "+reg.Container)
			}
			calls = append(calls, "registry "+sshx.ShellQuote(reg.Container)+" "+sshx.ShellQuote(strings.Join(repos, " "))+" "+sshx.ShellQuote(strings.Join(tags, " ")))
		}
	}
	return calls, strings.Join(parts, ", ")
}

func parseCleanupResult(out string) CleanupResult {
	res := CleanupResult{Errors: []string{}}
	for _, ln := range strings.Split(out, "\n") {
		if t, ok := strings.CutPrefix(ln, "fail="); ok {
			res.Errors = append(res.Errors, t)
		} else if t, ok := strings.CutPrefix(ln, "freed="); ok {
			n, _ := strconv.ParseInt(strings.TrimSpace(t), 10, 64)
			res.Freed += n
		} else if t, ok := strings.CutPrefix(ln, "freed_cache="); ok {
			res.Freed += dockerBytes(t)
		}
	}
	return res
}

// registryData is a registry as it lies on the disk. Digests are cut to 16
// characters everywhere.
type registryData struct {
	container string
	pushed    map[string]map[string]int64  // repo -> tag -> when it was pushed
	digest    map[string]map[string]string // repo -> tag -> digest
	revisions map[string][]string          // repo -> every image and index in it
	refs      map[string][]string          // image or index -> what it consists of
	size      map[string]int64             // file -> bytes
}

func parseCleanup(out string) CleanupView {
	v := CleanupView{Images: []CleanupImage{}, Registries: []CleanupRegistry{}}
	names := map[string][]string{}
	usedTags, usedDigests := map[string]bool{}, map[string]bool{}
	var regs []*registryData
	var reg *registryData
	sec := ""
	for _, ln := range strings.Split(out, "\n") {
		if s, ok := strings.CutPrefix(ln, "@@@ "); ok {
			sec = s
			v.Busy = v.Busy || s == "busy"
			if name, ok := strings.CutPrefix(s, "registry "); ok {
				reg = &registryData{container: name, pushed: map[string]map[string]int64{}, digest: map[string]map[string]string{}, revisions: map[string][]string{}, refs: map[string][]string{}, size: map[string]int64{}}
				regs = append(regs, reg)
			}
			continue
		}
		if ln == "" {
			continue
		}
		switch sec {
		case "names":
			if imgID, ref, ok := strings.Cut(ln, "\t"); ok && !strings.Contains(ref, "<none>") {
				names[short(imgID)] = append(names[short(imgID)], ref)
			}
		case "images":
			if ln == "!!" {
				v.ImagesErr = true
			} else if im, ok := parseCleanupImage(ln, names); ok && im.Bytes >= cleanupWorth {
				v.Images = append(v.Images, im)
			}
		case "cache":
			if n := dockerBytes(ln); n >= cleanupWorth {
				v.Cache = n
			}
		case "usednames":
			usedTags[registryPath(ln)] = true
		case "useddigests":
			usedDigests[short(ln)] = true
		case "tags":
			at, p, _ := strings.Cut(ln, " ")
			if repo, tag, ok := tagPath(p); ok {
				n, _ := strconv.ParseInt(at, 10, 64)
				if reg.pushed[repo] == nil {
					reg.pushed[repo] = map[string]int64{}
				}
				reg.pushed[repo][tag] = n
			}
		case "links":
			p, d, _ := strings.Cut(ln, ":")
			if repo, tag, ok := tagPath(p); ok {
				if reg.digest[repo] == nil {
					reg.digest[repo] = map[string]string{}
				}
				reg.digest[repo][tag] = short(d)
			}
		case "revisions":
			repo, d, ok := strings.Cut(strings.TrimPrefix(ln, "repositories/"), "/_manifests/revisions/sha256/")
			if ok {
				reg.revisions[repo] = append(reg.revisions[repo], short(d))
			}
		case "refs":
			if from, to, ok := strings.Cut(ln, " "); ok {
				reg.refs[from] = append(reg.refs[from], to)
			}
		case "blobs":
			if n, d, ok := strings.Cut(ln, " "); ok {
				reg.size[d], _ = strconv.ParseInt(n, 10, 64)
			}
		}
	}
	sort.SliceStable(v.Images, func(i, j int) bool { return v.Images[i].Bytes > v.Images[j].Bytes })
	for _, r := range regs {
		v.Registries = append(v.Registries, r.view(usedTags, usedDigests))
	}
	return v
}

// targets is what "docker rmi" has to be given to delete the image.
func (im CleanupImage) targets() []string {
	if len(im.Refs) == 0 {
		return []string{im.ID}
	}
	return im.Refs
}

func parseCleanupImage(ln string, names map[string][]string) (CleanupImage, bool) {
	f := strings.Split(ln, "\t")
	if len(f) < 6 || f[4] != "0" {
		return CleanupImage{}, false
	}
	im := CleanupImage{ID: f[0], Refs: names[short(f[0])], Bytes: dockerBytes(f[3]), Created: f[5]}
	if im.Refs == nil {
		im.Refs = []string{}
	}
	switch {
	case strings.Contains(strings.Join(im.Refs, " "), "coollabsio/"):
		im.Hold = "coolify"
	case strings.Contains(f[5], "second") || strings.Contains(f[5], "minute"):
		im.Hold = "fresh" // a deploy may be about to start it
	}
	return im, true
}

// view works out, for every "keep the last N", what goes and how much it frees.
func (r *registryData) view(usedTags, usedDigests map[string]bool) CleanupRegistry {
	out := CleanupRegistry{Container: r.container, Plans: []CleanupPlan{}}
	repos := make([]string, 0, len(r.revisions))
	for repo := range r.revisions {
		repos = append(repos, repo)
	}
	sort.Strings(repos)

	// How many images and indexes hold each file, over all repositories: a
	// file is freed only when the last of them goes.
	holders := map[string]int{}
	files := func(d string) []string { return append([]string{d}, r.refs[d]...) }
	for _, repo := range repos {
		for _, d := range r.revisions[repo] {
			for _, f := range files(d) {
				holders[f]++
			}
		}
	}
	for d, n := range r.size {
		out.Total += n
		if holders[d] == 0 {
			out.Garbage += n
		}
	}
	for _, keep := range cleanupKeeps {
		p := CleanupPlan{Keep: keep, Repos: []CleanupRepo{}}
		for _, repo := range repos {
			c := CleanupRepo{Repo: repo, Kept: []string{}, Remove: []string{}}
			roots := map[string]bool{}
			versions := map[string]bool{}
			for _, t := range r.newestFirst(repo) {
				d := r.digest[repo][t]
				stay := t == "latest" || strings.HasPrefix(t, "sha256-") || usedTags[repo+":"+t] || usedDigests[d]
				// Several tags of one build are one version.
				if t != "latest" && !strings.HasPrefix(t, "sha256-") {
					if versions[d] || len(versions) < keep {
						versions[d], stay = true, true
					}
				}
				if stay {
					c.Kept = append(c.Kept, t)
					roots[d] = true
				} else {
					c.Remove = append(c.Remove, t)
				}
			}
			if len(roots) == 0 { // nothing here has a tag: not ours to judge
				continue
			}
			for d := range usedDigests {
				roots[d] = true
			}
			alive := r.reachable(repo, roots)
			tagged := map[string]bool{}
			for _, d := range r.digest[repo] {
				tagged[d] = true
			}
			withParts := r.reachable(repo, tagged)
			left := map[string]int{}
			for _, d := range r.revisions[repo] {
				if alive[d] {
					continue
				}
				if !withParts[d] && !r.inside(repo, d, withParts) {
					c.Untagged++
				}
				for _, f := range files(d) {
					left[f]++
				}
			}
			for f, n := range left {
				if n == holders[f] {
					c.Bytes += r.size[f]
				}
			}
			// "latest" pushed again and again with the same layers leaves only
			// a few kilobytes behind: not worth a line.
			if len(c.Remove) > 0 || c.Bytes >= cleanupWorth {
				p.Repos = append(p.Repos, c)
			}
		}
		sort.SliceStable(p.Repos, func(i, j int) bool { return p.Repos[i].Bytes > p.Repos[j].Bytes })
		out.Plans = append(out.Plans, p)
	}
	return out
}

// inside: is d a part of another untagged index? Then it is not a build of its own.
func (r *registryData) inside(repo, d string, tagged map[string]bool) bool {
	for _, x := range r.revisions[repo] {
		if x == d || tagged[x] {
			continue
		}
		for _, y := range r.refs[x] {
			if y == d {
				return true
			}
		}
	}
	return false
}

// reachable follows indexes down to the images inside them.
func (r *registryData) reachable(repo string, roots map[string]bool) map[string]bool {
	here := map[string]bool{}
	for _, d := range r.revisions[repo] {
		here[d] = true
	}
	seen := map[string]bool{}
	var walk func(string)
	walk = func(d string) {
		if !here[d] || seen[d] {
			return
		}
		seen[d] = true
		for _, x := range r.refs[d] {
			walk(x)
		}
	}
	for d := range roots {
		walk(d)
	}
	return seen
}

func (r *registryData) newestFirst(repo string) []string {
	at := r.pushed[repo]
	tags := make([]string, 0, len(r.digest[repo]))
	for t := range r.digest[repo] {
		tags = append(tags, t)
	}
	sort.Slice(tags, func(i, j int) bool {
		if at[tags[i]] != at[tags[j]] {
			return at[tags[i]] > at[tags[j]]
		}
		return tags[i] > tags[j]
	})
	return tags
}

// tagPath reads "repositories/<repo>/_manifests/tags/<tag>/current/link".
func tagPath(p string) (repo, tag string, ok bool) {
	repo, rest, ok := strings.Cut(strings.TrimPrefix(p, "repositories/"), "/_manifests/tags/")
	if !ok {
		return "", "", false
	}
	tag, _, ok = strings.Cut(rest, "/")
	return repo, tag, ok
}

// registryPath drops the registry's address: "localhost:5000/app:1.2" is app:1.2 there.
func registryPath(image string) string {
	host, rest, ok := strings.Cut(image, "/")
	if ok && (strings.ContainsAny(host, ".:") || host == "localhost") {
		return rest
	}
	return image
}

func short(d string) string {
	d = strings.TrimPrefix(strings.TrimSpace(d), "sha256:")
	return d[:min(16, len(d))]
}

var dockerSize = regexp.MustCompile(`^([0-9.]+)\s*([kKMGT]?)B`)

// dockerBytes reads docker's "43.15MB"; it counts in thousands.
func dockerBytes(s string) int64 {
	m := dockerSize.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0
	}
	n, _ := strconv.ParseFloat(m[1], 64)
	for _, u := range []string{"", "k", "M", "G", "T"} {
		if strings.EqualFold(u, m[2]) {
			break
		}
		n *= 1000
	}
	return int64(n)
}
