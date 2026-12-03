package detector

import (
	"fmt"
	"path/filepath"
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
nginx -t 2>&1 || true
echo "===NGINX_FILES==="
find /etc/nginx /usr/local/nginx/conf /usr/local/openresty/nginx/conf -maxdepth 4 -type f -name "*.conf" 2>/dev/null | sort -u | while read -r f; do
  if [ -f "$f" ]; then
    ls -lh "$f" 2>/dev/null || echo "$f"
  fi
done
echo "===END==="
`

var reMainConfig = regexp.MustCompile(`configuration file\s+(\S+)\s+(syntax is ok|test)`)

// GetNginxConfigs 智能探测目标服务器 Nginx 的配置文件拓扑树及 nginx -t 语法检测状态
func (d *Detector) GetNginxConfigs(cfg config.ServerConfig) (*NginxConfigsResult, error) {
	out, err := d.pool.RunCommand(cfg, nginxProbeScript, 15*time.Second)
	if err != nil {
		return nil, fmt.Errorf("探测 Nginx 配置拓扑失败: %w", err)
	}

	sections := parseSections(out)
	testOut := strings.TrimSpace(strings.Join(sections["NGINX_TEST"], "\n"))
	fileLines := sections["NGINX_FILES"]

	// 1. 分析语法检查与主配置文件路径
	syntaxOk := strings.Contains(testOut, "syntax is ok") &&
		(strings.Contains(testOut, "test is successful") || !strings.Contains(testOut, "failed"))

	var mainConfig string
	if match := reMainConfig.FindStringSubmatch(testOut); len(match) > 1 {
		mainConfig = match[1]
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

		cleanPath := filepath.Clean(item.Path)
		if seen[cleanPath] {
			continue
		}
		seen[cleanPath] = true
		if cleanPath == mainConfig || item.Name == "nginx.conf" {
			item.Group = "主配置文件"
			if mainConfig == "" {
				mainConfig = cleanPath
			}
		} else if strings.Contains(cleanPath, "/vhost/") || strings.HasSuffix(item.Dir, "/vhost") {
			item.Group = "虚拟主机 (vhost)"
		} else if strings.Contains(cleanPath, "/conf.d/") || strings.HasSuffix(item.Dir, "/conf.d") {
			item.Group = "模块配置 (conf.d)"
		} else if strings.Contains(cleanPath, "/sites-") {
			item.Group = "站点配置 (sites)"
		} else {
			parentDir := filepath.Base(item.Dir)
			if parentDir != "nginx" && parentDir != "conf" && parentDir != "." && parentDir != "/" {
				item.Group = parentDir + " 目录"
			} else {
				item.Group = "通用子配置"
			}
		}

		files = append(files, item)
	}

	// 3. 排序策略：主配置置顶 -> 虚拟主机 -> 其它按名称升序
	sort.Slice(files, func(i, j int) bool {
		g1, g2 := files[i].Group, files[j].Group
		if g1 != g2 {
			if g1 == "主配置文件" {
				return true
			}
			if g2 == "主配置文件" {
				return false
			}
			if strings.HasPrefix(g1, "虚拟主机") {
				return true
			}
			if strings.HasPrefix(g2, "虚拟主机") {
				return false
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
	}, nil
}

// GetNginxConfigContent 安全读取目标主机指定的 Nginx 配置文件内容
func (d *Detector) GetNginxConfigContent(cfg config.ServerConfig, path string) (*NginxFileContent, error) {
	path = filepath.Clean(strings.TrimSpace(path))
	if !filepath.IsAbs(path) || strings.Contains(path, "..") {
		return nil, fmt.Errorf("非法文件路径: 必须为标准绝对路径")
	}
	if !strings.HasSuffix(strings.ToLower(path), ".conf") {
		return nil, fmt.Errorf("安全拦截: 仅允许读取 .conf 配置文件")
	}

	allowedPrefixes := []string{"/etc/nginx", "/usr/local/nginx", "/usr/local/openresty", "/var/www", "/etc/"}
	allowed := false
	for _, p := range allowedPrefixes {
		if strings.HasPrefix(path, p) {
			allowed = true
			break
		}
	}
	if !allowed {
		return nil, fmt.Errorf("安全拦截: 目标文件不在允许的 Nginx 配置目录范围内")
	}

	// 限制读取最大 2MB 文本，避免大文件撑爆网络
	cmd := fmt.Sprintf("head -c 2097152 %s 2>/dev/null", safeArg(path))
	out, err := d.pool.RunCommand(cfg, cmd, 10*time.Second)
	if err != nil {
		return nil, fmt.Errorf("读取配置文件失败: %w", err)
	}

	lines := strings.Count(out, "\n")
	if len(out) > 0 && !strings.HasSuffix(out, "\n") {
		lines++
	}

	return &NginxFileContent{
		Path:    path,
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
			Name:      filepath.Base(p),
			Dir:       filepath.Dir(p),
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
		Name:      filepath.Base(fullPath),
		Dir:       filepath.Dir(fullPath),
		SizeHuman: sizeStr,
		ModTime:   modTime,
	}
}

func safeArg(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}
