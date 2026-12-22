package desktop

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"bastion/internal/inventory"
	"bastion/internal/journal"
	"bastion/internal/sshx"
)

// TestCleanupLive fills a real Docker and a real registry with old versions and
// cleans them up through the same calls the screen makes. It deletes images on
// the machine it runs on, so only a throwaway CI runner may run it.
// BASTION_CLEANUP_SSH is this machine's SSH address, BASTION_CLEANUP_KEY the
// key of its user "runner", BASTION_CLEANUP_REGISTRY the registry's image.
func TestCleanupLive(t *testing.T) {
	addr := os.Getenv("BASTION_CLEANUP_SSH")
	if addr == "" || os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("only for a throwaway CI machine")
	}
	pem, err := os.ReadFile(os.Getenv("BASTION_CLEANUP_KEY"))
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.ParsePrivateKey(pem)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	st, err := inventory.Open(filepath.Join(dir, "inventory.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	sv, err := st.Upsert(inventory.Server{ID: "ci", Name: "ci", Host: "127.0.0.1", User: "runner"})
	if err != nil {
		t.Fatal(err)
	}
	a := &App{sessions: map[string]*session{}, store: st, journal: journal.Open(filepath.Join(dir, "journal.jsonl"))}
	id := sv.ID
	connect := func() *ssh.Client {
		t.Helper()
		sc, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "runner", Auth: []ssh.AuthMethod{ssh.PublicKeys(key)}, HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 5 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		a.sessions[id] = &session{server: sv, state: "online", client: &sshx.Client{Client: sc, Server: sv}}
		return sc
	}
	try := func(cmd string) (string, error) {
		out, err := exec.Command("bash", "-c", "set -o pipefail; "+cmd).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	sh := func(cmd string) string {
		t.Helper()
		out, err := try(cmd)
		if err != nil {
			t.Fatalf("%s: %v\n%s", cmd, err, out)
		}
		return out
	}
	push := func(repo, tag string, extra ...string) {
		t.Helper()
		// 3 MB of its own on top of a shared base; provenance makes it an index.
		sh(fmt.Sprintf(`d=$(mktemp -d); head -c 3000000 /dev/urandom > $d/own; printf 'FROM alpine:3.22\nCOPY own /own\nCMD ["sleep","1000000"]\n' > $d/Dockerfile
docker buildx build -q --builder live --provenance=mode=max --platform linux/amd64 --push -t localhost:5000/%s:%s %s $d && rm -r $d; sleep 1.1`, repo, tag, strings.Join(extra, " ")))
	}
	pulls := func(ref string) bool {
		_, _ = try("docker rmi -f localhost:5000/" + ref)
		_, err := try("docker pull -q localhost:5000/" + ref)
		return err == nil
	}
	whole := func(ref string) { // the index and everything in it, attestations too
		t.Helper()
		sh(`for d in $(docker buildx imagetools inspect --raw localhost:5000/` + ref + ` | jq -r '.manifests[].digest'); do
r=localhost:5000/` + ref[:strings.LastIndex(ref, ":")] + `; m=$(docker buildx imagetools inspect --raw $r@$d); for b in $(echo "$m" | jq -r '.config.digest,.layers[].digest'); do curl -sfI http://${r%%/*}/v2/${r#*/}/blobs/$b >/dev/null || { echo "missing $b"; exit 1; }; done; done`)
	}
	scan := func() CleanupView {
		t.Helper()
		v, err := a.DockerCleanupScan(id)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	plan := func(v CleanupView, keep int) CleanupPlan {
		t.Helper()
		if len(v.Registries) != 1 || v.Registries[0].Container != "store" {
			t.Fatalf("registries: %+v", v.Registries)
		}
		return planFor(t, v.Registries[0], keep)
	}
	pick := func(p CleanupPlan) (r CleanupRequest) {
		r.Keep = p.Keep
		reg := CleanupRegistryPick{Container: "store"}
		for _, x := range p.Repos {
			reg.Repos = append(reg.Repos, CleanupRepoPick{Repo: x.Repo, Tags: x.Remove})
		}
		r.Registries = []CleanupRegistryPick{reg}
		return
	}

	sh("docker run -d --name store --restart unless-stopped -p 127.0.0.1:5000:5000 " + os.Getenv("BASTION_CLEANUP_REGISTRY"))
	sh("docker buildx create --name live --driver docker-container --driver-opt network=host --bootstrap")
	sh("docker volume create precious && docker run --rm -v precious:/v alpine:3.22 sh -c 'echo data > /v/file'")
	for i := 1; i <= 7; i++ {
		push("team/app", fmt.Sprintf("1.%d.0", i))
	}
	push("team/app", "1.8.0", "-t localhost:5000/team/app:latest")
	for i := 0; i < 3; i++ {
		push("moving", "latest") // the same tag again and again
	}
	sh("docker run -d --name old localhost:5000/team/app:1.2.0")
	sh("docker create --name stopped localhost:5000/team/app:1.3.0")
	sh("docker pull -q busybox:1.36; docker pull -q localhost:5000/team/app:1.4.0; docker tag busybox:1.36 busybox:again")
	sh(`d=$(mktemp -d); printf 'FROM alpine:3.22\nRUN head -c 9000000 /dev/urandom > /x\n' > $d/Dockerfile; docker buildx build -q --builder default --load -t cached $d; docker rmi cached`)

	connect()
	v := scan()
	t.Logf("%+v", v)
	p := plan(v, 3)
	if len(p.Repos) != 2 {
		t.Fatalf("plan: %+v", p)
	}
	for _, r := range p.Repos {
		switch r.Repo {
		case "team/app":
			if got := strings.Join(r.Remove, " "); got != "1.5.0 1.4.0 1.1.0" || r.Bytes < 9_000_000 || r.Bytes > 9_500_000 {
				t.Fatalf("team/app: %+v", r)
			}
		case "moving":
			if r.Untagged != 2 || len(r.Remove) != 0 || r.Bytes < 6_000_000 || r.Bytes > 6_500_000 {
				t.Fatalf("moving: %+v", r)
			}
		}
	}
	unused := map[string]bool{}
	for _, im := range v.Images {
		for _, ref := range im.Refs {
			unused[ref] = true
		}
	}
	for ref, want := range map[string]bool{"busybox:1.36": true, "busybox:again": true, "localhost:5000/team/app:1.4.0": true, "localhost:5000/team/app:1.2.0": false, "localhost:5000/team/app:1.3.0": false} {
		if unused[ref] != want {
			t.Fatalf("%s unused = %v; %+v", ref, unused[ref], v.Images)
		}
	}
	if v.ImagesErr || v.Cache == 0 {
		t.Fatalf("cache %d, images failed: %v", v.Cache, v.ImagesErr)
	}

	size := func() string { return sh("docker exec store du -sk /var/lib/registry | cut -f1") }
	before := size()
	req := pick(p)
	req.Images, req.Cache = []string{"busybox:1.36", "busybox:again", "localhost:5000/team/app:1.4.0"}, true
	res, err := a.DockerCleanup(id, req)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v; registry %s -> %s kB", res, before, size())
	if len(res.Errors) != 0 || res.Freed < 15_000_000 {
		t.Fatalf("result: %+v", res)
	}
	sh("for i in $(seq 20); do curl -sf http://localhost:5000/v2/ >/dev/null && exit 0; sleep 1; done; exit 1")
	for _, ref := range []string{"team/app:1.8.0", "team/app:latest", "team/app:1.7.0", "team/app:1.6.0", "team/app:1.3.0", "team/app:1.2.0", "moving:latest"} {
		whole(ref)
		if ref != "team/app:1.3.0" && ref != "team/app:1.2.0" && !pulls(ref) {
			t.Errorf("%s was kept but does not download", ref)
		}
	}
	for _, ref := range []string{"team/app:1.5.0", "team/app:1.4.0", "team/app:1.1.0"} {
		if pulls(ref) {
			t.Errorf("%s was deleted but still downloads", ref)
		}
	}
	if out, err := try("docker image inspect busybox:1.36"); err == nil {
		t.Errorf("busybox is still here: %s", out)
	}
	if got := sh("docker run --rm -v precious:/v alpine:3.22 cat /v/file"); !strings.HasSuffix(got, "data") {
		t.Errorf("the volume: %q", got)
	}
	if got := sh("docker inspect -f '{{.State.Running}}' old store; docker inspect -f '{{.State.Status}}' stopped"); got != "true\ntrue\ncreated" {
		t.Errorf("containers: %q", got)
	}
	v = scan()
	if p := plan(v, 3); len(p.Repos) != 0 || v.Cache > 1_000_000 {
		t.Errorf("something is left: cache %d, %+v", v.Cache, p)
	}
	// New versions, with layers that were just deleted among them, still go in.
	push("team/app", "1.9.0")
	if !pulls("team/app:1.9.0") {
		t.Error("a push after the cleanup does not download")
	}
	whole("team/app:1.9.0")

	// The connection drops in the middle: the server finishes on its own.
	for i := 0; i < 3; i++ {
		push("team/app", fmt.Sprintf("2.%d.0", i))
	}
	sc := connect()
	req = pick(plan(scan(), 1))
	done := make(chan error, 1)
	go func() { _, err := a.DockerCleanup(id, req); done <- err }()
	sh("for i in $(seq 400); do [ \"$(docker inspect -f '{{.State.Running}}' store)\" = false ] && exit 0; sleep 0.05; done; exit 1")
	_ = sc.Close()
	t.Log("dropped:", <-done)
	sh("for i in $(seq 60); do curl -sf http://localhost:5000/v2/ >/dev/null && [ ! -e /run/bastion-docker-clean ] && exit 0; sleep 1; done; docker logs --tail 20 store; exit 1")
	connect()
	if p := plan(scan(), 1); len(p.Repos) != 0 {
		t.Errorf("not finished after the drop: %+v", p)
	}
	whole("team/app:2.2.0")
	if !pulls("team/app:2.2.0") || pulls("team/app:2.0.0") {
		t.Error("wrong versions after the drop")
	}
	t.Log(sh("ls /tmp | grep '^tmp\\.' | wc -l"))
}
