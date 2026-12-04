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
