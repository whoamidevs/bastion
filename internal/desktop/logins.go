package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"bastion/internal/transport"
)

// LoginEvent is one successful SSH login from sshd's log.
type LoginEvent struct {
	At      time.Time `json:"at"`
	User    string    `json:"user"`
	IP      string    `json:"ip"`
	Port    int       `json:"port"`
	Method  string    `json:"method"`     // key | password | code | key+code | other
	Raw     string    `json:"method_raw"` // as sshd wrote it
	KeyType string    `json:"key_type,omitempty"`
	KeyFP   string    `json:"key_fp,omitempty"`
	KeyName string    `json:"key_name,omitempty"` // comment of the matching authorized_keys line
	// Origin: bastion (opened by Bastion), yours (a key from this computer, not
	// through Bastion), other (nobody we know), unknown (before Bastion started
	// keeping track).
	Origin string `json:"origin"`
	Local  bool   `json:"local"` // private, loopback or onion-forwarded address
}

// FailedSource is an address that failed to log in, with a count.
type FailedSource struct {
	IP    string `json:"ip"`
	Count int    `json:"count"`
}

// LoginsView is the "Кто заходил" block.
type LoginsView struct {
	Events      []LoginEvent   `json:"events"`
	Failed      []FailedSource `json:"failed"`       // top addresses by failed attempts, last 24 h
	FailedTotal int            `json:"failed_total"` // failed attempts, last 24 h
	Source      string         `json:"source"`       // journal | auth.log | ""
	TrackedFrom *time.Time     `json:"tracked_from,omitempty"`
	Others      int            `json:"others"` // logins not by Bastion and not with a key of this computer
	At          time.Time      `json:"at"`
}

// loginsScript collects accepted/partial auth lines for 30 days and a summary
// of failures for 24 hours. Partial lines carry the key of a two-step login
// (key + code), Accepted lines the final method.
const loginsScript = `
PAT='(Accepted|Partial) [a-z/-]+ for '
sec journal
if has journalctl; then
  journalctl -q --no-pager -o short-iso --since=-30d -t sshd -t sshd-session 2>/dev/null | grep -E "$PAT" | tail -n 600
fi
sec authlog
if [ -z "$(journalctl -q --no-pager -n 1 -t sshd -t sshd-session 2>/dev/null)" ]; then
  for f in /var/log/auth.log.1 /var/log/auth.log /var/log/secure.1 /var/log/secure; do
    [ -r "$f" ] && grep -hE "$PAT" "$f" 2>/dev/null
  done | tail -n 600
fi
sec failed
{
  if has journalctl; then journalctl -q --no-pager --since=-24h -t sshd -t sshd-session 2>/dev/null;
  else cat /var/log/auth.log /var/log/secure 2>/dev/null; fi
} | grep -E 'Failed (password|publickey|keyboard-interactive)|Invalid user|authentication failure' \
  | grep -oE 'from [0-9a-fA-F.:]+' | awk '{print $2}' | sort | uniq -c | sort -rn | head -n 15
sec keys
` + authorizedKeysDump

// authorizedKeysDump prints every user's authorized_keys files as
// "@@k user<TAB>path" headers followed by the file. It honours
// AuthorizedKeysFile from sshd -T (%h, %u, relative paths).
const authorizedKeysDump = `AKF=$(sshd -T 2>/dev/null | awk '$1=="authorizedkeysfile"{ $1=""; print }')
[ -n "$AKF" ] || AKF=".ssh/authorized_keys .ssh/authorized_keys2"
set -f
while IFS=: read -r u _ _ _ _ home _; do
  [ -n "$u" ] || continue
  for p in $AKF; do
    [ "$p" = none ] && continue
    f=$(printf '%s' "$p" | sed "s#%h#$home#g; s#%u#$u#g; s#%%#%#g")
    case "$f" in /*) ;; *) f="$home/$f";; esac
    [ -f "$f" ] || continue
    printf '@@k %s\t%s\n' "$u" "$f"
    cat "$f" 2>/dev/null
    echo
  done
done < /etc/passwd
set +f
`

var (
	reAuthLine = regexp.MustCompile(`(Accepted|Partial) (\S+) for (.+?) from (\S+) port (\d+)(?: ssh2)?(?:: (\S+) (SHA256:\S+))?`)
)

