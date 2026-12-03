package sshpool

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"monitor-server/internal/config"
)

type Pool struct {
	mu          sync.Mutex
	clients     map[string]*ssh.Client
	serverLocks map[string]*sync.Mutex
}

func NewPool() *Pool {
	return &Pool{
		clients:     make(map[string]*ssh.Client),
		serverLocks: make(map[string]*sync.Mutex),
	}
}

// clientKey 依据连接要素生成唯一 key，凭证变动时自动换新连接
func clientKey(cfg config.ServerConfig) string {
	return fmt.Sprintf("%s@%s:%d:%s", cfg.User, cfg.Host, cfg.Port, cfg.AuthType)
}

func (p *Pool) getServerLock(key string) *sync.Mutex {
	p.mu.Lock()
	defer p.mu.Unlock()
	if lock, ok := p.serverLocks[key]; ok {
		return lock
	}
	lock := &sync.Mutex{}
	p.serverLocks[key] = lock
	return lock
}

func checkClientAlive(client *ssh.Client, timeout time.Duration) bool {
	done := make(chan error, 1)
	go func() {
		_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
		done <- err
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-done:
		return err == nil
	case <-timer.C:
		return false
	}
}

// GetClient 获取或建立针对目标主机的 SSH Client
func (p *Pool) GetClient(cfg config.ServerConfig) (*ssh.Client, error) {
	key := clientKey(cfg)
	hostMu := p.getServerLock(key)
	hostMu.Lock()
	defer hostMu.Unlock()

	p.mu.Lock()
	client, ok := p.clients[key]
	p.mu.Unlock()

	if ok {
		// 带 3 秒超时的快速健康检查探测连接是否有效，避免半开连接长期挂起
		if checkClientAlive(client, 3*time.Second) {
			return client, nil
		}
		// 连接失效，移除并异步关闭，避免阻塞当前请求
		p.mu.Lock()
		if p.clients[key] == client {
			delete(p.clients, key)
		}
		p.mu.Unlock()
		go func(c *ssh.Client) { _ = c.Close() }(client)
	}

	authMethods, err := buildAuthMethods(cfg)
	if err != nil {
		return nil, err
	}

	sshConfig := &ssh.ClientConfig{
		User:            cfg.User,
		Auth:            authMethods,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         8 * time.Second,
	}

	addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	newClient, err := ssh.Dial("tcp", addr, sshConfig)
	if err != nil {
		return nil, FormatSSHError(err)
	}

	p.mu.Lock()
	p.clients[key] = newClient
	p.mu.Unlock()
	return newClient, nil
}

// RunCommand 在目标主机上执行单条 Shell 命令，包含上下文超时控制
func (p *Pool) RunCommand(cfg config.ServerConfig, command string, timeout time.Duration) (string, error) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}

	client, err := p.GetClient(cfg)
	if err != nil {
		return "", err
	}

	session, err := client.NewSession()
	if err != nil {
		var openErr *ssh.OpenChannelError
		if errors.As(err, &openErr) && openErr.Reason == ssh.Prohibited {
			return "", fmt.Errorf("SSH 并发会话数已达上限，请稍后重试: %w", err)
		}
		// 仅在当前连接的指针未发生变化时关闭并重连，避免误杀其他协程刚重建的连接
		p.closeClientIfMatch(cfg, client)
		client, err = p.GetClient(cfg)
		if err != nil {
			return "", err
		}
		session, err = client.NewSession()
		if err != nil {
			return "", fmt.Errorf("创建 SSH 会话失败: %w", err)
		}
	}

	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- session.Run(command)
	}()

	select {
	case <-ctx.Done():
		go func(s *ssh.Session) {
			_ = s.Signal(ssh.SIGKILL)
			_ = s.Close()
		}(session)
		return "", fmt.Errorf("执行超时 (%v)", timeout)
	case err := <-done:
		_ = session.Close()
		out := stdout.String()
		errOut := stderr.String()
		if err != nil {
			if errOut != "" {
				return out, fmt.Errorf("%w: %s", err, errOut)
			}
			return out, err
		}
		return out, nil
	}
}

