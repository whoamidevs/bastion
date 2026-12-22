package desktop

import (
	"crypto/sha256"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// d16 makes a digest out of a short name.
func d16(name string) string { return (name + strings.Repeat("0", 16))[:16] }

// fakeScan is a registry with one repository. Every version is an index with
// one image in it, made of its own layer and the shared layer "base".
func fakeScan(used string) string {
	var tags, links, revs, refs, blobs strings.Builder
	tag := func(name, digest string, at int) {
		fmt.Fprintf(&tags, "%d repositories/team/app/_manifests/tags/%s/current/link\n", at, name)
		fmt.Fprintf(&links, "repositories/team/app/_manifests/tags/%s/current/link:sha256:%s%s\n", name, d16(digest), strings.Repeat("f", 48))
	}
	for i, v := range []string{"a1", "a2", "a3", "a4", "a5", "ab"} { // ab: its tag has moved on
		if v != "ab" {
			tag("1."+v[1:], v, 100+i)
		}
		for _, d := range []string{v, "c" + v} {
			fmt.Fprintf(&revs, "repositories/team/app/_manifests/revisions/sha256/%s%s/link\n", d16(d), strings.Repeat("f", 48))
		}
		fmt.Fprintf(&refs, "%s %s\n%s %s\n%s %s\n", d16(v), d16("c"+v), d16("c"+v), d16("e"+v), d16("c"+v), d16("ba5e"))
		fmt.Fprintf(&blobs, "1 %s\n2 %s\n2000000 %s\n", d16(v), d16("c"+v), d16("e"+v))
	}
	tag("latest", "a5", 200)
	tag("stable", "a5", 201) // the same build under one more name
	fmt.Fprintf(&blobs, "50000 %s\n7 %s\n", d16("ba5e"), d16("dead"))
	return "@@@ names\nsha256:01\tlocalhost:5000/team/app:1.5\nsha256:02\tlocalhost:5000/team/app:1.4\nsha256:02\tapp:again\nsha256:03\tcoollabsio/coolify-helper:1.0.19\nsha256:04\t<none>:<none>\nsha256:05\tshop:new\nsha256:06\talpine:3.22\n" +
		"@@@ images\nsha256:06\talpine\t3.22\t88.14kB\t0\t6 weeks ago\n" +
		"sha256:01\tlocalhost:5000/team/app\t1.5\t43.18MB\t1\t19 hours ago\n" +
		"sha256:02\tlocalhost:5000/team/app\t1.4\t43.15MB\t0\t20 hours ago\n" +
		"sha256:03\tcoollabsio/coolify-helper\t1.0.19\t702.1MB\t0\t8 weeks ago\n" +
		"sha256:04\t<none>\t<none>\t1.5GB\t0\t2 months ago\n" +
		"sha256:05\tshop\tnew\t12MB\t0\t40 seconds ago\n" +
		"@@@ cache\n2.5GB (100%)\n@@@ usednames\n" + used + "\n@@@ useddigests\n" +
		"@@@ registry reg\n@@@ tags\n" + tags.String() + "@@@ links\n" + links.String() + "@@@ revisions\n" + revs.String() +
		"@@@ refs\n" + refs.String() + "@@@ blobs\n" + blobs.String() + "@@@ end\n"
}

func planFor(t *testing.T, r CleanupRegistry, keep int) CleanupPlan {
	t.Helper()
	for _, p := range r.Plans {
		if p.Keep == keep {
			return p
		}
	}
	t.Fatalf("no plan for %d", keep)
	return CleanupPlan{}
}

func TestCleanupPlan(t *testing.T) {
	v := parseCleanup(fakeScan("localhost:5000/team/app:1.1"))
	want := []CleanupImage{
		{ID: "sha256:04", Refs: []string{}, Bytes: 1_500_000_000, Created: "2 months ago"},
		{ID: "sha256:03", Refs: []string{"coollabsio/coolify-helper:1.0.19"}, Bytes: 702_100_000, Created: "8 weeks ago", Hold: "coolify"},
		{ID: "sha256:02", Refs: []string{"localhost:5000/team/app:1.4", "app:again"}, Bytes: 43_150_000, Created: "20 hours ago"},
		{ID: "sha256:05", Refs: []string{"shop:new"}, Bytes: 12_000_000, Created: "40 seconds ago", Hold: "fresh"},
	}
	if !reflect.DeepEqual(v.Images, want) {
		t.Fatalf("images: %+v", v.Images)
	}
	if v.Cache != 2_500_000_000 || len(v.Registries) != 1 {
		t.Fatalf("cache %d, registries %d", v.Cache, len(v.Registries))
	}
	reg := v.Registries[0]
	if reg.Garbage != 7 || reg.Total != 6*2000003+50007 {
		t.Fatalf("garbage %d, total %d", reg.Garbage, reg.Total)
	}
	// 1.5, stable and latest are one version; 1.1 is old but has a container.
	p := planFor(t, reg, 2)
	if len(p.Repos) != 1 {
		t.Fatalf("plan: %+v", p)
	}
	r := p.Repos[0]
	if strings.Join(r.Kept, " ") != "stable latest 1.5 1.4 1.1" || strings.Join(r.Remove, " ") != "1.3 1.2" || r.Untagged != 1 {
		t.Fatalf("repo: %+v", r)
	}
	if r.Bytes != 3*2000003 { // two versions and the untagged build; the shared layer stays
		t.Fatalf("bytes: %d", r.Bytes)
	}
	// Enough is kept: only the untagged build goes.
	if r := planFor(t, reg, 10).Repos[0]; len(r.Remove) != 0 || r.Untagged != 1 || r.Bytes != 2000003 {
		t.Fatalf("keep 10: %+v", r)
	}
}

func TestCleanupCalls(t *testing.T) {
	v := parseCleanup(fakeScan("localhost:5000/team/app:1.1"))
	req := CleanupRequest{
		Images: []string{"localhost:5000/team/app:1.4", "app:again", "localhost:5000/team/app:1.5", "x; reboot"},
		Cache:  true,
		Keep:   2,
		Registries: []CleanupRegistryPick{
			// 1.1 came into use, 1.5 is among the last two, 1.3 was not shown.
			{Container: "reg", Repos: []CleanupRepoPick{{Repo: "team/app", Tags: []string{"1.1", "1.2", "1.5", "latest"}}, {Repo: "other", Tags: []string{"1"}}}},
			{Container: "db", Repos: []CleanupRepoPick{{Repo: "team/app", Tags: []string{"1.2"}}}},
		},
	}
	calls, what := cleanupCalls(v, req)
	if got := strings.Join(calls, "\n"); got != "clean_image 43150000 'localhost:5000/team/app:1.4' 'app:again'\nclean_cache\nregistry 'reg' 'team/app' 'team/app:1.2'" {
		t.Fatalf("calls:\n%s", got)
	}
	if what != "образов без контейнеров: 1, кеш сборки, старых версий team/app: 2" {
		t.Fatalf("what: %s", what)
	}
	if calls, _ := cleanupCalls(v, CleanupRequest{Registries: []CleanupRegistryPick{{Container: "reg"}}}); strings.Join(calls, "") != "registry 'reg' '' ''" {
		t.Fatalf("garbage only: %v", calls)
	}
	// One of the image's tags was not on the list: the image stays.
	if calls, _ := cleanupCalls(v, CleanupRequest{Images: []string{"localhost:5000/team/app:1.4"}}); len(calls) != 0 {
		t.Fatalf("half of the tags: %v", calls)
	}
	// "Keep" that was never offered deletes nothing.
	req = CleanupRequest{Keep: 0, Registries: []CleanupRegistryPick{{Container: "reg", Repos: []CleanupRepoPick{{Repo: "team/app", Tags: []string{"1.2"}}}}}}
	if calls, _ := cleanupCalls(v, req); len(calls) != 0 {
		t.Fatalf("keep 0: %v", calls)
	}
}

func TestCleanupScript(t *testing.T) {
	for _, sh := range []string{"sh", "dash"} {
		if _, err := exec.LookPath(sh); err != nil {
			continue
		}
		cmd := exec.Command(sh, "-n")
		cmd.Stdin = strings.NewReader(cleanupScript)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %s", sh, out)
		}
	}
	for _, bad := range []string{"volume rm", "volume prune", "system prune", "container prune", "--delete-untagged "} {
		for _, ln := range strings.Split(cleanupScript, "\n") {
			if !strings.HasPrefix(strings.TrimSpace(ln), "#") && strings.Contains(ln, bad) {
				t.Fatalf("the cleanup must never run %q", bad)
			}
		}
	}
	res := parseCleanupResult("fail=a: занят\nfreed=2048\nfreed_cache=1.5MB\nfreed_cache=\nfreed=2\n")
	if res.Freed != 1502050 || len(res.Errors) != 1 {
		t.Fatalf("result: %+v", res)
	}
}

