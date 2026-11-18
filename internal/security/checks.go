// Package security implements the server security checklist (TЗ FR-9.1),
// the 0–100 score with per-category breakdown and fix priorities (FR-9.2).
//
// The data flow is: Script (one POSIX sh collector) → raw sectioned output →
// Evaluate → []Finding + Score. Everything is pure and unit-testable on
// fixtures; only Assess touches the network through remote.Runner.
package security

import "fmt"

// Category groups checks for the per-category score.
type Category string

const (
	CatSSH        Category = "ssh"
	CatFirewall   Category = "firewall"
	CatBruteforce Category = "bruteforce"
	CatUpdates    Category = "updates"
	CatUsers      Category = "users"
	CatSystem     Category = "system"
	CatNetwork    Category = "network"
)

// Categories lists every category in display order.
var Categories = []Category{CatSSH, CatFirewall, CatBruteforce, CatUpdates, CatUsers, CatSystem, CatNetwork}

// Title returns the Russian display name of the category.
func (c Category) Title() string {
	switch c {
	case CatSSH:
		return "SSH"
	case CatFirewall:
		return "Фаервол"
	case CatBruteforce:
		return "Защита от подбора паролей"
	case CatUpdates:
		return "Обновления"
	case CatUsers:
		return "Пользователи и доступ"
	case CatSystem:
		return "Система"
	case CatNetwork:
		return "Сеть"
	}
	return string(c)
}

// Severity is how bad a failing check is.
type Severity string

const (
	SevCritical Severity = "critical"
	SevHigh     Severity = "high"
	SevMedium   Severity = "medium"
	SevLow      Severity = "low"
	SevInfo     Severity = "info"
)

// Weight is the number of points a failing check of this severity deducts
// from a score of 100.
func (s Severity) Weight() int {
	switch s {
	case SevCritical:
		return 15
	case SevHigh:
		return 10
	case SevMedium:
		return 5
	case SevLow:
		return 2
	}
	return 0
}

// Rank orders severities for sorting (higher is worse).
func (s Severity) Rank() int {
	switch s {
	case SevCritical:
		return 4
	case SevHigh:
		return 3
	case SevMedium:
		return 2
	case SevLow:
		return 1
	}
	return 0
}

// Title returns the Russian display name of the severity.
func (s Severity) Title() string {
	switch s {
	case SevCritical:
		return "критично"
	case SevHigh:
		return "высокая"
	case SevMedium:
		return "средняя"
	case SevLow:
		return "низкая"
	case SevInfo:
		return "инфо"
	}
	return string(s)
}

