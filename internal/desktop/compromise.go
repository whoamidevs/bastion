package desktop

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// «Признаки взлома»: a quick look for the traces break-ins usually leave.
// Not an antivirus and not an IDS — a handful of cheap, telling checks:
// programs with root rights that no package installed, system programs that
// differ from their packages, things that start on their own, processes run
// from temporary folders, keys nobody here knows about. Rootkits, tampered
// logins, web shells, containers and wiped logs are in compromise_more.go.
//
// The first run remembers what the server looks like; later runs point out
// what is new. Anything the user marks «Это моё» is remembered as normal.

// CompFinding is one thing worth a look.
type CompFinding struct {
	Key    string `json:"key"`   // stable id, for «Это моё»
	Level  string `json:"level"` // danger | warn | info
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	Advice string `json:"advice,omitempty"`
	Path   string `json:"path,omitempty"` // a file to open in Files
	New    bool   `json:"new"`            // appeared since the previous check
}

// CompSection is one group of checks with a plain-language explanation.
type CompSection struct {
	ID       string        `json:"id"`
	Title    string        `json:"title"`
	What     string        `json:"what"` // what is checked
	Why      string        `json:"why"`  // why break-ins look like this
	Do       string        `json:"do"`   // what to do when something is found
	Level    string        `json:"level"`
	Summary  string        `json:"summary"`
	Note     string        `json:"note,omitempty"`
	Findings []CompFinding `json:"findings"`
}

// CompromiseView is the whole result.
type CompromiseView struct {
	At       time.Time     `json:"at"`
	Extended bool          `json:"extended"` // new checks were added since the last run and ran for the first time
	First    bool          `json:"first"`    // nothing was remembered before this check
	Root     bool          `json:"root"`
	Level    string        `json:"level"` // clean | warn | danger
	Verdict  string        `json:"verdict"`
	Sections []CompSection `json:"sections"`
}

type compBaseline struct {
	Rev   int             `json:"rev"` // compRev of the last check
	At    time.Time       `json:"at"`
	Known map[string]bool `json:"known"` // marked normal: not shown
	Seen  map[string]bool `json:"seen"`  // shown or noticed before: not "new"
}

