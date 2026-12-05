package transfer

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"monitor-server/internal/config"
	"monitor-server/internal/localfs"
	"monitor-server/internal/sshpool"
	"monitor-server/internal/storage"
)

// SSHFetcher 基于 sshpool.Pool 从远端服务器执行元信息探测、清单扫描和分段拉取
type SSHFetcher struct {
	pool *sshpool.Pool
}

// NewSSHFetcher 创建 SSH 分段传输适配器
func NewSSHFetcher(pool *sshpool.Pool) *SSHFetcher {
	return &SSHFetcher{pool: pool}
}

func (f *SSHFetcher) runCommandCtx(ctx context.Context, cfg config.ServerConfig, cmd string, timeout time.Duration) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	type result struct {
		out string
		err error
	}
	ch := make(chan result, 1)
	go func() {
		out, err := f.pool.RunCommand(cfg, cmd, timeout)
		ch <- result{out: out, err: err}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case res := <-ch:
		return res.out, res.err
	}
}

// InspectFile 校验远端文件安全权限与大小（上限 4 GiB）
func (f *SSHFetcher) InspectFile(ctx context.Context, cfg config.ServerConfig, kind TaskKind, rootPath, targetPath string) (RemoteFileMeta, error) {
	var cleanTarget string
	var checkCmd string

	switch kind {
	case KindAttachment:
		ap, validated, err := storage.ValidateAttachmentTarget(cfg, rootPath, targetPath)
		if err != nil {
			return RemoteFileMeta{}, err
		}
		cleanTarget = validated
		checkCmd = fmt.Sprintf(
			`REAL_ROOT=$(readlink -f -- %s 2>/dev/null) || { echo "ERR:ROOT_MISSING"; exit 0; }
REAL_TARGET=$(readlink -f -- %s 2>/dev/null) || { echo "ERR:NOT_FOUND"; exit 0; }
case "$REAL_TARGET" in
  "$REAL_ROOT"/*) ;;
  *) [ "$REAL_ROOT" = "/" ] || { echo "ERR:SYMLINK_ESCAPE"; exit 0; } ;;
esac
[ -f "$REAL_TARGET" ] && [ -r "$REAL_TARGET" ] || { echo "ERR:NOT_READABLE"; exit 0; }
SIZE=$(stat -c "%%s" -- "$REAL_TARGET" 2>/dev/null || wc -c < "$REAL_TARGET")
MTIME=$(stat -c "%%Y" -- "$REAL_TARGET" 2>/dev/null || date +%%s)
HAS_GZIP=0
command -v gzip >/dev/null 2>&1 && HAS_GZIP=1
printf "OK|%%s|%%s|%%s|%%s\n" "$SIZE" "$MTIME" "$HAS_GZIP" "$REAL_TARGET"`,
			storage.ShellQuote(ap.Path),
			storage.ShellQuote(cleanTarget),
		)

	default:
		validated, err := storage.ValidateAbsoluteDirPath(targetPath)
		if err != nil {
			return RemoteFileMeta{}, err
		}
		cleanTarget = validated
		checkCmd = fmt.Sprintf(
			`REAL_TARGET=$(readlink -f -- %s 2>/dev/null) || { echo "ERR:NOT_FOUND"; exit 0; }
[ -f "$REAL_TARGET" ] && [ -r "$REAL_TARGET" ] || { echo "ERR:NOT_READABLE"; exit 0; }
SIZE=$(stat -c "%%s" -- "$REAL_TARGET" 2>/dev/null || wc -c < "$REAL_TARGET")
MTIME=$(stat -c "%%Y" -- "$REAL_TARGET" 2>/dev/null || date +%%s)
HAS_GZIP=0
command -v gzip >/dev/null 2>&1 && HAS_GZIP=1
printf "OK|%%s|%%s|%%s|%%s\n" "$SIZE" "$MTIME" "$HAS_GZIP" "$REAL_TARGET"`,
			storage.ShellQuote(cleanTarget),
		)
	}

	out, err := f.runCommandCtx(ctx, cfg, checkCmd, 15*time.Second)
	if err != nil {
		return RemoteFileMeta{}, fmt.Errorf("检查远程文件状态失败: %w", err)
	}
	line := strings.TrimSpace(out)
	if strings.HasPrefix(line, "ERR:") {
		switch line {
		case "ERR:ROOT_MISSING":
			return RemoteFileMeta{}, errors.New("配置的附件根目录不存在")
		case "ERR:NOT_FOUND":
			return RemoteFileMeta{}, fmt.Errorf("远程文件 [%s] 不存在", cleanTarget)
		case "ERR:SYMLINK_ESCAPE":
			return RemoteFileMeta{}, errors.New("检测到符号链接越权路径，已拦截下载")
		default:
			return RemoteFileMeta{}, fmt.Errorf("目标路径不是可读普通文件: %s", cleanTarget)
		}
	}

	parts := strings.SplitN(line, "|", 5)
	if len(parts) < 5 || parts[0] != "OK" {
		return RemoteFileMeta{}, fmt.Errorf("解析远程文件元数据失败: %s", line)
	}

	fileSize, err := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
	if err != nil || fileSize < 0 {
		return RemoteFileMeta{}, fmt.Errorf("解析文件大小失败: %s", parts[1])
	}
	if fileSize > MaxTransferBytes {
		return RemoteFileMeta{}, fmt.Errorf("文件大小 %s 超过单次 4.00 GB 下载上限", localfs.FormatSizeHuman(fileSize))
	}
	mtimeUnix, _ := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64)
	hasGzip := strings.TrimSpace(parts[3]) == "1"
	realTarget := strings.TrimSpace(parts[4])

	return RemoteFileMeta{
		CleanTarget: cleanTarget,
		RealTarget:  realTarget,
		FileName:    path.Base(cleanTarget),
		Size:        fileSize,
		ModTimeUnix: mtimeUnix,
		HasGzip:     hasGzip,
	}, nil
}

