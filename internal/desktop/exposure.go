package desktop

import (
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"bastion/internal/stats"
)

// ExposedPort is a listening port with a verdict: can the internet reach it?
type ExposedPort struct {
	Proto    string `json:"proto"`
	Port     int    `json:"port"`
	Addr     string `json:"addr"`
	Process  string `json:"process"`
	PID      int    `json:"pid,omitempty"`
	Verdict  string `json:"verdict"` // open | limited | closed | local | internal | unknown
	Reason   string `json:"reason"`  // plain words
	Docker   bool   `json:"docker"`  // published by Docker, bypasses ufw
	SSH      bool   `json:"ssh"`
	CanClose bool   `json:"can_close"` // a ufw deny rule would close it
	// Risk for open ports: "expected" (SSH, a web server on 80/443 — open on
	// purpose), "danger" (databases, caches, admin consoles: never public) or "".
	Risk string `json:"risk,omitempty"`
	Note string `json:"note,omitempty"` // why it is expected / dangerous
}

// ExposureView answers "what does the internet see on this server".
type ExposureView struct {
	Firewall string        `json:"firewall"` // ufw | firewalld | iptables | none
	Active   bool          `json:"active"`
	Policy   string        `json:"policy"` // default for incoming: deny | reject | allow | ""
	Note     string        `json:"note,omitempty"`
	Ports    []ExposedPort `json:"ports"`
	Open     int           `json:"open"`   // open and not expected
	Danger   int           `json:"danger"` // open databases and the like
	At       time.Time     `json:"at"`
}

const exposureScript = `
sec listen
ss -Hltnup 2>/dev/null || netstat -ltnup 2>/dev/null
sec ufw
if has ufw; then ufw status verbose 2>/dev/null | head -n 4; fi
sec ufwrules
cat /etc/ufw/user.rules /etc/ufw/user6.rules 2>/dev/null | grep '^### tuple'
sec firewalld
if has firewall-cmd && firewall-cmd --state >/dev/null 2>&1; then
  echo running
  echo "ports: $(firewall-cmd --list-ports 2>/dev/null)"
  for s in $(firewall-cmd --list-services 2>/dev/null); do
    echo "service $s: $(firewall-cmd --permanent --service="$s" --get-ports 2>/dev/null)"
  done
fi
sec iptables
if has iptables; then iptables -S INPUT 2>/dev/null | head -n 80; fi
sec nft
if has nft; then nft list ruleset 2>/dev/null | grep -c 'hook input' ; fi
sec docker
if has docker; then docker ps --format '{{.Names}}	{{.Ports}}' 2>/dev/null; fi
sec sshport
sshd -T 2>/dev/null | awk '$1=="port"{print $2}'
`

// ufwRule is one "### tuple ###" line of ufw's user.rules.
type ufwRule struct {
	action string // allow | deny | reject | limit
	proto  string // tcp | udp | any
	dport  string // "80", "80,443", "6000:6007", "any"
	src    string // "0.0.0.0/0", "::/0", "1.2.3.4"
}

func parseUFWRules(sec string) []ufwRule {
	var out []ufwRule
	for _, ln := range nonEmptyLines(sec) {
		f := strings.Fields(strings.TrimPrefix(ln, "### tuple ###"))
		// action proto dport dst sport src [dapp sapp] direction
		if len(f) < 6 {
			continue
		}
		act := f[0]
		if i := strings.Index(act, "_"); i >= 0 { // allow_log etc.
			act = act[:i]
		}
		if f[len(f)-1] == "out" {
			continue
		}
		out = append(out, ufwRule{action: act, proto: f[1], dport: f[2], src: f[5]})
	}
	return out
}

func portMatches(spec string, port int) bool {
	if spec == "any" {
		return true
	}
	for _, part := range strings.Split(spec, ",") {
		if lo, hi, ok := strings.Cut(part, ":"); ok {
			l, _ := strconv.Atoi(lo)
			h, _ := strconv.Atoi(hi)
			if port >= l && port <= h {
				return true
			}
		} else if n, err := strconv.Atoi(part); err == nil && n == port {
			return true
		}
	}
	return false
}

