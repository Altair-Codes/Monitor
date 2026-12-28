package collector

import (
	"testing"
)

func TestParseMetricsOutput(t *testing.T) {
	sampleOutput := `
===LOAD===
0.42 0.58 0.65 1/320 18290
===MEM===
MemTotal:       16384000 kB
MemFree:         4096000 kB
MemAvailable:    8192000 kB
Buffers:          500000 kB
Cached:          3696000 kB
===CPU1===
cpu  2255 34 2290 2262556 6290 127 456 0 0 0
4
===CPU2===
cpu  2300 34 2310 2262700 6290 127 456 0 0 0
===DF===
Filesystem     1K-blocks      Used Available Use% Mounted on
/dev/sda1      104857600  41943040  62914560  40% /
/dev/sdb1      524288000 209715200 314572800  40% /data
===SYS===
prod-app-server
Linux
5.15.0-89-generic
x86_64
PRETTY_NAME="Ubuntu 22.04.3 LTS"
===UPTIME===
172800.50 691200.00
===DOCKER_SUMMARY===
5
8
14
===END===
`

	metrics, err := ParseMetricsOutput(sampleOutput)
	if err != nil {
		t.Fatalf("ParseMetricsOutput failed: %v", err)
	}

	if metrics.Hostname != "prod-app-server" {
		t.Errorf("expected hostname prod-app-server, got %s", metrics.Hostname)
	}

	if metrics.OS != "Ubuntu 22.04.3 LTS" {
		t.Errorf("expected OS Ubuntu 22.04.3 LTS, got %s", metrics.OS)
	}

	if metrics.CPU.Cores != 4 {
		t.Errorf("expected 4 CPU cores, got %d", metrics.CPU.Cores)
	}

	if metrics.CPU.Load1 != 0.42 {
		t.Errorf("expected load1 0.42, got %f", metrics.CPU.Load1)
	}

	if metrics.Memory.TotalBytes == 0 {
		t.Errorf("expected total memory > 0")
	}

	if metrics.Memory.UsagePercent < 49 || metrics.Memory.UsagePercent > 51 {
		t.Errorf("expected memory usage ~50%%, got %f%%", metrics.Memory.UsagePercent)
	}

	if len(metrics.Disks) != 2 {
		t.Errorf("expected 2 disks, got %d", len(metrics.Disks))
	}

	if metrics.DockerRun != 5 || metrics.DockerTotal != 8 {
		t.Errorf("expected 5/8 docker containers, got %d/%d", metrics.DockerRun, metrics.DockerTotal)
	}

	if metrics.DockerImages != 14 {
		t.Errorf("expected 14 docker images, got %d", metrics.DockerImages)
	}
}

func TestParseMetricsOutputPerCoreCPU(t *testing.T) {
	sampleOutput := `
===LOAD===
2.40 2.10 1.85 3/420 20110
===MEM===
MemTotal:       8192000 kB
MemAvailable:   4096000 kB
===CPU1===
cpu   1000 0 200 2000 100 0 0 0 0 0
cpu0  250  0 50  500  0   0 0 0 0 0
cpu1  250  0 50  500  0   0 0 0 0 0
cpu2  250  0 50  500  50  0 0 0 0 0
cpu3  250  0 50  500  50  0 0 0 0 0
4
===CPU2===
cpu   1180 0 240 2160 120 0 0 0 0 0
cpu0  340  0 60  500  0   0 0 0 0 0
cpu1  300  0 60  540  0   0 0 0 0 0
cpu2  260  0 60  560  20  0 0 0 0 0
cpu3  280  0 60  560  50  0 0 0 0 0
===DF===
Filesystem     1K-blocks      Used Available Use% Mounted on
/dev/sda1      104857600  41943040  62914560  40% /
===SYS===
core-node
Linux
5.15.0
x86_64
PRETTY_NAME="Ubuntu 22.04 LTS"
===UPTIME===
86400.00 345600.00
===DOCKER_SUMMARY===
1
2
3
===END===
`
	m, err := ParseMetricsOutput(sampleOutput)
	if err != nil {
		t.Fatalf("ParseMetricsOutput failed: %v", err)
	}
	if len(m.CPU.PerCore) != 4 {
		t.Fatalf("expected 4 per-core entries, got %d", len(m.CPU.PerCore))
	}
	for i, c := range m.CPU.PerCore {
		if c.Core != i {
			t.Fatalf("expected core index %d, got %d", i, c.Core)
		}
		if c.Label == "" {
			t.Fatalf("expected non-empty label for core %d", i)
		}
	}
	// cpu0: dUser=90, dSys=10, dIdle=0 => dTotal=100 => usage=100%, user=90%, sys=10%
	c0 := m.CPU.PerCore[0]
	if c0.UsagePercent < 99.9 || c0.UserPercent < 89.9 || c0.SystemPercent < 9.9 {
		t.Fatalf("unexpected cpu0 stats: %+v", c0)
	}
	// cpu1: dUser=50, dSys=10, dIdle=40 => dTotal=100 => usage=60%, user=50%, sys=10%
	c1 := m.CPU.PerCore[1]
	if c1.UsagePercent < 59.9 || c1.UsagePercent > 60.1 || c1.UserPercent < 49.9 || c1.SystemPercent < 9.9 {
		t.Fatalf("unexpected cpu1 stats: %+v", c1)
	}
	// cpu3: dUser=30, dSys=10, dIdle=60 => dTotal=100 => usage=40%
	c3 := m.CPU.PerCore[3]
	if c3.UsagePercent < 39.9 || c3.UsagePercent > 40.1 {
		t.Fatalf("unexpected cpu3 stats: %+v", c3)
	}
}

