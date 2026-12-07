package storage

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"monitor-server/internal/config"
	"monitor-server/internal/sshpool"
)

var (
	fastDFSPrefixRE = regexp.MustCompile(`(?i)^(?:group\d+/)?m\d+/`)
	searchSplitRE   = regexp.MustCompile(`[、,，;；|]+`)
)

// AttachmentDirStat 描述单个配置目录的磁盘与容量概览
type AttachmentDirStat struct {
	Name             string  `json:"name"`
	Path             string  `json:"path"`
	Exists           bool    `json:"exists"`
	SizeBytes        int64   `json:"sizeBytes"`
	SizeHuman        string  `json:"sizeHuman"`
	SizeTimedOut     bool    `json:"sizeTimedOut"`
	FileCount        int64   `json:"fileCount"`
	Recent24hCount   int64   `json:"recent24hCount"`
	DiskTotalBytes   int64   `json:"diskTotalBytes"`
	DiskUsedBytes    int64   `json:"diskUsedBytes"`
	DiskAvailBytes   int64   `json:"diskAvailBytes"`
	DiskUsagePercent float64 `json:"diskUsagePercent"`
	MountPoint       string  `json:"mountPoint"`
}

// AttachmentFileItem 描述一个目录项或附件文件
type AttachmentFileItem struct {
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	RelPath    string    `json:"relPath"`
	RootPath   string    `json:"rootPath"`
	Type       string    `json:"type"` // "dir" 或 "file"
	SizeBytes  int64     `json:"sizeBytes"`
	SizeHuman  string    `json:"sizeHuman"`
	ModTime    time.Time `json:"modTime"`
	ModTimeStr string    `json:"modTimeStr"`
	AgeHuman   string    `json:"ageHuman"`
	IsToday    bool      `json:"isToday"`
	Ext        string    `json:"ext"`
}

// AttachmentOverviewReport 汇总某台服务器所有已配置附件目录的状态和最新文件
type AttachmentOverviewReport struct {
	Timestamp      time.Time            `json:"timestamp"`
	Directories    []AttachmentDirStat  `json:"directories"`
	RecentFiles    []AttachmentFileItem `json:"recentFiles"`
	TotalSizeBytes int64                `json:"totalSizeBytes"`
	TotalSizeHuman string               `json:"totalSizeHuman"`
	TotalFiles     int64                `json:"totalFiles"`
	Recent24hTotal int64                `json:"recent24hTotal"`
}

// AttachmentBrowseResult 为目录浏览或搜索的结果响应
type AttachmentBrowseResult struct {
	RootPath    string               `json:"rootPath"`
	CurrentPath string               `json:"currentPath"`
	SubPath     string               `json:"subPath"`
	Query       string               `json:"query"`
	Truncated   bool                 `json:"truncated"`
	Items       []AttachmentFileItem `json:"items"`
}

// AttachmentManager 负责远程主机附件目录统计、检索与流式下载
type AttachmentManager struct {
	pool *sshpool.Pool
}

func NewAttachmentManager(pool *sshpool.Pool) *AttachmentManager {
	return &AttachmentManager{pool: pool}
}

