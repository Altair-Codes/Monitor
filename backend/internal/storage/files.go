package storage

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"monitor-server/internal/config"
)

// ServerFileEntry 描述服务器任意目录下的单条文件或文件夹记录
type ServerFileEntry struct {
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	RelPath    string    `json:"relPath,omitempty"`
	Type       string    `json:"type"` // "dir" | "file" | "link"
	Mode       string    `json:"mode"`
	Owner      string    `json:"owner"`
	SizeBytes  int64     `json:"sizeBytes"`
	SizeHuman  string    `json:"sizeHuman"`
	ModTime    time.Time `json:"modTime"`
	ModTimeStr string    `json:"modTimeStr"`
	LinkTarget string    `json:"linkTarget,omitempty"`
	Ext        string    `json:"ext"`
	CanDelete  bool      `json:"canDelete"`
}

// ServerFileListResult 描述一次目录列举响应
type ServerFileListResult struct {
	Path       string            `json:"path"`
	ParentPath string            `json:"parentPath"`
	ShowHidden bool              `json:"showHidden"`
	Truncated  bool              `json:"truncated"`
	Entries    []ServerFileEntry `json:"entries"`
}

// ServerFileSearchResult 描述一次服务器文件名搜索响应
type ServerFileSearchResult struct {
	Path       string            `json:"path"`
	Query      string            `json:"query"`
	Recursive  bool              `json:"recursive"`
	ShowHidden bool              `json:"showHidden"`
	MaxDepth   int               `json:"maxDepth"`
	Truncated  bool              `json:"truncated"`
	TimedOut   bool              `json:"timedOut"`
	Entries    []ServerFileEntry `json:"entries"`
}

// BatchDeleteFailure 描述批量删除中单个失败条目
type BatchDeleteFailure struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// BatchDeleteResult 描述批量删除执行结果
type BatchDeleteResult struct {
	BaseDir string               `json:"baseDir"`
	Deleted []string             `json:"deleted"`
	Missing []string             `json:"missing,omitempty"`
	Failed  []BatchDeleteFailure `json:"failed,omitempty"`
}

// ValidateAbsoluteDirPath 校验并规范化服务器绝对路径（禁止空字节和 .. 跳转）
func ValidateAbsoluteDirPath(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", errors.New("路径不能为空")
	}
	if strings.ContainsRune(raw, '\x00') {
		return "", errors.New("路径包含非法空字符")
	}
	if hasParentTraversal(raw) {
		return "", errors.New("拒绝包含上级目录跳转(..)的路径")
	}
	clean := path.Clean(strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/")))
	if !strings.HasPrefix(clean, "/") {
		return "", errors.New("必须使用以 / 开头的绝对路径")
	}
	return clean, nil
}