// Logins lists who logged in during the last 30 days.
func (a *App) Logins(id string) (LoginsView, error) {
	secs, err := a.probe(id, loginsScript, 60*time.Second)
	if err != nil {
		return LoginsView{}, err
	}
	a.mu.Lock()
	s := a.sess(id)
	sv := s.server
	a.mu.Unlock()
	now := time.Now()
	v := LoginsView{At: now, Events: []LoginEvent{}, Failed: []FailedSource{}}
	raw := secs["journal"]
	v.Source = "journal"
	if strings.TrimSpace(raw) == "" {
		raw, v.Source = secs["authlog"], "auth.log"
	}
	if strings.TrimSpace(raw) == "" {
		v.Source = ""
	}
	v.Events = parseAuthLines(raw, now)
	v.Failed, v.FailedTotal = parseFailed(secs["failed"])

	names := map[string]string{}
	for _, k := range parseKeysDump(secs["keys"]) {
		if k.FP != "" && names[k.FP] == "" {
			names[k.FP] = k.Comment
		}
	}
	own := a.ownConnsFor(id)
	mine := localKeys(sv)
	if len(own) > 0 {
		t := own[0].At
		v.TrackedFrom = &t
	}
	for i := range v.Events {
		e := &v.Events[i]
		e.KeyName = names[e.KeyFP]
		e.Local = isLocalAddr(e.IP)
		e.Origin = classifyOrigin(*e, own, mine)
		if e.Origin == "other" {
			v.Others++
		}
	}
	return v, nil
}

