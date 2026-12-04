package doctor

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	gib             = 1 << 30
	minDockerAPI    = "1.44"
	imagesDisk      = 4 * gib
	diskPerDevice   = 2 * gib
	memoryPerDevice = gib
	memoryBase      = gib
	minMemory       = 1800 << 20
	stealWarnPct    = 10.0
	registryHost    = "ghcr.io"
)

func checkArch(_ context.Context, e Env, _ Options) Result {
	r := Result{Check: "arch"}
	if e.GOOS != "linux" {
		r.Status, r.Detail = Fail, e.GOOS+": devices run only on a Linux host"
		r.Fix = []string{"run Molo on a Linux server or VM (Ubuntu 24.04 recommended)"}
		return r
	}
	switch e.GOARCH {
	case "amd64":
		r.Status, r.Detail = OK, "x86_64"
	case "arm64":
		r.Status, r.Detail = OK, "arm64: devices use 64-bit-only Android images, AArch32 isn't needed"
	default:
		r.Status, r.Detail = Fail, e.GOARCH+": only x86_64 and arm64 are supported"
	}
	return r
}

func checkVirtualization(ctx context.Context, e Env, _ Options) Result {
	r := Result{Check: "virtualization"}
	kind := detectVirt(ctx, e)
	switch kind {
	case "lxc", "lxc-libvirt", "openvz", "wsl", "systemd-nspawn", "proot":
		r.Status, r.Detail = Fail, kind+": this container can't give Android its own binder, loop devices and cgroups"
		r.Fix = []string{"use a KVM or bare-metal server (most VPS plans are KVM)"}
	case "docker", "podman", "container-other":
		r.Status, r.Detail = Warn, kind+": doctor runs inside a container, the results describe the container"
		r.Fix = []string{"run molo doctor on the host"}
	case "none":
		r.Status, r.Detail = OK, "bare metal"
	default:
		r.Status, r.Detail = OK, kind
	}
	return r
}

func detectVirt(ctx context.Context, e Env) string {
	out, _ := e.Run(ctx, "systemd-detect-virt")
	if v := strings.TrimSpace(out); v != "" && !strings.ContainsAny(v, " :\n") {
		return v
	}
	if b, err := e.ReadFile("/proc/sys/kernel/osrelease"); err == nil && strings.Contains(strings.ToLower(string(b)), "microsoft") {
		return "wsl"
	}
	if e.Exists("/proc/vz") && !e.Exists("/proc/bc") {
		return "openvz"
	}
	if b, err := e.ReadFile("/proc/1/environ"); err == nil && bytes.Contains(b, []byte("container=lxc")) {
		return "lxc"
	}
	if e.Exists("/.dockerenv") {
		return "docker"
	}
	if e.Exists("/run/.containerenv") {
		return "podman"
	}
	if b, err := e.ReadFile("/proc/cpuinfo"); err == nil && hasCPUFlag(b, "hypervisor") {
		return "vm"
	}
	return "none"
}

func hasCPUFlag(cpuinfo []byte, flag string) bool {
	for line := range strings.Lines(string(cpuinfo)) {
		k, v, ok := strings.Cut(line, ":")
		if ok && strings.TrimSpace(k) == "flags" && containsField(v, flag) {
			return true
		}
	}
	return false
}

func containsField(s, f string) bool {
	for x := range strings.FieldsSeq(s) {
		if x == f {
			return true
		}
	}
	return false
}

