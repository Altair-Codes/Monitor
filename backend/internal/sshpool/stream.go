package sshpool

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"monitor-server/internal/config"
)

// WrapStreamCommand 使用 100% POSIX 兼容的事件驱动 stdin-EOF 看门狗包装远端长驻命令。
// 当 SSH 客户端关闭会话（发送 "q\n" + SSH_MSG_CHANNEL_EOF 或连接断开）时，
// 看门狗在零轮询阻塞 read 返回后立即向子进程及其派生子进程发送 SIGTERM，
// 若 1 秒后仍存活则升级发送 SIGKILL，彻底解决 OpenSSH 7.4 等旧版无 PTY 会话关闭不杀远端进程的问题。
func WrapStreamCommand(setupScript, targetCmd string) string {
	var b strings.Builder
	b.WriteString("exec 3<&0\n")
	if trimmedSetup := strings.TrimSpace(setupScript); trimmedSetup != "" {
		b.WriteString(trimmedSetup)
		if !strings.HasSuffix(trimmedSetup, "\n") {
			b.WriteByte('\n')
		}
	}
	// 子命令显式关闭 fd 3 并将 fd 0 指向 /dev/null，防止子命令抢占控制通道
	b.WriteString(strings.TrimSpace(targetCmd))
	b.WriteString(" </dev/null 3<&- &\n")
	b.WriteString("PID=$!\n")
	b.WriteString(`(
  IFS= read -r _ || true
  pkill -TERM -P "$PID" 2>/dev/null || true
  kill -TERM "$PID" 2>/dev/null || true
  if kill -0 "$PID" 2>/dev/null; then
    sleep 1 2>/dev/null || true
    pkill -KILL -P "$PID" 2>/dev/null || true
    kill -KILL "$PID" 2>/dev/null || true
  fi
) <&3 3<&- >/dev/null 2>&1 &
WATCHER=$!
exec 3<&-
trap 'pkill -TERM -P "$PID" 2>/dev/null || true; kill -TERM "$PID" 2>/dev/null || true; kill -TERM "$WATCHER" 2>/dev/null || true' HUP INT TERM
wait "$PID" 2>/dev/null
RET=$?
kill -TERM "$WATCHER" 2>/dev/null || true
exit "$RET"`)
	return b.String()
}

// RemoteStream 封装受控的远端 SSH 流式执行会话，确保关闭或上下文取消时安全终止远端进程并归还连接池引用。
type RemoteStream struct {
	pool   *Pool
	cfg    config.ServerConfig
	client *ssh.Client
	sess   *ssh.Session

	stdin  io.WriteCloser
	stdout io.Reader
	stderr io.Reader

	doneCh    chan struct{}
	stopWatch chan struct{}
	waitErr   error

	closeOnce sync.Once
	closeErr  error
}

// StartManagedStream 启动受生命周期托管的远端 SSH 流式命令
func (p *Pool) StartManagedStream(ctx context.Context, cfg config.ServerConfig, cmd string) (*RemoteStream, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	client, err := p.acquireEntryClient(cfg)
	if err != nil {
		return nil, err
	}

	// 若建连期间上层已取消，立即归还引用并不再创建会话
	if err := ctx.Err(); err != nil {
		p.releaseEntryClient(cfg, client)
		return nil, err
	}

	session, err := client.NewSession()
	if err != nil {
		var openErr *ssh.OpenChannelError
		if errors.As(err, &openErr) && openErr.Reason == ssh.Prohibited {
			p.releaseEntryClient(cfg, client)
			return nil, fmt.Errorf("SSH 并发会话数已达上限，请稍后重试: %w", err)
		}
		// 连接可能已半开失效，仅当指针匹配时淘汰并重试一次
		p.releaseEntryClient(cfg, client)
		p.closeClientIfMatch(cfg, client)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		client, err = p.acquireEntryClient(cfg)
		if err != nil {
			return nil, err
		}
		session, err = client.NewSession()
		if err != nil {
			p.releaseEntryClient(cfg, client)
			return nil, fmt.Errorf("创建 SSH 会话失败: %w", err)
		}
	}

	cleanupOnFail := func() {
		_ = session.Close()
		p.releaseEntryClient(cfg, client)
	}

	if err := ctx.Err(); err != nil {
		cleanupOnFail()
		return nil, err
	}

	stdinPipe, err := session.StdinPipe()
	if err != nil {
		cleanupOnFail()
		return nil, fmt.Errorf("创建 SSH Stdin 管道失败: %w", err)
	}
	stdoutPipe, err := session.StdoutPipe()
	if err != nil {
		cleanupOnFail()
		return nil, fmt.Errorf("创建 SSH Stdout 管道失败: %w", err)
	}
	stderrPipe, err := session.StderrPipe()
	if err != nil {
		cleanupOnFail()
		return nil, fmt.Errorf("创建 SSH Stderr 管道失败: %w", err)
	}

	if err := session.Start(cmd); err != nil {
		cleanupOnFail()
		return nil, fmt.Errorf("启动远程流式命令失败: %w", err)
	}

	rs := &RemoteStream{
		pool:      p,
		cfg:       cfg,
		client:    client,
		sess:      session,
		stdin:     stdinPipe,
		stdout:    stdoutPipe,
		stderr:    stderrPipe,
		doneCh:    make(chan struct{}),
		stopWatch: make(chan struct{}),
	}

	go func() {
		rs.waitErr = session.Wait()
		close(rs.doneCh)
	}()

	if ctx.Done() != nil {
		go func() {
			select {
			case <-ctx.Done():
				_ = rs.Close()
			case <-rs.stopWatch:
			}
		}()
	}

	return rs, nil
}

// Stdout 返回远端标准输出流
func (rs *RemoteStream) Stdout() io.Reader {
	return rs.stdout
}

// Stderr 返回远端标准错误流
func (rs *RemoteStream) Stderr() io.Reader {
	return rs.stderr
}

// Done 返回远端命令结束通知通道
func (rs *RemoteStream) Done() <-chan struct{} {
	return rs.doneCh
}

// Wait 等待远端命令结束并返回退出状态（并发安全）
func (rs *RemoteStream) Wait() error {
	<-rs.doneCh
	return rs.waitErr
}

// Close 幂等关闭流会话：先通过 stdin 发送退出信号与 EOF 触发远端看门狗清理，等待通道自然退出后再回收资源
func (rs *RemoteStream) Close() error {
	rs.closeOnce.Do(func() {
		close(rs.stopWatch)

		if rs.stdin != nil {
			_, _ = rs.stdin.Write([]byte("q\n"))
			_ = rs.stdin.Close()
		}
		if rs.sess != nil {
			_ = rs.sess.Signal(ssh.SIGTERM)
		}

		timer := time.NewTimer(2 * time.Second)
		select {
		case <-rs.doneCh:
			timer.Stop()
		case <-timer.C:
			if rs.sess != nil {
				_ = rs.sess.Signal(ssh.SIGKILL)
				_ = rs.sess.Close()
			}
			grace := time.NewTimer(500 * time.Millisecond)
			select {
			case <-rs.doneCh:
			case <-grace.C:
			}
			grace.Stop()
		}

		if rs.sess != nil {
			rs.closeErr = rs.sess.Close()
		}
		if rs.pool != nil {
			rs.pool.releaseEntryClient(rs.cfg, rs.client)
		}
	})
	return rs.closeErr
}