func anySource(src string) bool { return src == "0.0.0.0/0" || src == "::/0" || src == "any" }

// Exposure checks every listening port against the firewall.
func (a *App) Exposure(id string) (ExposureView, error) {
	secs, err := a.probe(id, exposureScript, 45*time.Second)
	if err != nil {
		return ExposureView{}, err
	}
	a.mu.Lock()
	s := a.sess(id)
	ports := []int{s.server.Port}
	if s.env != nil && s.env.SSHPort > 0 {
		ports = append(ports, s.env.SSHPort)
	}
	a.mu.Unlock()
	return buildExposure(secs, time.Now(), ports...), nil
}

func buildExposure(secs map[string]string, now time.Time, sshPort ...int) ExposureView {
	v := ExposureView{Ports: []ExposedPort{}, At: now, Firewall: "none"}
	sshPorts := map[int]bool{}
	for _, p := range sshPort {
		sshPorts[p] = true
	}
	for _, ln := range nonEmptyLines(secs["sshport"]) {
		if n, err := strconv.Atoi(ln); err == nil {
			sshPorts[n] = true
		}
	}
	ufw := strings.ToLower(secs["ufw"])
	rules := parseUFWRules(secs["ufwrules"])
	fwd := nonEmptyLines(secs["firewalld"])
	fwdPorts := map[string]bool{} // "80/tcp"
	switch {
	case strings.Contains(ufw, "status: active"):
		v.Firewall, v.Active = "ufw", true
		v.Policy = "deny"
		for _, ln := range strings.Split(ufw, "\n") {
			if strings.HasPrefix(ln, "default:") {
				in := strings.TrimSpace(strings.TrimPrefix(ln, "default:"))
				switch {
				case strings.HasPrefix(in, "allow"):
					v.Policy = "allow"
				case strings.HasPrefix(in, "reject"):
					v.Policy = "reject"
				}
			}
		}
	case len(fwd) > 0 && fwd[0] == "running":
		v.Firewall, v.Active, v.Policy = "firewalld", true, "reject"
		for _, ln := range fwd[1:] {
			_, list, _ := strings.Cut(ln, ":")
			for _, p := range strings.Fields(list) {
				fwdPorts[p] = true
			}
		}
	default:
		ipt := nonEmptyLines(secs["iptables"])
		policy, nrules := "", 0
		for _, ln := range ipt {
			if strings.HasPrefix(ln, "-P INPUT ") {
				policy = strings.ToLower(strings.TrimPrefix(ln, "-P INPUT "))
			} else if strings.HasPrefix(ln, "-A INPUT") {
				nrules++
			}
		}
		nftHooks, _ := strconv.Atoi(strings.TrimSpace(secs["nft"]))
		if nrules > 0 || (policy != "" && policy != "accept") || nftHooks > 0 {
			v.Firewall, v.Active = "iptables", true
			v.Note = "Правила фаервола заданы вручную (iptables/nftables). Bastion Terminal не разбирает их полностью — проверьте открытые порты сами или включите ufw."
		} else if strings.Contains(ufw, "status: inactive") {
			v.Firewall = "ufw"
			v.Note = "ufw установлен, но выключен: все порты, которые слушают внешний адрес, видны из интернета."
		} else {
			v.Note = "Фаервол не включён: все порты, которые слушают внешний адрес, видны из интернета."
		}
	}

	dockerPorts := map[string]bool{} // "8080/tcp" published on a public address
	for _, ln := range nonEmptyLines(secs["docker"]) {
		_, ports, _ := strings.Cut(ln, "\t")
		for _, p := range strings.Split(ports, ",") {
			p = strings.TrimSpace(p)
			host, _, ok := strings.Cut(p, "->")
			if !ok {
				continue
			}
			i := strings.LastIndex(host, ":")
			if i < 0 {
				continue
			}
			addr, port := host[:i], host[i+1:]
			if addr == "127.0.0.1" || addr == "[::1]" || addr == "::1" {
				continue
			}
			proto := "tcp"
			if strings.HasSuffix(p, "/udp") {
				proto = "udp"
			}
			dockerPorts[port+"/"+proto] = true
		}
	}

	seen := map[string]bool{}
	for _, lp := range stats.ParseListening(secs["listen"]) {
		key := fmt.Sprintf("%s/%d/%s", lp.Proto, lp.Port, lp.Addr)
		if seen[key] {
			continue
		}
		seen[key] = true
		p := ExposedPort{Proto: lp.Proto, Port: lp.Port, Addr: lp.Addr, Process: lp.Process, PID: lp.PID, SSH: sshPorts[lp.Port] && lp.Proto == "tcp"}
		p.Docker = dockerPorts[fmt.Sprintf("%d/%s", lp.Port, lp.Proto)] || lp.Process == "docker-proxy"
		judgePort(&p, &v, rules, fwdPorts)
		v.Ports = append(v.Ports, p)
	}
	v.Ports = mergeFamilies(v.Ports)
	for i := range v.Ports {
		rateRisk(&v.Ports[i])
	}
	sort.SliceStable(v.Ports, func(i, j int) bool {
		ri, rj := verdictRank(v.Ports[i].Verdict), verdictRank(v.Ports[j].Verdict)
		if ri != rj {
			return ri < rj
		}
		if v.Ports[i].Port != v.Ports[j].Port {
			return v.Ports[i].Port < v.Ports[j].Port
		}
		return v.Ports[i].Proto < v.Ports[j].Proto
	})
	for _, p := range v.Ports {
		if p.Verdict == "open" && p.Risk != "expected" {
			v.Open++
		}
		if p.Risk == "danger" {
			v.Danger++
		}
	}
	return v
}

