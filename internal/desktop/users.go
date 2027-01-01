package desktop

import (
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"bastion/internal/journal"
	"bastion/internal/sshx"
)

// AuthKey is one line of an authorized_keys file.
type AuthKey struct {
	User    string     `json:"user"`
	File    string     `json:"file"`
	Line    int        `json:"line"` // 1-based line in File
	Type    string     `json:"type"` // ssh-ed25519, ssh-rsa…
	Bits    int        `json:"bits,omitempty"`
	FP      string     `json:"fp"`
	Comment string     `json:"comment"`
	Options string     `json:"options,omitempty"` // from="…", command="…"
	Weak    string     `json:"weak,omitempty"`    // why the key type is weak, "" when fine
	Bastion bool       `json:"bastion"`           // Bastion logs in with this key
	Local   string     `json:"local,omitempty"`   // the key lives on this computer (label)
	LastUse *time.Time `json:"last_use,omitempty"`
}

// UserView is one account on the server.
type UserView struct {
	Name     string    `json:"name"`
	UID      int       `json:"uid"`
	Home     string    `json:"home"`
	Shell    string    `json:"shell"`
	System   bool      `json:"system"`   // uid 1–999 (service account)
	Shellok  bool      `json:"shell_ok"` // has a real login shell
	Password string    `json:"password"` // set | empty | locked | unknown
	Sudo     bool      `json:"sudo"`
	NoPass   bool      `json:"nopasswd"` // sudo without password
	Keys     []AuthKey `json:"keys"`
	CanSSH   bool      `json:"can_ssh"`
	SSHHow   string    `json:"ssh_how"` // human: "по ключу", "по ключу и паролю", why not
	Flags    []string  `json:"flags"`   // problems in plain words
	Bad      bool      `json:"bad"`     // at least one serious problem
	LastLog  string    `json:"last_login,omitempty"`
}

// UsersView is the account audit.
type UsersView struct {
	Users    []UserView        `json:"users"`
	Hidden   int               `json:"hidden"` // service accounts without any way to log in
	SSHD     map[string]string `json:"sshd"`
	Problems int               `json:"problems"`
	At       time.Time         `json:"at"`
}

const usersScript = `
sec passwd
cat /etc/passwd 2>/dev/null
sec shadow
if [ -r /etc/shadow ]; then
  awk -F: '{ s=$2; if (s=="") t="empty"; else if (s ~ /^[!*]/) t="locked"; else t="set"; print $1":"t }' /etc/shadow
fi
sec group
cat /etc/group 2>/dev/null
sec sudoers
cat /etc/sudoers /etc/sudoers.d/* 2>/dev/null | grep -v '^[[:space:]]*#' | grep -v '^[[:space:]]*$'
sec sshd
sshd -T 2>/dev/null | grep -Ei '^(permitrootlogin|passwordauthentication|kbdinteractiveauthentication|pubkeyauthentication|allowusers|allowgroups|denyusers|denygroups|authenticationmethods) '
sec lastlog
(lastlog 2>/dev/null || lastlog2 2>/dev/null) | tail -n +2
sec used
if has journalctl; then
  journalctl -q --no-pager -o short-iso --since=-90d -t sshd -t sshd-session 2>/dev/null | grep -E '(Accepted|Partial) publickey for ' | tail -n 2000
else
  cat /var/log/auth.log.1 /var/log/auth.log /var/log/secure 2>/dev/null | grep -E '(Accepted|Partial) publickey for ' | tail -n 2000
fi
sec keys
` + authorizedKeysDump

