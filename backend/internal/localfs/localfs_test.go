package localfs

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreferencesManagerLifecycle(t *testing.T) {
	dataDir := t.TempDir()
	defaultDir := t.TempDir()

	mgr, err := NewPreferencesManager(dataDir)
	if err != nil {
		t.Fatalf("NewPreferencesManager failed: %v", err)
	}

	status := mgr.GetStatus()
	if status.DownloadDir != "" || status.DownloadDirExists {
		t.Fatalf("expected empty initial downloadDir, got %+v", status)
	}
	if status.SystemDownloadsDir == "" {
		t.Fatalf("expected non-empty SystemDownloadsDir")
	}

	// 设置非法/不存在目录必须报错
	nonExistent := filepath.Join(dataDir, "does-not-exist")
	if _, err := mgr.SetDownloadDir(nonExistent); err == nil {
		t.Fatalf("expected non-existent directory to be rejected")
	}

	// 设置文件而非目录必须报错
	regularFile := filepath.Join(dataDir, "a.txt")
	if err := os.WriteFile(regularFile, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.SetDownloadDir(regularFile); err == nil {
		t.Fatalf("expected regular file to be rejected")
	}

	// 设置有效目录并重新加载持久化验证
	updated, err := mgr.SetDownloadDir(defaultDir)
	if err != nil {
		t.Fatalf("SetDownloadDir failed: %v", err)
	}
	if updated.DownloadDir != filepath.Clean(defaultDir) || !updated.DownloadDirExists {
		t.Fatalf("unexpected status after SetDownloadDir: %+v", updated)
	}

	mgr.SetLastDownloadDir(dataDir)

	reloaded, err := NewPreferencesManager(dataDir)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	st2 := reloaded.GetStatus()
	if st2.DownloadDir != filepath.Clean(defaultDir) || st2.LastDownloadDir != filepath.Clean(dataDir) {
		t.Fatalf("persisted preferences mismatch: %+v", st2)
	}

	// 清空默认目录恢复每次询问
	cleared, err := reloaded.SetDownloadDir("")
	if err != nil {
		t.Fatalf("clear downloadDir failed: %v", err)
	}
	if cleared.DownloadDir != "" || cleared.DownloadDirExists {
		t.Fatalf("expected cleared downloadDir, got %+v", cleared)
	}
}

func TestSanitizeAndUniquePath(t *testing.T) {
	if got := SanitizeFileName("../../etc/passwd"); got != "passwd" {
		t.Fatalf("unexpected sanitized name: %q", got)
	}
	if got := SanitizeFileName(`a<b>c:d/e\f?g*h`); got != "f_g_h" {
		t.Fatalf("unexpected sanitized windows chars: %q", got)
	}
	if got := SanitizeFileName("   "); got != "download.bin" {
		t.Fatalf("expected fallback download.bin, got %q", got)
	}

	dir := t.TempDir()
	// 创建冲突文件与复合扩展名冲突文件
	if err := os.WriteFile(filepath.Join(dir, "report.log"), []byte("1"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "report (1).log"), []byte("2"), 0644); err != nil {
		t.Fatal(err)
	}
	nextLog := ResolveUniqueFilePath(dir, "report.log")
	if filepath.Base(nextLog) != "report (2).log" {
		t.Fatalf("expected report (2).log, got %s", nextLog)
	}

	if err := os.WriteFile(filepath.Join(dir, "files-20261205.tar.gz"), []byte("a"), 0644); err != nil {
		t.Fatal(err)
	}
	nextTar := ResolveUniqueFilePath(dir, "files-20261205.tar.gz")
	if filepath.Base(nextTar) != "files-20261205 (1).tar.gz" {
		t.Fatalf("expected compound extension rename, got %s", nextTar)
	}
}

func TestAtomicSaveSuccessAndCleanupOnFailure(t *testing.T) {
	dir := t.TempDir()

	// 1. SaveDir 模式自动避让重名
	r1, err := AtomicSave(SaveOptions{SaveDir: dir, FileName: "app.log"}, func(w io.Writer) (int64, error) {
		n, err := w.Write([]byte("hello"))
		return int64(n), err
	})
	if err != nil {
		t.Fatalf("first SaveDir AtomicSave failed: %v", err)
	}
	if r1.FileName != "app.log" || r1.Size != 5 {
		t.Fatalf("unexpected r1: %+v", r1)
	}

	r2, err := AtomicSave(SaveOptions{SaveDir: dir, FileName: "app.log"}, func(w io.Writer) (int64, error) {
		n, err := w.Write([]byte("world!"))
		return int64(n), err
	})
	if err != nil {
		t.Fatalf("second SaveDir AtomicSave failed: %v", err)
	}
	if r2.FileName != "app (1).log" || r2.Size != 6 {
		t.Fatalf("unexpected r2: %+v", r2)
	}

	// 2. SavePath 模式显式覆盖指定路径
	explicitPath := filepath.Join(dir, "app.log")
	r3, err := AtomicSave(SaveOptions{SavePath: explicitPath}, func(w io.Writer) (int64, error) {
		n, err := w.Write([]byte("replaced"))
		return int64(n), err
	})
	if err != nil {
		t.Fatalf("SavePath AtomicSave failed: %v", err)
	}
	content, err := os.ReadFile(r3.SavedPath)
	if err != nil || string(content) != "replaced" {
		t.Fatalf("expected replaced file content, got %q, err=%v", string(content), err)
	}

	// 3. 写入失败时必须自动清理 .part 临时文件且不损坏原文件
	_, err = AtomicSave(SaveOptions{SavePath: explicitPath}, func(w io.Writer) (int64, error) {
		_, _ = w.Write([]byte("partial"))
		return 7, errors.New("stream broken")
	})
	if err == nil {
		t.Fatalf("expected error from failed writeFn")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".part") {
			t.Fatalf("leftover .part file found: %s", entry.Name())
		}
	}
	stillIntact, _ := os.ReadFile(explicitPath)
	if string(stillIntact) != "replaced" {
		t.Fatalf("original file corrupted after failed save: %q", string(stillIntact))
	}
}
