package sshpool

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"monitor-server/internal/config"
)

// startMockOpenSSH74Server 启动一个模拟 CentOS 7 OpenSSH 7.4p1 的内置 SSH 服务端：
// - 忽略 RFC 4254 "signal" 请求（OpenSSH 7.4 不支持 signal）；
// - 收到 channel close 时不向无 PTY 的 exec 子进程发 SIGHUP（还原真实生产残留行为）；
// - 仅当客户端发送 CHANNEL_EOF / 关闭 stdin 管道时，关闭子进程的 stdin 管道。
func startMockOpenSSH74Server(t *testing.T) (host string, port int, stop func()) {
	t.Helper()

	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa host key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(privKey)
	if err != nil {
		t.Fatalf("signer from key: %v", err)
	}

	srvCfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			return nil, nil
		},
	}
	srvCfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock ssh: %v", err)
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
						handleMockSession(c, rc)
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

func handleMockSession(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()

	for req := range reqs {
		switch req.Type {
		case "signal":
			// 模拟 OpenSSH 7.4：忽略 signal 请求，不向子进程发送信号
			if req.WantReply {
				_ = req.Reply(false, nil)
			}
		case "exec":
			var payload struct {
				Command string
			}
			if err := ssh.Unmarshal(req.Payload, &payload); err != nil {
				if req.WantReply {
					_ = req.Reply(false, nil)
				}
				return
			}
			cmd := exec.Command("/bin/sh", "-c", payload.Command)
			stdinPipe, err := cmd.StdinPipe()
			if err != nil {
				if req.WantReply {
					_ = req.Reply(false, nil)
				}
				return
			}
			stdoutPipe, err := cmd.StdoutPipe()
			if err != nil {
				if req.WantReply {
					_ = req.Reply(false, nil)
				}
				return
			}
			stderrPipe, err := cmd.StderrPipe()
			if err != nil {
				if req.WantReply {
					_ = req.Reply(false, nil)
				}
				return
			}
			if err := cmd.Start(); err != nil {
				if req.WantReply {
					_ = req.Reply(false, nil)
				}
				return
			}
			if req.WantReply {
				_ = req.Reply(true, nil)
			}

			// 仅透传 stdin，并在收到 SSH EOF 时关闭 stdinPipe；刻意不在 channel 关闭时杀子进程以模拟 OpenSSH 7.4
			go func() {
				_, _ = io.Copy(stdinPipe, ch)
				_ = stdinPipe.Close()
			}()

			var pipeWG sync.WaitGroup
			pipeWG.Add(2)
			go func() {
				defer pipeWG.Done()
				_, _ = io.Copy(ch, stdoutPipe)
			}()
			go func() {
				defer pipeWG.Done()
				_, _ = io.Copy(ch.Stderr(), stderrPipe)
			}()

			// 异步持续丢弃剩余请求（如 signal），不发送 SIGHUP
			go func() {
				for r := range reqs {
					if r.WantReply {
						_ = r.Reply(false, nil)
					}
				}
			}()

			pipeWG.Wait()
			waitErr := cmd.Wait()
			status := uint32(0)
			if waitErr != nil {
				var ee *exec.ExitError
				if errors.As(waitErr, &ee) {
					status = uint32(ee.ExitCode())
				} else {
					status = 1
				}
			}
			_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{Status: status}))
			return
		default:
			if req.WantReply {
				_ = req.Reply(false, nil)
			}
		}
	}
}

func readChildPIDLine(r io.Reader) (int, error) {
	buf := make([]byte, 0, 64)
	one := make([]byte, 1)
	for {
		n, err := r.Read(one)
		if n > 0 {
			if one[0] == '\n' {
				break
			}
			buf = append(buf, one[0])
		}
		if err != nil {
			return 0, err
		}
	}
	line := strings.TrimSpace(string(buf))
	pidStr := strings.TrimPrefix(line, "PID=")
	return strconv.Atoi(pidStr)
}

func waitProcessDead(pid int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		err := syscall.Kill(pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return true
		}
		time.Sleep(25 * time.Millisecond)
	}
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

