package docker

import (
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
	"monitor-server/internal/config"
	"monitor-server/internal/sshpool"
)

func startMockDockerSSHServer(t *testing.T) (host string, port int, stop func()) {
	t.Helper()
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(privKey)
	if err != nil {
		t.Fatalf("new signer: %v", err)
	}

	srvCfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			return nil, nil
		},
	}
	srvCfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	var conns []net.Conn
	closed := false

	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			if closed {
				mu.Unlock()
				_ = nc.Close()
				return
			}
			conns = append(conns, nc)
			mu.Unlock()

			wg.Add(1)
			go func(conn net.Conn) {
				defer wg.Done()
				sconn, chans, reqs, err := ssh.NewServerConn(conn, srvCfg)
				if err != nil {
					_ = conn.Close()
					return
				}
				defer sconn.Close()
				go ssh.DiscardRequests(reqs)

				for newCh := range chans {
					if newCh.ChannelType() != "session" {
						_ = newCh.Reject(ssh.UnknownChannelType, "unknown")
						continue
					}
					ch, reqCh, err := newCh.Accept()
					if err != nil {
						continue
					}
					wg.Add(1)
					go func(c ssh.Channel, rc <-chan *ssh.Request) {
						defer wg.Done()
						defer c.Close()
						for req := range rc {
							switch req.Type {
							case "signal":
								if req.WantReply {
									_ = req.Reply(false, nil)
								}
							case "exec":
								var payload struct{ Command string }
								_ = ssh.Unmarshal(req.Payload, &payload)
								// 将 docker logs 替换为真实长驻子进程，模拟 docker logs -f 持续输出与阻塞等待
								replaced := strings.Replace(payload.Command, "docker logs -f --tail 200 --timestamps 'demo-cid'", "sh -c 'echo PID=$$; echo log-line-1; exec sleep 30'", 1)
								cmd := exec.Command("/bin/sh", "-c", replaced)
								stdinPipe, _ := cmd.StdinPipe()
								stdoutPipe, _ := cmd.StdoutPipe()
								stderrPipe, _ := cmd.StderrPipe()
								if err := cmd.Start(); err != nil {
									if req.WantReply {
										_ = req.Reply(false, nil)
									}
									return
								}
								if req.WantReply {
									_ = req.Reply(true, nil)
								}
								go func() {
									_, _ = io.Copy(stdinPipe, c)
									_ = stdinPipe.Close()
								}()
								var pwg sync.WaitGroup
								pwg.Add(2)
								go func() { defer pwg.Done(); _, _ = io.Copy(c, stdoutPipe) }()
								go func() { defer pwg.Done(); _, _ = io.Copy(c.Stderr(), stderrPipe) }()
								go func() {
									for r := range rc {
										if r.WantReply {
											_ = r.Reply(false, nil)
										}
									}
								}()
								pwg.Wait()
								_ = cmd.Wait()
								_, _ = c.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{Status: 0}))
								return
							default:
								if req.WantReply {
									_ = req.Reply(false, nil)
								}
							}
						}
					}(ch, reqCh)
				}
			}(nc)
		}
	}()

	addr := ln.Addr().(*net.TCPAddr)
	return "127.0.0.1", addr.Port, func() {
		mu.Lock()
		closed = true
		for _, c := range conns {
			_ = c.Close()
		}
		mu.Unlock()
		_ = ln.Close()
		wg.Wait()
	}
}

func TestStreamLogs_WebSocketCloseTerminatesRemoteProcess(t *testing.T) {
	host, port, stopSSH := startMockDockerSSHServer(t)
	defer stopSSH()

	pool := sshpool.NewPool()
	defer pool.CloseAll()

	dm := NewDockerManager(pool)
	cfg := config.ServerConfig{
		ID:       "srv-ws",
		Name:     "mock-centos7",
		Host:     host,
		Port:     port,
		User:     "root",
		AuthType: "password",
		Password: "secret",
	}

	gin.SetMode(gin.TestMode)
	handlerDone := make(chan struct{})
	r := gin.New()
	r.GET("/logs/ws", func(c *gin.Context) {
		defer close(handlerDone)
		dm.StreamLogs(c, cfg, "demo-cid", 200)
	})

	srv := httptest.NewServer(r)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/logs/ws"
	ws, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("ws dial failed: %v", err)
	}

	var remotePID int
	var collected strings.Builder
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		_ = ws.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, msg, err := ws.ReadMessage()
		if err != nil {
			t.Fatalf("read ws message failed: %v", err)
		}
		collected.Write(msg)
		text := collected.String()
		if strings.Contains(text, "log-line-1") && strings.Contains(text, "PID=") {
			for _, line := range strings.Split(text, "\n") {
				if strings.HasPrefix(strings.TrimSpace(line), "PID=") {
					pidStr := strings.TrimPrefix(strings.TrimSpace(line), "PID=")
					remotePID, _ = strconv.Atoi(pidStr)
				}
			}
			if remotePID > 0 {
				break
			}
		}
	}
	if remotePID <= 0 {
		_ = ws.Close()
		t.Fatalf("failed to parse remote PID from output: %q", collected.String())
	}

	// 确认日志窗口打开时远端进程存活
	if err := syscall.Kill(remotePID, 0); err != nil {
		_ = ws.Close()
		t.Fatalf("expected remote process %d alive during open ws, got %v", remotePID, err)
	}

	// 模拟用户关闭 Docker 日志窗口：关闭 WebSocket
	_ = ws.Close()

	// 1. 服务端 handler 应迅速退出（无 goroutine 泄漏）
	select {
	case <-handlerDone:
	case <-time.After(3 * time.Second):
		_ = syscall.Kill(remotePID, syscall.SIGKILL)
		t.Fatal("StreamLogs handler did not exit after WebSocket closed")
	}

	// 2. 远端模拟的 docker logs 进程应已被看门狗彻底杀死
	dead := false
	checkDeadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(checkDeadline) {
		if errors.Is(syscall.Kill(remotePID, 0), syscall.ESRCH) {
			dead = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !dead {
		_ = syscall.Kill(remotePID, syscall.SIGKILL)
		t.Fatalf("remote process %d still alive after closing Docker logs WebSocket!", remotePID)
	}

	// 3. 连接池活跃连接引用计数归零
	if stats := pool.Stats(); stats.ActiveConnections != 0 {
		t.Fatalf("expected 0 active connections after WS close, got %+v", stats)
	}
}
