package main

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"
)

// dockerFixture plays Docker for the UI. The cleanup must never reach the
// developer's own Docker: fakesshd executes unknown commands on this machine.
var dockerCleaned atomic.Bool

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
