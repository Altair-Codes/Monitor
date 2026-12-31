package docker

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"monitor-server/internal/config"
	"monitor-server/internal/sshpool"
)

// SmartPruneKeepReason 镜像被保留的保护原因
type SmartPruneKeepReason string

const (
	KeepReasonInUse           SmartPruneKeepReason = "in_use"
	KeepReasonRollback        SmartPruneKeepReason = "rollback"
	KeepReasonLatestBuild     SmartPruneKeepReason = "latest_build"
	KeepReasonWithinRetention SmartPruneKeepReason = "within_retention"
	KeepReasonSharedID        SmartPruneKeepReason = "shared_id"
	KeepReasonUnknownTime     SmartPruneKeepReason = "unknown_time"
)

// SmartPruneOptions 智能清理策略参数
type SmartPruneOptions struct {
	RetentionDays        int      `json:"retentionDays"`
	KeepUnusedRepoLatest *bool    `json:"keepUnusedRepoLatest"`
	TZOffsetMinutes      *int     `json:"tzOffsetMinutes"`
	Targets              []string `json:"targets,omitempty"`
	PruneBuildCache      bool     `json:"pruneBuildCache,omitempty"`
}

// DockerStorageSummary 宿主机 Docker 真实磁盘占用与数据分区概览（源自 docker system df 与 docker info）
type DockerStorageSummary struct {
	RootDir                    string  `json:"rootDir,omitempty"`
	MountPoint                 string  `json:"mountPoint,omitempty"`
	MountTotalBytes            int64   `json:"mountTotalBytes,omitempty"`
	MountUsedBytes             int64   `json:"mountUsedBytes,omitempty"`
	MountAvailBytes            int64   `json:"mountAvailBytes,omitempty"`
	MountUsagePercent          float64 `json:"mountUsagePercent,omitempty"`
	ImagesTotalCount           int     `json:"imagesTotalCount,omitempty"`
	ImagesActiveCount          int     `json:"imagesActiveCount,omitempty"`
	ImagesSizeBytes            int64   `json:"imagesSizeBytes,omitempty"`
	ImagesSize                 string  `json:"imagesSize,omitempty"`
	ImagesReclaimableBytes     int64   `json:"imagesReclaimableBytes,omitempty"`
	ImagesReclaimable          string  `json:"imagesReclaimable,omitempty"`
	BuildCacheCount            int     `json:"buildCacheCount,omitempty"`
	BuildCacheActiveCount      int     `json:"buildCacheActiveCount,omitempty"`
	BuildCacheSizeBytes        int64   `json:"buildCacheSizeBytes,omitempty"`
	BuildCacheSize             string  `json:"buildCacheSize,omitempty"`
	BuildCacheReclaimableBytes int64   `json:"buildCacheReclaimableBytes,omitempty"`
	BuildCacheReclaimable      string  `json:"buildCacheReclaimable,omitempty"`
	HasSystemDF                bool    `json:"hasSystemDf,omitempty"`
	SystemDFTimedOut           bool    `json:"systemDfTimedOut,omitempty"`
}

// SmartPruneImageItem 镜像清理/保留明细项
type SmartPruneImageItem struct {
	ID              string               `json:"id"`
	FullID          string               `json:"fullId"`
	Repository      string               `json:"repository"`
	Tag             string               `json:"tag"`
	DeleteRef       string               `json:"deleteRef"`
	Size            string               `json:"size"`
	SizeBytes       int64                `json:"sizeBytes"`
	CreatedAt       string               `json:"createdAt"`
	CreatedSince    string               `json:"createdSince"`
	UsedBy          []string             `json:"usedBy,omitempty"`
	Reason          SmartPruneKeepReason `json:"reason,omitempty"`
	ReasonLabel     string               `json:"reasonLabel,omitempty"`
	WithinRetention bool                 `json:"withinRetention"`
	IsRollback      bool                 `json:"isRollback"`
}

// SmartPrunePlan 智能清理预览规划
type SmartPrunePlan struct {
	RetentionDays              int                   `json:"retentionDays"`
	KeepUnusedRepoLatest       bool                  `json:"keepUnusedRepoLatest"`
	CutoffAt                   string                `json:"cutoffAt"`
	CutoffDisplay              string                `json:"cutoffDisplay"`
	TotalImages                int                   `json:"totalImages"`
	DeleteCount                int                   `json:"deleteCount"`
	KeepCount                  int                   `json:"keepCount"`
	InUseCount                 int                   `json:"inUseCount"`
	WithinRetentionCount       int                   `json:"withinRetentionCount"`
	RollbackProtectedCount     int                   `json:"rollbackProtectedCount"`
	EstimatedReclaimableBytes  int64                 `json:"estimatedReclaimableBytes"`
	EstimatedReclaimable       string                `json:"estimatedReclaimable"`
	VirtualReclaimableBytes    int64                 `json:"virtualReclaimableBytes,omitempty"`
	VirtualReclaimable         string                `json:"virtualReclaimable,omitempty"`
	UniqueReclaimableBytes     int64                 `json:"uniqueReclaimableBytes,omitempty"`
	UniqueReclaimable          string                `json:"uniqueReclaimable,omitempty"`
	EstimatedReclaimableCapped bool                  `json:"estimatedReclaimableCapped,omitempty"`
	EstimatedReclaimableNote   string                `json:"estimatedReclaimableNote,omitempty"`
	DockerStorage              *DockerStorageSummary `json:"dockerStorage,omitempty"`
	ToDelete                   []SmartPruneImageItem `json:"toDelete"`
	ToKeep                     []SmartPruneImageItem `json:"toKeep"`
}

// SmartPruneExecItem 单个镜像删除执行结果
type SmartPruneExecItem struct {
	DeleteRef  string `json:"deleteRef"`
	ShortID    string `json:"shortId"`
	Repository string `json:"repository"`
	Tag        string `json:"tag"`
	Size       string `json:"size"`
	Success    bool   `json:"success"`
	Output     string `json:"output,omitempty"`
	Error      string `json:"error,omitempty"`
}

// SmartPruneResult 批量智能清理执行结果
type SmartPruneResult struct {
	Plan                     *SmartPrunePlan       `json:"plan"`
	Attempted                int                   `json:"attempted"`
	DeletedCount             int                   `json:"deletedCount"`
	FailedCount              int                   `json:"failedCount"`
	EstimatedReclaimable     string                `json:"estimatedReclaimable"`
	ActualReclaimedBytes     int64                 `json:"actualReclaimedBytes,omitempty"`
	ActualReclaimed          string                `json:"actualReclaimed,omitempty"`
	HasActualReclaimed       bool                  `json:"hasActualReclaimed,omitempty"`
	BuildCachePruned         bool                  `json:"buildCachePruned,omitempty"`
	BuildCacheReclaimedBytes int64                 `json:"buildCacheReclaimedBytes,omitempty"`
	BuildCacheReclaimed      string                `json:"buildCacheReclaimed,omitempty"`
	BuildCacheOutput         string                `json:"buildCacheOutput,omitempty"`
	BuildCacheError          string                `json:"buildCacheError,omitempty"`
	DockerStorageAfter       *DockerStorageSummary `json:"dockerStorageAfter,omitempty"`
	Items                    []SmartPruneExecItem  `json:"items"`
	Output                   string                `json:"output"`
}

