package docker

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"monitor-server/internal/config"
	"monitor-server/internal/sshpool"
)

const (
	wsLogPingInterval = 25 * time.Second
	wsLogPongWait     = 60 * time.Second
)

var logUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin: func(r *http.Request) bool {
		return true // 允许本地 WebKit 和跨域访问
	},
}

// startWSReadAndHeartbeat 在升级 WebSocket 后立即接管客户端读与 Ping/Pong 心跳保活，
// 确保即使客户端在 SSH 建连阶段快速关窗、休眠或断网，也能第一时间触发 cancel 并终止远端流程。
func startWSReadAndHeartbeat(ws *websocket.Conn, cancel context.CancelFunc) <-chan struct{} {
	wsReadDone := make(chan struct{})
	_ = ws.SetReadDeadline(time.Now().Add(wsLogPongWait))
	ws.SetPongHandler(func(string) error {
		return ws.SetReadDeadline(time.Now().Add(wsLogPongWait))
	})

	go func() {
		defer close(wsReadDone)
		defer cancel()
		for {
			if _, _, err := ws.ReadMessage(); err != nil {
				return
			}
			_ = ws.SetReadDeadline(time.Now().Add(wsLogPongWait))
		}
	}()

	go func() {
		ticker := time.NewTicker(wsLogPingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-wsReadDone:
				return
			case <-ticker.C:
				if err := ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
					cancel()
					_ = ws.Close()
					return
				}
			}
		}
	}()

	return wsReadDone
}

// bridgeManagedStreamToWS 将托管 SSH 流的标准输出/错误转发到 WebSocket，并在任一端结束时安全回收所有协程与远端进程
func bridgeManagedStreamToWS(
	ctx context.Context,
	cancel context.CancelFunc,
	ws *websocket.Conn,
	wsReadDone <-chan struct{},
	stream *sshpool.RemoteStream,
	safeWrite func(int, []byte) error,
	logPrefix string,
) {
	defer func() {
		cancel()
		_ = ws.Close()
		_ = stream.Close()
	}()

	var pipeWG sync.WaitGroup
	pipeWG.Add(2)

	forwardPipe := func(label string, r io.Reader) {
		defer pipeWG.Done()
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("%s %s 协程异常恢复: %v", logPrefix, label, rec)
			}
		}()
		if err := streamPipeUTF8ToWS(r, func(chunk []byte) error {
			return safeWrite(websocket.TextMessage, chunk)
		}); err != nil {
			cancel()
			_ = ws.Close()
		}
	}

	go forwardPipe("Stdout", stream.Stdout())
	go forwardPipe("Stderr", stream.Stderr())

	// 若远端进程先自然退出（如容器停止或读取归档文件完毕），等待两端管道完整刷出后再关闭 WS 唤醒 ReadMessage
	go func() {
		pipeWG.Wait()
		cancel()
		_ = ws.Close()
	}()

	select {
	case <-wsReadDone:
	case <-ctx.Done():
	}

	cancel()
	_ = ws.Close()
	_ = stream.Close()
	pipeWG.Wait()
}

// StreamLogs 通过 WebSocket 实时全双工流式传输 docker logs -f 输出
// 结合 stdin-EOF 看门狗与心跳超时机制，关闭弹窗或断网后立即彻底终止远端 docker logs 进程。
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

	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	wsReadDone := startWSReadAndHeartbeat(ws, cancel)

	rawCmd := fmt.Sprintf("docker logs -f --tail %d --timestamps %s", tail, safeArg(cid))
	cmd := sshpool.WrapStreamCommand("", rawCmd)

	stream, err := dm.pool.StartManagedStream(ctx, cfg, cmd)
	if err != nil {
		if ctx.Err() == nil {
			_ = safeWrite(websocket.TextMessage, []byte(fmt.Sprintf("\r\n[系统错误] 启动 docker logs 追踪失败: %v\r\n", err)))
		}
		return
	}

	bridgeManagedStreamToWS(ctx, cancel, ws, wsReadDone, stream, safeWrite, "Docker 日志")
}
