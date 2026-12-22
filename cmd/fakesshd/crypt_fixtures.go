package main

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

// cryptFake plays the encrypted storage for the UI. Nothing of crypt.sh may
// ever run here: fakesshd executes unknown commands on the developer's machine.
type cryptFake struct {
	mu      sync.Mutex
	state   string
	phase   string
	pass    string
	size    string
	dirs    []string
	mode    string
	plain   bool
	swap    string
	backup  bool
	job     string
	started time.Time
	bjob    string
	bstart  time.Time
}

var (
	crypt      = &cryptFake{state: "none", swap: "open"}
	reCryptCmd = regexp.MustCompile(`bastion-vault (.*)$|^sh -s (.*)$`)
)

const cryptMark = "# Bastion: encrypted storage for this server's data."

func cryptFixture(cmd string, stdin []byte) (string, int, bool) {
	if !strings.Contains(cmd, "bastion-vault") && !strings.Contains(string(stdin), cryptMark) {
		return "", 0, false
	}
	f := crypt
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.Contains(cmd, "test -f") {
		if f.state == "none" {
			return "", 1, true
		}
		if f.state == "closed" {
			return "closed\n", 0, true
		}
		return "", 0, true
	}
	if strings.Contains(cmd, "cat > ") {
		return "", 0, true
	}
	m := reCryptCmd.FindStringSubmatch(cmd)
	if m == nil {
		return "", 1, true
	}
	args := strings.Fields(strings.ReplaceAll(m[1]+m[2], "'", ""))
	in := strings.Split(string(stdin), "\n")
	switch args[0] {
	case "info", "jobs":
		return f.info(args[0] == "info"), 0, true
	case "setup", "setup-parts":
		f.mode = strings.TrimPrefix(strings.TrimPrefix(args[0], "setup"), "-")
		time.Sleep(2 * time.Second)
		f.state, f.pass, f.size, f.dirs, f.phase = "open", in[0], args[1], args[2:], "created"
		if len(f.dirs) == 0 {
			f.phase = "done"
		}
	case "start":
		if args[1] == "vault" {
			f.job, f.started = args[2], time.Now()
		} else {
			f.bjob, f.bstart = args[2], time.Now()
		}
	case "open":
		if in[0] != f.pass {
			return "!! Пароль не подошёл.\n", 2, true
		}
		f.state = "open"
	case "close":
		f.state = "closed"
	case "grow":
		f.size = args[1]
	case "passwd":
		f.pass = in[1]
	case "destroy":
		*f = cryptFake{state: "none", swap: f.swap}
	case "swap":
		f.swap = args[1]
	case "backup-key":
		return "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExampleExampleExampleExampleExampleExample bastion-backup\n", 0, true
	case "backup-set":
		f.backup = true
	case "backup-now":
		f.bjob, f.bstart = "backup", time.Now()
	case "backup-off":
		f.backup, f.bjob = false, ""
	case "backup-list":
		return `[{"id":"4bba301e9f","time":"2026-12-20T03:30:00Z","paths":["/data/coolify"]},{"id":"79766175aa","time":"2026-12-21T03:30:00Z","paths":["/data/coolify"]}]`, 0, true
	case "personal":
		return "wallet\t/root/old/wallet.dat\npassword\t/home/web/passwords.txt\nsshkey\t/root/.ssh/id_rsa\n", 0, true
	}
	return "", 0, true
}