// ErrInvalidSmartPruneOption 智能清理参数校验失败
var ErrInvalidSmartPruneOption = errors.New("invalid smart prune options")

func validateSmartPruneOptions(opts SmartPruneOptions) (retentionDays int, keepUnusedRepoLatest bool, err error) {
	retentionDays = opts.RetentionDays
	if retentionDays == 0 {
		retentionDays = 7
	}
	if retentionDays < 1 || retentionDays > 3650 {
		return 0, false, fmt.Errorf("%w: 保留天数必须在 1 到 3650 之间", ErrInvalidSmartPruneOption)
	}

	keepUnusedRepoLatest = true
	if opts.KeepUnusedRepoLatest != nil {
		keepUnusedRepoLatest = *opts.KeepUnusedRepoLatest
	}

	if opts.TZOffsetMinutes != nil {
		if *opts.TZOffsetMinutes < -720 || *opts.TZOffsetMinutes > 840 {
			return 0, false, fmt.Errorf("%w: 时区偏移量超出有效范围 (-720 ~ +840 分钟)", ErrInvalidSmartPruneOption)
		}
	}

	return retentionDays, keepUnusedRepoLatest, nil
}

// parseDockerCreatedAt 解析 Docker images 输出的 CreatedAt 字符串
func parseDockerCreatedAt(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}

	fields := strings.Fields(s)
	if len(fields) >= 3 {
		// 截取 YYYY-MM-DD HH:MM:SS ±HHMM，避开 Go 对 "+08" 等非标准时区缩写解析失败
		prefix := strings.Join(fields[:3], " ")
		if t, err := time.Parse("2006-01-02 15:04:05 -0700", prefix); err == nil {
			return t, true
		}
		if t, err := time.Parse("2006-01-02 15:04:05.999999999 -0700", prefix); err == nil {
			return t, true
		}
	}

	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05 -0700 MST",
		"2006-01-02 15:04:05.999999999 -0700 MST",
		"2006-01-02 15:04:05",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}

	return time.Time{}, false
}

// parseDockerSizeBytes 将 Docker 镜像大小字符串转换为字节数（兼容 "33.65GB (100%)" 等带括号格式）
func parseDockerSizeBytes(raw string) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	if idx := strings.IndexByte(s, '('); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	if fields := strings.Fields(s); len(fields) > 0 {
		// 兼容 "1.5 GB"（数字与单位间有空格）和 "1.5GB"
		if len(fields) >= 2 && isUnitToken(fields[1]) {
			s = fields[0] + fields[1]
		} else {
			s = fields[0]
		}
	}

	splitIdx := -1
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= '0' && c <= '9') || c == '.' {
			continue
		}
		splitIdx = i
		break
	}
	if splitIdx <= 0 {
		return 0
	}

	val, err := strconv.ParseFloat(strings.TrimSpace(s[:splitIdx]), 64)
	if err != nil || val < 0 {
		return 0
	}

	unit := strings.ToUpper(strings.TrimSpace(s[splitIdx:]))
	var mult float64
	switch unit {
	case "B":
		mult = 1
	case "KB":
		mult = 1e3
	case "KIB":
		mult = 1024
	case "MB":
		mult = 1e6
	case "MIB":
		mult = 1024 * 1024
	case "GB":
		mult = 1e9
	case "GIB":
		mult = 1024 * 1024 * 1024
	case "TB":
		mult = 1e12
	case "TIB":
		mult = 1024 * 1024 * 1024 * 1024
	default:
		return 0
	}
	return int64(val * mult)
}

func isUnitToken(tok string) bool {
	switch strings.ToUpper(strings.TrimSpace(tok)) {
	case "B", "KB", "KIB", "MB", "MIB", "GB", "GIB", "TB", "TIB":
		return true
	default:
		return false
	}
}