// ScanManifest 扫描待打包目录/多选项的所有条目清单（总量限制 4 GiB）
func (f *SSHFetcher) ScanManifest(
	ctx context.Context,
	cfg config.ServerConfig,
	kind TaskKind,
	rootPath string,
	baseDir string,
	names []string,
) (RemoteManifest, error) {
	var cleanBase string
	var cleanNames []string
	var rootGuardCmd string

	if kind == KindAttachmentDirZip {
		ap, cleanTarget, err := storage.ValidateAttachmentTarget(cfg, rootPath, baseDir)
		if err != nil {
			return RemoteManifest{}, err
		}
		if cleanTarget == "/" {
			return RemoteManifest{}, errors.New("安全保护：禁止打包下载系统根目录 /")
		}
		cleanBase = path.Dir(cleanTarget)
		cleanNames = []string{path.Base(cleanTarget)}
		rootGuardCmd = fmt.Sprintf(
			`REAL_ROOT=$(readlink -f -- %s 2>/dev/null) || { echo "ERR:ROOT_MISSING"; exit 0; }
REAL_TARGET=$(readlink -f -- %s 2>/dev/null) || { echo "ERR:MISSING:%s"; exit 0; }
case "$REAL_TARGET" in
  "$REAL_ROOT"|"$REAL_ROOT"/*) ;;
  *) [ "$REAL_ROOT" = "/" ] || { echo "ERR:SYMLINK_ESCAPE"; exit 0; } ;;
esac
[ -d "$REAL_TARGET" ] && [ -r "$REAL_TARGET" ] || { echo "ERR:UNREADABLE:%s"; exit 0; }`,
			storage.ShellQuote(ap.Path),
			storage.ShellQuote(cleanTarget),
			path.Base(cleanTarget),
			path.Base(cleanTarget),
		)
	} else {
		var err error
		cleanBase, cleanNames, err = storage.ValidateBatchDownloadPaths(baseDir, names)
		if err != nil {
			return RemoteManifest{}, err
		}
	}

	dotNames := make([]string, 0, len(cleanNames))
	rawQuoted := make([]string, 0, len(cleanNames))
	for _, n := range cleanNames {
		rawQuoted = append(rawQuoted, storage.ShellQuote(n))
		dotNames = append(dotNames, storage.ShellQuote("./"+n))
	}
	joinedRaw := strings.Join(rawQuoted, " ")
	joinedDot := strings.Join(dotNames, " ")
	qBase := storage.ShellQuote(cleanBase)

	scanScript := fmt.Sprintf(`%s
[ -d %s ] || { echo "ERR:BASE_NOT_FOUND"; exit 0; }
cd -- %s || { echo "ERR:BASE_NOT_READABLE"; exit 0; }
for item in %s; do
  [ -e "$item" ] || [ -L "$item" ] || { echo "ERR:MISSING:$item"; exit 0; }
  [ -r "$item" ] || { echo "ERR:UNREADABLE:$item"; exit 0; }
done
TOTAL_KB=$(du -skc -- %s 2>/dev/null | tail -n 1 | awk '{print $1}')
HAS_GZIP=0
command -v gzip >/dev/null 2>&1 && HAS_GZIP=1
printf "META|%%s|%%s\n" "${TOTAL_KB:-0}" "$HAS_GZIP"
if find . -maxdepth 0 -printf "" >/dev/null 2>&1; then
  find %s -printf '%%y\t%%s\t%%T@\t%%m\t%%p\t%%l\0'
else
  find %s -print0 | while IFS= read -r -d '' p; do
    if [ -L "$p" ]; then
      t="l"; s=0; mt=$(stat -c "%%Y" -- "$p" 2>/dev/null || echo 0); m=777; lt=$(readlink -- "$p" 2>/dev/null || true)
    elif [ -d "$p" ]; then
      t="d"; s=0; mt=$(stat -c "%%Y" -- "$p" 2>/dev/null || echo 0); m=$(stat -c "%%a" -- "$p" 2>/dev/null || echo 755); lt=""
    elif [ -f "$p" ]; then
      t="f"; s=$(stat -c "%%s" -- "$p" 2>/dev/null || wc -c < "$p"); mt=$(stat -c "%%Y" -- "$p" 2>/dev/null || echo 0); m=$(stat -c "%%a" -- "$p" 2>/dev/null || echo 644); lt=""
    else
      continue
    fi
    printf '%%s\t%%s\t%%s\t%%s\t%%s\t%%s\0' "$t" "$s" "$mt" "$m" "$p" "$lt"
  done
fi`,
		rootGuardCmd, qBase, qBase, joinedRaw, joinedRaw, joinedDot, joinedDot,
	)

	out, err := f.runCommandCtx(ctx, cfg, scanScript, 45*time.Second)
	if err != nil {
		return RemoteManifest{}, fmt.Errorf("扫描远程目录清单失败: %w", err)
	}

	idxNL := strings.IndexByte(out, '\n')
	if idxNL < 0 {
		trimmed := strings.TrimSpace(out)
		if strings.HasPrefix(trimmed, "ERR:") {
			return RemoteManifest{}, translateScanErr(trimmed, cleanBase)
		}
		return RemoteManifest{}, fmt.Errorf("扫描清单返回异常格式: %s", trimmed)
	}

	firstLine := strings.TrimSpace(out[:idxNL])
	if strings.HasPrefix(firstLine, "ERR:") {
		return RemoteManifest{}, translateScanErr(firstLine, cleanBase)
	}

	// 若先执行了 rootGuardCmd，可能前面没有多余行，META 行即第一行；否则继续找 META| 行
	rest := out[idxNL+1:]
	if !strings.HasPrefix(firstLine, "META|") {
		lines := strings.SplitN(out, "\n", 2)
		for len(lines) == 2 && !strings.HasPrefix(strings.TrimSpace(lines[0]), "META|") {
			trimmed := strings.TrimSpace(lines[0])
			if strings.HasPrefix(trimmed, "ERR:") {
				return RemoteManifest{}, translateScanErr(trimmed, cleanBase)
			}
			lines = strings.SplitN(lines[1], "\n", 2)
		}
		firstLine = strings.TrimSpace(lines[0])
		if len(lines) == 2 {
			rest = lines[1]
		} else {
			rest = ""
		}
	}

	if !strings.HasPrefix(firstLine, "META|") {
		if strings.HasPrefix(firstLine, "ERR:") {
			return RemoteManifest{}, translateScanErr(firstLine, cleanBase)
		}
		return RemoteManifest{}, fmt.Errorf("未收到目录扫描头信息: %s", firstLine)
	}

	metaParts := strings.SplitN(firstLine, "|", 3)
	if len(metaParts) < 3 {
		return RemoteManifest{}, fmt.Errorf("扫描头格式错误: %s", firstLine)
	}
	duKB, _ := strconv.ParseInt(strings.TrimSpace(metaParts[1]), 10, 64)
	if duKB > MaxTransferBytes/1024 {
		return RemoteManifest{}, fmt.Errorf("选中项总大小约 %.2f GB，超过单次 4.00 GB 下载上限，请分批下载", float64(duKB)/1048576.0)
	}
	hasGzip := strings.TrimSpace(metaParts[2]) == "1"

	records := strings.Split(rest, "\x00")
	entries := make([]ManifestEntry, 0, len(records))
	var totalFileBytes int64

	for _, rec := range records {
		if rec == "" {
			continue
		}
		cols := strings.SplitN(rec, "\t", 6)
		if len(cols) < 5 {
			continue
		}
		ftype := strings.TrimSpace(cols[0])
		sizeVal, _ := strconv.ParseInt(strings.TrimSpace(cols[1]), 10, 64)
		mtimeSec := parseEpochSeconds(cols[2])
		modeOct, _ := strconv.ParseUint(strings.TrimSpace(cols[3]), 8, 32)
		rawRel := cols[4]
		linkTarget := ""
		if len(cols) >= 6 {
			linkTarget = cols[5]
		}

		cleanRel, ok := storage.SanitizeZipEntryName(rawRel)
		if !ok {
			continue
		}

		switch ftype {
		case "d":
			entries = append(entries, ManifestEntry{
				RelPath:     cleanRel,
				Type:        "dir",
				ModTimeUnix: mtimeSec,
				Mode:        uint32(modeOct & 0o777),
			})
		case "f":
			if sizeVal < 0 {
				sizeVal = 0
			}
			totalFileBytes += sizeVal
			if totalFileBytes > MaxTransferBytes {
				return RemoteManifest{}, fmt.Errorf("选中文件总大小超过单次 4.00 GB 下载上限，请分批下载")
			}
			entries = append(entries, ManifestEntry{
				RelPath:     cleanRel,
				RealPath:    path.Join(cleanBase, cleanRel),
				Type:        "file",
				Size:        sizeVal,
				ModTimeUnix: mtimeSec,
				Mode:        uint32(modeOct & 0o777),
			})
		case "l":
			entries = append(entries, ManifestEntry{
				RelPath:     cleanRel,
				Type:        "symlink",
				ModTimeUnix: mtimeSec,
				LinkTarget:  linkTarget,
			})
		default:
			// 跳过 socket/FIFO/设备节点
			continue
		}

		if len(entries) > MaxManifestEntries {
			return RemoteManifest{}, fmt.Errorf("选中项包含超过 %d 个文件/目录，请拆分目录后下载", MaxManifestEntries)
		}
	}

	if len(entries) == 0 {
		return RemoteManifest{}, errors.New("未扫描到可下载的文件或目录")
	}

	return RemoteManifest{
		BaseDir:     cleanBase,
		ArchiveName: storage.BuildBatchZipName(cleanNames),
		TotalBytes:  totalFileBytes,
		HasGzip:     hasGzip,
		Entries:     entries,
	}, nil
}

