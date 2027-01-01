package desktop

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"bastion/internal/inventory"
	"bastion/internal/journal"
	"bastion/internal/sshx"
)

// ---------------------------------------------------------------------------
// Key manager: the SSH keys on this computer, which servers accept each of
// them, creating a new key, putting it on a server and rotating it (new key in,
// login proven, old key out).

// LocalKey is a key this computer can log in with.
type LocalKey struct {
	Name      string     `json:"name"`           // file name, or the agent's comment
	Path      string     `json:"path,omitempty"` // private key file; "" for agent-only keys
	Type      string     `json:"type"`           // plain words: "Ed25519", "RSA 4096 бит"
	FP        string     `json:"fp"`
	Pub       string     `json:"pub"` // the public line to paste into authorized_keys
	Comment   string     `json:"comment"`
	Created   *time.Time `json:"created,omitempty"`
	Encrypted bool       `json:"encrypted"` // the private key file is protected by a passphrase
	Agent     bool       `json:"agent"`     // held by ssh-agent
	Weak      string     `json:"weak,omitempty"`
	Uses      []KeyUse   `json:"uses"`
}

// KeyUse is one server that accepts a key.
type KeyUse struct {
	ServerID string    `json:"server_id"`
	Server   string    `json:"server"`
	Users    []string  `json:"users"`   // accounts whose authorized_keys hold the key
	Profile  bool      `json:"profile"` // Bastion logs in to this server with this key
	Checked  time.Time `json:"checked"`
}

// KeyServer is the key picture of one server.
type KeyServer struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Online  bool       `json:"online"`
	KeyFile string     `json:"key_file,omitempty"` // the profile's key
	Auth    string     `json:"auth"`               // how Bastion logs in, in plain words
	Checked *time.Time `json:"checked,omitempty"`
	Unknown []AuthKey  `json:"unknown"` // keys on the server that are not on this computer
	Total   int        `json:"total"`
}

// KeysView is the whole key manager screen.
type KeysView struct {
	Dir     string      `json:"dir"`
	Keys    []LocalKey  `json:"keys"`
	Servers []KeyServer `json:"servers"`
}

// keyScan is what one server's authorized_keys held at the last look.
type keyScan struct {
	At   time.Time `json:"at"`
	Keys []AuthKey `json:"keys"`
}

type keyScans struct {
	mu     sync.Mutex
	loaded bool
	by     map[string]keyScan
}

func (a *App) keymapFile() string { return a.stateFile("keymap.json") }

func (a *App) loadKeyScansLocked() {
	if a.keyScans.loaded {
		return
	}
	a.keyScans.loaded = true
	a.keyScans.by = map[string]keyScan{}
	if b, err := os.ReadFile(a.keymapFile()); err == nil {
		_ = json.Unmarshal(b, &a.keyScans.by)
	}
}

// recordKeyScan remembers which keys a server accepts (called whenever we read
// its authorized_keys anyway: the Users tab, a key scan, after an install).
func (a *App) recordKeyScan(serverID string, keys []AuthKey) {
	if serverID == "" || serverID == "probe" {
		return
	}
	a.keyScans.mu.Lock()
	defer a.keyScans.mu.Unlock()
	a.loadKeyScansLocked()
	if keys == nil {
		keys = []AuthKey{}
	}
	a.keyScans.by[serverID] = keyScan{At: time.Now(), Keys: keys}
	if b, err := json.Marshal(a.keyScans.by); err == nil {
		_ = writeFileAtomic(a.keymapFile(), b)
	}
}

func (a *App) keyScansCopy() map[string]keyScan {
	a.keyScans.mu.Lock()
	defer a.keyScans.mu.Unlock()
	a.loadKeyScansLocked()
	out := make(map[string]keyScan, len(a.keyScans.by))
	for k, v := range a.keyScans.by {
		out[k] = v
	}
	return out
}

func sshDir() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(h, ".ssh")
}

