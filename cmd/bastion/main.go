// Command bastion is the CLI/TUI entry point.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"

	"bastion/internal/config"
	"bastion/internal/inventory"
	"bastion/internal/journal"
	"bastion/internal/playbook"
	"bastion/internal/remote"
	"bastion/internal/report"
	"bastion/internal/security"
	"bastion/internal/sshx"
	"bastion/internal/stats"
	"bastion/internal/tui"
	"bastion/playbooks"
)

// Version is set by the linker in releases.
var Version = "0.1.0-dev"

type env struct {
	paths    config.Paths
	settings config.Settings
	store    *inventory.Store
	hostKeys *sshx.HostKeyStore
	journal  *journal.Journal
	catalog  *playbook.Catalog
	prompt   *cliPrompter
}

func loadEnv() (*env, error) {
	p, err := config.Resolve()
	if err != nil {
		return nil, err
	}
	s, err := config.Load(p)
	if err != nil {
		return nil, fmt.Errorf("settings: %w", err)
	}
	st, err := inventory.Open(p.Inventory)
	if err != nil {
		return nil, err
	}
	hk, err := sshx.NewHostKeyStore(p.KnownHosts)
	if err != nil {
		return nil, err
	}
	cat, err := playbook.NewCatalog(playbooks.FS, p.Playbooks)
	if err != nil {
		return nil, fmt.Errorf("playbooks: %w", err)
	}
	return &env{paths: p, settings: s, store: st, hostKeys: hk, journal: journal.Open(p.Journal), catalog: cat, prompt: &cliPrompter{}}, nil
}

func (e *env) sshConfig(sv inventory.Server, keyOnly bool) (sshx.Config, error) {
	rt, err := e.store.Route(sv.Route)
	if err != nil {
		return sshx.Config{}, err
	}
	return sshx.Config{Route: rt, TorSocks: e.settings.TorSocks, Timeout: e.settings.ConnectTimeout, KnownHosts: e.hostKeys, Prompter: e.prompt, KeyOnly: keyOnly,
		OnHostKeyPinned: func(fp string) {
			sv.HostKey = fp
			_, _ = e.store.Upsert(sv)
			_ = e.journal.Append(journal.Entry{Server: sv.Name, ServerID: sv.ID, Event: "hostkey", Detail: fp, Route: rt.String()})
		}}, nil
}

func (e *env) connect(ctx context.Context, name string) (*sshx.Client, inventory.Server, error) {
	sv, err := e.store.Server(name)
	if err != nil {
		return nil, sv, err
	}
	cfg, err := e.sshConfig(sv, false)
	if err != nil {
		return nil, sv, err
	}
	c, err := sshx.Connect(ctx, sv, cfg)
	if err != nil {
		return nil, sv, err
	}
	_ = e.journal.Append(journal.Entry{Server: sv.Name, ServerID: sv.ID, Event: "connect", Detail: "cli auth=" + c.AuthMethod, Route: cfg.Route.String()})
	return c, sv, nil
}

func signalCtx() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt)
}

func main() {
	root := &cobra.Command{
		Use:           "bastion",
		Short:         "SSH через Tor/прокси и харденинг серверов без потери доступа",
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv()
			if err != nil {
				return err
			}
			app := tui.New(tui.Deps{Paths: e.paths, Settings: e.settings, Store: e.store, HostKeys: e.hostKeys, Journal: e.journal, Catalog: e.catalog, Version: Version})
			prog := tea.NewProgram(app, tea.WithAltScreen())
			app.SetSender(prog.Send)
			_, err = prog.Run()
			return err
		},
	}
	root.AddCommand(cmdAdd(), cmdLs(), cmdRm(), cmdRoute(), cmdConnect(), cmdStats(), cmdCheck(), cmdReport(), cmdRun(), cmdPlaybook(), cmdPending(), cmdImport(), cmdVersion())
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, red("✖ ")+err.Error())
		os.Exit(1)
	}
}

func cmdVersion() *cobra.Command {
	return &cobra.Command{Use: "version", Short: "Версия", Run: func(*cobra.Command, []string) { fmt.Println("bastion", Version) }}
}

// --- inventory ---------------------------------------------------------------

