package sshpool

import (
	"testing"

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
	pool.clients[key] = client2
	pool.mu.Unlock()

	// 传入旧指针 client1，不应误删已替换的 client2
	pool.closeClientIfMatch(cfg, client1)

	pool.mu.Lock()
	current, ok := pool.clients[key]
	pool.mu.Unlock()

	if !ok || current != client2 {
		t.Fatalf("expected client2 to remain in pool when closing mismatched target")
	}

	// 清理测试占位指针，避免 close 真实 nil Conn 触发 panic
	pool.mu.Lock()
	delete(pool.clients, key)
	pool.mu.Unlock()
}
