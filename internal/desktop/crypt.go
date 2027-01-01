package desktop

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"bastion/internal/journal"
	"bastion/internal/sshx"
	"bastion/internal/vault"
)

// Encrypted storage on the server (LUKS) for Docker, Coolify and private files,
// swap that leaves nothing readable, and copies encrypted before they are sent.
// All the work on the server is done by crypt.sh; passwords only ever travel
// through its stdin, never in arguments, files or logs.

//go:embed crypt.sh
var cryptScript string

const (
	cryptPath      = "/usr/local/sbin/bastion-vault"
	cryptPrompt    = "encrypted-storage" // key of the remembered password in the OS keychain
	cryptMinLength = 12
)

// CryptDir is a folder that can be moved, or already lives in the storage.
type CryptDir struct {
	Path    string `json:"path"`
	SizeKB  int64  `json:"size_kb"`
	Problem string `json:"problem,omitempty"` // why it cannot be moved
	Owner   string `json:"owner,omitempty"`   // the site it belongs to
}

// CryptSwap is one swap file or partition.
type CryptSwap struct {
	Path      string `json:"path"`
	SizeKB    int64  `json:"size_kb"`
	UsedKB    int64  `json:"used_kb"`
	Encrypted bool   `json:"encrypted"`
}

// CryptJob is background work on the server; it goes on if the connection breaks.
type CryptJob struct {
	State string   `json:"state"` // "" | running | ok | fail | broken
	Kind  string   `json:"kind"`  // migrate | purge | leave | backup | fetch
	Lines []string `json:"lines"`
}

// CryptInfo is everything the «Шифрование» screen shows.
type CryptInfo struct {
	State       string      `json:"state"` // none | closed | open
	Phase       string      `json:"phase"` // "" | created | copying | switching | done | leaving
	Problem     string      `json:"problem,omitempty"`
	Mode        string      `json:"mode"` // "" the whole of Docker | parts: chosen sites only
	Dirs        []CryptDir  `json:"dirs"`
	Outside     []CryptDir  `json:"outside"` // the sites' folders outside Docker and Coolify
	Sites       []CryptSite `json:"sites"`
	Docker      bool        `json:"docker"`
	DockerState string      `json:"docker_state"`
	LiveRestore bool        `json:"live_restore"`
	AutoReboot  bool        `json:"auto_reboot"`
	Plain       bool        `json:"plain"` // the old readable copy is still on the disk
	Missing     []string    `json:"missing"`
	Files       int         `json:"files"`
	MemKB       int64       `json:"mem_kb"`
	FreeKB      int64       `json:"free_kb"`
	ImageKB     int64       `json:"image_kb"`
	UsedKB      int64       `json:"used_kb"`
	VaultFreeKB int64       `json:"vault_free_kb"`
	ExpectKB    int64       `json:"expect_kb"`
	Swap        []CryptSwap `json:"swap"`
	SwapMode    string      `json:"swap_mode"` // "" | encrypt | off
	Backup      bool        `json:"backup"`
	BackupTime  string      `json:"backup_time"`
	BackupWhere string      `json:"backup_where"`
	BackupOK    int64       `json:"backup_ok"` // unix time of the last good copy
	Job         CryptJob    `json:"job"`
	BackupJob   CryptJob    `json:"backup_job"`
	Remembered  bool        `json:"remembered"` // the password is kept on this computer
}