func cmdAdd() *cobra.Command {
	var route, key, group, tags, notes string
	var password, agent bool
	c := &cobra.Command{
		Use:   "add <name> <user@host[:port]>",
		Short: "Добавить сервер",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv()
			if err != nil {
				return err
			}
			sv := inventory.Server{Name: args[0], Port: 22, Route: route, Group: group, Notes: notes, KeyFile: key, AskPassword: password, UseAgent: agent}
			target := args[1]
			if at := strings.LastIndex(target, "@"); at >= 0 {
				sv.User, target = target[:at], target[at+1:]
			} else {
				sv.User = "root"
			}
			if h, p, err := splitHostPort(target); err == nil {
				sv.Host, sv.Port = h, p
			} else {
				sv.Host = target
			}
			if route == "direct" {
				sv.Route = ""
			}
			if _, err := e.store.Route(sv.Route); err != nil {
				return err
			}
			rt, _ := e.store.Route(sv.Route)
			if sv.IsOnion() && !rt.UsesTor() {
				return errors.New(".onion-адрес требует --route tor")
			}
			if key == "" && !password && !agent {
				sv.UseAgent = true
			}
			for _, t := range strings.Split(tags, ",") {
				if t = strings.TrimSpace(t); t != "" {
					sv.Tags = append(sv.Tags, t)
				}
			}
			saved, err := e.store.Upsert(sv)
			if err != nil {
				return err
			}
			_ = e.journal.Append(journal.Entry{Server: saved.Name, ServerID: saved.ID, Event: "save", Detail: saved.User + "@" + saved.Address()})
			fmt.Printf("%s %s  %s@%s  маршрут: %s  id=%s\n", green("✔"), bold(saved.Name), saved.User, saved.Address(), rt.String(), saved.ID)
			return nil
		},
	}
	c.Flags().StringVar(&route, "route", "direct", "маршрут: direct | tor | <имя маршрута>")
	c.Flags().StringVar(&key, "key", "", "файл приватного ключа")
	c.Flags().BoolVar(&password, "password", false, "разрешить ввод пароля / 2FA")
	c.Flags().BoolVar(&agent, "agent", false, "использовать ssh-agent")
	c.Flags().StringVar(&group, "group", "", "группа")
	c.Flags().StringVar(&tags, "tags", "", "теги через запятую")
	c.Flags().StringVar(&notes, "notes", "", "заметки")
	return c
}

func splitHostPort(s string) (string, int, error) {
	i := strings.LastIndex(s, ":")
	if i < 0 || strings.Count(s, ":") > 1 && !strings.HasPrefix(s, "[") {
		return "", 0, errors.New("no port")
	}
	p, err := strconv.Atoi(s[i+1:])
	if err != nil {
		return "", 0, err
	}
	return strings.Trim(s[:i], "[]"), p, nil
}

func cmdLs() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:   "ls",
		Short: "Список серверов",
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv()
			if err != nil {
				return err
			}
			servers := e.store.Servers()
			if asJSON {
				return json.NewEncoder(os.Stdout).Encode(servers)
			}
			if len(servers) == 0 {
				fmt.Println(dim("серверов нет — bastion add <name> user@host"))
				return nil
			}
			fmt.Printf("%-10s %-20s %-30s %-14s %5s  %s\n", dim("ID"), dim("ИМЯ"), dim("АДРЕС"), dim("МАРШРУТ"), dim("SCORE"), dim("ПОСЛЕДНИЙ РАЗ"))
			for _, s := range servers {
				rt, _ := e.store.Route(s.Route)
				score := "  —"
				if s.LastScore > 0 {
					score = fmt.Sprintf("%3d", s.LastScore)
				}
				last := "—"
				if !s.LastSeen.IsZero() {
					last = s.LastSeen.Format("2006-01-02 15:04")
				}
				fmt.Printf("%-10s %-20s %-30s %-14s %5s  %s\n", s.ID, s.Name, s.User+"@"+s.Address(), rt.Kind(), score, last)
			}
			return nil
		},
	}
	c.Flags().BoolVar(&asJSON, "json", false, "вывод в JSON")
	return c
}

func cmdRm() *cobra.Command {
	var yes bool
	c := &cobra.Command{
		Use:   "rm <server>",
		Short: "Удалить сервер из инвентаря",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv()
			if err != nil {
				return err
			}
			sv, err := e.store.Server(args[0])
			if err != nil {
				return err
			}
			e.prompt.yes = yes
			if !e.prompt.askYesNo("Удалить " + sv.Name + " (" + sv.Address() + ")?") {
				return errors.New("отменено")
			}
			if err := e.store.Delete(sv.ID); err != nil {
				return err
			}
			_ = e.journal.Append(journal.Entry{Server: sv.Name, ServerID: sv.ID, Event: "delete"})
			fmt.Println(green("✔"), "удалён", sv.Name)
			return nil
		},
	}
	c.Flags().BoolVarP(&yes, "yes", "y", false, "не спрашивать")
	return c
}

