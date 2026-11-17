package desktop

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"bastion/internal/journal"
	"bastion/internal/sshx"
)

// DockerContainer is one row of `docker ps -a`, joined with `docker stats`.
type DockerContainer struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Image   string `json:"image"`
	State   string `json:"state"`  // running | exited | paused | created | restarting
	Status  string `json:"status"` // "Up 3 hours", "Exited (0) 2 days ago"
	Ports   string `json:"ports,omitempty"`
	Created string `json:"created,omitempty"`
	CPU     string `json:"cpu,omitempty"` // "0.15%"
	Mem     string `json:"mem,omitempty"` // "12MiB / 1.9GiB"
	MemPct  string `json:"mem_pct,omitempty"`
}

// DockerImage is one row of `docker images`.
type DockerImage struct {
	Repo    string `json:"repo"`
	Tag     string `json:"tag"`
	ID      string `json:"id"`
	Size    string `json:"size"`
	Created string `json:"created"`
}

// DockerView is everything the Docker tab shows, collected in one SSH command.
type DockerView struct {
	Available  bool              `json:"available"` // docker binary present and the daemon answers
	Version    string            `json:"version,omitempty"`
	Error      string            `json:"error,omitempty"` // why the daemon did not answer
	Running    int               `json:"running"`
	Containers []DockerContainer `json:"containers"`
	Images     []DockerImage     `json:"images"`
	At         time.Time         `json:"at"`
}

// dockerScript prints sections like the stats probe does. Tabs separate
// fields; docker's own templates never emit tabs.
const dockerScript = `export LC_ALL=C
PATH="$PATH:/usr/sbin:/sbin:/usr/local/sbin:/usr/local/bin"
sec() { printf '@@@ %s\n' "$1"; }
if ! command -v docker >/dev/null 2>&1; then sec missing; sec end; exit 0; fi
sec version
docker version --format '{{.Server.Version}}' 2>&1 || true
sec ps
docker ps -a --format '{{.ID}}	{{.Names}}	{{.Image}}	{{.State}}	{{.Status}}	{{.Ports}}	{{.RunningFor}}' 2>/dev/null || true
sec stats
docker stats --no-stream --format '{{.Name}}	{{.CPUPerc}}	{{.MemUsage}}	{{.MemPerc}}' 2>/dev/null || true
sec images
docker images --format '{{.Repository}}	{{.Tag}}	{{.ID}}	{{.Size}}	{{.CreatedSince}}' 2>/dev/null || true
sec end
`