// keyTypeWords describes a public key in plain words and says if it is weak.
func keyTypeWords(pk ssh.PublicKey) (string, string) {
	switch pk.Type() {
	case ssh.KeyAlgoED25519:
		return "Ed25519", ""
	case ssh.KeyAlgoSKED25519:
		return "Ed25519 на аппаратном ключе", ""
	case ssh.KeyAlgoSKECDSA256:
		return "ECDSA на аппаратном ключе", ""
	case ssh.KeyAlgoRSA:
		if cpk, ok := pk.(ssh.CryptoPublicKey); ok {
			if r, ok := cpk.CryptoPublicKey().(*rsa.PublicKey); ok {
				bits := r.N.BitLen()
				if bits < 2048 {
					return fmt.Sprintf("RSA %d бит", bits), "слишком короткий ключ — такие подбирают; создайте новый"
				}
				return fmt.Sprintf("RSA %d бит", bits), ""
			}
		}
		return "RSA", ""
	case ssh.KeyAlgoDSA:
		return "DSA", "устаревший тип: современный SSH его не принимает"
	case ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521:
		return "ECDSA", ""
	}
	return pk.Type(), ""
}

// readLocalKey reads a private key file and its .pub neighbour.
func readLocalKey(path string) (LocalKey, ssh.PublicKey, bool) {
	k := LocalKey{Name: filepath.Base(path), Path: path}
	var pk ssh.PublicKey
	if b, err := os.ReadFile(path + ".pub"); err == nil {
		if p, comment, _, _, err := ssh.ParseAuthorizedKey(b); err == nil {
			pk, k.Comment = p, comment
		}
	}
	priv, err := os.ReadFile(path)
	if err != nil {
		if pk == nil {
			return k, nil, false
		}
	} else {
		if !strings.Contains(string(priv), "PRIVATE KEY") {
			return k, nil, false
		}
		if signer, err := ssh.ParsePrivateKey(priv); err == nil {
			if pk == nil {
				pk = signer.PublicKey()
			}
		} else {
			var pe *ssh.PassphraseMissingError
			if !errors.As(err, &pe) {
				return k, nil, false
			}
			k.Encrypted = true
			if pk == nil && pe.PublicKey != nil {
				pk = pe.PublicKey
			}
		}
		if st, err := os.Stat(path); err == nil {
			t := st.ModTime()
			k.Created = &t
		}
	}
	if pk == nil {
		return k, nil, false
	}
	k.FP = ssh.FingerprintSHA256(pk)
	k.Pub = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pk)))
	if k.Comment != "" {
		k.Pub += " " + k.Comment
	}
	k.Type, k.Weak = keyTypeWords(pk)
	return k, pk, true
}

// localKeyList finds the key pairs on this computer: ~/.ssh, the key files of
// server profiles and whatever ssh-agent holds.
func (a *App) localKeyList(servers []inventory.Server) []LocalKey {
	var out []LocalKey
	seen := map[string]int{}
	add := func(k LocalKey) {
		if i, ok := seen[k.FP]; ok {
			if out[i].Path == "" && k.Path != "" {
				k.Agent = k.Agent || out[i].Agent
				out[i] = k
			} else if k.Agent {
				out[i].Agent = true
			}
			return
		}
		seen[k.FP] = len(out)
		out = append(out, k)
	}
	paths := map[string]bool{}
	if dir := sshDir(); dir != "" {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			n := e.Name()
			if e.IsDir() || strings.HasSuffix(n, ".pub") || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "known_hosts") ||
				n == "config" || n == "authorized_keys" || n == "authorized_keys2" || strings.Contains(n, ".bastion-") {
				continue
			}
			paths[filepath.Join(dir, n)] = true
		}
	}
	for _, sv := range servers {
		if sv.KeyFile != "" {
			paths[expandHome(sv.KeyFile)] = true
		}
	}
	list := make([]string, 0, len(paths))
	for p := range paths {
		list = append(list, p)
	}
	sort.Strings(list)
	for _, p := range list {
		if k, _, ok := readLocalKey(p); ok {
			add(k)
		}
	}
	if keys, err := sshx.AgentKeys(3 * time.Second); err == nil {
		for _, ak := range keys {
			pk, err := ssh.ParsePublicKey(ak.Blob)
			if err != nil {
				continue
			}
			k := LocalKey{Name: firstNonEmpty(ak.Comment, "ключ в ssh-agent"), Comment: ak.Comment, FP: ssh.FingerprintSHA256(pk), Agent: true,
				Pub: strings.TrimSpace(strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pk))) + " " + ak.Comment)}
			k.Type, k.Weak = keyTypeWords(pk)
			add(k)
		}
	}
	return out
}

