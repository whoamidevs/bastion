package desktop

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"bastion/internal/journal"
	"bastion/internal/report"
	"bastion/internal/sshx"
	"bastion/internal/transport"
)

// ---------------------------------------------------------------------------
// Reboot

// RebootInfo says whether the server asks for a reboot and why.
type RebootInfo struct {
	Required bool     `json:"required"`
	Packages []string `json:"packages"` // from /var/run/reboot-required.pkgs
	Kernel   string   `json:"kernel,omitempty"`
	Newest   string   `json:"newest_kernel,omitempty"` // newest installed kernel, when it differs
}

const rebootInfoScript = `
sec req
[ -f /var/run/reboot-required ] && echo yes
sec pkgs
cat /var/run/reboot-required.pkgs 2>/dev/null
sec kernel
uname -r
sec kernels
ls /boot/vmlinuz-* 2>/dev/null | sed 's#.*/vmlinuz-##' | sort -V | tail -n 1
`

// RebootInfo reports whether a reboot is pending and which packages want it.
func (a *App) RebootInfo(id string) (RebootInfo, error) {
	secs, err := a.probe(id, rebootInfoScript, 30*time.Second)
	if err != nil {
		return RebootInfo{}, err
	}
	v := RebootInfo{Required: strings.TrimSpace(secs["req"]) == "yes", Packages: []string{}}
	seen := map[string]bool{}
	for _, p := range nonEmptyLines(secs["pkgs"]) {
		if !seen[p] {
			seen[p] = true
			v.Packages = append(v.Packages, p)
		}
	}
	sort.Strings(v.Packages)
	v.Kernel = strings.TrimSpace(secs["kernel"])
	if n := strings.TrimSpace(secs["kernels"]); n != "" && n != v.Kernel {
		v.Newest = n
	}
	return v, nil
}

// RebootServer restarts the server and reconnects when it is back. Refused
// while a playbook waits for confirmation: the reboot would cancel the
// automatic rollback timer.
func (a *App) RebootServer(id string) error {
	if busy := a.activeRun(id); busy != "" {
		return fmt.Errorf("сначала подтвердите или откатите «%s»: перезагрузка отменит страховочный откат", busy)
	}
	c, err := a.client(id)
	if err != nil {
		return err
	}
	ctx, cancel := ctxTimeout(30 * time.Second)
	defer cancel()
	// Detached, so the command returns before sshd goes down.
	cmd := c.Sudo(`nohup sh -c 'sleep 2; systemctl reboot || shutdown -r now || reboot' >/dev/null 2>&1 &`)
	r, err := c.Run(ctx, cmd)
	if err != nil {
		return err
	}
	if r.Code != 0 {
		return opError("Сервер не принял команду перезагрузки", r)
	}
	a.mu.Lock()
	s := a.sess(id)
	sv, rt := s.server, s.route
	a.disconnectLocked(s)
	s.state, s.err, s.rebooting = "offline", "Сервер перезагружается: жду, пока он выключится…", true
	torSocks, timeout, torOnly := a.settings.TorSocks, a.settings.ConnectTimeout, a.settings.TorOnly
	a.mu.Unlock()
	a.emitState(s)
	_ = a.journal.Append(journal.Entry{Server: sv.Name, ServerID: id, Event: "reboot", Detail: "перезагрузка из Bastion Terminal", Route: rt.String()})

	go func() {
		start := time.Now()
		setMsg := func(msg string) bool {
			a.mu.Lock()
			if !s.rebooting || s.state != "offline" { // user pressed «Подключить» or deleted the server
				a.mu.Unlock()
				return false
			}
			s.err = msg
			a.mu.Unlock()
			a.emitState(s)
			return true
		}
		// TCP + SSH banner through the same route; jump routes cannot be
		// probed without SSH, so they just wait.
		dial, stop, derr := transport.Build(rt.Hops, transport.Options{TorSocks: torSocks, ConnectTimeout: timeout, IsolationKey: id})
		canProbe := derr == nil && stop == len(rt.Hops) && transport.CheckRoute(rt, torOnly) == nil
		up := func() bool {
			if !canProbe {
				return false
			}
			pctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			conn, err := dial.DialContext(pctx, "tcp", net.JoinHostPort(sv.Host, fmt.Sprint(sv.Port)))
			if err != nil {
				return false
			}
			defer conn.Close()
			_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
			line, err := bufio.NewReader(conn).ReadString('\n')
			return err == nil && strings.HasPrefix(line, "SSH-")
		}
		time.Sleep(8 * time.Second)
		if canProbe {
			// wait until it is really down (up to 90 s), then until it is back
			for time.Since(start) < 90*time.Second && up() {
				if !setMsg("Сервер перезагружается: жду, пока он выключится…") {
					return
				}
				time.Sleep(4 * time.Second)
			}
			for !up() {
				el := time.Since(start).Round(time.Second)
				if el > 8*time.Minute {
					a.mu.Lock()
					s.rebooting = false
					s.err = "Сервер не вернулся за 8 минут после перезагрузки. Проверьте его в панели хостинга, затем нажмите «Подключить»."
					a.mu.Unlock()
					a.emitState(s)
					return
				}
				if !setMsg(fmt.Sprintf("Сервер загружается… прошло %s", fmtElapsed(el))) {
					return
				}
				time.Sleep(5 * time.Second)
			}
		} else {
			if !setMsg("Сервер перезагружается… подключусь примерно через минуту") {
				return
			}
			time.Sleep(60 * time.Second)
		}
		a.mu.Lock()
		still := s.rebooting && s.state == "offline"
		s.rebooting = false
		a.mu.Unlock()
		if still {
			took := time.Since(start).Round(time.Second)
			a.emit("notice", fmt.Sprintf("%s снова доступен (перезагрузка заняла %s)", sv.Name, fmtElapsed(took)))
			_ = a.Connect(id)
		}
	}()
	return nil
}