// BASTION_CLEANUP_SCAN is a file with the scan's output from a real server.
func TestCleanupRealScan(t *testing.T) {
	b, err := os.ReadFile(os.Getenv("BASTION_CLEANUP_SCAN"))
	if err != nil {
		t.Skip("set BASTION_CLEANUP_SCAN")
	}
	v := parseCleanup(string(b))
	t.Logf("images %+v, cache %d", v.Images, v.Cache)
	for _, r := range v.Registries {
		t.Logf("%s: total %d MB, garbage %d MB", r.Container, r.Total/1e6, r.Garbage/1e6)
		for _, p := range r.Plans {
			for _, c := range p.Repos {
				t.Logf("keep %d %s: %d MB, kept %v, remove %d, untagged %d", p.Keep, c.Repo, c.Bytes/1e6, c.Kept, len(c.Remove), c.Untagged)
			}
		}
	}
}

// The estimate (Go) and the deletion (shell) must agree on what stays: random
// registries go through both.
func TestCleanupShellAgrees(t *testing.T) {
	rounds := 25
	rnd := rand.New(rand.NewSource(7))
	for round := 0; round < rounds; round++ {
		root, tmp := t.TempDir(), t.TempDir()
		reg := &registryData{container: "reg", pushed: map[string]map[string]int64{}, digest: map[string]map[string]string{}, revisions: map[string][]string{}, refs: map[string][]string{}, size: map[string]int64{}}
		hex := func(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprint(round, s)))) }
		write := func(p, s string) {
			t.Helper()
			p = filepath.Join(root, p)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		repos := []string{"team", "team/app"} // one inside the other's folder
		full := map[string]string{}
		for _, repo := range repos {
			var revs []string
			for i := 0; i < 4+rnd.Intn(14); i++ {
				d := hex(fmt.Sprint(repo, i))
				full[short(d)] = d
				body := `{"layers":["sha256:` + hex("layer"+fmt.Sprint(rnd.Intn(5))) + `"`
				// Later ones are indexes of earlier ones, indexes among them too.
				for k := 0; len(revs) > 0 && k < rnd.Intn(4); k++ {
					x := revs[rnd.Intn(len(revs))]
					body += `,"sha256:` + x + `"`
					reg.refs[short(d)] = append(reg.refs[short(d)], short(x))
				}
				write("blobs/sha256/"+d[:2]+"/"+d+"/data", body+"]}")
				write("repositories/"+repo+"/_manifests/revisions/sha256/"+d+"/link", "sha256:"+d)
				reg.revisions[repo] = append(reg.revisions[repo], short(d))
				revs = append(revs, d)
			}
			reg.digest[repo], reg.pushed[repo] = map[string]string{}, map[string]int64{}
			for i := 0; i < 1+rnd.Intn(8); i++ {
				tag, d := fmt.Sprintf("v%d", i), revs[rnd.Intn(len(revs))]
				reg.digest[repo][tag], reg.pushed[repo][tag] = short(d), int64(i)
				write("repositories/"+repo+"/_manifests/tags/"+tag+"/current/link", "sha256:"+d)
			}
		}
		used := map[string]bool{}
		usedList := "sha256:" + hex("something else") + "\n"
		if rnd.Intn(2) == 0 {
			d := reg.revisions["team"][rnd.Intn(len(reg.revisions["team"]))]
			used[d], usedList = true, usedList+"sha256:"+full[d]+"\n"
		}
		if err := os.WriteFile(filepath.Join(tmp, "used"), []byte(usedList), 0o644); err != nil {
			t.Fatal(err)
		}
		// What stays, by the plan's own rule.
		keep := 1 + rnd.Intn(3)
		for _, repo := range repos {
			roots, versions := map[string]bool{}, map[string]bool{}
			for d := range used {
				roots[d] = true
			}
			for _, tag := range reg.newestFirst(repo) {
				d := reg.digest[repo][tag]
				if versions[d] || len(versions) < keep || used[d] {
					versions[d], roots[d] = true, true
				} else if err := os.RemoveAll(filepath.Join(root, "repositories", repo, "_manifests/tags", tag)); err != nil {
					t.Fatal(err)
				}
			}
			want := []string{}
			for d := range reg.reachable(repo, roots) {
				want = append(want, full[d])
			}
			cmd := exec.Command("sh")
			cmd.Stdin = strings.NewReader(cleanupScript + "\nROOT='" + root + "'; TMP='" + tmp + "'\ndrop_untagged " + repo + "\n")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			ents, err := os.ReadDir(filepath.Join(root, "repositories", repo, "_manifests/revisions/sha256"))
			if err != nil {
				t.Fatal(err)
			}
			got := []string{}
			for _, e := range ents {
				got = append(got, e.Name())
			}
			sort.Strings(want)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("round %d, %s, keep %d: the shell kept %d, the plan %d", round, repo, keep, len(got), len(want))
			}
		}
	}
}
