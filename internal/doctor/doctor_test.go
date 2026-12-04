package doctor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"strings"
	"syscall"
	"testing"
)

type fake struct {
	files  map[string]string
	cmds   map[string]string
	mount  error
	free   uint64
	freeEr error
	docker string
	dockEr error
	listen map[string]error
	dnsErr error
	goos   string
	goarch string
}

func healthy() *fake {
	return &fake{
		files: map[string]string{
			"/proc/sys/kernel/osrelease":            "6.8.0-45-generic\n",
			"/proc/filesystems":                     "nodev\tsysfs\nnodev\tbinder\n\tbtrfs\n\text4\n",
			"/dev/loop-control":                     "",
			"/proc/sys/vm/unprivileged_userfaultfd": "0\n",
			"/sys/fs/cgroup/cgroup.controllers":     "cpu memory\n",
			"/proc/stat":                            "cpu  1000 0 500 8000 100 0 0 50 0 0\ncpu0 1 2 3\n",
			"/proc/meminfo":                         "MemTotal:        8000000 kB\nMemFree:  1000 kB\nMemAvailable:    6000000 kB\n",
			"/proc/cpuinfo":                         "flags\t\t: fpu vme hypervisor\n",
		},
		cmds:   map[string]string{"systemd-detect-virt": "kvm\n"},
		free:   50 * gib,
		docker: "1.47",
		goos:   "linux",
		goarch: "amd64",
	}
}

func (f *fake) env() Env {
	return Env{
		GOOS:   f.goos,
		GOARCH: f.goarch,
		ReadFile: func(name string) ([]byte, error) {
			if v, ok := f.files[name]; ok {
				return []byte(v), nil
			}
			return nil, fs.ErrNotExist
		},
		Exists: func(name string) bool { _, ok := f.files[name]; return ok },
		Run: func(_ context.Context, name string, args ...string) (string, error) {
			key := strings.Join(append([]string{name}, args...), " ")
			if v, ok := f.cmds[key]; ok {
				return v, nil
			}
			return "", errors.New("exit status 1")
		},
		MountBinder:   func() error { return f.mount },
		FreeDisk:      func(string) (uint64, error) { return f.free, f.freeEr },
		DockerVersion: func(context.Context) (string, error) { return f.docker, f.dockEr },
		Listen:        func(_ context.Context, addr string) error { return f.listen[addr] },
		Resolve:       func(context.Context, string) error { return f.dnsErr },
	}
}

func byCheck(rs []Result) map[string]Result {
	m := map[string]Result{}
	for _, r := range rs {
		m[r.Check] = r
	}
	return m
}

func TestHealthyHost(t *testing.T) {
	rs := Run(t.Context(), healthy().env(), Options{})
	if len(rs) != len(checks) {
		t.Fatalf("%d results, want %d", len(rs), len(checks))
	}
	for _, r := range rs {
		if r.Status != OK {
			t.Errorf("%s: %s %s", r.Check, r.Status, r.Detail)
		}
	}
	if Failed(rs) {
		t.Fatal("healthy host failed")
	}
}