func parseCryptInfo(out string) CryptInfo {
	v := CryptInfo{State: "none", Dirs: []CryptDir{}, Outside: []CryptDir{}, Sites: []CryptSite{}, Swap: []CryptSwap{}, Missing: []string{}, Job: CryptJob{Lines: []string{}}, BackupJob: CryptJob{Lines: []string{}}}
	num := func(s string) int64 { n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64); return n }
	facts := map[string]string{}
	var cts []cryptContainer
	var data []CryptDir
	job := func(name string) *CryptJob {
		if name == "backup" {
			return &v.BackupJob
		}
		return &v.Job
	}
	for _, ln := range strings.Split(out, "\n") {
		k, val, ok := strings.Cut(ln, "=")
		if !ok {
			continue
		}
		switch k {
		case "dir":
			if f := strings.Split(val, "\t"); len(f) == 3 {
				v.Dirs = append(v.Dirs, CryptDir{Path: f[0], SizeKB: num(f[1]), Problem: f[2]})
			}
		case "data":
			if f := strings.Split(val, "\t"); len(f) == 3 {
				data = append(data, CryptDir{Path: f[0], SizeKB: num(f[1]), Problem: f[2]})
			}
		case "ct":
			if f := strings.Split(val, "\t"); len(f) == 4 {
				cts = append(cts, cryptContainer{name: strings.TrimPrefix(f[0], "/"), running: f[1] == "true", project: f[2], title: f[3]})
			}
		case "src":
			if f := strings.Split(val, "\t"); len(f) == 3 {
				for i := range cts {
					if cts[i].name == f[0] {
						cts[i].src = append(cts[i].src, f[1])
					}
				}
			}
		case "swap":
			if f := strings.Split(val, "\t"); len(f) == 4 {
				v.Swap = append(v.Swap, CryptSwap{Path: f[0], SizeKB: num(f[1]), UsedKB: num(f[2]), Encrypted: f[3] == "1"})
			}
		case "job":
			if f := strings.Fields(val); len(f) == 3 {
				j := job(f[0])
				j.State, j.Kind = f[1], f[2]
			}
		case "log":
			if name, text, ok := strings.Cut(val, " "); ok && strings.TrimSpace(text) != "" {
				j := job(name)
				j.Lines = append(j.Lines, text)
			}
		default:
			facts[k] = strings.TrimSpace(val)
		}
	}
	yes := func(k string) bool { return facts[k] == "1" }
	if s := facts["state"]; s != "" {
		v.State = s
	}
	v.Phase, v.Mode = facts["phase"], facts["mode"]
	if v.State == "none" {
		v.Sites = buildCryptSites(cts, data, nil)
		v.Outside = outsideDirs(v.Sites, v.Dirs)
	} else {
		v.Sites = buildCryptSites(cts, data, v.Dirs)
	}
	v.Docker, v.DockerState, v.LiveRestore, v.AutoReboot, v.Plain = yes("docker"), facts["docker_active"], yes("live_restore"), yes("autoreboot"), yes("plain")
	v.Missing = append(v.Missing, strings.Fields(facts["missing"])...)
	v.Files = int(num(facts["files"]))
	v.MemKB, v.FreeKB, v.ImageKB, v.UsedKB = num(facts["mem_kb"]), num(facts["free_kb"]), num(facts["img_kb"]), num(facts["vault_used_kb"])
	v.VaultFreeKB, v.ExpectKB = num(facts["vault_free_kb"]), num(facts["expect_kb"])
	v.SwapMode = facts["swap_mode"]
	v.Backup, v.BackupTime, v.BackupWhere, v.BackupOK = yes("backup"), facts["backup_time"], facts["backup_where"], num(facts["backup_ok"])
	switch {
	case facts["container"] != "":
		v.Problem = "Этот сервер — контейнер (" + facts["container"] + "), а не отдельная виртуальная машина. Шифрованием дисков в нём распоряжается только хостинг."
	case !yes("systemd"):
		v.Problem = "На сервере нет systemd: без него нельзя удержать Docker, пока хранилище закрыто."
	case !yes("kernel"):
		v.Problem = "Ядро этого сервера не умеет шифровать диски."
	case facts["pkg"] == "":
		v.Problem = "Bastion Terminal умеет готовить шифрование на Ubuntu, Debian и системах с dnf (Rocky, Alma, Fedora)."
	case yes("docker_snap"):
		v.Problem = "Docker здесь установлен через snap, перенести его данные Bastion Terminal не умеет. Поставьте обычный Docker."
	}
	return v
}

