package main

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"
)

// dockerFixture plays Docker for the UI. The cleanup must never reach the
// developer's own Docker: fakesshd executes unknown commands on this machine.
var dockerCleaned, serverCleaned atomic.Bool

func dockerFixture(script string) (string, bool) {
	switch {
	case strings.Contains(script, "# Bastion: Docker cleanup."):
		if strings.HasSuffix(script, "\nscan\n") {
			time.Sleep(time.Second)
			return fxCleanupScan(dockerCleaned.Load()), true
		}
		time.Sleep(4 * time.Second)
		dockerCleaned.Store(true)
		return "fail=shop:old: conflict: unable to remove repository reference \"shop:old\" (must force) - container 1f2e3d is using it\nfreed=3435520000\n", true
	case strings.Contains(script, "# Bastion: server cleanup."):
		if strings.HasSuffix(script, "\nscan\n") {
			time.Sleep(2 * time.Second)
			return fxServerJunk(serverCleaned.Load()), true
		}
		time.Sleep(4 * time.Second)
		serverCleaned.Store(true)
		return "freed=3100000000\nfreed=420000000\nfail=Ненужные пакеты: E: Could not get lock /var/lib/dpkg/lock-frontend\n", true
	case strings.Contains(script, "sec ps\ndocker ps -a"):
		return fxDocker, true
	}
	return "", false
}

const fxDocker = "@@@ version\n29.1.0\n@@@ ps\n" +
	"a1\tshop\tlocalhost:5000/shop:1.12.0\trunning\tUp 3 hours\t0.0.0.0:80->80/tcp\t3 hours ago\n" +
	"b2\tregistry\tregistry:2\trunning\tUp 3 days\t127.0.0.1:5000->5000/tcp\t3 days ago\n" +
	"c3\tshop-old\tlocalhost:5000/shop:1.2.0\texited\tExited (0) 2 days ago\t\t5 days ago\n" +
	"@@@ stats\nshop\t0.15%\t220MiB / 1.9GiB\t11.3%\nregistry\t0.01%\t18MiB / 1.9GiB\t0.9%\n" +
	"@@@ images\nlocalhost:5000/shop\t1.12.0\t1a2b3c\t187MB\t3 hours ago\nregistry\t2\t4d5e6f\t37.4MB\t3 years ago\n@@@ end\n"

func fxCleanupScan(cleaned bool) string {
	var images, tags, links, revs, refs, blobs strings.Builder
	images.WriteString("sha256:01\tlocalhost:5000/shop\t1.12.0\t43.18MB\t1\t3 hours ago\n")
	first := 1
	if cleaned {
		first = 10
	} else {
		images.WriteString("sha256:02\tshop\told\t43.15MB\t0\t20 hours ago\nsha256:04abcdef0123456789\t<none>\t<none>\t1.5GB\t0\t2 months ago\n")
	}
	images.WriteString("sha256:03\tcoollabsio/coolify-helper\t1.0.19\t702.1MB\t0\t8 weeks ago\n")
	for i := first; i <= 12; i++ {
		d := fmt.Sprintf("%064x", i)
		layer := fmt.Sprintf("%016x", i+1000)
		fmt.Fprintf(&tags, "%d repositories/shop/_manifests/tags/1.%d.0/current/link\n", 1797000000+i, i)
		fmt.Fprintf(&links, "repositories/shop/_manifests/tags/1.%d.0/current/link:sha256:%s%s\n", i, layer, d[16:])
		fmt.Fprintf(&revs, "repositories/shop/_manifests/revisions/sha256/%s%s/link\n", layer, d[16:])
		fmt.Fprintf(&refs, "%s %016x\n", layer, i+2000)
		fmt.Fprintf(&blobs, "2574 %s\n%d %016x\n", layer, 90000000+i*1000000, i+2000)
	}
	cache, garbage := "2.5GB (100%)", "52000000 00000000deadbeef\n"
	if cleaned {
		cache, garbage = "0B", ""
	}
	return "@@@ names\nsha256:01\tlocalhost:5000/shop:1.12.0\nsha256:02\tshop:old\nsha256:02\tshop:previous\nsha256:03\tcoollabsio/coolify-helper:1.0.19\n@@@ images\n" + images.String() + "@@@ cache\n" + cache + "\n@@@ usednames\nlocalhost:5000/shop:1.12.0\nlocalhost:5000/shop:1.2.0\n@@@ useddigests\n@@@ registry registry\n@@@ tags\n" +
		tags.String() + "@@@ links\n" + links.String() + "@@@ revisions\n" + revs.String() + "@@@ refs\n" + refs.String() + "@@@ blobs\n" + blobs.String() + garbage + "@@@ end\n"
}

func fxServerJunk(cleaned bool) string {
	junk := "item\tunneeded\t311000\t2\ndet\t240000\tlinux-image-6.8.0-31-generic\ndet\t71000\tlinux-modules-6.8.0-31-generic\nitem\ttmp\t96000\t14\ndet\t90000\t/tmp/upload/backup-2026-11-02.tar\n"
	if !cleaned {
		junk = "item\tcontainers\t3027000\t2\ndet\t2900000\tshop-qfzsezelm5g2bbw42f6zlpqw\ndet\t127000\tcoolify-proxy\nitem\tjournal\t1840000\t1\n" +
			"item\toldlogs\t412000\t23\ndet\t300000\t/var/log/syslog.1\ndet\t60000\t/var/log/btmp.1\nitem\tbiglogs\t610000\t1\ndet\t610000\t/var/log/syslog\n" +
			"item\tpackages\t380000\t112\ndet\t90000\t/var/cache/apt/archives/linux-firmware_20240318.deb\nitem\tcaches\t920000\t2\ndet\t900000\t/root/.npm/_cacache\ndet\t20000\t/root/.cache/pip\n" + junk
	}
	return "@@@ disk\n61000000\t40000000\t18000000\n@@@ junk\n" + junk +
		"@@@ docker\nImages\t12.4GB\t2.2GB (17%)\nContainers\t300MB\t0B (0%)\nLocal Volumes\t9.1GB\t1.2GB (13%)\nBuild Cache\t2.5GB\t2.5GB\n" +
		"@@@ parts\nimage\t1\t3.1GB\tlocalhost:5000/shop:1.12.0\nimage\t0\t1.5GB\t<none>:<none>\nimage\t0\t702.1MB\tcoollabsio/coolify-helper:1.0.19\nvolume\t1\t6.8GB\tpg-data-qfzsezelm5g2bbw42f6zlpqw\nvolume\t1\t900MB\tcoolify-db\nvolume\t0\t1.2GB\told-site_mysql\nlayer\t1\t290MB\tshop-qfzsezelm5g2bbw42f6zlpqw\n" +
		"@@@ gone\n900000\t2049:77\tnginx\n@@@ swap\n4194304\t/swapfile\n@@@ dockerdirs\n27500000\t/var/lib/docker\n" +
		"@@@ dirs\n2600000\t/var/log\n800000\t/var/lib\n3900000\t/var\n2100000\t/usr\n1500000\t/data\n1100000\t/root\n40000000\t/\n@@@ end\n"
}
