package terminal

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"sync"
	"time"
	"unicode/utf8"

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
	_ = session.Setenv("TERM", "xterm-256color")
	_ = session.Setenv("COLORTERM", "truecolor")
	_ = session.Setenv("CLICOLOR", "1")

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

	// 协程 1: SSH Stdout -> WebSocket (保证完整 UTF-8 字符边界避免中文切分乱码)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("终端 Stdout 协程异常恢复: %v", r)
			}
			once.Do(closeAll)
		}()
		_ = streamTerminalUTF8Pipe(stdoutPipe, func(chunk []byte) error {
			return safeWrite(websocket.TextMessage, chunk)
		})
	}()

	// 协程 2: SSH Stderr -> WebSocket
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("终端 Stderr 协程异常恢复: %v", r)
			}
			once.Do(closeAll)
		}()
		_ = streamTerminalUTF8Pipe(stderrPipe, func(chunk []byte) error {
			return safeWrite(websocket.TextMessage, chunk)
		})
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

func streamTerminalUTF8Pipe(pipe io.Reader, writeFn func([]byte) error) error {
	buf := make([]byte, 4096)
	var pending []byte
	for {
		n, rerr := pipe.Read(buf)
		if n > 0 {
			combined := buf[:n]
			if len(pending) > 0 {
				combined = append(pending, buf[:n]...)
			}
			cut := len(combined)
			for i := len(combined) - 1; i >= 0 && i >= len(combined)-utf8.UTFMax; i-- {
				if utf8.RuneStart(combined[i]) {
					if !utf8.FullRune(combined[i:]) {
						cut = i
					}
					break
				}
			}
			var rem []byte
			if cut < len(combined) {
				rem = append([]byte(nil), combined[cut:]...)
			}
			pending = rem
			if cut > 0 {
				valid := bytes.ToValidUTF8(combined[:cut], []byte("\uFFFD"))
				if werr := writeFn(valid); werr != nil {
					return werr
				}
			}
		}
		if rerr != nil {
			if len(pending) > 0 {
				_ = writeFn(bytes.ToValidUTF8(pending, []byte("\uFFFD")))
			}
			return rerr
		}
	}
}