// ShellQuote 对单参数执行 POSIX 单引号安全转义
func ShellQuote(s string) string {
	return shellQuote(s)
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func hasParentTraversal(raw string) bool {
	norm := strings.ReplaceAll(raw, "\\", "/")
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

// ValidatePathWithinRoot 校验目标绝对路径严格位于 root 目录范围内
func ValidatePathWithinRoot(root, target string) (string, error) {
	if strings.ContainsRune(root, '\x00') || strings.ContainsRune(target, '\x00') {
		return "", errors.New("路径包含非法空字符")
	}
	if hasParentTraversal(root) || hasParentTraversal(target) {
		return "", errors.New("拒绝包含上级目录跳转(..)的路径")
	}
	cleanRoot := path.Clean(strings.TrimSpace(strings.ReplaceAll(root, "\\", "/")))
	cleanTarget := path.Clean(strings.TrimSpace(strings.ReplaceAll(target, "\\", "/")))
	if !strings.HasPrefix(cleanRoot, "/") || !strings.HasPrefix(cleanTarget, "/") {
		return "", errors.New("必须使用以 / 开头的绝对路径")
	}
	if cleanTarget == cleanRoot {
		return cleanTarget, nil
	}
	if cleanRoot == "/" {
		return cleanTarget, nil
	}
	if strings.HasPrefix(cleanTarget, cleanRoot+"/") {
		return cleanTarget, nil
	}
	return "", fmt.Errorf("目标路径 [%s] 不在允许目录 [%s] 范围内", cleanTarget, cleanRoot)
}

// ResolveSubPath 将相对子路径解析为 root 内的安全绝对路径
func ResolveSubPath(root, subPath string) (string, string, error) {
	if strings.ContainsRune(subPath, '\x00') || hasParentTraversal(subPath) {
		return "", "", errors.New("子路径包含非法字符")
	}
	cleanRoot, err := ValidatePathWithinRoot(root, root)
	if err != nil {
		return "", "", err
	}
	cleanSub := strings.Trim(strings.TrimSpace(strings.ReplaceAll(subPath, "\\", "/")), "/")
	if cleanSub == "" || cleanSub == "." {
		return cleanRoot, "", nil
	}
	joined := path.Join(cleanRoot, cleanSub)
	validated, err := ValidatePathWithinRoot(cleanRoot, joined)
	if err != nil {
		return "", "", err
	}
	rel := strings.TrimPrefix(validated, cleanRoot)
	rel = strings.TrimPrefix(rel, "/")
	return validated, rel, nil
}

// NormalizeFastDFSRelPath 识别并剥离 FastDFS group1/M00/ 或 M00/ 前缀
func NormalizeFastDFSRelPath(q string) string {
	clean := strings.TrimSpace(strings.ReplaceAll(q, "\\", "/"))
	clean = strings.TrimPrefix(clean, "./")
	clean = strings.TrimPrefix(clean, "/")
	clean = fastDFSPrefixRE.ReplaceAllString(clean, "")
	clean = strings.TrimPrefix(clean, "/")
	return path.Clean(clean)
}

// SplitSearchTerms 解析支持顿号/逗号/分号/竖线分隔的多关键词查询
func SplitSearchTerms(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	seen := make(map[string]struct{})
	out := make([]string, 0, 4)
	for _, part := range searchSplitRE.Split(raw, -1) {
		p := strings.TrimSpace(part)
		if p == "" || strings.ContainsRune(p, '\x00') {
			continue
		}
		key := strings.ToLower(p)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, p)
	}
	return out
}

func escapeFindPattern(s string) string {
	r := strings.NewReplacer(
		`\`, `\\`,
		`*`, `\*`,
		`?`, `\?`,
		`[`, `\[`,
		`]`, `\]`,
	)
	return r.Replace(s)
}

// FindConfiguredRoot 查找并校验请求的附件根目录是否在服务器已配置列表中
func FindConfiguredRoot(cfg config.ServerConfig, requestedRoot string) (config.AttachmentPath, error) {
	paths := config.NormalizeAttachmentPaths(cfg.AttachmentPaths)
	if len(paths) == 0 {
		return config.AttachmentPath{}, errors.New("当前服务器尚未配置任何附件存储目录")
	}
	cleanReq := path.Clean(strings.TrimSpace(strings.ReplaceAll(requestedRoot, "\\", "/")))
	if cleanReq == "." || cleanReq == "" {
		return paths[0], nil
	}
	for _, ap := range paths {
		if ap.Path == cleanReq {
			return ap, nil
		}
	}
	return config.AttachmentPath{}, fmt.Errorf("未授权的附件根目录: %s", requestedRoot)
}

// ValidateAttachmentTarget 校验附件目标路径位于已配置的授权附件根目录下
func ValidateAttachmentTarget(cfg config.ServerConfig, rootPath, targetPath string) (config.AttachmentPath, string, error) {
	ap, err := FindConfiguredRoot(cfg, rootPath)
	if err != nil {
		return config.AttachmentPath{}, "", err
	}
	cleanTarget, err := ValidatePathWithinRoot(ap.Path, targetPath)
	if err != nil {
		return config.AttachmentPath{}, "", err
	}
	return ap, cleanTarget, nil
}

// GetOverview 获取服务器全部已配置附件目录的容量统计与最近新增文件
func (am *AttachmentManager) GetOverview(cfg config.ServerConfig, recentLimit int) (*AttachmentOverviewReport, error) {
	paths := config.NormalizeAttachmentPaths(cfg.AttachmentPaths)
	if recentLimit <= 0 {
		recentLimit = 30
	}
	if recentLimit > 100 {
		recentLimit = 100
	}
	if len(paths) == 0 {
		return &AttachmentOverviewReport{
			Timestamp:   time.Now(),
			Directories: []AttachmentDirStat{},
			RecentFiles: []AttachmentFileItem{},
		}, nil
	}

	var sb strings.Builder
	sb.WriteString("HAS_TIMEOUT=0; if command -v timeout >/dev/null 2>&1; then HAS_TIMEOUT=1; fi\n")
	sb.WriteString("run_t() { sec=\"$1\"; shift; if [ \"$HAS_TIMEOUT\" = \"1\" ]; then timeout \"$sec\" \"$@\"; else \"$@\"; fi; }\n")

	for idx, ap := range paths {
		qRoot := shellQuote(ap.Path)
		sb.WriteString(fmt.Sprintf("echo \"===ROOT_START===|%d|%s\"\n", idx, ap.Path))
		sb.WriteString(fmt.Sprintf("if [ ! -d %s ]; then\n  echo \"EXISTS=0\"\nelse\n  echo \"EXISTS=1\"\n", qRoot))
		sb.WriteString(fmt.Sprintf("  DF_LINE=$(df -B1 -P %s 2>/dev/null | tail -n 1)\n", qRoot))
		sb.WriteString("  echo \"DF=$DF_LINE\"\n")
		sb.WriteString(fmt.Sprintf("  DU_OUT=$(run_t 8 du -sk %s 2>/dev/null); DU_RC=$?\n", qRoot))
		sb.WriteString("  if [ \"$DU_RC\" = \"124\" ]; then echo \"SIZE_TIMEOUT=1\"; else echo \"SIZE_TIMEOUT=0\"; echo \"DU=$DU_OUT\"; fi\n")
		sb.WriteString(fmt.Sprintf("  CNT=$(run_t 5 sh -c 'find \"$1\" -maxdepth 4 -type f 2>/dev/null | wc -l' _ %s); echo \"COUNT=${CNT:-0}\"\n", qRoot))
		sb.WriteString(fmt.Sprintf("  R24=$(run_t 5 sh -c 'find \"$1\" -maxdepth 4 -type f -mtime -1 2>/dev/null | wc -l' _ %s); echo \"RECENT24=${R24:-0}\"\n", qRoot))
		sb.WriteString("  echo \"FILES_BEGIN\"\n")
		sb.WriteString(fmt.Sprintf("  (run_t 8 sh -c 'find \"$1\" -maxdepth 4 -type f -printf \"%%T@|%%s|%%p\\n\" 2>/dev/null | sort -t\"|\" -k1,1nr | head -n \"$2\"' _ %s %d) || true\n", qRoot, recentLimit))
		sb.WriteString("  echo \"FILES_END\"\n")
		sb.WriteString("fi\n")
		sb.WriteString("echo \"===ROOT_END===\"\n")
	}

	out, err := am.pool.RunCommand(cfg, sb.String(), 35*time.Second)
	if err != nil {
		return nil, fmt.Errorf("采集附件存储目录概览失败: %w", err)
	}
	return ParseOverviewOutput(paths, out, time.Now(), recentLimit), nil
}

// ParseOverviewOutput 解析 GetOverview 的 SSH 脚本输出
func ParseOverviewOutput(paths []config.AttachmentPath, raw string, now time.Time, recentLimit int) *AttachmentOverviewReport {
	report := &AttachmentOverviewReport{
		Timestamp:   now,
		Directories: make([]AttachmentDirStat, 0, len(paths)),
		RecentFiles: make([]AttachmentFileItem, 0),
	}

	statByIdx := make(map[int]*AttachmentDirStat, len(paths))
	for i, ap := range paths {
		name := ap.Name
		if name == "" {
			name = path.Base(ap.Path)
			if name == "/" || name == "." || name == "" {
				name = ap.Path
			}
		}
		statByIdx[i] = &AttachmentDirStat{
			Name: name,
			Path: ap.Path,
		}
	}

	scanner := bufio.NewScanner(strings.NewReader(raw))
	currentIdx := -1
	inFiles := false

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "===ROOT_START===|") {
			parts := strings.SplitN(line, "|", 3)
			if len(parts) >= 2 {
				idx, convErr := strconv.Atoi(parts[1])
				if convErr == nil {
					currentIdx = idx
				}
			}
			inFiles = false
			continue
		}
		if line == "===ROOT_END===" {
			currentIdx = -1
			inFiles = false
			continue
		}
		if currentIdx < 0 {
			continue
		}
		st, ok := statByIdx[currentIdx]
		if !ok {
			continue
		}

		if line == "FILES_BEGIN" {
			inFiles = true
			continue
		}
		if line == "FILES_END" {
			inFiles = false
			continue
		}

		if inFiles {
			if item, ok := parseFileLine(line, st.Path, now); ok {
				report.RecentFiles = append(report.RecentFiles, item)
			}
			continue
		}

		switch {
		case strings.HasPrefix(line, "EXISTS="):
			st.Exists = strings.TrimPrefix(line, "EXISTS=") == "1"
		case strings.HasPrefix(line, "SIZE_TIMEOUT="):
			st.SizeTimedOut = strings.TrimPrefix(line, "SIZE_TIMEOUT=") == "1"
		case strings.HasPrefix(line, "DU="):
			duVal := strings.TrimSpace(strings.TrimPrefix(line, "DU="))
			fields := strings.Fields(duVal)
			if len(fields) >= 1 {
				if kb, convErr := strconv.ParseInt(fields[0], 10, 64); convErr == nil {
					st.SizeBytes = kb * 1024
					st.SizeHuman = formatBytes(st.SizeBytes)
				}
			}
		case strings.HasPrefix(line, "COUNT="):
			if n, convErr := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "COUNT=")), 10, 64); convErr == nil {
				st.FileCount = n
			}
		case strings.HasPrefix(line, "RECENT24="):
			if n, convErr := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "RECENT24=")), 10, 64); convErr == nil {
				st.Recent24hCount = n
			}
		case strings.HasPrefix(line, "DF="):
			dfVal := strings.TrimSpace(strings.TrimPrefix(line, "DF="))
			fields := strings.Fields(dfVal)
			// POSIX df -B1 -P: Filesystem 1024-blocks Used Available Capacity Mounted on
			if len(fields) >= 6 {
				total, _ := strconv.ParseInt(fields[1], 10, 64)
				used, _ := strconv.ParseInt(fields[2], 10, 64)
				avail, _ := strconv.ParseInt(fields[3], 10, 64)
				st.DiskTotalBytes = total
				st.DiskUsedBytes = used
				st.DiskAvailBytes = avail
				st.MountPoint = strings.Join(fields[5:], " ")
				if total > 0 {
					st.DiskUsagePercent = float64(used) / float64(total) * 100
				}
			}
		}
	}

	for i := range paths {
		st := statByIdx[i]
		if st.SizeHuman == "" {
			st.SizeHuman = formatBytes(st.SizeBytes)
		}
		report.Directories = append(report.Directories, *st)
		report.TotalSizeBytes += st.SizeBytes
		report.TotalFiles += st.FileCount
		report.Recent24hTotal += st.Recent24hCount
	}
	report.TotalSizeHuman = formatBytes(report.TotalSizeBytes)

	sort.Slice(report.RecentFiles, func(i, j int) bool {
		return report.RecentFiles[i].ModTime.After(report.RecentFiles[j].ModTime)
	})
	if recentLimit > 0 && len(report.RecentFiles) > recentLimit {
		report.RecentFiles = report.RecentFiles[:recentLimit]
	}
	return report
}

// BrowseOrSearch 浏览指定目录层级，或按文件名/FastDFS路径进行多条件搜索
func (am *AttachmentManager) BrowseOrSearch(cfg config.ServerConfig, rootPath, subPath, query string, limit int) (*AttachmentBrowseResult, error) {
	ap, err := FindConfiguredRoot(cfg, rootPath)
	if err != nil {
		return nil, err
	}
	targetDir, cleanSub, err := ResolveSubPath(ap.Path, subPath)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 200
	}
	if limit > 500 {
		limit = 500
	}

	cleanQuery := strings.TrimSpace(query)
	qRoot := shellQuote(ap.Path)
	qTarget := shellQuote(targetDir)

	var sb strings.Builder
	sb.WriteString("HAS_TIMEOUT=0; if command -v timeout >/dev/null 2>&1; then HAS_TIMEOUT=1; fi\n")
	sb.WriteString("run_t() { sec=\"$1\"; shift; if [ \"$HAS_TIMEOUT\" = \"1\" ]; then timeout \"$sec\" \"$@\"; else \"$@\"; fi; }\n")
	sb.WriteString(fmt.Sprintf("REAL_ROOT=$(readlink -f -- %s 2>/dev/null) || { echo \"ERR:ROOT_MISSING\"; exit 0; }\n", qRoot))
	sb.WriteString(fmt.Sprintf("REAL_TARGET=$(readlink -f -- %s 2>/dev/null) || { echo \"ERR:DIR_MISSING\"; exit 0; }\n", qTarget))
	sb.WriteString("case \"$REAL_TARGET\" in\n")
	sb.WriteString("  \"$REAL_ROOT\"|\"$REAL_ROOT\"/*) ;;\n")
	sb.WriteString("  *) [ \"$REAL_ROOT\" = \"/\" ] || { echo \"ERR:SYMLINK_ESCAPE\"; exit 0; } ;;\n")
	sb.WriteString("esac\n")
	sb.WriteString("[ -d \"$REAL_TARGET\" ] || { echo \"ERR:NOT_DIR\"; exit 0; }\n")

	if cleanQuery == "" {
		// 目录浏览：仅查看当前一层（避免大目录递归阻塞），按 limit+1 探测是否截断
		sb.WriteString(fmt.Sprintf("find %s -mindepth 1 -maxdepth 1 -printf \"%%y|%%T@|%%s|%%p\\n\" 2>/dev/null | head -n %d\n", qTarget, limit+1))
	} else {
		terms := SplitSearchTerms(cleanQuery)
		if len(terms) == 0 {
			return &AttachmentBrowseResult{
				RootPath:    ap.Path,
				CurrentPath: targetDir,
				SubPath:     cleanSub,
				Query:       cleanQuery,
				Items:       []AttachmentFileItem{},
			}, nil
		}

		// 1. 尝试 FastDFS 相对路径 O(1) 精确直查（例如 group1/M00/00/02/wKg...jpg）
		for _, term := range terms {
			normRel := NormalizeFastDFSRelPath(term)
			if normRel != "" && normRel != "." && strings.Contains(normRel, "/") && !hasParentTraversal(normRel) {
				if candidate, vErr := ValidatePathWithinRoot(ap.Path, path.Join(ap.Path, normRel)); vErr == nil {
					qCand := shellQuote(candidate)
					sb.WriteString(fmt.Sprintf("if [ -f %s ]; then stat -c \"f|%%Y|%%s|%s\" -- %s 2>/dev/null; fi\n", qCand, strings.ReplaceAll(candidate, `"`, `\"`), qCand))
				}
			}
		}

		// 2. 在受限深度内用 find -iname 过滤匹配多词（最多取 limit+1 条）
		var exprParts []string
		for _, term := range terms {
			normRel := NormalizeFastDFSRelPath(term)
			if normRel == "" || normRel == "." {
				normRel = term
			}
			pat := "*" + escapeFindPattern(normRel) + "*"
			// 若含斜杠则按完整路径匹配 -ipath，否则按文件名匹配 -iname
			if strings.Contains(normRel, "/") {
				exprParts = append(exprParts, "-ipath "+shellQuote(pat))
			} else {
				exprParts = append(exprParts, "-iname "+shellQuote(pat))
			}
		}
		expr := strings.Join(exprParts, " -o ")
		sb.WriteString(fmt.Sprintf("run_t 12 find %s -maxdepth 4 -type f \\( %s \\) -printf \"f|%%T@|%%s|%%p\\n\" 2>/dev/null | head -n %d\n", qTarget, expr, limit+1))
	}

	out, err := am.pool.RunCommand(cfg, sb.String(), 20*time.Second)
	if err != nil {
		return nil, fmt.Errorf("浏览或检索附件目录失败: %w", err)
	}
	return ParseBrowseOutput(ap.Path, cleanSub, cleanQuery, out, limit, time.Now())
}