// Docker lists containers, their live usage and images.
func (a *App) Docker(id string) (DockerView, error) {
	c, err := a.client(id)
	if err != nil {
		return DockerView{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	r, err := c.RunInput(ctx, c.Sudo("sh -s"), []byte(dockerScript))
	if err != nil {
		return DockerView{}, err
	}
	v := parseDocker(r.Stdout)
	v.At = time.Now()
	return v, nil
}

func parseDocker(out string) DockerView {
	secs := map[string]string{}
	cur := ""
	var buf strings.Builder
	for _, ln := range strings.Split(out, "\n") {
		if strings.HasPrefix(ln, "@@@ ") {
			if cur != "" {
				secs[cur] = buf.String()
			}
			cur, buf = strings.TrimPrefix(ln, "@@@ "), strings.Builder{}
			continue
		}
		buf.WriteString(ln)
		buf.WriteByte('\n')
	}
	v := DockerView{Containers: []DockerContainer{}, Images: []DockerImage{}}
	if _, missing := secs["missing"]; missing {
		return v
	}
	ver := strings.TrimSpace(secs["version"])
	if ver == "" || strings.Contains(strings.ToLower(ver), "cannot connect") || strings.Contains(strings.ToLower(ver), "error") || strings.Contains(strings.ToLower(ver), "permission denied") {
		v.Error = ver
		if v.Error == "" {
			v.Error = "docker не отвечает"
		}
		return v
	}
	v.Available, v.Version = true, ver
	usage := map[string][3]string{}
	for _, ln := range strings.Split(secs["stats"], "\n") {
		f := strings.Split(ln, "\t")
		if len(f) >= 4 {
			usage[f[0]] = [3]string{f[1], f[2], f[3]}
		}
	}
	for _, ln := range strings.Split(secs["ps"], "\n") {
		f := strings.Split(ln, "\t")
		if len(f) < 7 || f[0] == "" {
			continue
		}
		ct := DockerContainer{ID: f[0], Name: f[1], Image: f[2], State: f[3], Status: f[4], Ports: f[5], Created: f[6]}
		if u, ok := usage[ct.Name]; ok {
			ct.CPU, ct.Mem, ct.MemPct = u[0], u[1], u[2]
		}
		if ct.State == "running" {
			v.Running++
		}
		v.Containers = append(v.Containers, ct)
	}
	for _, ln := range strings.Split(secs["images"], "\n") {
		f := strings.Split(ln, "\t")
		if len(f) < 5 || f[0] == "" {
			continue
		}
		v.Images = append(v.Images, DockerImage{Repo: f[0], Tag: f[1], ID: f[2], Size: f[3], Created: f[4]})
	}
	return v
}

var dockerName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:/-]*$`)

// dockerActions maps a UI action to the docker verb; the target is appended.
var dockerActions = map[string]string{
	"start":   "start",
	"stop":    "stop",
	"restart": "restart",
	"pause":   "pause",
	"unpause": "unpause",
	"remove":  "rm -f", // stopped or running: the UI asks first
	"rmi":     "rmi",
}

// DockerAction runs one docker verb on a container (or image for rmi) and
// returns docker's output. Prune actions take no target.
func (a *App) DockerAction(id, action, target string) (string, error) {
	c, err := a.client(id)
	if err != nil {
		return "", err
	}
	var cmd string
	switch action {
	case "prune-containers":
		cmd = "docker container prune -f"
	case "prune-images":
		cmd = "docker image prune -f"
	default:
		verb, ok := dockerActions[action]
		if !ok {
			return "", fmt.Errorf("неизвестное действие %q", action)
		}
		if !dockerName.MatchString(target) {
			return "", errors.New("некорректное имя контейнера или образа")
		}
		cmd = "docker " + verb + " " + sshx.ShellQuote(target)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	r, err := c.Run(ctx, c.Sudo(cmd)+" 2>&1")
	out := strings.TrimSpace(r.Stdout + r.Stderr)
	a.mu.Lock()
	s := a.sess(id)
	name := ""
	if s != nil {
		name = s.server.Name
	}
	a.mu.Unlock()
	if err != nil || r.Code != 0 {
		detail := out
		if detail == "" && err != nil {
			detail = err.Error()
		}
		_ = a.journal.Append(journal.Entry{Server: name, ServerID: id, Event: "docker", Detail: action + " " + target + ": ошибка: " + detail})
		return "", &sshx.UserError{Msg: "Docker не выполнил команду.", Raw: detail}
	}
	_ = a.journal.Append(journal.Entry{Server: name, ServerID: id, Event: "docker", Detail: strings.TrimSpace(action + " " + target)})
	return out, nil
}

// DockerLogs returns the last lines of a container's output.
func (a *App) DockerLogs(id, name string, lines int) (string, error) {
	c, err := a.client(id)
	if err != nil {
		return "", err
	}
	if !dockerName.MatchString(name) {
		return "", errors.New("некорректное имя контейнера")
	}
	if lines <= 0 {
		lines = 300
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := c.Run(ctx, c.Sudo("docker logs --tail "+strconv.Itoa(lines)+" --timestamps "+sshx.ShellQuote(name))+" 2>&1")
	if err != nil {
		return "", err
	}
	return r.Stdout, nil
}