func kernelRelease(e Env) string {
	b, err := e.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func parseVersion(s string) (major, minor int, ok bool) {
	a, rest, _ := strings.Cut(s, ".")
	b, _, _ := strings.Cut(rest, ".")
	if i := strings.IndexFunc(b, func(r rune) bool { return r < '0' || r > '9' }); i >= 0 {
		b = b[:i]
	}
	major, err1 := strconv.Atoi(a)
	minor, err2 := strconv.Atoi(b)
	return major, minor, err1 == nil && err2 == nil
}

func atLeast(v string, major, minor int) bool {
	a, b, ok := parseVersion(v)
	return ok && (a > major || a == major && b >= minor)
}

func checkKernel(_ context.Context, e Env, _ Options) Result {
	r := Result{Check: "kernel"}
	rel := kernelRelease(e)
	switch {
	case rel == "":
		r.Status, r.Detail = Fail, "can't read the kernel version"
	case !atLeast(rel, 5, 0):
		r.Status, r.Detail = Fail, rel+": binderfs needs Linux 5.0 or newer"
		r.Fix = []string{"upgrade to a distribution with a 5.15+ kernel (Ubuntu 22.04 or 24.04)"}
	default:
		r.Status, r.Detail = OK, rel
	}
	return r
}

func hasFilesystem(e Env, name string) bool {
	b, err := e.ReadFile("/proc/filesystems")
	if err != nil {
		return false
	}
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) > 0 && f[len(f)-1] == name {
			return true
		}
	}
	return false
}

func checkBinder(ctx context.Context, e Env, _ Options) Result {
	r := Result{Check: "binder"}
	rel := kernelRelease(e)
	if hasFilesystem(e, "binder") {
		err := e.MountBinder()
		switch {
		case err == nil:
			r.Status, r.Detail = OK, "binderfs mounts"
		case errors.Is(err, fs.ErrPermission):
			r.Status, r.Detail = OK, "binderfs available (run as root to test a mount)"
		default:
			r.Status, r.Detail = Warn, "binderfs is listed but a test mount failed: "+err.Error()
		}
		return r
	}
	if devs, err := e.ReadFile("/sys/module/binder_linux/parameters/devices"); err == nil {
		r.Status = Warn
		r.Detail = fmt.Sprintf("no binderfs; binder_linux has fixed devices %q, which provider-docker doesn't use yet", strings.TrimSpace(string(devs)))
		r.Fix = []string{"use a kernel built with CONFIG_ANDROID_BINDERFS (Ubuntu's linux-modules-extra has it)"}
		return r
	}
	r.Status = Fail
	if _, err := e.Run(ctx, "modinfo", "binder_linux"); err == nil {
		r.Detail = "binder_linux is installed but not loaded"
		r.Fix = []string{"modprobe binder_linux", "echo binder_linux > /etc/modules-load.d/molo.conf"}
		return r
	}
	r.Detail = "this kernel has no binder"
	r.Fix = []string{
		"apt install linux-modules-extra-" + orUname(rel) + " && modprobe binder_linux",
		"echo binder_linux > /etc/modules-load.d/molo.conf",
	}
	return r
}

func orUname(rel string) string {
	if rel == "" {
		return "$(uname -r)"
	}
	return rel
}

func checkLoop(_ context.Context, e Env, _ Options) Result {
	r := Result{Check: "loop"}
	if e.Exists("/dev/loop-control") {
		r.Status, r.Detail = OK, "/dev/loop-control"
		return r
	}
	r.Status, r.Detail = Fail, "no /dev/loop-control: Android mounts its APEX packages from loop devices"
	r.Fix = []string{"modprobe loop", "echo loop > /etc/modules-load.d/molo.conf"}
	return r
}

func checkUserfaultfd(_ context.Context, e Env, _ Options) Result {
	r := Result{Check: "userfaultfd"}
	b, err := e.ReadFile("/proc/sys/vm/unprivileged_userfaultfd")
	if err != nil {
		r.Status, r.Detail = Warn, "kernel without userfaultfd: ART's garbage collector on Android 15 and 16 needs it"
		r.Fix = []string{"use a kernel built with CONFIG_USERFAULTFD (stock Ubuntu and Debian kernels have it)"}
		return r
	}
	r.Status, r.Detail = OK, "vm.unprivileged_userfaultfd="+strings.TrimSpace(string(b))
	return r
}

func checkCgroup(_ context.Context, e Env, _ Options) Result {
	r := Result{Check: "cgroup"}
	if e.Exists("/sys/fs/cgroup/cgroup.controllers") {
		r.Status, r.Detail = OK, "v2"
		return r
	}
	r.Status, r.Detail = Warn, "cgroup v1: device CPU and memory metrics are off"
	r.Fix = []string{"boot with systemd.unified_cgroup_hierarchy=1 (the default since Ubuntu 21.10 and Debian 11)"}
	return r
}

