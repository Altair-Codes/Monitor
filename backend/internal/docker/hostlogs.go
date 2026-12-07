package docker

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"monitor-server/internal/config"
	"monitor-server/internal/localfs"
)

const (
	LogSourceHostMount         = "host_mount"
	LogSourceDockerJSON        = "docker_json"
	LogSourceContainerInternal = "container_internal"
)

// ContainerLogFile 描述与指定容器关联的单条日志文件（宿主机挂载、Docker 引擎 json-file 或容器内部未挂载日志）
type ContainerLogFile struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	SourceType      string `json:"sourceType"` // "host_mount" | "docker_json" | "container_internal"
	HostPath        string `json:"hostPath,omitempty"`
	ContainerPath   string `json:"containerPath,omitempty"`
	MountSource     string `json:"mountSource,omitempty"`
	MountDest       string `json:"mountDest,omitempty"`
	SizeBytes       int64  `json:"sizeBytes"`
	SizeHuman       string `json:"sizeHuman"`
	ModTimeUnix     int64  `json:"modTimeUnix"`
	ModTimeStr      string `json:"modTimeStr"`
	IsToday         bool   `json:"isToday"`
	OpenedByProcess bool   `json:"openedByProcess"`
	RecentModified  bool   `json:"recentModified"`
	IsCompressed    bool   `json:"isCompressed"`
}

// ContainerMountLogSummary 描述容器挂载目录及其日志文件命中情况
type ContainerMountLogSummary struct {
	Type                  string `json:"type"`
	Name                  string `json:"name,omitempty"`
	Source                string `json:"source"`
	Destination           string `json:"destination"`
	RW                    bool   `json:"rw"`
	LogCount              int    `json:"logCount"`
	LatestModTimeStr      string `json:"latestModTimeStr,omitempty"`
	HasRecentWrite        bool   `json:"hasRecentWrite"`
	SharedParentUnmatched bool   `json:"sharedParentUnmatched,omitempty"`
}

// ContainerLogDiagnosis 诊断挂载目录与容器真实写入位置是否一致
type ContainerLogDiagnosis struct {
	Level              string   `json:"level"` // "healthy" | "warn" | "info"
	Title              string   `json:"title"`
	Detail             string   `json:"detail"`
	MountedLogDirs     []string `json:"mountedLogDirs"`
	ActiveProcessFiles []string `json:"activeProcessFiles"`
	UnmountedLogPaths  []string `json:"unmountedLogPaths"`
}

// ContainerHostLogsReport 聚合容器宿主机日志文件探测与诊断结果
type ContainerHostLogsReport struct {
	ContainerID        string                     `json:"containerId"`
	ContainerName      string                     `json:"containerName"`
	Image              string                     `json:"image"`
	Running            bool                       `json:"running"`
	PID                int                        `json:"pid"`
	WorkingDir         string                     `json:"workingDir"`
	LogDriver          string                     `json:"logDriver"`
	DockerLogPath      string                     `json:"dockerLogPath,omitempty"`
	DockerLogSizeBytes int64                      `json:"dockerLogSizeBytes"`
	DockerLogSizeHuman string                     `json:"dockerLogSizeHuman,omitempty"`
	DockerLogModTime   string                     `json:"dockerLogModTimeStr,omitempty"`
	Mounts             []ContainerMountLogSummary `json:"mounts"`
	Files              []ContainerLogFile         `json:"files"`
	Diagnosis          ContainerLogDiagnosis      `json:"diagnosis"`
}

