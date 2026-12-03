package detector

import (
	"bufio"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"monitor-server/internal/config"
)

type ServiceLogFile struct {
	Name      string `json:"name"`      // e.g. "access.log", "error.log"
	Path      string `json:"path"`      // e.g. "/var/log/nginx/access.log"
	SizeHuman string `json:"sizeHuman"` // e.g. "12.4M"
	ModTime   string `json:"modTime"`   // e.g. "Oct 23 11:00"
}

var hostLogUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin: func(r *http.Request) bool {
		return true // 允许本地 WebKit 和跨域 WebSocket 连接
	},
}

// ListServiceLogs 自动扫描宿主机上指定服务的日志文件列表 (如 Nginx access/error.log, MySQL mysqld.log/slow.log)
func (d *Detector) ListServiceLogs(cfg config.ServerConfig, serviceType string) ([]ServiceLogFile, error) {
	serviceType = strings.ToLower(strings.TrimSpace(serviceType))
	var cmd string

	switch serviceType {
	case "nginx":
		cmd = `find /var/log/nginx /usr/local/nginx/logs /etc/nginx/logs /var/log -maxdepth 2 -type f \( -name "*access*.log" -o -name "*error*.log" -o -name "nginx*.log" \) 2>/dev/null | xargs ls -lh 2>/dev/null || true`
	case "mysql", "mariadb":
		cmd = `ls -lh /var/log/mysqld.log /var/log/mysql/*.log /var/log/mariadb/*.log /var/lib/mysql/*.err /var/log/mysql.log /data/mysql/*.err /usr/local/mysql/data/*.err /data/mysql*/*.err /data/mysql*/*.log 2>/dev/null || find /var/log /data /usr/local -maxdepth 3 -type f \( -name "*.err" -o -name "*mysqld*.log" -o -name "*mysql*.log" \) 2>/dev/null | xargs ls -lh 2>/dev/null || true`
	case "redis":
		cmd = `ls -lh /var/log/redis/*.log /var/log/redis.log 2>/dev/null || true`
	default:
		// 通用清理安全字符
		cleanType := strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
				return r
			}
			return -1
		}, serviceType)
		if cleanType == "" {
			cleanType = "nginx"
		}
		cmd = fmt.Sprintf(`find /var/log -maxdepth 2 -type f -name "*%s*.log" 2>/dev/null | xargs ls -lh 2>/dev/null || true`, cleanType)
	}

	out, err := d.pool.RunCommand(cfg, cmd, 10*time.Second)
	if err != nil {
		return nil, fmt.Errorf("扫描宿主机服务日志失败: %w", err)
	}

	files := make([]ServiceLogFile, 0)
	seen := make(map[string]bool)

	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) == 0 {
			continue
		}

		// 寻找以 / 开头的路径
		pathIdx := -1
		for i, p := range parts {
			if strings.HasPrefix(p, "/") {
				pathIdx = i
				break
			}
		}

		if pathIdx == -1 {
			continue
		}

		fullPath := filepath.Clean(strings.Join(parts[pathIdx:], " "))
		if seen[fullPath] {
			continue
		}
		seen[fullPath] = true

		sizeStr := "-"
		modTime := "-"
		if pathIdx >= 5 {
			sizeStr = parts[4]
			if pathIdx >= 8 {
				modTime = fmt.Sprintf("%s %s %s", parts[5], parts[6], parts[7])
			}
		}

		files = append(files, ServiceLogFile{
			Name:      filepath.Base(fullPath),
			Path:      fullPath,
			SizeHuman: sizeStr,
			ModTime:   modTime,
		})
	}

	// 智能排序：error.log、mysqld.log 优先置顶，access.log 紧随其后
	sort.Slice(files, func(i, j int) bool {
		n1, n2 := strings.ToLower(files[i].Name), strings.ToLower(files[j].Name)
		isErr1 := strings.Contains(n1, "error") || strings.Contains(n1, "mysqld")
		isErr2 := strings.Contains(n2, "error") || strings.Contains(n2, "mysqld")
		if isErr1 != isErr2 {
			return isErr1
		}
		isAcc1 := strings.Contains(n1, "access")
		isAcc2 := strings.Contains(n2, "access")
		if isAcc1 != isAcc2 {
			return isAcc1
		}
		return n1 < n2
	})

	return files, nil
}