func checkBtrfs(ctx context.Context, e Env, _ Options) Result {
	r := Result{Check: "btrfs"}
	if hasFilesystem(e, "btrfs") {
		r.Status, r.Detail = OK, "loaded"
		return r
	}
	if _, err := e.Run(ctx, "modinfo", "btrfs"); err == nil {
		r.Status, r.Detail = OK, "module available"
		return r
	}
	r.Status, r.Detail = Warn, "no btrfs module: sparse device images won't be available"
	r.Fix = []string{"apt install linux-modules-extra-" + orUname(kernelRelease(e))}
	return r
}

func checkSteal(_ context.Context, e Env, _ Options) Result {
	r := Result{Check: "steal"}
	b, err := e.ReadFile("/proc/stat")
	if err != nil {
		r.Status, r.Detail = Warn, "can't read /proc/stat"
		return r
	}
	line, _, _ := strings.Cut(string(b), "\n")
	f := strings.Fields(line)
	if len(f) < 9 || f[0] != "cpu" {
		r.Status, r.Detail = Warn, "unexpected /proc/stat"
		return r
	}
	var total, steal float64
	for i, s := range f[1:] {
		if i >= 8 {
			break
		}
		v, _ := strconv.ParseFloat(s, 64)
		total += v
		if i == 7 {
			steal = v
		}
	}
	pct := 0.0
	if total > 0 {
		pct = steal / total * 100
	}
	r.Detail = fmt.Sprintf("%.1f%% CPU stolen by the hypervisor since boot", pct)
	r.Status = OK
	if pct > stealWarnPct {
		r.Status = Warn
		r.Fix = []string{"the host is oversold: devices will stutter; pick a plan with dedicated vCPUs"}
	}
	return r
}

func meminfo(b []byte, key string) uint64 {
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if !ok || k != key {
			continue
		}
		n, _ := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(v), " kB"), 10, 64)
		return n * 1024
	}
	return 0
}

func gb(n uint64) string {
	return fmt.Sprintf("%.1f GB", float64(n)/gib)
}

func checkMemory(_ context.Context, e Env, o Options) Result {
	r := Result{Check: "memory"}
	b, err := e.ReadFile("/proc/meminfo")
	if err != nil {
		r.Status, r.Detail = Warn, "can't read /proc/meminfo"
		return r
	}
	total, avail := meminfo(b, "MemTotal"), meminfo(b, "MemAvailable")
	need := memoryBase + uint64(o.Slots)*memoryPerDevice
	r.Detail = fmt.Sprintf("%s total, %s available; %s recommended for %d devices (1 GB each + 1 GB)", gb(total), gb(avail), gb(need), o.Slots)
	switch {
	case total < minMemory:
		r.Status = Fail
		r.Fix = []string{"a device needs about 1 GB: use a server with at least 2 GB of RAM"}
	case avail < need:
		r.Status = Warn
		r.Fix = []string{fmt.Sprintf("run fewer devices at once (MOLO_SLOTS=%d) or add RAM", max(1, int((avail-min(avail, memoryBase))/memoryPerDevice)))}
	default:
		r.Status = OK
	}
	return r
}

func checkSwap(_ context.Context, e Env, o Options) Result {
	r := Result{Check: "swap"}
	mem, err := e.ReadFile("/proc/meminfo")
	if err != nil {
		r.Status, r.Detail = Warn, "can't read /proc/meminfo"
		return r
	}
	total, swap := meminfo(mem, "MemTotal"), meminfo(mem, "SwapTotal")
	zram := false
	if b, err := e.ReadFile("/proc/swaps"); err == nil {
		for line := range strings.Lines(string(b)) {
			if strings.HasPrefix(line, "/dev/zram") {
				zram = true
			}
		}
	}
	tight := total < memoryBase+uint64(o.Slots)*memoryPerDevice*2
	switch {
	case zram:
		r.Status, r.Detail = OK, gb(swap)+" of swap with zram"
	case swap > 0 && tight:
		r.Status, r.Detail = Warn, gb(swap)+" of disk swap and no zram: swapped Android memory comes back slowly"
		r.Fix = zramFix
	case swap > 0:
		r.Status, r.Detail = OK, gb(swap)+" of disk swap"
	case tight:
		r.Status, r.Detail = Warn, "no swap: with this little memory Android runs out of it and apps restart"
		r.Fix = zramFix
	default:
		r.Status, r.Detail = OK, "no swap; enough memory without it"
	}
	return r
}

