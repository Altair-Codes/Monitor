package detector

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"monitor-server/internal/config"
)

type NginxConfigFile struct {
	Path      string `json:"path"`      // e.g. "/etc/nginx/conf/vhost/minzheng.conf"
	Name      string `json:"name"`      // e.g. "minzheng.conf"
	Dir       string `json:"dir"`       // e.g. "/etc/nginx/conf/vhost"
	Group     string `json:"group"`     // "主配置文件", "虚拟主机 (vhost)", "模块配置 (conf.d)", or directory name
	SizeHuman string `json:"sizeHuman"` // e.g. "2.4 KB"
	ModTime   string `json:"modTime"`   // e.g. "Oct 15 10:30"
}

type NginxSyntaxResult struct {
	Ok     bool   `json:"ok"`
	Output string `json:"output"`
}

type NginxConfigsResult struct {
	MainConfig string            `json:"mainConfig"`
	Syntax     NginxSyntaxResult `json:"syntax"`
	Files      []NginxConfigFile `json:"files"`
	TotalFiles int               `json:"totalFiles"`
}

type NginxFileContent struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Lines   int    `json:"lines"`
	Size    int64  `json:"size"`
}

const nginxProbeScript = `
echo "===NGINX_TEST==="
NGX_BIN=""
for p in $(ps -eww -o args 2>/dev/null | awk '{print $1}' | grep -E '(^|/)(nginx|openresty)$' | sort -u); do
  if [ -x "$p" ]; then NGX_BIN="$p"; break; fi
done
if [ -z "$NGX_BIN" ] && [ -x /www/server/nginx/sbin/nginx ]; then NGX_BIN="/www/server/nginx/sbin/nginx"; fi
if [ -z "$NGX_BIN" ] && [ -x /www/server/openresty/nginx/sbin/nginx ]; then NGX_BIN="/www/server/openresty/nginx/sbin/nginx"; fi
if [ -z "$NGX_BIN" ]; then NGX_BIN=$(command -v nginx 2>/dev/null || true); fi
if [ -n "$NGX_BIN" ]; then "$NGX_BIN" -t 2>&1 || true; else echo "nginx binary not found"; fi
echo "===NGINX_FILES==="
{
  find /www/server/nginx/conf /www/server/openresty/nginx/conf /www/server/panel/vhost/nginx /www/server/panel/vhost/rewrite -maxdepth 4 \( -type f -o -type l \) -name "*.conf" 2>/dev/null
  find /etc/nginx /usr/local/nginx/conf /usr/local/openresty/nginx/conf -maxdepth 4 \( -type f -o -type l \) -name "*.conf" 2>/dev/null
} | sort -u | head -n 500 | while IFS= read -r f; do
  if [ -e "$f" ]; then
    LC_ALL=C ls -lh -- "$f" 2>/dev/null || echo "$f"
  fi
done
echo "===END==="
`

var (
	reMainConfig        = regexp.MustCompile(`configuration file\s+(\S+)\s+(syntax is ok|test)`)
	allowedNginxRoots   = []string{
		"/etc/nginx",
		"/usr/local/nginx",
		"/usr/local/openresty",
		"/www/server/nginx",
		"/www/server/openresty",
		"/www/server/panel/vhost",
	}
)

// GetNginxConfigs 智能探测目标服务器 Nginx 的配置文件拓扑树（含系统默认与宝塔面板目录）及 nginx -t 语法检测状态
func (d *Detector) GetNginxConfigs(cfg config.ServerConfig) (*NginxConfigsResult, error) {
	out, err := d.pool.RunCommand(cfg, nginxProbeScript, 15*time.Second)
	if err != nil {
		return nil, fmt.Errorf("探测 Nginx 配置拓扑失败: %w", err)
	}
	return ParseNginxConfigsOutput(out), nil
}