// --- routes --------------------------------------------------------------------

func cmdRoute() *cobra.Command {
	c := &cobra.Command{Use: "route", Short: "Маршруты: прокси, Tor, jump-host, цепочки"}
	add := &cobra.Command{
		Use:   "add <name> <spec>",
		Short: "Создать маршрут, напр. 'socks5://127.0.0.1:1080,tor' или 'jump://admin@bastion.example:22'",
		Long: `Спецификация — звенья через запятую, по порядку от вас к серверу:
  direct                        без прокси
  tor                           локальный Tor (settings.tor_socks), с изоляцией потоков
  tor://127.0.0.1:9150          другой Tor SOCKS
  socks5://[user@]host:port     SOCKS5 (пароль берётся из переменной окружения, см. --password-env)
  http://[user@]host:port       HTTP CONNECT
  jump://user@host[:port]       SSH jump-host (ключ: --jump-key)`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv()
			if err != nil {
				return err
			}
			rt, err := inventory.ParseRouteSpec(args[0], args[1])
			if err != nil {
				return err
			}
			penv, _ := cmd.Flags().GetString("password-env")
			jkey, _ := cmd.Flags().GetString("jump-key")
			for i := range rt.Hops {
				if (rt.Hops[i].Kind == inventory.HopSocks5 || rt.Hops[i].Kind == inventory.HopHTTP) && penv != "" {
					rt.Hops[i].PasswordEnv = penv
				}
				if rt.Hops[i].Kind == inventory.HopJump && jkey != "" {
					rt.Hops[i].KeyFile = jkey
				}
			}
			if err := e.store.UpsertRoute(rt); err != nil {
				return err
			}
			fmt.Println(green("✔"), bold(rt.Name), rt.String())
			return nil
		},
	}
	add.Flags().String("password-env", "", "имя переменной окружения с паролем прокси")
	add.Flags().String("jump-key", "", "файл ключа для jump-host")
	ls := &cobra.Command{Use: "ls", Short: "Список маршрутов", RunE: func(cmd *cobra.Command, args []string) error {
		e, err := loadEnv()
		if err != nil {
			return err
		}
		for _, r := range e.store.Routes() {
			fmt.Printf("%-14s %-8s %s\n", r.Name, r.Kind(), r.String())
		}
		return nil
	}}
	rm := &cobra.Command{Use: "rm <name>", Short: "Удалить маршрут", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		e, err := loadEnv()
		if err != nil {
			return err
		}
		return e.store.DeleteRoute(args[0])
	}}
	test := &cobra.Command{Use: "test <server>", Short: "Пошаговая диагностика маршрута до сервера", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		e, err := loadEnv()
		if err != nil {
			return err
		}
		sv, err := e.store.Server(args[0])
		if err != nil {
			return err
		}
		cfg, err := e.sshConfig(sv, false)
		if err != nil {
			return err
		}
		ctx, cancel := signalCtx()
		defer cancel()
		fmt.Printf("%s %s через %s\n\n", bold(sv.Name), sv.Address(), cfg.Route.String())
		steps := sshx.Diagnose(ctx, sv, cfg)
		failed := false
		for _, s := range steps {
			mark := green("✔")
			switch {
			case s.Skipped:
				mark = dim("↷")
			case s.Err != nil:
				mark = red("✖")
				failed = true
			}
			fmt.Printf("  %s %-45s %s\n", mark, s.Name, dim(fmt.Sprintf("%dms", s.Took.Milliseconds())))
			if s.Err != nil {
				fmt.Printf("      %s\n", red(s.Err.Error()))
			}
			if s.Detail != "" {
				fmt.Printf("      %s\n", dim(s.Detail))
			}
		}
		if failed {
			return errors.New("маршрут не работает")
		}
		return nil
	}}
	c.AddCommand(add, ls, rm, test)
	return c
}

// --- connect / stats / check / report -------------------------------------------

func cmdConnect() *cobra.Command {
	return &cobra.Command{
		Use:   "connect <server>",
		Short: "Интерактивный терминал через выбранный маршрут",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv()
			if err != nil {
				return err
			}
			ctx, cancel := signalCtx()
			defer cancel()
			c, sv, err := e.connect(ctx, args[0])
			if err != nil {
				return err
			}
			defer c.Close()
			fmt.Fprintln(os.Stderr, dim(fmt.Sprintf("подключено к %s (%s, %s) — %s", sv.Name, c.Route.String(), c.AuthMethod, c.Fingerprint)))
			return runShell(c)
		},
	}
}

