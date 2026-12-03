package collector

import (
	"bufio"
	"fmt"
	"strconv"
	"strings"
	"time"

	"monitor-server/internal/config"
	"monitor-server/internal/sshpool"
)

// SystemMetrics 封装主机的基础软硬件资源指标
type SystemMetrics struct {
	Timestamp   time.Time   `json:"timestamp"`
	Hostname    string      `json:"hostname"`
	OS          string      `json:"os"`
	Kernel      string      `json:"kernel"`
	Arch        string      `json:"arch"`
	UptimeSec   int64       `json:"uptimeSec"`
	UptimeStr   string      `json:"uptimeStr"`
	CPU         CPUMetrics  `json:"cpu"`
	Memory      MemMetrics  `json:"memory"`
	Disks        []DiskMount `json:"disks"`
	DockerTotal  int         `json:"dockerTotal"`  // 容器总数
	DockerRun    int         `json:"dockerRun"`    // 运行中容器数
	DockerImages int         `json:"dockerImages"` // 本地镜像总数
}

type CPUMetrics struct {
	UsagePercent float64   `json:"usagePercent"` // 0.0 - 100.0
	Cores        int       `json:"cores"`
	Load1        float64   `json:"load1"`
	Load5        float64   `json:"load5"`
	Load15       float64   `json:"load15"`
}

type MemMetrics struct {
	TotalBytes   uint64  `json:"totalBytes"`
	UsedBytes    uint64  `json:"usedBytes"`
	FreeBytes    uint64  `json:"freeBytes"`
	AvailBytes   uint64  `json:"availBytes"`
	BuffersBytes uint64  `json:"buffersBytes"`
	CachedBytes  uint64  `json:"cachedBytes"`
	UsagePercent float64 `json:"usagePercent"` // 0.0 - 100.0
}

type DiskMount struct {
	Filesystem   string  `json:"filesystem"`
	MountPoint   string  `json:"mountPoint"`
	TotalBytes   uint64  `json:"totalBytes"`
	UsedBytes    uint64  `json:"usedBytes"`
	AvailBytes   uint64  `json:"availBytes"`
	UsagePercent float64 `json:"usagePercent"` // 0.0 - 100.0
}

type Collector struct {
	pool *sshpool.Pool
}

func NewCollector(pool *sshpool.Pool) *Collector {
	return &Collector{pool: pool}
}

// CollectBatchScript 通过单次 SSH 调取获取全部指标，极大减少 VPN/网络往返开销
const CollectBatchScript = `
echo "===LOAD==="
cat /proc/loadavg 2>/dev/null || uptime
echo "===MEM==="
cat /proc/meminfo 2>/dev/null
echo "===CPU1==="
head -n 1 /proc/stat 2>/dev/null
nproc 2>/dev/null || grep -c ^processor /proc/cpuinfo 2>/dev/null || echo 1
sleep 0.3
echo "===CPU2==="
head -n 1 /proc/stat 2>/dev/null
echo "===DF==="
df -kP 2>/dev/null
echo "===SYS==="
hostname 2>/dev/null
uname -s 2>/dev/null
uname -r 2>/dev/null
uname -m 2>/dev/null
grep -m 1 "^PRETTY_NAME=" /etc/os-release 2>/dev/null || echo "PRETTY_NAME=Linux"
echo "===UPTIME==="
cat /proc/uptime 2>/dev/null
echo "===DOCKER_SUMMARY==="
if command -v docker >/dev/null 2>&1; then
  docker ps -q 2>/dev/null | wc -l
  docker ps -aq 2>/dev/null | wc -l
  docker images -q 2>/dev/null | wc -l
else
  echo "0"; echo "0"; echo "0"
fi
echo "===END==="
`

func (c *Collector) Collect(cfg config.ServerConfig) (*SystemMetrics, error) {
	out, err := c.pool.RunCommand(cfg, CollectBatchScript, 10*time.Second)
	if err != nil {
		return nil, fmt.Errorf("采集服务器指标失败: %w", err)
	}

	return ParseMetricsOutput(out)
}