// Check is one item of the checklist. The catalogue is data: the evaluation
// logic lives in evaluate.go keyed by ID.
type Check struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`    // short Russian title
	Category Category `json:"category"` // ssh, firewall, bruteforce, updates, users, system, network
	Severity Severity `json:"severity"`
	Weight   int      `json:"weight"`        // points deducted from 100 on fail (half on warn)
	Fix      string   `json:"fix,omitempty"` // playbook id that fixes it, "" when manual
	Advice   string   `json:"advice"`        // Russian one-liner: what to do
	// Explain is the plain-language version (filled from explanations in init).
	Explain CheckExplain `json:"explain"`
}

func mk(id, title string, cat Category, sev Severity, fix, advice string) Check {
	return Check{ID: id, Title: title, Category: cat, Severity: sev, Weight: sev.Weight(), Fix: fix, Advice: advice}
}

// Playbook identifiers referenced by Check.Fix (see TЗ §4.7 catalogue).
const (
	FixSSHHardening   = "ssh-hardening"
	FixSSHCrypto      = "ssh-crypto"
	FixUpdates        = "updates"
	FixSSHPort        = "ssh-port"
	FixTOTP           = "totp"
	FixFirewall       = "firewall"
	FixFail2ban       = "fail2ban"
	FixAutoUpdates    = "auto-updates"
	FixSysctl         = "sysctl"
	FixSwap           = "swap"
	FixNTP            = "ntp"
	FixJournald       = "journald"
	FixAuthorizedKeys = "authorized-keys-audit"
)

// Checks is the full catalogue in display order (FR-9.1: 20–30 items).
var Checks = []Check{
	// --- SSH ---
	mk("ssh.password_auth", "Вход только по ключам", CatSSH, SevCritical, FixSSHHardening,
		"Установите PasswordAuthentication no после проверки, что ключ работает."),
	mk("ssh.root_login", "Запрет входа root по паролю", CatSSH, SevCritical, FixSSHHardening,
		"Установите PermitRootLogin prohibit-password или no."),
	mk("ssh.empty_passwords", "Запрет пустых паролей в SSH", CatSSH, SevCritical, FixSSHHardening,
		"Установите PermitEmptyPasswords no."),
	mk("ssh.protocol_algos", "Нет слабых алгоритмов SSH", CatSSH, SevHigh, FixSSHCrypto,
		"Уберите diffie-hellman-group1, arcfour и 3des из Ciphers/KexAlgorithms."),
	mk("ssh.max_auth_tries", "Ограничен MaxAuthTries", CatSSH, SevMedium, FixSSHHardening,
		"Установите MaxAuthTries 3 или 4."),
	mk("ssh.authorized_keys_perms", "Права на authorized_keys", CatSSH, SevMedium, FixAuthorizedKeys,
		"Сделайте chmod 700 ~/.ssh и chmod 600 ~/.ssh/authorized_keys у всех пользователей."),
	mk("ssh.x11", "X11Forwarding выключен", CatSSH, SevLow, FixSSHHardening,
		"Установите X11Forwarding no, если не нужен графический проброс."),
	mk("ssh.port_default", "SSH на нестандартном порту", CatSSH, SevInfo, FixSSHPort,
		"Смена порта снижает шум в логах, но не заменяет fail2ban и ключи."),
	mk("ssh.totp", "Двухфакторная аутентификация (TOTP)", CatSSH, SevInfo, FixTOTP,
		"Включите TOTP (pam_google_authenticator) для административных пользователей."),

	// --- Firewall ---
	mk("fw.enabled", "Фаервол включён", CatFirewall, SevHigh, FixFirewall,
		"Включите ufw/firewalld/nftables с политикой default deny для входящих."),
	mk("fw.default_deny", "Входящие запрещены по умолчанию", CatFirewall, SevHigh, FixFirewall,
		"Установите политику deny incoming и разрешайте только нужные порты."),
	mk("fw.ssh_allowed", "SSH-порт разрешён в фаерволе", CatFirewall, SevCritical, FixFirewall,
		"Разрешите текущий SSH-порт в фаерволе до его включения, иначе потеряете доступ."),

	// --- Brute force ---
	mk("bf.fail2ban", "fail2ban установлен и активен", CatBruteforce, SevHigh, FixFail2ban,
		"Установите и запустите fail2ban (с учётом маршрута подключения)."),
	mk("bf.sshd_jail", "Jail sshd в fail2ban включён", CatBruteforce, SevMedium, FixFail2ban,
		"Включите jail [sshd] в /etc/fail2ban/jail.local."),

	// --- Updates ---
	mk("upd.unattended", "Автоматические обновления безопасности", CatUpdates, SevHigh, FixAutoUpdates,
		"Установите и включите unattended-upgrades (Debian/Ubuntu) или dnf-automatic (RHEL)."),
	mk("upd.pending_security", "Нет ожидающих обновлений безопасности", CatUpdates, SevMedium, FixUpdates,
		"Установите ожидающие обновления безопасности."),
	mk("upd.reboot_required", "Перезагрузка не требуется", CatUpdates, SevLow, FixUpdates,
		"Запланируйте перезагрузку, чтобы применить обновлённое ядро/библиотеки."),

	// --- Users ---
	mk("usr.uid0", "Только root имеет UID 0", CatUsers, SevCritical, "",
		"Удалите или измените UID у посторонних учётных записей с UID 0."),
	mk("usr.empty_password", "Нет учётных записей с пустым паролем", CatUsers, SevCritical, "",
		"Заблокируйте учётные записи с пустым паролем: passwd -l <user>."),
	mk("usr.sudo_nopasswd", "sudo без пароля", CatUsers, SevMedium, "",
		"NOPASSWD: ALL допустим только для входа по ключу; по возможности ограничьте команды."),
	mk("usr.stale_keys", "Аудит authorized_keys", CatUsers, SevInfo, FixAuthorizedKeys,
		"Периодически проверяйте, чьи ключи лежат на сервере, и удаляйте лишние."),

	// --- System ---
	mk("sys.os_eol", "ОС поддерживается производителем", CatSystem, SevCritical, "",
		"Обновите систему до поддерживаемого выпуска."),
	mk("sys.sysctl", "Сетевые параметры ядра (sysctl)", CatSystem, SevMedium, FixSysctl,
		"Включите tcp_syncookies, rp_filter, icmp_echo_ignore_broadcasts и выключите ip_forward."),
	mk("sys.swap", "Настроен swap", CatSystem, SevLow, FixSwap,
		"Создайте swap-файл, чтобы OOM-killer не убивал sshd и сервисы."),
	mk("sys.ntp", "Время синхронизируется (NTP)", CatSystem, SevLow, FixNTP,
		"Включите systemd-timesyncd или chrony."),
	mk("sys.journald_limit", "Лимит размера журнала journald", CatSystem, SevLow, FixJournald,
		"Задайте SystemMaxUse в /etc/systemd/journald.conf."),
	mk("sys.coredumps", "Core dumps", CatSystem, SevInfo, "",
		"Отключите сохранение core dump (Storage=none), если они не нужны для отладки."),

	// --- Network ---
	mk("net.listening_public", "Публично слушающие сервисы", CatNetwork, SevInfo, FixFirewall,
		"Закройте фаерволом или привяжите к localhost всё, что не должно быть доступно извне."),
}

// TorExitRisk is the route-dependent finding from GR-3: it is added by
// Evaluate only when the route goes through Tor and fail2ban is active.
var TorExitRisk = mk("bf.tor_exit_risk", "Риск бана exit-IP Tor в fail2ban", CatBruteforce, SevInfo, FixFail2ban,
	"Подключайтесь через jump-host или VPN со статическим IP и добавьте его в ignoreip; exit-IP Tor в whitelist не добавляется.")

// ByID looks a check up by identifier (including TorExitRisk).
func ByID(id string) (Check, bool) {
	for _, c := range Checks {
		if c.ID == id {
			return c, true
		}
	}
	if TorExitRisk.ID == id {
		return TorExitRisk, true
	}
	return Check{}, false
}

// String implements fmt.Stringer for logs.
func (c Check) String() string {
	return fmt.Sprintf("%s [%s/%s] %s", c.ID, c.Category, c.Severity, c.Title)
}