func formatBytesHuman(b int64) string {
	if b <= 0 {
		return "0 B"
	}
	const unit = 1000.0
	f := float64(b)
	switch {
	case f >= unit*unit*unit*unit:
		return fmt.Sprintf("%.2f TB", f/(unit*unit*unit*unit))
	case f >= unit*unit*unit:
		return fmt.Sprintf("%.2f GB", f/(unit*unit*unit))
	case f >= unit*unit:
		return fmt.Sprintf("%.2f MB", f/(unit*unit))
	case f >= unit:
		return fmt.Sprintf("%.2f KB", f/unit)
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func normalizeImageID(id string) (fullID, shortID string) {
	trimmed := strings.ToLower(strings.TrimSpace(id))
	if trimmed == "" {
		return "", ""
	}
	hexPart := strings.TrimPrefix(trimmed, "sha256:")
	if strings.HasPrefix(trimmed, "sha256:") {
		fullID = trimmed
	} else {
		fullID = "sha256:" + hexPart
	}
	shortID = hexPart
	if len(shortID) > 12 {
		shortID = shortID[:12]
	}
	return fullID, shortID
}

func hasValidRepoAndTag(repo, tag string) bool {
	r := strings.TrimSpace(repo)
	t := strings.TrimSpace(tag)
	return r != "" && r != "<none>" && t != "" && t != "<none>"
}

var multiSpaceSplitRe = regexp.MustCompile(`\s{2,}`)

type rawDockerDFRow struct {
	Type        string `json:"Type"`
	TotalCount  string `json:"TotalCount"`
	Active      string `json:"Active"`
	Size        string `json:"Size"`
	Reclaimable string `json:"Reclaimable"`
}

type smartPruneSnapshotExtra struct {
	Storage             *DockerStorageSummary
	UniqueSizeByShortID map[string]int64
}

func parseDockerStorageSections(dfLines, dfVLines, rootLines []string) smartPruneSnapshotExtra {
	extra := smartPruneSnapshotExtra{
		UniqueSizeByShortID: make(map[string]int64),
	}
	summary := &DockerStorageSummary{}
	hasAny := false

	// 1. 解析 docker system df（兼容 JSON 行、纯文本表格及超时降级标记）
	for _, rawLine := range dfLines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if line == "===DOCKER_DF_TIMEOUT===" {
			summary.SystemDFTimedOut = true
			hasAny = true
			continue
		}
		if strings.HasPrefix(line, "{") {
			var row rawDockerDFRow
			if err := json.Unmarshal([]byte(line), &row); err == nil {
				if applyDockerDFRow(summary, row) {
					summary.HasSystemDF = true
					hasAny = true
				}
			}
			continue
		}
		upper := strings.ToUpper(line)
		if strings.HasPrefix(upper, "TYPE") && strings.Contains(upper, "RECLAIMABLE") {
			continue
		}
		cols := multiSpaceSplitRe.Split(line, -1)
		if len(cols) >= 5 {
			row := rawDockerDFRow{
				Type:        strings.TrimSpace(cols[0]),
				TotalCount:  strings.TrimSpace(cols[1]),
				Active:      strings.TrimSpace(cols[2]),
				Size:        strings.TrimSpace(cols[3]),
				Reclaimable: strings.TrimSpace(cols[4]),
			}
			if applyDockerDFRow(summary, row) {
				summary.HasSystemDF = true
				hasAny = true
			}
		}
	}

	// 2. 解析 docker system df -v 的 Images space usage 表格，提取每个镜像 ID 的 UNIQUE SIZE
	imgIDCol := -1
	uniqueCol := -1
	for _, rawLine := range dfVLines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}
		cols := multiSpaceSplitRe.Split(trimmed, -1)
		if imgIDCol < 0 {
			for i, col := range cols {
				c := strings.ToUpper(strings.TrimSpace(col))
				if c == "IMAGE ID" {
					imgIDCol = i
				} else if c == "UNIQUE SIZE" {
					uniqueCol = i
				}
			}
			continue
		}
		if imgIDCol >= 0 && uniqueCol >= 0 && len(cols) > imgIDCol && len(cols) > uniqueCol {
			_, shortID := normalizeImageID(cols[imgIDCol])
			if shortID == "" {
				continue
			}
			uniqBytes := parseDockerSizeBytes(cols[uniqueCol])
			if prev, exists := extra.UniqueSizeByShortID[shortID]; !exists || uniqBytes > prev {
				extra.UniqueSizeByShortID[shortID] = uniqBytes
			}
		}
	}

	// 3. 解析 Docker Root Dir 及其所在物理分区
	for _, rawLine := range rootLines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "ROOT=") {
			rootDir := strings.TrimSpace(strings.TrimPrefix(line, "ROOT="))
			if rootDir != "" {
				summary.RootDir = rootDir
				hasAny = true
			}
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 6 && !strings.EqualFold(fields[0], "Filesystem") {
			totalKb, err1 := strconv.ParseInt(fields[1], 10, 64)
			usedKb, err2 := strconv.ParseInt(fields[2], 10, 64)
			availKb, err3 := strconv.ParseInt(fields[3], 10, 64)
			if err1 == nil && err2 == nil && err3 == nil && totalKb > 0 {
				summary.MountPoint = strings.Join(fields[5:], " ")
				summary.MountTotalBytes = totalKb * 1024
				summary.MountUsedBytes = usedKb * 1024
				summary.MountAvailBytes = availKb * 1024
				if usable := summary.MountUsedBytes + summary.MountAvailBytes; usable > 0 {
					summary.MountUsagePercent = float64(summary.MountUsedBytes) / float64(usable) * 100.0
				} else {
					summary.MountUsagePercent = float64(summary.MountUsedBytes) / float64(summary.MountTotalBytes) * 100.0
				}
				if summary.MountUsagePercent > 100 {
					summary.MountUsagePercent = 100
				}
				hasAny = true
			}
		}
	}

	if hasAny {
		extra.Storage = summary
	}
	return extra
}

func applyDockerDFRow(summary *DockerStorageSummary, row rawDockerDFRow) bool {
	kind := strings.ToLower(strings.TrimSpace(row.Type))
	totalCnt, _ := strconv.Atoi(strings.TrimSpace(row.TotalCount))
	activeCnt, _ := strconv.Atoi(strings.TrimSpace(row.Active))
	sizeBytes := parseDockerSizeBytes(row.Size)
	reclaimBytes := parseDockerSizeBytes(row.Reclaimable)

	switch kind {
	case "images":
		summary.ImagesTotalCount = totalCnt
		summary.ImagesActiveCount = activeCnt
		summary.ImagesSizeBytes = sizeBytes
		summary.ImagesSize = formatBytesHuman(sizeBytes)
		summary.ImagesReclaimableBytes = reclaimBytes
		summary.ImagesReclaimable = formatBytesHuman(reclaimBytes)
		return true
	case "build cache":
		summary.BuildCacheCount = totalCnt
		summary.BuildCacheActiveCount = activeCnt
		summary.BuildCacheSizeBytes = sizeBytes
		summary.BuildCacheSize = formatBytesHuman(sizeBytes)
		summary.BuildCacheReclaimableBytes = reclaimBytes
		summary.BuildCacheReclaimable = formatBytesHuman(reclaimBytes)
		return true
	default:
		return false
	}
}

func parseSmartPruneSnapshotFull(out string) ([]ImageInfo, map[string][]string, smartPruneSnapshotExtra) {
	images := make([]ImageInfo, 0)
	usedMap := make(map[string]map[string]struct{})
	var dfLines, dfVLines, rootLines []string
	section := ""

	scanner := bufio.NewScanner(strings.NewReader(out))
	// 放宽单行缓冲以防极长仓库或标签截断
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		rawLine := scanner.Text()
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		switch line {
		case "===IMAGES===":
			section = "images"
			continue
		case "===CONTAINERS===":
			section = "containers"
			continue
		case "===DOCKER_DF===":
			section = "docker_df"
			continue
		case "===DOCKER_DF_V===":
			section = "docker_df_v"
			continue
		case "===DOCKER_ROOT===":
			section = "docker_root"
			continue
		}

		switch section {
		case "images":
			if strings.HasPrefix(line, "{") {
				var raw RawImage
				if err := json.Unmarshal([]byte(line), &raw); err == nil {
					images = append(images, ImageInfo{
						ID:           raw.ID,
						Repository:   raw.Repository,
						Tag:          raw.Tag,
						CreatedSince: raw.CreatedSince,
						CreatedAt:    raw.CreatedAt,
						Size:         raw.Size,
					})
				}
			}
		case "containers":
			parts := strings.SplitN(line, "|", 3)
			if len(parts) < 2 {
				continue
			}
			cName := strings.TrimPrefix(strings.TrimSpace(parts[0]), "/")
			fullImgID, _ := normalizeImageID(parts[1])
			cStatus := ""
			if len(parts) >= 3 {
				cStatus = strings.TrimSpace(parts[2])
			}
			if fullImgID == "" || cName == "" {
				continue
			}
			label := cName
			if cStatus != "" {
				label = fmt.Sprintf("%s (%s)", cName, cStatus)
			}
			if usedMap[fullImgID] == nil {
				usedMap[fullImgID] = make(map[string]struct{})
			}
			usedMap[fullImgID][label] = struct{}{}
		case "docker_df":
			dfLines = append(dfLines, rawLine)
		case "docker_df_v":
			dfVLines = append(dfVLines, rawLine)
		case "docker_root":
			rootLines = append(rootLines, rawLine)
		}
	}

	usedByFullID := make(map[string][]string, len(usedMap))
	for fullID, set := range usedMap {
		list := make([]string, 0, len(set))
		for label := range set {
			list = append(list, label)
		}
		sort.Strings(list)
		usedByFullID[fullID] = list
	}
	extra := parseDockerStorageSections(dfLines, dfVLines, rootLines)
	return images, usedByFullID, extra
}