// keyFileFPs returns the fingerprint of a profile's key file ("" when unreadable).
func keyFileFP(path string) string {
	if path == "" {
		return ""
	}
	if k, _, ok := readLocalKey(expandHome(path)); ok {
		return k.FP
	}
	return ""
}

func authWords(sv inventory.Server, method string) string {
	switch method {
	case "key":
		return "по ключу " + filepath.Base(sv.KeyFile)
	case "agent":
		return "по ключу из ssh-agent"
	case "password":
		return "по паролю"
	case "keyboard-interactive":
		return "по ключу и коду"
	}
	switch {
	case sv.KeyFile != "":
		return "по ключу " + filepath.Base(sv.KeyFile)
	case sv.AskPassword:
		return "по паролю"
	}
	return "по ключу из ssh-agent"
}

// Keys returns the key manager picture from what is known locally (no
// network): local keys and the last look at every server's authorized_keys.
func (a *App) Keys() KeysView {
	servers := a.store.Servers()
	scans := a.keyScansCopy()
	v := KeysView{Dir: sshDir(), Keys: a.localKeyList(servers), Servers: []KeyServer{}}
	local := map[string]int{}
	for i, k := range v.Keys {
		local[k.FP] = i
		v.Keys[i].Uses = []KeyUse{}
	}
	a.mu.Lock()
	online := map[string]string{}
	for _, sv := range servers {
		if s := a.sessions[sv.ID]; s != nil && s.state == "online" && s.client != nil {
			online[sv.ID] = s.client.AuthMethod
		}
	}
	a.mu.Unlock()
	for _, sv := range servers {
		method, isOnline := online[sv.ID]
		ks := KeyServer{ID: sv.ID, Name: sv.Name, Online: isOnline, KeyFile: sv.KeyFile, Auth: authWords(sv, method), Unknown: []AuthKey{}}
		profileFP := keyFileFP(sv.KeyFile)
		scan, scanned := scans[sv.ID]
		if scanned {
			t := scan.At
			ks.Checked = &t
			ks.Total = len(scan.Keys)
		}
		users := map[string][]string{}
		for _, k := range scan.Keys {
			if k.FP == "" {
				continue
			}
			if _, ok := local[k.FP]; ok {
				if !contains(users[k.FP], k.User) {
					users[k.FP] = append(users[k.FP], k.User)
				}
				continue
			}
			ks.Unknown = append(ks.Unknown, k)
		}
		for fp, us := range users {
			i := local[fp]
			v.Keys[i].Uses = append(v.Keys[i].Uses, KeyUse{ServerID: sv.ID, Server: sv.Name, Users: us, Profile: fp == profileFP, Checked: scan.At})
		}
		if profileFP != "" {
			if i, ok := local[profileFP]; ok && users[profileFP] == nil {
				// Bastion uses this key but we have not looked at the server yet.
				v.Keys[i].Uses = append(v.Keys[i].Uses, KeyUse{ServerID: sv.ID, Server: sv.Name, Users: []string{}, Profile: true})
			}
		}
		v.Servers = append(v.Servers, ks)
	}
	for i := range v.Keys {
		sort.Slice(v.Keys[i].Uses, func(x, y int) bool { return v.Keys[i].Uses[x].Server < v.Keys[i].Uses[y].Server })
	}
	return v
}

