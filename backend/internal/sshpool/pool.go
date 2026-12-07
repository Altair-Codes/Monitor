package sshpool

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
	"monitor-server/internal/config"
)

const (
	defaultPoolIdleTimeout    = 90 * time.Second
	defaultKeepaliveThreshold = 20 * time.Second
	defaultMaxConcurrentPerHost = 3
	defaultMaxCacheEntries    = 128
)

type pooledClient struct {
	client   *ssh.Client
	lastUsed time.Time
	active   int
}

type inflightCall struct {
	done chan struct{}
	val  any
	err  error
}

type cacheItem struct {
	val       any
	expiresAt time.Time
	cachedAt  time.Time
}

type PoolStats struct {
	ActiveConnections int    `json:"activeConnections"`
	IdleConnections   int    `json:"idleConnections"`
	InFlightCommands  int64  `json:"inFlightCommands"`
	CoalescedHits     uint64 `json:"coalescedHits"`
	CacheHits         uint64 `json:"cacheHits"`
	ReapedConnections uint64 `json:"reapedConnections"`
	CacheEntries      int    `json:"cacheEntries"`
	IdleTimeoutSec    int    `json:"idleTimeoutSec"`
	MaxPerHost        int    `json:"maxPerHost"`
}

type Pool struct {
	mu                sync.Mutex
	clients           map[string]*pooledClient
	serverLocks       map[string]*sync.Mutex
	semaphores        map[string]chan struct{}
	reapTimer         *time.Timer
	idleTimeout       time.Duration
	keepaliveInterval time.Duration
	maxPerHost        int
	closed            bool

	flightMu sync.Mutex
	inFlight map[string]*inflightCall

	cacheMu sync.Mutex
	cache   map[string]cacheItem

	inFlightCount atomic.Int64
	coalescedHits atomic.Uint64
	cacheHits     atomic.Uint64
	reapedCount   atomic.Uint64
}

func NewPool() *Pool {
	return &Pool{
		clients:           make(map[string]*pooledClient),
		serverLocks:       make(map[string]*sync.Mutex),
		semaphores:        make(map[string]chan struct{}),
		idleTimeout:       defaultPoolIdleTimeout,
		keepaliveInterval: defaultKeepaliveThreshold,
		maxPerHost:        defaultMaxConcurrentPerHost,
		inFlight:          make(map[string]*inflightCall),
		cache:             make(map[string]cacheItem),
	}
}

// clientKey 依据连接要素生成唯一 key，凭证变动时自动换新连接
func clientKey(cfg config.ServerConfig) string {
	return fmt.Sprintf("%s@%s:%d:%s", cfg.User, cfg.Host, cfg.Port, cfg.AuthType)
}

// ServerCachePrefix 返回用于缓存隔离与失效的主机前缀
func ServerCachePrefix(cfg config.ServerConfig) string {
	return fmt.Sprintf("%s@%s:%d|", cfg.User, cfg.Host, cfg.Port)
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

func (p *Pool) getServerSemaphore(key string) chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	if sem, ok := p.semaphores[key]; ok {
		return sem
	}
	limit := p.maxPerHost
	if limit <= 0 {
		limit = defaultMaxConcurrentPerHost
	}
	sem := make(chan struct{}, limit)
	p.semaphores[key] = sem
	return sem
}

// scheduleReaperLocked 事件驱动空闲回收：仅在池内存在连接时定时唤醒，无连接时 0 定时器 0 唤醒
func (p *Pool) scheduleReaperLocked() {
	if p.closed || p.idleTimeout <= 0 || len(p.clients) == 0 {
		if p.reapTimer != nil {
			p.reapTimer.Stop()
			p.reapTimer = nil
		}
		return
	}

	now := time.Now()
	nextDelay := p.idleTimeout
	for _, entry := range p.clients {
		if entry.active > 0 {
			continue
		}
		rem := p.idleTimeout - now.Sub(entry.lastUsed)
		if rem < 10*time.Millisecond {
			rem = 10 * time.Millisecond
		}
		if rem < nextDelay {
			nextDelay = rem
		}
	}

	if p.reapTimer != nil {
		p.reapTimer.Stop()
	}
	p.reapTimer = time.AfterFunc(nextDelay, p.reapIdle)
}

func (p *Pool) reapIdle() {
	var toClose []*ssh.Client
	now := time.Now()

	p.mu.Lock()
	if !p.closed && p.idleTimeout > 0 {
		for k, entry := range p.clients {
			if entry.active == 0 && now.Sub(entry.lastUsed) >= p.idleTimeout {
				if entry.client != nil {
					toClose = append(toClose, entry.client)
				}
				delete(p.clients, k)
			}
		}
	}
	p.scheduleReaperLocked()
	p.mu.Unlock()

	if len(toClose) > 0 {
		p.reapedCount.Add(uint64(len(toClose)))
		for _, c := range toClose {
			_ = c.Close()
		}
	}
}

