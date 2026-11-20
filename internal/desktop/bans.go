package desktop

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"bastion/internal/inventory"
	"bastion/internal/journal"
	"bastion/internal/sshx"
)

// BannedIP is one address fail2ban is blocking right now.
type BannedIP struct {
	IP    string     `json:"ip"`
	Until *time.Time `json:"until,omitempty"`
	You   string     `json:"you,omitempty"` // "seen" (the address the server sees for Bastion) | "real" (your real address)
}

// Jail is one fail2ban jail.
type Jail struct {
	Name        string     `json:"name"`
	Banned      []BannedIP `json:"banned"`
	TotalBanned int        `json:"total_banned"`
	Failed      int        `json:"failed"`
	TotalFailed int        `json:"total_failed"`
	Ignore      []string   `json:"ignore"`
	BanTime     string     `json:"ban_time,omitempty"` // human
}

// BansView is the fail2ban block.
type BansView struct {
	Installed bool      `json:"installed"`
	Running   bool      `json:"running"`
	Error     string    `json:"error,omitempty"`
	Jails     []Jail    `json:"jails"`
	SeenIP    string    `json:"seen_ip,omitempty"` // how the server sees Bastion now
	ViaTor    bool      `json:"via_tor"`
	At        time.Time `json:"at"`
}

const bansScript = `
if ! has fail2ban-client; then sec missing; exit 0; fi
sec ping
fail2ban-client ping 2>&1
J=$(fail2ban-client status 2>/dev/null | sed -n 's/.*Jail list:[[:space:]]*//p' | tr ',' ' ')
for j in $J; do
  sec "jail $j"
  fail2ban-client status "$j" 2>/dev/null
  sec "ignore $j"
  fail2ban-client get "$j" ignoreip 2>/dev/null
  sec "bantime $j"
  fail2ban-client get "$j" bantime 2>/dev/null
  sec "times $j"
  fail2ban-client get "$j" banip --with-time 2>/dev/null
done
`

var (
	reJailField = regexp.MustCompile(`(Currently failed|Total failed|Currently banned|Total banned|Banned IP list):\s*(.*)$`)
	reIPish     = regexp.MustCompile(`^[0-9a-fA-F:.]+(/\d+)?$`)
)

// Bans lists jails and banned addresses.
func (a *App) Bans(id string) (BansView, error) {
	secs, err := a.probe(id, bansScript, 45*time.Second)
	if err != nil {
		return BansView{}, err
	}
	a.mu.Lock()
	s := a.sess(id)
	v := BansView{Jails: []Jail{}, At: time.Now(), ViaTor: s.route.UsesTor()}
	if s.routeInfo != nil {
		v.SeenIP = s.routeInfo.SeenIP
	}
	a.mu.Unlock()
	a.ipc.mu.Lock()
	realIP := a.ipc.ip
	a.ipc.mu.Unlock()
	parseBans(secs, &v, realIP)
	return v, nil
}

func parseBans(secs map[string]string, v *BansView, realIP string) {
	if _, missing := secs["missing"]; missing {
		return
	}
	v.Installed = true
	ping := strings.TrimSpace(secs["ping"])
	v.Running = strings.Contains(ping, "pong")
	if !v.Running {
		v.Error = ping
		return
	}
	for name, body := range secs {
		if !strings.HasPrefix(name, "jail ") {
			continue
		}
		j := Jail{Name: strings.TrimPrefix(name, "jail "), Banned: []BannedIP{}, Ignore: []string{}}
		for _, ln := range strings.Split(body, "\n") {
			m := reJailField.FindStringSubmatch(ln)
			if m == nil {
				continue
			}
			val := strings.TrimSpace(m[2])
			switch m[1] {
			case "Currently failed":
				j.Failed, _ = strconv.Atoi(val)
			case "Total failed":
				j.TotalFailed, _ = strconv.Atoi(val)
			case "Total banned":
				j.TotalBanned, _ = strconv.Atoi(val)
			case "Banned IP list":
				for _, ip := range strings.Fields(val) {
					b := BannedIP{IP: ip}
					switch ip {
					case v.SeenIP:
						b.You = "seen"
					case realIP:
						b.You = "real"
					}
					j.Banned = append(j.Banned, b)
				}
			}
		}
		for _, ln := range strings.Split(secs["ignore "+j.Name], "\n") {
			for _, f := range strings.Fields(strings.TrimLeft(strings.TrimSpace(ln), "|`-")) {
				if reIPish.MatchString(f) && strings.ContainsAny(f, ".:") {
					j.Ignore = append(j.Ignore, f)
				}
			}
		}
		if n, err := strconv.Atoi(strings.TrimSpace(secs["bantime "+j.Name])); err == nil {
			j.BanTime = humanSeconds(n)
		}
		// "1.2.3.4 \t2026-11-20 10:00:00 + 600 = 2026-11-20 10:10:00"
		until := map[string]time.Time{}
		for _, ln := range nonEmptyLines(secs["times "+j.Name]) {
			f := strings.Fields(ln)
			if len(f) < 2 {
				continue
			}
			if i := strings.LastIndex(ln, "= "); i >= 0 {
				if t, err := time.ParseInLocation("2006-01-02 15:04:05", strings.TrimSpace(ln[i+2:]), time.Local); err == nil {
					until[f[0]] = t
				}
			}
		}
		for i := range j.Banned {
			if t, ok := until[j.Banned[i].IP]; ok {
				tt := t
				j.Banned[i].Until = &tt
			}
		}
		v.Jails = append(v.Jails, j)
	}
	sortJails(v.Jails)
}