// ParseMetricsOutput 解析 Shell 输出的各个区块
func ParseMetricsOutput(out string) (*SystemMetrics, error) {
	metrics := &SystemMetrics{
		Timestamp: time.Now(),
		Disks:     make([]DiskMount, 0),
	}

	sections := make(map[string][]string)
	var currentSection string

	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "===") && strings.HasSuffix(line, "===") {
			currentSection = strings.Trim(line, "=")
			continue
		}
		if currentSection != "" {
			sections[currentSection] = append(sections[currentSection], line)
		}
	}

	// 1. 解析系统负载 (LOAD)
	if lines, ok := sections["LOAD"]; ok && len(lines) > 0 {
		fields := strings.Fields(lines[0])
		if len(fields) >= 3 {
			metrics.CPU.Load1, _ = strconv.ParseFloat(fields[0], 64)
			metrics.CPU.Load5, _ = strconv.ParseFloat(fields[1], 64)
			metrics.CPU.Load15, _ = strconv.ParseFloat(fields[2], 64)
		}
	}

	// 2. 解析内存 (MEM)
	if lines, ok := sections["MEM"]; ok {
		var memTotal, memFree, memAvail, buffers, cached uint64
		for _, line := range lines {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) != 2 {
				continue
			}
			key := strings.TrimSpace(parts[0])
			valParts := strings.Fields(parts[1])
			if len(valParts) == 0 {
				continue
			}
			kb, _ := strconv.ParseUint(valParts[0], 10, 64)
			bytesVal := kb * 1024

			switch key {
			case "MemTotal":
				memTotal = bytesVal
			case "MemFree":
				memFree = bytesVal
			case "MemAvailable":
				memAvail = bytesVal
			case "Buffers":
				buffers = bytesVal
			case "Cached":
				cached = bytesVal
			}
		}

		metrics.Memory.TotalBytes = memTotal
		metrics.Memory.FreeBytes = memFree
		metrics.Memory.BuffersBytes = buffers
		metrics.Memory.CachedBytes = cached
		if memAvail > 0 {
			metrics.Memory.AvailBytes = memAvail
		} else {
			metrics.Memory.AvailBytes = memFree + buffers + cached
		}

		if memTotal > 0 {
			if memTotal >= metrics.Memory.AvailBytes {
				metrics.Memory.UsedBytes = memTotal - metrics.Memory.AvailBytes
			} else {
				metrics.Memory.UsedBytes = 0
			}
			metrics.Memory.UsagePercent = float64(metrics.Memory.UsedBytes) / float64(memTotal) * 100.0
		}
	}

	// 3. 解析 CPU 使用率与核心数
	var cpu1Total, cpu1Idle, cpu2Total, cpu2Idle uint64
	if lines, ok := sections["CPU1"]; ok && len(lines) > 0 {
		cpu1Total, cpu1Idle = parseStatLine(lines[0])
		if len(lines) > 1 {
			metrics.CPU.Cores, _ = strconv.Atoi(lines[1])
		}
	}
	if metrics.CPU.Cores <= 0 {
		metrics.CPU.Cores = 1
	}
	if lines, ok := sections["CPU2"]; ok && len(lines) > 0 {
		cpu2Total, cpu2Idle = parseStatLine(lines[0])
	}
	if cpu2Total > cpu1Total {
		deltaTotal := float64(cpu2Total - cpu1Total)
		deltaIdle := float64(cpu2Idle - cpu1Idle)
		if deltaTotal > 0 {
			usage := ((deltaTotal - deltaIdle) / deltaTotal) * 100.0
			if usage < 0 {
				usage = 0
			} else if usage > 100 {
				usage = 100
			}
			metrics.CPU.UsagePercent = usage
		}
	}

	// 4. 解析磁盘挂载点 (DF)
	if lines, ok := sections["DF"]; ok && len(lines) > 1 {
		// 跳过第一行表头
		for _, line := range lines[1:] {
			fields := strings.Fields(line)
			if len(fields) >= 6 {
				fs := fields[0]
				mount := fields[5]

				// 严谨过滤所有 docker overlay2、虚拟文件系统与回环设备，只保留真正的物理/数据主分区
				if strings.HasPrefix(fs, "tmpfs") ||
					strings.HasPrefix(fs, "devtmpfs") ||
					strings.HasPrefix(fs, "overlay") ||
					strings.HasPrefix(fs, "shm") ||
					strings.HasPrefix(fs, "/dev/loop") ||
					strings.Contains(mount, "/docker/") ||
					strings.Contains(mount, "/containerd/") ||
					strings.HasPrefix(mount, "/sys") ||
					strings.HasPrefix(mount, "/proc") ||
					strings.HasPrefix(mount, "/dev") {
					continue
				}

				totalKb, _ := strconv.ParseUint(fields[1], 10, 64)
				usedKb, _ := strconv.ParseUint(fields[2], 10, 64)
				availKb, _ := strconv.ParseUint(fields[3], 10, 64)

				totalBytes := totalKb * 1024
				usedBytes := usedKb * 1024
				availBytes := availKb * 1024
				var usagePct float64
				if totalBytes > 0 {
					usagePct = float64(usedBytes) / float64(totalBytes) * 100.0
				}

				metrics.Disks = append(metrics.Disks, DiskMount{
					Filesystem:   fs,
					MountPoint:   mount,
					TotalBytes:   totalBytes,
					UsedBytes:    usedBytes,
					AvailBytes:   availBytes,
					UsagePercent: usagePct,
				})
			}
		}
	}

	// 5. 解析系统与 OS 信息 (SYS)
	if lines, ok := sections["SYS"]; ok && len(lines) >= 4 {
		metrics.Hostname = lines[0]
		metrics.OS = lines[1]
		metrics.Kernel = lines[2]
		metrics.Arch = lines[3]
		if len(lines) >= 5 && strings.HasPrefix(lines[4], "PRETTY_NAME=") {
			osName := strings.TrimPrefix(lines[4], "PRETTY_NAME=")
			metrics.OS = strings.Trim(osName, "\"")
		}
	}

	// 6. 解析 UPTIME
	if lines, ok := sections["UPTIME"]; ok && len(lines) > 0 {
		fields := strings.Fields(lines[0])
		if len(fields) > 0 {
			secFloat, _ := strconv.ParseFloat(fields[0], 64)
			metrics.UptimeSec = int64(secFloat)
			metrics.UptimeStr = formatUptime(metrics.UptimeSec)
		}
	}

	// 7. 解析 Docker 概要
	if lines, ok := sections["DOCKER_SUMMARY"]; ok && len(lines) >= 2 {
		metrics.DockerRun, _ = strconv.Atoi(lines[0])
		metrics.DockerTotal, _ = strconv.Atoi(lines[1])
		if len(lines) >= 3 {
			metrics.DockerImages, _ = strconv.Atoi(lines[2])
		}
	}

	return metrics, nil
}

func parseStatLine(line string) (total uint64, idle uint64) {
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, 0
	}
	for i, f := range fields[1:] {
		val, _ := strconv.ParseUint(f, 10, 64)
		total += val
		if i == 3 { // idle field
			idle = val
		}
	}
	return total, idle
}

func formatUptime(sec int64) string {
	days := sec / 86400
	hours := (sec % 86400) / 3600
	minutes := (sec % 3600) / 60
	if days > 0 {
		return fmt.Sprintf("%d天 %d小时 %d分", days, hours, minutes)
	}
	if hours > 0 {
		return fmt.Sprintf("%d小时 %d分", hours, minutes)
	}
	return fmt.Sprintf("%d分", minutes)
}