// ValidateUploadFileName 校验上传/新建目录时的单层名称，防止路径注入
func ValidateUploadFileName(name string) (string, error) {
	clean := strings.TrimSpace(name)
	if clean == "" || clean == "." || clean == ".." {
		return "", errors.New("名称不能为空或为保留目录名")
	}
	if strings.ContainsRune(clean, '\x00') || strings.ContainsAny(clean, `/\`) {
		return "", errors.New("名称不能包含斜杠或空字符")
	}
	return clean, nil
}

// ValidateDeletablePath 删除前的硬核安全校验与双重确认口令核验
func ValidateDeletablePath(targetPath, confirmName string) (string, error) {
	clean, err := ValidateAbsoluteDirPath(targetPath)
	if err != nil {
		return "", err
	}
	if clean == "/" {
		return "", errors.New("安全保护：禁止删除系统根目录 /")
	}
	trimmed := strings.TrimPrefix(clean, "/")
	segs := strings.Split(trimmed, "/")
	if len(segs) <= 1 {
		return "", fmt.Errorf("安全保护：禁止直接删除一级系统或挂载根目录 [%s]", clean)
	}
	base := path.Base(clean)
	if strings.TrimSpace(confirmName) != base {
		return "", fmt.Errorf("双重确认名称不匹配：需输入 [%s] 才可执行删除", base)
	}
	return clean, nil
}

var (
	reChmodMode = regexp.MustCompile(`^[0-7]{3,4}$`)
	reOwnerSpec = regexp.MustCompile(`^[a-zA-Z0-9._-]+(:[a-zA-Z0-9._-]*)?$`)
)

// ValidateMutablePath 校验文件/目录重命名与权限修改路径（禁止 / 及一级顶层系统目录）
func ValidateMutablePath(targetPath string) (string, error) {
	clean, err := ValidateAbsoluteDirPath(targetPath)
	if err != nil {
		return "", err
	}
	if clean == "/" {
		return "", errors.New("安全保护：禁止直接修改系统根目录或一级顶层目录")
	}
	trimmed := strings.TrimPrefix(clean, "/")
	segs := strings.Split(trimmed, "/")
	if len(segs) <= 1 {
		return "", errors.New("安全保护：禁止直接修改系统根目录或一级顶层目录")
	}
	return clean, nil
}

// ValidateChmodMode 校验八进制权限字符串（仅允许 3~4 位 0-7 数字，如 644 / 0755）
func ValidateChmodMode(mode string) (string, error) {
	clean := strings.TrimSpace(mode)
	if !reChmodMode.MatchString(clean) {
		return "", fmt.Errorf("非法权限模式 [%s]：仅支持 3~4 位八进制数字（例如 644、755）", clean)
	}
	return clean, nil
}

// ValidateOwnerSpec 校验属主规格（允许为空，非空时匹配 user 或 user:group）
func ValidateOwnerSpec(owner string) (string, error) {
	clean := strings.TrimSpace(owner)
	if clean == "" {
		return "", nil
	}
	if !reOwnerSpec.MatchString(clean) {
		return "", fmt.Errorf("非法属主格式 [%s]：仅支持 user 或 user:group 格式", clean)
	}
	return clean, nil
}

// ValidateBatchDownloadPaths 校验批量打包下载基准目录与单层文件名列表
func ValidateBatchDownloadPaths(baseDir string, names []string) (string, []string, error) {
	cleanBase, err := ValidateAbsoluteDirPath(baseDir)
	if err != nil {
		return "", nil, err
	}
	if len(names) == 0 {
		return "", nil, errors.New("请至少选择一个文件或目录进行打包下载")
	}
	if len(names) > 200 {
		return "", nil, errors.New("单次批量下载最多支持 200 项，请分批勾选")
	}
	seen := make(map[string]bool, len(names))
	cleaned := make([]string, 0, len(names))
	for _, raw := range names {
		cleanName, err := ValidateUploadFileName(raw)
		if err != nil {
			return "", nil, fmt.Errorf("非法选中项 [%s]: %w", raw, err)
		}
		if !seen[cleanName] {
			seen[cleanName] = true
			cleaned = append(cleaned, cleanName)
		}
	}
	return cleanBase, cleaned, nil
}

// ValidateBatchDeletePaths 校验批量删除基准目录、单层文件名列表与双重确认口令
func ValidateBatchDeletePaths(baseDir string, names []string, confirmToken string) (string, []string, error) {
	cleanBase, err := ValidateAbsoluteDirPath(baseDir)
	if err != nil {
		return "", nil, err
	}
	if cleanBase == "/" {
		return "", nil, errors.New("安全保护：禁止直接删除系统根目录 / 下的一级目录")
	}
	if len(names) == 0 {
		return "", nil, errors.New("请至少选择一个文件或目录进行批量删除")
	}
	if len(names) > 200 {
		return "", nil, errors.New("单次批量删除最多支持 200 项，请分批勾选")
	}
	seen := make(map[string]bool, len(names))
	cleaned := make([]string, 0, len(names))
	for _, raw := range names {
		cleanName, err := ValidateUploadFileName(raw)
		if err != nil {
			return "", nil, fmt.Errorf("非法选中项 [%s]: %w", raw, err)
		}
		if !seen[cleanName] {
			seen[cleanName] = true
			cleaned = append(cleaned, cleanName)
		}
	}
	for _, cleanName := range cleaned {
		target := path.Join(cleanBase, cleanName)
		if _, err := ValidateDeletablePath(target, cleanName); err != nil {
			return "", nil, err
		}
	}
	expectedToken := fmt.Sprintf("DELETE %d", len(cleaned))
	if strings.TrimSpace(confirmToken) != expectedToken {
		return "", nil, fmt.Errorf("双重确认口令不匹配：需输入 [%s] 才可执行批量删除", expectedToken)
	}
	return cleanBase, cleaned, nil
}

// ListDirectory 读取服务器指定目录下的第一层文件与子目录
func (am *AttachmentManager) ListDirectory(cfg config.ServerConfig, dirPath string, showHidden bool, limit int) (*ServerFileListResult, error) {
	if strings.TrimSpace(dirPath) == "" {
		dirPath = "/"
	}
	cleanDir, err := ValidateAbsoluteDirPath(dirPath)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 500
	}
	if limit > 2000 {
		limit = 2000
	}

	hiddenClause := ""
	if !showHidden {
		hiddenClause = " ! -name '.*'"
	}
	qDir := shellQuote(cleanDir)

	cmd := fmt.Sprintf(
		`[ -d %s ] || { echo "ERR:NOT_DIR"; exit 0; }
[ -r %s ] || { echo "ERR:NOT_READABLE"; exit 0; }
find %s -mindepth 1 -maxdepth 1%s -printf "%%y|%%M|%%u:%%g|%%s|%%T@|%%l|%%p\n" 2>/dev/null | head -n %d`,
		qDir, qDir, qDir, hiddenClause, limit+1,
	)

	out, err := am.pool.RunCommand(cfg, cmd, 20*time.Second)
	if err != nil {
		return nil, fmt.Errorf("读取目录列表失败: %w", err)
	}
	return ParseDirectoryListOutput(cleanDir, showHidden, out, limit)
}

// ParseDirectoryListOutput 解析 find 输出为结构化目录项
func ParseDirectoryListOutput(dirPath string, showHidden bool, raw string, limit int) (*ServerFileListResult, error) {
	cleanDir, err := ValidateAbsoluteDirPath(dirPath)
	if err != nil {
		return nil, err
	}
	parent := ""
	if cleanDir != "/" {
		parent = path.Dir(cleanDir)
	}

	res := &ServerFileListResult{
		Path:       cleanDir,
		ParentPath: parent,
		ShowHidden: showHidden,
		Entries:    make([]ServerFileEntry, 0),
	}

	scanner := bufio.NewScanner(strings.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "ERR:") {
			switch line {
			case "ERR:NOT_DIR":
				return nil, fmt.Errorf("目录 [%s] 不存在或不是目录", cleanDir)
			case "ERR:NOT_READABLE":
				return nil, fmt.Errorf("当前 SSH 用户无权限读取目录 [%s]", cleanDir)
			default:
				return nil, errors.New(line)
			}
		}

		parts := strings.SplitN(line, "|", 7)
		if len(parts) < 7 {
			continue
		}
		rawType := parts[0]
		mode := parts[1]
		owner := parts[2]
		sizeBytes, _ := strconv.ParseInt(strings.TrimSpace(parts[3]), 10, 64)
		epochFloat, _ := strconv.ParseFloat(strings.TrimSpace(parts[4]), 64)
		linkTarget := strings.TrimSpace(parts[5])
		fullPath := path.Clean(strings.TrimSpace(parts[6]))
		if fullPath == "" || fullPath == "." {
			continue
		}

		entryType := "file"
		switch rawType {
		case "d":
			entryType = "dir"
			sizeBytes = 0
		case "l":
			entryType = "link"
		}

		name := path.Base(fullPath)
		ext := ""
		sizeHuman := "-"
		if entryType == "file" {
			ext = strings.ToLower(path.Ext(name))
			sizeHuman = formatBytes(sizeBytes)
		} else if entryType == "link" {
			sizeHuman = "软链"
		}

		modTime := time.Unix(int64(epochFloat), 0)
		_, delErr := ValidateDeletablePath(fullPath, name)

		res.Entries = append(res.Entries, ServerFileEntry{
			Name:       name,
			Path:       fullPath,
			Type:       entryType,
			Mode:       mode,
			Owner:      owner,
			SizeBytes:  sizeBytes,
			SizeHuman:  sizeHuman,
			ModTime:    modTime,
			ModTimeStr: modTime.Format("2006-01-02 15:04:05"),
			LinkTarget: linkTarget,
			Ext:        ext,
			CanDelete:  delErr == nil,
		})
	}

	if limit > 0 && len(res.Entries) > limit {
		res.Truncated = true
		res.Entries = res.Entries[:limit]
	}

	// 目录排最前，其次软链与普通文件，组内按名称忽略大小写升序
	sort.Slice(res.Entries, func(i, j int) bool {
		ri := entrySortRank(res.Entries[i].Type)
		rj := entrySortRank(res.Entries[j].Type)
		if ri != rj {
			return ri < rj
		}
		li := strings.ToLower(res.Entries[i].Name)
		lj := strings.ToLower(res.Entries[j].Name)
		if li != lj {
			return li < lj
		}
		return res.Entries[i].Name < res.Entries[j].Name
	})

	return res, nil
}

func entrySortRank(t string) int {
	switch t {
	case "dir":
		return 0
	case "link":
		return 1
	default:
		return 2
	}
}

// BuildFileSearchCommand 构造安全、带超时和深度限制的 find 文件名搜索脚本
func BuildFileSearchCommand(cleanDir, query string, recursive, showHidden bool, maxDepth, limit int) (string, int, error) {
	terms := SplitSearchTerms(query)
	if len(terms) == 0 {
		return "", 0, errors.New("搜索关键词不能为空")
	}

	if limit <= 0 {
		limit = 300
	}
	if limit > 1000 {
		limit = 1000
	}

	depth := 1
	if recursive {
		depth = maxDepth
		if depth <= 0 {
			depth = 5
		}
		if depth > 8 {
			depth = 8
		}
		if cleanDir == "/" && depth > 3 {
			depth = 3
		}
	}

	var exprParts []string
	for _, term := range terms {
		cleanTerm := strings.TrimSpace(term)
		if cleanTerm == "" {
			continue
		}
		pat := "*" + escapeFindPattern(cleanTerm) + "*"
		if strings.Contains(cleanTerm, "/") {
			exprParts = append(exprParts, "-ipath "+shellQuote(pat))
		} else {
			exprParts = append(exprParts, "-iname "+shellQuote(pat))
		}
	}
	if len(exprParts) == 0 {
		return "", 0, errors.New("搜索关键词不能为空")
	}
	matchExpr := strings.Join(exprParts, " -o ")

	hiddenClause := ""
	if !showHidden {
		hiddenClause = " ! -name '.*'"
	}

	qDir := shellQuote(cleanDir)
	var sb strings.Builder
	sb.WriteString("HAS_TIMEOUT=0; if command -v timeout >/dev/null 2>&1; then HAS_TIMEOUT=1; fi\n")
	sb.WriteString(fmt.Sprintf("[ -d %s ] || { echo \"ERR:NOT_DIR\"; exit 0; }\n", qDir))
	sb.WriteString(fmt.Sprintf("[ -r %s ] || { echo \"ERR:NOT_READABLE\"; exit 0; }\n", qDir))

	prunePrefix := ""
	if recursive && cleanDir == "/" {
		prunePrefix = `\( -path '/proc' -o -path '/sys' -o -path '/dev' -o -path '/run' \) -prune -o `
	}

	findCore := fmt.Sprintf(
		`find %s -mindepth 1 -maxdepth %d %s\( %s \)%s -printf "%%y|%%M|%%u:%%g|%%s|%%T@|%%l|%%p\n" 2>/dev/null`,
		qDir, depth, prunePrefix, matchExpr, hiddenClause,
	)

	// 利用临时状态码识别 timeout 124，同时截断前 limit+1 条以检测截断态
	sb.WriteString("if [ \"$HAS_TIMEOUT\" = \"1\" ]; then\n")
	sb.WriteString(fmt.Sprintf("  timeout 12 sh -c %s | head -n %d\n", shellQuote(findCore), limit+1))
	sb.WriteString("else\n")
	sb.WriteString(fmt.Sprintf("  %s | head -n %d\n", findCore, limit+1))
	sb.WriteString("fi\n")

	return sb.String(), depth, nil
}

// SearchDirectoryFiles 在指定目录（可选递归子目录）按文件名多关键词搜索
func (am *AttachmentManager) SearchDirectoryFiles(cfg config.ServerConfig, dirPath, query string, recursive, showHidden bool, maxDepth, limit int) (*ServerFileSearchResult, error) {
	if strings.TrimSpace(dirPath) == "" {
		dirPath = "/"
	}
	cleanDir, err := ValidateAbsoluteDirPath(dirPath)
	if err != nil {
		return nil, err
	}
	cleanQuery := strings.TrimSpace(query)
	if cleanQuery == "" {
		return nil, errors.New("请输入要搜索的文件名称")
	}
	if limit <= 0 {
		limit = 300
	}
	if limit > 1000 {
		limit = 1000
	}

	cmd, effectiveDepth, err := BuildFileSearchCommand(cleanDir, cleanQuery, recursive, showHidden, maxDepth, limit)
	if err != nil {
		return nil, err
	}

	out, err := am.pool.RunCommand(cfg, cmd, 20*time.Second)
	if err != nil {
		return nil, fmt.Errorf("搜索服务器文件失败: %w", err)
	}
	return ParseFileSearchOutput(cleanDir, cleanQuery, recursive, showHidden, effectiveDepth, out, limit)
}

func hasHiddenRelSegment(relPath string) bool {
	if relPath == "" {
		return false
	}
	for _, seg := range strings.Split(relPath, "/") {
		if strings.HasPrefix(seg, ".") && seg != "." && seg != ".." {
			return true
		}
	}
	return false
}

// ParseFileSearchOutput 解析 SearchDirectoryFiles 的 find 输出
func ParseFileSearchOutput(dirPath, query string, recursive, showHidden bool, maxDepth int, raw string, limit int) (*ServerFileSearchResult, error) {
	cleanDir, err := ValidateAbsoluteDirPath(dirPath)
	if err != nil {
		return nil, err
	}

	res := &ServerFileSearchResult{
		Path:       cleanDir,
		Query:      strings.TrimSpace(query),
		Recursive:  recursive,
		ShowHidden: showHidden,
		MaxDepth:   maxDepth,
		Entries:    make([]ServerFileEntry, 0),
	}

	seen := make(map[string]struct{})
	scanner := bufio.NewScanner(strings.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if line == "===SEARCH_TIMEOUT===" {
			res.TimedOut = true
			continue
		}
		if strings.HasPrefix(line, "ERR:") {
			switch line {
			case "ERR:NOT_DIR":
				return nil, fmt.Errorf("目录 [%s] 不存在或不是目录", cleanDir)
			case "ERR:NOT_READABLE":
				return nil, fmt.Errorf("当前 SSH 用户无权限读取目录 [%s]", cleanDir)
			default:
				return nil, errors.New(line)
			}
		}

		parts := strings.SplitN(line, "|", 7)
		if len(parts) < 7 {
			continue
		}
		rawType := parts[0]
		mode := parts[1]
		owner := parts[2]
		sizeBytes, _ := strconv.ParseInt(strings.TrimSpace(parts[3]), 10, 64)
		epochFloat, _ := strconv.ParseFloat(strings.TrimSpace(parts[4]), 64)
		linkTarget := strings.TrimSpace(parts[5])
		fullPath := path.Clean(strings.TrimSpace(parts[6]))
		if fullPath == "" || fullPath == "." || fullPath == cleanDir {
			continue
		}
		if _, dup := seen[fullPath]; dup {
			continue
		}

		relPath := strings.TrimPrefix(fullPath, cleanDir)
		relPath = strings.TrimPrefix(relPath, "/")
		if !showHidden && hasHiddenRelSegment(relPath) {
			continue
		}
		seen[fullPath] = struct{}{}

		entryType := "file"
		switch rawType {
		case "d":
			entryType = "dir"
			sizeBytes = 0
		case "l":
			entryType = "link"
		}

		name := path.Base(fullPath)
		ext := ""
		sizeHuman := "-"
		if entryType == "file" {
			ext = strings.ToLower(path.Ext(name))
			sizeHuman = formatBytes(sizeBytes)
		} else if entryType == "link" {
			sizeHuman = "软链"
		}

		modTime := time.Unix(int64(epochFloat), 0)
		_, delErr := ValidateDeletablePath(fullPath, name)

		res.Entries = append(res.Entries, ServerFileEntry{
			Name:       name,
			Path:       fullPath,
			RelPath:    relPath,
			Type:       entryType,
			Mode:       mode,
			Owner:      owner,
			SizeBytes:  sizeBytes,
			SizeHuman:  sizeHuman,
			ModTime:    modTime,
			ModTimeStr: modTime.Format("2006-01-02 15:04:05"),
			LinkTarget: linkTarget,
			Ext:        ext,
			CanDelete:  delErr == nil,
		})
	}

	sort.Slice(res.Entries, func(i, j int) bool {
		ri := entrySortRank(res.Entries[i].Type)
		rj := entrySortRank(res.Entries[j].Type)
		if ri != rj {
			return ri < rj
		}
		li := strings.ToLower(res.Entries[i].RelPath)
		lj := strings.ToLower(res.Entries[j].RelPath)
		if li != lj {
			return li < lj
		}
		return res.Entries[i].Path < res.Entries[j].Path
	})

	if limit > 0 && len(res.Entries) > limit {
		res.Truncated = true
		res.Entries = res.Entries[:limit]
	}

	return res, nil
}

// StreamFileDownload 流式下载或预览服务器上的任意可读普通文件
func (am *AttachmentManager) StreamFileDownload(cfg config.ServerConfig, targetPath string, inline bool, c *gin.Context) (string, int64, error) {
	return am.StreamFileToConsumer(cfg, targetPath, func(fileName string, fileSize int64, src io.Reader) (int64, error) {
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

// StreamFileToConsumer 校验远程普通文件后启动 SSH 读取流，交由 consume 消费数据流
func (am *AttachmentManager) StreamFileToConsumer(
	cfg config.ServerConfig,
	targetPath string,
	consume func(fileName string, fileSize int64, src io.Reader) (int64, error),
) (string, int64, error) {
	cleanTarget, err := ValidateAbsoluteDirPath(targetPath)
	if err != nil {
		return "", 0, err
	}

	checkCmd := fmt.Sprintf(
		`REAL_TARGET=$(readlink -f -- %s 2>/dev/null) || { echo "ERR:NOT_FOUND"; exit 0; }
[ -f "$REAL_TARGET" ] && [ -r "$REAL_TARGET" ] || { echo "ERR:NOT_READABLE"; exit 0; }
SIZE=$(stat -c "%%s" -- "$REAL_TARGET" 2>/dev/null || wc -c < "$REAL_TARGET")
printf "OK|%%s|%%s\n" "$SIZE" "$REAL_TARGET"`,
		shellQuote(cleanTarget),
	)

	metaOut, err := am.pool.RunCommand(cfg, checkCmd, 10*time.Second)
	if err != nil {
		return "", 0, fmt.Errorf("校验文件状态失败: %w", err)
	}
	metaLine := strings.TrimSpace(metaOut)
	if strings.HasPrefix(metaLine, "ERR:") {
		switch metaLine {
		case "ERR:NOT_FOUND":
			return "", 0, fmt.Errorf("目标文件 [%s] 不存在", cleanTarget)
		default:
			return "", 0, fmt.Errorf("目标路径不是可读普通文件: %s", cleanTarget)
		}
	}
	parts := strings.SplitN(metaLine, "|", 3)
	if len(parts) < 3 || parts[0] != "OK" {
		return "", 0, fmt.Errorf("获取文件元数据失败: %s", metaLine)
	}
	fileSize, _ := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
	realTarget := strings.TrimSpace(parts[2])

	return am.streamRemoteFileToConsumer(cfg, cleanTarget, realTarget, fileSize, consume)
}

func (am *AttachmentManager) streamRemoteFileToConsumer(
	cfg config.ServerConfig,
	cleanTarget string,
	realTarget string,
	fileSize int64,
	consume func(fileName string, fileSize int64, src io.Reader) (int64, error),
) (string, int64, error) {
	if consume == nil {
		return "", 0, errors.New("缺少流消费回调")
	}

	client, err := am.pool.GetClient(cfg)
	if err != nil {
		return "", 0, err
	}
	session, err := client.NewSession()
	if err != nil {
		return "", 0, fmt.Errorf("创建 SSH 文件传输会话失败: %w", err)
	}
	defer session.Close()

	stdoutPipe, err := session.StdoutPipe()
	if err != nil {
		return "", 0, fmt.Errorf("建立 SSH 输出管道失败: %w", err)
	}
	var errBuf bytes.Buffer
	session.Stderr = &errBuf

	if err := session.Start("cat -- " + shellQuote(realTarget)); err != nil {
		return "", 0, fmt.Errorf("启动远程文件读取失败: %w", err)
	}

	fileName := path.Base(cleanTarget)
	written, consumeErr := consume(fileName, fileSize, stdoutPipe)
	waitErr := session.Wait()
	if consumeErr != nil {
		return cleanTarget, written, consumeErr
	}
	if waitErr != nil {
		return cleanTarget, written, fmt.Errorf("远程文件传输异常: %v (%s)", waitErr, strings.TrimSpace(errBuf.String()))
	}
	return cleanTarget, written, nil
}

// UploadFile 通过 SSH StdinPipe 将文件原子上传到服务器指定目录
func (am *AttachmentManager) UploadFile(cfg config.ServerConfig, destDir, fileName string, overwrite bool, reader io.Reader) (string, int64, error) {
	cleanDir, err := ValidateAbsoluteDirPath(destDir)
	if err != nil {
		return "", 0, err
	}
	cleanName, err := ValidateUploadFileName(fileName)
	if err != nil {
		return "", 0, err
	}
	finalPath := path.Join(cleanDir, cleanName)
	qDir := shellQuote(cleanDir)
	qFinal := shellQuote(finalPath)

	overwriteCheck := ""
	if !overwrite {
		overwriteCheck = fmt.Sprintf(`[ ! -e %s ] && [ ! -L %s ] || { echo "ERR:EXISTS"; exit 0; }`, qFinal, qFinal)
	}

	preCmd := fmt.Sprintf(
		`[ -d %s ] || { echo "ERR:DIR_NOT_FOUND"; exit 0; }
[ -w %s ] || { echo "ERR:DIR_NOT_WRITABLE"; exit 0; }
%s
echo "OK"`,
		qDir, qDir, overwriteCheck,
	)

	preOut, err := am.pool.RunCommand(cfg, preCmd, 10*time.Second)
	if err != nil {
		return "", 0, fmt.Errorf("检查上传目标目录失败: %w", err)
	}
	preLine := strings.TrimSpace(preOut)
	if strings.HasPrefix(preLine, "ERR:") {
		switch preLine {
		case "ERR:DIR_NOT_FOUND":
			return "", 0, fmt.Errorf("目标目录 [%s] 不存在", cleanDir)
		case "ERR:DIR_NOT_WRITABLE":
			return "", 0, fmt.Errorf("当前 SSH 用户无权限写入目录 [%s]", cleanDir)
		case "ERR:EXISTS":
			return "", 0, fmt.Errorf("文件 [%s] 已存在，如需覆盖请勾选允许覆盖", cleanName)
		default:
			return "", 0, errors.New(preLine)
		}
	}

	tmpPath := path.Join(cleanDir, fmt.Sprintf(".monitor_upload_%d_%s", time.Now().UnixNano(), cleanName))
	qTmp := shellQuote(tmpPath)

	client, err := am.pool.GetClient(cfg)
	if err != nil {
		return "", 0, err
	}
	session, err := client.NewSession()
	if err != nil {
		return "", 0, fmt.Errorf("创建上传 SSH 会话失败: %w", err)
	}
	defer session.Close()

	stdinPipe, err := session.StdinPipe()
	if err != nil {
		return "", 0, fmt.Errorf("建立上传管道失败: %w", err)
	}
	var errBuf bytes.Buffer
	session.Stderr = &errBuf

	remoteCmd := fmt.Sprintf("cat > %s && mv -f -- %s %s || { rm -f -- %s; exit 1; }", qTmp, qTmp, qFinal, qTmp)
	if err := session.Start(remoteCmd); err != nil {
		return "", 0, fmt.Errorf("启动远程文件写入失败: %w", err)
	}

	buf := make([]byte, 64*1024)
	written, copyErr := io.CopyBuffer(stdinPipe, reader, buf)
	closeErr := stdinPipe.Close()
	waitErr := session.Wait()

	if copyErr != nil || closeErr != nil || waitErr != nil {
		_, _ = am.pool.RunCommand(cfg, "rm -f -- "+qTmp, 5*time.Second)
		if copyErr != nil {
			return "", written, fmt.Errorf("上传数据流中断: %w", copyErr)
		}
		if closeErr != nil {
			return "", written, fmt.Errorf("关闭上传流失败: %w", closeErr)
		}
		return "", written, fmt.Errorf("远程落盘失败: %v (%s)", waitErr, strings.TrimSpace(errBuf.String()))
	}

	return finalPath, written, nil
}

// CreateDirectory 在指定父目录下新建子文件夹
func (am *AttachmentManager) CreateDirectory(cfg config.ServerConfig, parentDir, dirName string) (string, error) {
	cleanParent, err := ValidateAbsoluteDirPath(parentDir)
	if err != nil {
		return "", err
	}
	cleanName, err := ValidateUploadFileName(dirName)
	if err != nil {
		return "", err
	}
	target := path.Join(cleanParent, cleanName)
	qParent := shellQuote(cleanParent)
	qTarget := shellQuote(target)

	cmd := fmt.Sprintf(
		`[ -d %s ] || { echo "ERR:PARENT_NOT_FOUND"; exit 0; }
[ ! -e %s ] || { echo "ERR:ALREADY_EXISTS"; exit 0; }
mkdir -- %s && echo "OK"`,
		qParent, qTarget, qTarget,
	)

	out, err := am.pool.RunCommand(cfg, cmd, 10*time.Second)
	if err != nil {
		return "", fmt.Errorf("创建文件夹失败: %w", err)
	}
	line := strings.TrimSpace(out)
	switch line {
	case "OK":
		return target, nil
	case "ERR:PARENT_NOT_FOUND":
		return "", fmt.Errorf("父目录 [%s] 不存在", cleanParent)
	case "ERR:ALREADY_EXISTS":
		return "", fmt.Errorf("[%s] 已存在同名文件或文件夹", cleanName)
	default:
		return "", fmt.Errorf("创建文件夹失败: %s", line)
	}
}

// DeletePath 经过双重确认与根目录保护校验后删除目标文件或子目录
func (am *AttachmentManager) DeletePath(cfg config.ServerConfig, targetPath, confirmName string) (string, error) {
	cleanTarget, err := ValidateDeletablePath(targetPath, confirmName)
	if err != nil {
		return "", err
	}
	qTarget := shellQuote(cleanTarget)

	cmd := fmt.Sprintf(
		`if [ ! -e %s ] && [ ! -L %s ]; then echo "ERR:NOT_FOUND"; exit 0; fi
rm -rf -- %s && echo "OK"`,
		qTarget, qTarget, qTarget,
	)

	out, err := am.pool.RunCommand(cfg, cmd, 30*time.Second)
	if err != nil {
		return "", fmt.Errorf("删除远程目标失败: %w", err)
	}
	line := strings.TrimSpace(out)
	if line == "ERR:NOT_FOUND" {
		return "", fmt.Errorf("目标 [%s] 不存在或已被删除", cleanTarget)
	}
	if line != "OK" {
		return "", fmt.Errorf("删除失败: %s", line)
	}
	return cleanTarget, nil
}

// BatchDeletePaths 经过双重确认与根目录保护校验后批量删除同一父目录下的多个文件或子目录
func (am *AttachmentManager) BatchDeletePaths(cfg config.ServerConfig, baseDir string, names []string, confirmToken string) (*BatchDeleteResult, error) {
	cleanBase, cleaned, err := ValidateBatchDeletePaths(baseDir, names, confirmToken)
	if err != nil {
		return nil, err
	}

	var script strings.Builder
	for i, name := range cleaned {
		qTarget := shellQuote(path.Join(cleanBase, name))
		script.WriteString(fmt.Sprintf(
			"if [ ! -e %s ] && [ ! -L %s ]; then echo \"MISS:%d\"; else ERR_MSG=$(rm -rf -- %s 2>&1 | tr '\\r\\n' ' '); if [ $? -eq 0 ]; then echo \"OK:%d\"; else echo \"FAIL:%d:$ERR_MSG\"; fi; fi\n",
			qTarget, qTarget, i, qTarget, i, i,
		))
	}

	out, err := am.pool.RunCommand(cfg, script.String(), 60*time.Second)
	if err != nil {
		return nil, fmt.Errorf("执行批量删除命令失败: %w", err)
	}

	res := &BatchDeleteResult{
		BaseDir: cleanBase,
		Deleted: make([]string, 0, len(cleaned)),
	}
	handled := make(map[int]bool, len(cleaned))

	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, "OK:"):
			idx, convErr := strconv.Atoi(strings.TrimPrefix(line, "OK:"))
			if convErr == nil && idx >= 0 && idx < len(cleaned) && !handled[idx] {
				handled[idx] = true
				res.Deleted = append(res.Deleted, cleaned[idx])
			}
		case strings.HasPrefix(line, "MISS:"):
			idx, convErr := strconv.Atoi(strings.TrimPrefix(line, "MISS:"))
			if convErr == nil && idx >= 0 && idx < len(cleaned) && !handled[idx] {
				handled[idx] = true
				res.Missing = append(res.Missing, cleaned[idx])
			}
		case strings.HasPrefix(line, "FAIL:"):
			rest := strings.TrimPrefix(line, "FAIL:")
			parts := strings.SplitN(rest, ":", 2)
			idx, convErr := strconv.Atoi(parts[0])
			if convErr == nil && idx >= 0 && idx < len(cleaned) && !handled[idx] {
				handled[idx] = true
				reason := "未知删除错误"
				if len(parts) > 1 && strings.TrimSpace(parts[1]) != "" {
					reason = strings.TrimSpace(parts[1])
				}
				res.Failed = append(res.Failed, BatchDeleteFailure{
					Name:   cleaned[idx],
					Reason: reason,
				})
			}
		}
	}

	if len(res.Deleted) == 0 && len(res.Missing) == 0 {
		if len(res.Failed) > 0 {
			return res, fmt.Errorf("批量删除失败：%s (%s)", res.Failed[0].Name, res.Failed[0].Reason)
		}
		trimmed := strings.TrimSpace(out)
		if trimmed != "" {
			return res, fmt.Errorf("批量删除失败: %s", trimmed)
		}
		return res, errors.New("批量删除未返回有效执行结果")
	}

	return res, nil
}

// RenamePath 安全重命名同级目录或文件（禁止覆盖已存在目标与一级顶层目录）
func (am *AttachmentManager) RenamePath(cfg config.ServerConfig, targetPath, newName string) (string, error) {
	cleanTarget, err := ValidateMutablePath(targetPath)
	if err != nil {
		return "", err
	}
	cleanNewName, err := ValidateUploadFileName(newName)
	if err != nil {
		return "", err
	}
	newPath := path.Join(path.Dir(cleanTarget), cleanNewName)
	if newPath == cleanTarget {
		return cleanTarget, nil
	}

	qOld := shellQuote(cleanTarget)
	qNew := shellQuote(newPath)
	cmd := fmt.Sprintf(
		`if [ ! -e %s ] && [ ! -L %s ]; then echo "ERR:NOT_FOUND"; exit 0; fi
if [ -e %s ] || [ -L %s ]; then echo "ERR:EXISTS"; exit 0; fi
ERR_MSG=$(mv -n -- %s %s 2>&1) || { echo "ERR:MV:$ERR_MSG"; exit 0; }
echo "OK"`,
		qOld, qOld, qNew, qNew, qOld, qNew,
	)

	out, err := am.pool.RunCommand(cfg, cmd, 15*time.Second)
	if err != nil {
		return "", fmt.Errorf("重命名请求执行失败: %w", err)
	}
	trimmed := strings.TrimSpace(out)
	switch {
	case trimmed == "OK":
		return newPath, nil
	case trimmed == "ERR:NOT_FOUND":
		return "", fmt.Errorf("原文件或目录 [%s] 不存在", cleanTarget)
	case trimmed == "ERR:EXISTS":
		return "", fmt.Errorf("目标名称 [%s] 已存在，请更换其他名称", cleanNewName)
	case strings.HasPrefix(trimmed, "ERR:MV:"):
		detail := strings.TrimPrefix(trimmed, "ERR:MV:")
		if strings.Contains(detail, "Permission denied") || strings.Contains(detail, "Operation not permitted") {
			return "", fmt.Errorf("重命名失败：当前 SSH 账号无写权限（%s）", detail)
		}
		return "", fmt.Errorf("重命名失败: %s", detail)
	default:
		return "", fmt.Errorf("重命名失败: %s", trimmed)
	}
}

// UpdatePermissions 安全修改目标文件/目录的 Unix 权限位与属主（支持可选递归）
func (am *AttachmentManager) UpdatePermissions(cfg config.ServerConfig, targetPath, mode, owner string, recursive bool) error {
	cleanTarget, err := ValidateMutablePath(targetPath)
	if err != nil {
		return err
	}
	cleanMode := ""
	if strings.TrimSpace(mode) != "" {
		cleanMode, err = ValidateChmodMode(mode)
		if err != nil {
			return err
		}
	}
	cleanOwner, err := ValidateOwnerSpec(owner)
	if err != nil {
		return err
	}
	if cleanMode == "" && cleanOwner == "" {
		return errors.New("请至少指定权限模式（mode）或属主（owner）")
	}

	qTarget := shellQuote(cleanTarget)
	rFlag := ""
	if recursive {
		rFlag = "-R "
	}

	var steps []string
	if cleanMode != "" {
		steps = append(steps, fmt.Sprintf(`ERR_MSG=$(chmod %s%s -- %s 2>&1) || { echo "ERR:PERM:$ERR_MSG"; exit 0; }`, rFlag, shellQuote(cleanMode), qTarget))
	}
	if cleanOwner != "" {
		steps = append(steps, fmt.Sprintf(`ERR_MSG=$(chown %s%s -- %s 2>&1) || { echo "ERR:PERM:$ERR_MSG"; exit 0; }`, rFlag, shellQuote(cleanOwner), qTarget))
	}

	cmd := fmt.Sprintf(
		`if [ ! -e %s ] && [ ! -L %s ]; then echo "ERR:NOT_FOUND"; exit 0; fi
%s
echo "OK"`,
		qTarget, qTarget, strings.Join(steps, "\n"),
	)

	out, err := am.pool.RunCommand(cfg, cmd, 30*time.Second)
	if err != nil {
		return fmt.Errorf("执行权限分配命令失败: %w", err)
	}
	trimmed := strings.TrimSpace(out)
	switch {
	case trimmed == "OK":
		return nil
	case trimmed == "ERR:NOT_FOUND":
		return fmt.Errorf("目标 [%s] 不存在", cleanTarget)
	case strings.HasPrefix(trimmed, "ERR:PERM:"):
		detail := strings.TrimPrefix(trimmed, "ERR:PERM:")
		if strings.Contains(detail, "Operation not permitted") || strings.Contains(detail, "Permission denied") {
			return fmt.Errorf("权限分配被拒绝：当前 SSH 用户（非 root 或权限不足）无法执行修改（%s）", detail)
		}
		return fmt.Errorf("权限分配失败: %s", detail)
	default:
		return fmt.Errorf("权限分配失败: %s", trimmed)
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

// BuildBatchZipName 根据选中数量生成默认 ZIP 包名称（单项用原名.zip，多项用时间戳命名）
func BuildBatchZipName(cleanNames []string) string {
	if len(cleanNames) == 1 {
		base := strings.TrimSpace(path.Base(strings.ReplaceAll(cleanNames[0], `\`, "/")))
		base = strings.Trim(base, "/.")
		if base != "" && base != "." && base != ".." {
			return base + ".zip"
		}
	}
	return fmt.Sprintf("files-%s.zip", time.Now().Format("20060102-150405"))
}

var precompressedZipExts = map[string]struct{}{
	".jpg": {}, ".jpeg": {}, ".png": {}, ".gif": {}, ".webp": {},
	".mp4": {}, ".mov": {}, ".avi": {}, ".mkv": {}, ".mp3": {},
	".zip": {}, ".gz": {}, ".tgz": {}, ".bz2": {}, ".xz": {},
	".7z": {}, ".rar": {}, ".zst": {}, ".pdf": {},
}

// ChooseZipMethod 依据文件扩展名决定使用 Store（免二次压缩）或 Deflate
func ChooseZipMethod(entryName string) uint16 {
	ext := strings.ToLower(path.Ext(entryName))
	if _, ok := precompressedZipExts[ext]; ok {
		return zip.Store
	}
	return zip.Deflate
}

// SanitizeZipEntryName 规范化归档内路径并拒绝越权路径
func SanitizeZipEntryName(raw string) (string, bool) {
	norm := strings.ReplaceAll(strings.TrimSpace(raw), `\`, "/")
	norm = strings.TrimPrefix(norm, "./")
	norm = strings.Trim(norm, "/")
	if norm == "" || norm == "." {
		return "", false
	}
	cleaned := path.Clean(norm)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return "", false
	}
	return cleaned, true
}

// convertTarGzStreamToZip 边读取远端 tar.gz 流边写入标准 UTF-8 ZIP 压缩包
func convertTarGzStreamToZip(src io.Reader, dst io.Writer) (int64, error) {
	gzReader, err := gzip.NewReader(src)
	if err != nil {
		return 0, fmt.Errorf("解析远程压缩流失败: %w", err)
	}
	defer gzReader.Close()

	tarReader := tar.NewReader(gzReader)
	cw := &countingWriter{w: dst}
	zipWriter := zip.NewWriter(cw)

	for {
		hdr, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			_ = zipWriter.Close()
			return cw.n, fmt.Errorf("读取打包条目失败: %w", err)
		}

		cleanName, ok := SanitizeZipEntryName(hdr.Name)
		if !ok {
			continue
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			zh := &zip.FileHeader{
				Name:     cleanName + "/",
				Method:   zip.Store,
				Modified: hdr.ModTime,
			}
			perm := fs.FileMode(hdr.Mode & 0o777)
			if perm == 0 {
				perm = 0o755
			}
			zh.SetMode(fs.ModeDir | perm)
			if _, err := zipWriter.CreateHeader(zh); err != nil {
				_ = zipWriter.Close()
				return cw.n, fmt.Errorf("写入 ZIP 目录条目失败: %w", err)
			}

		case tar.TypeReg, tar.TypeRegA:
			zh := &zip.FileHeader{
				Name:     cleanName,
				Method:   ChooseZipMethod(cleanName),
				Modified: hdr.ModTime,
			}
			perm := fs.FileMode(hdr.Mode & 0o777)
			if perm == 0 {
				perm = 0o644
			}
			zh.SetMode(perm)
			w, err := zipWriter.CreateHeader(zh)
			if err != nil {
				_ = zipWriter.Close()
				return cw.n, fmt.Errorf("创建 ZIP 文件条目失败: %w", err)
			}
			if _, err := io.Copy(w, tarReader); err != nil {
				_ = zipWriter.Close()
				return cw.n, fmt.Errorf("写入 ZIP 文件内容失败: %w", err)
			}

		case tar.TypeSymlink:
			zh := &zip.FileHeader{
				Name:     cleanName,
				Method:   zip.Store,
				Modified: hdr.ModTime,
			}
			zh.SetMode(fs.ModeSymlink | 0o777)
			w, err := zipWriter.CreateHeader(zh)
			if err != nil {
				_ = zipWriter.Close()
				return cw.n, fmt.Errorf("创建 ZIP 软链条目失败: %w", err)
			}
			if _, err := io.WriteString(w, hdr.Linkname); err != nil {
				_ = zipWriter.Close()
				return cw.n, fmt.Errorf("写入 ZIP 软链目标失败: %w", err)
			}

		default:
			// 跳过 socket/FIFO/设备节点等无法打包的特殊条目
			continue
		}
	}

	if err := zipWriter.Close(); err != nil {
		return cw.n, fmt.Errorf("完成 ZIP 归档尾部写入失败: %w", err)
	}
	return cw.n, nil
}

// StreamBatchDownload 通过 SSH tar 管道实时转换并流式下载标准 ZIP（不在远端生成临时文件，上限 1GB）
func (am *AttachmentManager) StreamBatchDownload(cfg config.ServerConfig, baseDir string, names []string, c *gin.Context) (int64, error) {
	return am.StreamBatchToZipConsumer(cfg, baseDir, names, func(archiveName string, writeZip func(dst io.Writer) (int64, error)) (int64, error) {
		c.Header("Content-Type", "application/zip")
		c.Header("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(archiveName)))
		c.Header("X-Content-Type-Options", "nosniff")
		c.Status(200)
		return writeZip(c.Writer)
	})
}

// StreamBatchToZipConsumer 通过 SSH tar 管道将多选文件/目录流实时转为标准 ZIP 交由 consume 写出
func (am *AttachmentManager) StreamBatchToZipConsumer(
	cfg config.ServerConfig,
	baseDir string,
	names []string,
	consume func(archiveName string, writeZip func(dst io.Writer) (int64, error)) (int64, error),
) (int64, error) {
	if consume == nil {
		return 0, errors.New("缺少流消费回调")
	}
	cleanBase, cleanNames, err := ValidateBatchDownloadPaths(baseDir, names)
	if err != nil {
		return 0, err
	}

	quotedNames := make([]string, 0, len(cleanNames))
	for _, n := range cleanNames {
		quotedNames = append(quotedNames, shellQuote(n))
	}
	joinedQuoted := strings.Join(quotedNames, " ")
	qBase := shellQuote(cleanBase)

	preCmd := fmt.Sprintf(
		`command -v tar >/dev/null 2>&1 || { echo "ERR:NO_TAR"; exit 0; }
[ -d %s ] || { echo "ERR:BASE_NOT_FOUND"; exit 0; }
cd -- %s || { echo "ERR:BASE_NOT_READABLE"; exit 0; }
for item in %s; do
  [ -e "$item" ] || [ -L "$item" ] || { echo "ERR:MISSING:$item"; exit 0; }
  [ -r "$item" ] || { echo "ERR:UNREADABLE:$item"; exit 0; }
done
TOTAL_KB=$(du -skc -- %s 2>/dev/null | tail -n 1 | awk '{print $1}')
echo "OK|${TOTAL_KB:-0}"`,
		qBase, qBase, joinedQuoted, joinedQuoted,
	)

	preOut, err := am.pool.RunCommand(cfg, preCmd, 20*time.Second)
	if err != nil {
		return 0, fmt.Errorf("检查批量下载项失败: %w", err)
	}
	preLine := strings.TrimSpace(preOut)
	if strings.HasPrefix(preLine, "ERR:") {
		switch {
		case preLine == "ERR:NO_TAR":
			return 0, errors.New("目标服务器未安装 tar 工具，无法批量打包下载")
		case preLine == "ERR:BASE_NOT_FOUND":
			return 0, fmt.Errorf("基准目录 [%s] 不存在", cleanBase)
		case preLine == "ERR:BASE_NOT_READABLE":
			return 0, fmt.Errorf("无权限进入目录 [%s]", cleanBase)
		case strings.HasPrefix(preLine, "ERR:MISSING:"):
			return 0, fmt.Errorf("选中项 [%s] 不存在或已被移除", strings.TrimPrefix(preLine, "ERR:MISSING:"))
		case strings.HasPrefix(preLine, "ERR:UNREADABLE:"):
			return 0, fmt.Errorf("当前 SSH 账号无权限读取 [%s]", strings.TrimPrefix(preLine, "ERR:UNREADABLE:"))
		default:
			return 0, errors.New(preLine)
		}
	}
	if strings.HasPrefix(preLine, "OK|") {
		kbStr := strings.TrimPrefix(preLine, "OK|")
		if totalKB, parseErr := strconv.ParseInt(strings.TrimSpace(kbStr), 10, 64); parseErr == nil && totalKB > 1048576 {
			return 0, fmt.Errorf("选中项总大小约 %.2f GB，超过单次批量打包 1 GB 上限，请分批下载", float64(totalKB)/1048576.0)
		}
	}

	client, err := am.pool.GetClient(cfg)
	if err != nil {
		return 0, err
	}
	session, err := client.NewSession()
	if err != nil {
		return 0, fmt.Errorf("创建批量下载 SSH 会话失败: %w", err)
	}
	defer session.Close()

	stdoutPipe, err := session.StdoutPipe()
	if err != nil {
		return 0, fmt.Errorf("建立批量下载数据管道失败: %w", err)
	}
	var errBuf bytes.Buffer
	session.Stderr = &errBuf

	tarCmd := fmt.Sprintf("tar -czf - -C %s -- %s", qBase, joinedQuoted)
	if err := session.Start(tarCmd); err != nil {
		return 0, fmt.Errorf("启动远程打包流失败: %w", err)
	}

	archiveName := BuildBatchZipName(cleanNames)
	written, consumeErr := consume(archiveName, func(dst io.Writer) (int64, error) {
		return convertTarGzStreamToZip(stdoutPipe, dst)
	})
	if consumeErr != nil {
		_ = session.Close()
		_ = session.Wait()
		return written, consumeErr
	}
	waitErr := session.Wait()
	if waitErr != nil {
		return written, fmt.Errorf("批量打包流传输异常: %v (%s)", waitErr, strings.TrimSpace(errBuf.String()))
	}
	return written, nil
}
