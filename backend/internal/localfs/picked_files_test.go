package localfs

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPickedFileStoreLifecycle(t *testing.T) {
	tmpDir := t.TempDir()
	fileA := filepath.Join(tmpDir, "alpha.txt")
	fileB := filepath.Join(tmpDir, "beta.log")
	subDir := filepath.Join(tmpDir, "nested-dir")

	if err := os.WriteFile(fileA, []byte("hello"), 0600); err != nil {
		t.Fatalf("write fileA failed: %v", err)
	}
	if err := os.WriteFile(fileB, []byte("world!"), 0600); err != nil {
		t.Fatalf("write fileB failed: %v", err)
	}
	if err := os.Mkdir(subDir, 0700); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}

	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	store := NewPickedFileStore()
	store.ttl = 5 * time.Minute
	store.nowFn = func() time.Time { return now }

	metas := store.RegisterPaths([]string{fileA, subDir, filepath.Join(tmpDir, "missing.bin"), fileB})
	if len(metas) != 2 {
		t.Fatalf("expected 2 valid regular files, got %d", len(metas))
	}
	if metas[0].Name != "alpha.txt" || metas[0].Size != 5 {
		t.Fatalf("unexpected meta[0]: %+v", metas[0])
	}
	if metas[1].Name != "beta.log" || metas[1].Size != 6 {
		t.Fatalf("unexpected meta[1]: %+v", metas[1])
	}

	if _, _, ok := store.Resolve("nonexistent-token"); ok {
		t.Fatalf("unknown token must be rejected")
	}

	gotPath, gotName, ok := store.Resolve(metas[0].Token)
	if !ok || gotPath != filepath.Clean(fileA) || gotName != "alpha.txt" {
		t.Fatalf("unexpected resolve result: ok=%v path=%q name=%q", ok, gotPath, gotName)
	}

	store.Release(metas[0].Token)
	if _, _, ok := store.Resolve(metas[0].Token); ok {
		t.Fatalf("released token must not resolve")
	}

	// 过期后自动清理
	now = now.Add(6 * time.Minute)
	if _, _, ok := store.Resolve(metas[1].Token); ok {
		t.Fatalf("expired token must not resolve")
	}
}