func (f *cryptFake) info(full bool) string {
	var b strings.Builder
	p := func(s string, a ...any) { fmt.Fprintf(&b, s+"\n", a...) }
	used := 200000
	if f.job != "" {
		steps := map[string][]string{
			"migrate": {"Копирую данные. Сайты пока работают как обычно", "Останавливаю Docker: сайты временно недоступны", "Сверяю копию с оригиналом", "Запускаю Docker", "Готово: данные лежат в зашифрованном хранилище"},
			"purge":   {"Удаляю старую открытую копию /var/lib/docker", "Готово"},
			"leave":   {"Копирую данные обратно. Сайты пока работают как обычно", "Останавливаю Docker: сайты временно недоступны", "Готово: данные снова лежат на диске без шифрования"},
		}[f.job]
		n := int(time.Since(f.started)/(4*time.Second)) + 1
		st := "running"
		if n >= len(steps) {
			n, st = len(steps), "ok"
			switch f.job {
			case "migrate":
				f.phase, f.plain = "done", true
			case "purge":
				f.plain = false
			case "leave":
				f.phase, f.dirs, f.plain = "done", nil, false
			}
		} else if f.job == "migrate" {
			f.phase = "copying"
		}
		p("job=vault %s %s", st, f.job)
		for _, s := range steps[:n] {
			p("log=vault == %s", s)
		}
		used = min(9000000, int(time.Since(f.started).Seconds()*2300000))
	}
	if f.bjob != "" {
		st := "running"
		if time.Since(f.bstart) > 8*time.Second {
			st = "ok"
		}
		p("job=backup %s %s", st, f.bjob)
		p("log=backup == Снимаю слепки баз данных\nlog=backup    слепок базы coolify-db готов\nlog=backup == Шифрую и отправляю")
		if st == "ok" {
			p("log=backup == Готово")
		}
	}
	p("vault_used_kb=%d", used)
	if !full {
		return b.String()
	}
	p("systemd=1\npkg=apt\ncontainer=\nkernel=1\nmem_kb=4000000\nfree_kb=62000000\ndocker=1\nautoreboot=1\nstate=%s\nphase=%s", f.state, f.phase)
	if f.state == "none" {
		p("dir=/var/lib/docker\t6900000\t\ndir=/var/lib/containerd\t1900000\t\ndir=/data/coolify\t52000\t")
		p("data=/var/lib/docker/volumes/bot_postgres/_data\t74000\t\ndata=/var/lib/docker/volumes/bot_redis/_data\t44000\t\ndata=/opt/forum/data\t1210000\t\ndata=/opt/forum/uploads\t380000\t\ndata=/opt/lumo/data\t96000\t\ndata=/opt/old\t10\t/opt/old — это ссылка на другую папку.")
	} else {
		var g int
		_, _ = fmt.Sscan(f.size, &g)
		p("img_kb=%d\nvault_free_kb=%d\nfiles=0\nexpect_kb=9000000\ndocker_active=active", g*1048576, g*1048576-used)
		for _, d := range f.dirs {
			p("dir=%s\t0\t", d)
		}
		if f.plain {
			p("plain=1")
		}
	}
	p("mode=%s", f.mode)
	p("ct=/bot-q1b2\ttrue\tq1b2\tshop-bot\nct=/worker-q1b2\ttrue\tq1b2\tshop-bot\nct=/db-q1b2\ttrue\tq1b2\tshop-bot\nct=/redis-q1b2\ttrue\tq1b2\tshop-bot\nct=/forum\ttrue\tsrc\t\nct=/lumo\ttrue\t\t\nct=/lumo-old\tfalse\t\t\nct=/legacy\ttrue\t\t\nct=/coolify\ttrue\tsource\t\nct=/coolify-db\ttrue\tsource\t\nct=/monitoring\ttrue\t\t")
	p("src=db-q1b2\t/var/lib/docker/volumes/bot_postgres/_data\tvolume\nsrc=redis-q1b2\t/var/lib/docker/volumes/bot_redis/_data\tvolume\nsrc=forum\t/opt/forum/data\tbind\nsrc=forum\t/opt/forum/uploads\tbind\nsrc=lumo\t/opt/lumo/data\tbind\nsrc=lumo-old\t/opt/lumo/data\tbind\nsrc=legacy\t/opt/old\tbind\nsrc=monitoring\t/\tbind")
	switch f.swap {
	case "open", "restore":
		p("swap=/swapfile\t2097148\t51200\t0")
	case "encrypt":
		p("swap=/dev/dm-1\t2097148\t0\t1\nswap_mode=encrypt")
	case "off":
		p("swap_mode=off")
	}
	if f.backup {
		p("backup=1\nbackup_time=03:30\nbackup_where=https://s3.example.com/my-copies")
		if time.Since(f.bstart) > 8*time.Second {
			p("backup_ok=%d", f.bstart.Unix())
		}
	}
	return b.String()
}