// classifyOrigin decides whether a login was Bastion's own.
func classifyOrigin(e LoginEvent, own []ownConn, mine map[string]string) string {
	for _, o := range own {
		if o.IP == e.IP && o.Port == e.Port && absDur(o.At.Sub(e.At)) < 10*time.Minute {
			return "bastion"
		}
	}
	if e.KeyFP != "" {
		if _, ok := mine[e.KeyFP]; ok {
			return "yours"
		}
	}
	// Extra sessions (confirmation, key check) through the same Tor circuit
	// come from the same address within minutes of a recorded one.
	for _, o := range own {
		if o.IP == e.IP && absDur(o.At.Sub(e.At)) < 10*time.Minute {
			return "bastion"
		}
	}
	if len(own) == 0 || e.At.Before(own[0].At.Add(-time.Minute)) {
		return "unknown"
	}
	return "other"
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// parseAuthLines turns sshd log lines into login events, newest first. A
// Partial line (first factor) is merged into the Accepted line that follows
// for the same address and port.
func parseAuthLines(raw string, now time.Time) []LoginEvent {
	type partial struct{ typ, fp string }
	partials := map[string]partial{}
	var out []LoginEvent
	for _, ln := range strings.Split(raw, "\n") {
		m := reAuthLine.FindStringSubmatch(ln)
		if m == nil {
			continue
		}
		port, _ := strconv.Atoi(m[5])
		key := m[4] + "|" + m[5]
		if m[1] == "Partial" {
			if m[2] == "publickey" {
				partials[key] = partial{m[6], m[7]}
			}
			continue
		}
		e := LoginEvent{At: parseLogTime(ln, now), User: m[3], IP: m[4], Port: port, Raw: m[2], KeyType: m[6], KeyFP: m[7]}
		switch {
		case m[2] == "publickey":
			e.Method = "key"
		case m[2] == "password":
			e.Method = "password"
		case strings.HasPrefix(m[2], "keyboard-interactive"):
			e.Method = "code"
		default:
			e.Method = "other"
		}
		if p, ok := partials[key]; ok {
			delete(partials, key)
			if e.Method == "code" || e.Method == "password" {
				e.Method = "key+" + e.Method
				e.KeyType, e.KeyFP = p.typ, p.fp
			}
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

var reSyslogTime = regexp.MustCompile(`^([A-Z][a-z]{2})\s+(\d{1,2}) (\d{2}:\d{2}:\d{2})`)

// parseLogTime reads the timestamp at the start of a journal (short-iso) or
// syslog line. Classic syslog has no year: the latest past date is assumed.
func parseLogTime(ln string, now time.Time) time.Time {
	f := strings.Fields(ln)
	if len(f) > 0 {
		for _, layout := range []string{"2006-01-02T15:04:05-0700", "2006-01-02T15:04:05Z07:00", "2006-01-02T15:04:05.999999Z07:00", "2006-01-02T15:04:05.999999-0700"} {
			if t, err := time.Parse(layout, f[0]); err == nil {
				return t
			}
		}
	}
	if m := reSyslogTime.FindStringSubmatch(ln); m != nil {
		t, err := time.ParseInLocation("Jan 2 15:04:05 2006", fmt.Sprintf("%s %s %s %d", m[1], m[2], m[3], now.Year()), time.Local)
		if err == nil {
			if t.After(now.Add(24 * time.Hour)) {
				t = t.AddDate(-1, 0, 0)
			}
			return t
		}
	}
	return time.Time{}
}

func parseFailed(sec string) ([]FailedSource, int) {
	out := []FailedSource{}
	total := 0
	for _, ln := range nonEmptyLines(sec) {
		f := strings.Fields(ln)
		if len(f) != 2 {
			continue
		}
		n, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		total += n
		out = append(out, FailedSource{IP: f[1], Count: n})
	}
	return out, total
}

// isLocalAddr: loopback (an onion service forwards to 127.0.0.1), private
// ranges and CGNAT/VPN overlays.
func isLocalAddr(s string) bool {
	ip := net.ParseIP(s)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	_, cgnat, _ := net.ParseCIDR("100.64.0.0/10")
	return cgnat.Contains(ip)
}

// ---------------------------------------------------------------------------
// Countries (opt-in): the addresses are sent to api.country.is, through the
// server's own route (Tor when the route uses Tor), never with anything else.

type geoCache struct {
	mu sync.Mutex
	m  map[string]string
}

const geoURL = "https://api.country.is/"

// LoginCountries returns ISO country codes for public addresses ("" when
// unknown). Requests go through the server's route so they do not reveal the
// user's own address next to the server's visitors.
func (a *App) LoginCountries(id string, ips []string) (map[string]string, error) {
	a.mu.Lock()
	s := a.sess(id)
	if s == nil {
		a.mu.Unlock()
		return nil, fmt.Errorf("сервер не найден")
	}
	rt, torSocks, timeout, torOnly := s.route, a.settings.TorSocks, a.settings.ConnectTimeout, a.settings.TorOnly
	a.mu.Unlock()
	client := &http.Client{Timeout: 20 * time.Second}
	if prefix := rt.TorPrefix(); prefix != nil {
		// Through the Tor part of the route (also when a jump host follows):
		// the visitors' addresses must not travel next to the user's own.
		hc, err := transport.HTTPClient(prefix, transport.Options{TorSocks: torSocks, ConnectTimeout: timeout, IsolationKey: id + "-geo", TorOnly: torOnly})
		if err != nil {
			return nil, err
		}
		client = hc
	} else if torOnly {
		return nil, transport.CheckRoute(rt, true)
	}
	a.geo.mu.Lock()
	if a.geo.m == nil {
		a.geo.m = map[string]string{}
	}
	a.geo.mu.Unlock()
	out := map[string]string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	seen := map[string]bool{}
	for _, ip := range ips {
		if seen[ip] || net.ParseIP(ip) == nil || isLocalAddr(ip) {
			continue
		}
		seen[ip] = true
		a.geo.mu.Lock()
		cc, ok := a.geo.m[ip]
		a.geo.mu.Unlock()
		if ok {
			out[ip] = cc
			continue
		}
		if len(seen) > 60 {
			break
		}
		wg.Add(1)
		go func(ip string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			cc := lookupCountry(client, ip)
			mu.Lock()
			out[ip] = cc
			mu.Unlock()
			if cc != "" {
				a.geo.mu.Lock()
				a.geo.m[ip] = cc
				a.geo.mu.Unlock()
			}
		}(ip)
	}
	wg.Wait()
	return out, nil
}

func lookupCountry(client *http.Client, ip string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, geoURL+ip, nil)
	req.Header.Set("User-Agent", "bastion")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var v struct {
		Country string `json:"country"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&v) != nil {
		return ""
	}
	return strings.ToUpper(v.Country)
}