func parseSmartPruneSnapshot(out string) ([]ImageInfo, map[string][]string) {
	images, usedByFullID, _ := parseSmartPruneSnapshotFull(out)
	return images, usedByFullID
}

func buildDockerRootScript() string {
	return `echo "===DOCKER_ROOT==="
DOCKER_ROOT=$(docker info --format '{{.DockerRootDir}}' 2>/dev/null || true)
echo "ROOT=$DOCKER_ROOT"
if [ -n "$DOCKER_ROOT" ]; then
  df -kP "$DOCKER_ROOT" 2>/dev/null | tail -n 1 || true
fi`
}

func buildBoundedDockerDFScript(timeoutSec int) string {
	if timeoutSec <= 0 {
		timeoutSec = 6
	}
	return fmt.Sprintf(`echo "===DOCKER_DF==="
if command -v timeout >/dev/null 2>&1; then
  DF_OUT=$(timeout %d docker system df --format '{{json .}}' 2>/dev/null)
  DF_RC=$?
  if [ "$DF_RC" -eq 124 ] || [ "$DF_RC" -eq 137 ]; then
    echo "===DOCKER_DF_TIMEOUT==="
  elif [ "$DF_RC" -eq 0 ] && [ -n "$DF_OUT" ]; then
    printf '%%s\n' "$DF_OUT"
  else
    DF_OUT2=$(timeout %d docker system df 2>/dev/null)
    DF_RC2=$?
    if [ "$DF_RC2" -eq 124 ] || [ "$DF_RC2" -eq 137 ]; then
      echo "===DOCKER_DF_TIMEOUT==="
    elif [ -n "$DF_OUT2" ]; then
      printf '%%s\n' "$DF_OUT2"
    fi
  fi
else
  docker system df --format '{{json .}}' 2>/dev/null || docker system df 2>/dev/null || true
fi`, timeoutSec, timeoutSec)
}

func (dm *DockerManager) fetchSmartPruneSnapshot(cfg config.ServerConfig) ([]ImageInfo, map[string][]string, smartPruneSnapshotExtra, error) {
	// 核心优化：
	// 1. 先采集极快的 IMAGES / CONTAINERS / DOCKER_ROOT（通常 < 1s）；
	// 2. 移除极其耗时的重复 `docker system df -v`，仅执行单次 `docker system df` 并加 6s 独立 timeout 隔离；
	// 3. 大容器量生产机若 `docker system df` 超过 6s 自动熔断跳过，绝不阻塞旧镜像安全扫描。
	cmd := "command -v docker >/dev/null 2>&1 || exit 127\n" +
		"echo \"===IMAGES===\"\n" +
		"docker images --no-trunc --format '{{json .}}' 2>/dev/null || docker images --no-trunc --format '{\"ID\":\"{{.ID}}\",\"Repository\":\"{{.Repository}}\",\"Tag\":\"{{.Tag}}\",\"CreatedSince\":\"{{.CreatedSince}}\",\"CreatedAt\":\"{{.CreatedAt}}\",\"Size\":\"{{.Size}}\"}'\n" +
		"echo \"===CONTAINERS===\"\n" +
		"CIDS=$(docker ps -aq --no-trunc 2>/dev/null)\n" +
		"if [ -n \"$CIDS\" ]; then\n" +
		"  printf '%s\\n' \"$CIDS\" | xargs docker inspect --format '{{.Name}}|{{.Image}}|{{.State.Status}}' 2>/dev/null || true\n" +
		"fi\n" +
		buildDockerRootScript() + "\n" +
		buildBoundedDockerDFScript(6)

	out, err := dm.pool.RunCommand(cfg, cmd, 45*time.Second)
	if err != nil {
		if isDockerNotInstalledError(err) {
			return nil, nil, smartPruneSnapshotExtra{}, ErrDockerNotInstalled
		}
		return nil, nil, smartPruneSnapshotExtra{}, fmt.Errorf("采集宿主机镜像与容器快照失败: %w", err)
	}
	images, usedByFullID, extra := parseSmartPruneSnapshotFull(out)
	return images, usedByFullID, extra, nil
}

func (dm *DockerManager) fetchDockerStorageSummary(cfg config.ServerConfig, includeSystemDF bool) *DockerStorageSummary {
	cmd := buildDockerRootScript()
	if includeSystemDF {
		cmd += "\n" + buildBoundedDockerDFScript(6)
	}
	out, err := dm.pool.RunCommand(cfg, cmd, 20*time.Second)
	if err != nil {
		return nil
	}
	_, _, extra := parseSmartPruneSnapshotFull(out)
	return extra.Storage
}

type evalImageRow struct {
	Item            SmartPruneImageItem
	CreatedTime     time.Time
	HasValidTime    bool
	HasValidTag     bool
	InUse           bool
	WithinRetention bool
}

type repoBuildGroup struct {
	FullID       string
	CreatedTime  time.Time
	HasValidTime bool
	HasValidTag  bool
	InUse        bool
}

func reasonPriority(r SmartPruneKeepReason) int {
	switch r {
	case KeepReasonInUse:
		return 6
	case KeepReasonRollback:
		return 5
	case KeepReasonLatestBuild:
		return 4
	case KeepReasonWithinRetention:
		return 3
	case KeepReasonUnknownTime:
		return 2
	case KeepReasonSharedID:
		return 1
	default:
		return 0
	}
}

func formatKeepReasonLabel(reason SmartPruneKeepReason, withinRetention bool) string {
	switch reason {
	case KeepReasonInUse:
		return "使用中"
	case KeepReasonRollback:
		if withinRetention {
			return "上一版本 · 可还原（一周内）"
		}
		return "上一版本 · 可还原"
	case KeepReasonLatestBuild:
		if withinRetention {
			return "仓库最近构建 · 可还原（一周内）"
		}
		return "仓库最近构建 · 可还原"
	case KeepReasonWithinRetention:
		return "一周内镜像"
	case KeepReasonUnknownTime:
		return "创建时间未知 · 安全跳过"
	case KeepReasonSharedID:
		return "同镜像 ID 共享保护"
	default:
		return "受保护保留"
	}
}

