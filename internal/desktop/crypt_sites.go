package desktop

import (
	"path"
	"sort"
	"strings"
)

// CryptSite is one site, bot or service whose data can go into the storage on
// its own: the containers of one project together with their folders.
type CryptSite struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Containers []string   `json:"containers"` // without the project's own code in the name
	Running    bool       `json:"running"`
	Dirs       []CryptDir `json:"dirs"` // its own data, nothing nested
	SizeKB     int64      `json:"size_kb"`
	Inside     bool       `json:"inside"`            // already lives in the storage
	Problem    string     `json:"problem,omitempty"` // why it cannot be chosen
}

type cryptContainer struct {
	name, project, title string
	running              bool
	src                  []string
}

// buildCryptSites groups containers into sites. vault is what already lives in
// the storage, data the folders the server considers a container's own.
func buildCryptSites(cts []cryptContainer, data []CryptDir, vault []CryptDir) []CryptSite {
	own := map[string]CryptDir{}
	for _, d := range data {
		own[d.Path] = d
	}
	type group struct {
		site    CryptSite
		project string
		dirs    map[string]bool
		coolify bool
	}
	var groups []*group
	byKey := map[string]*group{}
	for _, c := range cts {
		key := "c:" + c.name
		coolify := c.name == "coolify" || strings.HasPrefix(c.name, "coolify-")
		if coolify {
			key = "coolify"
		} else if c.project != "" {
			key = "p:" + c.project
		}
		g := byKey[key]
		if g == nil {
			g = &group{site: CryptSite{ID: key}, project: c.project, dirs: map[string]bool{}, coolify: coolify}
			byKey[key] = g
			groups = append(groups, g)
		}
		g.site.Containers = append(g.site.Containers, c.name)
		g.site.Running = g.site.Running || c.running
		if c.title != "" {
			g.site.Name = c.title
		}
		for _, s := range c.src {
			if _, ok := own[s]; ok && !coolify {
				g.dirs[s] = true
			}
			for _, d := range vault {
				g.site.Inside = g.site.Inside || within(s, d.Path)
			}
		}
	}
	for _, g := range groups {
		if len(g.site.Containers) > 1 && !g.coolify {
			for i, n := range g.site.Containers {
				if short := strings.TrimSuffix(strings.TrimPrefix(n, g.project+"-"), "-"+g.project); short != "" {
					g.site.Containers[i] = short
				}
			}
		}
		sort.Strings(g.site.Containers)
		switch {
		case g.coolify:
			g.site.Name = "Coolify"
		case g.site.Name != "":
		case len(g.site.Containers) == 1:
			g.site.Name = g.site.Containers[0]
		default:
			g.site.Name = g.project
		}
	}
	// Two sites on one folder can only move together.
	for i := 0; i < len(groups); i++ {
		for j := i + 1; j < len(groups); j++ {
			if !overlap(groups[i].dirs, groups[j].dirs) {
				continue
			}
			a, b := groups[i], groups[j]
			a.site.Name += ", " + b.site.Name
			a.site.Containers = append(a.site.Containers, b.site.Containers...)
			a.site.Running = a.site.Running || b.site.Running
			a.site.Inside = a.site.Inside || b.site.Inside
			for d := range b.dirs {
				a.dirs[d] = true
			}
			groups = append(groups[:j], groups[j+1:]...)
			j = i // its new folders may touch the ones already looked at
		}
	}
	out := []CryptSite{}
	for _, g := range groups {
		s := g.site
		s.Dirs = []CryptDir{}
		problems := []string{}
		for d := range g.dirs {
			nested := false
			for x := range g.dirs {
				nested = nested || x != d && within(d, x)
			}
			if nested {
				continue
			}
			if own[d].Problem != "" {
				problems = append(problems, own[d].Problem)
			}
			s.Dirs = append(s.Dirs, own[d])
			s.SizeKB += own[d].SizeKB
		}
		sort.Slice(s.Dirs, func(i, j int) bool { return s.Dirs[i].Path < s.Dirs[j].Path })
		sort.Strings(problems)
		switch {
		case g.coolify:
			s.Problem = "Переносится только вместе со всем Docker: выберите «Всё целиком»."
		case len(problems) > 0:
			s.Problem = problems[0]
		case len(s.Dirs) == 0:
			s.Problem = "Своих данных на диске нет, прятать нечего."
		}
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].Problem == "") != (out[j].Problem == "") {
			return out[i].Problem == ""
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// outsideDirs are the sites' folders that moving the whole of Docker and
// Coolify would leave behind.
func outsideDirs(sites []CryptSite, dirs []CryptDir) []CryptDir {
	out := []CryptDir{}
	for _, s := range sites {
	next:
		for _, d := range s.Dirs {
			for _, x := range dirs {
				if within(d.Path, x.Path) {
					continue next
				}
			}
			d.Owner = s.Name
			out = append(out, d)
		}
	}
	return out
}

func within(p, dir string) bool { return p == dir || strings.HasPrefix(p, dir+"/") }

func overlap(a, b map[string]bool) bool {
	for x := range a {
		for y := range b {
			if within(x, y) || within(y, x) {
				return true
			}
		}
	}
	return false
}

// cryptDirOK keeps the obvious mistakes away from the script, which looks closer.
func cryptDirOK(d string) bool {
	return d != "" && path.Clean(d) == d && path.IsAbs(d) && strings.Count(d, "/") >= 2 && !strings.ContainsAny(d, " \t\n'\"\\$`")
}
