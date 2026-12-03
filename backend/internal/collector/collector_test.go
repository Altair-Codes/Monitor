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
