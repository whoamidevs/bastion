package desktop

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ScheduledTask is one thing the server runs on a schedule.
type ScheduledTask struct {
	Kind     string `json:"kind"`   // cron | periodic | timer | at
	Source   string `json:"source"` // file or unit it comes from
	User     string `json:"user,omitempty"`
	Schedule string `json:"schedule"`          // as written
	When     string `json:"when"`              // in plain words
	Command  string `json:"command"`           // what runs
	Next     string `json:"next,omitempty"`    // timers: next run
	Last     string `json:"last,omitempty"`    // timers: last run
	Origin   string `json:"origin"`            // package | admin | bastion | user
	Suspect  string `json:"suspect,omitempty"` // why it looks dangerous, "" when fine
}

// ScheduledView lists cron jobs, periodic scripts, systemd timers and at jobs.
type ScheduledView struct {
	Tasks    []ScheduledTask `json:"tasks"`
	Suspects int             `json:"suspects"`
	At       time.Time       `json:"at"`
}

const scheduledScript = `
sec cron
for f in /etc/crontab /etc/cron.d/*; do
  [ -f "$f" ] || continue
  printf '@@f %s\n' "$f"; cat "$f" 2>/dev/null; echo
done
sec spool
for f in /var/spool/cron/crontabs/* /var/spool/cron/*; do
  [ -f "$f" ] || continue
  printf '@@f %s\n' "$f"; cat "$f" 2>/dev/null; echo
done
sec periodic
for d in hourly daily weekly monthly; do
  for f in /etc/cron.$d/*; do [ -f "$f" ] && printf '%s\t%s\n' "$d" "$f"; done
done
sec owned
if has dpkg; then dpkg -S /etc/cron.d/* /etc/cron.hourly/* /etc/cron.daily/* /etc/cron.weekly/* /etc/cron.monthly/* 2>/dev/null; fi
sec timers
if has systemctl; then
  T=$(systemctl list-timers --all --no-legend --no-pager 2>/dev/null | awk '{print $(NF-1)}' | grep '\.timer$')
  [ -n "$T" ] && systemctl show -p Id -p Description -p NextElapseUSecRealtime -p LastTriggerUSec -p FragmentPath -p Unit -p TimersCalendar -p TimersMonotonic $T 2>/dev/null
fi
sec services
if has systemctl; then
  S=$(systemctl list-timers --all --no-legend --no-pager 2>/dev/null | awk '{print $NF}' | grep '\.service$')
  [ -n "$S" ] && systemctl show -p Id -p ExecStart -p User $S 2>/dev/null
fi
sec atq
if has atq; then
  atq 2>/dev/null | while read -r n rest; do
    printf '@@a %s\t%s\n' "$n" "$rest"
    at -c "$n" 2>/dev/null | tail -n 5
  done
fi
`

// Scheduled lists everything that runs on a schedule.
func (a *App) Scheduled(id string) (ScheduledView, error) {
	secs, err := a.probe(id, scheduledScript, 60*time.Second)
	if err != nil {
		return ScheduledView{}, err
	}
	return buildScheduled(secs, time.Now()), nil
}

