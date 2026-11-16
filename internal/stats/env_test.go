package stats

import (
	"context"
	"testing"

	"bastion/internal/remote"
	"bastion/internal/sshx"
)

func TestParseEnvUbuntu(t *testing.T) {
	e := ParseEnv(ubuntuEnvFixture)
	if e.Distro != "ubuntu" || e.Version != "24.04" || e.PrettyName != "Ubuntu 24.04.1 LTS" {
		t.Errorf("distro = %+v", e)
	}
	if e.Kernel != "6.8.0-45-generic" || e.Arch != "x86_64" {
		t.Errorf("kernel/arch = %q %q", e.Kernel, e.Arch)
	}
	if e.PkgManager != "apt" || e.Init != "systemd" || e.Firewall != "ufw" {
		t.Errorf("pkg/init/fw = %q %q %q", e.PkgManager, e.Init, e.Firewall)
	}
	if !e.Fail2ban || !e.Docker || !e.Sudo || e.IsRoot || !e.HasAt || e.SSHPort != 22 {
		t.Errorf("flags = %+v", e)
	}
	if !e.CheckedAt.IsZero() {
		t.Error("ParseEnv must leave CheckedAt zero")
	}
}

func TestParseEnvAlpine(t *testing.T) {
	e := ParseEnv(alpineEnvFixture)
	if e.Distro != "alpine" || e.Version != "3.20.3" || e.PrettyName != "Alpine Linux v3.20" {
		t.Errorf("distro = %+v", e)
	}
	if e.PkgManager != "apk" || e.Init != "openrc" || e.Firewall != "nftables" {
		t.Errorf("pkg/init/fw = %q %q %q", e.PkgManager, e.Init, e.Firewall)
	}
	if e.Fail2ban || e.Docker || e.Sudo || !e.IsRoot || e.HasAt || e.SSHPort != 2222 {
		t.Errorf("flags = %+v", e)
	}
}

func TestParseEnvVariants(t *testing.T) {
	cases := []struct {
		raw        string
		distro, fw string
		init       string
		port       int
	}{
		{"@@@ os_release\nID=\"rocky\"\nID_LIKE=\"rhel centos fedora\"\n@@@ init\nsystemd\n@@@ firewall\nhave firewall-cmd\nhave nft\nfirewalld inactive\n@@@ sshport\n@@@ end\n", "rocky", "firewalld:inactive", "systemd", 22},
		{"@@@ os_release\nID=linuxmint\nID_LIKE=\"ubuntu debian\"\n@@@ init\n/sbin/init\nsystemd-running\n@@@ firewall\nhave ufw\nufw Status: inactive\n@@@ sshport\n\n2200\n@@@ end\n", "ubuntu", "ufw:inactive", "systemd", 2200},
		{"@@@ os_release\nID=nixos\n@@@ init\ninit\n@@@ firewall\nhave iptables\n@@@ end\n", "other", "iptables", "sysvinit", 22},
		{"@@@ os_release\nID=debian\n@@@ firewall\n@@@ sshport\nnotanumber\n@@@ end\n", "debian", "none", "unknown", 22},
	}
	for i, c := range cases {
		e := ParseEnv(c.raw)
		if e.Distro != c.distro || e.Firewall != c.fw || e.Init != c.init || e.SSHPort != c.port {
			t.Errorf("case %d: got distro=%q fw=%q init=%q port=%d", i, e.Distro, e.Firewall, e.Init, e.SSHPort)
		}
	}
}

func TestDetectEnv(t *testing.T) {
	f := &remote.Fake{Fallback: func(cmd string, stdin []byte) sshx.Result {
		if cmd == probeCmd && string(stdin) == EnvScript {
			return sshx.Result{Stdout: alpineEnvFixture}
		}
		return sshx.Result{Code: 127}
	}}
	e, err := DetectEnv(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	if e.Distro != "alpine" || e.CheckedAt.IsZero() {
		t.Errorf("env = %+v", e)
	}
	if len(f.Calls) != 1 || f.Calls[0] != "sh -s" {
		t.Errorf("calls = %v", f.Calls)
	}

	bad := &remote.Fake{Fallback: func(string, []byte) sshx.Result { return sshx.Result{Code: 127, Stderr: "sh: not found"} }}
	if _, err := DetectEnv(context.Background(), bad); err == nil {
		t.Error("expected error when probe prints no sections")
	}
}