// cryptRun runs one command of crypt.sh. Reading commands get the script itself
// through stdin and leave nothing behind; the rest use the installed copy, so
// that stdin is free for passwords.
func (a *App) cryptRun(id string, timeout time.Duration, stdin []byte, args ...string) (string, error) {
	c, err := a.client(id)
	if err != nil {
		return "", err
	}
	ctx, cancel := ctxTimeout(timeout)
	defer cancel()
	quoted := make([]string, len(args))
	for i, s := range args {
		quoted[i] = sshx.ShellQuote(s)
	}
	cmd := "sh " + cryptPath + " " + strings.Join(quoted, " ")
	switch args[0] {
	case "info", "personal":
		cmd, stdin = "sh -s "+strings.Join(quoted, " "), []byte(cryptScript)
	case "jobs":
	default:
		// Moved into place whole: a running copy keeps reading the old file.
		put := fmt.Sprintf("mkdir -p /usr/local/sbin && cat > %[1]s.new && chmod 755 %[1]s.new && mv %[1]s.new %[1]s", cryptPath)
		r, err := c.RunInput(ctx, c.Sudo(put), []byte(cryptScript))
		if err != nil {
			return "", err
		}
		if r.Code != 0 {
			return "", opError("Не удалось подготовить сервер", r)
		}
	}
	r, err := c.RunInput(ctx, c.Sudo(cmd), stdin)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", errors.New("сервер слишком долго не отвечает. Обновите экран: работа могла закончиться")
		}
		return "", err
	}
	if r.Code != 0 {
		return "", cryptError(r)
	}
	return r.Stdout, nil
}

var errCryptPassword = errors.New("wrong password")

// cryptError turns the script's "!! text" line into the message and keeps the
// rest as technical detail.
func cryptError(r sshx.Result) error {
	msg, raw := "", []string{}
	for _, ln := range nonEmptyLines(r.Stderr) {
		if t, ok := strings.CutPrefix(ln, "!! "); ok {
			msg = t
		} else {
			raw = append(raw, ln)
		}
	}
	if msg == "" {
		return opError("Не получилось", r)
	}
	if len(raw) > 3 {
		raw = raw[len(raw)-3:]
	}
	e := &sshx.UserError{Msg: msg, Raw: strings.Join(raw, " · ")}
	if r.Code == 2 {
		e.Err = errCryptPassword
	}
	return e
}

func (a *App) cryptJournal(id, detail string) {
	if sv, err := a.store.Server(id); err == nil {
		_ = a.journal.Append(journal.Entry{Server: sv.Name, ServerID: id, Event: "encrypt", Detail: detail})
	}
}

// cryptDo runs a changing command and writes it to the journal.
func (a *App) cryptDo(id, detail string, timeout time.Duration, stdin []byte, args ...string) error {
	if _, err := a.cryptRun(id, timeout, stdin, args...); err != nil {
		return err
	}
	a.cryptJournal(id, detail)
	return nil
}

// Units Bastion itself puts on the server; the change watch must not report them.
var cryptUnits = []string{"/etc/systemd/system/bastion-swap.service", "/etc/systemd/system/bastion-backup.service", "/etc/systemd/system/bastion-backup.timer"}

// ownCryptUnit reports whether a unit is one of ours and still runs our script.
func ownCryptUnit(id, command string) bool {
	switch id {
	case "bastion-swap.service":
		return strings.Contains(command, cryptPath+" swap-on") && !strings.ContainsAny(command, "&|;`$")
	case "bastion-backup.service", "bastion-backup.timer":
		return strings.Contains(command, cryptPath+" job backup backup") && !strings.ContainsAny(command, "&|;`$")
	}
	return false
}

func checkCryptPassword(p string) error {
	if utf8.RuneCountInString(p) < cryptMinLength {
		return fmt.Errorf("пароль слишком короткий: нужно хотя бы %d символов", cryptMinLength)
	}
	return checkOneLine(p)
}

func checkOneLine(vals ...string) error {
	for _, v := range vals {
		if strings.ContainsAny(v, "\n\r\x00") {
			return errors.New("в поле не должно быть переносов строк")
		}
	}
	return nil
}

// EncryptInfo looks at the server and changes nothing.
func (a *App) EncryptInfo(id string) (CryptInfo, error) {
	out, err := a.cryptRun(id, 3*time.Minute, nil, "info")
	if err != nil {
		return CryptInfo{}, err
	}
	v := parseCryptInfo(out)
	_, v.Remembered, _ = vault.Get(secretKey(id, cryptPrompt))
	a.emit("server:vault", map[string]any{"id": id, "closed": v.State == "closed"})
	return v, nil
}