// ScanKeys reads authorized_keys on every connected server (in parallel) and
// returns the refreshed picture. Servers that are not connected keep their
// last known state.
func (a *App) ScanKeys() KeysView {
	a.mu.Lock()
	var ids []string
	for id, s := range a.sessions {
		if s.state == "online" && s.client != nil {
			ids = append(ids, id)
		}
	}
	a.mu.Unlock()
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			_ = a.scanServerKeys(id)
		}(id)
	}
	wg.Wait()
	return a.Keys()
}

func (a *App) scanServerKeys(id string) error {
	secs, err := a.probe(id, "sec keys\n"+authorizedKeysDump, 45*time.Second)
	if err != nil {
		return err
	}
	a.recordKeyScan(id, parseKeysDump(secs["keys"]))
	return nil
}

var reKeyName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// GenerateKey creates a new Ed25519 key pair in ~/.ssh. The passphrase is
// optional: with one, the key file is useless to whoever copies it, and
// Bastion asks for the passphrase when it connects.
func (a *App) GenerateKey(name, comment, passphrase string) (LocalKey, error) {
	name = strings.TrimSpace(name)
	if !reKeyName.MatchString(name) || strings.HasSuffix(name, ".pub") {
		return LocalKey{}, &sshx.UserError{Msg: "Недопустимое имя файла ключа.", Hint: "Латинские буквы, цифры, точка, дефис и подчёркивание, например bastion_vps."}
	}
	dir := sshDir()
	if dir == "" {
		return LocalKey{}, errors.New("не удалось найти домашнюю папку")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return LocalKey{}, err
	}
	path := filepath.Join(dir, name)
	for _, p := range []string{path, path + ".pub"} {
		if _, err := os.Stat(p); err == nil {
			return LocalKey{}, &sshx.UserError{Msg: "Файл " + p + " уже есть.", Hint: "Выберите другое имя: существующий ключ Bastion Terminal не перезаписывает."}
		}
	}
	comment = strings.TrimSpace(comment)
	if comment == "" {
		host, _ := os.Hostname()
		comment = fmt.Sprintf("bastion-%s-%s", strings.SplitN(firstNonEmpty(host, "pc"), ".", 2)[0], time.Now().Format("2006-01-02"))
	}
	if strings.ContainsAny(comment, "\r\n") {
		return LocalKey{}, errors.New("комментарий должен быть одной строкой")
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return LocalKey{}, err
	}
	var block *pem.Block
	if passphrase != "" {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(priv, comment, []byte(passphrase))
	} else {
		block, err = ssh.MarshalPrivateKey(priv, comment)
	}
	if err != nil {
		return LocalKey{}, err
	}
	spk, err := ssh.NewPublicKey(pub)
	if err != nil {
		return LocalKey{}, err
	}
	pubLine := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(spk))) + " " + comment + "\n"
	if err := writeNew(path, pem.EncodeToMemory(block), 0o600); err != nil {
		return LocalKey{}, err
	}
	if err := writeNew(path+".pub", []byte(pubLine), 0o644); err != nil {
		_ = os.Remove(path)
		return LocalKey{}, err
	}
	_ = a.journal.Append(journal.Entry{Event: "key-new", Detail: fmt.Sprintf("создан ключ %s (%s)", path, ssh.FingerprintSHA256(spk))})
	k, _, _ := readLocalKey(path)
	k.Uses = []KeyUse{}
	return k, nil
}

// writeNew creates a file that must not exist yet.
func writeNew(p string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		_ = os.Remove(p)
		return err
	}
	return f.Close()
}