// StreamHostLogs 通过 WebSocket 实时流式读取宿主机日志 (tail -n <tail> -f <path>)
// 当客户端断开、关闭弹窗或超时休眠时，立即触发 session.Close()，远端 sshd 自动以 SIGHUP 杀死 tail 进程，0 资源残留
func (d *Detector) StreamHostLogs(c *gin.Context, cfg config.ServerConfig, path string, tail int) {
	ws, err := hostLogUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Printf("宿主机实时日志 WebSocket 升级失败: %v", err)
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

	path = filepath.Clean(strings.TrimSpace(path))
	if !filepath.IsAbs(path) || strings.Contains(path, "..") {
		_ = safeWrite(websocket.TextMessage, []byte("\r\n[安全拦截] 非法日志路径: 必须为标准绝对路径\r\n"))
		return
	}

	// 路径安全校验
	allowedPrefixes := []string{"/var/log", "/usr/local/", "/etc/nginx", "/var/lib/mysql", "/data"}
	allowed := false
	for _, p := range allowedPrefixes {
		if strings.HasPrefix(path, p) {
			allowed = true
			break
		}
	}
	if !allowed {
		_ = safeWrite(websocket.TextMessage, []byte("\r\n[安全拦截] 禁止读取非标准日志目录下的文件\r\n"))
		return
	}

	if tail <= 0 {
		tail = 200
	}
	if tail > 2000 {
		tail = 2000
	}

	client, err := d.pool.GetClient(cfg)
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
		_ = safeWrite(websocket.TextMessage, []byte(fmt.Sprintf("\r\n[系统错误] 创建 Stdout 管道失败: %v\r\n", err)))
		return
	}

	stderrPipe, err := session.StderrPipe()
	if err != nil {
		_ = safeWrite(websocket.TextMessage, []byte(fmt.Sprintf("\r\n[系统错误] 创建 Stderr 管道失败: %v\r\n", err)))
		return
	}

	// 执行远程 tail -n tail -f
	cmd := fmt.Sprintf("tail -n %d -f %s", tail, safeArg(path))
	if err := session.Start(cmd); err != nil {
		_ = safeWrite(websocket.TextMessage, []byte(fmt.Sprintf("\r\n[系统错误] 启动 tail 追踪失败: %v\r\n", err)))
		return
	}

	var once sync.Once
	closeAll := func() {
		_ = ws.Close()
		_ = session.Close() // 关闭 SSH 会话，远端 sshd 自动发送 SIGHUP 杀死 tail -f，杜绝孤儿进程
	}

	// 协程 1: 读取 Stdout 并推送到 WebSocket
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("宿主机日志 Stdout 协程异常恢复: %v", r)
			}
			once.Do(closeAll)
		}()
		buf := make([]byte, 4096)
		for {
			n, err := stdoutPipe.Read(buf)
			if n > 0 {
				if writeErr := safeWrite(websocket.TextMessage, buf[:n]); writeErr != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
	}()

	// 协程 2: 读取 Stderr 并推送到 WebSocket (如权限提示)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("宿主机日志 Stderr 协程异常恢复: %v", r)
			}
			once.Do(closeAll)
		}()
		buf := make([]byte, 2048)
		for {
			n, err := stderrPipe.Read(buf)
			if n > 0 {
				if writeErr := safeWrite(websocket.TextMessage, buf[:n]); writeErr != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
	}()

	// 协程 3: 监听客户端消息 (如 Pong 或关闭心跳)
	for {
		_, _, err := ws.ReadMessage()
		if err != nil {
			break
		}
	}
	once.Do(closeAll)
	go func() {
		_ = session.Wait()
	}()
}
