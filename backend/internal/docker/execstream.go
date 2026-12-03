package docker

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
	"monitor-server/internal/config"
)

type execResizeMsg struct {
	Type string `json:"type"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

func buildExecCommand(cid, shell string) string {
	quotedCID := shellQuote(strings.TrimSpace(cid))
	switch strings.ToLower(strings.TrimSpace(shell)) {
	case "bash":
		return fmt.Sprintf("docker exec -it %s bash", quotedCID)
	case "sh":
		return fmt.Sprintf("docker exec -it %s sh", quotedCID)
	default:
		return fmt.Sprintf("docker exec -it %s sh -c 'if command -v bash >/dev/null 2>&1; then exec bash; else exec sh; fi'", quotedCID)
	}
}

// StreamContainerExec 通过 WebSocket + SSH PTY 建立进入指定容器内部的交互式 Shell 会话
func (dm *DockerManager) StreamContainerExec(c *gin.Context, cfg config.ServerConfig, cid string, shell string) {
	ws, err := logUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Printf("容器终端 WebSocket 升级失败: %v", err)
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

	if strings.TrimSpace(cid) == "" {
		_ = safeWrite(websocket.TextMessage, []byte("\r\n\x1b[31m[错误] 容器标识不能为空\x1b[0m\r\n"))
		return
	}

	client, err := dm.pool.GetClient(cfg)
	if err != nil {
		_ = safeWrite(websocket.TextMessage, []byte("\r\n\x1b[31m连接 SSH 目标主机失败: "+err.Error()+"\x1b[0m\r\n"))
		return
	}

	session, err := client.NewSession()
	if err != nil {
		_ = safeWrite(websocket.TextMessage, []byte("\r\n\x1b[31m创建 SSH 会话失败: "+err.Error()+"\x1b[0m\r\n"))
		return
	}
	defer session.Close()

	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	if err := session.RequestPty("xterm-256color", 30, 100, modes); err != nil {
		_ = safeWrite(websocket.TextMessage, []byte("\r\n\x1b[31m申请 PTY 伪终端失败: "+err.Error()+"\x1b[0m\r\n"))
		return
	}

	stdinPipe, err := session.StdinPipe()
	if err != nil {
		return
	}
	defer stdinPipe.Close()

	stdoutPipe, err := session.StdoutPipe()
	if err != nil {
		return
	}
	stderrPipe, err := session.StderrPipe()
	if err != nil {
		return
	}

	execCmd := buildExecCommand(cid, shell)
	if err := session.Start(execCmd); err != nil {
		_ = safeWrite(websocket.TextMessage, []byte("\r\n\x1b[31m启动容器终端失败: "+err.Error()+"\x1b[0m\r\n"))
		return
	}

	var once sync.Once
	closeAll := func() {
		_ = ws.Close()
		_ = session.Close()
	}

	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("容器终端 Stdout 协程异常恢复: %v", r)
			}
			once.Do(closeAll)
		}()
		buf := make([]byte, 2048)
		for {
			n, readErr := stdoutPipe.Read(buf)
			if n > 0 {
				if writeErr := safeWrite(websocket.TextMessage, buf[:n]); writeErr != nil {
					break
				}
			}
			if readErr != nil {
				break
			}
		}
	}()

	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("容器终端 Stderr 协程异常恢复: %v", r)
			}
			once.Do(closeAll)
		}()
		buf := make([]byte, 1024)
		for {
			n, readErr := stderrPipe.Read(buf)
			if n > 0 {
				if writeErr := safeWrite(websocket.TextMessage, buf[:n]); writeErr != nil {
					break
				}
			}
			if readErr != nil {
				break
			}
		}
	}()

	for {
		msgType, p, readErr := ws.ReadMessage()
		if readErr != nil {
			break
		}
		if msgType == websocket.TextMessage {
			var resizeMsg execResizeMsg
			if err := json.Unmarshal(p, &resizeMsg); err == nil && resizeMsg.Type == "resize" {
				if resizeMsg.Cols > 0 && resizeMsg.Rows > 0 {
					_ = session.WindowChange(resizeMsg.Rows, resizeMsg.Cols)
				}
				continue
			}
			_, _ = stdinPipe.Write(p)
		} else if msgType == websocket.BinaryMessage {
			_, _ = stdinPipe.Write(p)
		}
	}

	once.Do(closeAll)
	go func() {
		_ = session.Wait()
	}()
}