// EncryptJobs is the quick look at background work while it runs.
func (a *App) EncryptJobs(id string) (CryptInfo, error) {
	out, err := a.cryptRun(id, 40*time.Second, nil, "jobs")
	if err != nil {
		return CryptInfo{}, err
	}
	return parseCryptInfo(out), nil
}

// EncryptSuggest makes a password that cannot be guessed but can be typed:
// five groups of five characters without look-alikes.
func (a *App) EncryptSuggest() (string, error) {
	const abc = "abcdefghjkmnpqrstuvwxyz23456789"
	var b strings.Builder
	for i := 0; i < 25; i++ {
		if i > 0 && i%5 == 0 {
			b.WriteByte('-')
		}
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(abc))))
		if err != nil {
			return "", err
		}
		b.WriteByte(abc[n.Int64()])
	}
	return b.String(), nil
}

func (a *App) rememberCrypt(id, password string, remember bool) {
	key := secretKey(id, cryptPrompt)
	if !remember {
		_ = vault.Delete(key)
		return
	}
	if err := vault.Set(key, password); err != nil {
		a.emit("info", "Не удалось сохранить пароль "+vault.In()+": "+err.Error())
	}
}

// EncryptCreate makes the storage and starts moving dirs into it. With parts the
// folders belong to single sites, and only those wait for the password.
func (a *App) EncryptCreate(id, password string, sizeGB int, dirs []string, parts, remember bool) error {
	if err := checkCryptPassword(password); err != nil {
		return err
	}
	if sizeGB < 1 || sizeGB > 100000 {
		return errors.New("укажите размер хранилища в гигабайтах")
	}
	if busy := a.activeRun(id); busy != "" {
		return fmt.Errorf("сначала подтвердите или откатите «%s»", busy)
	}
	args := []string{"setup", strconv.Itoa(sizeGB)}
	if parts {
		if len(dirs) == 0 {
			return errors.New("выберите хотя бы один сайт")
		}
		args[0] = "setup-parts"
	}
	for _, d := range dirs {
		if !cryptDirOK(d) {
			return fmt.Errorf("папку %s переносить нельзя", d)
		}
		args = append(args, d)
	}
	if err := a.cryptDo(id, fmt.Sprintf("создано зашифрованное хранилище на %d ГБ", sizeGB), 8*time.Minute, []byte(password+"\n"), args...); err != nil {
		return err
	}
	a.rememberCrypt(id, password, remember)
	if len(dirs) == 0 {
		return nil
	}
	return a.cryptDo(id, "начат перенос в хранилище: "+strings.Join(dirs, ", "), time.Minute, nil, "start", "vault", "migrate")
}

// EncryptContinue goes on with moving that stopped halfway.
func (a *App) EncryptContinue(id string) error {
	v, err := a.EncryptInfo(id)
	if err != nil {
		return err
	}
	kind := "migrate"
	switch v.Phase {
	case "created", "copying", "switching":
	case "leaving":
		kind = "leave"
	default:
		return errors.New("продолжать нечего: перенос закончен")
	}
	return a.cryptDo(id, "перенос продолжен", time.Minute, nil, "start", "vault", kind)
}

// EncryptOpen opens the storage after a reboot. An empty password means the one
// remembered on this computer.
func (a *App) EncryptOpen(id, password string, remember bool) error {
	saved := password == ""
	if saved {
		p, ok, err := vault.Get(secretKey(id, cryptPrompt))
		if err != nil || !ok {
			return errors.New("введите пароль хранилища")
		}
		password = p
	}
	if err := checkOneLine(password); err != nil {
		return err
	}
	if err := a.cryptDo(id, "хранилище открыто", 5*time.Minute, []byte(password+"\n"), "open"); err != nil {
		if saved && errors.Is(err, errCryptPassword) {
			a.rememberCrypt(id, "", false)
			return errors.New("сохранённый пароль не подошёл, Bastion Terminal его забыл. Введите пароль вручную")
		}
		return err
	}
	if !saved {
		a.rememberCrypt(id, password, remember)
	}
	a.emit("server:vault", map[string]any{"id": id, "closed": false})
	return nil
}