func cmdStats() *cobra.Command {
	var asJSON, watch bool
	c := &cobra.Command{
		Use:   "stats <server>",
		Short: "Снимок статистики сервера",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv()
			if err != nil {
				return err
			}
			ctx, cancel := signalCtx()
			defer cancel()
			c, _, err := e.connect(ctx, args[0])
			if err != nil {
				return err
			}
			defer c.Close()
			col := stats.New(60)
			for {
				snap, err := col.Collect(ctx, c)
				if err != nil {
					return err
				}
				if asJSON {
					if err := json.NewEncoder(os.Stdout).Encode(snap); err != nil {
						return err
					}
				} else {
					printSnapshot(snap)
				}
				if !watch {
					return nil
				}
				select {
				case <-ctx.Done():
					return nil
				case <-time.After(e.settings.PollInterval):
				}
			}
		},
	}
	c.Flags().BoolVar(&asJSON, "json", false, "JSON")
	c.Flags().BoolVarP(&watch, "watch", "w", false, "повторять каждые poll_interval")
	return c
}

func printSnapshot(s *stats.Snapshot) {
	fmt.Printf("%s  %s  up %s  load %.2f %.2f %.2f  %d cpu\n", bold(s.Hostname), dim(s.Kernel), stats.Dur(s.Uptime), s.Load[0], s.Load[1], s.Load[2], s.NCPU)
	fmt.Printf("CPU %5.1f%%   RAM %5.1f%% (%s/%s)   swap %s/%s\n", s.CPU.Pct, s.Mem.UsedPct, stats.Bytes(s.Mem.Used), stats.Bytes(s.Mem.Total), stats.Bytes(s.Mem.SwapUsed), stats.Bytes(s.Mem.SwapTotal))
	for _, d := range s.Disks {
		fmt.Printf("disk %-14s %5.1f%%  %s/%s\n", d.Mount, d.UsePct, stats.Bytes(d.Used), stats.Bytes(d.Size))
	}
	for _, i := range s.Ifaces {
		fmt.Printf("net  %-8s ↓ %s ↑ %s\n", i.Name, stats.Rate(i.RxRate), stats.Rate(i.TxRate))
	}
	fmt.Printf("ports: ")
	for _, p := range s.Listening {
		fmt.Printf("%d/%s(%s) ", p.Port, p.Proto, p.Process)
	}
	fmt.Println()
	fmt.Printf("failed units: %d   docker: %d   updates: %d (%d security)   reboot: %v   ssh failed 24h: %d\n", len(s.FailedUnits), len(s.Containers), s.Updates.Total, s.Updates.Security, s.RebootRequired, s.SSHFailed24h)
	if s.Fail2ban.Available {
		fmt.Printf("fail2ban: banned %d, total %d\n", s.Fail2ban.Banned, s.Fail2ban.TotalBanned)
	}
	for _, w := range s.Warnings {
		fmt.Println(dim("  ⚠ " + w))
	}
}

func cmdCheck() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:   "check <server>",
		Short: "Проверка безопасности и security score",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv()
			if err != nil {
				return err
			}
			ctx, cancel := signalCtx()
			defer cancel()
			c, sv, err := e.connect(ctx, args[0])
			if err != nil {
				return err
			}
			defer c.Close()
			envInfo, err := e.refreshEnv(ctx, c, &sv)
			if err != nil {
				fmt.Fprintln(os.Stderr, yellow("⚠ окружение не определено: "+err.Error()))
			}
			findings, score, err := security.Assess(ctx, c, envInfo, c.Route)
			if err != nil && !errors.Is(err, security.ErrIncomplete) {
				return err
			}
			sv.LastScore = score.Total
			_, _ = e.store.Upsert(sv)
			if asJSON {
				return json.NewEncoder(os.Stdout).Encode(map[string]any{"server": sv.Name, "score": score, "findings": findings})
			}
			printFindings(findings, score)
			return nil
		},
	}
	c.Flags().BoolVar(&asJSON, "json", false, "JSON")
	return c
}

func (e *env) refreshEnv(ctx context.Context, c *sshx.Client, sv *inventory.Server) (*inventory.Environment, error) {
	if sv.Env != nil && time.Since(sv.Env.CheckedAt) < 24*time.Hour {
		return sv.Env, nil
	}
	envInfo, err := stats.DetectEnv(ctx, c)
	if err != nil {
		return sv.Env, err
	}
	envInfo.CheckedAt = time.Now()
	sv.Env = &envInfo
	_, _ = e.store.Upsert(*sv)
	return sv.Env, nil
}