func buildScheduled(secs map[string]string, now time.Time) ScheduledView {
	v := ScheduledView{Tasks: []ScheduledTask{}, At: now}
	owned := map[string]bool{}
	for _, ln := range nonEmptyLines(secs["owned"]) {
		if _, p, ok := strings.Cut(ln, ": "); ok {
			for _, x := range strings.Split(p, ", ") {
				owned[strings.TrimSpace(x)] = true
			}
		}
	}
	// cron files: /etc/crontab and /etc/cron.d have a user column
	eachFile(secs["cron"], func(file, body string) {
		for _, t := range parseCrontab(body, file, "") {
			t.Origin = "admin"
			if file == "/etc/crontab" || owned[file] {
				t.Origin = "package"
			}
			v.Tasks = append(v.Tasks, t)
		}
	})
	eachFile(secs["spool"], func(file, body string) {
		for _, t := range parseCrontab(body, file, path.Base(file)) {
			t.Origin = "user"
			v.Tasks = append(v.Tasks, t)
		}
	})
	for _, ln := range nonEmptyLines(secs["periodic"]) {
		d, f, ok := strings.Cut(ln, "\t")
		if !ok {
			continue
		}
		when := map[string]string{"hourly": "каждый час", "daily": "каждый день", "weekly": "каждую неделю", "monthly": "каждый месяц"}[d]
		t := ScheduledTask{Kind: "periodic", Source: f, User: "root", Schedule: "cron." + d, When: when, Command: f, Origin: "admin"}
		if owned[f] {
			t.Origin = "package"
		}
		v.Tasks = append(v.Tasks, t)
	}
	v.Tasks = append(v.Tasks, parseTimers(secs["timers"], secs["services"])...)
	v.Tasks = append(v.Tasks, parseAtq(secs["atq"])...)
	for i := range v.Tasks {
		if v.Tasks[i].Suspect == "" {
			v.Tasks[i].Suspect = suspicious(v.Tasks[i].Command)
		}
		if v.Tasks[i].Suspect != "" {
			v.Suspects++
		}
	}
	rank := map[string]int{"user": 1, "admin": 2, "bastion": 3, "package": 4}
	sort.SliceStable(v.Tasks, func(i, j int) bool {
		si, sj := v.Tasks[i].Suspect != "", v.Tasks[j].Suspect != ""
		if si != sj {
			return si
		}
		return rank[v.Tasks[i].Origin] < rank[v.Tasks[j].Origin]
	})
	return v
}

func eachFile(sec string, fn func(file, body string)) {
	file := ""
	var body strings.Builder
	flush := func() {
		if file != "" {
			fn(file, body.String())
		}
		body.Reset()
	}
	for _, ln := range strings.Split(sec, "\n") {
		if strings.HasPrefix(ln, "@@f ") {
			flush()
			file = strings.TrimPrefix(ln, "@@f ")
			continue
		}
		body.WriteString(ln)
		body.WriteByte('\n')
	}
	flush()
}