func translateScanErr(line, cleanBase string) error {
	switch {
	case line == "ERR:ROOT_MISSING":
		return errors.New("配置的附件根目录不存在")
	case line == "ERR:SYMLINK_ESCAPE":
		return errors.New("检测到符号链接越权路径，已拦截下载")
	case line == "ERR:BASE_NOT_FOUND":
		return fmt.Errorf("基准目录 [%s] 不存在", cleanBase)
	case line == "ERR:BASE_NOT_READABLE":
		return fmt.Errorf("无权限进入目录 [%s]", cleanBase)
	case strings.HasPrefix(line, "ERR:MISSING:"):
		return fmt.Errorf("选中项 [%s] 不存在或已被移除", strings.TrimPrefix(line, "ERR:MISSING:"))
	case strings.HasPrefix(line, "ERR:UNREADABLE:"):
		return fmt.Errorf("当前 SSH 账号无权限读取 [%s]", strings.TrimPrefix(line, "ERR:UNREADABLE:"))
	default:
		return errors.New(line)
	}
}

func parseEpochSeconds(raw string) int64 {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Now().Unix()
	}
	if dot := strings.IndexByte(trimmed, '.'); dot >= 0 {
		trimmed = trimmed[:dot]
	}
	sec, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil {
		return time.Now().Unix()
	}
	return sec
}