func printFindings(fs []security.Finding, score security.Score) {
	col := green
	if score.Total < 80 {
		col = yellow
	}
	if score.Total < 50 {
		col = red
	}
	fmt.Printf("\n%s %s  %s\n", bold("Security score"), col(fmt.Sprintf("%d/100", score.Total)), dim(score.Label()))
	cats := make([]string, 0, len(score.ByCategory))
	for c := range score.ByCategory {
		cats = append(cats, string(c))
	}
	sort.Strings(cats)
	for _, c := range cats {
		fmt.Printf("  %-12s %3d\n", c, score.ByCategory[security.Category(c)])
	}
	fmt.Println()
	for _, f := range fs {
		mark := green("✔")
		switch f.Status {
		case security.StatusFail:
			mark = red("✖")
		case security.StatusWarn:
			mark = yellow("▲")
		case security.StatusUnknown:
			mark = dim("?")
		case security.StatusInfo:
			mark = dim("i")
		}
		fmt.Printf("%s %-8s %-45s %s\n", mark, f.Check.Severity, f.Check.Title, dim(f.Evidence))
		if f.Status == security.StatusFail || f.Status == security.StatusWarn {
			fix := ""
			if f.Check.Fix != "" {
				fix = "  → bastion run " + f.Check.Fix
			}
			fmt.Printf("           %s%s\n", f.Check.Advice, dim(fix))
		}
	}
	if top := security.Prioritized(fs); len(top) > 0 {
		fmt.Println("\n" + bold("Сделать первым:"))
		for i, f := range top {
			fmt.Printf("  %d. %s\n", i+1, f.Check.Title)
		}
	}
}

func cmdReport() *cobra.Command {
	var out string
	c := &cobra.Command{
		Use:   "report <server>",
		Short: "Сформировать отчёт (Markdown + JSON)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv()
			if err != nil {
				return err
			}
			ctx, cancel := signalCtx()
			defer cancel()
			c, sv, err := e.connect(ctx, args[0])
			if err != nil {
				return err
			}
			defer c.Close()
			envInfo, _ := e.refreshEnv(ctx, c, &sv)
			findings, score, err := security.Assess(ctx, c, envInfo, c.Route)
			if err != nil && !errors.Is(err, security.ErrIncomplete) {
				return err
			}
			sv.LastScore = score.Total
			_, _ = e.store.Upsert(sv)
			versions := map[string]string{}
			for _, p := range e.catalog.List() {
				versions[p.ID] = p.Version
			}
			r := report.Report{GeneratedAt: time.Now(), Server: sv, Env: envInfo, Route: c.Route.String(), Findings: findings, Score: score, PlaybookVersions: versions, BastionVersion: Version}
			if out == "" {
				out = e.paths.Reports
			}
			md, js, err := report.Save(out, r)
			if err != nil {
				return err
			}
			fmt.Println(green("✔"), md)
			fmt.Println(green("✔"), js)
			return nil
		},
	}
	c.Flags().StringVarP(&out, "out", "o", "", "каталог для отчётов")
	return c
}

// --- playbooks -------------------------------------------------------------------

func cmdPlaybook() *cobra.Command {
	c := &cobra.Command{Use: "playbook", Short: "Каталог плейбуков"}
	ls := &cobra.Command{Use: "ls", Short: "Список", RunE: func(cmd *cobra.Command, args []string) error {
		e, err := loadEnv()
		if err != nil {
			return err
		}
		for _, p := range e.catalog.List() {
			danger := "  "
			if p.Danger {
				danger = red("‼ ")
			}
			src := dim("builtin")
			if !p.Builtin {
				src = dim(p.Source)
			}
			fmt.Printf("%s%-16s %-12s %-50s %s\n", danger, bold(p.ID), p.Category, p.Title, src)
		}
		fmt.Println(dim("\n‼ — опасное изменение (сторожевой таймер). Свои плейбуки: " + e.paths.Playbooks))
		return nil
	}}
	show := &cobra.Command{Use: "show <id>", Short: "Показать YAML", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		e, err := loadEnv()
		if err != nil {
			return err
		}
		p, ok := e.catalog.Get(args[0])
		if !ok {
			return fmt.Errorf("плейбук %q не найден", args[0])
		}
		if p.Builtin {
			b, err := playbooks.FS.ReadFile(strings.TrimPrefix(p.Source, "builtin:"))
			if err != nil {
				return err
			}
			fmt.Print(string(b))
			return nil
		}
		b, err := os.ReadFile(p.Source)
		if err != nil {
			return err
		}
		fmt.Print(string(b))
		return nil
	}}
	c.AddCommand(ls, show)
	return c
}

