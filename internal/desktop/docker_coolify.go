package desktop

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"bastion/internal/sshx"
)

// Coolify recreates its containers on every deploy from the limits stored in
// its own database, so a `docker update` alone lasts only until then. For
// containers Coolify builds itself (applications and standalone databases)
// the same numbers are written into that database: the coolify-db container
// on this server, table columns limits_memory / limits_memory_swap /
// limits_cpus. Containers described by a compose file inside Coolify ignore
// those columns, so nothing is written for them.

// CoolifyLimits is what Coolify remembers for a container's resource.
type CoolifyLimits struct {
	Can    bool   `json:"can"`           // the limits can be stored in Coolify
	Why    string `json:"why,omitempty"` // plain words when they cannot
	Memory string `json:"memory,omitempty"`
	Swap   string `json:"swap,omitempty"` // memory + swap, as Coolify keeps it
	CPUs   string `json:"cpus,omitempty"`
	Same   bool   `json:"same"` // Coolify already holds the container's limits
}

// coolifyTarget is the one row to update. Both parts are built here from
// validated pieces, never taken from the UI.
type coolifyTarget struct{ table, where string }

var (
	errNoCoolifyDB  = errors.New("no coolify-db container")
	coolifyTable    = regexp.MustCompile(`^standalone_[a-z_]+$`)
	coolifyUUID     = regexp.MustCompile(`^[a-z0-9]+$`)
	coolifySizeExpr = regexp.MustCompile(`^(-?[0-9.]+)\s*([bkmg]?)b?$`)
)

const coolifyNoDBMark = "@@bastion-no-coolify-db"

// coolifySQL runs SQL inside Coolify's own database container. Rows come back
// one per line, fields separated by "|".
func coolifySQL(ctx context.Context, c *sshx.Client, sql string) (string, error) {
	script := `export LC_ALL=C
PATH="$PATH:/usr/sbin:/sbin:/usr/local/sbin:/usr/local/bin"
docker inspect --type container coolify-db >/dev/null 2>&1 || { echo '` + coolifyNoDBMark + `'; exit 0; }
docker exec -i coolify-db sh -c 'exec psql -X -q -At -v ON_ERROR_STOP=1 -U "${POSTGRES_USER:-coolify}" -d "${POSTGRES_DB:-coolify}"' <<'BASTION_SQL'
` + sql + `
BASTION_SQL
`
	r, err := c.RunInput(ctx, c.Sudo("sh -s"), []byte(script))
	if err != nil {
		return "", err
	}
	if strings.Contains(r.Stdout, coolifyNoDBMark) {
		return "", errNoCoolifyDB
	}
	if r.Code != 0 {
		return "", errors.New(strings.TrimSpace(r.Stderr + r.Stdout))
	}
	return strings.TrimSpace(r.Stdout), nil
}

const (
	coolifyWhyCompose = "Этот контейнер описан файлом Docker Compose внутри Coolify. Лимиты для него берутся из самого файла, поэтому записать их в Coolify отсюда нельзя: после деплоя вернутся значения из файла."
	coolifyWhyNoDB    = "База Coolify находится не на этом сервере, поэтому записать лимиты в Coolify отсюда нельзя: после деплоя вернутся его значения."
	coolifyWhyUnknown = "Не удалось найти этот контейнер в базе Coolify, поэтому лимиты действуют только до следующего деплоя."
)