// mergeFamilies folds the IPv4 and IPv6 sockets of one program on one port
// with the same verdict into one row ("0.0.0.0, [::]").
func mergeFamilies(ps []ExposedPort) []ExposedPort {
	var out []ExposedPort
	idx := map[string]int{}
	for _, p := range ps {
		k := fmt.Sprintf("%s/%d/%s/%s", p.Proto, p.Port, p.Process, p.Verdict)
		if i, ok := idx[k]; ok {
			out[i].Addr += ", " + p.Addr
			continue
		}
		idx[k] = len(out)
		out = append(out, p)
	}
	return out
}

var (
	webServers = map[string]bool{"nginx": true, "apache2": true, "httpd": true, "caddy": true, "haproxy": true, "traefik": true, "envoy": true, "lighttpd": true, "openresty": true}
	privateSvc = map[string]string{
		"redis-server": "Redis", "redis": "Redis", "mysqld": "MySQL", "mariadbd": "MariaDB", "postgres": "PostgreSQL", "mongod": "MongoDB",
		"memcached": "Memcached", "elasticsearch": "Elasticsearch", "java": "", "beam.smp": "RabbitMQ", "clickhouse-serv": "ClickHouse",
		"influxd": "InfluxDB", "etcd": "etcd", "dockerd": "Docker API", "couchdb": "CouchDB", "cassandra": "Cassandra",
	}
	privatePorts = map[int]string{6379: "Redis", 3306: "MySQL", 5432: "PostgreSQL", 27017: "MongoDB", 11211: "Memcached", 9200: "Elasticsearch",
		5672: "RabbitMQ", 15672: "RabbitMQ", 2375: "Docker API", 2376: "Docker API", 2379: "etcd", 8086: "InfluxDB", 9000: "", 5984: "CouchDB", 9042: "Cassandra"}
)

// rateRisk marks open ports that are open on purpose (SSH, web) and the ones
// that should never face the internet (databases, caches, Docker API).
func rateRisk(p *ExposedPort) {
	if p.Verdict != "open" && p.Verdict != "unknown" {
		return
	}
	name := privateSvc[p.Process]
	if name == "" {
		name = privatePorts[p.Port]
	}
	switch {
	case p.SSH:
		p.Risk, p.Note = "expected", "нужен, чтобы вы могли войти"
	case webServers[p.Process] && (p.Port == 80 || p.Port == 443):
		p.Risk, p.Note = "expected", "сайт: так и должно быть"
	case name != "":
		p.Risk, p.Note = "danger", name+" не должен быть виден из интернета: такие порты находят за минуты и взламывают или шифруют данные"
	}
}