func fmtElapsed(d time.Duration) string {
	m := int(d.Minutes())
	sec := int(d.Seconds()) % 60
	if m == 0 {
		return fmt.Sprintf("%d с", sec)
	}
	return fmt.Sprintf("%d мин %02d с", m, sec)
}

// ---------------------------------------------------------------------------
// Logs: the whole log to a file, and a "for a question" bundle

var reUnit = regexp.MustCompile(`^[A-Za-z0-9@_.:\\-]+$`)

// SaveLogResult is where a downloaded log went.
type SaveLogResult struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
	Cut   bool   `json:"cut"` // stopped at the size limit
}

const maxLogBytes = 512 << 20

// SaveLog downloads a service's whole journal (or, with no service, everything
// since the last boot) to a local file. With an empty local path a save dialog
// asks where.
func (a *App) SaveLog(id, unit, local string) (SaveLogResult, error) {
	unit = strings.TrimSpace(unit)
	if unit != "" && !reUnit.MatchString(unit) {
		return SaveLogResult{}, fmt.Errorf("недопустимое имя сервиса %q", unit)
	}
	c, err := a.client(id)
	if err != nil {
		return SaveLogResult{}, err
	}
	a.mu.Lock()
	name := a.sess(id).server.Name
	a.mu.Unlock()
	if local == "" {
		what := "journal"
		if unit != "" {
			what = strings.TrimSuffix(unit, ".service")
		}
		def := fmt.Sprintf("%s-%s-%s.log", safeName(name), what, time.Now().Format("20060102-1504"))
		local, err = runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: "Сохранить лог", DefaultFilename: def})
		if err != nil || local == "" {
			return SaveLogResult{}, err
		}
	}
	cmd := "journalctl --no-pager -o short-iso -q -b"
	fallback := "cat /var/log/syslog.1 /var/log/syslog 2>/dev/null || cat /var/log/messages 2>/dev/null"
	if unit != "" {
		cmd = "journalctl --no-pager -o short-iso -q -u " + sshx.ShellQuote(unit)
		fallback = "grep -h " + sshx.ShellQuote(strings.TrimSuffix(unit, ".service")) + " /var/log/syslog.1 /var/log/syslog /var/log/messages 2>/dev/null"
	}
	full := c.Sudo("if command -v journalctl >/dev/null 2>&1; then " + cmd + "; else " + fallback + "; fi")
	sess, err := c.NewSession()
	if err != nil {
		return SaveLogResult{}, err
	}
	defer sess.Close()
	out, err := sess.StdoutPipe()
	if err != nil {
		return SaveLogResult{}, err
	}
	f, err := os.OpenFile(local, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return SaveLogResult{}, err
	}
	defer f.Close()
	if err := sess.Start(full); err != nil {
		return SaveLogResult{}, err
	}
	n, cerr := io.Copy(f, io.LimitReader(out, maxLogBytes))
	res := SaveLogResult{Path: local, Bytes: n, Cut: n >= maxLogBytes}
	if res.Cut {
		_ = sess.Signal("TERM")
		sess.Close()
	} else {
		_ = sess.Wait()
	}
	if cerr != nil && !errors.Is(cerr, io.EOF) {
		return res, cerr
	}
	a.journalFor(id, "log-download", fmt.Sprintf("лог %s сохранён (%d байт)", orAllLogs(unit), n))
	return res, nil
}

