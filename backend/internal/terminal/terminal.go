package terminal

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
	"monitor-server/internal/config"
	"monitor-server/internal/sshpool"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin: func(r *http.Request) bool {
		return true // 允许跨域（远程页面直连本机 Bridge WebSocket）
	},
}

type TerminalHandler struct {
	pool *sshpool.Pool
}

func NewTerminalHandler(pool *sshpool.Pool) *TerminalHandler {
	return &TerminalHandler{pool: pool}
}

type WindowResizeMsg struct {
	Type string `json:"type"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

func (th *TerminalHandler) HandleTerminal(c *gin.Context, cfg config.ServerConfig) {
	ws, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Printf("WebSocket 协议升级失败: %v", err)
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

	client, err := th.pool.GetClient(cfg)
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

	if err := session.Shell(); err != nil {
		_ = safeWrite(websocket.TextMessage, []byte("\r\n\x1b[31m启动 Shell 失败: "+err.Error()+"\x1b[0m\r\n"))
		return
	}

	var once sync.Once
	closeAll := func() {
		_ = ws.Close()
		_ = session.Close()
	}

	// 协程 1: SSH Stdout -> WebSocket
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("终端 Stdout 协程异常恢复: %v", r)
			}
			once.Do(closeAll)
		}()
		buf := make([]byte, 2048)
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

	// 协程 2: SSH Stderr -> WebSocket
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("终端 Stderr 协程异常恢复: %v", r)
			}
			once.Do(closeAll)
		}()
		buf := make([]byte, 1024)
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

	// 主循环: WebSocket -> SSH Stdin (含窗口 resize 处理)
	for {
		msgType, p, err := ws.ReadMessage()
		if err != nil {
			break
		}
		if msgType == websocket.TextMessage {
			// 检查是否为 resize 消息
			var resizeMsg WindowResizeMsg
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