// ParseBrowseOutput 解析 BrowseOrSearch 返回的目录/搜索条目
func ParseBrowseOutput(rootPath, subPath, query, raw string, limit int, now time.Time) (*AttachmentBrowseResult, error) {
	currentPath, cleanSub, err := ResolveSubPath(rootPath, subPath)
	if err != nil {
		return nil, err
	}

	res := &AttachmentBrowseResult{
		RootPath:    path.Clean(rootPath),
		CurrentPath: currentPath,
		SubPath:     cleanSub,
		Query:       query,
		Items:       make([]AttachmentFileItem, 0),
	}

	seenPaths := make(map[string]struct{})
	scanner := bufio.NewScanner(strings.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "ERR:") {
			switch line {
			case "ERR:ROOT_MISSING":
				return nil, fmt.Errorf("附件根目录 [%s] 在目标主机上不存在", res.RootPath)
			case "ERR:DIR_MISSING", "ERR:NOT_DIR":
				return nil, fmt.Errorf("目录 [%s] 不存在或不是有效目录", currentPath)
			case "ERR:SYMLINK_ESCAPE":
				return nil, errors.New("目标路径存在符号链接越权跳转，已拒绝访问")
			default:
				return nil, errors.New(line)
			}
		}

		item, ok := parseTypedEntryLine(line, res.RootPath, now)
		if !ok {
			continue
		}
		if _, exists := seenPaths[item.Path]; exists {
			continue
		}
		seenPaths[item.Path] = struct{}{}
		res.Items = append(res.Items, item)
	}

	if limit > 0 && len(res.Items) > limit {
		res.Truncated = true
		res.Items = res.Items[:limit]
	}

	// 目录排前面按名称升序；文件排后面按修改时间倒序（搜索结果全是文件，自然按最新修改排序）
	sort.Slice(res.Items, func(i, j int) bool {
		if res.Items[i].Type != res.Items[j].Type {
			return res.Items[i].Type == "dir"
		}
		if res.Items[i].Type == "dir" {
			return res.Items[i].Name < res.Items[j].Name
		}
		if !res.Items[i].ModTime.Equal(res.Items[j].ModTime) {
			return res.Items[i].ModTime.After(res.Items[j].ModTime)
		}
		return res.Items[i].Name < res.Items[j].Name
	})

	return res, nil
}