func buildSmartPrunePlan(images []ImageInfo, usedByFullID map[string][]string, now time.Time, opts SmartPruneOptions) (*SmartPrunePlan, error) {
	retentionDays, keepUnusedRepoLatest, err := validateSmartPruneOptions(opts)
	if err != nil {
		return nil, err
	}

	loc := now.Location()
	if opts.TZOffsetMinutes != nil {
		loc = time.FixedZone("Client", *opts.TZOffsetMinutes*60)
	}
	nowLoc := now.In(loc)
	startOfToday := time.Date(nowLoc.Year(), nowLoc.Month(), nowLoc.Day(), 0, 0, 0, 0, loc)
	cutoff := startOfToday.AddDate(0, 0, -retentionDays)

	rows := make([]evalImageRow, 0, len(images))
	for _, img := range images {
		fullID, shortID := normalizeImageID(img.ID)
		if fullID == "" {
			continue
		}
		createdTime, hasValidTime := parseDockerCreatedAt(img.CreatedAt)
		sizeBytes := parseDockerSizeBytes(img.Size)
		usedBy := usedByFullID[fullID]
		inUse := len(usedBy) > 0
		withinRetention := hasValidTime && !createdTime.Before(cutoff)
		validTag := hasValidRepoAndTag(img.Repository, img.Tag)

		deleteRef := fullID
		if validTag {
			deleteRef = fmt.Sprintf("%s:%s", strings.TrimSpace(img.Repository), strings.TrimSpace(img.Tag))
		}

		rows = append(rows, evalImageRow{
			Item: SmartPruneImageItem{
				ID:              shortID,
				FullID:          fullID,
				Repository:      img.Repository,
				Tag:             img.Tag,
				DeleteRef:       deleteRef,
				Size:            img.Size,
				SizeBytes:       sizeBytes,
				CreatedAt:       img.CreatedAt,
				CreatedSince:    img.CreatedSince,
				UsedBy:          usedBy,
				WithinRetention: withinRetention,
			},
			CreatedTime:     createdTime,
			HasValidTime:    hasValidTime,
			HasValidTag:     validTag,
			InUse:           inUse,
			WithinRetention: withinRetention,
		})
	}

	// 记录每个 FullID 触发的保护原因（按优先级取最高）
	protectedByFullID := make(map[string]SmartPruneKeepReason)
	rollbackFullIDs := make(map[string]bool)
	markProtected := func(fullID string, reason SmartPruneKeepReason) {
		if existing, ok := protectedByFullID[fullID]; !ok || reasonPriority(reason) > reasonPriority(existing) {
			protectedByFullID[fullID] = reason
		}
	}

	for _, r := range rows {
		if r.InUse {
			markProtected(r.Item.FullID, KeepReasonInUse)
		}
		if !r.HasValidTime {
			markProtected(r.Item.FullID, KeepReasonUnknownTime)
		} else if r.WithinRetention {
			markProtected(r.Item.FullID, KeepReasonWithinRetention)
		}
	}

	// 按具名仓库分析「上一次构建 / 可还原版本」
	byRepo := make(map[string][]evalImageRow)
	for _, r := range rows {
		repo := strings.TrimSpace(r.Item.Repository)
		if repo == "" || repo == "<none>" {
			continue
		}
		byRepo[repo] = append(byRepo[repo], r)
	}

	for _, repoRows := range byRepo {
		buildMap := make(map[string]*repoBuildGroup)
		for _, r := range repoRows {
			bg, exists := buildMap[r.Item.FullID]
			if !exists {
				buildMap[r.Item.FullID] = &repoBuildGroup{
					FullID:       r.Item.FullID,
					CreatedTime:  r.CreatedTime,
					HasValidTime: r.HasValidTime,
					HasValidTag:  r.HasValidTag,
					InUse:        r.InUse,
				}
				continue
			}
			if r.InUse {
				bg.InUse = true
			}
			if r.HasValidTag {
				bg.HasValidTag = true
			}
			if r.HasValidTime && (!bg.HasValidTime || r.CreatedTime.After(bg.CreatedTime)) {
				bg.CreatedTime = r.CreatedTime
				bg.HasValidTime = true
			}
		}

		builds := make([]*repoBuildGroup, 0, len(buildMap))
		for _, bg := range buildMap {
			builds = append(builds, bg)
		}

		// 按创建时间降序（最新在前）；若时间相同，有效 Tag 与 InUse 排在前面，再用 FullID 稳定排序
		sort.Slice(builds, func(i, j int) bool {
			bi, bj := builds[i], builds[j]
			if bi.HasValidTime != bj.HasValidTime {
				return bi.HasValidTime
			}
			if bi.HasValidTime && !bi.CreatedTime.Equal(bj.CreatedTime) {
				return bi.CreatedTime.After(bj.CreatedTime)
			}
			if bi.HasValidTag != bj.HasValidTag {
				return bi.HasValidTag
			}
			if bi.InUse != bj.InUse {
				return bi.InUse
			}
			return bi.FullID < bj.FullID
		})

		inUseIndices := make([]int, 0)
		for idx, bg := range builds {
			if bg.InUse {
				inUseIndices = append(inUseIndices, idx)
			}
		}

		if len(inUseIndices) > 0 {
			foundOlderCandidate := false
			for _, curIdx := range inUseIndices {
				for j := curIdx + 1; j < len(builds); j++ {
					cand := builds[j]
					if cand.InUse {
						// 前方已遇到更早的运行中版本，无需继续向下找
						break
					}
					// 按真实时间线取紧邻的第 1 个更早未使用构建（不跳过同 Tag 被覆盖形成的 <none> 镜像）
					markProtected(cand.FullID, KeepReasonRollback)
					rollbackFullIDs[cand.FullID] = true
					foundOlderCandidate = true
					break
				}
			}

			// 若容器正运行该仓库最老的版本且上方存在更新的未使用构建，则保留最新 1 个未使用构建作为可切换版本
			if !foundOlderCandidate {
				for j := 0; j < inUseIndices[0]; j++ {
					cand := builds[j]
					if cand.InUse {
						continue
					}
					markProtected(cand.FullID, KeepReasonRollback)
					rollbackFullIDs[cand.FullID] = true
					break
				}
			}
		} else if keepUnusedRepoLatest && len(builds) > 0 {
			chosen := -1
			for j, bg := range builds {
				if bg.HasValidTag {
					chosen = j
					break
				}
			}
			if chosen == -1 {
				chosen = 0
			}
			cand := builds[chosen]
			markProtected(cand.FullID, KeepReasonLatestBuild)
			rollbackFullIDs[cand.FullID] = true
		}
	}

	toDelete := make([]SmartPruneImageItem, 0)
	toKeep := make([]SmartPruneImageItem, 0)
	inUseCount := 0
	withinRetentionCount := 0
	rollbackProtectedCount := 0

	deleteFullIDBytes := make(map[string]int64)

	for i := range rows {
		r := rows[i]
		item := r.Item
		reason, protected := protectedByFullID[item.FullID]
		if !protected {
			toDelete = append(toDelete, item)
			if prev, exists := deleteFullIDBytes[item.FullID]; !exists || item.SizeBytes > prev {
				deleteFullIDBytes[item.FullID] = item.SizeBytes
			}
			continue
		}

		// 若某行自身属于受保护 ID，进一步精准确定展示原因
		effectiveReason := reason
		if r.InUse {
			effectiveReason = KeepReasonInUse
			inUseCount++
		} else if rollbackFullIDs[item.FullID] {
			if reason == KeepReasonLatestBuild {
				effectiveReason = KeepReasonLatestBuild
			} else {
				effectiveReason = KeepReasonRollback
			}
			item.IsRollback = true
			rollbackProtectedCount++
		} else if !r.HasValidTime {
			effectiveReason = KeepReasonUnknownTime
		} else if r.WithinRetention {
			effectiveReason = KeepReasonWithinRetention
		} else {
			effectiveReason = KeepReasonSharedID
		}

		if r.WithinRetention {
			withinRetentionCount++
		}

		item.Reason = effectiveReason
		item.ReasonLabel = formatKeepReasonLabel(effectiveReason, r.WithinRetention)
		toKeep = append(toKeep, item)
	}

	// 排序：待清理按创建时间升序（最老在前），保留按优先级降序 + 时间降序
	timeMap := make(map[string]time.Time, len(rows))
	for _, r := range rows {
		if r.HasValidTime {
			timeMap[r.Item.FullID+"::"+r.Item.DeleteRef] = r.CreatedTime
		}
	}

	sort.Slice(toDelete, func(i, j int) bool {
		ti, oki := timeMap[toDelete[i].FullID+"::"+toDelete[i].DeleteRef]
		tj, okj := timeMap[toDelete[j].FullID+"::"+toDelete[j].DeleteRef]
		if oki != okj {
			return oki
		}
		if oki && !ti.Equal(tj) {
			return ti.Before(tj)
		}
		return toDelete[i].DeleteRef < toDelete[j].DeleteRef
	})

	sort.Slice(toKeep, func(i, j int) bool {
		pi := reasonPriority(toKeep[i].Reason)
		pj := reasonPriority(toKeep[j].Reason)
		if pi != pj {
			return pi > pj
		}
		ti, oki := timeMap[toKeep[i].FullID+"::"+toKeep[i].DeleteRef]
		tj, okj := timeMap[toKeep[j].FullID+"::"+toKeep[j].DeleteRef]
		if oki != okj {
			return oki
		}
		if oki && !ti.Equal(tj) {
			return ti.After(tj)
		}
		return toKeep[i].DeleteRef < toKeep[j].DeleteRef
	})

	var reclaimBytes int64
	for _, sz := range deleteFullIDBytes {
		reclaimBytes += sz
	}

	return &SmartPrunePlan{
		RetentionDays:             retentionDays,
		KeepUnusedRepoLatest:      keepUnusedRepoLatest,
		CutoffAt:                  cutoff.Format(time.RFC3339),
		CutoffDisplay:             cutoff.Format("2006-01-02 15:04:05"),
		TotalImages:               len(rows),
		DeleteCount:               len(toDelete),
		KeepCount:                 len(toKeep),
		InUseCount:                inUseCount,
		WithinRetentionCount:      withinRetentionCount,
		RollbackProtectedCount:    rollbackProtectedCount,
		EstimatedReclaimableBytes: reclaimBytes,
		EstimatedReclaimable:      formatBytesHuman(reclaimBytes),
		VirtualReclaimableBytes:   reclaimBytes,
		VirtualReclaimable:        formatBytesHuman(reclaimBytes),
		ToDelete:                  toDelete,
		ToKeep:                    toKeep,
	}, nil
}

