package transfer

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"monitor-server/internal/audit"
	"monitor-server/internal/config"
	"monitor-server/internal/localfs"
)

type chunkCall struct {
	realPath string
	offset   int64
	length   int64
}

type mockFetcher struct {
	mu           sync.Mutex
	files        map[string][]byte
	mtimes       map[string]int64
	manifest     *RemoteManifest
	inspectErr   error
	scanErr      error
	failRule     func(callIdx int, realPath string, offset, length int64) error
	calls        []chunkCall
	chunkDelay   time.Duration
}

func newMockFetcher() *mockFetcher {
	return &mockFetcher{
		files:  make(map[string][]byte),
		mtimes: make(map[string]int64),
	}
}

func (f *mockFetcher) InspectFile(_ context.Context, _ config.ServerConfig, _ TaskKind, _, targetPath string) (RemoteFileMeta, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.inspectErr != nil {
		return RemoteFileMeta{}, f.inspectErr
	}
	data, ok := f.files[targetPath]
	if !ok {
		return RemoteFileMeta{}, fmt.Errorf("file not found: %s", targetPath)
	}
	return RemoteFileMeta{
		CleanTarget: targetPath,
		RealTarget:  targetPath,
		FileName:    filepath.Base(targetPath),
		Size:        int64(len(data)),
		ModTimeUnix: f.mtimes[targetPath],
		HasGzip:     true,
	}, nil
}

func (f *mockFetcher) ScanManifest(_ context.Context, _ config.ServerConfig, _ TaskKind, _, _ string, _ []string) (RemoteManifest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.scanErr != nil {
		return RemoteManifest{}, f.scanErr
	}
	if f.manifest == nil {
		return RemoteManifest{}, errors.New("no mock manifest")
	}
	cp := *f.manifest
	cp.Entries = append([]ManifestEntry(nil), f.manifest.Entries...)
	return cp, nil
}

func (f *mockFetcher) FetchChunk(ctx context.Context, _ config.ServerConfig, realPath string, offset, length int64, _ bool, dst io.Writer) (int64, error) {
	if f.chunkDelay > 0 {
		timer := time.NewTimer(f.chunkDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return 0, ctx.Err()
		case <-timer.C:
		}
	}

	f.mu.Lock()
	idx := len(f.calls)
	f.calls = append(f.calls, chunkCall{realPath: realPath, offset: offset, length: length})
	rule := f.failRule
	data := f.files[realPath]
	f.mu.Unlock()

	if rule != nil {
		if err := rule(idx, realPath, offset, length); err != nil {
			return 0, err
		}
	}

	end := offset + length
	if offset < 0 || end > int64(len(data)) {
		return 0, fmt.Errorf("out of range [%d:%d]", offset, end)
	}
	n, err := dst.Write(data[offset:end])
	return int64(n), err
}

func waitForTaskTerminal(t *testing.T, mgr *Manager, taskID string) TaskSnapshot {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		snap, ok := mgr.Get(taskID)
		if !ok {
			t.Fatalf("task %s vanished", taskID)
		}
		if snap.Status != StatusRunning {
			return snap
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for task %s", taskID)
	return TaskSnapshot{}
}

func makeDeterministicBytes(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte((i*31 + 17) % 251)
	}
	return b
}