var reEnvLine = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\s*=`)

// parseCrontab reads a crontab. user=="" means a system crontab with a user
// column (/etc/crontab, /etc/cron.d); otherwise the per-user format.
func parseCrontab(body, file, user string) []ScheduledTask {
	var out []ScheduledTask
	for _, ln := range strings.Split(body, "\n") {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "#") || reEnvLine.MatchString(t) {
			continue
		}
		f := strings.Fields(t)
		var sched []string
		rest := f
		if strings.HasPrefix(f[0], "@") {
			sched, rest = f[:1], f[1:]
		} else if len(f) >= 6 {
			sched, rest = f[:5], f[5:]
		} else {
			continue
		}
		u := user
		if u == "" {
			if len(rest) < 2 {
				continue
			}
			u, rest = rest[0], rest[1:]
		}
		if len(rest) == 0 {
			continue
		}
		s := strings.Join(sched, " ")
		task := ScheduledTask{Kind: "cron", Source: file, User: u, Schedule: s, When: cronWords(sched), Command: strings.Join(rest, " ")}
		// "test -x /usr/sbin/anacron || ( cd / && run-parts --report /etc/cron.daily )" is the stock line
		if strings.Contains(task.Command, "run-parts") && file == "/etc/crontab" {
			task.Origin = "package"
		}
		out = append(out, task)
	}
	return out
}

var weekdays = map[string]string{"0": "воскресеньям", "7": "воскресеньям", "1": "понедельникам", "2": "вторникам", "3": "средам", "4": "четвергам", "5": "пятницам", "6": "субботам",
	"sun": "воскресеньям", "mon": "понедельникам", "tue": "вторникам", "wed": "средам", "thu": "четвергам", "fri": "пятницам", "sat": "субботам"}

// cronWords translates the common cron schedules into plain Russian.
func cronWords(f []string) string {
	if len(f) == 1 {
		switch f[0] {
		case "@reboot":
			return "при каждой загрузке сервера"
		case "@hourly":
			return "каждый час"
		case "@daily", "@midnight":
			return "каждый день в 00:00"
		case "@weekly":
			return "каждое воскресенье в 00:00"
		case "@monthly":
			return "1-го числа каждого месяца"
		case "@yearly", "@annually":
			return "раз в год, 1 января"
		}
		return f[0]
	}
	if len(f) != 5 {
		return strings.Join(f, " ")
	}
	m, h, dom, mon, dow := f[0], f[1], f[2], f[3], f[4]
	num := func(s string) bool { _, err := strconv.Atoi(s); return err == nil }
	at := func() string {
		hh, _ := strconv.Atoi(h)
		mm, _ := strconv.Atoi(m)
		return fmt.Sprintf("%02d:%02d", hh, mm)
	}
	switch {
	case m == "*" && h == "*" && dom == "*" && mon == "*" && dow == "*":
		return "каждую минуту"
	case strings.HasPrefix(m, "*/") && h == "*" && dom == "*" && mon == "*" && dow == "*":
		return "каждые " + m[2:] + " мин"
	case num(m) && h == "*" && dom == "*" && mon == "*" && dow == "*":
		return fmt.Sprintf("каждый час в :%02s", m)
	case num(m) && strings.HasPrefix(h, "*/") && dom == "*" && mon == "*" && dow == "*":
		return "каждые " + h[2:] + " ч"
	case num(m) && num(h) && dom == "*" && mon == "*" && dow == "*":
		return "каждый день в " + at()
	case num(m) && num(h) && dom == "*" && mon == "*" && weekdays[strings.ToLower(dow)] != "":
		return "по " + weekdays[strings.ToLower(dow)] + " в " + at()
	case num(m) && num(h) && num(dom) && mon == "*" && dow == "*":
		return dom + "-го числа каждого месяца в " + at()
	}
	return strings.Join(f, " ")
}

// parseTimers joins `systemctl show` blocks for timers and their services.
func parseTimers(timers, services string) []ScheduledTask {
	exec := map[string][2]string{} // service → command, user
	for _, blk := range showBlocks(services) {
		cmd := blk["ExecStart"]
		if i := strings.Index(cmd, "argv[]="); i >= 0 {
			cmd = cmd[i+7:]
			if j := strings.Index(cmd, " ;"); j >= 0 {
				cmd = cmd[:j]
			}
		}
		exec[blk["Id"]] = [2]string{strings.TrimSpace(cmd), blk["User"]}
	}
	var out []ScheduledTask
	for _, blk := range showBlocks(timers) {
		id := blk["Id"]
		if id == "" {
			continue
		}
		unit := blk["Unit"]
		e := exec[unit]
		sched := ""
		if c := blk["TimersCalendar"]; c != "" {
			if i := strings.Index(c, "OnCalendar="); i >= 0 {
				sched = c[i+11:]
				if j := strings.Index(sched, " ;"); j >= 0 {
					sched = sched[:j]
				}
			}
		}
		if sched == "" && blk["TimersMonotonic"] != "" {
			sched = "через промежутки времени после загрузки или прошлого запуска"
		}
		t := ScheduledTask{Kind: "timer", Source: id, User: e[1], Schedule: sched, When: calendarWords(sched), Command: e[0], Next: naTime(blk["NextElapseUSecRealtime"]), Last: naTime(blk["LastTriggerUSec"])}
		if t.User == "" {
			t.User = "root"
		}
		if t.Command == "" {
			t.Command = unit
		}
		fp := blk["FragmentPath"]
		switch {
		case strings.HasPrefix(id, "bastion-rollback-"):
			t.Origin = "bastion"
			t.When = "страховка Bastion Terminal: откат изменений, если их не подтвердить"
		case ownCryptUnit(id, t.Command):
			t.Origin = "bastion"
			t.When = "зашифрованная копия в другое место: " + t.When
		case strings.HasPrefix(fp, "/usr/lib/") || strings.HasPrefix(fp, "/lib/"):
			t.Origin = "package"
		case strings.HasPrefix(fp, "/run/"):
			t.Origin = "admin"
		default:
			t.Origin = "admin"
		}
		out = append(out, t)
	}
	return out
}

func naTime(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || s == "n/a" || s == "0" {
		return ""
	}
	return s
}

func calendarWords(s string) string {
	switch strings.TrimSpace(s) {
	case "":
		return ""
	case "hourly", "*-*-* *:00:00":
		return "каждый час"
	case "daily", "*-*-* 00:00:00":
		return "каждый день в 00:00"
	case "weekly", "Mon *-*-* 00:00:00":
		return "каждый понедельник в 00:00"
	case "monthly", "*-*-01 00:00:00":
		return "1-го числа каждого месяца"
	}
	return s
}

// showBlocks splits `systemctl show` output (blank-line separated) into maps.
func showBlocks(s string) []map[string]string {
	var out []map[string]string
	cur := map[string]string{}
	for _, ln := range strings.Split(s, "\n") {
		if strings.TrimSpace(ln) == "" {
			if len(cur) > 0 {
				out = append(out, cur)
				cur = map[string]string{}
			}
			continue
		}
		k, v, ok := strings.Cut(ln, "=")
		if ok {
			if _, dup := cur[k]; dup && k == "Id" {
				out = append(out, cur)
				cur = map[string]string{}
			}
			cur[k] = v
		}
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

func parseAtq(sec string) []ScheduledTask {
	var out []ScheduledTask
	var cur *ScheduledTask
	for _, ln := range strings.Split(sec, "\n") {
		if strings.HasPrefix(ln, "@@a ") {
			if cur != nil {
				out = append(out, *cur)
			}
			n, rest, _ := strings.Cut(strings.TrimPrefix(ln, "@@a "), "\t")
			f := strings.Fields(rest)
			user := ""
			if len(f) > 0 {
				user = f[len(f)-1]
			}
			when := strings.Join(f, " ")
			if len(f) > 2 {
				when = strings.Join(f[:len(f)-2], " ")
			}
			cur = &ScheduledTask{Kind: "at", Source: "задание at №" + n, User: user, Schedule: when, When: "один раз: " + when, Origin: "admin"}
			continue
		}
		t := strings.TrimSpace(ln)
		if cur != nil && t != "" && !strings.HasPrefix(t, "#") && t != "}" && !strings.HasPrefix(t, "marcinDELIMITER") {
			cur.Command = t
			if strings.Contains(t, "bastion") {
				cur.Origin = "bastion"
				cur.When = "страховка Bastion Terminal: " + cur.When
			}
		}
	}
	if cur != nil {
		out = append(out, *cur)
	}
	return out
}

var suspectRules = []struct {
	re  *regexp.Regexp
	why string
}{
	{regexp.MustCompile(`(?i)(curl|wget)[^|;]*\|\s*(sudo\s+)?(ba|da|z)?sh\b`), "скачивает из интернета и сразу запускает — так заражают серверы"},
	{regexp.MustCompile(`(?i)base64\s+(-d|--decode)`), "запускает зашифрованную (base64) команду — так прячут вредоносный код"},
	{regexp.MustCompile(`(?i)(xmrig|minerd|kdevtmpfsi|kinsing|cryptonight|stratum\+tcp|c3pool|nanopool|supportxmr)`), "похоже на майнер криптовалюты"},
	{regexp.MustCompile(`/dev/tcp/|\bnc\b.*\s-e\s|\bbash -i\b|\bsocat\b.*exec`), "открывает удалённый доступ к командной строке (обратное подключение)"},
	{regexp.MustCompile(`(^|[\s;'"])(/tmp/|/var/tmp/|/dev/shm/)`), "запускает файл из временной папки — так обычно делают вирусы"},
	{regexp.MustCompile(`(?i)\b(python[0-9.]*|perl|php)\s+-[ce]\s`), "выполняет программу, записанную прямо в строке задания"},
	{regexp.MustCompile(`\bchattr\s+\+i\b`), "защищает файлы от удаления — частый приём вредоносных программ"},
	{regexp.MustCompile(`authorized_keys`), "меняет ключи входа по SSH"},
}

func suspicious(cmd string) string {
	for _, r := range suspectRules {
		if r.re.MatchString(cmd) {
			return r.why
		}
	}
	return ""
}
