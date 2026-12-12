package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"bastion/internal/journal"
	"bastion/internal/sshx"
)

// DockerLimits is what a container may use. Zero means "no limit" everywhere
// except SwapMB, where 0 is "no swap at all" and -1 is "no limit".
type DockerLimits struct {
	MemoryMB int64   `json:"memory_mb"`
	SwapMB   int64   `json:"swap_mb"` // on top of MemoryMB
	CPUs     float64 `json:"cpus"`
	Pids     int64   `json:"pids"`
}

// DockerLimitsView is the current limits plus what the server itself has.
type DockerLimitsView struct {
	Limits    DockerLimits `json:"limits"`
	HostMemMB int64        `json:"host_mem_mb"`
	HostCPUs  int          `json:"host_cpus"`
	// Managed names the tool that recreates this container on deploy
	// ("coolify" | "compose"), which resets limits set here.
	Managed string `json:"managed,omitempty"`
	// Coolify is set for Coolify's containers: whether the limits can also
	// be stored there, so that a deploy keeps them.
	Coolify *CoolifyLimits `json:"coolify,omitempty"`
}

// limitState adds what only the command builder needs.
type limitState struct {
	DockerLimitsView
	hostMemBytes int64
	labels       map[string]string
	quota        bool  // CPU is limited by quota/period, not by NanoCpus
	period       int64 // CPU period in microseconds
}

const mib = 1024 * 1024

// limitsScript prints the container's HostConfig and labels as JSON on one
// line (tab between them; JSON escapes tabs), then the host's CPUs and memory
// as Docker itself counts them.
func limitsScript(name string) string {
	return `export LC_ALL=C
PATH="$PATH:/usr/sbin:/sbin:/usr/local/sbin:/usr/local/bin"
docker inspect --type container --format '{{json .HostConfig}}	{{json .Config.Labels}}' ` + sshx.ShellQuote(name) + ` || exit 1
docker info --format '{{.NCPU}}	{{.MemTotal}}' 2>/dev/null || true
`
}

func parseLimits(out string) (limitState, error) {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	parts := strings.SplitN(lines[0], "\t", 2)
	var hc struct {
		Memory     int64
		MemorySwap int64
		NanoCpus   int64
		CpuQuota   int64
		CpuPeriod  int64
		PidsLimit  *int64
	}
	if err := json.Unmarshal([]byte(parts[0]), &hc); err != nil {
		return limitState{}, fmt.Errorf("не удалось разобрать ответ Docker: %w", err)
	}
	var st limitState
	if len(parts) == 2 {
		st.labels = map[string]string{}
		_ = json.Unmarshal([]byte(parts[1]), &st.labels)
		for k := range st.labels {
			if strings.HasPrefix(k, "coolify.") {
				st.Managed = "coolify"
				break
			}
			if k == "com.docker.compose.project" {
				st.Managed = "compose"
			}
		}
	}
	if len(lines) > 1 {
		f := strings.Split(strings.TrimSpace(lines[1]), "\t")
		if len(f) == 2 {
			st.HostCPUs, _ = strconv.Atoi(f[0])
			st.hostMemBytes, _ = strconv.ParseInt(f[1], 10, 64)
			st.HostMemMB = st.hostMemBytes / mib
		}
	}

	// A limit as large as the whole server is no limit: that is also how
	// this code lifts one, see limitArgs.
	l := &st.Limits
	if hc.Memory > 0 && (st.hostMemBytes == 0 || hc.Memory < st.hostMemBytes) {
		l.MemoryMB = int64(math.Round(float64(hc.Memory) / mib))
		switch {
		case hc.MemorySwap < 0:
			l.SwapMB = -1
		case hc.MemorySwap == 0: // not recorded: Docker's default is as much again
			l.SwapMB = l.MemoryMB
		case hc.MemorySwap > hc.Memory:
			l.SwapMB = int64(math.Round(float64(hc.MemorySwap-hc.Memory) / mib))
		}
	} else {
		l.SwapMB = -1
	}
	st.period = hc.CpuPeriod
	if st.period <= 0 {
		st.period = 100000
	}
	cpus := 0.0
	if hc.NanoCpus > 0 {
		cpus = float64(hc.NanoCpus) / 1e9
	} else if hc.CpuQuota > 0 {
		st.quota = true
		cpus = float64(hc.CpuQuota) / float64(st.period)
	}
	cpus = math.Round(cpus*100) / 100
	if st.HostCPUs == 0 || cpus < float64(st.HostCPUs) {
		l.CPUs = cpus
	}
	if hc.PidsLimit != nil && *hc.PidsLimit > 0 {
		l.Pids = *hc.PidsLimit
	}
	return st, nil
}