// EncryptForget drops the password remembered on this computer.
func (a *App) EncryptForget(id string) error { return vault.Delete(secretKey(id, cryptPrompt)) }

// EncryptClose stops Docker and locks the storage.
func (a *App) EncryptClose(id string) error {
	if err := a.cryptDo(id, "хранилище закрыто", 5*time.Minute, nil, "close"); err != nil {
		return err
	}
	a.emit("server:vault", map[string]any{"id": id, "closed": true})
	return nil
}

// EncryptGrow makes the storage bigger without closing it.
func (a *App) EncryptGrow(id, password string, sizeGB int) error {
	if err := checkOneLine(password); err != nil {
		return err
	}
	return a.cryptDo(id, fmt.Sprintf("хранилище увеличено до %d ГБ", sizeGB), 5*time.Minute, []byte(password+"\n"), "grow", strconv.Itoa(sizeGB))
}

// EncryptPassword changes the password of the storage.
func (a *App) EncryptPassword(id, old, fresh string) error {
	if err := checkCryptPassword(fresh); err != nil {
		return err
	}
	if err := checkOneLine(old); err != nil {
		return err
	}
	if err := a.cryptDo(id, "пароль хранилища изменён", 3*time.Minute, []byte(old+"\n"+fresh+"\n"), "passwd"); err != nil {
		return err
	}
	if _, ok, _ := vault.Get(secretKey(id, cryptPrompt)); ok {
		a.rememberCrypt(id, fresh, true)
	}
	return nil
}

// EncryptPurge deletes the readable copy that moving left on the disk.
func (a *App) EncryptPurge(id string) error {
	return a.cryptDo(id, "удаляется старая открытая копия", time.Minute, nil, "start", "vault", "purge")
}

// EncryptLeave moves the data back out of the storage.
func (a *App) EncryptLeave(id string) error {
	return a.cryptDo(id, "начат возврат данных из хранилища", time.Minute, nil, "start", "vault", "leave")
}

// EncryptDestroy deletes a storage no working folder lives in.
func (a *App) EncryptDestroy(id string) error {
	if err := a.cryptDo(id, "хранилище удалено", 3*time.Minute, nil, "destroy"); err != nil {
		return err
	}
	a.rememberCrypt(id, "", false)
	go a.rebaselinePaths(id, cryptUnits)
	return nil
}

// EncryptSwap: "encrypt" with a random key on every start, "off", or "restore".
func (a *App) EncryptSwap(id, mode string) error {
	what := map[string]string{"encrypt": "подкачка зашифрована", "off": "подкачка отключена и затёрта", "restore": "подкачка возвращена как была"}[mode]
	if what == "" {
		return errors.New("неизвестное действие с подкачкой")
	}
	if err := a.cryptDo(id, what, 10*time.Minute, nil, "swap", mode); err != nil {
		return err
	}
	go a.rebaselinePaths(id, cryptUnits)
	return nil
}

// CryptBackup says where encrypted copies go and what opens them.
type CryptBackup struct {
	Kind     string `json:"kind"` // s3 | sftp
	Password string `json:"password"`
	Time     string `json:"time"` // HH:MM on the server's clock
	// S3
	Endpoint string `json:"endpoint"`
	Bucket   string `json:"bucket"`
	KeyID    string `json:"key_id"`
	Secret   string `json:"secret"`
	Region   string `json:"region"`
	// SFTP
	Host string `json:"host"`
	Port int    `json:"port"`
	User string `json:"user"`
	Path string `json:"path"`
}

