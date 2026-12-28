package collector

import (
	"bufio"
	"fmt"
	"sort"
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

type CPUCoreUsage struct {
	Core          int     `json:"core"`
	Label         string  `json:"label"`
	UsagePercent  float64 `json:"usagePercent"`
	UserPercent   float64 `json:"userPercent"`
	SystemPercent float64 `json:"systemPercent"`
	IowaitPercent float64 `json:"iowaitPercent"`
}

type CPUMetrics struct {
	UsagePercent float64        `json:"usagePercent"` // 0.0 - 100.0
	Cores        int            `json:"cores"`
	Load1        float64        `json:"load1"`
	Load5        float64        `json:"load5"`
	Load15       float64        `json:"load15"`
	PerCore      []CPUCoreUsage `json:"perCore,omitempty"`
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
	FSType       string  `json:"fsType,omitempty"`
	MountPoint   string  `json:"mountPoint"`
	TotalBytes   uint64  `json:"totalBytes"`
	UsedBytes    uint64  `json:"usedBytes"`
	AvailBytes   uint64  `json:"availBytes"`
	UsagePercent float64 `json:"usagePercent"` // 0.0 - 100.0（与 df 口径一致，计入保留块后的实际可用占用率）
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
grep '^cpu' /proc/stat 2>/dev/null
nproc 2>/dev/null || grep -c ^processor /proc/cpuinfo 2>/dev/null || echo 1
sleep 0.3
echo "===CPU2==="
grep '^cpu' /proc/stat 2>/dev/null
echo "===DF==="
df -kPT 2>/dev/null || df -kP 2>/dev/null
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
  docker ps -a --format '{{.State}}' 2>/dev/null | awk '{t++; if($1=="running")r++} END{printf "%d\n%d\n", r+0, t+0}'
  docker images -q 2>/dev/null | wc -l
else
  echo "0"; echo "0"; echo "0"
fi
echo "===END==="
`

func (c *Collector) Collect(cfg config.ServerConfig) (*SystemMetrics, error) {
	return c.CollectWithOptions(cfg, false)
}

func (c *Collector) CollectWithOptions(cfg config.ServerConfig, force bool) (*SystemMetrics, error) {
	key := "metrics|" + sshpool.ServerCachePrefix(cfg)
	val, err := c.pool.DoCoalesced(key, 4*time.Second, force, func() (any, error) {
		out, err := c.pool.RunCommand(cfg, CollectBatchScript, 10*time.Second)
		if err != nil {
			return nil, fmt.Errorf("采集服务器指标失败: %w", err)
		}
		return ParseMetricsOutput(out)
	})
	if err != nil {
		return nil, err
	}
	metrics, _ := val.(*SystemMetrics)
	return metrics, nil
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

	// 3. 解析 CPU 使用率（总计 + 各逻辑核心载荷）与核心数
	agg1, cores1, nprocVal := parseCPUStatLines(sections["CPU1"])
	if nprocVal > 0 {
		metrics.CPU.Cores = nprocVal
	}
	agg2, cores2, _ := parseCPUStatLines(sections["CPU2"])

	if agg2.total > agg1.total {
		deltaTotal := float64(agg2.total - agg1.total)
		deltaIdle := float64(agg2.idle - agg1.idle)
		if deltaTotal > 0 {
			metrics.CPU.UsagePercent = clampPercent(((deltaTotal - deltaIdle) / deltaTotal) * 100.0)
		}
	}

	if len(cores1) > 0 && len(cores2) > 0 {
		coreIDs := make([]int, 0, len(cores1))
		for id := range cores1 {
			if _, ok := cores2[id]; ok {
				coreIDs = append(coreIDs, id)
			}
		}
		sort.Ints(coreIDs)
		perCore := make([]CPUCoreUsage, 0, len(coreIDs))
		for _, id := range coreIDs {
			s1 := cores1[id]
			s2 := cores2[id]
			var usagePct, userPct, sysPct, iowaitPct float64
			if s2.total > s1.total {
				dTotal := float64(s2.total - s1.total)
				dIdle := float64(s2.idle - s1.idle)
				dUser := float64(s2.user - s1.user)
				dSys := float64(s2.sys - s1.sys)
				dIo := float64(s2.iowait - s1.iowait)
				usagePct = clampPercent(((dTotal - dIdle) / dTotal) * 100.0)
				userPct = clampPercent((dUser / dTotal) * 100.0)
				sysPct = clampPercent((dSys / dTotal) * 100.0)
				iowaitPct = clampPercent((dIo / dTotal) * 100.0)
			}
			perCore = append(perCore, CPUCoreUsage{
				Core:          id,
				Label:         fmt.Sprintf("CPU %d", id),
				UsagePercent:  usagePct,
				UserPercent:   userPct,
				SystemPercent: sysPct,
				IowaitPercent: iowaitPct,
			})
		}
		metrics.CPU.PerCore = perCore
	}

	if metrics.CPU.Cores <= 0 {
		if len(metrics.CPU.PerCore) > 0 {
			metrics.CPU.Cores = len(metrics.CPU.PerCore)
		} else {
			metrics.CPU.Cores = 1
		}
	}

	// 4. 解析磁盘挂载点 (DF，同时兼容 df -kPT 的 7 列格式与 df -kP 的 6 列格式)
	if lines, ok := sections["DF"]; ok && len(lines) > 1 {
		headerFields := strings.Fields(lines[0])
		hasTypeCol := len(headerFields) >= 2 && strings.EqualFold(headerFields[1], "Type")
		seenMount := make(map[string]struct{})

		for _, line := range lines[1:] {
			fields := strings.Fields(line)
			var (
				fs      string
				fsType  string
				totalKb uint64
				usedKb  uint64
				availKb uint64
				mount   string
			)
			if hasTypeCol {
				if len(fields) < 7 {
					continue
				}
				fs = fields[0]
				fsType = strings.ToLower(fields[1])
				totalKb, _ = strconv.ParseUint(fields[2], 10, 64)
				usedKb, _ = strconv.ParseUint(fields[3], 10, 64)
				availKb, _ = strconv.ParseUint(fields[4], 10, 64)
				mount = strings.Join(fields[6:], " ")
			} else {
				if len(fields) < 6 {
					continue
				}
				fs = fields[0]
				totalKb, _ = strconv.ParseUint(fields[1], 10, 64)
				usedKb, _ = strconv.ParseUint(fields[2], 10, 64)
				availKb, _ = strconv.ParseUint(fields[3], 10, 64)
				mount = strings.Join(fields[5:], " ")
			}

			if totalKb == 0 || shouldIgnoreDiskMount(fs, fsType, mount) {
				continue
			}
			if _, dup := seenMount[mount]; dup {
				continue
			}
			seenMount[mount] = struct{}{}

			totalBytes := totalKb * 1024
			usedBytes := usedKb * 1024
			availBytes := availKb * 1024
			var usagePct float64
			// 与 Linux df 口径保持一致：ext4 默认预留 5% 给 root，
			// 按 used/(used+avail) 计算可真实反映当前可写空间是否耗尽（避免 Avail=0 却仅显示 95%）。
			if usable := usedBytes + availBytes; usable > 0 {
				usagePct = clampPercent(float64(usedBytes) / float64(usable) * 100.0)
			} else if totalBytes > 0 {
				usagePct = clampPercent(float64(usedBytes) / float64(totalBytes) * 100.0)
			}

			metrics.Disks = append(metrics.Disks, DiskMount{
				Filesystem:   fs,
				FSType:       fsType,
				MountPoint:   mount,
				TotalBytes:   totalBytes,
				UsedBytes:    usedBytes,
				AvailBytes:   availBytes,
				UsagePercent: usagePct,
			})
		}

		// 稳定排序：根分区 / 排首位，其余物理/数据分区按挂载点字典序排列
		sort.Slice(metrics.Disks, func(i, j int) bool {
			mi, mj := metrics.Disks[i].MountPoint, metrics.Disks[j].MountPoint
			if mi == "/" && mj != "/" {
				return true
			}
			if mj == "/" && mi != "/" {
				return false
			}
			return mi < mj
		})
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

type cpuStatSample struct {
	total  uint64
	idle   uint64
	user   uint64
	sys    uint64
	iowait uint64
}

func clampPercent(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func parseCPUStatFields(fields []string) cpuStatSample {
	var s cpuStatSample
	for i, f := range fields[1:] {
		val, _ := strconv.ParseUint(f, 10, 64)
		s.total += val
		switch i {
		case 0, 1: // user, nice
			s.user += val
		case 2, 5, 6, 7: // system, irq, softirq, steal
			s.sys += val
		case 3: // idle
			s.idle = val
		case 4: // iowait
			s.iowait = val
		}
	}
	return s
}

func parseCPUStatLines(lines []string) (agg cpuStatSample, cores map[int]cpuStatSample, nproc int) {
	cores = make(map[int]cpuStatSample)
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if len(fields) == 1 {
			if n, err := strconv.Atoi(fields[0]); err == nil && n > 0 {
				nproc = n
			}
			continue
		}
		if len(fields) < 5 {
			continue
		}
		if fields[0] == "cpu" {
			agg = parseCPUStatFields(fields)
			continue
		}
		if strings.HasPrefix(fields[0], "cpu") {
			suffix := strings.TrimPrefix(fields[0], "cpu")
			if coreID, err := strconv.Atoi(suffix); err == nil && coreID >= 0 {
				cores[coreID] = parseCPUStatFields(fields)
			}
		}
	}
	return agg, cores, nproc
}

func parseStatLine(line string) (total uint64, idle uint64) {
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, 0
	}
	s := parseCPUStatFields(fields)
	return s.total, s.idle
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

var ignoredFSTypes = map[string]struct{}{
	"tmpfs":           {},
	"devtmpfs":        {},
	"overlay":         {},
	"overlayfs":       {},
	"squashfs":        {},
	"proc":            {},
	"sysfs":           {},
	"cgroup":          {},
	"cgroup2":         {},
	"pstore":          {},
	"bpf":             {},
	"tracefs":         {},
	"debugfs":         {},
	"securityfs":      {},
	"configfs":        {},
	"fusectl":         {},
	"hugetlbfs":       {},
	"mqueue":          {},
	"devpts":          {},
	"autofs":          {},
	"efivarfs":        {},
	"nsfs":            {},
	"rpc_pipefs":      {},
	"ramfs":           {},
	"iso9660":         {},
	"udf":             {},
	"binfmt_misc":     {},
	"selinuxfs":       {},
	"fuse.lxcfs":      {},
	"fuse.gvfsd-fuse": {},
	"fuse.portal":     {},
	"fuse.snapfuse":   {},
}

func hasPathPrefix(mount, prefix string) bool {
	return mount == prefix || strings.HasPrefix(mount, prefix+"/")
}

func shouldIgnoreDiskMount(fs, fsType, mount string) bool {
	if mount == "" {
		return true
	}

	fsLower := strings.ToLower(strings.TrimSpace(fs))
	typeLower := strings.ToLower(strings.TrimSpace(fsType))

	if typeLower != "" {
		if _, ignored := ignoredFSTypes[typeLower]; ignored {
			return true
		}
	}

	if fsLower == "none" ||
		fsLower == "udev" ||
		fsLower == "sunrpc" ||
		fsLower == "systemd-1" ||
		fsLower == "nsfs" ||
		fsLower == "efivarfs" ||
		strings.HasPrefix(fsLower, "tmpfs") ||
		strings.HasPrefix(fsLower, "devtmpfs") ||
		strings.HasPrefix(fsLower, "overlay") ||
		strings.HasPrefix(fsLower, "shm") ||
		strings.HasPrefix(fsLower, "cgroup") ||
		strings.HasPrefix(fsLower, "/dev/loop") {
		return true
	}

	// 严格按目录边界过滤系统虚拟挂载点，避免误杀 /syswin、/devdata、/process 等真实数据盘
	if hasPathPrefix(mount, "/sys") ||
		hasPathPrefix(mount, "/proc") ||
		hasPathPrefix(mount, "/dev") ||
		hasPathPrefix(mount, "/run") ||
		hasPathPrefix(mount, "/snap") {
		return true
	}

	// 仅过滤容器运行时内部子挂载，保留单独挂载在 /var/lib/docker 或 /syswin/docker 的物理块设备数据盘
	if strings.Contains(mount, "/docker/overlay") ||
		strings.Contains(mount, "/docker/containers/") ||
		strings.Contains(mount, "/docker/plugins/") ||
		strings.Contains(mount, "/docker/buildkit/") ||
		strings.Contains(mount, "/docker/netns/") ||
		strings.Contains(mount, "/docker/shm") ||
		strings.Contains(mount, "/docker/image/") ||
		strings.Contains(mount, "/docker/volumes/") ||
		strings.Contains(mount, "/containerd/io.containerd.") ||
		strings.Contains(mount, "/kubelet/pods/") {
		return true
	}

	isPhysicalOrNetworkFS := strings.HasPrefix(fs, "/dev/") || strings.Contains(fs, ":") || strings.HasPrefix(fs, "//")
	if !isPhysicalOrNetworkFS && (strings.Contains(mount, "/docker/") || strings.Contains(mount, "/containerd/")) {
		return true
	}

	return false
}