// limitArgs turns the wanted limits into `docker update` flags, only for what
// differs from the current state. The second value says it in plain words for
// the journal.
//
// `docker update` reads 0 as "leave as is", so a memory or CPU limit cannot be
// removed outright: it is raised to everything the server has instead.
func limitArgs(cur limitState, want DockerLimits) ([]string, string, error) {
	if want.MemoryMB < 0 || want.SwapMB < -1 || want.CPUs < 0 || want.Pids < 0 {
		return nil, "", errors.New("лимит не может быть отрицательным")
	}
	if want.MemoryMB > 0 && want.MemoryMB < 6 {
		return nil, "", errors.New("Docker не принимает лимит памяти меньше 6 МБ")
	}
	if want.CPUs > 0 && want.CPUs < 0.01 {
		return nil, "", errors.New("лимит процессора не может быть меньше 0.01 ядра")
	}
	if cur.HostCPUs > 0 && want.CPUs > float64(cur.HostCPUs) {
		return nil, "", fmt.Errorf("на сервере только %d ядер процессора: больше выдать нельзя", cur.HostCPUs)
	}
	want.CPUs = math.Round(want.CPUs*100) / 100
	if cur.HostCPUs > 0 && want.CPUs >= float64(cur.HostCPUs) {
		want.CPUs = 0
	}
	if cur.HostMemMB > 0 && want.MemoryMB >= cur.HostMemMB {
		want.MemoryMB = 0
	}
	if want.MemoryMB == 0 {
		want.SwapMB = -1
	}

	var args, said []string
	have := cur.Limits
	if want.MemoryMB != have.MemoryMB || want.SwapMB != have.SwapMB {
		// Memory and memory+swap always go together: Docker refuses a memory
		// limit above the total it remembers from before.
		switch {
		case want.MemoryMB == 0:
			if cur.hostMemBytes <= 0 {
				return nil, "", errors.New("не удалось узнать, сколько памяти на сервере, чтобы снять лимит")
			}
			args = append(args, "--memory", strconv.FormatInt(cur.hostMemBytes, 10), "--memory-swap", "-1")
			said = append(said, "память без лимита")
		case want.SwapMB < 0:
			args = append(args, "--memory", fmt.Sprintf("%dm", want.MemoryMB), "--memory-swap", "-1")
			said = append(said, fmt.Sprintf("память %d МБ, подкачка без лимита", want.MemoryMB))
		default:
			args = append(args, "--memory", fmt.Sprintf("%dm", want.MemoryMB), "--memory-swap", fmt.Sprintf("%dm", want.MemoryMB+want.SwapMB))
			said = append(said, fmt.Sprintf("память %d МБ, подкачка %d МБ", want.MemoryMB, want.SwapMB))
		}
	}
	if math.Abs(want.CPUs-have.CPUs) > 0.005 {
		v := want.CPUs
		if v == 0 {
			if cur.HostCPUs <= 0 {
				return nil, "", errors.New("не удалось узнать, сколько ядер на сервере, чтобы снять лимит")
			}
			v = float64(cur.HostCPUs)
			said = append(said, "процессор без лимита")
		} else {
			said = append(said, "ядер процессора: "+strconv.FormatFloat(v, 'f', -1, 64))
		}
		// Docker refuses --cpus on a container created with a CPU quota.
		if cur.quota {
			args = append(args, "--cpu-quota", strconv.FormatInt(int64(math.Round(v*float64(cur.period))), 10))
		} else {
			args = append(args, "--cpus", strconv.FormatFloat(v, 'f', 2, 64))
		}
	}
	if want.Pids != have.Pids {
		if want.Pids == 0 {
			args = append(args, "--pids-limit", "-1")
			said = append(said, "процессы без лимита")
		} else {
			args = append(args, "--pids-limit", strconv.FormatInt(want.Pids, 10))
			said = append(said, fmt.Sprintf("процессов не больше %d", want.Pids))
		}
	}
	return args, strings.Join(said, "; "), nil
}

