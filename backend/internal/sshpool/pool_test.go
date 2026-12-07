package sshpool

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"monitor-server/internal/config"
)

func TestGetServerLockIsolation(t *testing.T) {
	pool := NewPool()
	cfgA := config.ServerConfig{User: "root", Host: "10.0.0.1", Port: 22, AuthType: "password"}
	cfgB := config.ServerConfig{User: "root", Host: "10.0.0.2", Port: 22, AuthType: "password"}

	lockA1 := pool.getServerLock(clientKey(cfgA))
	lockA2 := pool.getServerLock(clientKey(cfgA))
	lockB := pool.getServerLock(clientKey(cfgB))

	if lockA1 != lockA2 {
		t.Fatal("expected identical lock pointer for same server key")
	}
	if lockA1 == lockB {
		t.Fatal("expected distinct lock pointers for different server keys")
	}

	// 验证不同主机锁互不阻塞
	lockA1.Lock()
	defer lockA1.Unlock()

	lockedB := lockB.TryLock()
	if !lockedB {
		t.Fatal("expected host B lock to be acquirable while host A is locked")
	}
	lockB.Unlock()
}

func TestCloseClientIfMatch(t *testing.T) {
	pool := NewPool()
	cfg := config.ServerConfig{User: "root", Host: "10.0.0.1", Port: 22, AuthType: "password"}
	key := clientKey(cfg)

	client1 := &ssh.Client{}
	client2 := &ssh.Client{}

	pool.mu.Lock()
	pool.clients[key] = &pooledClient{client: client2, lastUsed: time.Now()}
	pool.mu.Unlock()

	// 传入旧指针 client1，不应误删已替换的 client2
	pool.closeClientIfMatch(cfg, client1)

	pool.mu.Lock()
	current, ok := pool.clients[key]
	pool.mu.Unlock()

	if !ok || current == nil || current.client != client2 {
		t.Fatalf("expected client2 to remain in pool when closing mismatched target")
	}

	// 清理测试占位指针，避免 close 真实 nil Conn 触发 panic
	pool.mu.Lock()
	delete(pool.clients, key)
	pool.mu.Unlock()
}

func TestDoCoalescedSingleflightAndTTLCache(t *testing.T) {
	pool := NewPool()
	defer pool.CloseAll()

	var execCount atomic.Int32
	var wg sync.WaitGroup
	const callers = 8

	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			val, err := pool.DoCoalesced("metrics:test", 2*time.Second, false, func() (any, error) {
				execCount.Add(1)
				time.Sleep(40 * time.Millisecond)
				return "ok-snapshot", nil
			})
			if err != nil || val != "ok-snapshot" {
				t.Errorf("unexpected coalesced result: val=%v err=%v", val, err)
			}
		}()
	}
	wg.Wait()

	if got := execCount.Load(); got != 1 {
		t.Fatalf("expected 1 coalesced execution across %d concurrent callers, got %d", callers, got)
	}

	// TTL 内再次请求应直接命中缓存而不触发执行
	val, err := pool.DoCoalesced("metrics:test", 2*time.Second, false, func() (any, error) {
		execCount.Add(1)
		return "should-not-run", nil
	})
	if err != nil || val != "ok-snapshot" {
		t.Fatalf("expected TTL cache hit, got val=%v err=%v", val, err)
	}
	if got := execCount.Load(); got != 1 {
		t.Fatalf("expected cache hit with still 1 execution, got %d", got)
	}

	// force=true 绕过缓存重新执行
	val, err = pool.DoCoalesced("metrics:test", 2*time.Second, true, func() (any, error) {
		execCount.Add(1)
		return "fresh-snapshot", nil
	})
	if err != nil || val != "fresh-snapshot" {
		t.Fatalf("expected forced refresh value, got val=%v err=%v", val, err)
	}
	if got := execCount.Load(); got != 2 {
		t.Fatalf("expected 2 executions after force=true, got %d", got)
	}

	stats := pool.Stats()
	if stats.CoalescedHits == 0 || stats.CacheHits == 0 {
		t.Fatalf("expected non-zero coalescedHits and cacheHits, got %+v", stats)
	}

	// 错误不应写入缓存
	_, err = pool.DoCoalesced("metrics:err", 2*time.Second, false, func() (any, error) {
		return nil, errors.New("boom")
	})
	if err == nil {
		t.Fatal("expected error")
	}
	pool.cacheMu.Lock()
	_, cachedErr := pool.cache["metrics:err"]
	pool.cacheMu.Unlock()
	if cachedErr {
		t.Fatal("error result must not be cached")
	}
}

func TestIdleReaperEvictsExpiredEntries(t *testing.T) {
	pool := NewPool()
	defer pool.CloseAll()

	pool.mu.Lock()
	pool.idleTimeout = 30 * time.Millisecond
	pool.clients["idle@127.0.0.1:22:password"] = &pooledClient{
		client:   nil, // 模拟无底层网络连接对象时安全清理 map 与统计
		lastUsed: time.Now().Add(-100 * time.Millisecond),
		active:   0,
	}
	pool.clients["busy@127.0.0.1:22:password"] = &pooledClient{
		client:   nil,
		lastUsed: time.Now().Add(-100 * time.Millisecond),
		active:   1,
	}
	pool.mu.Unlock()

	pool.reapIdle()

	pool.mu.Lock()
	_, hasIdle := pool.clients["idle@127.0.0.1:22:password"]
	_, hasBusy := pool.clients["busy@127.0.0.1:22:password"]
	pool.mu.Unlock()

	if hasIdle {
		t.Fatal("expected idle connection to be evicted")
	}
	if !hasBusy {
		t.Fatal("expected active connection with active=1 to stay retained")
	}
}