// FetchChunk 通过 SSH 读取远端文件 [offset, offset+length) 字节切片并写入 dst
func (f *SSHFetcher) FetchChunk(
	ctx context.Context,
	cfg config.ServerConfig,
	realPath string,
	offset int64,
	length int64,
	useGzip bool,
	dst io.Writer,
) (int64, error) {
	if length <= 0 {
		return 0, nil
	}
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}

	client, err := f.pool.GetClient(cfg)
	if err != nil {
		return 0, err
	}
	session, err := client.NewSession()
	if err != nil {
		return 0, fmt.Errorf("创建分片下载 SSH 会话失败: %w", err)
	}
	defer session.Close()

	stdoutPipe, err := session.StdoutPipe()
	if err != nil {
		return 0, fmt.Errorf("建立分片数据管道失败: %w", err)
	}
	var errBuf bytes.Buffer
	session.Stderr = &errBuf

	// 监听 ctx 取消以立刻中断远端 SSH 通道（实现秒级暂停）
	stopWatch := make(chan struct{})
	defer close(stopWatch)
	go func() {
		select {
		case <-ctx.Done():
			_ = session.Close()
		case <-stopWatch:
		}
	}()

	startOneBased := offset + 1
	qPath := storage.ShellQuote(realPath)
	var cmd string
	if useGzip {
		cmd = fmt.Sprintf("(tail -c +%d -- %s 2>/dev/null || true) | head -c %d | gzip -1 -c", startOneBased, qPath, length)
	} else {
		cmd = fmt.Sprintf("(tail -c +%d -- %s 2>/dev/null || true) | head -c %d", startOneBased, qPath, length)
	}

	if err := session.Start(cmd); err != nil {
		return 0, fmt.Errorf("启动分片传输失败: %w", err)
	}

	var reader io.Reader = stdoutPipe
	var gzReader *gzip.Reader
	if useGzip {
		gzReader, err = gzip.NewReader(stdoutPipe)
		if err != nil {
			_ = session.Close()
			_ = session.Wait()
			if ctx.Err() != nil {
				return 0, ctx.Err()
			}
			return 0, fmt.Errorf("解压分片传输流失败: %w", err)
		}
		defer gzReader.Close()
		reader = gzReader
	}

	written, copyErr := io.Copy(dst, io.LimitReader(reader, length))
	if gzReader != nil && copyErr == nil {
		if closeErr := gzReader.Close(); closeErr != nil && !errors.Is(closeErr, io.EOF) {
			copyErr = closeErr
		}
	}
	waitErr := session.Wait()

	if ctx.Err() != nil {
		return written, ctx.Err()
	}
	if copyErr != nil {
		return written, fmt.Errorf("读取分片数据失败: %w", copyErr)
	}
	if waitErr != nil {
		return written, fmt.Errorf("分片传输异常: %v (%s)", waitErr, strings.TrimSpace(errBuf.String()))
	}
	if written != length {
		return written, fmt.Errorf("分片长度不完整: 期望 %d 字节, 实际 %d 字节", length, written)
	}
	return written, nil
}

// shouldCompressChunk 对文本/日志等可压缩后缀启用远端 gzip-1 流式传输
func shouldCompressChunk(hasGzip bool, fileName string, chunkLen int64) bool {
	if !hasGzip || chunkLen < MinGzipChunkBytes {
		return false
	}
	ext := strings.ToLower(filepath.Ext(fileName))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp",
		".mp4", ".mov", ".avi", ".mkv", ".mp3",
		".zip", ".gz", ".tgz", ".bz2", ".xz",
		".7z", ".rar", ".zst", ".pdf":
		return false
	default:
		return true
	}
}