func (a *App) readLimits(ctx context.Context, c *sshx.Client, name string) (limitState, error) {
	if !dockerName.MatchString(name) {
		return limitState{}, errors.New("некорректное имя контейнера")
	}
	r, err := c.RunInput(ctx, c.Sudo("sh -s"), []byte(limitsScript(name)))
	if err != nil {
		return limitState{}, err
	}
	if r.Code != 0 {
		return limitState{}, &sshx.UserError{Msg: "Docker не показал настройки контейнера.", Raw: strings.TrimSpace(r.Stderr + r.Stdout)}
	}
	return parseLimits(r.Stdout)
}

// DockerLimits reads how much memory, CPU and processes a container may use.
func (a *App) DockerLimits(id, name string) (DockerLimitsView, error) {
	c, err := a.client(id)
	if err != nil {
		return DockerLimitsView{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st, err := a.readLimits(ctx, c, name)
	if err == nil && st.Managed == "coolify" {
		cl, _ := coolifyProbe(ctx, c, st.labels, name, st.Limits)
		st.Coolify = &cl
	}
	return st.DockerLimitsView, err
}

// DockerSetLimits changes a container's limits in place (docker update): the
// container keeps running. With coolify set, the resulting limits are also
// stored in Coolify so that its next deploy keeps them. It returns the limits
// as Docker reports them after.
func (a *App) DockerSetLimits(id, name string, want DockerLimits, coolify bool) (DockerLimitsView, error) {
	c, err := a.client(id)
	if err != nil {
		return DockerLimitsView{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cur, err := a.readLimits(ctx, c, name)
	if err != nil {
		return DockerLimitsView{}, err
	}
	args, said, err := limitArgs(cur, want)
	if err != nil {
		return DockerLimitsView{}, err
	}
	a.mu.Lock()
	server := ""
	if s := a.sess(id); s != nil {
		server = s.server.Name
	}
	a.mu.Unlock()
	note := func(detail string) {
		_ = a.journal.Append(journal.Entry{Server: server, ServerID: id, Event: "docker", Detail: "лимиты " + name + ": " + detail})
	}

	now := cur
	if len(args) > 0 {
		cmd := "docker update"
		for _, s := range args {
			cmd += " " + sshx.ShellQuote(s)
		}
		cmd += " " + sshx.ShellQuote(name)
		r, err := c.Run(ctx, c.Sudo(cmd)+" 2>&1")
		if err != nil || r.Code != 0 {
			detail := strings.TrimSpace(r.Stdout + r.Stderr)
			if detail == "" && err != nil {
				detail = err.Error()
			}
			note("ошибка: " + detail)
			return DockerLimitsView{}, &sshx.UserError{Msg: "Docker не принял новые лимиты.", Hint: "Прежние лимиты остались в силе.", Raw: detail}
		}
		note(said)
		if now, err = a.readLimits(ctx, c, name); err != nil {
			return DockerLimitsView{}, err
		}
	}
	if now.Managed != "coolify" {
		return now.DockerLimitsView, nil
	}
	cl, target := coolifyProbe(ctx, c, now.labels, name, now.Limits)
	if coolify && cl.Can && !cl.Same {
		if err := coolifyStore(ctx, c, target, now.Limits); err != nil {
			note("в Coolify записать не удалось: " + err.Error())
			return DockerLimitsView{}, &sshx.UserError{Msg: "Записать лимиты в Coolify не удалось.", Hint: "У самого контейнера они уже изменены, но после следующего деплоя вернутся прежние.", Raw: err.Error()}
		}
		cl.Memory, cl.Swap, cl.CPUs = coolifyValues(now.Limits)
		cl.Same = true
		note("записаны в Coolify: память " + cl.Memory + ", память с подкачкой " + cl.Swap + ", процессор " + cl.CPUs)
	}
	now.Coolify = &cl
	return now.DockerLimitsView, nil
}