func TestChecks(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(f *fake)
		check  string
		status Status
		detail string
		fix    string
	}{
		{"lxc via systemd", func(f *fake) { f.cmds["systemd-detect-virt"] = "lxc\n" }, "virtualization", Fail, "lxc", "KVM"},
		{"openvz without systemd", func(f *fake) {
			delete(f.cmds, "systemd-detect-virt")
			f.files["/proc/vz"] = ""
		}, "virtualization", Fail, "openvz", ""},
		{"openvz host node", func(f *fake) {
			delete(f.cmds, "systemd-detect-virt")
			f.files["/proc/vz"], f.files["/proc/bc"] = "", ""
		}, "virtualization", OK, "vm", ""},
		{"lxc environ", func(f *fake) {
			delete(f.cmds, "systemd-detect-virt")
			f.files["/proc/1/environ"] = "PATH=/bin\x00container=lxc\x00"
		}, "virtualization", Fail, "lxc", ""},
		{"wsl", func(f *fake) {
			delete(f.cmds, "systemd-detect-virt")
			f.files["/proc/sys/kernel/osrelease"] = "5.15.153.1-microsoft-standard-WSL2"
		}, "virtualization", Fail, "wsl", ""},
		{"docker container", func(f *fake) {
			delete(f.cmds, "systemd-detect-virt")
			f.files["/.dockerenv"] = ""
		}, "virtualization", Warn, "docker", "on the host"},
		{"bare metal", func(f *fake) { f.cmds["systemd-detect-virt"] = "none\n" }, "virtualization", OK, "bare metal", ""},
		{"bare metal fallback", func(f *fake) {
			delete(f.cmds, "systemd-detect-virt")
			f.files["/proc/cpuinfo"] = "flags\t: fpu vme\n"
		}, "virtualization", OK, "bare metal", ""},
		{"old kernel", func(f *fake) { f.files["/proc/sys/kernel/osrelease"] = "4.19.0-27-amd64" }, "kernel", Fail, "5.0", ""},
		{"kernel 5.10", func(f *fake) { f.files["/proc/sys/kernel/osrelease"] = "5.10.0-rc1" }, "kernel", OK, "5.10.0-rc1", ""},
		{"binder mount denied", func(f *fake) { f.mount = syscall.EPERM }, "binder", OK, "run as root", ""},
		{"binder mount fails", func(f *fake) { f.mount = syscall.EINVAL }, "binder", Warn, "test mount failed", ""},
		{"binder fixed devices", func(f *fake) {
			f.files["/proc/filesystems"] = "nodev\tsysfs\n"
			f.files["/sys/module/binder_linux/parameters/devices"] = "binder,hwbinder,vndbinder\n"
		}, "binder", Warn, "binder,hwbinder,vndbinder", "CONFIG_ANDROID_BINDERFS"},
		{"binder not loaded", func(f *fake) {
			f.files["/proc/filesystems"] = "nodev\tsysfs\n"
			f.cmds["modinfo binder_linux"] = "filename: binder_linux.ko"
		}, "binder", Fail, "not loaded", "modprobe binder_linux"},
		{"binder missing", func(f *fake) { f.files["/proc/filesystems"] = "nodev\tsysfs\n" }, "binder", Fail, "no binder", "apt install linux-modules-extra-6.8.0-45-generic"},
		{"no loop", func(f *fake) { delete(f.files, "/dev/loop-control") }, "loop", Fail, "loop-control", "modprobe loop"},
		{"no userfaultfd", func(f *fake) { delete(f.files, "/proc/sys/vm/unprivileged_userfaultfd") }, "userfaultfd", Warn, "ART", ""},
		{"cgroup v1", func(f *fake) { delete(f.files, "/sys/fs/cgroup/cgroup.controllers") }, "cgroup", Warn, "v1", "unified_cgroup_hierarchy"},
		{"btrfs module", func(f *fake) {
			f.files["/proc/filesystems"] = "nodev\tbinder\n"
			f.cmds["modinfo btrfs"] = "filename: btrfs.ko"
		}, "btrfs", OK, "module available", ""},
		{"no btrfs", func(f *fake) { f.files["/proc/filesystems"] = "nodev\tbinder\n" }, "btrfs", Warn, "sparse", "linux-modules-extra"},
		{"arm64", func(f *fake) { f.goarch = "arm64" }, "arch", OK, "64-bit-only", ""},
		{"riscv", func(f *fake) { f.goarch = "riscv64" }, "arch", Fail, "riscv64", ""},
		{"high steal", func(f *fake) { f.files["/proc/stat"] = "cpu  100 0 100 600 0 0 0 200 0 0\n" }, "steal", Warn, "20.0%", "dedicated"},
		{"low memory", func(f *fake) { f.files["/proc/meminfo"] = "MemTotal: 1000000 kB\nMemAvailable: 800000 kB\n" }, "memory", Fail, "3.0 GB recommended for 2 devices", ""},
		{"2 GB plan", func(f *fake) { f.files["/proc/meminfo"] = "MemTotal: 2014000 kB\nMemAvailable: 1700000 kB\n" }, "memory", Warn, "1.6 GB available", "MOLO_SLOTS=1"},
		{"tight memory", func(f *fake) { f.files["/proc/meminfo"] = "MemTotal: 4000000 kB\nMemAvailable: 2200000 kB\n" }, "memory", Warn, "2.1 GB available", "MOLO_SLOTS=1"},
		{"small host without swap", func(f *fake) {
			f.files["/proc/meminfo"] = "MemTotal: 4000000 kB\nMemAvailable: 3000000 kB\nSwapTotal: 0 kB\n"
		}, "swap", Warn, "no swap", "zram-generator"},
		{"small host with disk swap", func(f *fake) {
			f.files["/proc/meminfo"] = "MemTotal: 4000000 kB\nMemAvailable: 3000000 kB\nSwapTotal: 2097148 kB\n"
			f.files["/proc/swaps"] = "Filename\tType\tSize\tUsed\tPriority\n/swapfile file 2097148 0 10\n"
		}, "swap", Warn, "no zram", "zram-generator"},
		{"small host with zram", func(f *fake) {
			f.files["/proc/meminfo"] = "MemTotal: 4000000 kB\nMemAvailable: 3000000 kB\nSwapTotal: 2000000 kB\n"
			f.files["/proc/swaps"] = "Filename\tType\tSize\tUsed\tPriority\n/dev/zram0 partition 2000000 0 100\n"
		}, "swap", OK, "with zram", ""},
		{"roomy host without swap", func(f *fake) {}, "swap", OK, "enough memory", ""},
		{"low disk", func(f *fake) { f.free = 2 * gib }, "disk", Fail, "2.0 GB free on /", ""},
		{"docker root disk", func(f *fake) { f.files["/var/lib/docker"] = ""; f.free = 6 * gib }, "disk", Warn, "on /var/lib/docker", ""},
		{"docker denied", func(f *fake) { f.dockEr = fs.ErrPermission }, "docker", Fail, "no access", "usermod"},
		{"docker down", func(f *fake) { f.dockEr = errors.New("no socket at /var/run/docker.sock") }, "docker", Fail, "no socket", "get.docker.com"},
		{"docker old", func(f *fake) { f.docker = "1.41" }, "docker", Fail, "1.41", "upgrade"},
		{"docker 1.100", func(f *fake) { f.docker = "1.100" }, "docker", OK, "API 1.100", ""},
		{"port in use", func(f *fake) { f.listen = map[string]error{":443": syscall.EADDRINUSE} }, "ports", Warn, "80 free, 443 in use", "sport = :443"},
		{"ports need root", func(f *fake) { f.listen = map[string]error{":80": syscall.EACCES, ":443": syscall.EACCES} }, "ports", OK, "not tested", ""},
		{"dns", func(f *fake) { f.dnsErr = errors.New("no such host") }, "dns", Fail, "no such host", "resolv.conf"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := healthy()
			f.files, f.cmds = maps.Clone(f.files), maps.Clone(f.cmds)
			tt.mutate(f)
			r := byCheck(Run(t.Context(), f.env(), Options{Slots: 2}))[tt.check]
			if r.Status != tt.status || !strings.Contains(r.Detail, tt.detail) {
				t.Fatalf("got %s %q, want %s containing %q", r.Status, r.Detail, tt.status, tt.detail)
			}
			if fix := strings.Join(r.Fix, "\n"); !strings.Contains(fix, tt.fix) {
				t.Fatalf("fix %q, want %q", fix, tt.fix)
			}
		})
	}
}

func TestNotLinux(t *testing.T) {
	f := healthy()
	f.goos = "darwin"
	rs := Run(t.Context(), f.env(), Options{})
	if len(rs) != 1 || rs[0].Check != "arch" || rs[0].Status != Fail || !strings.Contains(rs[0].Detail, "Linux") {
		t.Fatalf("%+v", rs)
	}
}

func TestOutput(t *testing.T) {
	f := healthy()
	f.dockEr = fs.ErrPermission
	rs := Run(t.Context(), f.env(), Options{})
	if !Failed(rs) {
		t.Fatal("not failed")
	}
	var text bytes.Buffer
	if err := WriteText(&text, rs); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"CHECK", "docker", "FAIL", "fix: run as root", "1 failed, 0 warnings"} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("text has no %q:\n%s", want, text.String())
		}
	}
	var js bytes.Buffer
	if err := WriteJSON(&js, rs); err != nil {
		t.Fatal(err)
	}
	var got struct {
		OK      bool     `json:"ok"`
		Results []Result `json:"results"`
	}
	if err := json.Unmarshal(js.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.OK || len(got.Results) != len(rs) || byCheck(got.Results)["docker"].Status != Fail {
		t.Fatalf("json %+v", got)
	}
}