func TestParseMetricsOutput_DiskMountFilterAndReservedBlocks(t *testing.T) {
	// 还原真实 CentOS 7 场景：
	// 1. /syswin、/devdata、/process、/syswin/docker 等物理数据盘不能被 /sys、/dev、/proc、/docker/ 误过滤
	// 2. ext4 预留 5% 空间导致 Avail=0 时，使用率应与 df 一致为 100%，而不是 95.5%
	// 3. tmpfs、overlay、/sys/fs/cgroup、/dev/shm、/run/user/0、/snap、docker overlay2 子挂载应被过滤
	sampleOutput := `
===LOAD===
0.10 0.12 0.15 1/100 1234
===MEM===
MemTotal:       16384000 kB
MemAvailable:    8192000 kB
===CPU1===
cpu 100 0 100 800 0 0 0 0 0 0
4
===CPU2===
cpu 110 0 110 880 0 0 0 0 0 0
===DF===
Filesystem     Type     1024-blocks      Used Available Capacity Mounted on
devtmpfs       devtmpfs     8178892         0   8178892       0% /dev
tmpfs          tmpfs        8192000         0   8192000       0% /dev/shm
tmpfs          tmpfs        8192000    287744   7904256       4% /run
tmpfs          tmpfs        8192000         0   8192000       0% /sys/fs/cgroup
/dev/vdb1      ext4       516947968 128974848 361758720      27% /syswin
/dev/vda2      ext4        99614720  95420416         0     100% /
/dev/vdc1      xfs        104857600  20971520  83886080      20% /devdata
/dev/vdd1      ext4        52428800  10485760  41943040      20% /process
/dev/vde1      ext4       209715200  52428800 157286400      25% /syswin/docker
overlay        overlay    516947968 128974848 361758720      27% /syswin/docker/overlay2/abc123/merged
shm            tmpfs          65536         0     65536       0% /syswin/docker/containers/abc123/mounts/shm
/dev/loop0     squashfs      102400    102400         0     100% /snap/core/123
tmpfs          tmpfs        1638400         0   1638400       0% /run/user/0
===SYS===
ecs-afb7-0311131
Linux
3.10.0-1160.118.1.el7.x86_64
x86_64
PRETTY_NAME="CentOS Linux 7 (Core)"
===UPTIME===
45292320.00 100000.00
===DOCKER_SUMMARY===
0
0
122
===END===
`
	m, err := ParseMetricsOutput(sampleOutput)
	if err != nil {
		t.Fatalf("ParseMetricsOutput failed: %v", err)
	}

	wantMounts := []string{"/", "/devdata", "/process", "/syswin", "/syswin/docker"}
	if len(m.Disks) != len(wantMounts) {
		t.Fatalf("expected %d disks (%v), got %d: %+v", len(wantMounts), wantMounts, len(m.Disks), m.Disks)
	}
	for i, want := range wantMounts {
		if m.Disks[i].MountPoint != want {
			t.Fatalf("disk[%d] mountPoint = %q, want %q (all=%+v)", i, m.Disks[i].MountPoint, want, m.Disks)
		}
	}

	// 根分区 Avail=0 必须反映为 100%，而不是 95.8%
	if m.Disks[0].UsagePercent != 100.0 {
		t.Fatalf("root disk with Avail=0 should report 100.0%% usage, got %.2f%%", m.Disks[0].UsagePercent)
	}
	if m.Disks[0].FSType != "ext4" {
		t.Fatalf("expected root disk fsType ext4, got %q", m.Disks[0].FSType)
	}
	// /syswin: 128974848 / (128974848 + 361758720) ≈ 26.28%
	syswin := m.Disks[3]
	if syswin.UsagePercent < 26.0 || syswin.UsagePercent > 26.6 {
		t.Fatalf("unexpected /syswin usagePercent: %.2f%%", syswin.UsagePercent)
	}
}