// applyDockerStorageToSmartPrunePlan 用宿主机 docker system df 真实占用与独享层数据校正预计可释放空间，
// 避免多版本共享基础层导致虚拟大小累加值远超宿主机实际镜像占用甚至超过硬盘总容量。
func applyDockerStorageToSmartPrunePlan(plan *SmartPrunePlan, extra smartPruneSnapshotExtra) {
	if plan == nil {
		return
	}
	plan.DockerStorage = extra.Storage

	if plan.DeleteCount == 0 {
		plan.EstimatedReclaimableBytes = 0
		plan.EstimatedReclaimable = "0 B"
		return
	}

	virtualSum := plan.VirtualReclaimableBytes
	if virtualSum == 0 {
		virtualSum = plan.EstimatedReclaimableBytes
	}

	var uniqueSum int64
	hasUniqueInfo := false
	if len(extra.UniqueSizeByShortID) > 0 {
		seenShort := make(map[string]struct{}, len(plan.ToDelete))
		matched := 0
		for _, item := range plan.ToDelete {
			if _, ok := seenShort[item.ID]; ok {
				continue
			}
			seenShort[item.ID] = struct{}{}
			if u, exists := extra.UniqueSizeByShortID[item.ID]; exists {
				uniqueSum += u
				matched++
			}
		}
		if matched > 0 {
			hasUniqueInfo = true
			plan.UniqueReclaimableBytes = uniqueSum
			plan.UniqueReclaimable = formatBytesHuman(uniqueSum)
		}
	}

	upper := virtualSum
	capped := false
	cappedByMount := false
	if extra.Storage != nil && extra.Storage.HasSystemDF {
		if extra.Storage.ImagesReclaimableBytes >= 0 && upper > extra.Storage.ImagesReclaimableBytes {
			upper = extra.Storage.ImagesReclaimableBytes
			capped = true
		}
		if extra.Storage.ImagesSizeBytes >= 0 && upper > extra.Storage.ImagesSizeBytes {
			upper = extra.Storage.ImagesSizeBytes
			capped = true
		}
	} else if extra.Storage != nil && extra.Storage.MountUsedBytes > 0 && upper > extra.Storage.MountUsedBytes {
		upper = extra.Storage.MountUsedBytes
		capped = true
		cappedByMount = true
	}
	if hasUniqueInfo && uniqueSum > upper {
		uniqueSum = upper
		plan.UniqueReclaimableBytes = uniqueSum
		plan.UniqueReclaimable = formatBytesHuman(uniqueSum)
	}

	plan.EstimatedReclaimableBytes = upper
	plan.EstimatedReclaimableCapped = capped

	if capped {
		if hasUniqueInfo && uniqueSum > 0 && uniqueSum < upper {
			plan.EstimatedReclaimable = fmt.Sprintf("%s ~ %s", formatBytesHuman(uniqueSum), formatBytesHuman(upper))
		} else {
			plan.EstimatedReclaimable = fmt.Sprintf("≤ %s", formatBytesHuman(upper))
		}
		if cappedByMount {
			plan.EstimatedReclaimableNote = fmt.Sprintf("待清理镜像虚拟合计 %s（含大量共享底层），已按 Docker 所在分区已用空间 %s 封顶；实际释放量以清理后磁盘变化为准",
				formatBytesHuman(virtualSum), formatBytesHuman(extra.Storage.MountUsedBytes))
		} else {
			note := fmt.Sprintf("待清理镜像虚拟大小累计 %s，但多个版本共享底层只读层；宿主机镜像真实总占 %s（可回收上限 %s）",
				formatBytesHuman(virtualSum), extra.Storage.ImagesSize, extra.Storage.ImagesReclaimable)
			if hasUniqueInfo {
				note += fmt.Sprintf("，独享层保底可释 %s", formatBytesHuman(uniqueSum))
			}
			plan.EstimatedReclaimableNote = note
		}
	} else if hasUniqueInfo && uniqueSum < upper {
		if uniqueSum > 0 {
			plan.EstimatedReclaimable = fmt.Sprintf("%s ~ %s", formatBytesHuman(uniqueSum), formatBytesHuman(upper))
		} else {
			plan.EstimatedReclaimable = fmt.Sprintf("≤ %s", formatBytesHuman(upper))
		}
		plan.EstimatedReclaimableNote = fmt.Sprintf("独享层保底可释 %s，其余共享底层仅在无保留镜像及构建缓存引用时一并释放", formatBytesHuman(uniqueSum))
	} else if extra.Storage != nil && extra.Storage.SystemDFTimedOut {
		plan.EstimatedReclaimable = fmt.Sprintf("≤ %s", formatBytesHuman(upper))
		plan.EstimatedReclaimableNote = "宿主机容器或数据卷较多，docker system df 统计已自动跳过；由于多版本镜像共享底层只读层，实际释放空间通常低于虚拟合计"
	}
}