// publicKeyLine returns the authorized_keys line for a local private key.
func publicKeyLine(path string) (string, string, error) {
	path = expandHome(path)
	if b, err := os.ReadFile(path + ".pub"); err == nil {
		if pk, comment, _, _, err := ssh.ParseAuthorizedKey(b); err == nil {
			line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pk)))
			if comment != "" {
				line += " " + comment
			}
			return line, ssh.FingerprintSHA256(pk), nil
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", "", &sshx.UserError{Msg: "Файл ключа не читается: " + path, Hint: "Проверьте, что файл существует."}
	}
	signer, err := ssh.ParsePrivateKey(b)
	if err != nil {
		var pe *ssh.PassphraseMissingError
		if errors.As(err, &pe) && pe.PublicKey != nil {
			return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pe.PublicKey))), ssh.FingerprintSHA256(pe.PublicKey), nil
		}
		return "", "", &sshx.UserError{Msg: "Ключ защищён паролем, а файла " + filepath.Base(path) + ".pub рядом нет.", Hint: "Положите рядом открытую часть ключа (.pub)."}
	}
	pk := signer.PublicKey()
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pk))), ssh.FingerprintSHA256(pk), nil
}

// installKeyScript appends a key line to a user's authorized_keys (the first
// AuthorizedKeysFile entry sshd uses), creating ~/.ssh with the right rights.
// Prints the file path. Idempotent: an existing identical key is kept.
const installKeyScript = `set -e
u=$1; k=$2
h=$(getent passwd "$u" 2>/dev/null | cut -d: -f6 || true)
if [ -z "$h" ] && [ "$u" = "$(id -un)" ]; then h=$HOME; fi
[ -n "$h" ] || { echo "пользователь $u не найден" >&2; exit 2; }
g=$(id -gn "$u" 2>/dev/null || echo "$u")
AKF=$(sshd -T 2>/dev/null | awk '$1=="authorizedkeysfile"{print $2; exit}')
case "$AKF" in ""|none) AKF=.ssh/authorized_keys;; esac
f=$(printf '%s' "$AKF" | sed "s#%h#$h#g; s#%u#$u#g; s#%%#%#g")
case "$f" in /*) ;; *) f="$h/$f";; esac
d=$(dirname "$f")
if [ ! -d "$d" ]; then mkdir -p "$d"; chmod 700 "$d"; chown "$u:$g" "$d" 2>/dev/null || true; fi
[ -f "$f" ] || { : > "$f"; chmod 600 "$f"; chown "$u:$g" "$f" 2>/dev/null || true; }
kb=$(printf '%s\n' "$k" | awk '{print $1" "$2}')
if awk -v kb="$kb" '{ for (i=1;i<NF;i++) if ($i" "$(i+1)==kb) found=1 } END { exit !found }' "$f"; then
  echo "exists $f"; exit 0
fi
cp -p "$f" "$f.bastion-$(date +%Y%m%d-%H%M%S)" 2>/dev/null || true
if [ -s "$f" ] && [ -n "$(tail -c1 "$f")" ]; then echo >> "$f"; fi
printf '%s\n' "$k" >> "$f"
chmod 600 "$f"
echo "added $f"
`

// InstallKey puts a local key on the server for a user (empty = the account
// Bastion logs in as). Nothing is removed.
func (a *App) InstallKey(serverID, keyPath, user string) (string, error) {
	c, err := a.client(serverID)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	sv := a.sess(serverID).server
	a.mu.Unlock()
	line, fp, err := publicKeyLine(keyPath)
	if err != nil {
		return "", err
	}
	if user == "" {
		user = sv.User
	}
	file, added, err := a.installKey(c, sv, user, line)
	if err != nil {
		return "", err
	}
	if added {
		_ = a.journal.Append(journal.Entry{Server: sv.Name, ServerID: serverID, Event: "key-install", Detail: fmt.Sprintf("%s: добавлен ключ %s в %s", user, fp, file)})
		go a.rebaselinePaths(serverID, []string{file})
	}
	go func() { _ = a.scanServerKeys(serverID) }()
	return file, nil
}