func TestSingleFileChunkResumeAndExactMerge(t *testing.T) {
	dataDir := t.TempDir()
	saveDir := t.TempDir()
	prefs, err := localfs.NewPreferencesManager(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	auditMgr := audit.NewAuditManager(50)

	const chunkSize = 64 * 1024
	const totalSize = 5*chunkSize + 12345 // 6 个分片
	raw := makeDeterministicBytes(totalSize)
	remotePath := "/data/attachments/big-attachment.bin"

	mf := newMockFetcher()
	mf.files[remotePath] = raw
	mf.mtimes[remotePath] = 1733400000
	// 让第 3 个分片（offset == 2*chunkSize）在首轮 3 次重试均失败，触发断点暂停/失败
	mf.failRule = func(_ int, _ string, offset, _ int64) error {
		if offset == 2*chunkSize {
			return errors.New("simulated network drop on chunk 2")
		}
		return nil
	}

	mgr := NewManager(dataDir, mf, prefs, auditMgr)
	mgr.SetChunkSizeForTest(chunkSize)

	cfg := config.ServerConfig{ID: "srv-1", Name: "prod"}
	res, err := mgr.Start(cfg, StartRequest{
		Kind:     KindFile,
		ServerID: cfg.ID,
		Path:     remotePath,
		SaveDir:  saveDir,
	})
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	failedSnap := waitForTaskTerminal(t, mgr, res.Task.ID)
	if failedSnap.Status != StatusFailed || !failedSnap.Resumable {
		t.Fatalf("expected resumable failed task, got %+v", failedSnap)
	}
	if _, err := os.Stat(failedSnap.PartPath); err != nil {
		t.Fatalf("expected part file preserved: %v", err)
	}

	// 记录哪些分片已落盘，恢复网络并重新发起下载（验证自动命中断点 + 跳过已完成分片）
	mf.mu.Lock()
	mf.failRule = nil
	callsBeforeResume := len(mf.calls)
	mf.mu.Unlock()

	resumedRes, err := mgr.Start(cfg, StartRequest{
		Kind:     KindFile,
		ServerID: cfg.ID,
		Path:     remotePath,
		SaveDir:  saveDir,
	})
	if err != nil {
		t.Fatalf("Resume via Start failed: %v", err)
	}
	if !resumedRes.Resumed || resumedRes.Task.ID != res.Task.ID {
		t.Fatalf("expected same task resumed, got %+v", resumedRes)
	}

	doneSnap := waitForTaskTerminal(t, mgr, res.Task.ID)
	if doneSnap.Status != StatusCompleted {
		t.Fatalf("expected completed after resume, got %+v", doneSnap)
	}

	// 验证在中断前成功的那批分片没有在 Resume 后被重复请求
	mf.mu.Lock()
	afterCalls := mf.calls[callsBeforeResume:]
	mf.mu.Unlock()
	if len(afterCalls) >= 6 {
		t.Fatalf("expected completed chunks to be skipped on resume, got %d calls on resume", len(afterCalls))
	}

	merged, err := os.ReadFile(doneSnap.TargetPath)
	if err != nil {
		t.Fatalf("read final file failed: %v", err)
	}
	if sha256.Sum256(merged) != sha256.Sum256(raw) {
		t.Fatalf("merged file sha256 mismatch")
	}
	if _, err := os.Stat(doneSnap.MetaPath); !os.IsNotExist(err) {
		t.Fatalf("expected meta file cleaned up after merge")
	}
}

func TestBatchDirectoryChunkResumeAndZipPacking(t *testing.T) {
	dataDir := t.TempDir()
	saveDir := t.TempDir()
	prefs, err := localfs.NewPreferencesManager(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	const chunkSize = 64 * 1024
	smallData := []byte("hello-中文日志-small\n")
	bigData := makeDeterministicBytes(3*chunkSize + 777) // 4 个分片

	smallRemote := "/data/logs/20261205/应用.log"
	bigRemote := "/data/logs/20261205/huge.bin"

	mf := newMockFetcher()
	mf.files[smallRemote] = smallData
	mf.files[bigRemote] = bigData
	mf.manifest = &RemoteManifest{
		BaseDir:     "/data/logs",
		ArchiveName: "20261205.zip",
		TotalBytes:  int64(len(smallData) + len(bigData)),
		HasGzip:     true,
		Entries: []ManifestEntry{
			{RelPath: "20261205", Type: "dir", Mode: 0o755, ModTimeUnix: 1733400000},
			{RelPath: "20261205/empty-sub", Type: "dir", Mode: 0o755, ModTimeUnix: 1733400000},
			{RelPath: "20261205/应用.log", RealPath: smallRemote, Type: "file", Size: int64(len(smallData)), Mode: 0o644, ModTimeUnix: 1733400000},
			{RelPath: "20261205/huge.bin", RealPath: bigRemote, Type: "file", Size: int64(len(bigData)), Mode: 0o644, ModTimeUnix: 1733400000},
			{RelPath: "20261205/latest", Type: "symlink", LinkTarget: "应用.log", ModTimeUnix: 1733400000},
		},
	}

	// 让 huge.bin 的第 2 个分片失败，使 smallRemote 和 huge.bin 前 1 片先落盘
	mf.failRule = func(_ int, realPath string, offset, _ int64) error {
		if realPath == bigRemote && offset == chunkSize {
			return errors.New("drop mid-file")
		}
		return nil
	}

	mgr := NewManager(dataDir, mf, prefs, nil)
	mgr.SetChunkSizeForTest(chunkSize)

	cfg := config.ServerConfig{ID: "srv-zip", Name: "prod"}
	res, err := mgr.Start(cfg, StartRequest{
		Kind:     KindBatchZip,
		ServerID: cfg.ID,
		BaseDir:  "/data/logs",
		Names:    []string{"20261205"},
		SaveDir:  saveDir,
	})
	if err != nil {
		t.Fatalf("Start batch zip failed: %v", err)
	}

	failedSnap := waitForTaskTerminal(t, mgr, res.Task.ID)
	if failedSnap.Status != StatusFailed || !failedSnap.Resumable {
		t.Fatalf("expected failed resumable zip task, got %+v", failedSnap)
	}

	// 清除故障，继续下载；确认 smallRemote 与 huge.bin 第 0 分片不再被请求
	mf.mu.Lock()
	mf.failRule = nil
	callsBefore := len(mf.calls)
	mf.mu.Unlock()

	if _, err := mgr.Resume(res.Task.ID, cfg); err != nil {
		t.Fatalf("Resume failed: %v", err)
	}
	doneSnap := waitForTaskTerminal(t, mgr, res.Task.ID)
	if doneSnap.Status != StatusCompleted {
		t.Fatalf("expected completed zip task, got %+v", doneSnap)
	}

	mf.mu.Lock()
	resumedCalls := mf.calls[callsBefore:]
	mf.mu.Unlock()
	for _, c := range resumedCalls {
		if c.realPath == smallRemote {
			t.Fatalf("expected completed small file %s to be skipped on resume", smallRemote)
		}
		if c.realPath == bigRemote && c.offset == 0 {
			t.Fatalf("expected completed chunk 0 of %s to be skipped on resume", bigRemote)
		}
	}

	if _, err := os.Stat(doneSnap.StagingDir); !os.IsNotExist(err) {
		t.Fatalf("expected staging dir %s cleaned up", doneSnap.StagingDir)
	}

	// 验证最终生成的 ZIP 包内容完全正确
	zr, err := zip.OpenReader(doneSnap.TargetPath)
	if err != nil {
		t.Fatalf("zip.OpenReader failed: %v", err)
	}
	defer zr.Close()

	entries := make(map[string][]byte)
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			entries[f.Name] = nil
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		entries[f.Name] = b
	}

	if _, ok := entries["20261205/"]; !ok {
		t.Fatal("missing 20261205/ dir in zip")
	}
	if _, ok := entries["20261205/empty-sub/"]; !ok {
		t.Fatal("missing empty-sub/ dir in zip")
	}
	if !bytes.Equal(entries["20261205/应用.log"], smallData) {
		t.Fatalf("utf8 file mismatch")
	}
	if !bytes.Equal(entries["20261205/huge.bin"], bigData) {
		t.Fatalf("big chunked file mismatch in zip")
	}
	if string(entries["20261205/latest"]) != "应用.log" {
		t.Fatalf("symlink mismatch: %q", string(entries["20261205/latest"]))
	}
}

func TestPauseDeleteAndPersistedRestartRecovery(t *testing.T) {
	dataDir := t.TempDir()
	saveDir := t.TempDir()
	prefs, _ := localfs.NewPreferencesManager(dataDir)

	const chunkSize = 64 * 1024
	raw := makeDeterministicBytes(4 * chunkSize)
	remotePath := "/tmp/slow.bin"

	mf := newMockFetcher()
	mf.files[remotePath] = raw
	mf.chunkDelay = 80 * time.Millisecond

	mgr := NewManager(dataDir, mf, prefs, nil)
	mgr.SetChunkSizeForTest(chunkSize)

	cfg := config.ServerConfig{ID: "srv-p", Name: "prod"}
	res, err := mgr.Start(cfg, StartRequest{
		Kind:     KindFile,
		ServerID: cfg.ID,
		Path:     remotePath,
		SaveDir:  saveDir,
	})
	if err != nil {
		t.Fatal(err)
	}

	time.Sleep(100 * time.Millisecond)
	paused, err := mgr.Pause(res.Task.ID)
	if err != nil {
		t.Fatalf("Pause failed: %v", err)
	}
	if paused.Status != StatusPaused || !paused.Resumable {
		t.Fatalf("expected paused & resumable, got %+v", paused)
	}

	// 模拟重启加载 store：将保留断点状态
	mgr2 := NewManager(dataDir, mf, prefs, nil)
	mgr2.SetChunkSizeForTest(chunkSize)
	loaded, ok := mgr2.Get(res.Task.ID)
	if !ok || loaded.Status != StatusPaused || !loaded.Resumable {
		t.Fatalf("expected recovered paused task after restart, got %+v (ok=%v)", loaded, ok)
	}

	// 删除未完成任务应当清理本地 .part 与 .meta.json
	if err := mgr2.Delete(res.Task.ID); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if _, err := os.Stat(paused.PartPath); !os.IsNotExist(err) {
		t.Fatalf("expected part file removed on delete")
	}
	if _, err := os.Stat(paused.MetaPath); !os.IsNotExist(err) {
		t.Fatalf("expected meta file removed on delete")
	}
}

func TestRejectsOver4GBLimit(t *testing.T) {
	dataDir := t.TempDir()
	saveDir := t.TempDir()
	mf := newMockFetcher()
	mf.inspectErr = errors.New("文件大小 4.50 GB 超过单次 4.00 GB 下载上限")
	mgr := NewManager(dataDir, mf, nil, nil)

	_, err := mgr.Start(config.ServerConfig{ID: "srv-1"}, StartRequest{
		Kind:    KindFile,
		Path:    "/tmp/huge.iso",
		SaveDir: saveDir,
	})
	if err == nil {
		t.Fatal("expected >4GB error")
	}
	if list := mgr.List(); len(list) != 0 {
		t.Fatalf("expected no leftover task on preflight failure, got %d", len(list))
	}
}