const compromiseScript = `T=""; has timeout && T="timeout 90"
sec whoami
id -u
sec passwd
cat /etc/passwd 2>/dev/null
sec suid
# Programs with root rights and names made to be overlooked. The places they are
# usually left in go first: a walk over a huge disk may not finish in time.
FIRST="/usr/bin /usr/sbin /bin /sbin /usr/local/bin /usr/local/sbin /usr/lib /usr/libexec /etc /tmp /var/tmp /dev/shm /root /usr/share"
R=""; for d in $FIRST; do [ -d "$d" ] && [ ! -L "$d" ] && R="$R $d"; done
A=/; D=" $(stat -c %d / 2>/dev/null) "
for d in /usr /var /home /opt /srv /usr/local /var/www; do
  n=$(stat -c %d "$d" 2>/dev/null) || continue
  case "$D" in *" $n "*) ;; *) A="$A $d"; D="$D$n ";; esac
done
walk() {
  $T find "$@" -xdev \( -path /proc -o -path /sys -o -path /var/lib/docker -o -path /var/lib/containerd -o -path /snap -o -path /var/snap \) -prune -o \( -type f \( -perm -4000 -o -perm -2000 \) -o -name '...' -o -name '....' -o -name '.. *' -o -name '. *' -o -name ' ' -o -name '  ' \) -print 2>/dev/null
  case $? in 124|143) echo "@@cut";; esac
}
W=$({ walk $R; walk $A; } | sort -u | head -n 1000)
CUT=$(printf '%s\n' "$W" | grep -x '@@cut'); W=$(printf '%s\n' "$W" | grep -vx '@@cut')
ODD='/(\.\.\.\.?|\.\.? [^/]*|  ?)$'
S=$(printf '%s\n' "$W" | grep -vE "$ODD" | head -n 500)
printf '%s\n' "$S"
sec walkcut
[ -n "$CUT" ] && echo cut
sec oddnames
{ printf '%s\n' "$W" | grep -E "$ODD"; find /dev -xdev \( -name '...' -o -name '.. *' -o -name '. *' \) 2>/dev/null; } | head -n 30 | sed 's/$/|/'
sec suidpkg
owned() {
  if has dpkg; then
    while IFS= read -r f; do [ -n "$f" ] || continue; printf '%s\n' "$f"; case "$f" in /usr/*) printf '%s\n' "${f#/usr}";; /lib/*|/bin/*|/sbin/*) printf '/usr%s\n' "$f";; esac; done | tr '\n' '\0' | xargs -0 -r dpkg -S 2>/dev/null | sed 's/^[^/]*: //'
  elif has rpm; then
    while IFS= read -r f; do [ -n "$f" ] && rpm -qf "$f" >/dev/null 2>&1 && printf '%s\n' "$f"; done
  else
    echo "@@nopkg"
  fi
}
printf '%s\n' "$S" | owned
sec verify
if has dpkg; then
  echo "@@tool dpkg"
  P=""; for p in coreutils openssh-server openssh-client sudo passwd login procps util-linux bash dash systemd libpam-modules libpam-runtime libpam0g libc6 libc-bin libkeyutils1 kmod openssl dpkg apt e2fsprogs openssh-sftp-server iproute2 net-tools findutils grep sed tar gzip cron curl wget psmisc lsof; do
    dpkg-query -W -f='${Status}\n' "$p" 2>/dev/null | grep -q ' installed$' && P="$P $p"
  done
  [ -n "$P" ] && $T dpkg --verify $P 2>/dev/null
elif has rpm; then
  echo "@@tool rpm"
  P=""; for p in coreutils openssh-server openssh-clients sudo shadow-utils util-linux bash systemd pam procps-ng glibc keyutils-libs kmod openssl rpm e2fsprogs iproute findutils grep sed tar gzip cronie curl wget; do rpm -q "$p" >/dev/null 2>&1 && P="$P $p"; done
  [ -n "$P" ] && $T rpm -V $P 2>/dev/null
fi
sec preload
cat /etc/ld.so.preload 2>/dev/null
sec units
U=""
if has systemctl; then
  U=$(systemctl list-unit-files --type=service --state=enabled --no-legend --no-pager 2>/dev/null | awk '{print $1}' | grep -v '@\.service$')
  [ -n "$U" ] && systemctl show -p Id -p FragmentPath -p ExecStart $U 2>/dev/null
fi
sec unitpkg
[ -n "$U" ] && systemctl show -p FragmentPath $U 2>/dev/null | sed -n 's/^FragmentPath=//p' | grep . | owned
sec shellrc
for f in /etc/profile /etc/bash.bashrc /etc/profile.d/*.sh /etc/rc.local /root/.bashrc /root/.profile /root/.bash_profile /root/.bash_login /root/.bash_logout /root/.zshrc /home/*/.bashrc /home/*/.profile /home/*/.bash_profile /home/*/.bash_login /home/*/.bash_logout /home/*/.zshrc /etc/zsh/zshrc /etc/environment; do
  [ -f "$f" ] || continue
  L=$(grep -v '^[[:space:]]*#' "$f" 2>/dev/null | grep -E 'curl|wget|base64|/dev/tcp|/tmp/|/var/tmp/|/dev/shm|nc |python|perl|php|chattr|xmrig|LD_PRELOAD|socat|HISTFILE|HISTSIZE=0|/bin/\.local|alias +(sudo|su|ssh|passwd)=' | head -n 20)
  [ -n "$L" ] && { printf '@@f %s\n' "$f"; printf '%s\n' "$L"; }
done
sec procs
for p in /proc/[0-9]*; do
  e=$(readlink "$p/exe" 2>/dev/null) || continue
  case "$e" in /tmp/*|/var/tmp/*|/dev/shm/*|*" (deleted)"|*/.*) ;; *) continue;; esac
  u=$(stat -c %U "$p" 2>/dev/null)
  c=$(tr '\0' ' ' < "$p/cmdline" 2>/dev/null | cut -c1-200)
  printf '%s\t%s\t%s\t%s\n' "${p#/proc/}" "$u" "$e" "$c"
done
sec top
ps -eo pid=,user=,pcpu=,comm=,args= --sort=-pcpu 2>/dev/null | head -n 15
` + compromiseMoreScript + scheduledScript + `
sec keys
` + authorizedKeysDump