func verdictRank(v string) int {
	return map[string]int{"open": 0, "unknown": 1, "limited": 2, "closed": 3, "internal": 4, "local": 5}[v]
}

func judgePort(p *ExposedPort, v *ExposureView, rules []ufwRule, fwdPorts map[string]bool) {
	addr := strings.Trim(p.Addr, "[]")
	if i := strings.Index(addr, "%"); i >= 0 { // 127.0.0.53%lo
		addr = addr[:i]
	}
	ip := net.ParseIP(addr)
	switch {
	case ip != nil && ip.IsLoopback():
		p.Verdict, p.Reason = "local", "слушает только сам сервер (127.0.0.1) — снаружи не видно"
		return
	case ip != nil && !ip.IsUnspecified() && isLocalAddr(addr):
		p.Verdict, p.Reason = "internal", "слушает только внутреннюю сеть ("+addr+")"
		return
	}
	if p.Docker {
		p.Verdict = "open"
		p.Reason = "порт открыл Docker — он обходит фаервол ufw, поэтому порт виден из интернета"
		if v.Firewall != "ufw" {
			p.Reason = "порт открыл Docker и он виден из интернета"
		}
		return
	}
	if !v.Active {
		p.Verdict, p.Reason = "open", "фаервол выключен — порт виден из интернета"
		p.CanClose = false
		return
	}
	switch v.Firewall {
	case "ufw":
		for _, r := range rules {
			if r.proto != "any" && r.proto != p.Proto {
				continue
			}
			if !portMatches(r.dport, p.Port) {
				continue
			}
			switch r.action {
			case "allow", "limit":
				if !anySource(r.src) {
					p.Verdict, p.Reason = "limited", "фаервол пропускает только с адреса "+r.src
					return
				}
				p.Verdict = "open"
				p.Reason = "фаервол пропускает всех"
				if r.action == "limit" {
					p.Reason = "фаервол пропускает всех, но ограничивает частоту подключений"
				}
				p.CanClose = !p.SSH
				return
			case "deny", "reject":
				p.Verdict, p.Reason = "closed", "закрыт правилом фаервола"
				return
			}
		}
		if v.Policy == "allow" {
			p.Verdict, p.Reason, p.CanClose = "open", "фаервол по умолчанию пропускает всё", !p.SSH
			return
		}
		p.Verdict, p.Reason = "closed", "фаервол его не пропускает (нет разрешающего правила)"
	case "firewalld":
		if fwdPorts[fmt.Sprintf("%d/%s", p.Port, p.Proto)] {
			p.Verdict, p.Reason = "open", "открыт в firewalld"
			return
		}
		p.Verdict, p.Reason = "closed", "firewalld его не пропускает"
	default:
		p.Verdict, p.Reason = "unknown", "правила фаервола заданы вручную — проверьте сами"
	}
}

// guardVars refuses settings that would lock the user out before anything
// runs: closing the SSH port in the firewall.
func (a *App) guardVars(serverID, playbookID string, vars map[string]string) error {
	if playbookID != "firewall-close-port" {
		return nil
	}
	port, err := strconv.Atoi(strings.TrimSpace(vars["port"]))
	if err != nil || port <= 0 || port > 65535 {
		return fmt.Errorf("укажите номер порта от 1 до 65535")
	}
	// Both the port Bastion connects to and the one sshd reports count: they
	// differ behind port forwarding or during a port move.
	a.mu.Lock()
	s := a.sess(serverID)
	ssh := map[int]bool{}
	if s != nil {
		ssh[s.server.Port] = true
		if s.env != nil && s.env.SSHPort > 0 {
			ssh[s.env.SSHPort] = true
		}
	}
	a.mu.Unlock()
	if ssh[port] && strings.TrimSpace(vars["proto"]) != "udp" {
		return fmt.Errorf("порт %d — это SSH: закрыв его, вы потеряете доступ к серверу", port)
	}
	return nil
}