// closeClientIfMatch 仅关闭并移除与目标指针一致的连接，避免误杀已重建连接
func (p *Pool) closeClientIfMatch(cfg config.ServerConfig, target *ssh.Client) {
	p.mu.Lock()
	key := clientKey(cfg)
	var toClose *ssh.Client
	if client, ok := p.clients[key]; ok && client == target {
		toClose = client
		delete(p.clients, key)
	}
	p.mu.Unlock()
	if toClose != nil {
		go func(c *ssh.Client) { _ = c.Close() }(toClose)
	}
}

// CloseClient 主动关闭指定主机的连接
func (p *Pool) CloseClient(cfg config.ServerConfig) {
	p.mu.Lock()
	key := clientKey(cfg)
	client, ok := p.clients[key]
	if ok {
		delete(p.clients, key)
	}
	p.mu.Unlock()
	if ok && client != nil {
		_ = client.Close()
	}
}

// buildAuthMethods 构造 SSH 凭证，同时支持密码、PAM keyboard-interactive 以及私钥
func buildAuthMethods(cfg config.ServerConfig) ([]ssh.AuthMethod, error) {
	authMethods := []ssh.AuthMethod{}
	if cfg.AuthType == "key" && cfg.PrivateKey != "" {
		var signer ssh.Signer
		var err error
		if cfg.Passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(cfg.PrivateKey), []byte(cfg.Passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(cfg.PrivateKey))
		}
		if err != nil {
			return nil, fmt.Errorf("解析 SSH 私钥失败: %w", err)
		}
		authMethods = append(authMethods, ssh.PublicKeys(signer))
	} else if cfg.Password != "" {
		authMethods = append(authMethods, ssh.Password(cfg.Password))
		// 兼备 keyboard-interactive 挑战响应认证（适应各类 Linux PAM 策略）
		authMethods = append(authMethods, ssh.KeyboardInteractive(func(user, instruction string, questions []string, echos []bool) ([]string, error) {
			answers := make([]string, len(questions))
			for i := range questions {
				answers[i] = cfg.Password
			}
			return answers, nil
		}))
	} else {
		return nil, errors.New("未提供密码或私钥凭证")
	}
	return authMethods, nil
}

// FormatSSHError 将底层生硬的 Go 加密错误转换为精准、具备运维指导意义的中文提示
func FormatSSHError(err error) error {
	if err == nil {
		return nil
	}
	errStr := err.Error()
	if strings.Contains(errStr, "unable to authenticate") || strings.Contains(errStr, "handshake failed") {
		return errors.New("SSH 认证失败：用户名或密码错误；若密码确定无误，通常是目标服务器安全策略禁用了 root 密码登录（如配置了 PermitRootLogin prohibit-password），请尝试普通账号登录或改用 SSH 私钥认证")
	}
	if strings.Contains(errStr, "connection refused") {
		return errors.New("网络连接被拒绝：目标主机已联通，但 22 端口未监听或被本机/服务器防火墙阻断")
	}
	if strings.Contains(errStr, "i/o timeout") || strings.Contains(errStr, "timed out") {
		return errors.New("网络连接超时：无法路由至目标 IP，请确认目标可达且 VPN/内网路由畅通")
	}
	return err
}

// TestConnection 测试与目标主机的连通性
func (p *Pool) TestConnection(cfg config.ServerConfig) (time.Duration, error) {
	start := time.Now()
	// 临时直连测试，不复用池子，确保实时性
	authMethods, err := buildAuthMethods(cfg)
	if err != nil {
		return 0, err
	}

	sshConfig := &ssh.ClientConfig{
		User:            cfg.User,
		Auth:            authMethods,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         6 * time.Second,
	}

	addr := net.JoinHostPort(cfg.Host, fmt.Sprintf("%d", cfg.Port))
	client, err := ssh.Dial("tcp", addr, sshConfig)
	if err != nil {
		return 0, FormatSSHError(err)
	}
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		return 0, FormatSSHError(err)
	}
	defer session.Close()

	if err := session.Run("echo ping"); err != nil {
		return 0, FormatSSHError(err)
	}

	return time.Since(start), nil
}