// parseKeysDump parses authorizedKeysDump output.
func parseKeysDump(sec string) []AuthKey {
	var out []AuthKey
	user, file, line := "", "", 0
	for _, ln := range strings.Split(sec, "\n") {
		if strings.HasPrefix(ln, "@@k ") {
			u, f, _ := strings.Cut(strings.TrimPrefix(ln, "@@k "), "\t")
			user, file, line = u, f, 0
			continue
		}
		line++
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "#") || file == "" {
			continue
		}
		pk, comment, opts, _, err := ssh.ParseAuthorizedKey([]byte(t))
		if err != nil {
			out = append(out, AuthKey{User: user, File: file, Line: line, Type: "?", Comment: "строка не похожа на ключ", Weak: "строку не удалось прочитать как ключ"})
			continue
		}
		k := AuthKey{User: user, File: file, Line: line, Type: pk.Type(), FP: ssh.FingerprintSHA256(pk), Comment: comment, Options: strings.Join(opts, ",")}
		switch pk.Type() {
		case ssh.KeyAlgoRSA:
			if cpk, ok := pk.(ssh.CryptoPublicKey); ok {
				if r, ok := cpk.CryptoPublicKey().(*rsa.PublicKey); ok {
					k.Bits = r.N.BitLen()
					if k.Bits < 2048 {
						k.Weak = fmt.Sprintf("RSA %d бит — слишком короткий, такие ключи подбирают", k.Bits)
					}
				}
			}
		case ssh.KeyAlgoDSA:
			k.Weak = "DSA — устаревший тип ключа, современный SSH его не принимает"
		}
		out = append(out, k)
	}
	return out
}

// lastKeyUse maps key fingerprint → last login with it.
func lastKeyUse(sec string, now time.Time) map[string]time.Time {
	out := map[string]time.Time{}
	for _, ln := range strings.Split(sec, "\n") {
		m := reAuthLine.FindStringSubmatch(ln)
		if m == nil || m[7] == "" {
			continue
		}
		t := parseLogTime(ln, now)
		if t.After(out[m[7]]) {
			out[m[7]] = t
		}
	}
	return out
}

func badShell(sh string) bool {
	if sh == "" {
		return false
	}
	for _, x := range []string{"nologin", "/false", "/sync", "/halt", "/shutdown", "bastion-proxy-nologin"} {
		if strings.Contains(sh, x) {
			return true
		}
	}
	return false
}

// Users audits accounts: who can log in and how, sudo rights, keys.
func (a *App) Users(id string) (UsersView, error) {
	secs, err := a.probe(id, usersScript, 60*time.Second)
	if err != nil {
		return UsersView{}, err
	}
	a.mu.Lock()
	sv := a.sess(id).server
	a.mu.Unlock()
	a.recordKeyScan(id, parseKeysDump(secs["keys"]))
	return buildUsers(secs, loginKeys(sv), localKeys(sv), time.Now()), nil
}