// Compromise looks for signs of a break-in on a server.
func (a *App) Compromise(id string) (CompromiseView, error) {
	secs, err := a.probe(id, compromiseScript, 10*time.Minute)
	if err != nil {
		return CompromiseView{}, err
	}
	a.mu.Lock()
	sv := a.sess(id).server
	a.mu.Unlock()
	local := localKeys(sv)
	a.compMu.Lock()
	defer a.compMu.Unlock()
	base, had := a.loadCompBaseline(id)
	v := buildCompromise(secs, local, base, !had, time.Now())
	// Remember: on the first run everything that is not alarming; later, the
	// harmless novelties (shown once, as info).
	alarming := map[string]bool{}
	for _, s := range v.Sections {
		for _, f := range s.Findings {
			if f.Level == "info" {
				base.Known[f.Key] = true
			} else {
				alarming[f.Key] = true
			}
		}
	}
	normal := normalKeys(secs, local)
	if !had || base.Rev < compRev {
		for k := range normal {
			if !alarming[k] {
				base.Known[k] = true
			}
		}
	}
	for k := range normal {
		base.Seen[k] = true
	}
	for k := range alarming {
		base.Seen[k] = true
	}
	if !had {
		base.At = v.At
	}
	base.Rev = compRev
	_ = a.saveCompBaseline(id, base)
	return v, nil
}

// CompromiseAccept marks findings as normal («Это моё»): they are not shown
// again unless they change.
func (a *App) CompromiseAccept(id string, keys []string) error {
	if !a.hasServer(id) {
		return fmt.Errorf("сервер не найден")
	}
	a.compMu.Lock()
	defer a.compMu.Unlock()
	base, _ := a.loadCompBaseline(id)
	for _, k := range keys {
		if k = strings.TrimSpace(k); k != "" {
			base.Known[k] = true
		}
	}
	if base.At.IsZero() {
		base.At = time.Now()
	}
	return a.saveCompBaseline(id, base)
}

// CompromiseForget drops everything remembered for a server: the next check
// starts from scratch.
func (a *App) CompromiseForget(id string) error {
	a.compMu.Lock()
	defer a.compMu.Unlock()
	err := os.Remove(a.compFile(id))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (a *App) compFile(id string) string {
	return a.stateFile("compromise", safeName(id)+".json")
}

func (a *App) loadCompBaseline(id string) (compBaseline, bool) {
	b := compBaseline{Known: map[string]bool{}, Seen: map[string]bool{}}
	raw, err := os.ReadFile(a.compFile(id))
	if err != nil {
		return b, false
	}
	if json.Unmarshal(raw, &b) != nil || b.Known == nil {
		return compBaseline{Known: map[string]bool{}, Seen: map[string]bool{}}, false
	}
	if b.Seen == nil {
		b.Seen = map[string]bool{}
	}
	return b, true
}

func (a *App) saveCompBaseline(id string, b compBaseline) error {
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return writeFileAtomic(a.compFile(id), raw)
}

var (
	reMiner   = regexp.MustCompile(`(?i)(xmrig|minerd|cpuminer|kdevtmpfsi|kinsing|cryptonight|stratum\+tcp|c3pool|nanopool|supportxmr|xmr-stak|nbminer|t-rex|lolminer|phoenixminer)`)
	reVerify  = regexp.MustCompile(`^(\S+)\s+(?:([cdglr])\s+)?(/.*)$`)
	reExecArg = regexp.MustCompile(`argv\[\]=([^;]*)`)
)

// Hidden folders where ordinary tools live; a program started from one of
// them is not suspicious by itself.
var hiddenOK = []string{"/.vscode-server/", "/.cursor-server/", "/.windsurf-server/", "/.local/", "/.cache/", "/.nvm/", "/.cargo/", "/.rustup/",
	"/.bun/", "/.deno/", "/.pyenv/", "/.sdkman/", "/.volta/", "/.npm/", "/.fnm/", "/.dotnet/", "/.rbenv/", "/.asdf/", "/.git/", "/.config/"}

func tempPath(p string) bool {
	for _, d := range []string{"/tmp/", "/var/tmp/", "/dev/shm/"} {
		if strings.HasPrefix(p, d) {
			return true
		}
	}
	return false
}

func hiddenPath(p string) bool {
	if !strings.Contains(p, "/.") {
		return false
	}
	for _, ok := range hiddenOK {
		if strings.Contains(p, ok) {
			return false
		}
	}
	return true
}

func pkgOwned(owned map[string]bool, p string) bool {
	if owned[p] {
		return true
	}
	if strings.HasPrefix(p, "/usr/") && owned[strings.TrimPrefix(p, "/usr")] {
		return true
	}
	return owned["/usr"+p]
}

func setOf(lines []string) map[string]bool {
	m := map[string]bool{}
	for _, l := range lines {
		m[l] = true
	}
	return m
}

// normalKeys lists the identities of everything ordinary on the server
// (package SUID programs, Bastion's own keys…), so that the first check can
// remember them and later checks notice what is new.
func normalKeys(secs map[string]string, local map[string]string) map[string]bool {
	out := map[string]bool{}
	for _, p := range nonEmptyLines(secs["suid"]) {
		out["suid:"+p] = true
	}
	for _, u := range parseUnits(secs["units"]) {
		out["unit:"+u.id] = true
	}
	for _, t := range buildScheduled(secs, time.Now()).Tasks {
		out["task:"+t.Source+"\x00"+t.Command] = true
	}
	for _, k := range parseKeysDump(secs["keys"]) {
		if k.FP != "" {
			out["key:"+k.User+"\x00"+k.FP] = true
		}
	}
	moreNormalKeys(secs, out)
	return out
}

type unitInfo struct{ id, path, exec string }

func parseUnits(sec string) []unitInfo {
	var out []unitInfo
	var cur unitInfo
	flush := func() {
		if cur.id != "" {
			out = append(out, cur)
		}
		cur = unitInfo{}
	}
	for _, ln := range strings.Split(sec, "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			flush()
			continue
		}
		k, val, _ := strings.Cut(ln, "=")
		switch k {
		case "Id":
			if cur.id != "" {
				flush()
			}
			cur.id = val
		case "FragmentPath":
			cur.path = val
		case "ExecStart":
			if m := reExecArg.FindStringSubmatch(val); m != nil {
				cur.exec = strings.TrimSpace(m[1])
			} else {
				cur.exec = strings.TrimSpace(val)
			}
		}
	}
	flush()
	return out
}