var (
	reClock   = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
	reBucket  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)
	reSSHHost = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.:_-]*$`)
	reSSHUser = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
	reSSHPath = regexp.MustCompile(`^[A-Za-z0-9._~/-]+$`)
	reSnap    = regexp.MustCompile(`^[0-9a-f]{8,64}$`)
)

// lines checks the settings and lays them out the way crypt.sh reads them.
func (b CryptBackup) lines() ([]string, error) {
	if err := checkCryptPassword(b.Password); err != nil {
		return nil, err
	}
	if !reClock.MatchString(b.Time) {
		return nil, errors.New("время нужно в виде 03:30")
	}
	head := []string{b.Kind, b.Password, b.Time}
	switch b.Kind {
	case "s3":
		e := strings.TrimRight(strings.TrimSpace(b.Endpoint), "/")
		if !strings.Contains(e, "://") {
			e = "https://" + e
		}
		u, err := url.Parse(e)
		if err != nil || u.Host == "" || u.Path != "" || u.User != nil || strings.ContainsAny(e, " '\"$`\\") {
			return nil, errors.New("адрес хранилища должен быть вида https://s3.example.com")
		}
		if u.Scheme != "https" {
			return nil, errors.New("адрес хранилища должен начинаться с https://")
		}
		bucket := strings.Trim(strings.TrimSpace(b.Bucket), "/")
		if !reBucket.MatchString(bucket) {
			return nil, errors.New("в названии бакета могут быть только латинские буквы, цифры, точка и дефис")
		}
		key, secret := strings.TrimSpace(b.KeyID), strings.TrimSpace(b.Secret)
		if key == "" || secret == "" {
			return nil, errors.New("нужны ключ доступа и секретный ключ")
		}
		head = append(head, e+"/"+bucket, key, secret, strings.TrimSpace(b.Region))
	case "sftp":
		host, user, p := strings.TrimSpace(b.Host), strings.TrimSpace(b.User), strings.TrimSpace(b.Path)
		if !reSSHHost.MatchString(host) || !reSSHUser.MatchString(user) {
			return nil, errors.New("проверьте адрес сервера и имя пользователя")
		}
		if !reSSHPath.MatchString(p) {
			return nil, errors.New("в пути к папке могут быть только латинские буквы, цифры и знаки . _ - /")
		}
		if b.Port < 1 || b.Port > 65535 {
			return nil, errors.New("порт должен быть от 1 до 65535")
		}
		head = append(head, host, strconv.Itoa(b.Port), user, p)
	default:
		return nil, errors.New("выберите, куда отправлять копии")
	}
	return head, checkOneLine(head...)
}

// EncryptBackupKey returns the public key the other server must accept.
func (a *App) EncryptBackupKey(id string) (string, error) {
	out, err := a.cryptRun(id, time.Minute, nil, "backup-key")
	return strings.TrimSpace(out), err
}

// EncryptBackupSet checks the place, starts a daily copy and makes the first one.
func (a *App) EncryptBackupSet(id string, b CryptBackup) error {
	ls, err := b.lines()
	if err != nil {
		return err
	}
	if err := a.cryptDo(id, "настроены зашифрованные копии", 8*time.Minute, []byte(strings.Join(ls, "\n")+"\n"), "backup-set"); err != nil {
		return err
	}
	go a.rebaselinePaths(id, cryptUnits)
	return a.EncryptBackupNow(id)
}

// EncryptBackupNow starts a copy without waiting for the schedule.
func (a *App) EncryptBackupNow(id string) error {
	_, err := a.cryptRun(id, time.Minute, nil, "backup-now")
	return err
}

// EncryptBackupOff stops the schedule; copies already sent stay where they are.
func (a *App) EncryptBackupOff(id string) error {
	if err := a.cryptDo(id, "зашифрованные копии выключены", 2*time.Minute, nil, "backup-off"); err != nil {
		return err
	}
	go a.rebaselinePaths(id, cryptUnits)
	return nil
}

// CryptCopy is one copy kept in the other place.
type CryptCopy struct {
	ID    string    `json:"id"`
	Time  time.Time `json:"time"`
	Paths []string  `json:"paths"`
}

func parseCopies(out string) ([]CryptCopy, error) {
	res := []CryptCopy{}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &res); err != nil {
		return nil, fmt.Errorf("список копий пришёл в непонятном виде: %w", err)
	}
	for i, j := 0, len(res)-1; i < j; i, j = i+1, j-1 {
		res[i], res[j] = res[j], res[i]
	}
	return res, nil
}

