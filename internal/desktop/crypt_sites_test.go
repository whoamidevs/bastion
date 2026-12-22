package desktop

import (
	"os"
	"strings"
	"testing"
)

func siteBy(t *testing.T, v CryptInfo, name string) CryptSite {
	t.Helper()
	for _, s := range v.Sites {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no site %q in %+v", name, v.Sites)
	return CryptSite{}
}

func dirList(ds []CryptDir) string {
	var p []string
	for _, d := range ds {
		p = append(p, d.Path)
	}
	return strings.Join(p, " ")
}

const cryptSitesInfo = "state=none\nmode=\n" +
	"ct=/bot-q1\ttrue\tq1\tmy bot\nct=/db-q1\ttrue\tq1\tmy bot\n" +
	"ct=/forum\ttrue\tsrc\t\n" +
	"ct=/lumo\ttrue\t\t\nct=/lumo-old\tfalse\t\t\n" +
	"ct=/kuma\ttrue\tk1\tuptime\n" +
	"ct=/panel-db\ttrue\tp1\t\nct=/panel-api\tfalse\tp1\t\n" +
	"ct=/coolify\ttrue\tsource\t\nct=/coolify-db\ttrue\tsource\t\nct=/coolify-proxy\ttrue\tcoolify-proxy\t\n" +
	"ct=/monitoring\ttrue\t\t\nct=/odd\ttrue\t\t\n" +
	"src=db-q1\t/var/lib/docker/volumes/q1_pg/_data\tvolume\n" +
	"src=forum\t/opt/forum/data\tbind\nsrc=forum\t/opt/forum/data/uploads\tbind\nsrc=forum\t/opt/forum/public\tbind\n" +
	"src=lumo\t/opt/lumo/data\tbind\nsrc=lumo-old\t/opt/lumo\tbind\n" +
	"src=kuma\t/data/coolify/services/k1/data\tbind\n" +
	"src=panel-db\t/opt/panel/pg\tbind\n" +
	"src=coolify\t/data/coolify/services\tbind\nsrc=coolify-db\t/var/lib/docker/volumes/coolify-db/_data\tvolume\n" +
	"src=monitoring\t/\tbind\nsrc=odd\t/opt/odd\tbind\n" +
	"dir=/var/lib/docker\t1000\t\ndir=/data/coolify\t100\t\n" +
	"data=/var/lib/docker/volumes/q1_pg/_data\t500\t\ndata=/var/lib/docker/volumes/coolify-db/_data\t90\t\n" +
	"data=/opt/forum/data\t20\t\ndata=/opt/forum/data/uploads\t5\t\ndata=/opt/forum/public\t3\t\n" +
	"data=/opt/lumo/data\t7\t\ndata=/opt/lumo\t8\t\ndata=/data/coolify/services/k1/data\t9\t\ndata=/opt/panel/pg\t11\t\n" +
	"data=/opt/odd\t1\t/opt/odd — это ссылка на другую папку.\n"

func TestCryptSites(t *testing.T) {
	v := parseCryptInfo(cryptSitesInfo)
	bot := siteBy(t, v, "my bot")
	if strings.Join(bot.Containers, " ") != "bot db" || !bot.Running || bot.SizeKB != 500 || bot.Problem != "" || dirList(bot.Dirs) != "/var/lib/docker/volumes/q1_pg/_data" {
		t.Errorf("bot: %+v", bot)
	}
	// Nested folders go once, with their parent.
	if f := siteBy(t, v, "forum"); dirList(f.Dirs) != "/opt/forum/data /opt/forum/public" || f.SizeKB != 23 {
		t.Errorf("forum: %+v", f)
	}
	// One folder, two containers: they move together.
	if l := siteBy(t, v, "lumo, lumo-old"); dirList(l.Dirs) != "/opt/lumo" || len(l.Containers) != 2 {
		t.Errorf("lumo: %+v", l)
	}
	if p := siteBy(t, v, "p1"); dirList(p.Dirs) != "/opt/panel/pg" {
		t.Errorf("panel: %+v", p)
	}
	for name, want := range map[string]string{"Coolify": "Всё целиком", "monitoring": "Своих данных", "odd": "ссылка"} {
		if s := siteBy(t, v, name); !strings.Contains(s.Problem, want) {
			t.Errorf("%s: %+v", name, s)
		}
	}
	if v.Sites[0].Problem != "" || v.Sites[len(v.Sites)-1].Problem == "" {
		t.Error("sites that can be chosen come first")
	}
	// What moving the whole of Docker and Coolify would have left open.
	if got := dirList(v.Outside); got != "/opt/forum/data /opt/forum/public /opt/lumo /opt/panel/pg /opt/odd" && !strings.Contains(got, "/opt/panel/pg") {
		t.Errorf("outside: %s", got)
	}
	for _, d := range v.Outside {
		if strings.HasPrefix(d.Path, "/var/lib/docker") || strings.HasPrefix(d.Path, "/data/coolify") || d.Owner == "" {
			t.Errorf("outside: %+v", d)
		}
	}

	in := parseCryptInfo("state=open\nphase=done\nmode=parts\nct=/bot-q1\ttrue\tq1\tmy bot\nct=/db-q1\ttrue\tq1\tmy bot\nct=/forum\ttrue\tsrc\t\n" +
		"src=db-q1\t/var/lib/docker/volumes/q1_pg/_data\tvolume\nsrc=forum\t/opt/forum/data\tbind\ndir=/var/lib/docker/volumes/q1_pg/_data\t0\t\n")
	if !siteBy(t, in, "my bot").Inside || siteBy(t, in, "forum").Inside || in.Mode != "parts" {
		t.Errorf("%+v", in)
	}
}

func TestCryptDirOK(t *testing.T) {
	for d, want := range map[string]bool{"/opt/x": true, "/var/lib/docker/volumes/a_b-c.d/_data": true, "": false, "/opt": false, "opt/x": false, "/opt/../etc": false, "/opt/a b": false, "/opt/$(id)": false, "/opt/x/": false} {
		if cryptDirOK(d) != want {
			t.Errorf("%q", d)
		}
	}
}

// BASTION_CRYPT_INFO is a file with "info" from a real server.
func TestCryptSitesReal(t *testing.T) {
	b, err := os.ReadFile(os.Getenv("BASTION_CRYPT_INFO"))
	if err != nil {
		t.Skip("set BASTION_CRYPT_INFO")
	}
	v := parseCryptInfo(string(b))
	for _, s := range v.Sites {
		t.Logf("%-40s %8d KB  running=%v  %v  %s %s", s.Name, s.SizeKB, s.Running, s.Containers, dirList(s.Dirs), s.Problem)
	}
	t.Logf("outside: %s", dirList(v.Outside))
}