func cmdRun() *cobra.Command {
	var server string
	var dry, yes, asJSON bool
	var vars []string
	c := &cobra.Command{
		Use:   "run <playbook> --server <server> [--dry-run] [--yes] [--var k=v]",
		Short: "Применить плейбук (с dry-run, бэкапом, сторожевым таймером)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv()
			if err != nil {
				return err
			}
			e.prompt.yes = yes
			if server == "" {
				return errors.New("укажите --server")
			}
			p, ok := e.catalog.Get(args[0])
			if !ok {
				return fmt.Errorf("плейбук %q не найден (bastion playbook ls)", args[0])
			}
			vmap := map[string]string{}
			for _, kv := range vars {
				k, v, ok := strings.Cut(kv, "=")
				if !ok {
					return fmt.Errorf("--var ожидает k=v, получено %q", kv)
				}
				vmap[k] = v
			}
			ctx, cancel := signalCtx()
			defer cancel()
			c, sv, err := e.connect(ctx, server)
			if err != nil {
				return err
			}
			defer c.Close()
			envInfo, err := e.refreshEnv(ctx, c, &sv)
			if err != nil {
				return fmt.Errorf("окружение сервера: %w", err)
			}
			facts := playbook.Facts{Env: *envInfo, Route: c.Route, User: sv.User}
			if ip, err := c.ClientIP(ctx); err == nil {
				facts.ClientIP = ip
			}
			eng := &playbook.Engine{Runner: c, Facts: facts, Watchdog: e.settings.WatchdogTimeout, Prober: &cliProber{e: e, sv: sv}}
			eng.OnEvent = func(ev playbook.Event) {
				if asJSON {
					_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"event": ev.Kind, "step": ev.Step, "status": ev.Status, "text": ev.Text})
					return
				}
				switch ev.Kind {
				case "step_start":
					fmt.Printf("  %s %s\n", dim("…"), ev.Text)
				case "step_done":
					m := green("✔")
					if ev.Status == playbook.StatusFailed {
						m = red("✖")
					}
					fmt.Printf("  %s %s\n", m, ev.Text)
				case "step_skip":
					fmt.Printf("  %s %s %s\n", dim("↷"), ev.Step, dim(ev.Text))
				case "watchdog":
					fmt.Println("  " + yellow("⏱ "+ev.Text))
				case "rollback":
					fmt.Println("  " + red("↶ "+ev.Text))
				default:
					fmt.Println("  " + dim("· "+ev.Text))
				}
			}
			plan, err := eng.DryRun(ctx, p, vmap)
			if err != nil {
				return err
			}
			if asJSON {
				_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"plan": plan})
			} else {
				printPlan(plan)
			}
			if dry {
				return nil
			}
			if len(plan.Blockers) > 0 {
				return errors.New("есть блокеры, применение запрещено")
			}
			if plan.NoChanges {
				fmt.Println(green("✔ изменений нет"))
				return nil
			}
			q := fmt.Sprintf("Применить «%s» на %s?", p.Title, sv.Name)
			if p.Danger {
				q += fmt.Sprintf(" ОПАСНОЕ изменение: сторожевой таймер %s, откат через %d мин без подтверждения.", plan.Watchdog, int(e.settings.WatchdogTimeout.Minutes()))
			}
			if !e.prompt.askYesNo(q) {
				return errors.New("отменено")
			}
			_ = e.journal.Append(journal.Entry{Server: sv.Name, ServerID: sv.ID, Playbook: p.ID, Event: "apply", Detail: "cli start", Route: c.Route.String()})
			run, err := eng.Apply(ctx, p, vmap)
			if err != nil {
				_ = e.journal.Append(journal.Entry{Server: sv.Name, ServerID: sv.ID, Playbook: p.ID, Event: "fail", Detail: err.Error()})
				return err
			}
			if run.Confirmed {
				_ = e.journal.Append(journal.Entry{Server: sv.Name, ServerID: sv.ID, Playbook: p.ID, RunID: run.ID, Event: "confirm", Detail: "non-danger"})
				fmt.Println(green("✔ применено"), dim("бэкап: "+run.Dir))
				return nil
			}
			fmt.Printf("\n%s откат через %s, если не подтвердить.\n", yellow("⏱ Сторожевой таймер поставлен:"), run.Deadline.Sub(time.Now()).Round(time.Second))
			if !yes {
				fmt.Println("Нажмите Enter — Bastion откроет НОВУЮ сессию и, если она работает, снимет таймер. Ctrl+C — оставить таймер (откат произойдёт сам).")
				buf := make([]byte, 1)
				if _, err := os.Stdin.Read(buf); err != nil {
					return err
				}
			}
			fmt.Println(dim("· открываю новую сессию для подтверждения…"))
			cfg, _ := e.sshConfig(sv, false)
			fresh, err := sshx.Connect(ctx, sv, cfg)
			if err != nil {
				_ = e.journal.Append(journal.Entry{Server: sv.Name, ServerID: sv.ID, Playbook: p.ID, RunID: run.ID, Event: "fail", Detail: "confirm session failed: " + err.Error()})
				return fmt.Errorf("новая сессия НЕ открылась — подтверждение не выполнено, сервер откатит изменения по таймеру: %w", err)
			}
			defer fresh.Close()
			if err := eng.Confirm(ctx, run, fresh); err != nil {
				return err
			}
			_ = e.journal.Append(journal.Entry{Server: sv.Name, ServerID: sv.ID, Playbook: p.ID, RunID: run.ID, Event: "confirm", Detail: "cli new session"})
			fmt.Println(green("✔ подтверждено новой сессией, таймер снят"), dim("бэкап: "+run.Dir))
			return nil
		},
	}
	c.Flags().StringVarP(&server, "server", "s", "", "сервер (имя или id)")
	c.Flags().BoolVar(&dry, "dry-run", false, "только план и diff")
	c.Flags().BoolVarP(&yes, "yes", "y", false, "без вопросов (подтверждение новой сессией всё равно выполняется)")
	c.Flags().BoolVar(&asJSON, "json", false, "машинно-читаемый вывод")
	c.Flags().StringArrayVar(&vars, "var", nil, "переменная k=v (можно несколько)")
	return c
}