// EncryptBackupList reads the copies from the other place, newest first.
func (a *App) EncryptBackupList(id string) ([]CryptCopy, error) {
	out, err := a.cryptRun(id, 2*time.Minute, nil, "backup-list")
	if err != nil {
		return nil, err
	}
	return parseCopies(out)
}

// EncryptBackupFetch brings a copy back into a folder inside the storage; the
// working data is not touched.
func (a *App) EncryptBackupFetch(id, snapshot string) error {
	if !reSnap.MatchString(snapshot) {
		return errors.New("неизвестная копия")
	}
	return a.cryptDo(id, "копия "+snapshot[:8]+" скачивается в хранилище", time.Minute, nil, "start", "backup", "fetch", snapshot)
}

// CryptPersonal is a file better kept away from any server.
type CryptPersonal struct {
	Kind  string   `json:"kind"`
	Title string   `json:"title"`
	Why   string   `json:"why"`
	Paths []string `json:"paths"`
}

func buildPersonal(out string) []CryptPersonal {
	kinds := []CryptPersonal{
		{Kind: "wallet", Title: "Криптокошельки и фразы восстановления", Why: "Кто прочитал такой файл, тот может забрать деньги, и вернуть их нельзя. Держите кошелёк на своём устройстве, а фразу — на бумаге."},
		{Kind: "password", Title: "Файлы с паролями", Why: "Один такой файл открывает все остальные ваши аккаунты. Место ему — в менеджере паролей на вашем устройстве."},
		{Kind: "document", Title: "Личные документы", Why: "По скану паспорта могут оформить кредит или заём. Храните его дома или на зашифрованном диске."},
		{Kind: "sshkey", Title: "Ключи без пароля от других серверов", Why: "Попав сюда, с этим ключом войдут и на остальные ваши серверы. Если ключ нужен для автоматики, дайте ему самые узкие права. Если нет — уберите."},
		{Kind: "cloud", Title: "Ключи от облака", Why: "С ними можно управлять вашим облачным аккаунтом и тратить деньги с него. Заведите для сервера отдельный ключ с узкими правами."},
		{Kind: "gpg", Title: "Закрытые ключи GPG", Why: "Ими подписывают и расшифровывают от вашего имени. Храните их на своём устройстве."},
	}
	res := []CryptPersonal{}
	for _, k := range kinds {
		for _, ln := range nonEmptyLines(out) {
			if kind, p, ok := strings.Cut(ln, "\t"); ok && kind == k.Kind {
				k.Paths = append(k.Paths, p)
			}
		}
		if len(k.Paths) > 0 {
			res = append(res, k)
		}
	}
	return res
}

// EncryptPersonal looks for files that should not be on a server at all. It
// goes by names and never reads or sends their contents.
func (a *App) EncryptPersonal(id string) ([]CryptPersonal, error) {
	out, err := a.cryptRun(id, 2*time.Minute, nil, "personal")
	if err != nil {
		return nil, err
	}
	return buildPersonal(out), nil
}

// EncryptInUse tells whether a reboot will leave folders waiting for a password.
func (a *App) EncryptInUse(id string) (bool, error) {
	c, err := a.client(id)
	if err != nil {
		return false, err
	}
	ctx, cancel := ctxTimeout(20 * time.Second)
	defer cancel()
	r, err := c.Run(ctx, c.Sudo("test -f /var/lib/bastion-vault/vault.img"))
	return err == nil && r.Code == 0, err
}

// checkVaultQuietly runs after connect: a closed storage means the sites are
// down until the password is typed, so the app says so at once.
func (a *App) checkVaultQuietly(id string) {
	c, err := a.client(id)
	if err != nil {
		return
	}
	ctx, cancel := ctxTimeout(30 * time.Second)
	defer cancel()
	r, err := c.Run(ctx, c.Sudo("if test -f /var/lib/bastion-vault/vault.img && ! mountpoint -q /srv/bastion-vault; then echo closed; fi"))
	if err != nil || r.Code != 0 {
		return
	}
	a.emit("server:vault", map[string]any{"id": id, "closed": strings.TrimSpace(r.Stdout) == "closed"})
}
