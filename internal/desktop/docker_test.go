package desktop

import "testing"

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