// StreamDownload 通过 SSH 通道将目标附件流式传输给 HTTP 客户端（零内存大缓存）
func (am *AttachmentManager) StreamDownload(cfg config.ServerConfig, rootPath, targetPath string, inline bool, c *gin.Context) (string, int64, error) {
	return am.StreamAttachmentToConsumer(cfg, rootPath, targetPath, func(fileName string, fileSize int64, src io.Reader) (int64, error) {
		contentType := detectMimeType(fileName)
		dispositionType := "attachment"
		if inline {
			dispositionType = "inline"
		}

		c.Header("Content-Type", contentType)
		if fileSize >= 0 {
			c.Header("Content-Length", strconv.FormatInt(fileSize, 10))
		}
		c.Header("Content-Disposition", fmt.Sprintf("%s; filename*=UTF-8''%s", dispositionType, url.PathEscape(fileName)))
		c.Header("X-Content-Type-Options", "nosniff")
		c.Status(200)
		return io.Copy(c.Writer, src)
	})
}

// StreamAttachmentToConsumer 校验受管附件根目录权限后将附件流交由 consume 消费
func (am *AttachmentManager) StreamAttachmentToConsumer(
	cfg config.ServerConfig,
	rootPath string,
	targetPath string,
	consume func(fileName string, fileSize int64, src io.Reader) (int64, error),
) (string, int64, error) {
	if consume == nil {
		return "", 0, errors.New("缺少流消费回调")
	}
	ap, cleanTarget, err := ValidateAttachmentTarget(cfg, rootPath, targetPath)
	if err != nil {
		return "", 0, err
	}

	checkCmd := fmt.Sprintf(
		`REAL_ROOT=$(readlink -f -- %s 2>/dev/null) || { echo "ERR:ROOT_MISSING"; exit 0; }
REAL_TARGET=$(readlink -f -- %s 2>/dev/null) || { echo "ERR:NOT_FOUND"; exit 0; }
case "$REAL_TARGET" in
  "$REAL_ROOT"/*) ;;
  *) [ "$REAL_ROOT" = "/" ] || { echo "ERR:SYMLINK_ESCAPE"; exit 0; } ;;
esac
[ -f "$REAL_TARGET" ] && [ -r "$REAL_TARGET" ] || { echo "ERR:NOT_READABLE"; exit 0; }
SIZE=$(stat -c "%%s" -- "$REAL_TARGET" 2>/dev/null || wc -c < "$REAL_TARGET")
printf "OK|%%s|%%s\n" "$SIZE" "$REAL_TARGET"`,
		shellQuote(ap.Path),
		shellQuote(cleanTarget),
	)

	metaOut, err := am.pool.RunCommand(cfg, checkCmd, 10*time.Second)
	if err != nil {
		return "", 0, fmt.Errorf("校验附件文件状态失败: %w", err)
	}
	metaLine := strings.TrimSpace(metaOut)
	if strings.HasPrefix(metaLine, "ERR:") {
		switch metaLine {
		case "ERR:ROOT_MISSING":
			return "", 0, fmt.Errorf("附件根目录 [%s] 不存在", ap.Path)
		case "ERR:NOT_FOUND":
			return "", 0, fmt.Errorf("附件文件 [%s] 不存在", cleanTarget)
		case "ERR:SYMLINK_ESCAPE":
			return "", 0, errors.New("检测到符号链接越权路径，已拦截下载")
		default:
			return "", 0, fmt.Errorf("附件文件不可读或不是普通文件: %s", cleanTarget)
		}
	}
	parts := strings.SplitN(metaLine, "|", 3)
	if len(parts) < 3 || parts[0] != "OK" {
		return "", 0, fmt.Errorf("获取附件元数据失败: %s", metaLine)
	}
	fileSize, _ := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
	realTarget := strings.TrimSpace(parts[2])

	return am.streamRemoteFileToConsumer(cfg, cleanTarget, realTarget, fileSize, consume)
}

