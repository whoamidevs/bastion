package desktop

import (
	"strings"
	"testing"
)

func TestParseDocker(t *testing.T) {
	out := "@@@ version\n24.0.7\n@@@ ps\n" +
		"abc123\tweb\tnginx:1.25\trunning\tUp 3 hours\t0.0.0.0:80->80/tcp\t3 hours ago\n" +
		"def456\tdb\tpostgres:16\texited\tExited (0) 2 days ago\t\t5 days ago\n" +
		"@@@ stats\nweb\t0.15%\t12MiB / 1.9GiB\t0.62%\n" +
		"@@@ images\nnginx\t1.25\t1a2b3c\t187MB\t2 weeks ago\n@@@ end\n"
	v := parseDocker(out)
	if !v.Available || v.Version != "24.0.7" || v.Running != 1 || len(v.Containers) != 2 || len(v.Images) != 1 {
		t.Fatalf("bad view: %+v", v)
	}
	if c := v.Containers[0]; c.Name != "web" || c.CPU != "0.15%" || c.Mem != "12MiB / 1.9GiB" || c.Ports != "0.0.0.0:80->80/tcp" {
		t.Fatalf("bad container: %+v", c)
	}
	if c := v.Containers[1]; c.State != "exited" || c.CPU != "" {
		t.Fatalf("bad stopped container: %+v", c)
	}
	if v := parseDocker("@@@ missing\n@@@ end\n"); v.Available || v.Error != "" {
		t.Fatalf("missing docker: %+v", v)
	}
	if v := parseDocker("@@@ version\nCannot connect to the Docker daemon at unix:///var/run/docker.sock\n@@@ ps\n@@@ end\n"); v.Available || v.Error == "" {
		t.Fatalf("daemon down: %+v", v)
	}
}

func TestDockerLimits(t *testing.T) {
	host := "\n4\t8321499136\n"
	// 512 MiB with as much swap again, two CPUs, 200 processes, run by Coolify.
	st, err := parseLimits(`{"Memory":536870912,"MemorySwap":1073741824,"NanoCpus":2000000000,"CpuQuota":0,"CpuPeriod":0,"PidsLimit":200}` +
		"\t" + `{"coolify.managed":"true","com.docker.compose.project":"x"}` + host)
	if err != nil {
		t.Fatal(err)
	}
	if st.Limits != (DockerLimits{MemoryMB: 512, SwapMB: 512, CPUs: 2, Pids: 200}) || st.HostCPUs != 4 || st.HostMemMB != 7936 || st.Managed != "coolify" {
		t.Fatalf("bad limits: %+v", st)
	}

	// Raising memory only touches memory flags.
	args, _, err := limitArgs(st, DockerLimits{MemoryMB: 2048, SwapMB: 0, CPUs: 2, Pids: 200})
	if err != nil || strings.Join(args, " ") != "--memory 2048m --memory-swap 2048m" {
		t.Fatalf("raise memory: %v %v", args, err)
	}
	// Lifting everything: memory goes to the whole server, CPU to all cores.
	args, _, err = limitArgs(st, DockerLimits{})
	if err != nil || strings.Join(args, " ") != "--memory 8321499136 --memory-swap -1 --cpus 4.00 --pids-limit -1" {
		t.Fatalf("lift: %v %v", args, err)
	}
	// Nothing changed, nothing to run.
	if args, _, _ := limitArgs(st, st.Limits); len(args) != 0 {
		t.Fatalf("no-op produced %v", args)
	}
	for _, bad := range []DockerLimits{{MemoryMB: 3, SwapMB: -1}, {CPUs: 5, SwapMB: -1}, {Pids: -1, SwapMB: -1}} {
		if _, _, err := limitArgs(st, bad); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}

	// No limits at all; a quota-based CPU limit keeps using the quota.
	st, err = parseLimits(`{"Memory":0,"MemorySwap":0,"NanoCpus":0,"CpuQuota":50000,"CpuPeriod":100000,"PidsLimit":null}` + "\tnull" + host)
	if err != nil || st.Limits != (DockerLimits{SwapMB: -1, CPUs: 0.5}) || st.Managed != "" {
		t.Fatalf("bad unlimited: %+v %v", st, err)
	}
	args, _, err = limitArgs(st, DockerLimits{MemoryMB: 1024, SwapMB: -1, CPUs: 1.5})
	if err != nil || strings.Join(args, " ") != "--memory 1024m --memory-swap -1 --cpu-quota 150000" {
		t.Fatalf("quota: %v %v", args, err)
	}
	// A limit equal to the whole server reads back as no limit.
	st, _ = parseLimits(`{"Memory":8321499136,"MemorySwap":-1,"NanoCpus":4000000000}` + "\t{}" + host)
	if st.Limits != (DockerLimits{SwapMB: -1}) {
		t.Fatalf("lifted limit reads as %+v", st.Limits)
	}
}

func TestCoolifyLimits(t *testing.T) {
	mem, swap, cpus := coolifyValues(DockerLimits{MemoryMB: 2048, SwapMB: 0, CPUs: 1.5})
	if mem != "2048m" || swap != "2048m" || cpus != "1.5" {
		t.Fatalf("values: %s %s %s", mem, swap, cpus)
	}
	if mem, swap, cpus = coolifyValues(DockerLimits{SwapMB: -1}); mem != "0" || swap != "0" || cpus != "0" {
		t.Fatalf("unlimited: %s %s %s", mem, swap, cpus)
	}
	if _, swap, _ = coolifyValues(DockerLimits{MemoryMB: 512, SwapMB: -1}); swap != "-1" {
		t.Fatalf("free swap: %s", swap)
	}
	for in, want := range map[string]int64{"512M": 512, "2g": 2048, "0": 0, "": 0, "-1": -1, "536870912": 512, "1024k": 1, "256mb": 256} {
		if got, ok := coolifyMB(in); !ok || got != want {
			t.Fatalf("coolifyMB(%q) = %d %v, want %d", in, got, ok, want)
		}
	}
	if _, ok := coolifyMB("many"); ok {
		t.Fatal("accepted a non-size")
	}
	same := func(m, s, c string, l DockerLimits) bool {
		return coolifySame(CoolifyLimits{Memory: m, Swap: s, CPUs: c}, l)
	}
	if !same("0", "0", "0", DockerLimits{SwapMB: -1}) || // nothing limited on both sides
		!same("512M", "0", "2", DockerLimits{MemoryMB: 512, SwapMB: 512, CPUs: 2}) || // swap unset = as much again
		!same("1g", "-1", "", DockerLimits{MemoryMB: 1024, SwapMB: -1}) {
		t.Fatal("equal limits reported as different")
	}
	if same("512M", "0", "0", DockerLimits{MemoryMB: 2048, SwapMB: 2048}) ||
		same("512M", "512M", "0", DockerLimits{MemoryMB: 512, SwapMB: 512}) ||
		same("0", "0", "1", DockerLimits{SwapMB: -1}) {
		t.Fatal("different limits reported as equal")
	}
}