// ParseNginxConfigsOutput 解析 nginxProbeScript 输出并归类主配置、虚拟主机与宝塔配置树
func ParseNginxConfigsOutput(out string) *NginxConfigsResult {
	sections := parseSections(out)
	testOut := strings.TrimSpace(strings.Join(sections["NGINX_TEST"], "\n"))
	fileLines := sections["NGINX_FILES"]

	// 1. 分析语法检查与主配置文件路径
	syntaxOk := strings.Contains(testOut, "syntax is ok") &&
		(strings.Contains(testOut, "test is successful") || !strings.Contains(testOut, "failed"))

	var mainConfig string
	if match := reMainConfig.FindStringSubmatch(testOut); len(match) > 1 {
		mainConfig = path.Clean(match[1])
	}

	// 2. 解析文件列表
	files := make([]NginxConfigFile, 0)
	seen := make(map[string]bool)
	for _, rawLine := range fileLines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		item := parseLsConfLine(line)
		if item.Path == "" {
			continue
		}

		cleanPath := path.Clean(strings.ReplaceAll(item.Path, "\\", "/"))
		item.Path = cleanPath
		if seen[cleanPath] {
			continue
		}
		seen[cleanPath] = true
		if cleanPath == mainConfig || item.Name == "nginx.conf" {
			item.Group = "主配置文件"
			if mainConfig == "" {
				mainConfig = cleanPath
			}
		} else if strings.Contains(cleanPath, "/panel/vhost/rewrite/") {
			item.Group = "宝塔伪静态 (rewrite)"
		} else if strings.Contains(cleanPath, "/panel/vhost/nginx/") {
			item.Group = "宝塔站点配置 (vhost)"
		} else if strings.Contains(cleanPath, "/vhost/") || strings.HasSuffix(item.Dir, "/vhost") {
			item.Group = "虚拟主机 (vhost)"
		} else if strings.Contains(cleanPath, "/conf.d/") || strings.HasSuffix(item.Dir, "/conf.d") {
			item.Group = "模块配置 (conf.d)"
		} else if strings.Contains(cleanPath, "/sites-") {
			item.Group = "站点配置 (sites)"
		} else {
			parentDir := path.Base(item.Dir)
			if parentDir != "nginx" && parentDir != "conf" && parentDir != "." && parentDir != "/" {
				item.Group = parentDir + " 目录"
			} else {
				item.Group = "通用子配置"
			}
		}

		files = append(files, item)
	}

	// 3. 排序策略：主配置置顶 -> 宝塔站点/虚拟主机 -> 其它按名称升序
	sort.Slice(files, func(i, j int) bool {
		g1, g2 := files[i].Group, files[j].Group
		if g1 != g2 {
			if g1 == "主配置文件" {
				return true
			}
			if g2 == "主配置文件" {
				return false
			}
			isVhost1 := strings.Contains(g1, "vhost")
			isVhost2 := strings.Contains(g2, "vhost")
			if isVhost1 != isVhost2 {
				return isVhost1
			}
			return g1 < g2
		}
		return files[i].Name < files[j].Name
	})

	return &NginxConfigsResult{
		MainConfig: mainConfig,
		Syntax: NginxSyntaxResult{
			Ok:     syntaxOk,
			Output: testOut,
		},
		Files:      files,
		TotalFiles: len(files),
	}
}

func isWithinAllowedRoot(cleanPath string, roots []string) bool {
	for _, root := range roots {
		cleanRoot := path.Clean(root)
		if cleanPath == cleanRoot || strings.HasPrefix(cleanPath, cleanRoot+"/") {
			return true
		}
	}
	return false
}

// ValidateNginxConfigPath 严格校验 Nginx 配置文件绝对路径边界，防御跨目录读取与前缀碰撞
func ValidateNginxConfigPath(raw string) (string, error) {
	if strings.ContainsRune(raw, '\x00') {
		return "", errors.New("非法文件路径: 包含空字符")
	}
	norm := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return "", errors.New("非法文件路径: 禁止包含上级目录跳转")
		}
	}
	clean := path.Clean(norm)
	if !strings.HasPrefix(clean, "/") {
		return "", errors.New("非法文件路径: 必须为以 / 开头的绝对路径")
	}
	if !strings.HasSuffix(strings.ToLower(clean), ".conf") {
		return "", errors.New("安全拦截: 仅允许读取 .conf 配置文件")
	}
	if !isWithinAllowedRoot(clean, allowedNginxRoots) {
		return "", errors.New("安全拦截: 目标文件不在允许的 Nginx 配置目录范围内")
	}
	return clean, nil
}