func orAllLogs(u string) string {
	if u == "" {
		return "с последней загрузки"
	}
	return u
}

func safeName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || r == ' ' {
			return '-'
		}
		return r
	}, s)
	if s == "" {
		return "server"
	}
	return localName(s)
}

const bundleScript = `
sec os
sed -n 's/^PRETTY_NAME=//p' /etc/os-release 2>/dev/null | tr -d '"'
sec kernel
uname -srm
sec uptime
uptime 2>/dev/null
sec mem
free -h 2>/dev/null | head -n 2
sec disk
df -h -x tmpfs -x devtmpfs -x squashfs -x overlay 2>/dev/null
sec failed
systemctl --failed --no-legend --plain 2>/dev/null
`

// IssueBundle collects what people ask for first when you post a question
// about a broken service (OS, the service status, the last log lines, failed
// services, memory and disk) as Markdown, and puts it on the clipboard. With
// mask, IP addresses, the host name and the server's address are replaced.
func (a *App) IssueBundle(id, unit string, mask bool) (string, error) {
	unit = strings.TrimSpace(unit)
	if unit != "" && !reUnit.MatchString(unit) {
		return "", fmt.Errorf("недопустимое имя сервиса %q", unit)
	}
	script := bundleScript
	if unit != "" {
		q := sshx.ShellQuote(unit)
		script += "sec status\nsystemctl status " + q + " --no-pager -l -n 0 2>&1 | head -n 25\n"
		script += "sec log\njournalctl -u " + q + " -n 80 --no-pager -o short-iso -q 2>/dev/null\n"
	} else {
		script += "sec log\njournalctl -p warning -n 80 --no-pager -o short-iso -q 2>/dev/null\n"
	}
	script += "sec hostname\nhostname 2>/dev/null\n"
	secs, err := a.probe(id, script, 45*time.Second)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	sv := a.sess(id).server
	a.mu.Unlock()
	var b strings.Builder
	t := func(s string) string { return strings.TrimRight(s, "\n ") }
	if unit != "" {
		fmt.Fprintf(&b, "### Проблема с сервисом `%s`\n\n", unit)
	} else {
		b.WriteString("### Проблема на сервере\n\n")
	}
	fmt.Fprintf(&b, "- **Система:** %s (%s)\n", t(secs["os"]), t(secs["kernel"]))
	fmt.Fprintf(&b, "- **Работает:** %s\n", strings.TrimSpace(t(secs["uptime"])))
	if f := t(secs["failed"]); f != "" {
		fmt.Fprintf(&b, "- **Упавшие сервисы:**\n```\n%s\n```\n", f)
	} else {
		b.WriteString("- **Упавшие сервисы:** нет\n")
	}
	if unit != "" {
		fmt.Fprintf(&b, "\n**Статус сервиса** (`systemctl status %s`):\n```\n%s\n```\n", unit, t(secs["status"]))
		fmt.Fprintf(&b, "\n**Последние строки лога** (`journalctl -u %s -n 80`):\n```\n%s\n```\n", unit, t(secs["log"]))
	} else {
		fmt.Fprintf(&b, "\n**Последние предупреждения и ошибки** (`journalctl -p warning -n 80`):\n```\n%s\n```\n", t(secs["log"]))
	}
	fmt.Fprintf(&b, "\n**Память:**\n```\n%s\n```\n**Диски:**\n```\n%s\n```\n", t(secs["mem"]), t(secs["disk"]))
	text := b.String()
	if mask {
		text = maskBundle(text, []string{strings.TrimSpace(secs["hostname"]), sv.Host})
	}
	if a.ctx != nil {
		_ = runtime.ClipboardSetText(a.ctx, text)
	}
	return text, nil
}