var zramFix = []string{
	"apt install systemd-zram-generator",
	`printf '[zram0]\nzram-size = ram / 2\ncompression-algorithm = zstd\nswap-priority = 100\n' > /etc/systemd/zram-generator.conf`,
	"systemctl daemon-reload && systemctl start systemd-zram-setup@zram0.service",
	"see docs/low-memory.md for a swap file and vm.swappiness",
}

func checkDisk(_ context.Context, e Env, o Options) Result {
	r := Result{Check: "disk"}
	path := "/"
	if e.Exists("/var/lib/docker") {
		path = "/var/lib/docker"
	}
	free, err := e.FreeDisk(path)
	if err != nil {
		r.Status, r.Detail = Warn, "can't read free space on "+path+": "+err.Error()
		return r
	}
	need := imagesDisk + uint64(o.Slots)*diskPerDevice
	r.Detail = fmt.Sprintf("%s free on %s; %s recommended for images and %d devices", gb(free), path, gb(need), o.Slots)
	switch {
	case free < imagesDisk:
		r.Status = Fail
		r.Fix = []string{"the Android and agent images alone take about 4 GB: free up or grow the disk"}
	case free < need:
		r.Status = Warn
		r.Fix = []string{"each device keeps its data on disk: free up or grow the disk"}
	default:
		r.Status = OK
	}
	return r
}

func checkDocker(ctx context.Context, e Env, _ Options) Result {
	r := Result{Check: "docker"}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	v, err := e.DockerVersion(ctx)
	switch {
	case errors.Is(err, fs.ErrPermission):
		r.Status, r.Detail = Fail, "no access to the Docker socket"
		r.Fix = []string{"run as root, or: sudo usermod -aG docker $USER (then log in again)"}
	case err != nil:
		r.Status, r.Detail = Fail, "Docker isn't reachable: "+err.Error()
		r.Fix = []string{"install Docker Engine: curl -fsSL https://get.docker.com | sh", "systemctl enable --now docker"}
	case !atLeast(v, 1, 44):
		r.Status, r.Detail = Fail, "Docker API "+v+": "+minDockerAPI+" or newer is needed (Docker 25+)"
		r.Fix = []string{"upgrade Docker Engine: curl -fsSL https://get.docker.com | sh"}
	default:
		r.Status, r.Detail = OK, "API "+v
	}
	return r
}

func checkPorts(ctx context.Context, e Env, _ Options) Result {
	r := Result{Check: "ports", Status: OK}
	var parts []string
	for _, p := range []string{"80", "443"} {
		err := e.Listen(ctx, ":"+p)
		switch {
		case err == nil:
			parts = append(parts, p+" free")
		case errors.Is(err, syscall.EADDRINUSE):
			parts = append(parts, p+" in use")
			r.Status = Warn
			r.Fix = append(r.Fix, "port "+p+" is taken: stop what listens there (ss -ltnp 'sport = :"+p+"') or put Molo behind it")
		case errors.Is(err, fs.ErrPermission):
			parts = append(parts, p+" not tested (needs root)")
		default:
			parts = append(parts, p+": "+err.Error())
			r.Status = Warn
		}
	}
	r.Detail = strings.Join(parts, ", ")
	return r
}

func checkDNS(ctx context.Context, e Env, _ Options) Result {
	r := Result{Check: "dns"}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := e.Resolve(ctx, registryHost); err != nil {
		r.Status, r.Detail = Fail, "can't resolve "+registryHost+": "+err.Error()
		r.Fix = []string{"check /etc/resolv.conf and outbound DNS (port 53)"}
		return r
	}
	r.Status, r.Detail = OK, registryHost+" resolves"
	return r
}