type cliProber struct {
	e  *env
	sv inventory.Server
}

func (p *cliProber) KeyLogin(ctx context.Context) (remote.Runner, func(), error) {
	cfg, err := p.e.sshConfig(p.sv, true)
	if err != nil {
		return nil, nil, err
	}
	c, err := sshx.Connect(ctx, p.sv, cfg)
	if err != nil {
		return nil, nil, err
	}
	return c, func() { c.Close() }, nil
}

func printPlan(plan *playbook.Plan) {
	fmt.Printf("\n%s %s  %s\n", bold("План:"), plan.Playbook.Title, dim("watchdog="+plan.Watchdog))
	for _, b := range plan.Blockers {
		fmt.Println("  " + red("✖ "+b))
	}
	for _, w := range plan.Warnings {
		fmt.Println("  " + yellow("▲ "+w))
	}
	for i, s := range plan.Steps {
		mark := dim("○")
		note := ""
		switch s.Status {
		case playbook.StatusSkipped:
			mark, note = dim("↷"), dim(" — "+s.Reason)
		case playbook.StatusSimulate:
			mark, note = green("◐"), dim(" — симулировано")
		case playbook.StatusFailed:
			mark, note = red("✖"), red(" — "+s.Err.Error())
		}
		fmt.Printf("  %s %d. %s%s\n", mark, i+1, s.Step.Name, note)
		if s.Command != "" && s.Status != playbook.StatusSkipped {
			for _, ln := range strings.Split(strings.TrimSpace(s.Command), "\n") {
				fmt.Println("        " + dim("$ "+ln))
			}
		}
	}
	for _, d := range plan.Diffs {
		fmt.Println("\n" + bold("── "+d.Path))
		for _, ln := range strings.Split(strings.TrimRight(d.Diff, "\n"), "\n") {
			switch {
			case strings.HasPrefix(ln, "+") && !strings.HasPrefix(ln, "+++"):
				fmt.Println(green(ln))
			case strings.HasPrefix(ln, "-") && !strings.HasPrefix(ln, "---"):
				fmt.Println(red(ln))
			default:
				fmt.Println(dim(ln))
			}
		}
	}
	if plan.NoChanges {
		fmt.Println(green("\n✔ изменений нет"))
	}
	fmt.Println()
}

