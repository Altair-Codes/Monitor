package storage

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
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

// StreamFileDownload 流式下载或预览服务器上的任意可读普通文件
func (am *AttachmentManager) StreamFileDownload(cfg config.ServerConfig, targetPath string, inline bool, c *gin.Context) (string, int64, error) {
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

	return am.streamRemoteFileToHTTP(cfg, cleanTarget, realTarget, fileSize, inline, c)
}

func (am *AttachmentManager) streamRemoteFileToHTTP(
	cfg config.ServerConfig,
	cleanTarget string,
	realTarget string,
	fileSize int64,
	inline bool,
	c *gin.Context,
) (string, int64, error) {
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

	written, copyErr := io.Copy(c.Writer, stdoutPipe)
	waitErr := session.Wait()
	if copyErr != nil {
		return cleanTarget, written, copyErr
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