// StreamAttachmentDirDownload 将受管附件目录下的某个子目录打包为标准 ZIP 并流式传输给 HTTP 客户端
func (am *AttachmentManager) StreamAttachmentDirDownload(cfg config.ServerConfig, rootPath, targetDir string, c *gin.Context) (string, int64, error) {
	return am.StreamAttachmentDirToZip(cfg, rootPath, targetDir, func(archiveName string, writeZip func(dst io.Writer) (int64, error)) (int64, error) {
		c.Header("Content-Type", "application/zip")
		c.Header("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(archiveName)))
		c.Header("X-Content-Type-Options", "nosniff")
		c.Status(200)
		return writeZip(c.Writer)
	})
}

// StreamAttachmentDirToZip 校验受管附件根目录权限后将目标子目录流式打包为标准 ZIP
func (am *AttachmentManager) StreamAttachmentDirToZip(
	cfg config.ServerConfig,
	rootPath string,
	targetDir string,
	consume func(archiveName string, writeZip func(dst io.Writer) (int64, error)) (int64, error),
) (string, int64, error) {
	ap, cleanTarget, err := ValidateAttachmentTarget(cfg, rootPath, targetDir)
	if err != nil {
		return "", 0, err
	}
	if cleanTarget == "/" {
		return "", 0, errors.New("安全保护：禁止打包下载系统根目录 /")
	}

	checkCmd := fmt.Sprintf(
		`REAL_ROOT=$(readlink -f -- %s 2>/dev/null) || { echo "ERR:ROOT_MISSING"; exit 0; }
REAL_TARGET=$(readlink -f -- %s 2>/dev/null) || { echo "ERR:NOT_FOUND"; exit 0; }
case "$REAL_TARGET" in
  "$REAL_ROOT"|"$REAL_ROOT"/*) ;;
  *) [ "$REAL_ROOT" = "/" ] || { echo "ERR:SYMLINK_ESCAPE"; exit 0; } ;;
esac
[ -d "$REAL_TARGET" ] && [ -r "$REAL_TARGET" ] || { echo "ERR:NOT_DIR"; exit 0; }
echo "OK"`,
		shellQuote(ap.Path),
		shellQuote(cleanTarget),
	)

	metaOut, err := am.pool.RunCommand(cfg, checkCmd, 10*time.Second)
	if err != nil {
		return "", 0, fmt.Errorf("校验附件目录状态失败: %w", err)
	}
	metaLine := strings.TrimSpace(metaOut)
	if strings.HasPrefix(metaLine, "ERR:") {
		switch metaLine {
		case "ERR:ROOT_MISSING":
			return "", 0, fmt.Errorf("附件根目录 [%s] 不存在", ap.Path)
		case "ERR:NOT_FOUND":
			return "", 0, fmt.Errorf("目标目录 [%s] 不存在", cleanTarget)
		case "ERR:SYMLINK_ESCAPE":
			return "", 0, errors.New("检测到符号链接越权路径，已拦截打包下载")
		default:
			return "", 0, fmt.Errorf("目标路径不是可读目录: %s", cleanTarget)
		}
	}

	baseDir := path.Dir(cleanTarget)
	dirName := path.Base(cleanTarget)
	written, err := am.StreamBatchToZipConsumer(cfg, baseDir, []string{dirName}, consume)
	return cleanTarget, written, err
}

func detectMimeType(fileName string) string {
	ext := strings.ToLower(path.Ext(fileName))
	switch ext {
	case ".log", ".txt", ".text", ".conf", ".ini", ".yml", ".yaml", ".md", ".markdown", ".csv", ".tsv", ".properties", ".env", ".sh", ".sql":
		return "text/plain; charset=utf-8"
	case ".xml", ".xsd", ".pom", ".xhtml":
		return "application/xml; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".pdf":
		return "application/pdf"
	case ".json":
		return "application/json; charset=utf-8"
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case ".xls":
		return "application/vnd.ms-excel"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".doc":
		return "application/msword"
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return "application/octet-stream"
}

func parseFileLine(line, rootPath string, now time.Time) (AttachmentFileItem, bool) {
	parts := strings.SplitN(line, "|", 3)
	if len(parts) < 3 {
		return AttachmentFileItem{}, false
	}
	return buildFileItem("file", parts[0], parts[1], parts[2], rootPath, now)
}

func parseTypedEntryLine(line, rootPath string, now time.Time) (AttachmentFileItem, bool) {
	parts := strings.SplitN(line, "|", 4)
	if len(parts) < 4 {
		return AttachmentFileItem{}, false
	}
	itemType := "file"
	if parts[0] == "d" {
		itemType = "dir"
	}
	return buildFileItem(itemType, parts[1], parts[2], parts[3], rootPath, now)
}

func buildFileItem(itemType, epochStr, sizeStr, rawPath, rootPath string, now time.Time) (AttachmentFileItem, bool) {
	cleanRoot := path.Clean(rootPath)
	cleanPath := path.Clean(strings.TrimSpace(rawPath))
	if cleanPath == "" || cleanPath == "." {
		return AttachmentFileItem{}, false
	}
	epochFloat, err := strconv.ParseFloat(strings.TrimSpace(epochStr), 64)
	if err != nil {
		epochFloat = 0
	}
	modTime := time.Unix(int64(epochFloat), 0)
	sizeBytes, _ := strconv.ParseInt(strings.TrimSpace(sizeStr), 10, 64)
	if itemType == "dir" {
		sizeBytes = 0
	}

	rel := strings.TrimPrefix(cleanPath, cleanRoot)
	rel = strings.TrimPrefix(rel, "/")
	name := path.Base(cleanPath)
	ext := ""
	if itemType == "file" {
		ext = strings.ToLower(path.Ext(name))
	}

	age := now.Sub(modTime)
	isToday := modTime.Year() == now.Year() && modTime.YearDay() == now.YearDay()

	sizeHuman := "-"
	if itemType == "file" {
		sizeHuman = formatBytes(sizeBytes)
	}

	return AttachmentFileItem{
		Name:       name,
		Path:       cleanPath,
		RelPath:    rel,
		RootPath:   cleanRoot,
		Type:       itemType,
		SizeBytes:  sizeBytes,
		SizeHuman:  sizeHuman,
		ModTime:    modTime,
		ModTimeStr: modTime.Format("2006-01-02 15:04:05"),
		AgeHuman:   formatAge(age),
		IsToday:    isToday,
		Ext:        ext,
	}, true
}

func formatBytes(bytes int64) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	}
	div := float64(1024)
	if float64(bytes) < div*1024 {
		return fmt.Sprintf("%.2f KB", float64(bytes)/div)
	}
	div *= 1024
	if float64(bytes) < div*1024 {
		return fmt.Sprintf("%.2f MB", float64(bytes)/div)
	}
	div *= 1024
	if float64(bytes) < div*1024 {
		return fmt.Sprintf("%.2f GB", float64(bytes)/div)
	}
	div *= 1024
	return fmt.Sprintf("%.2f TB", float64(bytes)/div)
}

func formatAge(d time.Duration) string {
	if d < 0 {
		return "刚刚"
	}
	if d < time.Minute {
		return "刚刚"
	}
	if d < time.Hour {
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%.1f 小时前", d.Hours())
	}
	return fmt.Sprintf("%.1f 天前", d.Hours()/24)
}