func cmdPending() *cobra.Command {
	var rollback, confirm string
	c := &cobra.Command{
		Use:   "pending <server>",
		Short: "Незавершённые прогоны на сервере (после обрыва связи/перезагрузки)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv()
			if err != nil {
				return err
			}
			ctx, cancel := signalCtx()
			defer cancel()
			c, _, err := e.connect(ctx, args[0])
			if err != nil {
				return err
			}
			defer c.Close()
			eng := &playbook.Engine{Runner: c}
			runs, err := eng.ListPending(ctx)
			if err != nil {
				return err
			}
			if len(runs) == 0 {
				fmt.Println(green("✔ незавершённых прогонов нет"))
				return nil
			}
			for _, r := range runs {
				fmt.Printf("%s  %-16s %-12s %s\n", r.ID, r.Playbook, r.Status, dim(r.Started))
			}
			switch {
			case rollback != "":
				return runScript(ctx, c, path.Join(playbook.DefaultBaseDir, rollback, "rollback.sh"))
			case confirm != "":
				_, err := c.Run(ctx, c.Sudo("echo confirmed > "+sshx.ShellQuote(path.Join(playbook.DefaultBaseDir, confirm, "status"))))
				return err
			}
			fmt.Println(dim("\n--rollback <id> выполнит rollback.sh, --confirm <id> пометит прогон подтверждённым"))
			return nil
		},
	}
	c.Flags().StringVar(&rollback, "rollback", "", "откатить прогон по id")
	c.Flags().StringVar(&confirm, "confirm", "", "подтвердить прогон по id")
	return c
}

func runScript(ctx context.Context, c *sshx.Client, path string) error {
	r, err := c.Run(ctx, c.Sudo("/bin/sh "+sshx.ShellQuote(path)))
	if err != nil {
		return err
	}
	fmt.Print(r.Stdout, r.Stderr)
	if r.Code != 0 {
		return fmt.Errorf("exit %d", r.Code)
	}
	return nil
}

// --- import ----------------------------------------------------------------------

func cmdImport() *cobra.Command {
	var cfgPath string
	c := &cobra.Command{
		Use:   "import-ssh-config",
		Short: "Импорт хостов из ~/.ssh/config (без секретов)",
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := loadEnv()
			if err != nil {
				return err
			}
			if cfgPath == "" {
				h, _ := os.UserHomeDir()
				cfgPath = filepath.Join(h, ".ssh", "config")
			}
			hosts, err := parseSSHConfig(cfgPath)
			if err != nil {
				return err
			}
			n := 0
			for _, h := range hosts {
				sv := h.Server
				if _, err := e.store.Server(sv.Name); err == nil {
					fmt.Println(dim("  пропуск (уже есть): " + sv.Name))
					continue
				}
				if h.ProxyJump != "" {
					rt := inventory.Route{Name: "jump-" + sv.Name}
					for _, j := range strings.Split(h.ProxyJump, ",") {
						hop, err := inventory.ParseHop("jump://" + strings.TrimSpace(j))
						if err == nil {
							rt.Hops = append(rt.Hops, hop)
						}
					}
					if len(rt.Hops) > 0 {
						_ = e.store.UpsertRoute(rt)
						sv.Route = rt.Name
					}
				}
				if _, err := e.store.Upsert(sv); err != nil {
					return err
				}
				n++
				fmt.Println(green("  ✔ ") + sv.Name + dim("  "+sv.User+"@"+sv.Address()))
			}
			fmt.Printf("импортировано %d\n", n)
			return nil
		},
	}
	c.Flags().StringVar(&cfgPath, "file", "", "путь к ssh config")
	return c
}

// importedHost is a parsed ssh_config Host block.
type importedHost struct {
	inventory.Server
	ProxyJump string
}

// parseSSHConfig extracts Host blocks (HostName, User, Port, IdentityFile, ProxyJump).
func parseSSHConfig(file string) ([]importedHost, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var out []importedHost
	var cur *importedHost
	flush := func() {
		if cur != nil && cur.Host != "" && !strings.ContainsAny(cur.Name, "*?") {
			if cur.User == "" {
				cur.User = "root"
			}
			if cur.Port == 0 {
				cur.Port = 22
			}
			if cur.KeyFile == "" {
				cur.UseAgent = true
			}
			out = append(out, *cur)
		}
	}
	for _, ln := range strings.Split(string(b), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		f := strings.Fields(ln)
		if len(f) < 2 {
			continue
		}
		key, val := strings.ToLower(f[0]), strings.Join(f[1:], " ")
		switch key {
		case "host":
			flush()
			cur = &importedHost{Server: inventory.Server{Name: f[1], Host: f[1], Tags: []string{"ssh-config"}}}
		case "hostname":
			if cur != nil {
				cur.Host = val
			}
		case "user":
			if cur != nil {
				cur.User = val
			}
		case "port":
			if cur != nil {
				cur.Port, _ = strconv.Atoi(val)
			}
		case "identityfile":
			if cur != nil {
				cur.KeyFile = val
			}
		case "proxyjump":
			if cur != nil {
				cur.ProxyJump = val
			}
		}
	}
	flush()
	return out, nil
}