func (a *App) installKey(c *sshx.Client, sv inventory.Server, user, line string) (string, bool, error) {
	if !reUserName.MatchString(user) {
		return "", false, fmt.Errorf("недопустимое имя пользователя %q", user)
	}
	ctx, cancel := ctxTimeout(time.Minute)
	defer cancel()
	cmd := "sh -c " + sshx.ShellQuote(installKeyScript) + " bastion-key " + sshx.ShellQuote(user) + " " + sshx.ShellQuote(line)
	if user != sv.User {
		cmd = c.Sudo(cmd)
	}
	r, err := c.Run(ctx, cmd)
	if err != nil {
		return "", false, err
	}
	if r.Code != 0 {
		return "", false, opError("Ключ не добавлен", r)
	}
	out := strings.TrimSpace(r.Stdout)
	if i := strings.LastIndex(out, "\n"); i >= 0 {
		out = out[i+1:]
	}
	verb, file, _ := strings.Cut(out, " ")
	return file, verb == "added", nil
}

var reUserName = regexp.MustCompile(`^[a-z_][a-z0-9_.-]{0,31}$`)

// proveKeyLogin opens a brand-new session with ONLY the given key (no agent,
// no password). On a server that asks for a code after the key, the code
// prompt is allowed too — the key still has to be accepted first, because
// such a server never lets a code alone in.
func (a *App) proveKeyLogin(ctx context.Context, sv inventory.Server, rt inventory.Route, keyPath, user string, codeAfterKey bool) error {
	t := sv
	t.AskPassword = false
	if keyPath != "" {
		t.KeyFile, t.UseAgent = keyPath, false
	}
	if user != "" {
		t.User = user
	}
	c, err := sshx.Connect(ctx, t, a.sshConfig(t, rt, true))
	if err != nil && codeAfterKey {
		c, err = sshx.Connect(ctx, t, a.sshConfig(t, rt, false))
	}
	if err != nil {
		return err
	}
	defer c.Close()
	a.recordOwnConn(sv.ID, c)
	r, err := c.Run(ctx, "echo bastion-key-ok")
	if err != nil || !strings.Contains(r.Stdout, "bastion-key-ok") {
		return fmt.Errorf("сессия открылась, но команда не выполнилась: %v", err)
	}
	return nil
}

// ProveLogin opens a separate session as another account on the server with
// the key Bastion already uses (no password) — proof that this account can
// log in before anything relies on it.
func (a *App) ProveLogin(serverID, user string) error {
	c, err := a.client(serverID)
	if err != nil {
		return err
	}
	if !reUserName.MatchString(user) {
		return fmt.Errorf("недопустимое имя пользователя %q", user)
	}
	a.mu.Lock()
	s := a.sess(serverID)
	sv, rt := s.server, s.route
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	if err := a.proveKeyLogin(ctx, sv, rt, "", user, codeAfterKey(ctx, c)); err != nil {
		return &sshx.UserError{Msg: "Войти пользователем " + user + " по ключу не получилось.", Raw: errText(err)}
	}
	return nil
}

// codeAfterKey reports whether sshd demands a second step after the key
// (AuthenticationMethods publickey,keyboard-interactive — Bastion's TOTP setup).
func codeAfterKey(ctx context.Context, c *sshx.Client) bool {
	r, err := c.Run(ctx, c.Sudo("sshd -T 2>/dev/null | grep -i '^authenticationmethods'"))
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(r.Stdout), "publickey,")
}

// RotateStep is one step of putting a new key in place.
type RotateStep struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"` // run | ok | skip | fail
	Text   string `json:"text,omitempty"`
}

// RotateResult is the outcome of SwitchKey.
type RotateResult struct {
	Steps []RotateStep `json:"steps"`
	Error string       `json:"error,omitempty"`
}

// RotateEvent is emitted as "keys:step" while SwitchKey runs.
type RotateEvent struct {
	ServerID string     `json:"server_id"`
	Step     RotateStep `json:"step"`
}

