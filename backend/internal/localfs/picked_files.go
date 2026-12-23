package localfs

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	pickedFileTTL       = 30 * time.Minute
	maxPickedFileTokens = 256
)

// PickedFileMeta 描述经本机交互式系统弹窗选中的文件元数据（不向前端暴露绝对路径）
type PickedFileMeta struct {
	Token string `json:"token"`
	Name  string `json:"name"`
	Size  int64  `json:"size"`
}

// PickFilesResult 描述多文件选择弹窗返回给前端的安全结果
type PickFilesResult struct {
	Cancelled bool             `json:"cancelled"`
	Files     []PickedFileMeta `json:"files"`
}

type pickedFileEntry struct {
	path      string
	name      string
	size      int64
	expiresAt time.Time
}

// PickedFileStore 仅保存本机用户通过系统弹窗显式选择的文件 Token 映射
type PickedFileStore struct {
	mu      sync.Mutex
	entries map[string]pickedFileEntry
	order   []string
	ttl     time.Duration
	nowFn   func() time.Time
}

// NewPickedFileStore 创建默认 TTL 的临时文件 Token 存储
func NewPickedFileStore() *PickedFileStore {
	return &PickedFileStore{
		entries: make(map[string]pickedFileEntry),
		ttl:     pickedFileTTL,
		nowFn:   time.Now,
	}
}

func (s *PickedFileStore) pruneExpiredLocked(now time.Time) {
	if len(s.entries) == 0 {
		return
	}
	kept := s.order[:0]
	for _, tok := range s.order {
		ent, ok := s.entries[tok]
		if !ok {
			continue
		}
		if !now.Before(ent.expiresAt) {
			delete(s.entries, tok)
			continue
		}
		kept = append(kept, tok)
	}
	s.order = kept
}

func (s *PickedFileStore) generateToken() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

// RegisterPaths 校验并注册本机路径为随机 Token（自动跳过不存在项与目录）
func (s *PickedFileStore) RegisterPaths(paths []string) []PickedFileMeta {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.nowFn()
	s.pruneExpiredLocked(now)

	out := make([]PickedFileMeta, 0, len(paths))
	for _, raw := range paths {
		clean := filepath.Clean(raw)
		if clean == "" || clean == "." {
			continue
		}
		info, err := os.Stat(clean)
		if err != nil || info.IsDir() || !info.Mode().IsRegular() {
			continue
		}
		tok, err := s.generateToken()
		if err != nil {
			continue
		}
		name := filepath.Base(clean)
		s.entries[tok] = pickedFileEntry{
			path:      clean,
			name:      name,
			size:      info.Size(),
			expiresAt: now.Add(s.ttl),
		}
		s.order = append(s.order, tok)
		for len(s.order) > maxPickedFileTokens {
			evicted := s.order[0]
			s.order = s.order[1:]
			delete(s.entries, evicted)
		}
		out = append(out, PickedFileMeta{
			Token: tok,
			Name:  name,
			Size:  info.Size(),
		})
	}
	return out
}

// Resolve 依据随机 Token 解析真实本机文件路径与文件名
func (s *PickedFileStore) Resolve(token string) (string, string, bool) {
	if token == "" {
		return "", "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.nowFn()
	s.pruneExpiredLocked(now)

	ent, ok := s.entries[token]
	if !ok {
		return "", "", false
	}
	return ent.path, ent.name, true
}

// Release 释放不再需要的 Token
func (s *PickedFileStore) Release(tokens ...string) {
	if len(tokens) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	drop := make(map[string]struct{}, len(tokens))
	for _, tok := range tokens {
		if tok == "" {
			continue
		}
		delete(s.entries, tok)
		drop[tok] = struct{}{}
	}
	if len(drop) == 0 {
		return
	}
	kept := s.order[:0]
	for _, tok := range s.order {
		if _, removed := drop[tok]; !removed {
			kept = append(kept, tok)
		}
	}
	s.order = kept
}
