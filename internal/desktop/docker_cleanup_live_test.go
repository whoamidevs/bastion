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

// liveCI connects to this machine over SSH the way the app does. The live tests
// delete images on the machine they run on: only for a throwaway CI runner.
// BASTION_CLEANUP_SSH is its SSH address, BASTION_CLEANUP_KEY the key of its
// user "runner", BASTION_CLEANUP_REGISTRY the registry's image.
func liveCI(t *testing.T) (a *App, id string, connect func() *ssh.Client) {
	t.Helper()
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
	a = &App{sessions: map[string]*session{}, store: st, journal: journal.Open(filepath.Join(dir, "journal.jsonl"))}
	return a, sv.ID, func() *ssh.Client {
		t.Helper()
		sc, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "runner", Auth: []ssh.AuthMethod{ssh.PublicKeys(key)}, HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 5 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		a.sessions[sv.ID] = &session{server: sv, state: "online", client: &sshx.Client{Client: sc, Server: sv}}
		return sc
	}
}

func liveTry(cmd string) (string, error) {
	out, err := exec.Command("timeout", "120", "bash", "-c", "set -o pipefail; "+cmd).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func liveSh(t *testing.T, cmd string) string {
	t.Helper()
	out, err := liveTry(cmd)
	if err != nil {
		t.Fatalf("%s: %v\n%s", cmd, err, out)
	}
	return out
}

// livePush builds a version with 3 MB of its own and pushes it as an index.
func livePush(t *testing.T, ref, platforms string, extra ...string) {
	t.Helper()
	liveSh(t, fmt.Sprintf(`d=$(mktemp -d); head -c 3000000 /dev/urandom > $d/own; printf 'FROM alpine:3.22\nCOPY own /own\nCMD ["sleep","1000000"]\n' > $d/Dockerfile
docker buildx build -q --builder live --provenance=mode=max --platform %s --push -t localhost:5000/%s %s $d && rm -r $d; sleep 1.1`, platforms, ref, strings.Join(extra, " ")))
}

// liveWhole checks the index and everything in it, attestations too.
func liveWhole(t *testing.T, ref string) {
	t.Helper()
	liveSh(t, `for d in $(docker buildx imagetools inspect --raw localhost:5000/`+ref+` | jq -r '.manifests[].digest'); do
r=localhost:5000/`+ref[:strings.LastIndex(ref, ":")]+`; m=$(docker buildx imagetools inspect --raw $r@$d) || exit 1; for b in $(echo "$m" | jq -r '.config.digest,.layers[].digest'); do curl -sfI http://${r%%/*}/v2/${r#*/}/blobs/$b >/dev/null || { echo "missing $b"; exit 1; }; done; done`)
}

const liveUp = "for i in $(seq 30); do curl -sf http://localhost:5000/v2/ >/dev/null && exit 0; sleep 0.5; done; docker ps -a; exit 1"

// TestCleanupLive fills a real Docker and a real registry with old versions and
// cleans them up through the same calls the screen makes.
func TestCleanupLive(t *testing.T) {
	a, id, connect := liveCI(t)
	try := liveTry
	sh := func(cmd string) string { t.Helper(); return liveSh(t, cmd) }
	push := func(repo, tag string, extra ...string) {
		t.Helper()
		livePush(t, repo+":"+tag, "linux/amd64", extra...)
	}
	whole := func(ref string) { t.Helper(); liveWhole(t, ref) }
	pulls := func(ref string) bool {
		_, _ = try("docker rmi -f localhost:5000/" + ref)
		_, err := try("docker pull -q localhost:5000/" + ref)
		return err == nil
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
	// 15 MB of versions, the images and the cache, whatever else writes to the disk.
	if len(res.Errors) != 0 || res.Freed < 15_000_000+v.Cache || res.Freed > 60_000_000 {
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

// TestCleanupHard is everything that may be unusual about a server.
func TestCleanupHard(t *testing.T) {
	a, id, connect := liveCI(t)
	sh := func(cmd string) string { t.Helper(); return liveSh(t, cmd) }
	scan := func() CleanupView {
		t.Helper()
		v, err := a.DockerCleanupScan(id)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	all := func(v CleanupView, keep int) CleanupRequest {
		r := CleanupRequest{Keep: keep}
		for _, reg := range v.Registries {
			p := CleanupRegistryPick{Container: reg.Container}
			for _, x := range planFor(t, reg, keep).Repos {
				p.Repos = append(p.Repos, CleanupRepoPick{Repo: x.Repo, Tags: x.Remove})
			}
			r.Registries = append(r.Registries, p)
		}
		return r
	}
	clean := func(r CleanupRequest) CleanupResult {
		t.Helper()
		res, err := a.DockerCleanup(id, r)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	tags := func(repo string) string {
		return sh("curl -s http://localhost:5000/v2/" + repo + "/tags/list | jq -r '.tags | sort | join(\" \")'")
	}

	// The registry of a careful owner: its own folder, user, settings and secret.
	sh(`sudo mkdir -p /srv/reg/data && sudo chown 1000:1000 /srv/reg/data
printf 'version: 0.1\nstorage:\n  filesystem:\n    rootdirectory: /images\n  delete:\n    enabled: true\nhttp:\n  addr: :5000\n' | sudo tee /srv/reg/config.yml >/dev/null
img=` + os.Getenv("BASTION_CLEANUP_REGISTRY") + `; docker pull -q $img
cfg=$(docker image inspect -f '{{json .Config.Cmd}}' $img | grep -o '/etc/[a-z/]*/config.yml')
docker run -d --name store --user 1000:1000 --restart always -p 127.0.0.1:5000:5000 -v /srv/reg/data:/images -v /srv/reg/config.yml:$cfg:ro -e REGISTRY_HTTP_SECRET='a b"c$d' $img`)
	sh("docker buildx create --name live --driver docker-container --driver-opt network=host --bootstrap")
	// A plain image that happens to mount the same folder is not a registry.
	sh("docker run -d --name backup -v /srv/reg/data:/backup:ro alpine:3.22 sleep 1000000")
	for i := 1; i <= 4; i++ { // several platforms, and a repository inside another's folder
		livePush(t, fmt.Sprintf("team:%d", i), "linux/amd64,linux/arm64")
		livePush(t, fmt.Sprintf("team/app:%d", i), "linux/amd64")
	}
	sh("docker run -d --name bydigest localhost:5000/team@$(docker buildx imagetools inspect localhost:5000/team:1 --format '{{.Manifest.Digest}}')")
	connect()

	// Coolify is building: hands off, and nothing is stopped.
	sh("docker tag alpine:3.22 coollabsio/coolify-helper:9 && docker run -d --name building coollabsio/coolify-helper:9 sleep 1000000")
	started := sh("docker inspect -f '{{.State.StartedAt}}' store")
	if res := clean(all(scan(), 2)); len(res.Errors) != 1 || !strings.Contains(res.Errors[0], "Coolify") || res.Freed != 0 {
		t.Fatalf("while Coolify builds: %+v", res)
	}
	if now := sh("docker inspect -f '{{.State.StartedAt}}' store"); now != started || tags("team") != "1 2 3 4" {
		t.Fatal("the registry was touched while Coolify was building")
	}
	sh("docker rm -f building")

	// Two at once: one of them works, the other says so, and a scan sees it.
	v := scan()
	sh("sudo sh -c 'sleep 90 >/dev/null 2>&1 & echo $! > /run/bastion-docker-clean'")
	if !scan().Busy {
		t.Error("the scan does not see a running cleanup")
	}
	if _, err := a.DockerCleanup(id, all(v, 2)); err == nil || !strings.Contains(err.Error(), "уже идёт") {
		t.Errorf("a second cleanup: %v", err)
	}
	// The leftover of a killed one does not block for ever.
	sh("sudo sh -c 'echo 4194000 > /run/bastion-docker-clean'")

	// A disk without a single free byte, which is when people clean up.
	df := func() string { return sh("df -h / | tail -1; df -i / | tail -1") }
	sh("sudo sh -c 'fallocate -l $(( ($(df -Pk / | tail -1 | tr -s \" \" | cut -d\" \" -f4) - 64) * 1024 )) /fill; dd if=/dev/zero of=/fill2 bs=4k 2>/dev/null; true'")
	t.Log("full:", df())
	res := clean(all(v, 2))
	t.Logf("full disk: %+v", res)
	sh(liveUp)
	sh("sudo rm -f /fill /fill2")
	if len(res.Errors) != 0 || res.Freed < 9_000_000 || res.Freed > 10_500_000 {
		t.Errorf("full disk: %v", res.Errors)
	}
	// team:1 has a container, though only by its digest.
	if got := tags("team") + "|" + tags("team/app"); got != "1 3 4|3 4" {
		t.Fatalf("tags: %s", got)
	}
	for _, ref := range []string{"team:1", "team:3", "team:4", "team/app:3", "team/app:4"} {
		liveWhole(t, ref)
	}
	if own := sh("sudo find /srv/reg/data ! -user 1000 | wc -l"); own != "0" {
		t.Errorf("%s files changed their owner", own)
	}
	livePush(t, "team:5", "linux/amd64,linux/arm64")
	liveWhole(t, "team:5")

	// Only leftovers: a tag and its images removed by hand, the layers stay.
	sh(`cd /srv/reg/data/docker/registry/v2/repositories/team/app/_manifests && sudo rm -rf tags/3
keep=$(sudo cat tags/4/current/link | cut -d: -f2); for d in $(sudo ls revisions/sha256); do sudo grep -q $d /srv/reg/data/docker/registry/v2/blobs/sha256/$(echo $keep | cut -c1-2)/$keep/data || [ $d = $keep ] || sudo rm -rf revisions/sha256/$d; done`)
	v = scan()
	if g := v.Registries[0].Garbage; len(v.Registries) != 1 || g < 3_000_000 || g > 3_500_000 {
		t.Fatalf("garbage: %+v", v.Registries)
	}
	if res := clean(CleanupRequest{Registries: []CleanupRegistryPick{{Container: "store"}}}); len(res.Errors) != 0 || res.Freed < 3_000_000 || res.Freed > 3_500_000 {
		t.Errorf("garbage: %+v", res)
	}
	if v = scan(); v.Registries[0].Garbage > 100_000 {
		t.Errorf("garbage is still there: %d", v.Registries[0].Garbage)
	}
	sh(liveUp)
	liveWhole(t, "team/app:4")

	// One file of a kept version is lost. The rest of the version must not
	// follow it, and the user has to hear about it.
	sh(`cd /srv/reg/data/docker/registry/v2; i=$(sudo cat repositories/team/_manifests/tags/5/current/link | cut -d: -f2); d=$(sudo jq -r '.manifests[0].digest' blobs/sha256/$(echo $i | cut -c1-2)/$i/data | cut -d: -f2); f=blobs/sha256/$(echo $d | cut -c1-2)/$d; sudo mv $f /srv/reg/broken; echo $f | sudo tee /srv/reg/where`)
	res = clean(all(scan(), 1))
	t.Logf("damaged: %+v", res)
	if len(res.Errors) != 1 || !strings.Contains(res.Errors[0], "повреждена одна из версий team,") || res.Freed > 1_000_000 {
		t.Errorf("damaged: %+v", res)
	}
	sh(liveUp)
	sh("cd /srv/reg/data/docker/registry/v2; sudo mv /srv/reg/broken $(cat /srv/reg/where)")
	liveWhole(t, "team/app:4")
	liveWhole(t, "team:5")
	if got := tags("team"); got != "1 5" {
		t.Errorf("tags after the damage: %s", got)
	}
	// Mended, it can be cleaned.
	if res = clean(all(scan(), 1)); len(res.Errors) != 0 || res.Freed < 3_000_000 {
		t.Errorf("after mending: %+v", res)
	}
	sh(liveUp)
	liveWhole(t, "team:5")
	liveWhole(t, "team:1")

	// Swarm would start a second registry over the same files: not offered.
	sh("docker swarm init --advertise-addr 127.0.0.1 >/dev/null; docker service create -q --detach --name sreg --mount type=volume,src=sreg,dst=/var/lib/registry -p 5001:5000 " + os.Getenv("BASTION_CLEANUP_REGISTRY"))
	sh("for i in $(seq 60); do docker ps -qf name=sreg | grep -q . && break; sleep 1; done; docker exec $(docker ps -qf name=sreg) mkdir -p /var/lib/registry/docker/registry/v2/repositories")
	if v = scan(); len(v.Registries) != 1 || v.Registries[0].Container != "store" {
		t.Errorf("swarm: %+v", v.Registries)
	}
	if left := sh("sudo ls /run | grep -c bastion || true"); left != "0" {
		t.Errorf("%s temporary files are left in /run", left)
	}
}

// TestCleanupOldDocker runs the same scripts inside other versions of Docker.
// Their system is Alpine: busybox instead of the usual tools.
func TestCleanupOldDocker(t *testing.T) {
	ver := os.Getenv("BASTION_CLEANUP_DIND")
	if ver == "" || os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("only for a throwaway CI machine")
	}
	liveSh(t, "docker run -d --privileged --name dind -e DOCKER_TLS_CERTDIR= docker:"+ver+"-dind --insecure-registry localhost:5000; for i in $(seq 60); do docker exec dind docker info >/dev/null 2>&1 && exit 0; sleep 0.5; done; docker logs --tail 20 dind; exit 1")
	in := func(script string) string {
		t.Helper()
		cmd := exec.Command("docker", "exec", "-i", "dind", "sh", "-s")
		cmd.Stdin = strings.NewReader(script)
		var errb strings.Builder
		cmd.Stderr = &errb
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%v: %s%s", err, out, errb.String())
		}
		return string(out)
	}
	in(`set -e
docker run -d --name store --restart always -p 127.0.0.1:5000:5000 registry:2 >/dev/null 2>&1
docker pull -q alpine:3.22; docker pull -q busybox:1.36; docker tag busybox:1.36 busybox:again
for i in 1 2 3 4; do
  mkdir -p /b; head -c 3000000 /dev/urandom > /b/own; printf 'FROM alpine:3.22\nCOPY own /own\n' > /b/Dockerfile
  docker build -q -t localhost:5000/app:$i /b; docker push localhost:5000/app:$i >/dev/null; sleep 1
done
docker create --name uses localhost:5000/app:1 true`)
	scan := func() CleanupView {
		t.Helper()
		out := in(cleanupScript + "\nscan\n")
		if !strings.HasSuffix(strings.TrimSpace(out), "@@@ end") {
			t.Fatal(out)
		}
		return parseCleanup(out)
	}
	v := scan()
	t.Logf("%s: %+v", ver, v)
	if v.ImagesErr || len(v.Registries) != 1 {
		t.Fatal("nothing found")
	}
	req := CleanupRequest{Keep: 1, Cache: true, Registries: []CleanupRegistryPick{{Container: "store", Repos: []CleanupRepoPick{{Repo: "app", Tags: []string{"2", "3"}}}}}}
	for _, im := range v.Images {
		req.Images = append(req.Images, im.targets()...)
	}
	if got := strings.Join(req.Images, " "); !strings.Contains(got, "busybox:1.36") || !strings.Contains(got, "busybox:again") || strings.Contains(got, "app:1") || strings.Contains(got, "registry:2") {
		t.Fatalf("unused: %s", got)
	}
	calls, _ := cleanupCalls(v, req)
	res := parseCleanupResult(in(cleanupRun(calls)))
	t.Logf("%+v", res)
	if len(res.Errors) != 0 || res.Freed < 10_000_000 {
		t.Fatalf("%+v", res)
	}
	in(`set -e
for i in $(seq 30); do wget -qO- http://localhost:5000/v2/ >/dev/null 2>&1 && break; sleep 1; done
for i in 1 4; do docker rmi -f localhost:5000/app:$i >/dev/null 2>&1 || true; docker pull -q localhost:5000/app:$i; done
! docker pull -q localhost:5000/app:2 2>/dev/null; ! docker pull -q localhost:5000/app:3 2>/dev/null
! docker image inspect busybox:1.36 >/dev/null 2>&1`)
	if v = scan(); len(planFor(t, v.Registries[0], 1).Repos) != 0 {
		t.Errorf("left: %+v", v.Registries)
	}
}