// SwitchKey moves Bastion's login on a server to another key, never leaving
// you without a way in:
//  1. the new key is added to the server (nothing removed yet);
//  2. a brand-new session logs in with ONLY the new key;
//  3. the server profile switches to the new key;
//  4. if removeOld, the key Bastion used before is taken off the server.
//
// If step 2 fails, the new key is taken back off and nothing else changes.
func (a *App) SwitchKey(serverID, keyPath string, removeOld bool) (RotateResult, error) {
	c, err := a.client(serverID)
	if err != nil {
		return RotateResult{}, err
	}
	a.mu.Lock()
	s := a.sess(serverID)
	sv, rt := s.server, s.route
	a.mu.Unlock()
	keyPath = strings.TrimSpace(keyPath)
	line, newFP, err := publicKeyLine(keyPath)
	if err != nil {
		return RotateResult{}, err
	}
	oldFP := keyFileFP(sv.KeyFile)
	res := RotateResult{Steps: []RotateStep{
		{ID: "add", Title: "Добавить новый ключ на сервер", Status: "wait"},
		{ID: "prove", Title: "Войти новым ключом отдельным подключением", Status: "wait"},
		{ID: "profile", Title: "Переключить Bastion Terminal на новый ключ", Status: "wait"},
		{ID: "remove", Title: "Убрать старый ключ с сервера", Status: "wait"},
	}}
	set := func(i int, status, text string) {
		res.Steps[i].Status, res.Steps[i].Text = status, text
		a.emit("keys:step", RotateEvent{ServerID: serverID, Step: res.Steps[i]})
	}
	fail := func(i int, e error) (RotateResult, error) {
		set(i, "fail", errText(e))
		for j := i + 1; j < len(res.Steps); j++ {
			set(j, "skip", "не выполнялось")
		}
		res.Error = errText(e)
		_ = a.journal.Append(journal.Entry{Server: sv.Name, ServerID: serverID, Event: "fail", Detail: "смена ключа: " + res.Error})
		return res, nil
	}

	// 1. Add.
	set(0, "run", "")
	file, added, err := a.installKey(c, sv, sv.User, line)
	if err != nil {
		return fail(0, err)
	}
	if added {
		set(0, "ok", "записан в "+file)
	} else {
		set(0, "ok", "этот ключ уже был на сервере")
	}

	// 2. Prove.
	set(1, "run", "")
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	if err := a.proveKeyLogin(ctx, sv, rt, keyPath, "", codeAfterKey(ctx, c)); err != nil {
		if added {
			if _, rerr := a.rewriteKeyFile(c, file, newFP, true); rerr != nil {
				err = fmt.Errorf("%v (и новый ключ не удалось убрать: %v)", err, rerr)
			}
		}
		return fail(1, &sshx.UserError{Msg: "Войти новым ключом не получилось — ничего не поменялось, Bastion Terminal входит как раньше.", Raw: errText(err)})
	}
	set(1, "ok", "вход по новому ключу работает")

	// 3. Profile.
	set(2, "run", "")
	stored := keyPath
	if dir := sshDir(); dir != "" && strings.HasPrefix(expandHome(keyPath), dir+string(filepath.Separator)) {
		stored = "~/.ssh/" + filepath.Base(keyPath)
	}
	a.mu.Lock()
	s = a.sess(serverID)
	if s == nil {
		a.mu.Unlock()
		return fail(2, errors.New("сервер удалён"))
	}
	s.server.KeyFile, s.server.UseAgent = stored, false
	saved, err := a.store.Upsert(s.server)
	if err == nil {
		s.server = saved
	}
	a.mu.Unlock()
	if err != nil {
		return fail(2, err)
	}
	a.emitServers()
	set(2, "ok", "теперь Bastion Terminal входит ключом "+filepath.Base(keyPath))
	_ = a.journal.Append(journal.Entry{Server: sv.Name, ServerID: serverID, Event: "key-switch", Detail: fmt.Sprintf("вход по ключу %s (%s)", stored, newFP)})

	// 4. Remove the old one.
	switch {
	case !removeOld:
		set(3, "skip", "старый ключ оставлен на сервере, как вы выбрали")
	case oldFP == "":
		set(3, "skip", "раньше Bastion Terminal входил не по файлу ключа — удалять нечего")
	case oldFP == newFP:
		set(3, "skip", "это тот же ключ")
	default:
		set(3, "run", "")
		n, err := a.removeKeyEverywhere(c, sv.User, oldFP)
		if err != nil {
			set(3, "fail", "новый ключ работает, но старый убрать не удалось: "+errText(err))
		} else if n == 0 {
			set(3, "ok", "старого ключа на сервере уже не было")
		} else {
			set(3, "ok", "старый ключ удалён")
			_ = a.journal.Append(journal.Entry{Server: sv.Name, ServerID: serverID, Event: "key-remove", Detail: fmt.Sprintf("%s: удалён старый ключ %s", sv.User, oldFP)})
		}
	}
	go func() {
		if file != "" {
			a.rebaselinePaths(serverID, []string{file})
		}
		_ = a.scanServerKeys(serverID)
	}()
	return res, nil
}