var (
	reRelativeSince = regexp.MustCompile(`^([1-9][0-9]{0,4})([smhd])$`)
	reAbsoluteSince = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(?:[T ]\d{2}:\d{2}(?::\d{2})?)?$`)
	reLogCandidate  = regexp.MustCompile(`(?i)(?:\.log(?:\.\d+|\.[\d-]+)?(?:\.gz|\.zip)?|\.out|\.err|\.slow)$`)
)

// ValidateDockerSince 校验并规范化 docker logs --since 参数，防止注入并兼容天数写法
func ValidateDockerSince(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if strings.EqualFold(trimmed, "today") {
		return "today", nil
	}
	if m := reRelativeSince.FindStringSubmatch(strings.ToLower(trimmed)); len(m) == 3 {
		if m[2] == "d" {
			days, _ := strconv.Atoi(m[1])
			return fmt.Sprintf("%dh", days*24), nil
		}
		return m[1] + m[2], nil
	}
	if reAbsoluteSince.MatchString(trimmed) {
		return strings.ReplaceAll(trimmed, " ", "T"), nil
	}
	return "", fmt.Errorf("无效的时间范围参数 [%s]", raw)
}

func validateCleanAbsPath(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", errors.New("文件路径不能为空")
	}
	if strings.ContainsRune(raw, '\x00') {
		return "", errors.New("文件路径包含非法空字符")
	}
	norm := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return "", errors.New("非法路径：禁止包含上级目录跳转 (..)")
		}
	}
	clean := path.Clean(norm)
	if !strings.HasPrefix(clean, "/") {
		return "", errors.New("非法路径：必须为以 / 开头的绝对路径")
	}
	return clean, nil
}

func isIgnoredSystemMount(m ContainerMountDetail) bool {
	src := path.Clean(strings.TrimSpace(m.Source))
	dst := path.Clean(strings.TrimSpace(m.Destination))
	if src == "" || dst == "" || src == "/" || dst == "/" {
		return true
	}
	ignoredExact := map[string]bool{
		"/etc/localtime":       true,
		"/etc/hosts":           true,
		"/etc/hostname":        true,
		"/etc/resolv.conf":     true,
		"/var/run/docker.sock": true,
		"/run/docker.sock":     true,
		"/usr/share/zoneinfo":  true,
		"/sys":                 true,
		"/proc":                true,
		"/dev":                 true,
	}
	if ignoredExact[src] || ignoredExact[dst] {
		return true
	}
	ignoredPrefixes := []string{"/sys/", "/proc/", "/dev/", "/usr/share/zoneinfo/"}
	for _, p := range ignoredPrefixes {
		if strings.HasPrefix(src, p) || strings.HasPrefix(dst, p) {
			return true
		}
	}
	return false
}

func isUnsafeScanRoot(src string) bool {
	clean := path.Clean(strings.TrimSpace(src))
	switch clean {
	case "", "/", "/bin", "/sbin", "/usr", "/lib", "/lib64", "/etc", "/var", "/proc", "/sys", "/dev", "/run", "/boot", "/root", "/tmp":
		return true
	default:
		return false
	}
}

func isRelevantProcessFDTarget(target string) bool {
	clean := strings.TrimSpace(strings.TrimSuffix(target, " (deleted)"))
	if !strings.HasPrefix(clean, "/") || strings.Contains(target, " (deleted)") {
		return false
	}
	ignoredPrefixes := []string{
		"/dev/", "/proc/", "/sys/", "/usr/", "/lib/", "/lib64/",
		"/etc/ssl/", "/etc/pki/", "/tmp/hsperfdata", "/var/cache/",
	}
	for _, p := range ignoredPrefixes {
		if strings.HasPrefix(clean, p) {
			return false
		}
	}
	lower := strings.ToLower(clean)
	for _, badExt := range []string{".jar", ".war", ".class", ".so", ".ttf", ".woff", ".woff2", ".png", ".jpg", ".lock", ".pid", ".db", ".sqlite"} {
		if strings.HasSuffix(lower, badExt) {
			return false
		}
	}
	base := path.Base(clean)
	if reLogCandidate.MatchString(base) {
		return true
	}
	if strings.Contains(lower, "/logs/") || strings.Contains(lower, "/log/") {
		return strings.HasSuffix(lower, ".txt") || !strings.Contains(base, ".")
	}
	return false
}

// matchContainerPathToHostMount 通过最长前缀匹配把容器内绝对路径映射到宿主机 Mount.Source
func matchContainerPathToHostMount(containerPath string, mounts []ContainerMountDetail) (hostPath string, matched *ContainerMountDetail) {
	cleanContainer := path.Clean(strings.TrimSpace(containerPath))
	if !strings.HasPrefix(cleanContainer, "/") {
		return "", nil
	}
	var best *ContainerMountDetail
	bestLen := -1
	for i := range mounts {
		m := &mounts[i]
		if m.Source == "" || m.Destination == "" {
			continue
		}
		dest := path.Clean(m.Destination)
		if dest == "/" {
			continue
		}
		if cleanContainer == dest {
			if len(dest) > bestLen {
				best = m
				bestLen = len(dest)
			}
			continue
		}
		prefix := dest + "/"
		if strings.HasPrefix(cleanContainer, prefix) && len(dest) > bestLen {
			best = m
			bestLen = len(dest)
		}
	}
	if best == nil {
		return "", nil
	}
	dest := path.Clean(best.Destination)
	if cleanContainer == dest {
		return path.Clean(best.Source), best
	}
	rel := strings.TrimPrefix(cleanContainer, dest+"/")
	return path.Join(path.Clean(best.Source), rel), best
}

func matchHostPathToMount(hostPath string, mounts []ContainerMountDetail) *ContainerMountDetail {
	cleanHost := path.Clean(strings.TrimSpace(hostPath))
	var best *ContainerMountDetail
	bestLen := -1
	for i := range mounts {
		m := &mounts[i]
		src := path.Clean(strings.TrimSpace(m.Source))
		if src == "" || src == "/" {
			continue
		}
		if cleanHost == src || strings.HasPrefix(cleanHost, src+"/") {
			if len(src) > bestLen {
				best = m
				bestLen = len(src)
			}
		}
	}
	return best
}

func formatModTime(epoch int64) (string, bool, bool) {
	if epoch <= 0 {
		return "-", false, false
	}
	t := time.Unix(epoch, 0)
	now := time.Now()
	isToday := t.Year() == now.Year() && t.YearDay() == now.YearDay()
	recent := now.Sub(t) <= 24*time.Hour
	return t.Format("2006-01-02 15:04:05"), isToday, recent
}

// DiscoverContainerHostLogs 从宿主机视角探测指定容器挂载日志、Docker LogPath 与进程实际写入日志，并生成诊断结论
func (dm *DockerManager) DiscoverContainerHostLogs(cfg config.ServerConfig, cid string) (*ContainerHostLogsReport, error) {
	detail, err := dm.InspectContainerDetail(cfg, cid)
	if err != nil {
		return nil, err
	}

	var validMounts []ContainerMountDetail
	for _, m := range detail.Mounts {
		if isIgnoredSystemMount(m) {
			continue
		}
		validMounts = append(validMounts, m)
	}

	// 第 1 阶段：探测 Docker LogPath 状态与当前容器进程树 (/proc/<PID>/fd) 真实打开的日志文件
	procScript := buildProcAndDockerLogScript(detail.LogPath, detail.State.Running, detail.State.PID)
	procOut, err := dm.pool.RunCommand(cfg, procScript, 12*time.Second)
	if err != nil {
		return nil, fmt.Errorf("探测容器进程日志文件失败: %w", err)
	}

	procLogPaths := parseProcFDPaths(procOut)
	scanTargets, activeHostFiles, unmountedPaths := resolveMountScanTargets(detail.Name, validMounts, procLogPaths)

	// 第 2 阶段：按精确收敛后的宿主机挂载目录（或匹配子目录）扫描文件列表与大小/修改时间
	mountScript := buildMountScanScript(detail.Name, detail.Image, scanTargets, activeHostFiles)
	mountOut := ""
	if mountScript != "" {
		mountOut, err = dm.pool.RunCommand(cfg, mountScript, 15*time.Second)
		if err != nil {
			return nil, fmt.Errorf("扫描容器挂载日志目录失败: %w", err)
		}
	}

	report := assembleContainerHostLogsReport(detail, validMounts, procOut+"\n"+mountOut)

	// 若存在未挂载到宿主机的进程活跃容器内文件，补充 stat 获取精确体积与更新时间
	if detail.State.Running && len(unmountedPaths) > 0 {
		dm.enrichUnmountedFileStats(cfg, detail.ID, unmountedPaths, report)
	}

	// 若宿主机挂载目录没有扫到文件且容器运行中，追加扫描容器内部常见日志目录以兜底排查
	hasHostFiles := false
	for _, f := range report.Files {
		if f.SourceType == LogSourceHostMount {
			hasHostFiles = true
			break
		}
	}
	if detail.State.Running && !hasHostFiles && len(report.Diagnosis.UnmountedLogPaths) == 0 {
		internalFiles := dm.probeContainerInternalFallback(cfg, detail, report.Mounts)
		for _, inf := range internalFiles {
			if hostMapped, m := matchContainerPathToHostMount(inf.ContainerPath, validMounts); m != nil {
				inf.SourceType = LogSourceHostMount
				inf.HostPath = hostMapped
				inf.MountSource = m.Source
				inf.MountDest = m.Destination
			}
			inf.ID = fmt.Sprintf("%s:%s", inf.SourceType, firstNonEmpty(inf.HostPath, inf.ContainerPath))
			report.Files = append(report.Files, inf)
		}
		sortContainerLogFiles(report.Files)
	}

	return report, nil
}

type mountScanTarget struct {
	Path          string
	MaxDepth      int
	FromActiveFD  bool
}

func buildProcAndDockerLogScript(logPath string, running bool, pid int) string {
	var b strings.Builder
	b.WriteString("set +e\n")
	if strings.TrimSpace(logPath) != "" {
		qLog := shellQuote(path.Clean(strings.TrimSpace(logPath)))
		b.WriteString(fmt.Sprintf(`if [ -f %s ] && [ -r %s ]; then
  S=$(stat -c "%%Y|%%s|%%n" -- %s 2>/dev/null)
  [ -n "$S" ] && printf "DOCKER_LOG|%%s\n" "$S"
fi
`, qLog, qLog, qLog))
	}

	if running && pid > 0 {
		// 使用 (k in arr) 与值 == 1 严格限定仅遍历当前容器 ROOT_PID 的真实子孙进程，杜绝 AWK 自动建键污染宿主机其他进程
		b.WriteString(fmt.Sprintf(`ROOT_PID=%d
PIDS="$ROOT_PID $(ps -eo pid=,ppid= 2>/dev/null | awk -v r="$ROOT_PID" 'BEGIN{seen[r]=1} {p=$1; pp=$2; ppid[p]=pp; all[NR]=p} END{changed=1; while(changed){changed=0; for(i in all){p=all[i]; if(!(p in seen) && (ppid[p] in seen) && seen[ppid[p]]==1){seen[p]=1; changed=1}}} for(p in seen) if(seen[p]==1 && p!=r) print p}')"
for P in $PIDS; do
  [ -d "/proc/$P/fd" ] || continue
  for FD in /proc/"$P"/fd/*; do
    [ -L "$FD" ] || continue
    TGT=$(readlink "$FD" 2>/dev/null) || continue
    case "$TGT" in
      /*) printf "PROC_FD|%%s\n" "$TGT" ;;
    esac
  done
done | sort -u | head -n 120
`, pid))
	}
	return b.String()
}

func parseProcFDPaths(probeOut string) []string {
	var procLogPaths []string
	seenProc := make(map[string]bool)
	scanner := bufio.NewScanner(strings.NewReader(probeOut))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "PROC_FD|") {
			continue
		}
		tgt := strings.TrimSpace(strings.TrimPrefix(line, "PROC_FD|"))
		if isRelevantProcessFDTarget(tgt) {
			clean := path.Clean(tgt)
			if !seenProc[clean] {
				seenProc[clean] = true
				procLogPaths = append(procLogPaths, clean)
			}
		}
	}
	sort.Strings(procLogPaths)
	return procLogPaths
}

// resolveMountScanTargets 当多个容器共享挂载根（如 /data/logs -> /logs）时，优先按进程实际打开的宿主机子目录精准收敛扫描范围
func resolveMountScanTargets(containerName string, mounts []ContainerMountDetail, procLogPaths []string) ([]mountScanTarget, []string, []string) {
	activeDirsByMount := make(map[string][]string)
	seenActiveDir := make(map[string]bool)
	var activeHostFiles []string
	seenHostFile := make(map[string]bool)
	var unmounted []string

	for _, cp := range procLogPaths {
		mappedHost, m := matchContainerPathToHostMount(cp, mounts)
		if m == nil {
			unmounted = append(unmounted, cp)
			continue
		}
		if !seenHostFile[mappedHost] {
			seenHostFile[mappedHost] = true
			activeHostFiles = append(activeHostFiles, mappedHost)
		}
		src := path.Clean(m.Source)
		dir := path.Dir(mappedHost)
		if dir != "" && dir != "." && (dir == src || strings.HasPrefix(dir, src+"/")) {
			key := src + "=>" + dir
			if !seenActiveDir[key] {
				seenActiveDir[key] = true
				activeDirsByMount[src] = append(activeDirsByMount[src], dir)
			}
		}
	}

	var targets []mountScanTarget
	seenTarget := make(map[string]bool)
	addTarget := func(p string, depth int, fromFD bool) {
		clean := path.Clean(strings.TrimSpace(p))
		if isUnsafeScanRoot(clean) || seenTarget[clean] {
			return
		}
		seenTarget[clean] = true
		targets = append(targets, mountScanTarget{Path: clean, MaxDepth: depth, FromActiveFD: fromFD})
	}

	for _, m := range mounts {
		src := path.Clean(strings.TrimSpace(m.Source))
		if isUnsafeScanRoot(src) {
			continue
		}
		if activeDirs := activeDirsByMount[src]; len(activeDirs) > 0 {
			// 若该挂载卷命中了进程真实写入的子目录，仅扫描该子目录，避免把共享 /data/logs 下其他几十个服务混进来
			for _, d := range activeDirs {
				addTarget(d, 3, true)
			}
			continue
		}

		lowerMeta := strings.ToLower(src + " " + m.Destination)
		if strings.Contains(lowerMeta, "log") {
			addTarget(src, 3, false)
		} else {
			addTarget(src, 2, false)
		}
	}

	return targets, activeHostFiles, unmounted
}

func buildContainerDirMatchPatterns(containerName, image string) []string {
	var patterns []string
	seen := make(map[string]bool)
	addPat := func(raw string) {
		clean := strings.TrimSpace(strings.TrimPrefix(raw, "/"))
		if clean == "" {
			return
		}
		// 仅保留安全字符用于子目录名匹配
		safe := strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
				return r
			}
			return -1
		}, clean)
		if len(safe) < 3 {
			return
		}
		lower := strings.ToLower(safe)
		if !seen[lower] {
			seen[lower] = true
			patterns = append(patterns, lower)
		}
	}

	addPat(containerName)
	addPat(strings.ReplaceAll(containerName, "bussiness", "business"))
	addPat(strings.ReplaceAll(containerName, "business", "bussiness"))

	// 从镜像引用提取最后一段服务名（去掉 registry 与 tag）
	imgNoTag := strings.Split(image, ":")[0]
	if idx := strings.LastIndex(imgNoTag, "/"); idx >= 0 {
		imgNoTag = imgNoTag[idx+1:]
	}
	addPat(imgNoTag)

	// 提取容器名末尾特征词（如 roc-component-usermanager -> usermanager）
	parts := strings.Split(strings.TrimPrefix(containerName, "/"), "-")
	if len(parts) >= 2 {
		tail := parts[len(parts)-1]
		if len(tail) >= 5 {
			addPat(tail)
		}
	}
	return patterns
}

func buildMountScanScript(containerName, image string, targets []mountScanTarget, activeHostFiles []string) string {
	if len(targets) == 0 && len(activeHostFiles) == 0 {
		return ""
	}
	patterns := buildContainerDirMatchPatterns(containerName, image)
	var b strings.Builder
	b.WriteString("set +e\n")
	for _, hf := range activeHostFiles {
		qFile := shellQuote(hf)
		b.WriteString(fmt.Sprintf(`if [ -f %s ] && [ -r %s ]; then
  S=$(stat -c "%%Y|%%s|%%n" -- %s 2>/dev/null)
  [ -n "$S" ] && printf "MOUNT_FILE|%%s\n" "$S"
fi
`, qFile, qFile, qFile))
	}

	for idx, t := range targets {
		qSrc := shellQuote(t.Path)
		sharedGuard := ""
		if !t.FromActiveFD && len(patterns) > 0 {
			var nameConds []string
			for _, p := range patterns {
				nameConds = append(nameConds, fmt.Sprintf(`-iname %s`, shellQuote("*"+p+"*")))
			}
			sharedGuard = fmt.Sprintf(`
  SUBDIR_CNT=$(find -H "$SRC_%d" -mindepth 1 -maxdepth 1 -type d 2>/dev/null | head -n 6 | wc -l)
  if [ "$SUBDIR_CNT" -ge 5 ]; then
    MATCHED_DIRS=$(find -H "$SRC_%d" -mindepth 1 -maxdepth 1 -type d \( %s \) 2>/dev/null | head -n 5)
    if [ -z "$MATCHED_DIRS" ]; then
      printf "SHARED_MOUNT_NO_MATCH|%%s\n" "$SRC_%d"
      SCAN_LIST=""
    else
      SCAN_LIST="$MATCHED_DIRS"
    fi
  else
    SCAN_LIST="$SRC_%d"
  fi`, idx, idx, strings.Join(nameConds, " -o "), idx, idx)
		} else {
			sharedGuard = fmt.Sprintf("\n  SCAN_LIST=\"$SRC_%d\"", idx)
		}

		b.WriteString(fmt.Sprintf(`SRC_%d=%s
if [ -f "$SRC_%d" ] && [ -r "$SRC_%d" ]; then
  S=$(stat -c "%%Y|%%s|%%n" -- "$SRC_%d" 2>/dev/null)
  [ -n "$S" ] && printf "MOUNT_FILE|%%s\n" "$S"
elif [ -d "$SRC_%d" ] && [ -r "$SRC_%d" ]; then%s
  if [ -n "$SCAN_LIST" ]; then
    OLD_IFS="$IFS"
    IFS='
'
    for D in $SCAN_LIST; do
      [ -d "$D" ] || continue
      if xargs -d '\n' </dev/null >/dev/null 2>&1; then
        find -H "$D" -maxdepth %d -xdev -type f \( -iname "*.log" -o -iname "*.log.*" -o -iname "*.out" -o -iname "*.err" -o -iname "*.slow" -o -iname "*.gz" -o -iname "*.zip" -o -iname "*log*.txt" \) 2>/dev/null | head -n 400 | xargs -d '\n' -r stat -c "MOUNT_FILE|%%Y|%%s|%%n" -- 2>/dev/null
      else
        find -H "$D" -maxdepth %d -xdev -type f \( -iname "*.log" -o -iname "*.log.*" -o -iname "*.out" -o -iname "*.err" -o -iname "*.slow" -o -iname "*.gz" -o -iname "*.zip" -o -iname "*log*.txt" \) 2>/dev/null | head -n 400 | while IFS= read -r f; do
          stat -c "MOUNT_FILE|%%Y|%%s|%%n" -- "$f" 2>/dev/null || true
        done
      fi
    done | sort -t'|' -k2,2nr | head -n 60
    IFS="$OLD_IFS"
  fi
fi
`, idx, qSrc, idx, idx, idx, idx, idx, sharedGuard, t.MaxDepth, t.MaxDepth))
	}
	return b.String()
}

func (dm *DockerManager) enrichUnmountedFileStats(cfg config.ServerConfig, cid string, paths []string, report *ContainerHostLogsReport) {
	if len(paths) == 0 {
		return
	}
	var quoted []string
	for _, p := range paths {
		quoted = append(quoted, shellQuote(p))
	}
	inner := fmt.Sprintf(`for f in %s; do [ -f "$f" ] && stat -c "%%Y|%%s|%%n" -- "$f" 2>/dev/null || true; done`, strings.Join(quoted, " "))
	out, err := dm.pool.RunCommand(cfg, fmt.Sprintf("docker exec %s sh -c %s", safeArg(cid), shellQuote(inner)), 8*time.Second)
	if err != nil {
		return
	}
	statsByPath := make(map[string]struct {
		mtime int64
		size  int64
	})
	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		parts := strings.SplitN(strings.TrimSpace(scanner.Text()), "|", 3)
		if len(parts) != 3 {
			continue
		}
		mtime, _ := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
		size, _ := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
		p := path.Clean(strings.TrimSpace(parts[2]))
		statsByPath[p] = struct {
			mtime int64
			size  int64
		}{mtime: mtime, size: size}
	}
	for i := range report.Files {
		f := &report.Files[i]
		if f.SourceType != LogSourceContainerInternal {
			continue
		}
		if st, ok := statsByPath[f.ContainerPath]; ok {
			modStr, isToday, recent := formatModTime(st.mtime)
			f.SizeBytes = st.size
			f.SizeHuman = localfs.FormatSizeHuman(st.size)
			f.ModTimeUnix = st.mtime
			f.ModTimeStr = modStr
			f.IsToday = isToday
			f.RecentModified = recent
		}
	}
}

func assembleContainerHostLogsReport(detail *ContainerInspectDetail, mounts []ContainerMountDetail, probeOut string) *ContainerHostLogsReport {
	report := &ContainerHostLogsReport{
		ContainerID:   detail.ID,
		ContainerName: detail.Name,
		Image:         detail.Image,
		Running:       detail.State.Running,
		PID:           detail.State.PID,
		WorkingDir:    detail.Config.WorkingDir,
		LogDriver:     detail.HostConfig.LogDriver,
		DockerLogPath: detail.LogPath,
		Mounts:        make([]ContainerMountLogSummary, 0, len(mounts)),
		Files:         make([]ContainerLogFile, 0),
	}

	seenHostPath := make(map[string]bool)
	sharedNoMatch := make(map[string]bool)
	var procLogPaths []string
	seenProc := make(map[string]bool)

	scanner := bufio.NewScanner(strings.NewReader(probeOut))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, "SHARED_MOUNT_NO_MATCH|"):
			srcDir := path.Clean(strings.TrimSpace(strings.TrimPrefix(line, "SHARED_MOUNT_NO_MATCH|")))
			if srcDir != "" {
				sharedNoMatch[srcDir] = true
			}
		case strings.HasPrefix(line, "DOCKER_LOG|"):
			parts := strings.SplitN(strings.TrimPrefix(line, "DOCKER_LOG|"), "|", 3)
			if len(parts) == 3 {
				mtime, _ := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
				size, _ := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
				p := path.Clean(strings.TrimSpace(parts[2]))
				modStr, isToday, recent := formatModTime(mtime)
				report.DockerLogPath = p
				report.DockerLogSizeBytes = size
				report.DockerLogSizeHuman = localfs.FormatSizeHuman(size)
				report.DockerLogModTime = modStr
				if !seenHostPath[p] {
					seenHostPath[p] = true
					report.Files = append(report.Files, ContainerLogFile{
						ID:             LogSourceDockerJSON + ":" + p,
						Name:           path.Base(p),
						SourceType:     LogSourceDockerJSON,
						HostPath:       p,
						SizeBytes:      size,
						SizeHuman:      localfs.FormatSizeHuman(size),
						ModTimeUnix:    mtime,
						ModTimeStr:     modStr,
						IsToday:        isToday,
						RecentModified: recent,
					})
				}
			}
		case strings.HasPrefix(line, "PROC_FD|"):
			tgt := strings.TrimSpace(strings.TrimPrefix(line, "PROC_FD|"))
			if isRelevantProcessFDTarget(tgt) {
				clean := path.Clean(tgt)
				if !seenProc[clean] {
					seenProc[clean] = true
					procLogPaths = append(procLogPaths, clean)
				}
			}
		case strings.HasPrefix(line, "MOUNT_FILE|"):
			parts := strings.SplitN(strings.TrimPrefix(line, "MOUNT_FILE|"), "|", 3)
			if len(parts) != 3 {
				continue
			}
			mtime, _ := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
			size, _ := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
			hostP := path.Clean(strings.TrimSpace(parts[2]))
			if hostP == "" || seenHostPath[hostP] {
				continue
			}
			seenHostPath[hostP] = true
			modStr, isToday, recent := formatModTime(mtime)
			matchedMount := matchHostPathToMount(hostP, mounts)
			mountSrc, mountDest, containerP := "", "", ""
			if matchedMount != nil {
				mountSrc = path.Clean(matchedMount.Source)
				mountDest = path.Clean(matchedMount.Destination)
				if hostP == mountSrc {
					containerP = mountDest
				} else if strings.HasPrefix(hostP, mountSrc+"/") {
					containerP = path.Join(mountDest, strings.TrimPrefix(hostP, mountSrc+"/"))
				}
			}
			lower := strings.ToLower(hostP)
			report.Files = append(report.Files, ContainerLogFile{
				ID:             LogSourceHostMount + ":" + hostP,
				Name:           path.Base(hostP),
				SourceType:     LogSourceHostMount,
				HostPath:       hostP,
				ContainerPath:  containerP,
				MountSource:    mountSrc,
				MountDest:      mountDest,
				SizeBytes:      size,
				SizeHuman:      localfs.FormatSizeHuman(size),
				ModTimeUnix:    mtime,
				ModTimeStr:     modStr,
				IsToday:        isToday,
				RecentModified: recent,
				IsCompressed:   strings.HasSuffix(lower, ".gz") || strings.HasSuffix(lower, ".zip"),
			})
		}
	}

	sort.Strings(procLogPaths)
	var matchedHostActive []string
	var unmountedProc []string

	fileIndexByHost := make(map[string]int)
	for i, f := range report.Files {
		if f.HostPath != "" {
			fileIndexByHost[f.HostPath] = i
		}
	}

	for _, cp := range procLogPaths {
		if mappedHost, m := matchContainerPathToHostMount(cp, mounts); m != nil {
			matchedHostActive = append(matchedHostActive, mappedHost)
			if idx, ok := fileIndexByHost[mappedHost]; ok {
				report.Files[idx].OpenedByProcess = true
			} else {
				// 进程打开了已挂载目录下的文件，但可能超过 find 深度或后缀未命中 find 过滤，补一条占位记录
				report.Files = append(report.Files, ContainerLogFile{
					ID:              LogSourceHostMount + ":" + mappedHost,
					Name:            path.Base(mappedHost),
					SourceType:      LogSourceHostMount,
					HostPath:        mappedHost,
					ContainerPath:   cp,
					MountSource:     path.Clean(m.Source),
					MountDest:       path.Clean(m.Destination),
					SizeHuman:       "-",
					ModTimeStr:      "-",
					OpenedByProcess: true,
				})
				fileIndexByHost[mappedHost] = len(report.Files) - 1
			}
		} else {
			unmountedProc = append(unmountedProc, cp)
			report.Files = append(report.Files, ContainerLogFile{
				ID:              LogSourceContainerInternal + ":" + cp,
				Name:            path.Base(cp),
				SourceType:      LogSourceContainerInternal,
				ContainerPath:   cp,
				SizeHuman:       "容器内",
				ModTimeStr:      "写入中",
				IsToday:         true,
				OpenedByProcess: true,
				RecentModified:  true,
			})
		}
	}

	// 汇总每个挂载卷的日志数量与最新写入时间
	for _, m := range mounts {
		src := path.Clean(m.Source)
		summary := ContainerMountLogSummary{
			Type:                  m.Type,
			Name:                  m.Name,
			Source:                src,
			Destination:           path.Clean(m.Destination),
			RW:                    m.RW,
			SharedParentUnmatched: sharedNoMatch[src],
		}
		var maxMtime int64
		for _, f := range report.Files {
			if f.SourceType != LogSourceHostMount {
				continue
			}
			if f.HostPath == src || strings.HasPrefix(f.HostPath, src+"/") {
				summary.LogCount++
				if f.ModTimeUnix > maxMtime {
					maxMtime = f.ModTimeUnix
					summary.LatestModTimeStr = f.ModTimeStr
				}
				if f.RecentModified || f.OpenedByProcess {
					summary.HasRecentWrite = true
				}
			}
		}
		report.Mounts = append(report.Mounts, summary)
	}

	sortContainerLogFiles(report.Files)
	report.Diagnosis = buildContainerLogDiagnosis(report, matchedHostActive, procLogPaths, unmountedProc)
	return report
}

func sortContainerLogFiles(files []ContainerLogFile) {
	sourceRank := func(st string) int {
		switch st {
		case LogSourceHostMount:
			return 0
		case LogSourceContainerInternal:
			return 1
		case LogSourceDockerJSON:
			return 2
		default:
			return 3
		}
	}
	sort.SliceStable(files, func(i, j int) bool {
		if files[i].OpenedByProcess != files[j].OpenedByProcess {
			return files[i].OpenedByProcess
		}
		ri, rj := sourceRank(files[i].SourceType), sourceRank(files[j].SourceType)
		if ri != rj {
			return ri < rj
		}
		if files[i].ModTimeUnix != files[j].ModTimeUnix {
			return files[i].ModTimeUnix > files[j].ModTimeUnix
		}
		return files[i].Name < files[j].Name
	})
}

func buildContainerLogDiagnosis(report *ContainerHostLogsReport, matchedHostActive, procLogPaths, unmountedProc []string) ContainerLogDiagnosis {
	var mountedLogDirs []string
	var sharedUnmatchedDirs []string
	var hasRecentMount bool
	var latestMountMod string
	for _, m := range report.Mounts {
		if m.SharedParentUnmatched {
			sharedUnmatchedDirs = append(sharedUnmatchedDirs, m.Source)
		}
		if m.LogCount > 0 || strings.Contains(strings.ToLower(m.Destination), "log") || strings.Contains(strings.ToLower(m.Source), "log") {
			mountedLogDirs = append(mountedLogDirs, m.Source)
		}
		if m.HasRecentWrite {
			hasRecentMount = true
		}
		if m.LatestModTimeStr != "" && (latestMountMod == "" || m.LatestModTimeStr > latestMountMod) {
			latestMountMod = m.LatestModTimeStr
		}
	}

	diag := ContainerLogDiagnosis{
		MountedLogDirs:     mountedLogDirs,
		ActiveProcessFiles: procLogPaths,
		UnmountedLogPaths:  unmountedProc,
	}

	switch {
	case len(unmountedProc) > 0 && !hasRecentMount:
		diag.Level = "warn"
		diag.Title = "进程正在向容器内部写日志，未落入宿主机挂载目录"
		if len(mountedLogDirs) > 0 {
			diag.Detail = fmt.Sprintf("挂载目录 %s 近 24 小时无新写入（最近：%s）；但容器进程实际正在写入容器内路径 %s。建议直接下载下方「容器内」日志文件，或核对应用 LOG_PATH 与挂载路径。",
				strings.Join(mountedLogDirs, "、"), firstNonEmpty(latestMountMod, "暂无"), strings.Join(unmountedProc, "、"))
		} else {
			diag.Detail = fmt.Sprintf("该容器未将日志目录挂载到宿主机，进程当前正在写入容器内部：%s。可直接从下方查看或导出下载。",
				strings.Join(unmountedProc, "、"))
		}
	case len(matchedHostActive) > 0:
		diag.Level = "healthy"
		diag.Title = "已精确定位宿主机真实日志（进程正在写入）"
		diag.Detail = fmt.Sprintf("检测到容器进程正打开并写入宿主机文件：%s，可直接实时追踪或下载。", strings.Join(matchedHostActive, "、"))
	case hasRecentMount:
		diag.Level = "healthy"
		diag.Title = "宿主机挂载目录存在近期日志"
		diag.Detail = fmt.Sprintf("在挂载目录 %s 中发现近期更新的日志文件（最新：%s），可直接预览或下载。", strings.Join(mountedLogDirs, "、"), latestMountMod)
	case len(sharedUnmatchedDirs) > 0 && report.DockerLogSizeBytes > 0:
		diag.Level = "warn"
		diag.Title = "共享挂载目录下未找到该容器日志，日志可能仅输出至 Docker 控制台"
		diag.Detail = fmt.Sprintf("容器挂载了共享目录 %s，但进程当前未打开任何文件日志，且目录下未匹配到与容器同名的专属子目录；Docker 控制台日志 (%s) 当前大小为 %s，建议优先下载控制台日志。",
			strings.Join(sharedUnmatchedDirs, "、"), firstNonEmpty(report.LogDriver, "json-file"), report.DockerLogSizeHuman)
	case len(mountedLogDirs) > 0 && report.DockerLogSizeBytes > 0:
		diag.Level = "warn"
		diag.Title = "挂载目录近期无更新，日志可能仅输出至 Docker 控制台"
		diag.Detail = fmt.Sprintf("宿主机挂载目录 %s 最新修改时间为 %s；Docker 控制台日志 (%s) 当前大小为 %s，可优先下载控制台日志排查。",
			strings.Join(mountedLogDirs, "、"), firstNonEmpty(latestMountMod, "暂无日志文件"), firstNonEmpty(report.LogDriver, "json-file"), report.DockerLogSizeHuman)
	case report.DockerLogSizeBytes > 0:
		diag.Level = "info"
		diag.Title = "未挂载业务日志目录，日志输出至 Docker 标准输出"
		diag.Detail = fmt.Sprintf("容器日志驱动为 %s，宿主机控制台日志大小 %s，可直接实时追踪或下载。", firstNonEmpty(report.LogDriver, "json-file"), report.DockerLogSizeHuman)
	default:
		diag.Level = "info"
		diag.Title = "未发现宿主机挂载或标准输出日志文件"
		diag.Detail = fmt.Sprintf("当前容器 LogDriver=%s，若服务本身未输出日志或已使用独立日志采集驱动（如 journald），可尝试下方标准输出查询。", firstNonEmpty(report.LogDriver, "unknown"))
	}
	return diag
}

func isUnderAnyMountDest(containerDir string, mounts []ContainerMountLogSummary) bool {
	cleanDir := path.Clean(containerDir)
	for _, m := range mounts {
		dest := path.Clean(strings.TrimSpace(m.Destination))
		if dest == "" || dest == "/" {
			continue
		}
		if cleanDir == dest || strings.HasPrefix(cleanDir, dest+"/") {
			return true
		}
	}
	return false
}

func (dm *DockerManager) probeContainerInternalFallback(cfg config.ServerConfig, detail *ContainerInspectDetail, mounts []ContainerMountLogSummary) []ContainerLogFile {
	dirs := []string{"/logs", "/app/logs", "/data/logs", "/var/log"}
	if wd := strings.TrimSpace(detail.Config.WorkingDir); wd != "" && wd != "/" {
		dirs = append(dirs, path.Join(wd, "logs"), path.Join(wd, "log"))
	}
	seenDir := make(map[string]bool)
	var uniqueDirs []string
	for _, d := range dirs {
		clean := path.Clean(d)
		if isUnderAnyMountDest(clean, mounts) {
			continue
		}
		if !seenDir[clean] {
			seenDir[clean] = true
			uniqueDirs = append(uniqueDirs, shellQuote(clean))
		}
	}
	if len(uniqueDirs) == 0 {
		return nil
	}
	innerCmd := fmt.Sprintf(`for d in %s; do
  [ -d "$d" ] || continue
  find "$d" -maxdepth 2 -type f \( -iname "*.log" -o -iname "*.out" -o -iname "*.err" \) 2>/dev/null
done | head -n 40 | while IFS= read -r f; do
  stat -c "%%Y|%%s|%%n" -- "$f" 2>/dev/null || true
done`, strings.Join(uniqueDirs, " "))

	cmd := fmt.Sprintf("docker exec %s sh -c %s", safeArg(detail.ID), shellQuote(innerCmd))
	out, err := dm.pool.RunCommand(cfg, cmd, 10*time.Second)
	if err != nil {
		return nil
	}
	var res []ContainerLogFile
	seen := make(map[string]bool)
	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		parts := strings.SplitN(strings.TrimSpace(scanner.Text()), "|", 3)
		if len(parts) != 3 {
			continue
		}
		mtime, _ := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
		size, _ := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
		cp := path.Clean(strings.TrimSpace(parts[2]))
		if cp == "" || seen[cp] {
			continue
		}
		seen[cp] = true
		modStr, isToday, recent := formatModTime(mtime)
		res = append(res, ContainerLogFile{
			Name:           path.Base(cp),
			SourceType:     LogSourceContainerInternal,
			ContainerPath:  cp,
			SizeBytes:      size,
			SizeHuman:      localfs.FormatSizeHuman(size),
			ModTimeUnix:    mtime,
			ModTimeStr:     modStr,
			IsToday:        isToday,
			RecentModified: recent,
		})
	}
	return res
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// AuthorizeContainerLogTarget 校验目标路径是否确实属于指定容器的挂载目录、LogPath 或有效容器内绝对路径
func (dm *DockerManager) AuthorizeContainerLogTarget(cfg config.ServerConfig, cid, sourceType, rawPath string) (string, *ContainerInspectDetail, error) {
	cleanPath, err := validateCleanAbsPath(rawPath)
	if err != nil {
		return "", nil, err
	}
	detail, err := dm.InspectContainerDetail(cfg, cid)
	if err != nil {
		return "", nil, err
	}

	switch sourceType {
	case LogSourceHostMount:
		matched := matchHostPathToMount(cleanPath, detail.Mounts)
		if matched == nil || isIgnoredSystemMount(*matched) {
			return "", nil, errors.New("安全拦截：该宿主机路径不属于当前容器的挂载目录")
		}
		// 远程校验符号链接真实路径不逃逸容器挂载根目录
		checkCmd := fmt.Sprintf(
			`REAL_MNT=$(readlink -f -- %s 2>/dev/null) || { echo "ERR:MOUNT_MISSING"; exit 0; }
REAL_TGT=$(readlink -f -- %s 2>/dev/null) || { echo "ERR:NOT_FOUND"; exit 0; }
case "$REAL_TGT" in
  "$REAL_MNT"|"$REAL_MNT"/*) ;;
  *) echo "ERR:ESCAPE"; exit 0 ;;
esac
[ -f "$REAL_TGT" ] && [ -r "$REAL_TGT" ] || { echo "ERR:NOT_READABLE"; exit 0; }
printf "OK|%%s\n" "$REAL_TGT"`,
			shellQuote(path.Clean(matched.Source)),
			shellQuote(cleanPath),
		)
		out, runErr := dm.pool.RunCommand(cfg, checkCmd, 10*time.Second)
		if runErr != nil {
			return "", nil, fmt.Errorf("校验宿主机日志文件失败: %w", runErr)
		}
		line := strings.TrimSpace(out)
		if strings.HasPrefix(line, "ERR:") {
			switch line {
			case "ERR:MOUNT_MISSING":
				return "", nil, errors.New("容器挂载源路径在宿主机上不存在")
			case "ERR:NOT_FOUND":
				return "", nil, fmt.Errorf("宿主机日志文件 [%s] 不存在", cleanPath)
			case "ERR:ESCAPE":
				return "", nil, errors.New("安全拦截：目标文件符号链接越出容器挂载边界")
			default:
				return "", nil, fmt.Errorf("宿主机日志文件不可读: %s", cleanPath)
			}
		}
		if strings.HasPrefix(line, "OK|") {
			return strings.TrimSpace(strings.TrimPrefix(line, "OK|")), detail, nil
		}
		return "", nil, fmt.Errorf("校验文件状态异常: %s", line)

	case LogSourceDockerJSON:
		if strings.TrimSpace(detail.LogPath) == "" || path.Clean(detail.LogPath) != cleanPath {
			return "", nil, errors.New("安全拦截：目标路径与当前容器的 Docker LogPath 不一致")
		}
		checkCmd := fmt.Sprintf(`[ -f %s ] && [ -r %s ] && echo "OK" || echo "ERR:NOT_READABLE"`, shellQuote(cleanPath), shellQuote(cleanPath))
		out, runErr := dm.pool.RunCommand(cfg, checkCmd, 10*time.Second)
		if runErr != nil {
			return "", nil, fmt.Errorf("校验 Docker 日志文件失败: %w", runErr)
		}
		if strings.TrimSpace(out) != "OK" {
			return "", nil, fmt.Errorf("Docker 宿主机日志文件不可读或不存在: %s", cleanPath)
		}
		return cleanPath, detail, nil

	case LogSourceContainerInternal:
		if !detail.State.Running {
			return "", nil, errors.New("容器未运行，无法直接读取容器内部文件")
		}
		return cleanPath, detail, nil

	default:
		return "", nil, fmt.Errorf("不支持的日志来源类型: %s", sourceType)
	}
}

// StreamContainerHostLogWS 通过 WebSocket 实时追踪容器关联的宿主机或容器内部日志文件
func (dm *DockerManager) StreamContainerHostLogWS(c *gin.Context, cfg config.ServerConfig, cid, sourceType, rawPath string, tail int) {
	ws, err := logUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Printf("容器关联日志 WebSocket 升级失败: %v", err)
		return
	}
	defer ws.Close()

	var writeMu sync.Mutex
	safeWrite := func(msgType int, data []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return ws.WriteMessage(msgType, data)
	}

	realPath, _, err := dm.AuthorizeContainerLogTarget(cfg, cid, sourceType, rawPath)
	if err != nil {
		_ = safeWrite(websocket.TextMessage, []byte(fmt.Sprintf("\r\n[安全拦截] %v\r\n", err)))
		return
	}

	if tail <= 0 {
		tail = 200
	}
	if tail > 2000 {
		tail = 2000
	}

	client, err := dm.pool.GetClient(cfg)
	if err != nil {
		_ = safeWrite(websocket.TextMessage, []byte(fmt.Sprintf("\r\n[系统错误] 连接 SSH 目标主机失败: %v\r\n", err)))
		return
	}
	session, err := client.NewSession()
	if err != nil {
		_ = safeWrite(websocket.TextMessage, []byte(fmt.Sprintf("\r\n[系统错误] 创建 SSH 会话失败: %v\r\n", err)))
		return
	}
	defer session.Close()

	stdoutPipe, err := session.StdoutPipe()
	if err != nil {
		return
	}
	stderrPipe, err := session.StderrPipe()
	if err != nil {
		return
	}

	var cmd string
	lower := strings.ToLower(realPath)
	switch sourceType {
	case LogSourceContainerInternal:
		inner := fmt.Sprintf("[ -f %s ] && [ -r %s ] || { echo '[错误] 容器内日志文件不存在或不可读'; exit 1; }; exec tail -n %d -f -- %s",
			shellQuote(realPath), shellQuote(realPath), tail, shellQuote(realPath))
		cmd = fmt.Sprintf("docker exec %s sh -c %s", safeArg(cid), shellQuote(inner))
	default:
		if strings.HasSuffix(lower, ".gz") {
			cmd = fmt.Sprintf("[ -f %s ] && [ -r %s ] || { echo '[错误] 归档文件不可读'; exit 1; }; gzip -dc -- %s | tail -n %d",
				shellQuote(realPath), shellQuote(realPath), shellQuote(realPath), tail)
		} else {
			cmd = fmt.Sprintf("[ -f %s ] && [ -r %s ] || { echo '[错误] 宿主机文件不可读'; exit 1; }; exec tail -n %d -f -- %s",
				shellQuote(realPath), shellQuote(realPath), tail, shellQuote(realPath))
		}
	}

	if err := session.Start(cmd); err != nil {
		_ = safeWrite(websocket.TextMessage, []byte(fmt.Sprintf("\r\n[系统错误] 启动日志追踪失败: %v\r\n", err)))
		return
	}

	var once sync.Once
	closeAll := func() {
		_ = ws.Close()
		_ = session.Close()
	}

	go func() {
		defer once.Do(closeAll)
		if err := streamPipeUTF8ToWS(stdoutPipe, func(chunk []byte) error {
			return safeWrite(websocket.TextMessage, chunk)
		}); err != nil {
			log.Printf("容器关联日志 Stdout 流推送结束: %v", err)
		}
	}()

	go func() {
		defer once.Do(closeAll)
		_ = streamPipeUTF8ToWS(stderrPipe, func(chunk []byte) error {
			return safeWrite(websocket.TextMessage, chunk)
		})
	}()

	for {
		if _, _, rerr := ws.ReadMessage(); rerr != nil {
			break
		}
	}
	once.Do(closeAll)
	go func() {
		_ = session.Wait()
	}()
}

// BuildDockerLogsDownloadCommand 构造安全可控的 docker logs 导出命令
func BuildDockerLogsDownloadCommand(cid string, tail int, since string) (string, error) {
	if strings.TrimSpace(cid) == "" {
		return "", errors.New("容器标识不能为空")
	}
	validatedSince, err := ValidateDockerSince(since)
	if err != nil {
		return "", err
	}
	parts := []string{"docker logs --timestamps"}
	if tail > 0 {
		if tail > 500000 {
			tail = 500000
		}
		parts = append(parts, fmt.Sprintf("--tail %d", tail))
	}
	if validatedSince == "today" {
		parts = append(parts, `--since "$(date +%Y-%m-%dT00:00:00)"`)
	} else if validatedSince != "" {
		parts = append(parts, "--since "+shellQuote(validatedSince))
	}
	parts = append(parts, safeArg(cid), "2>&1")
	return strings.Join(parts, " "), nil
}

// DefaultContainerLogFileName 生成带容器名与时间戳的导出文件名
func DefaultContainerLogFileName(containerOrID, baseName string, isGzip bool) string {
	prefix := strings.TrimSpace(strings.TrimPrefix(containerOrID, "/"))
	if prefix == "" {
		prefix = "container"
	}
	stamp := time.Now().Format("20060102-150405")
	name := strings.TrimSpace(baseName)
	var raw string
	if name == "" {
		raw = fmt.Sprintf("%s-stdout-%s.log", prefix, stamp)
	} else {
		raw = fmt.Sprintf("%s_%s", prefix, name)
	}
	if isGzip && !strings.HasSuffix(strings.ToLower(raw), ".gz") && !strings.HasSuffix(strings.ToLower(raw), ".zip") {
		raw += ".gz"
	}
	return localfs.SanitizeFileName(raw)
}

// StreamDockerLogsToWriter 将 docker logs 输出流式写入指定 io.Writer（可选 gzip 压缩）
func (dm *DockerManager) StreamDockerLogsToWriter(cfg config.ServerConfig, cid string, tail int, since string, useGzip bool, dst io.Writer, onStart func()) (int64, error) {
	cmd, err := BuildDockerLogsDownloadCommand(cid, tail, since)
	if err != nil {
		return 0, err
	}
	return dm.streamRemoteCommandToWriter(cfg, cmd, useGzip, dst, onStart)
}

// StreamContainerHostLogToWriter 流式导出宿主机关联文件或容器内部文件（支持按末尾行数截取与 gzip 压缩）
func (dm *DockerManager) StreamContainerHostLogToWriter(cfg config.ServerConfig, cid, sourceType, rawPath string, tail int, useGzip bool, dst io.Writer, onStart func()) (int64, string, bool, error) {
	realPath, detail, err := dm.AuthorizeContainerLogTarget(cfg, cid, sourceType, rawPath)
	if err != nil {
		return 0, "", false, err
	}
	if tail > 500000 {
		tail = 500000
	}

	var cmd string
	lower := strings.ToLower(realPath)
	switch sourceType {
	case LogSourceContainerInternal:
		var inner string
		if tail > 0 {
			inner = fmt.Sprintf("[ -f %s ] && [ -r %s ] || { echo 'file not readable' >&2; exit 1; }; tail -n %d -- %s",
				shellQuote(realPath), shellQuote(realPath), tail, shellQuote(realPath))
		} else {
			inner = fmt.Sprintf("[ -f %s ] && [ -r %s ] || { echo 'file not readable' >&2; exit 1; }; cat -- %s",
				shellQuote(realPath), shellQuote(realPath), shellQuote(realPath))
		}
		cmd = fmt.Sprintf("docker exec %s sh -c %s", safeArg(cid), shellQuote(inner))
	default:
		if tail > 0 && !strings.HasSuffix(lower, ".gz") && !strings.HasSuffix(lower, ".zip") {
			cmd = fmt.Sprintf("tail -n %d -- %s", tail, shellQuote(realPath))
		} else {
			cmd = fmt.Sprintf("cat -- %s", shellQuote(realPath))
		}
	}

	// 若原文件已是 .gz/.zip，不再二次 gzip
	effectiveGzip := useGzip && !strings.HasSuffix(lower, ".gz") && !strings.HasSuffix(lower, ".zip")
	written, err := dm.streamRemoteCommandToWriter(cfg, cmd, effectiveGzip, dst, onStart)
	return written, detail.Name, effectiveGzip, err
}

func (dm *DockerManager) streamRemoteCommandToWriter(cfg config.ServerConfig, cmd string, useGzip bool, dst io.Writer, onStart func()) (int64, error) {
	client, err := dm.pool.GetClient(cfg)
	if err != nil {
		return 0, err
	}
	session, err := client.NewSession()
	if err != nil {
		return 0, fmt.Errorf("创建 SSH 日志导出会话失败: %w", err)
	}
	defer session.Close()

	stdoutPipe, err := session.StdoutPipe()
	if err != nil {
		return 0, fmt.Errorf("创建 SSH 输出管道失败: %w", err)
	}
	var errBuf bytes.Buffer
	session.Stderr = &errBuf

	if err := session.Start(cmd); err != nil {
		return 0, fmt.Errorf("启动日志读取命令失败: %w", err)
	}
	if onStart != nil {
		onStart()
	}

	cw := &countingWriter{w: dst}
	var copyErr error
	if useGzip {
		gw, _ := gzip.NewWriterLevel(cw, gzip.BestSpeed)
		_, copyErr = io.Copy(gw, stdoutPipe)
		if closeErr := gw.Close(); copyErr == nil && closeErr != nil {
			copyErr = closeErr
		}
	} else {
		_, copyErr = io.Copy(cw, stdoutPipe)
	}

	waitErr := session.Wait()
	if copyErr != nil {
		return cw.n, copyErr
	}
	if waitErr != nil {
		errMsg := strings.TrimSpace(errBuf.String())
		if errMsg != "" {
			return cw.n, fmt.Errorf("日志流导出失败: %s", errMsg)
		}
		return cw.n, fmt.Errorf("日志流导出异常: %w", waitErr)
	}
	return cw.n, nil
}

// splitCompleteUTF8 保证切分后的字节切片始终处于完整的 UTF-8 字符边界，避免 WebSocket TextMessage 报 1007 断连
func splitCompleteUTF8(data []byte) (valid []byte, remainder []byte) {
	if len(data) == 0 {
		return nil, nil
	}
	cut := len(data)
	for i := len(data) - 1; i >= 0 && i >= len(data)-utf8.UTFMax; i-- {
		if utf8.RuneStart(data[i]) {
			if !utf8.FullRune(data[i:]) {
				cut = i
			}
			break
		}
	}
	if cut < len(data) {
		remainder = append([]byte(nil), data[cut:]...)
	}
	if cut > 0 {
		valid = bytes.ToValidUTF8(data[:cut], []byte("\uFFFD"))
	}
	return valid, remainder
}

func streamPipeUTF8ToWS(pipe io.Reader, writeFn func([]byte) error) error {
	buf := make([]byte, 4096)
	var pending []byte
	for {
		n, rerr := pipe.Read(buf)
		if n > 0 {
			combined := buf[:n]
			if len(pending) > 0 {
				combined = append(pending, buf[:n]...)
			}
			valid, rem := splitCompleteUTF8(combined)
			pending = rem
			if len(valid) > 0 {
				if werr := writeFn(valid); werr != nil {
					return werr
				}
			}
		}
		if rerr != nil {
			if len(pending) > 0 {
				_ = writeFn(bytes.ToValidUTF8(pending, []byte("\uFFFD")))
			}
			if errors.Is(rerr, io.EOF) {
				return nil
			}
			return rerr
		}
	}
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (cw *countingWriter) Write(p []byte) (int, error) {
	n, err := cw.w.Write(p)
	cw.n += int64(n)
	return n, err
}

// WriteDownloadHeaders 为 HTTP 流式日志下载设置标准响应头
func WriteDownloadHeaders(c *gin.Context, fileName string, isGzip bool) {
	safeName := localfs.SanitizeFileName(fileName)
	contentType := "text/plain; charset=utf-8"
	if isGzip || strings.HasSuffix(strings.ToLower(safeName), ".gz") {
		contentType = "application/gzip"
	} else if strings.HasSuffix(strings.ToLower(safeName), ".zip") {
		contentType = "application/zip"
	}
	c.Header("Content-Type", contentType)
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(safeName)))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Status(200)
}
