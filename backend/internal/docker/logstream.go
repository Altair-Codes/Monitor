package docker

import (
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"monitor-server/internal/config"
)

var logUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin: func(r *http.Request) bool {
		return true // 允许本地 WebKit 和跨域访问
	},
}

// StreamLogs 通过 WebSocket 实时全双工流式传输 docker logs -f 输出
// 当客户端断开、关闭弹窗或静默超时休眠时，立即触发 session.Close()，远端 sshd 会发送 SIGHUP 关闭 docker 追踪，0 资源残留
func (dm *DockerManager) StreamLogs(c *gin.Context, cfg config.ServerConfig, cid string, tail int) {
	ws, err := logUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Printf("实时日志 WebSocket 升级失败: %v", err)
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
		_ = safeWrite(websocket.TextMessage, []byte(fmt.Sprintf("\r\n[系统错误] 创建 Stdout 管道失败: %v\r\n", err)))
		return
	}

	stderrPipe, err := session.StderrPipe()
	if err != nil {
		_ = safeWrite(websocket.TextMessage, []byte(fmt.Sprintf("\r\n[系统错误] 创建 Stderr 管道失败: %v\r\n", err)))
		return
	}

	// 启动远程持续追踪命令 docker logs -f
	cmd := fmt.Sprintf("docker logs -f --tail %d --timestamps %s", tail, safeArg(cid))
	if err := session.Start(cmd); err != nil {
		_ = safeWrite(websocket.TextMessage, []byte(fmt.Sprintf("\r\n[系统错误] 启动 docker logs 追踪失败: %v\r\n", err)))
		return
	}

	var once sync.Once
	closeAll := func() {
		_ = ws.Close()
		_ = session.Close() // 关键：关闭 SSH 会话，远端 sshd 自动发送 SIGHUP 杀死 docker logs 进程，0 资源残留
	}

	// 协程 1: 读取 Stdout 并推送到 WebSocket
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("Docker 日志 Stdout 协程异常恢复: %v", r)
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

	// 协程 2: 读取 Stderr 并推送到 WebSocket
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("Docker 日志 Stderr 协程异常恢复: %v", r)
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

	// 主循环：监听客户端的心跳 (ping/pong) 或关闭消息
	for {
		_, _, err := ws.ReadMessage()
		if err != nil {
			// 客户端主动断开（关闭弹窗、页面切走、或超时休眠断开）
			break
		}
	}

	once.Do(closeAll)
	go func() {
		_ = session.Wait()
	}()
}