func buildUsers(secs map[string]string, bastionKeys map[string]bool, local map[string]string, now time.Time) UsersView {
	v := UsersView{Users: []UserView{}, SSHD: map[string]string{}, At: now}
	for _, ln := range nonEmptyLines(secs["sshd"]) {
		k, val, _ := strings.Cut(ln, " ")
		v.SSHD[strings.ToLower(k)] = strings.TrimSpace(val)
	}
	pw := map[string]string{}
	for _, ln := range nonEmptyLines(secs["shadow"]) {
		u, st, _ := strings.Cut(ln, ":")
		pw[u] = st
	}
	// group membership: sudo / wheel / admin
	groups := map[string][]string{} // group → members
	gid := map[string]string{}      // gid → group name
	for _, ln := range nonEmptyLines(secs["group"]) {
		f := strings.Split(ln, ":")
		if len(f) < 4 {
			continue
		}
		gid[f[2]] = f[0]
		if f[3] != "" {
			groups[f[0]] = strings.Split(f[3], ",")
		}
	}
	sudoers := nonEmptyLines(secs["sudoers"])
	lastlog := map[string]string{}
	for _, ln := range nonEmptyLines(secs["lastlog"]) {
		f := strings.Fields(ln)
		if len(f) < 2 {
			continue
		}
		if strings.Contains(ln, "Never logged in") || strings.Contains(ln, "**Never") {
			lastlog[f[0]] = "никогда"
			continue
		}
		// Username Port From Latest — Latest is the last 6 fields (date).
		if len(f) >= 6 {
			raw := strings.Join(f[len(f)-6:], " ")
			if t, err := time.Parse("Mon Jan 2 15:04:05 -0700 2006", raw); err == nil {
				lastlog[f[0]] = t.Local().Format("02.01.2006 15:04")
			} else {
				lastlog[f[0]] = raw
			}
		}
	}
	keys := parseKeysDump(secs["keys"])
	used := lastKeyUse(secs["used"], now)
	keysBy := map[string][]AuthKey{}
	for _, k := range keys {
		k.Bastion = bastionKeys[k.FP]
		k.Local = local[k.FP]
		if t, ok := used[k.FP]; ok {
			tt := t
			k.LastUse = &tt
		}
		keysBy[k.User] = append(keysBy[k.User], k)
	}
	permitRoot := strings.ToLower(v.SSHD["permitrootlogin"])
	pwAuth := v.SSHD["passwordauthentication"] != "no"
	kbd := v.SSHD["kbdinteractiveauthentication"]
	pubAuth := v.SSHD["pubkeyauthentication"] != "no"
	allow := strings.Fields(v.SSHD["allowusers"])
	deny := strings.Fields(v.SSHD["denyusers"])

	for _, ln := range nonEmptyLines(secs["passwd"]) {
		f := strings.Split(ln, ":")
		if len(f) < 7 {
			continue
		}
		uid, _ := strconv.Atoi(f[2])
		u := UserView{Name: f[0], UID: uid, Home: f[5], Shell: f[6], Keys: keysBy[f[0]], Flags: []string{}, LastLog: lastlog[f[0]]}
		if u.Keys == nil {
			u.Keys = []AuthKey{}
		}
		u.System = uid > 0 && uid < 1000 || uid == 65534
		u.Shellok = !badShell(u.Shell)
		u.Password = pw[u.Name]
		if u.Password == "" {
			u.Password = "unknown"
		}
		primary := gid[f[3]]
		for _, g := range []string{"sudo", "wheel", "admin"} {
			if primary == g {
				u.Sudo = true
			}
			for _, m := range groups[g] {
				if m == u.Name {
					u.Sudo = true
				}
			}
		}
		for _, s := range sudoers {
			fs := strings.Fields(s)
			if len(fs) == 0 {
				continue
			}
			who := fs[0]
			mine := who == u.Name
			if strings.HasPrefix(who, "%") {
				g := who[1:]
				mine = primary == g
				for _, m := range groups[g] {
					if m == u.Name {
						mine = true
					}
				}
			}
			if !mine || strings.HasPrefix(who, "Defaults") {
				continue
			}
			u.Sudo = true
			if strings.Contains(s, "NOPASSWD") {
				u.NoPass = true
			}
		}
		if uid == 0 {
			u.Sudo = true
		}

		// Can this account log in over SSH, and how?
		var how []string
		reason := ""
		switch {
		case !u.Shellok:
			reason = "нет оболочки для входа"
		case contains(deny, u.Name):
			reason = "запрещён в настройках SSH (DenyUsers)"
		case len(allow) > 0 && !containsUser(allow, u.Name):
			reason = "не входит в список разрешённых (AllowUsers)"
		case uid == 0 && permitRoot == "no":
			reason = "вход root по SSH запрещён"
		}
		if reason == "" {
			pwOK := u.Password == "set" || u.Password == "empty"
			rootNoPw := uid == 0 && (permitRoot == "prohibit-password" || permitRoot == "without-password" || permitRoot == "forced-commands-only")
			canKey := pubAuth && len(u.Keys) > 0
			canPw := pwOK && (pwAuth || kbd == "yes") && !rootNoPw
			if am := strings.TrimSpace(v.SSHD["authenticationmethods"]); am != "" && am != "any" {
				// Every login must pass one whole chain, e.g. "publickey,keyboard-interactive".
				for _, chain := range strings.Fields(am) {
					ok, words := true, []string{}
					methods := strings.Split(chain, ",")
					withKey := false
					for _, m := range methods {
						if strings.HasPrefix(m, "publickey") {
							withKey = true
						}
					}
					for _, m := range methods {
						switch {
						case strings.HasPrefix(m, "publickey"):
							ok = ok && canKey
							words = append(words, "ключ")
						case m == "password":
							ok = ok && pwOK && !rootNoPw
							words = append(words, "пароль")
						case strings.HasPrefix(m, "keyboard-interactive"):
							if withKey {
								words = append(words, "код из приложения")
							} else {
								ok = ok && pwOK && !rootNoPw
								words = append(words, "пароль")
							}
						default:
							words = append(words, m)
						}
					}
					if ok {
						how = append(how, strings.Join(words, " + "))
					}
				}
				if len(how) == 0 {
					reason = "не проходит обязательные шаги входа (" + am + ")"
				}
			} else {
				if canKey {
					how = append(how, "по ключу")
				}
				if canPw {
					how = append(how, "по паролю")
				}
				if len(how) == 0 {
					reason = "нет ни ключа, ни разрешённого пароля"
				}
			}
		}
		u.CanSSH = len(how) > 0
		if u.CanSSH {
			u.SSHHow = strings.Join(how, " или ")
		} else {
			u.SSHHow = reason
		}

		// Problems in plain words.
		if u.Password == "empty" && u.Shellok {
			u.Flags = append(u.Flags, "пустой пароль — войти может кто угодно")
			u.Bad = true
		}
		if uid == 0 && u.Name != "root" {
			u.Flags = append(u.Flags, "второй root: у учётной записи полные права администратора")
			u.Bad = true
		}
		if u.NoPass && u.Name != "root" {
			u.Flags = append(u.Flags, "sudo без пароля: украденный ключ сразу даёт полные права")
		}
		if u.System && u.Shellok && (u.Password == "set" || len(u.Keys) > 0) {
			u.Flags = append(u.Flags, "служебная учётная запись, но в неё можно войти")
			u.Bad = true
		}
		for _, k := range u.Keys {
			if k.Weak != "" {
				u.Flags = append(u.Flags, "слабый ключ: "+k.Weak)
			}
		}
		if len(u.Flags) > 0 {
			v.Problems++
		}
		if u.System && !u.CanSSH && len(u.Keys) == 0 && len(u.Flags) == 0 {
			v.Hidden++
			continue
		}
		v.Users = append(v.Users, u)
	}
	sort.SliceStable(v.Users, func(i, j int) bool {
		ri, rj := userRank(v.Users[i]), userRank(v.Users[j])
		if ri != rj {
			return ri < rj
		}
		return v.Users[i].UID < v.Users[j].UID
	})
	return v
}