// GetNginxConfigContent 安全读取目标主机指定的 Nginx 配置文件内容（含远端 readlink -f 软链逃逸校验）
func (d *Detector) GetNginxConfigContent(cfg config.ServerConfig, targetPath string) (*NginxFileContent, error) {
	cleanPath, err := ValidateNginxConfigPath(targetPath)
	if err != nil {
		return nil, err
	}

	// 远端二次校验 readlink -f 真实路径，阻断软链接逃逸读取系统敏感文件
	cmd := fmt.Sprintf(`REAL=$(readlink -f -- %s 2>/dev/null) || { echo "ERR:NOT_FOUND"; exit 0; }
case "$REAL" in
  /etc/nginx/*|/usr/local/nginx/*|/usr/local/openresty/*|/www/server/nginx/*|/www/server/openresty/*|/www/server/panel/vhost/*) ;;
  *) echo "ERR:SYMLINK_ESCAPE"; exit 0 ;;
esac
[ -f "$REAL" ] && [ -r "$REAL" ] || { echo "ERR:NOT_READABLE"; exit 0; }
head -c 2097152 -- "$REAL" 2>/dev/null`, safeArg(cleanPath))

	out, err := d.pool.RunCommand(cfg, cmd, 10*time.Second)
	if err != nil {
		return nil, fmt.Errorf("读取配置文件失败: %w", err)
	}
	trimmed := strings.TrimSpace(out)
	if strings.HasPrefix(trimmed, "ERR:") {
		switch trimmed {
		case "ERR:SYMLINK_ESCAPE":
			return nil, errors.New("安全拦截: 检测到符号链接指向允许目录之外")
		case "ERR:NOT_FOUND":
			return nil, fmt.Errorf("配置文件不存在: %s", cleanPath)
		default:
			return nil, fmt.Errorf("配置文件不可读: %s", cleanPath)
		}
	}

	lines := strings.Count(out, "\n")
	if len(out) > 0 && !strings.HasSuffix(out, "\n") {
		lines++
	}

	return &NginxFileContent{
		Path:    cleanPath,
		Content: out,
		Lines:   lines,
		Size:    int64(len(out)),
	}, nil
}

func parseLsConfLine(line string) NginxConfigFile {
	parts := strings.Fields(line)
	if len(parts) == 0 {
		return NginxConfigFile{}
	}

	// 寻找路径起始索引（通常是以 / 开头的字段）
	pathIdx := -1
	for i, p := range parts {
		if strings.HasPrefix(p, "/") {
			pathIdx = i
			break
		}
	}

	if pathIdx == -1 {
		// 单纯路径输出
		p := parts[0]
		return NginxConfigFile{
			Path:      p,
			Name:      path.Base(p),
			Dir:       path.Dir(p),
			SizeHuman: "-",
			ModTime:   "-",
		}
	}

	fullPath := strings.Join(parts[pathIdx:], " ")
	sizeStr := "-"
	modTime := "-"

	if pathIdx >= 5 {
		// ls -lh 格式：权限 硬链接 用户 组 大小 月 日 时间/年
		sizeStr = parts[4]
		if pathIdx >= 8 {
			modTime = fmt.Sprintf("%s %s %s", parts[5], parts[6], parts[7])
		}
	}

	return NginxConfigFile{
		Path:      fullPath,
		Name:      path.Base(fullPath),
		Dir:       path.Dir(fullPath),
		SizeHuman: sizeStr,
		ModTime:   modTime,
	}
}

func safeArg(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}