// coolifyProbe finds where Coolify keeps the limits of this container and
// what is stored there now.
func coolifyProbe(ctx context.Context, c *sshx.Client, labels map[string]string, name string, now DockerLimits) (CoolifyLimits, coolifyTarget) {
	no := func(why string) (CoolifyLimits, coolifyTarget) { return CoolifyLimits{Why: why}, coolifyTarget{} }
	const cols = "coalesce(limits_memory::text,''), coalesce(limits_memory_swap::text,''), coalesce(limits_cpus::text,'')"
	var t coolifyTarget
	var row string
	switch labels["coolify.type"] {
	case "application":
		id, err := strconv.ParseInt(labels["coolify.applicationId"], 10, 64)
		if err != nil || id <= 0 {
			return no(coolifyWhyUnknown)
		}
		t = coolifyTarget{"applications", "id = " + strconv.FormatInt(id, 10)}
		out, err := coolifySQL(ctx, c, "SELECT coalesce(build_pack::text,''), "+cols+" FROM applications WHERE "+t.where+";")
		if errors.Is(err, errNoCoolifyDB) {
			return no(coolifyWhyNoDB)
		}
		if err != nil || out == "" {
			return no(coolifyWhyUnknown)
		}
		pack, rest, _ := strings.Cut(strings.Split(out, "\n")[0], "|")
		if pack == "dockercompose" {
			return no(coolifyWhyCompose)
		}
		row = rest
	case "database":
		// A standalone database container is named by its uuid; which table
		// holds it depends on the engine.
		if !coolifyUUID.MatchString(name) {
			return no(coolifyWhyUnknown)
		}
		out, err := coolifySQL(ctx, c, `SELECT table_name FROM information_schema.columns
WHERE table_schema = 'public' AND table_name LIKE 'standalone\_%'
  AND column_name IN ('uuid','limits_memory','limits_memory_swap','limits_cpus')
GROUP BY table_name HAVING count(*) = 4 ORDER BY table_name;`)
		if errors.Is(err, errNoCoolifyDB) {
			return no(coolifyWhyNoDB)
		}
		if err != nil {
			return no(coolifyWhyUnknown)
		}
		var parts []string
		for _, tb := range strings.Fields(out) {
			if coolifyTable.MatchString(tb) {
				parts = append(parts, "SELECT '"+tb+"', "+cols+" FROM "+tb+" WHERE uuid = '"+name+"'")
			}
		}
		if len(parts) == 0 {
			return no(coolifyWhyUnknown)
		}
		out, err = coolifySQL(ctx, c, strings.Join(parts, "\nUNION ALL\n")+";")
		if err != nil || out == "" || strings.Contains(out, "\n") {
			return no(coolifyWhyUnknown)
		}
		tb, rest, _ := strings.Cut(out, "|")
		if !coolifyTable.MatchString(tb) {
			return no(coolifyWhyUnknown)
		}
		t = coolifyTarget{tb, "uuid = '" + name + "'"}
		row = rest
	case "service":
		return no(coolifyWhyCompose)
	default:
		return no(coolifyWhyUnknown)
	}
	f := strings.Split(row, "|")
	if len(f) != 3 {
		return no(coolifyWhyUnknown)
	}
	cl := CoolifyLimits{Can: true, Memory: f[0], Swap: f[1], CPUs: f[2]}
	cl.Same = coolifySame(cl, now)
	return cl, t
}

// coolifyValues is how a container's limits are written in Coolify's fields.
// "0" is Coolify's "not limited"; swap is kept as memory + swap.
func coolifyValues(l DockerLimits) (mem, swap, cpus string) {
	mem, swap, cpus = "0", "0", "0"
	if l.MemoryMB > 0 {
		mem = fmt.Sprintf("%dm", l.MemoryMB)
		if l.SwapMB < 0 {
			swap = "-1"
		} else {
			swap = fmt.Sprintf("%dm", l.MemoryMB+l.SwapMB)
		}
	}
	if l.CPUs > 0 {
		cpus = strconv.FormatFloat(l.CPUs, 'f', -1, 64)
	}
	return
}

// coolifyMB reads a Coolify size field ("512M", "2g", "0", "-1") as megabytes.
func coolifyMB(s string) (int64, bool) {
	m := coolifySizeExpr.FindStringSubmatch(strings.ToLower(strings.TrimSpace(s)))
	if m == nil {
		return 0, strings.TrimSpace(s) == ""
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	if n < 0 {
		return -1, true
	}
	switch m[2] {
	case "g":
		n *= 1024
	case "k":
		n /= 1024
	case "", "b":
		n /= mib
	}
	return int64(math.Round(n)), true
}

func coolifySame(cl CoolifyLimits, now DockerLimits) bool {
	mem, ok1 := coolifyMB(cl.Memory)
	total, ok2 := coolifyMB(cl.Swap)
	cpus, err := strconv.ParseFloat(strings.TrimSpace(cl.CPUs), 64)
	if cl.CPUs == "" {
		cpus, err = 0, nil
	}
	if !ok1 || !ok2 || err != nil || mem != now.MemoryMB || math.Abs(cpus-now.CPUs) > 0.005 {
		return false
	}
	if mem == 0 {
		return true
	}
	if total == 0 { // not set: Docker gives as much swap again
		total = mem * 2
	}
	if now.SwapMB < 0 {
		return total < 0
	}
	return total == mem+now.SwapMB
}

// coolifyStore writes the limits into the one row of t.
func coolifyStore(ctx context.Context, c *sshx.Client, t coolifyTarget, l DockerLimits) error {
	mem, swap, cpus := coolifyValues(l)
	out, err := coolifySQL(ctx, c, fmt.Sprintf(
		"UPDATE %s SET limits_memory = '%s', limits_memory_swap = '%s', limits_cpus = '%s' WHERE %s RETURNING 1;",
		t.table, mem, swap, cpus, t.where))
	if err != nil {
		return err
	}
	rows := 0
	for _, ln := range strings.Split(out, "\n") {
		if strings.TrimSpace(ln) == "1" {
			rows++
		}
	}
	if rows != 1 {
		return fmt.Errorf("в базе Coolify изменилась не одна запись: %q", out)
	}
	return nil
}