func (p *Pool) acquireEntryClient(cfg config.ServerConfig) (*ssh.Client, error) {
	client, err := p.GetClient(cfg)
	if err != nil {
		return nil, err
	}
	key := clientKey(cfg)
	p.mu.Lock()
	if entry, ok := p.clients[key]; ok && entry.client == client {
		entry.active++
		entry.lastUsed = time.Now()
	}
	p.mu.Unlock()
	return client, nil
}

func (p *Pool) releaseEntryClient(cfg config.ServerConfig, target *ssh.Client) {
	key := clientKey(cfg)
	p.mu.Lock()
	if entry, ok := p.clients[key]; ok && entry.client == target {
		if entry.active > 0 {
			entry.active--
		}
		entry.lastUsed = time.Now()
		p.scheduleReaperLocked()
	}
	p.mu.Unlock()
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
	entry, ok := p.clients[key]
	p.mu.Unlock()

	if ok && entry != nil && entry.client != nil {
		// 20 秒内刚成功交互过的连接直接复用，省去翻倍 keepalive 往返包；超过阈值再探活
		if p.keepaliveInterval <= 0 || time.Since(entry.lastUsed) < p.keepaliveInterval || checkClientAlive(entry.client, 3*time.Second) {
			p.mu.Lock()
			if p.clients[key] == entry {
				entry.lastUsed = time.Now()
			}
			p.mu.Unlock()
			return entry.client, nil
		}
		// 连接失效，移除并异步关闭，避免阻塞当前请求
		stale := entry.client
		p.mu.Lock()
		if p.clients[key] == entry {
			delete(p.clients, key)
			p.scheduleReaperLocked()
		}
		p.mu.Unlock()
		go func(c *ssh.Client) { _ = c.Close() }(stale)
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
	p.clients[key] = &pooledClient{
		client:   newClient,
		lastUsed: time.Now(),
	}
	p.scheduleReaperLocked()
	p.mu.Unlock()
	return newClient, nil
}

// RunCommand 在目标主机上执行单条 Shell 命令，含主机级并发排队限流与上下文超时控制
func (p *Pool) RunCommand(cfg config.ServerConfig, command string, timeout time.Duration) (string, error) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}

	key := clientKey(cfg)
	sem := p.getServerSemaphore(key)
	waitTimer := time.NewTimer(timeout)
	select {
	case sem <- struct{}{}:
		waitTimer.Stop()
	case <-waitTimer.C:
		return "", fmt.Errorf("SSH 并发请求排队超时 (%v)，已自动保护目标主机负载", timeout)
	}
	defer func() {
		<-sem
	}()

	p.inFlightCount.Add(1)
	defer p.inFlightCount.Add(-1)

	client, err := p.acquireEntryClient(cfg)
	if err != nil {
		return "", err
	}

	session, err := client.NewSession()
	if err != nil {
		var openErr *ssh.OpenChannelError
		if errors.As(err, &openErr) && openErr.Reason == ssh.Prohibited {
			p.releaseEntryClient(cfg, client)
			return "", fmt.Errorf("SSH 并发会话数已达上限，请稍后重试: %w", err)
		}
		// 仅在当前连接的指针未发生变化时关闭并重连，避免误杀其他协程刚重建的连接
		p.releaseEntryClient(cfg, client)
		p.closeClientIfMatch(cfg, client)
		client, err = p.acquireEntryClient(cfg)
		if err != nil {
			return "", err
		}
		session, err = client.NewSession()
		if err != nil {
			p.releaseEntryClient(cfg, client)
			return "", fmt.Errorf("创建 SSH 会话失败: %w", err)
		}
	}
	defer p.releaseEntryClient(cfg, client)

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
	if entry, ok := p.clients[key]; ok && entry != nil && entry.client == target {
		toClose = entry.client
		delete(p.clients, key)
		p.scheduleReaperLocked()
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
	entry, ok := p.clients[key]
	if ok {
		delete(p.clients, key)
		p.scheduleReaperLocked()
	}
	p.mu.Unlock()
	if ok && entry != nil && entry.client != nil {
		_ = entry.client.Close()
	}
}