func TestManagedStream_OpenSSH74KillsRemoteProcessOnClose(t *testing.T) {
	host, port, stop := startMockOpenSSH74Server(t)
	defer stop()

	pool := NewPool()
	defer pool.CloseAll()

	cfg := config.ServerConfig{
		ID:       "mock-c7",
		Name:     "centos7",
		Host:     host,
		Port:     port,
		User:     "root",
		AuthType: "password",
		Password: "secret",
	}

	// 1. 先验证裸命令（未包装）关闭 session 后，在 OpenSSH 7.4 模拟服务下子进程确实残留（复现根因）
	rawClient, err := pool.GetClient(cfg)
	if err != nil {
		t.Fatalf("GetClient failed: %v", err)
	}
	rawSess, err := rawClient.NewSession()
	if err != nil {
		t.Fatalf("NewSession failed: %v", err)
	}
	rawOut, err := rawSess.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe failed: %v", err)
	}
	if err := rawSess.Start("sh -c 'echo PID=$$; exec sleep 30'"); err != nil {
		t.Fatalf("raw Start failed: %v", err)
	}
	leakedPID, err := readChildPIDLine(rawOut)
	if err != nil {
		t.Fatalf("read leaked pid: %v", err)
	}
	_ = rawSess.Close()
	time.Sleep(150 * time.Millisecond)
	if err := syscall.Kill(leakedPID, 0); err != nil {
		t.Fatalf("expected raw session close to leave orphan process alive on mock OpenSSH 7.4, got err=%v", err)
	}
	_ = syscall.Kill(leakedPID, syscall.SIGKILL)

	// 2. 验证使用 WrapStreamCommand + StartManagedStream：流打开期间存活，Close() 后远端进程立即死亡
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd := WrapStreamCommand("", "sh -c 'echo PID=$$; exec sleep 30'")
	stream, err := pool.StartManagedStream(ctx, cfg, cmd)
	if err != nil {
		t.Fatalf("StartManagedStream failed: %v", err)
	}
	pid, err := readChildPIDLine(stream.Stdout())
	if err != nil {
		t.Fatalf("read managed pid: %v", err)
	}
	time.Sleep(250 * time.Millisecond)
	if err := syscall.Kill(pid, 0); err != nil {
		t.Fatalf("expected managed process %d alive while stream open, got %v", pid, err)
	}
	if stats := pool.Stats(); stats.ActiveConnections != 1 {
		t.Fatalf("expected 1 active pooled connection while stream open, got %+v", stats)
	}

	closeStart := time.Now()
	if err := stream.Close(); err != nil {
		// session.Close() 允许正常返回 nil 或 EOF
		t.Logf("stream.Close returned: %v", err)
	}
	if !waitProcessDead(pid, 1500*time.Millisecond) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Fatalf("managed remote process %d still alive after stream.Close()", pid)
	}
	if time.Since(closeStart) > 1500*time.Millisecond {
		t.Fatalf("close took too long: %v", time.Since(closeStart))
	}
	if stats := pool.Stats(); stats.ActiveConnections != 0 {
		t.Fatalf("expected 0 active pooled connections after Close(), got %+v", stats)
	}
}

func TestManagedStream_SigtermIgnoredEscalatesToSigkill(t *testing.T) {
	host, port, stop := startMockOpenSSH74Server(t)
	defer stop()

	pool := NewPool()
	defer pool.CloseAll()

	cfg := config.ServerConfig{
		ID:       "mock-sigkill",
		Host:     host,
		Port:     port,
		User:     "root",
		AuthType: "password",
		Password: "secret",
	}

	cmd := WrapStreamCommand("", "sh -c 'trap \"\" TERM; echo PID=$$; exec sleep 30'")
	stream, err := pool.StartManagedStream(context.Background(), cfg, cmd)
	if err != nil {
		t.Fatalf("StartManagedStream failed: %v", err)
	}
	pid, err := readChildPIDLine(stream.Stdout())
	if err != nil {
		t.Fatalf("read pid: %v", err)
	}

	_ = stream.Close()
	if !waitProcessDead(pid, 2200*time.Millisecond) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Fatalf("process %d ignoring SIGTERM was not killed via SIGKILL escalation", pid)
	}
}

func TestManagedStream_NestedWrapperAndNormalExitAndCancelledCtx(t *testing.T) {
	host, port, stop := startMockOpenSSH74Server(t)
	defer stop()

	pool := NewPool()
	defer pool.CloseAll()

	cfg := config.ServerConfig{
		ID:       "mock-nested",
		Host:     host,
		Port:     port,
		User:     "root",
		AuthType: "password",
		Password: "secret",
	}

	// 1. 模拟 docker exec -i 内层嵌套看门狗
	inner := WrapStreamCommand("", "sh -c 'echo PID=$$; exec sleep 30'")
	outer := fmt.Sprintf("exec sh -c %s", "'"+strings.ReplaceAll(inner, "'", "'\"'\"'")+"'")
	stream, err := pool.StartManagedStream(context.Background(), cfg, outer)
	if err != nil {
		t.Fatalf("nested StartManagedStream failed: %v", err)
	}
	pid, err := readChildPIDLine(stream.Stdout())
	if err != nil {
		t.Fatalf("read nested pid: %v", err)
	}
	_ = stream.Close()
	if !waitProcessDead(pid, 1500*time.Millisecond) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Fatalf("nested inner process %d remained alive after Close()", pid)
	}

	// 2. 子进程正常快速退出时，Wait 应立即返回 nil
	normalCmd := WrapStreamCommand("", "sh -c 'echo DONE; exit 0'")
	normalStream, err := pool.StartManagedStream(context.Background(), cfg, normalCmd)
	if err != nil {
		t.Fatalf("normal StartManagedStream failed: %v", err)
	}
	outBytes, _ := io.ReadAll(normalStream.Stdout())
	if strings.TrimSpace(string(outBytes)) != "DONE" {
		t.Fatalf("unexpected normal stdout: %q", string(outBytes))
	}
	if err := normalStream.Wait(); err != nil {
		t.Fatalf("expected nil wait error for clean exit, got %v", err)
	}
	_ = normalStream.Close()

	// 3. 启动前 ctx 已取消，绝不启动远端命令且不泄漏连接引用
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := pool.StartManagedStream(canceledCtx, cfg, WrapStreamCommand("", "sleep 10")); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if stats := pool.Stats(); stats.ActiveConnections != 0 {
		t.Fatalf("expected 0 active connections after canceled start, got %+v", stats)
	}
}