func sortJails(js []Jail) {
	for i := 1; i < len(js); i++ {
		for k := i; k > 0 && jailLess(js[k], js[k-1]); k-- {
			js[k], js[k-1] = js[k-1], js[k]
		}
	}
}

func jailLess(a, b Jail) bool {
	if (a.Name == "sshd") != (b.Name == "sshd") {
		return a.Name == "sshd"
	}
	return a.Name < b.Name
}

func humanSeconds(n int) string {
	switch {
	case n < 0:
		return "навсегда"
	case n%86400 == 0 && n >= 86400:
		return fmt.Sprintf("%d сут.", n/86400)
	case n%3600 == 0 && n >= 3600:
		return fmt.Sprintf("%d ч", n/3600)
	case n%60 == 0 && n >= 60:
		return fmt.Sprintf("%d мин", n/60)
	}
	return fmt.Sprintf("%d с", n)
}

var reJailName = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// Unban lifts a ban in one jail (or every jail when jail is "").
func (a *App) Unban(id, jail, ip string) error {
	if net.ParseIP(ip) == nil {
		return fmt.Errorf("%q — не IP-адрес", ip)
	}
	var cmd string
	if jail == "" {
		cmd = "fail2ban-client unban " + ip
	} else {
		if !reJailName.MatchString(jail) {
			return fmt.Errorf("недопустимое имя правила %q", jail)
		}
		cmd = "fail2ban-client set " + jail + " unbanip " + ip
	}
	c, err := a.client(id)
	if err != nil {
		return err
	}
	r, err := a.runOp(id, c.Sudo(cmd), 30*time.Second)
	if err != nil {
		return err
	}
	if r.Code != 0 {
		return opError("Не удалось снять блокировку", r)
	}
	a.journalFor(id, "unban", fmt.Sprintf("%s разблокирован (%s)", ip, orAll(jail)))
	return nil
}

func orAll(j string) string {
	if j == "" {
		return "во всех правилах"
	}
	return "правило " + j
}

// WhitelistIP makes fail2ban never ban an address: at once (addignoreip) and
// after restarts (a jail.d file that extends ignoreip). A Tor exit address is
// refused: everyone using that exit would get a free pass.
func (a *App) WhitelistIP(id, ip string) error {
	pip := net.ParseIP(ip)
	if pip == nil {
		return fmt.Errorf("%q — не IP-адрес", ip)
	}
	ip = pip.String()
	a.mu.Lock()
	s := a.sess(id)
	if s == nil {
		a.mu.Unlock()
		return inventory.ErrNotFound
	}
	viaTor := s.route.UsesTor()
	seen := ""
	if s.routeInfo != nil {
		seen = s.routeInfo.SeenIP
	}
	a.mu.Unlock()
	if viaTor && ip == seen {
		return &sshx.UserError{Msg: "Это адрес выходного узла Tor, а не ваш.", Hint: "Через этот узел ходят тысячи людей: если внести его в исключения, подбирать пароли с него сможет кто угодно. Снимите блокировку, не добавляя адрес в исключения."}
	}
	v, err := a.Bans(id)
	if err != nil {
		return err
	}
	if !v.Running {
		return fmt.Errorf("fail2ban не работает")
	}
	var b strings.Builder
	b.WriteString("set -e\nf=/etc/fail2ban/jail.d/zz-bastion-whitelist.local\n")
	b.WriteString("touch \"$f\"; cp -p \"$f\" \"$f.bak\"\n")
	b.WriteString("{ echo '# Bastion: адреса, которые fail2ban никогда не блокирует'\n")
	for _, j := range v.Jails {
		ips := []string{}
		for _, x := range j.Ignore {
			if x != ip {
				ips = append(ips, x)
			}
		}
		ips = append(ips, ip)
		// keep what was in our file before for this jail, plus the new address
		// Jail names and addresses come from the server: quoted, never expanded.
		fmt.Fprintf(&b, "  echo %s; echo %s; echo\n", sshx.ShellQuote("["+j.Name+"]"), sshx.ShellQuote("ignoreip = "+strings.Join(ips, " ")))
	}
	b.WriteString("} > \"$f.new\"\nmv \"$f.new\" \"$f\"\n")
	b.WriteString("if ! fail2ban-client -t >/dev/null 2>&1; then mv \"$f.bak\" \"$f\"; echo 'проверка настроек fail2ban не прошла, файл возвращён' >&2; exit 4; fi\nrm -f \"$f.bak\"\n")
	for _, j := range v.Jails {
		fmt.Fprintf(&b, "fail2ban-client set %s addignoreip %s >/dev/null\n", sshx.ShellQuote(j.Name), ip)
		fmt.Fprintf(&b, "fail2ban-client set %s unbanip %s >/dev/null 2>&1 || true\n", sshx.ShellQuote(j.Name), ip)
	}
	c, err := a.client(id)
	if err != nil {
		return err
	}
	r, err := a.runOp(id, c.Sudo(b.String()), time.Minute)
	if err != nil {
		return err
	}
	if r.Code != 0 {
		return opError("Не удалось добавить адрес в исключения", r)
	}
	a.journalFor(id, "whitelist", ip+" добавлен в исключения fail2ban")
	return nil
}

func (a *App) journalFor(id, event, detail string) {
	a.mu.Lock()
	s := a.sess(id)
	name, route := "", ""
	if s != nil {
		name, route = s.server.Name, s.route.String()
	}
	a.mu.Unlock()
	_ = a.journal.Append(journal.Entry{Server: name, ServerID: id, Event: event, Detail: detail, Route: route})
}