// parseBuilderPruneReclaimedBytes 解析 `docker builder prune` 输出末尾的 `Total: 357.8GB`
func parseBuilderPruneReclaimedBytes(out string) int64 {
	var total int64
	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "total:") {
			val := strings.TrimSpace(line[len("total:"):])
			if b := parseDockerSizeBytes(val); b > 0 {
				total = b
			}
		} else if strings.HasPrefix(lower, "total reclaimed space:") {
			val := strings.TrimSpace(line[len("total reclaimed space:"):])
			if b := parseDockerSizeBytes(val); b > 0 {
				total = b
			}
		}
	}
	return total
}

// PreviewSmartPruneImages 预览一周前未使用镜像的清理规划
func (dm *DockerManager) PreviewSmartPruneImages(cfg config.ServerConfig, opts SmartPruneOptions) (*SmartPrunePlan, error) {
	if _, _, err := validateSmartPruneOptions(opts); err != nil {
		return nil, err
	}
	images, usedByFullID, extra, err := dm.fetchSmartPruneSnapshot(cfg)
	if err != nil {
		return nil, err
	}
	plan, err := buildSmartPrunePlan(images, usedByFullID, time.Now(), opts)
	if err != nil {
		return nil, err
	}
	applyDockerStorageToSmartPrunePlan(plan, extra)
	return plan, nil
}

func buildSmartPruneExecTargets(toDelete []SmartPruneImageItem, allowedTargets []string) []SmartPruneImageItem {
	var allowSet map[string]struct{}
	if len(allowedTargets) > 0 {
		allowSet = make(map[string]struct{}, len(allowedTargets))
		for _, t := range allowedTargets {
			clean := strings.TrimSpace(t)
			if clean != "" {
				allowSet[clean] = struct{}{}
			}
		}
	}

	tagged := make([]SmartPruneImageItem, 0, len(toDelete))
	dangling := make([]SmartPruneImageItem, 0)
	seenRef := make(map[string]struct{}, len(toDelete))

	for _, item := range toDelete {
		if allowSet != nil {
			if _, ok := allowSet[item.DeleteRef]; !ok {
				continue
			}
		}
		if _, dup := seenRef[item.DeleteRef]; dup {
			continue
		}
		seenRef[item.DeleteRef] = struct{}{}

		if hasValidRepoAndTag(item.Repository, item.Tag) {
			tagged = append(tagged, item)
		} else {
			dangling = append(dangling, item)
		}
	}
	return append(tagged, dangling...)
}

func buildSmartPruneScript(targets []SmartPruneImageItem) string {
	var sb strings.Builder
	for i, item := range targets {
		sb.WriteString(fmt.Sprintf("echo \"===SMART_PRUNE_BEGIN|%d===\"\n", i))
		sb.WriteString(fmt.Sprintf("if OUT=$(docker rmi %s 2>&1); then\n", safeArg(item.DeleteRef)))
		sb.WriteString(fmt.Sprintf("  echo \"===SMART_PRUNE_STATUS|%d|OK===\"\n", i))
		sb.WriteString("else\n")
		sb.WriteString(fmt.Sprintf("  echo \"===SMART_PRUNE_STATUS|%d|ERR===\"\n", i))
		sb.WriteString("fi\n")
		sb.WriteString("printf '%s\\n' \"$OUT\"\n")
		sb.WriteString(fmt.Sprintf("echo \"===SMART_PRUNE_END|%d===\"\n", i))
	}
	return sb.String()
}

func parseSmartPruneExecOutput(targets []SmartPruneImageItem, rawOut string) []SmartPruneExecItem {
	results := make([]SmartPruneExecItem, len(targets))
	for i, t := range targets {
		results[i] = SmartPruneExecItem{
			DeleteRef:  t.DeleteRef,
			ShortID:    t.ID,
			Repository: t.Repository,
			Tag:        t.Tag,
			Size:       t.Size,
		}
	}

	curIdx := -1
	curStatus := ""
	var outLines []string

	flush := func() {
		if curIdx < 0 || curIdx >= len(results) {
			return
		}
		joined := strings.TrimSpace(strings.Join(outLines, "\n"))
		results[curIdx].Output = joined
		if curStatus == "OK" {
			results[curIdx].Success = true
		} else {
			results[curIdx].Success = false
			if joined != "" {
				results[curIdx].Error = joined
			} else {
				results[curIdx].Error = "执行 docker rmi 失败"
			}
		}
	}

	scanner := bufio.NewScanner(strings.NewReader(rawOut))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "===SMART_PRUNE_BEGIN|") && strings.HasSuffix(trimmed, "===") {
			flush()
			idxStr := strings.TrimSuffix(strings.TrimPrefix(trimmed, "===SMART_PRUNE_BEGIN|"), "===")
			if idx, err := strconv.Atoi(idxStr); err == nil {
				curIdx = idx
				curStatus = ""
				outLines = nil
			}
			continue
		}
		if strings.HasPrefix(trimmed, "===SMART_PRUNE_STATUS|") && strings.HasSuffix(trimmed, "===") {
			inner := strings.TrimSuffix(strings.TrimPrefix(trimmed, "===SMART_PRUNE_STATUS|"), "===")
			parts := strings.SplitN(inner, "|", 2)
			if len(parts) == 2 {
				curStatus = parts[1]
			}
			continue
		}
		if strings.HasPrefix(trimmed, "===SMART_PRUNE_END|") && strings.HasSuffix(trimmed, "===") {
			flush()
			curIdx = -1
			curStatus = ""
			outLines = nil
			continue
		}
		if curIdx >= 0 {
			outLines = append(outLines, line)
		}
	}
	flush()

	// 若同一 FullID 的前序标签已被成功移除，后续 <none> 项返回 no such image 视为已清理成功
	succeededFullIDs := make(map[string]bool)
	for i, res := range results {
		if res.Success {
			succeededFullIDs[targets[i].FullID] = true
			continue
		}
		if !hasValidRepoAndTag(targets[i].Repository, targets[i].Tag) &&
			succeededFullIDs[targets[i].FullID] &&
			strings.Contains(strings.ToLower(res.Output), "no such image") {
			results[i].Success = true
			results[i].Error = ""
		}
	}

	return results
}