// removeKeyEverywhere takes a key (by fingerprint) out of every authorized_keys
// file of one user. Returns how many lines went.
func (a *App) removeKeyEverywhere(c *sshx.Client, user, fp string) (int, error) {
	secs, err := a.probe(c.Server.ID, "sec keys\n"+authorizedKeysDump, 45*time.Second)
	if err != nil {
		return 0, err
	}
	files := map[string]bool{}
	for _, k := range parseKeysDump(secs["keys"]) {
		if k.User == user && k.FP == fp {
			files[k.File] = true
		}
	}
	total := 0
	for f := range files {
		n, err := a.rewriteKeyFile(c, f, fp, user == c.Server.User)
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

func errText(e error) string {
	if e == nil {
		return ""
	}
	return e.Error()
}

// LoginInfo is how Bastion gets into a server right now — what the «new
// server in 5 minutes» wizard needs to know before it changes anything.
type LoginInfo struct {
	User          string `json:"user"`
	IsRoot        bool   `json:"is_root"`
	Auth          string `json:"auth"`           // key | agent | password | keyboard-interactive
	KeyLogin      bool   `json:"key_login"`      // Bastion is in by a key (maybe plus a code)
	KeyFile       string `json:"key_file"`       // the profile's key file
	CodeAfterKey  bool   `json:"code_after_key"` // the server asks for a code after the key (TOTP)
	PasswordLogin bool   `json:"password_login"` // sshd still accepts passwords
	Distro        string `json:"distro"`
	Apt           bool   `json:"apt"`
	SSHPort       int    `json:"ssh_port"`
}

// LoginInfo reports how Bastion is logged in to a server and what sshd allows.
func (a *App) LoginInfo(id string) (LoginInfo, error) {
	c, err := a.client(id)
	if err != nil {
		return LoginInfo{}, err
	}
	a.mu.Lock()
	s := a.sess(id)
	sv := s.server
	var env inventory.Environment
	if s.env != nil {
		env = *s.env
	}
	a.mu.Unlock()
	v := LoginInfo{User: sv.User, IsRoot: sv.User == "root", Auth: c.AuthMethod, KeyFile: sv.KeyFile, Distro: env.Distro, Apt: env.PkgManager == "apt", SSHPort: firstPositive(env.SSHPort, sv.Port, 22)}
	ctx, cancel := ctxTimeout(40 * time.Second)
	defer cancel()
	r, err := c.Run(ctx, c.Sudo("sshd -T 2>/dev/null | grep -Ei '^(passwordauthentication|authenticationmethods) '"))
	if err == nil {
		for _, ln := range nonEmptyLines(strings.ToLower(r.Stdout)) {
			k, val, _ := strings.Cut(ln, " ")
			switch k {
			case "passwordauthentication":
				v.PasswordLogin = val == "yes"
			case "authenticationmethods":
				v.CodeAfterKey = strings.Contains(val, "publickey,")
			}
		}
	}
	switch c.AuthMethod {
	case "key", "agent":
		v.KeyLogin = true
	case "keyboard-interactive":
		v.KeyLogin = v.CodeAfterKey
	}
	return v, nil
}

func firstPositive(xs ...int) int {
	for _, x := range xs {
		if x > 0 {
			return x
		}
	}
	return 0
}