func userRank(u UserView) int {
	switch {
	case u.Bad:
		return 0
	case u.UID == 0:
		return 1
	case u.CanSSH:
		return 2
	case !u.System:
		return 3
	}
	return 4
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// containsUser matches AllowUsers entries, which may be "user@host" patterns.
func containsUser(list []string, u string) bool {
	for _, x := range list {
		name, _, _ := strings.Cut(x, "@")
		if name == u || name == "*" {
			return true
		}
	}
	return false
}

// RemoveKey deletes one key (by fingerprint) from a user's authorized_keys.
// It refuses to remove a key Bastion logs in with, or the last key of the
// account Bastion uses when password login is off — either would lock you out.
func (a *App) RemoveKey(id, user, file, fp string) error {
	c, err := a.client(id)
	if err != nil {
		return err
	}
	a.mu.Lock()
	s := a.sess(id)
	sv := s.server
	a.mu.Unlock()
	if user == sv.User && loginKeys(sv)[fp] {
		return &sshx.UserError{Msg: "Этим ключом Bastion Terminal входит на сервер.", Hint: "Если удалить его, вы потеряете доступ. Сначала добавьте другой ключ и переключите на него профиль сервера."}
	}
	view, err := a.Users(id)
	if err != nil {
		return err
	}
	var target *UserView
	for i := range view.Users {
		if view.Users[i].Name == user {
			target = &view.Users[i]
		}
	}
	if target == nil {
		return fmt.Errorf("пользователь %s не найден", user)
	}
	found, remain := false, 0
	for _, k := range target.Keys {
		if k.FP == fp && k.File == file {
			found = true
		} else {
			remain++
		}
	}
	if !found {
		return errors.New("ключ уже удалён или файл изменился — обновите список")
	}
	if user == sv.User && remain == 0 && view.SSHD["passwordauthentication"] == "no" {
		return &sshx.UserError{Msg: "Это последний ключ пользователя " + user + ", а вход по паролю выключен.", Hint: "После удаления на сервер не войти. Сначала добавьте другой ключ."}
	}
	if _, err := a.rewriteKeyFile(c, file, fp, user == sv.User); err != nil {
		return err
	}
	_ = a.journal.Append(journal.Entry{Server: sv.Name, ServerID: id, Event: "key-remove", Detail: fmt.Sprintf("%s: удалён ключ %s из %s", user, fp, file)})
	go a.rebaselinePaths(id, []string{file})
	return nil
}

// rewriteKeyFile removes every line with the given key fingerprint from an
// authorized_keys file: atomically, keeping owner and mode, only if the file
// did not change since it was read, with a dated copy left next to it.
// Returns the number of lines removed. own: the file belongs to the account
// Bastion logs in as, so no sudo is needed.
func (a *App) rewriteKeyFile(c *sshx.Client, file, fp string, own bool) (int, error) {
	ctx, cancel := ctxTimeout(time.Minute)
	defer cancel()
	sudo := c.Sudo
	if own {
		sudo = func(cmd string) string { return cmd }
	}
	r, err := c.Run(ctx, sudo("cat "+sshx.ShellQuote(file)))
	if err != nil {
		return 0, err
	}
	if r.Code != 0 {
		return 0, opError("Не удалось прочитать "+file, r)
	}
	old := r.Stdout
	lines := strings.SplitAfter(old, "\n")
	var keep strings.Builder
	removed := 0
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if t != "" && !strings.HasPrefix(t, "#") {
			if pk, _, _, _, err := ssh.ParseAuthorizedKey([]byte(t)); err == nil && ssh.FingerprintSHA256(pk) == fp {
				removed++
				continue
			}
		}
		keep.WriteString(ln)
	}
	if removed == 0 {
		return 0, errors.New("ключ не найден в файле — обновите список")
	}
	sum := sha256.Sum256([]byte(old))
	// Replace atomically, keeping owner and mode, only if the file did not
	// change since we read it; a copy stays next to it.
	script := fmt.Sprintf(`set -e
f=%s
[ "$(sha256sum "$f" | cut -d' ' -f1)" = %s ] || { echo 'файл изменился, пока мы его читали' >&2; exit 3; }
cp -p "$f" "$f.bastion-$(date +%%Y%%m%%d-%%H%%M%%S)"
t="$f.bastion-tmp"
cat > "$t"
chown --reference="$f" "$t" 2>/dev/null || true
chmod --reference="$f" "$t" 2>/dev/null || chmod 600 "$t"
mv "$t" "$f"
`, sshx.ShellQuote(file), hex.EncodeToString(sum[:]))
	r, err = c.RunInput(ctx, sudo("sh -c "+sshx.ShellQuote(script+"exit 0")), []byte(keep.String()))
	if err != nil {
		return 0, err
	}
	if r.Code != 0 {
		return 0, opError("Ключ не удалён", r)
	}
	return removed, nil
}