// ExecuteSmartPruneImages 实时重算并安全批量清理一周前未使用镜像（绝不使用 -f），可选同时清理超期未使用的 Build Cache
func (dm *DockerManager) ExecuteSmartPruneImages(cfg config.ServerConfig, opts SmartPruneOptions) (*SmartPruneResult, error) {
	plan, err := dm.PreviewSmartPruneImages(cfg, opts)
	if err != nil {
		return nil, err
	}

	targets := buildSmartPruneExecTargets(plan.ToDelete, opts.Targets)
	if len(targets) == 0 && !opts.PruneBuildCache {
		return &SmartPruneResult{
			Plan:                 plan,
			Attempted:            0,
			DeletedCount:         0,
			FailedCount:          0,
			EstimatedReclaimable: "0 B",
			Items:                []SmartPruneExecItem{},
			Output:               "当前没有符合清理条件的历史未使用镜像",
		}, nil
	}

	var (
		items        []SmartPruneExecItem
		deletedCount int
		reclaimMap   = make(map[string]int64)
		summaryLines []string
	)

	if len(targets) > 0 {
		script := buildSmartPruneScript(targets)
		rawOut, runErr := dm.pool.RunCommand(cfg, script, 240*time.Second)
		if runErr != nil && strings.TrimSpace(rawOut) == "" {
			dm.pool.InvalidatePrefix(sshpool.ServerCachePrefix(cfg))
			return nil, fmt.Errorf("执行一键清理镜像失败: %w", runErr)
		}

		items = parseSmartPruneExecOutput(targets, rawOut)
		for i, item := range items {
			if item.Success {
				deletedCount++
				t := targets[i]
				if prev, ok := reclaimMap[t.FullID]; !ok || t.SizeBytes > prev {
					reclaimMap[t.FullID] = t.SizeBytes
				}
				summaryLines = append(summaryLines, fmt.Sprintf("[OK] %s (%s)", item.DeleteRef, item.Size))
			} else {
				summaryLines = append(summaryLines, fmt.Sprintf("[ERR] %s: %s", item.DeleteRef, item.Error))
			}
		}
	} else {
		items = []SmartPruneExecItem{}
	}

	var (
		buildCachePruned         bool
		buildCacheReclaimedBytes int64
		buildCacheOutput         string
		buildCacheError          string
	)
	if opts.PruneBuildCache {
		untilHours := plan.RetentionDays * 24
		if untilHours <= 0 {
			untilHours = 168
		}
		pruneCmd := fmt.Sprintf(`docker builder prune --filter "until=%dh" -f 2>&1`, untilHours)
		bcOut, bcErr := dm.pool.RunCommand(cfg, pruneCmd, 240*time.Second)
		buildCacheOutput = strings.TrimSpace(bcOut)
		if bcErr != nil {
			buildCacheError = buildCacheOutput
			if buildCacheError == "" {
				buildCacheError = bcErr.Error()
			}
			summaryLines = append(summaryLines, fmt.Sprintf("[ERR] Build Cache (%dh前): %s", untilHours, buildCacheError))
		} else {
			buildCachePruned = true
			buildCacheReclaimedBytes = parseBuilderPruneReclaimedBytes(buildCacheOutput)
			summaryLines = append(summaryLines, fmt.Sprintf("[OK] Build Cache (%dh前): 释放 %s", untilHours, formatBytesHuman(buildCacheReclaimedBytes)))
		}
	}

	dm.pool.InvalidatePrefix(sshpool.ServerCachePrefix(cfg))

	// 清理后实测 Docker 占用变化：仅在预览阶段 system df 未超时时再采样 system df，避免大容器主机重复阻塞
	shouldMeasureDF := plan.DockerStorage != nil && plan.DockerStorage.HasSystemDF && !plan.DockerStorage.SystemDFTimedOut
	afterStorage := dm.fetchDockerStorageSummary(cfg, shouldMeasureDF)
	var (
		actualReclaimedBytes int64
		hasActualReclaimed   bool
	)
	if plan.DockerStorage != nil && plan.DockerStorage.HasSystemDF && afterStorage != nil && afterStorage.HasSystemDF {
		beforeImg := plan.DockerStorage.ImagesSizeBytes
		afterImg := afterStorage.ImagesSizeBytes
		imgDelta := int64(0)
		if beforeImg > afterImg {
			imgDelta = beforeImg - afterImg
		}

		bcDelta := buildCacheReclaimedBytes
		if plan.DockerStorage.BuildCacheSizeBytes > afterStorage.BuildCacheSizeBytes {
			diff := plan.DockerStorage.BuildCacheSizeBytes - afterStorage.BuildCacheSizeBytes
			if diff > bcDelta {
				bcDelta = diff
			}
		}
		actualReclaimedBytes = imgDelta + bcDelta
		hasActualReclaimed = true
	} else if buildCachePruned {
		actualReclaimedBytes = buildCacheReclaimedBytes
		hasActualReclaimed = len(targets) == 0
	}

	var estReclaimedBytes int64
	for _, b := range reclaimMap {
		estReclaimedBytes += b
	}
	if plan.DockerStorage != nil && plan.DockerStorage.HasSystemDF && estReclaimedBytes > plan.DockerStorage.ImagesReclaimableBytes {
		estReclaimedBytes = plan.DockerStorage.ImagesReclaimableBytes
	}

	estimatedLabel := formatBytesHuman(estReclaimedBytes)
	if hasActualReclaimed {
		estimatedLabel = formatBytesHuman(actualReclaimedBytes)
	}

	return &SmartPruneResult{
		Plan:                     plan,
		Attempted:                len(items),
		DeletedCount:             deletedCount,
		FailedCount:              len(items) - deletedCount,
		EstimatedReclaimable:     estimatedLabel,
		ActualReclaimedBytes:     actualReclaimedBytes,
		ActualReclaimed:          formatBytesHuman(actualReclaimedBytes),
		HasActualReclaimed:       hasActualReclaimed,
		BuildCachePruned:         buildCachePruned,
		BuildCacheReclaimedBytes: buildCacheReclaimedBytes,
		BuildCacheReclaimed:      formatBytesHuman(buildCacheReclaimedBytes),
		BuildCacheOutput:         buildCacheOutput,
		BuildCacheError:          buildCacheError,
		DockerStorageAfter:       afterStorage,
		Items:                    items,
		Output:                   strings.Join(summaryLines, "\n"),
	}, nil
}