// ReleaseIdle 立即回收所有当前无活跃会话的空闲 SSH 连接
func (p *Pool) ReleaseIdle() int {
	var toClose []*ssh.Client
	p.mu.Lock()
	for k, entry := range p.clients {
		if entry == nil || entry.active == 0 {
			if entry != nil && entry.client != nil {
				toClose = append(toClose, entry.client)
			}
			delete(p.clients, k)
		}
	}
	p.scheduleReaperLocked()
	p.mu.Unlock()

	if len(toClose) > 0 {
		p.reapedCount.Add(uint64(len(toClose)))
		for _, c := range toClose {
			_ = c.Close()
		}
	}
	return len(toClose)
}

// CloseAll 停机时释放全部连接与定时器
func (p *Pool) CloseAll() {
	var toClose []*ssh.Client
	p.mu.Lock()
	p.closed = true
	if p.reapTimer != nil {
		p.reapTimer.Stop()
		p.reapTimer = nil
	}
	for k, entry := range p.clients {
		if entry != nil && entry.client != nil {
			toClose = append(toClose, entry.client)
		}
		delete(p.clients, k)
	}
	p.mu.Unlock()

	for _, c := range toClose {
		_ = c.Close()
	}
	p.ClearCache()
}

// DoCoalesced 对同主机只读探测提供并发请求合并 (singleflight) 与极短 TTL 缓存，显著削减远端 SSH 与 Docker 负载
func (p *Pool) DoCoalesced(cacheKey string, ttl time.Duration, force bool, fn func() (any, error)) (any, error) {
	now := time.Now()
	if !force && ttl > 0 {
		p.cacheMu.Lock()
		if item, ok := p.cache[cacheKey]; ok {
			if now.Before(item.expiresAt) {
				p.cacheMu.Unlock()
				p.cacheHits.Add(1)
				return item.val, nil
			}
			delete(p.cache, cacheKey)
		}
		p.cacheMu.Unlock()
	}

	p.flightMu.Lock()
	if call, ok := p.inFlight[cacheKey]; ok {
		p.flightMu.Unlock()
		p.coalescedHits.Add(1)
		<-call.done
		return call.val, call.err
	}
	call := &inflightCall{done: make(chan struct{})}
	p.inFlight[cacheKey] = call
	p.flightMu.Unlock()

	val, err := fn()
	call.val = val
	call.err = err
	close(call.done)

	p.flightMu.Lock()
	delete(p.inFlight, cacheKey)
	p.flightMu.Unlock()

	if err == nil && ttl > 0 {
		p.cacheMu.Lock()
		p.pruneCacheLocked(time.Now())
		p.cache[cacheKey] = cacheItem{
			val:       val,
			cachedAt:  time.Now(),
			expiresAt: time.Now().Add(ttl),
		}
		p.cacheMu.Unlock()
	}
	return val, err
}

func (p *Pool) pruneCacheLocked(now time.Time) {
	for k, item := range p.cache {
		if !now.Before(item.expiresAt) {
			delete(p.cache, k)
		}
	}
	if len(p.cache) < defaultMaxCacheEntries {
		return
	}
	var oldestKey string
	var oldestTime time.Time
	for k, item := range p.cache {
		if oldestKey == "" || item.cachedAt.Before(oldestTime) {
			oldestKey = k
			oldestTime = item.cachedAt
		}
	}
	if oldestKey != "" {
		delete(p.cache, oldestKey)
	}
}

// InvalidatePrefix 清理指定服务器前缀的短缓存（如容器启停后立即失效）
func (p *Pool) InvalidatePrefix(prefix string) {
	if prefix == "" {
		return
	}
	p.cacheMu.Lock()
	for k := range p.cache {
		if strings.Contains(k, prefix) {
			delete(p.cache, k)
		}
	}
	p.cacheMu.Unlock()
}

// ClearCache 清空全部可重建内存缓存
func (p *Pool) ClearCache() {
	p.cacheMu.Lock()
	clear(p.cache)
	p.cacheMu.Unlock()
}

// Stats 返回当前连接池与去重节省计数
func (p *Pool) Stats() PoolStats {
	p.mu.Lock()
	active := 0
	idle := 0
	for _, entry := range p.clients {
		if entry == nil {
			continue
		}
		if entry.active > 0 {
			active++
		} else {
			idle++
		}
	}
	timeoutSec := int(p.idleTimeout.Seconds())
	maxHost := p.maxPerHost
	p.mu.Unlock()

	p.cacheMu.Lock()
	cacheLen := len(p.cache)
	p.cacheMu.Unlock()

	return PoolStats{
		ActiveConnections: active,
		IdleConnections:   idle,
		InFlightCommands:  p.inFlightCount.Load(),
		CoalescedHits:     p.coalescedHits.Load(),
		CacheHits:         p.cacheHits.Load(),
		ReapedConnections: p.reapedCount.Load(),
		CacheEntries:      cacheLen,
		IdleTimeoutSec:    timeoutSec,
		MaxPerHost:        maxHost,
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