var (
	reIPv4 = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	reIPv6 = regexp.MustCompile(`[0-9a-fA-F]*:[0-9a-fA-F:]*:[0-9a-fA-F]+`)
)

// maskBundle replaces public IP addresses with stable placeholders and the
// host names with <server>, so the text can be posted publicly.
func maskBundle(text string, names []string) string {
	n := 0
	seen := map[string]string{}
	repl := func(ip string) string {
		p := net.ParseIP(ip)
		if p == nil || p.IsLoopback() || p.IsUnspecified() {
			return ip
		}
		if r, ok := seen[ip]; ok {
			return r
		}
		n++
		seen[ip] = fmt.Sprintf("<IP-%d>", n)
		return seen[ip]
	}
	text = reIPv4.ReplaceAllStringFunc(text, repl)
	text = reIPv6.ReplaceAllStringFunc(text, repl)
	sort.Slice(names, func(i, j int) bool { return len(names[i]) > len(names[j]) })
	for _, nm := range names {
		if len(nm) >= 3 && net.ParseIP(nm) == nil {
			text = strings.ReplaceAll(text, nm, "<server>")
		}
	}
	return text
}

// ---------------------------------------------------------------------------
// PDF report

// SavePDFReport renders the last assessment, the score history and recent
// changes as a PDF in the reports folder and opens it.
func (a *App) SavePDFReport(id string) (string, error) {
	a.mu.Lock()
	s := a.sess(id)
	if s == nil || s.score == nil {
		a.mu.Unlock()
		return "", errors.New("сначала выполните проверку безопасности")
	}
	versions := map[string]string{}
	for _, p := range a.catalog.List() {
		versions[p.ID] = p.Version
	}
	r := report.Report{GeneratedAt: time.Now(), Server: s.server, Env: s.env, Route: s.route.String(), Findings: s.findings, Score: *s.score, PlaybookVersions: versions, BastionVersion: a.version}
	a.mu.Unlock()
	r.History = a.reportHistory(id)
	r.Changes = a.reportChanges(id)
	p, err := report.SavePDF(a.paths.Reports, r)
	if err != nil {
		return "", err
	}
	a.OpenPath(p)
	return p, nil
}

// reportChanges turns the journal into "what was changed" lines for 90 days.
func (a *App) reportChanges(id string) []report.ChangeLine {
	entries, err := a.journal.Read(id, 0)
	if err != nil {
		return nil
	}
	titles := map[string]string{}
	for _, p := range a.catalog.List() {
		titles[p.ID] = p.Title
	}
	since := time.Now().AddDate(0, 0, -90)
	var out []report.ChangeLine
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Time.Before(since) {
			break
		}
		var title string
		switch e.Event {
		case "confirm":
			title = "Применено: " + firstNonEmpty(titles[e.Playbook], e.Playbook)
		case "rollback":
			title = "Откачено: " + firstNonEmpty(titles[e.Playbook], e.Playbook)
		case "key-remove":
			title = "Удалён ключ входа"
		case "unban":
			title = "Снята блокировка адреса"
		case "whitelist":
			title = "Адрес добавлен в исключения fail2ban"
		case "drift-accept":
			title = "Приняты изменения настроек, сделанные вне Bastion Terminal"
		case "reboot":
			title = "Перезагрузка сервера"
		default:
			continue
		}
		detail := e.Detail
		if e.Event == "confirm" || e.Event == "rollback" {
			detail = ""
		}
		out = append(out, report.ChangeLine{At: e.Time, Title: title, Detail: detail})
	}
	return out
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}