func buildCompromise(secs map[string]string, local map[string]string, base compBaseline, first bool, now time.Time) CompromiseView {
	v := CompromiseView{At: now, First: first, Root: strings.TrimSpace(secs["whoami"]) == "0"}
	c := &compCheck{secs: secs, base: base, first: first, fresh: first || base.Rev < compRev}
	v.Extended = c.fresh && !first
	// "new" only makes sense once something was remembered.
	add, isNew := c.add, c.isNew

	passwd := map[string]int{}
	var uid0 []string
	for _, ln := range nonEmptyLines(secs["passwd"]) {
		f := strings.Split(ln, ":")
		if len(f) < 7 {
			continue
		}
		uid, err := strconv.Atoi(f[2])
		if err != nil {
			continue
		}
		passwd[f[0]] = uid
		if uid == 0 && f[0] != "root" {
			uid0 = append(uid0, f[0])
		}
	}
	c.passwd, c.uid0 = passwd, uid0

	// 1. Programs with root rights.
	suid := CompSection{ID: "suid", Title: "Программы с правами root",
		What: "Ищет программы, которые при запуске получают права администратора (их называют SUID), и программы с отдельными особыми правами. Обычно таких пара десятков, и все они из системных пакетов: passwd, sudo, su, mount.",
		Why:  "Взломщик, однажды получив права root, часто оставляет себе такую программу-«отмычку». Потом любой пользователь сервера запускает её и снова становится root, даже если дыру уже закрыли.",
		Do:   "Не удаляйте программу сразу: сначала посмотрите, когда она появилась, и смените пароли и ключи. Если программу ставили вы сами, нажмите «Это моё».",
	}
	ownedSet := setOf(nonEmptyLines(secs["suidpkg"]))
	noPkg := ownedSet["@@nopkg"]
	files := nonEmptyLines(secs["suid"])
	for _, p := range files {
		key := "suid:" + p
		switch {
		case tempPath(p) || hiddenPath(p) || strings.HasPrefix(p, "/home/") || strings.HasPrefix(p, "/root/"):
			add(&suid, CompFinding{Key: key, Level: "danger", Title: p, Path: p, New: isNew(key),
				Detail: "Программа с правами root лежит во временной, скрытой или домашней папке. Системные программы там не живут.",
				Advice: "Почти наверняка это «отмычка» взломщика. Не запускайте её; смените пароли и ключи и проверьте, кто заходил на сервер."})
		case reShellTool.MatchString(path.Base(p)):
			add(&suid, CompFinding{Key: "suidtool:" + p, Level: "danger", Title: p, Path: p, New: isNew("suidtool:" + p),
				Detail: "Обычной программе выданы права root. Через неё любой пользователь сервера выполняет что угодно от имени администратора.",
				Advice: "Система так никогда не делает: это «отмычка». Снимите права командой chmod u-s,g-s " + p + " и смените пароли и ключи."})
		case noPkg:
			if !first {
				add(&suid, CompFinding{Key: key, Level: "warn", Title: p, Path: p, New: isNew(key), Detail: "Появилась после первой проверки и не принадлежит ни одному пакету."})
			}
		case !pkgOwned(ownedSet, p):
			add(&suid, CompFinding{Key: key, Level: "warn", Title: p, Path: p, New: isNew(key),
				Detail: "Не принадлежит ни одному установленному пакету: её положили вручную или установщиком не из репозитория.",
				Advice: "Если вы не знаете, откуда она, выясните это прежде всего остального."})
		case isNew(key):
			add(&suid, CompFinding{Key: key, Level: "info", Title: p, Path: p, New: true, Detail: "Появилась после прошлой проверки, но пришла вместе с установленным пакетом — скорее всего, всё в порядке."})
		}
	}
	c.moreSUID(&suid)
	suid.Summary = fmt.Sprintf("Проверено программ: %d", len(files))
	if strings.TrimSpace(secs["walkcut"]) != "" {
		suid.Note = "Диск очень большой: главные папки просмотрены полностью, остальные только частично."
	}
	if noPkg {
		suid.Note = "На сервере нет dpkg или rpm: нельзя узнать, какие программы пришли из пакетов. Показываем только новые и лежащие в странных местах."
	}

	// 2. System programs swapped.
	bins := CompSection{ID: "bins", Title: "Подмена системных программ",
		What: "Сверяет важные системные программы (ssh, sudo, ls, ps, bash и ещё три десятка) с контрольными суммами из их пакетов. Это то же, что делает debsums, только ничего не нужно устанавливать. Ещё ищет посторонние программы в системных папках и двойников системных команд.",
		Why:  "Опытные взломщики подменяют ls, ps или ssh своими версиями. Поддельный ls не показывает их файлы, ps не показывает их процессы, а ssh записывает ваши пароли.",
		Do:   "Если программа изменена, этой системе больше нельзя доверять. Переустановите пакет, а надёжнее всего перенесите данные на чистый сервер.",
	}
	tool := ""
	checked := 0
	for _, ln := range strings.Split(secs["verify"], "\n") {
		ln = strings.TrimRight(ln, " \r")
		if strings.HasPrefix(ln, "@@tool ") {
			tool = strings.TrimPrefix(ln, "@@tool ")
			continue
		}
		m := reVerify.FindStringSubmatch(ln)
		if m == nil || m[2] != "" { // conffiles change legitimately
			continue
		}
		flags, p := m[1], m[3]
		if !binaryPath(p) {
			continue
		}
		checked++
		key := "bin:" + p
		if flags == "missing" {
			add(&bins, CompFinding{Key: key, Level: "warn", Title: p, New: isNew(key), Detail: "Файл из системного пакета пропал с диска.",
				Advice: "Иногда так бывает после ручной чистки. Верните его переустановкой пакета."})
			continue
		}
		if len(flags) >= 3 && flags[2] == '5' {
			add(&bins, CompFinding{Key: key, Level: "danger", Title: p, Path: p, New: isNew(key),
				Detail: "Содержимое программы не совпадает с тем, что было в пакете: её кто-то заменил.",
				Advice: "Переустановите пакет с этой программой (apt install --reinstall …) и смените пароли: подменённая программа могла их записывать."})
		}
	}
	c.moreBins(&bins)
	switch tool {
	case "":
		bins.Note = "На сервере нет dpkg или rpm — сверять не с чем."
	default:
		bins.Summary = "Сверено с пакетами (" + tool + ")"
	}

	// 3. Schedules and autostart.
	auto := CompSection{ID: "autostart", Title: "Расписание и автозапуск",
		What: "Смотрит всё, что запускается само: задачи по расписанию (cron, таймеры), службы, которые включаются при загрузке, личные службы пользователей, команды в файлах входа (.bashrc, /etc/profile), в приветствии, при подключении сети и устройств, при обновлении пакетов.",
		Why:  "Так вредоносная программа переживает перезагрузку и возвращается, даже если её процесс убили.",
		Do:   "Незнакомую задачу или службу сначала изучите: что за файл запускается и кто его создал. Если это ваше, нажмите «Это моё», и Bastion Terminal перестанет её показывать.",
	}
	sched := buildScheduled(secs, now)
	nTasks := 0
	for _, t := range sched.Tasks {
		if t.Origin == "bastion" {
			continue
		}
		nTasks++
		key := "task:" + t.Source + "\x00" + t.Command
		where := t.Source
		if t.User != "" {
			where += " · от имени " + t.User
		}
		switch {
		case t.Suspect != "":
			add(&auto, CompFinding{Key: key, Level: "danger", Title: t.Command, Detail: "Задача по расписанию (" + firstNonEmpty(t.When, t.Schedule) + "), " + where + ". Похоже на вредоносную: " + t.Suspect + ".",
				Path: absOnly(t.Source), New: isNew(key), Advice: "Если вы её не добавляли, сервер, скорее всего, взломан. Сохраните команду (она подскажет, откуда пришла атака), потом удалите задачу."})
		case t.Origin == "package":
		case first:
			add(&auto, CompFinding{Key: key, Level: "info", Title: t.Command, Path: absOnly(t.Source), Detail: "Задача по расписанию, добавленная вручную: " + where + ". Bastion Terminal запомнил её как существующую."})
		case !first:
			add(&auto, CompFinding{Key: key, Level: "warn", Title: t.Command, Path: absOnly(t.Source), New: isNew(key), Detail: "Задача по расписанию, появившаяся после первой проверки: " + where + ".", Advice: "Если её добавили вы или ваша программа — нажмите «Это моё»."})
		}
	}
	unitOwned := setOf(nonEmptyLines(secs["unitpkg"]))
	unitNoPkg := unitOwned["@@nopkg"] || strings.TrimSpace(secs["unitpkg"]) == ""
	units := parseUnits(secs["units"])
	for _, u := range units {
		if u.path == "" || unitNoPkg || pkgOwned(unitOwned, u.path) || ownCryptUnit(u.id, u.exec) {
			continue
		}
		key := "unit:" + u.id
		bin := strings.Fields(u.exec)
		exe := ""
		if len(bin) > 0 {
			exe = bin[0]
		}
		why := suspicious(u.exec)
		if why == "" && (tempPath(exe) || hiddenPath(exe)) {
			why = "запускает программу из временной или скрытой папки"
		}
		if why == "" && reMiner.MatchString(u.id+" "+u.exec) {
			why = "похоже на майнер криптовалюты"
		}
		detail := "Служба включается при загрузке, файл " + u.path
		if u.exec != "" {
			detail += ", запускает: " + u.exec
		}
		switch {
		case why != "":
			add(&auto, CompFinding{Key: key, Level: "danger", Title: u.id, Path: u.path, New: isNew(key), Detail: detail + ". Подозрительно: " + why + ".",
				Advice: "Если вы её не создавали, остановите и выключите службу (Службы → Остановить), сохранив файл для разбора."})
		case first:
			add(&auto, CompFinding{Key: key, Level: "info", Title: u.id, Path: u.path, Detail: detail + ". Добавлена не из пакета; Bastion Terminal запомнил её как существующую."})
		case !first:
			add(&auto, CompFinding{Key: key, Level: "warn", Title: u.id, Path: u.path, New: isNew(key), Detail: detail + ". Появилась после первой проверки и не принадлежит ни одному пакету.",
				Advice: "Если это ваша программа (сайт, бот, панель) — нажмите «Это моё»."})
		}
	}
	file := ""
	for _, ln := range strings.Split(secs["shellrc"], "\n") {
		if strings.HasPrefix(ln, "@@f ") {
			file = strings.TrimPrefix(ln, "@@f ")
			continue
		}
		t := strings.TrimSpace(ln)
		if t == "" || file == "" {
			continue
		}
		why := suspicious(t)
		if why == "" && strings.Contains(t, "LD_PRELOAD") {
			why = "подменяет системные библиотеки для всех программ"
		}
		if why == "" || strings.Contains(why, "ключи входа") {
			continue
		}
		key := "rc:" + file + "\x00" + t
		add(&auto, CompFinding{Key: key, Level: "danger", Title: t, Path: file, New: isNew(key),
			Detail: "Выполняется при каждом входе на сервер (" + file + "). Подозрительно: " + why + ".",
			Advice: "Если строку добавили не вы, уберите её из файла и выясните, как она туда попала."})
	}
	c.moreAutostart(&auto)
	auto.Summary = fmt.Sprintf("Задач по расписанию: %d, служб при загрузке: %d", nTasks, len(units))

	// 4. Processes.
	procs := CompSection{ID: "procs", Title: "Подозрительные процессы",
		What: "Ищет запущенные программы, которые работают из временных папок (/tmp, /dev/shm) или из скрытых папок, уже удалены с диска или никогда там не были, притворяются частью системы, скрыты из списка процессов, а также известные майнеры криптовалюты.",
		Why:  "Вирусы любят временные папки, потому что писать туда может кто угодно. После запуска они часто удаляют свой файл, чтобы его не нашли. Майнеры занимают процессор сервера, чтобы зарабатывать для чужого кошелька.",
		Do:   "Майнер или программа из /tmp — почти наверняка взлом. Пометка «удалена с диска» часто остаётся просто после обновления: перезапустите службу или сервер, и она исчезнет.",
	}
	seenExe := map[string]bool{}
	for _, ln := range nonEmptyLines(secs["procs"]) {
		f := strings.SplitN(ln, "\t", 4)
		if len(f) < 3 {
			continue
		}
		pid, user, exe := f[0], f[1], f[2]
		args := ""
		if len(f) == 4 {
			args = strings.TrimSpace(f[3])
		}
		deleted := strings.HasSuffix(exe, " (deleted)")
		path := strings.TrimSuffix(exe, " (deleted)")
		key := "proc:" + path
		if seenExe[key] {
			continue
		}
		seenExe[key] = true
		title := firstNonEmpty(args, path)
		who := "PID " + pid
		if user != "" {
			who += ", пользователь " + user
		}
		switch {
		case reMiner.MatchString(path + " " + args):
			add(&procs, CompFinding{Key: key, Level: "danger", Title: title, New: isNew(key), Detail: who + ". Похоже на майнер криптовалюты: " + path + ".",
				Advice: "Сервер почти наверняка взломан. Найдите, как майнер запускается (расписание, службы), и только потом остановите процесс — иначе он вернётся."})
		case strings.HasPrefix(path, "/memfd:runc"): // Docker starts containers this way
		case strings.HasPrefix(path, "/memfd:"):
			add(&procs, CompFinding{Key: key, Level: "danger", Title: title, New: isNew(key), Detail: who + ". Программа работает прямо из памяти, на диске её никогда не было: " + path + ".",
				Advice: "Так запускают вредоносные программы, чтобы не оставлять файлов. Сохраните сведения о процессе до его остановки: после неё ничего не останется."})
		case tempPath(path):
			add(&procs, CompFinding{Key: key, Level: "danger", Title: title, New: isNew(key), Detail: who + ". Программа запущена из временной папки: " + path + map[bool]string{true: ", и её файл уже удалён", false: ""}[deleted] + ".",
				Advice: "Обычные программы так не работают. Сохраните сведения о процессе, найдите, кто его запустил, затем остановите."})
		case hiddenPath(path):
			add(&procs, CompFinding{Key: key, Level: "warn", Title: title, New: isNew(key), Detail: who + ". Программа запущена из скрытой папки: " + path + ".",
				Advice: "Так иногда работают инструменты разработчика, но так же прячутся и вирусы. Если не знаете, что это, — выясните."})
		case deleted:
			add(&procs, CompFinding{Key: key, Level: "warn", Title: title, New: isNew(key), Detail: who + ". Файл программы удалён с диска, а она продолжает работать: " + path + ".",
				Advice: "Чаще всего это просто старая версия после обновления — перезапустите службу или сервер. Если пометка не уходит, разберитесь, что это за программа."})
		}
	}
	for _, ln := range nonEmptyLines(secs["top"]) {
		f := strings.Fields(ln)
		if len(f) < 4 || !reMiner.MatchString(strings.Join(f[3:], " ")) {
			continue
		}
		key := "proc:" + f[3]
		if seenExe[key] {
			continue
		}
		seenExe[key] = true
		add(&procs, CompFinding{Key: key, Level: "danger", Title: strings.Join(f[4:], " "), New: isNew(key), Detail: "PID " + f[0] + ", пользователь " + f[1] + ", процессор " + f[2] + "%. Похоже на майнер криптовалюты.",
			Advice: "Сервер почти наверняка взломан. Найдите, как майнер запускается (расписание, службы), и только потом остановите процесс."})
	}
	c.moreProcs(&procs)
	if len(procs.Findings) == 0 {
		procs.Summary = "Ничего подозрительного среди запущенных программ"
	}

	// 5. Login keys.
	keys := CompSection{ID: "keys", Title: "Ключи входа",
		What: "Сравнивает ключи для входа по SSH (authorized_keys) у всех пользователей сервера с ключами на этом компьютере и с тем, что было при прошлой проверке.",
		Why:  "Самый тихий способ сохранить доступ после взлома — дописать свой ключ. Пароли можно сменить, а ключ так и останется работать.",
		Do:   "Если ключ появился без вас, удалите его в «Пользователи и ключи», смените свои ключи и посмотрите, кто заходил на сервер. Ключи коллег отметьте «Это моё».",
	}
	all := parseKeysDump(secs["keys"])
	for _, k := range all {
		if k.FP == "" {
			continue
		}
		key := "key:" + k.User + "\x00" + k.FP
		name := firstNonEmpty(k.Comment, "без подписи")
		title := k.User + ": " + name
		detail := fmt.Sprintf("%s, %s, файл %s", k.Type, k.FP, k.File)
		if uid, ok := passwd[k.User]; ok && uid > 0 && uid < 1000 {
			add(&keys, CompFinding{Key: key, Level: "warn", Title: title, Path: k.File, New: isNew(key), Detail: "Ключ для входа у служебного пользователя " + k.User + " — обычно под такими пользователями никто не входит. " + detail + ".",
				Advice: "Взломщики прячут свой ключ именно у служебных пользователей: туда редко заглядывают. Если ключ не ваш — удалите его."})
			continue
		}
		if _, mine := local[k.FP]; mine {
			continue
		}
		switch {
		case first:
			add(&keys, CompFinding{Key: key, Level: "info", Title: title, Path: k.File, Detail: "Этого ключа нет на вашем компьютере. " + detail + ". Возможно, это ключ коллеги или другого вашего устройства — Bastion Terminal запомнил его."})
		case !first:
			add(&keys, CompFinding{Key: key, Level: "danger", Title: title, Path: k.File, New: isNew(key), Detail: "Ключ появился после первой проверки, и его нет на вашем компьютере. " + detail + ".",
				Advice: "Если его добавили не вы и не коллега, удалите его прямо сейчас и проверьте «Кто заходил»."})
		}
	}
	keys.Summary = fmt.Sprintf("Ключей на сервере: %d", len(all))

	v.Sections = []CompSection{c.rootkit(), procs, c.network(), auto, keys, c.access(), suid, bins, c.files()}
	if d := c.containers(); d != nil {
		v.Sections = append(v.Sections, *d)
	}
	v.Sections = append(v.Sections, c.logs())
	order := map[string]int{"": 0, "info": 1, "warn": 2, "danger": 3}
	top := 0
	for i := range v.Sections {
		s := &v.Sections[i]
		if s.Findings == nil {
			s.Findings = []CompFinding{}
		}
		sort.SliceStable(s.Findings, func(x, y int) bool { return order[s.Findings[x].Level] > order[s.Findings[y].Level] })
		lvl := 0
		for _, f := range s.Findings {
			if order[f.Level] > lvl {
				lvl = order[f.Level]
			}
		}
		s.Level = map[int]string{0: "ok", 1: "ok", 2: "warn", 3: "danger"}[lvl]
		if lvl > top {
			top = lvl
		}
	}
	switch top {
	case 3:
		v.Level, v.Verdict = "danger", "Есть серьёзные признаки взлома"
	case 2:
		v.Level, v.Verdict = "warn", "Есть то, что стоит проверить"
	default:
		v.Level, v.Verdict = "clean", "Признаков взлома не найдено"
	}
	return v
}

// binaryPath limits the package check to programs and libraries: docs and
// data files are often trimmed on purpose and mean nothing.
func binaryPath(p string) bool {
	if strings.HasSuffix(p, ".pyc") || strings.Contains(p, "/__pycache__/") {
		return false
	}
	for _, d := range []string{"/bin/", "/sbin/", "/usr/bin/", "/usr/sbin/", "/lib/", "/lib64/", "/usr/lib/", "/usr/lib64/", "/usr/libexec/"} {
		if strings.HasPrefix(p, d) {
			return true
		}
	}
	return false
}

func absOnly(p string) string {
	if strings.HasPrefix(p, "/") {
		return p
	}
	return ""
}
