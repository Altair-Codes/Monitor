package transfer

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"monitor-server/internal/audit"
	"monitor-server/internal/config"
	"monitor-server/internal/localfs"
	"monitor-server/internal/storage"
)

type activeControl struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// Manager 负责分段拆包下载、断点持久化、并发控制及目录封装 ZIP
type Manager struct {
	mu         sync.RWMutex
	storePath  string
	chunkSize  int64
	fetcher    RemoteFetcher
	localPrefs *localfs.PreferencesManager
	auditMgr   *audit.AuditManager

	tasks  map[string]*TaskSnapshot
	order  []string
	active map[string]*activeControl
}

type singleFileMeta struct {
	RemoteSize  int64  `json:"remoteSize"`
	RemoteMtime int64  `json:"remoteMtime"`
	ChunkSize   int64  `json:"chunkSize"`
	DoneChunks  []bool `json:"doneChunks"`
}

// NewManager 创建传输调度器并从本地恢复未完成断点记录
func NewManager(
	dataDir string,
	fetcher RemoteFetcher,
	localPrefs *localfs.PreferencesManager,
	auditMgr *audit.AuditManager,
) *Manager {
	resolved := strings.TrimSpace(dataDir)
	if resolved == "" {
		resolved = os.TempDir()
	}
	_ = os.MkdirAll(resolved, 0755)

	m := &Manager{
		storePath:  filepath.Join(resolved, "transfer_tasks.json"),
		chunkSize:  DefaultChunkSize,
		fetcher:    fetcher,
		localPrefs: localPrefs,
		auditMgr:   auditMgr,
		tasks:      make(map[string]*TaskSnapshot),
		active:     make(map[string]*activeControl),
	}
	m.loadStore()
	return m
}

// SetChunkSizeForTest 允许单元测试调整分片大小（需 > 0）
func (m *Manager) SetChunkSizeForTest(size int64) {
	if size > 0 {
		m.mu.Lock()
		m.chunkSize = size
		m.mu.Unlock()
	}
}

func (m *Manager) getChunkSize() int64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.chunkSize <= 0 {
		return DefaultChunkSize
	}
	return m.chunkSize
}

func (m *Manager) loadStore() {
	raw, err := os.ReadFile(m.storePath)
	if err != nil || len(strings.TrimSpace(string(raw))) == 0 {
		return
	}
	var list []TaskSnapshot
	if err := json.Unmarshal(raw, &list); err != nil {
		return
	}
	for _, item := range list {
		cp := cloneSnapshot(&item)
		if cp.Status == StatusRunning {
			// 应用重启后曾运行中的任务切换为已暂停断点
			cp.Status = StatusPaused
			cp.SpeedBytesPerSec = 0
			cp.EtaSeconds = 0
			cp.Stage = StageDownloading
			cp.Error = "应用已重启，可继续从断点下载"
		}
		if cp.Status != StatusCompleted {
			cp.Resumable = hasResumeArtifacts(&cp)
			if !cp.Resumable && cp.Status == StatusPaused {
				cp.Status = StatusFailed
				cp.Error = "本地断点临时文件不存在，请删除后重新下载"
			}
		}
		m.tasks[cp.ID] = &cp
		m.order = append(m.order, cp.ID)
	}
}

func (m *Manager) persistStoreLocked() {
	list := make([]TaskSnapshot, 0, len(m.order))
	for _, id := range m.order {
		if t, ok := m.tasks[id]; ok {
			list = append(list, cloneSnapshot(t))
		}
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return
	}
	_ = writeFileAtomic(m.storePath, data)
}

func writeFileAtomic(dst string, data []byte) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-meta-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func cloneSnapshot(src *TaskSnapshot) TaskSnapshot {
	cp := *src
	if src.RemoteNames != nil {
		cp.RemoteNames = append([]string(nil), src.RemoteNames...)
	}
	if src.CompletedAt != nil {
		t := *src.CompletedAt
		cp.CompletedAt = &t
	}
	return cp
}

func newTaskID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("dl-%d-%s", time.Now().UnixNano(), hex.EncodeToString(b[:]))
}

func computeFingerprint(cfg config.ServerConfig, req StartRequest) (string, error) {
	var parts []string
	switch req.Kind {
	case KindFile:
		cleanPath, err := storage.ValidateAbsoluteDirPath(req.Path)
		if err != nil {
			return "", err
		}
		parts = []string{string(KindFile), cfg.ID, cleanPath}
	case KindAttachment:
		ap, cleanPath, err := storage.ValidateAttachmentTarget(cfg, req.Root, req.Path)
		if err != nil {
			return "", err
		}
		parts = []string{string(KindAttachment), cfg.ID, ap.Path, cleanPath}
	case KindBatchZip:
		cleanBase, cleanNames, err := storage.ValidateBatchDownloadPaths(req.BaseDir, req.Names)
		if err != nil {
			return "", err
		}
		sortedNames := append([]string(nil), cleanNames...)
		sort.Strings(sortedNames)
		parts = append([]string{string(KindBatchZip), cfg.ID, cleanBase}, sortedNames...)
	case KindAttachmentDirZip:
		ap, cleanTarget, err := storage.ValidateAttachmentTarget(cfg, req.Root, req.Path)
		if err != nil {
			return "", err
		}
		parts = []string{string(KindAttachmentDirZip), cfg.ID, ap.Path, cleanTarget}
	default:
		return "", fmt.Errorf("不支持的下载任务类型: %s", req.Kind)
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:16]), nil
}

func hasResumeArtifacts(t *TaskSnapshot) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case KindFile, KindAttachment:
		if strings.TrimSpace(t.PartPath) == "" {
			return false
		}
		info, err := os.Stat(t.PartPath)
		return err == nil && !info.IsDir()
	case KindBatchZip, KindAttachmentDirZip:
		if strings.TrimSpace(t.StagingDir) == "" {
			return false
		}
		info, err := os.Stat(filepath.Join(t.StagingDir, "manifest.json"))
		return err == nil && !info.IsDir()
	default:
		return false
	}
}

func cleanupTaskArtifacts(t *TaskSnapshot) {
	if t == nil || t.Status == StatusCompleted {
		return
	}
	if strings.TrimSpace(t.PartPath) != "" {
		_ = os.Remove(t.PartPath)
	}
	if strings.TrimSpace(t.MetaPath) != "" {
		_ = os.Remove(t.MetaPath)
	}
	if strings.TrimSpace(t.StagingDir) != "" {
		_ = os.RemoveAll(t.StagingDir)
	}
	if strings.TrimSpace(t.TargetPath) != "" {
		_ = os.Remove(t.TargetPath + ".monitor-zip-part")
	}
}

// List 返回按最新优先排列的所有任务快照
func (m *Manager) List() []TaskSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]TaskSnapshot, 0, len(m.order))
	for i := len(m.order) - 1; i >= 0; i-- {
		if t, ok := m.tasks[m.order[i]]; ok {
			out = append(out, cloneSnapshot(t))
		}
	}
	return out
}

// Get 返回单个任务快照
func (m *Manager) Get(taskID string) (TaskSnapshot, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	t, ok := m.tasks[taskID]
	if !ok {
		return TaskSnapshot{}, false
	}
	return cloneSnapshot(t), true
}

// Start 创建新的分段下载任务，或在命中相同未完成断点时自动续传
func (m *Manager) Start(cfg config.ServerConfig, req StartRequest) (StartResult, error) {
	if m.fetcher == nil {
		return StartResult{}, errors.New("下载传输适配器未初始化")
	}

	fp, err := computeFingerprint(cfg, req)
	if err != nil {
		return StartResult{}, err
	}

	// 检查是否存在可复用的活动/断点任务
	var existingID string
	var staleIDs []string

	var explicitSavePath string
	if strings.TrimSpace(req.SavePath) != "" {
		explicitSavePath, err = localfs.ExpandPath(req.SavePath)
		if err != nil {
			return StartResult{}, err
		}
	}

	m.mu.RLock()
	for _, id := range m.order {
		t, ok := m.tasks[id]
		if !ok || t.Fingerprint != fp || t.Status == StatusCompleted {
			continue
		}
		if t.Status == StatusRunning {
			snap := cloneSnapshot(t)
			m.mu.RUnlock()
			return StartResult{Task: snap, Resumed: true}, nil
		}
		if hasResumeArtifacts(t) && (explicitSavePath == "" || explicitSavePath == t.TargetPath) {
			existingID = id
		} else {
			staleIDs = append(staleIDs, id)
		}
	}
	m.mu.RUnlock()

	if existingID != "" {
		resumed, err := m.Resume(existingID, cfg)
		if err == nil {
			return StartResult{Task: resumed, Resumed: true}, nil
		}
	}

	// 清理已失去本地断点文件的陈旧失败任务，保持队列干净
	for _, staleID := range staleIDs {
		_ = m.Delete(staleID)
	}

	// 前置远端探测（确保错误在返回前即可准确拦截，不留下空任务）
	probeCtx, cancelProbe := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancelProbe()

	var (
		fileMeta RemoteFileMeta
		manifest RemoteManifest
	)

	switch req.Kind {
	case KindFile, KindAttachment:
		fileMeta, err = m.fetcher.InspectFile(probeCtx, cfg, req.Kind, req.Root, req.Path)
		if err != nil {
			return StartResult{}, err
		}
	case KindBatchZip, KindAttachmentDirZip:
		scanDir := req.BaseDir
		if req.Kind == KindAttachmentDirZip {
			scanDir = req.Path
		}
		manifest, err = m.fetcher.ScanManifest(probeCtx, cfg, req.Kind, req.Root, scanDir, req.Names)
		if err != nil {
			return StartResult{}, err
		}
	default:
		return StartResult{}, fmt.Errorf("不支持的任务类型: %s", req.Kind)
	}

	suggestedFileName := fileMeta.FileName
	if req.Kind == KindBatchZip || req.Kind == KindAttachmentDirZip {
		suggestedFileName = manifest.ArchiveName
	}

	targetPath, targetDir, err := resolveTargetDestination(req.SavePath, req.SaveDir, suggestedFileName)
	if err != nil {
		return StartResult{}, err
	}

	now := time.Now()
	taskID := newTaskID()
	chunkSize := m.getChunkSize()

	snap := &TaskSnapshot{
		ID:          taskID,
		Fingerprint: fp,
		ServerID:    cfg.ID,
		ServerName:  cfg.Name,
		Kind:        req.Kind,
		Status:      StatusRunning,
		Stage:       StageDownloading,
		FileName:    filepath.Base(targetPath),
		TargetPath:  targetPath,
		TargetDir:   targetDir,
		Resumable:   true,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	var prebuiltManifest *RemoteManifest

	if req.Kind == KindFile || req.Kind == KindAttachment {
		totalChunks := int((fileMeta.Size + chunkSize - 1) / chunkSize)
		if fileMeta.Size == 0 {
			totalChunks = 1
		}
		basePartName := fmt.Sprintf(".%s.%s.monitor-part", filepath.Base(targetPath), taskID)
		partPath := filepath.Join(targetDir, basePartName)
		metaPath := partPath + ".meta.json"

		snap.RemotePath = fileMeta.CleanTarget
		snap.RemoteRoot = req.Root
		snap.RemoteSize = fileMeta.Size
		snap.RemoteMtime = fileMeta.ModTimeUnix
		snap.HasGzip = fileMeta.HasGzip
		snap.PartPath = partPath
		snap.MetaPath = metaPath
		snap.TotalBytes = fileMeta.Size
		snap.TotalChunks = totalChunks
		snap.TotalFiles = 1
	} else {
		stagingDir := filepath.Join(targetDir, fmt.Sprintf(".monitor-dl-%s", taskID))
		if err := os.MkdirAll(filepath.Join(stagingDir, "files"), 0755); err != nil {
			return StartResult{}, fmt.Errorf("创建本地暂存目录失败: %w", err)
		}
		totalChunks, totalFiles := countManifestWork(manifest.Entries, chunkSize)
		snap.RemoteBaseDir = manifest.BaseDir
		snap.RemoteRoot = req.Root
		snap.RemotePath = req.Path
		snap.RemoteNames = append([]string(nil), req.Names...)
		snap.HasGzip = manifest.HasGzip
		snap.StagingDir = stagingDir
		snap.TotalBytes = manifest.TotalBytes
		snap.TotalChunks = totalChunks
		snap.TotalFiles = totalFiles

		// 初始化 manifest.json 并持久化到暂存目录
		manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			_ = os.RemoveAll(stagingDir)
			return StartResult{}, err
		}
		if err := writeFileAtomic(filepath.Join(stagingDir, "manifest.json"), manifestBytes); err != nil {
			_ = os.RemoveAll(stagingDir)
			return StartResult{}, fmt.Errorf("保存目录清单失败: %w", err)
		}
		prebuiltManifest = &manifest
	}

	m.mu.Lock()
	m.tasks[taskID] = snap
	m.order = append(m.order, taskID)
	m.persistStoreLocked()
	retSnap := cloneSnapshot(snap)
	m.mu.Unlock()

	m.launchTask(taskID, cfg, prebuiltManifest)
	return StartResult{Task: retSnap, Resumed: false}, nil
}

func resolveTargetDestination(rawSavePath, rawSaveDir, suggestedFileName string) (string, string, error) {
	if strings.TrimSpace(rawSavePath) != "" {
		expanded, err := localfs.ExpandPath(rawSavePath)
		if err != nil {
			return "", "", err
		}
		dir := filepath.Dir(expanded)
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			return "", "", fmt.Errorf("保存目录不存在: %s", dir)
		}
		safeBase := localfs.SanitizeFileName(filepath.Base(expanded))
		return filepath.Join(dir, safeBase), dir, nil
	}

	if strings.TrimSpace(rawSaveDir) != "" {
		expandedDir, err := localfs.ExpandPath(rawSaveDir)
		if err != nil {
			return "", "", err
		}
		info, err := os.Stat(expandedDir)
		if err != nil || !info.IsDir() {
			return "", "", fmt.Errorf("默认下载目录不存在: %s", expandedDir)
		}
		uniquePath := localfs.ResolveUniqueFilePath(expandedDir, suggestedFileName)
		return uniquePath, expandedDir, nil
	}

	return "", "", errors.New("未指定保存路径或默认下载目录")
}

func countManifestWork(entries []ManifestEntry, chunkSize int64) (totalChunks int, totalFiles int) {
	for _, e := range entries {
		if e.Type != "file" {
			continue
		}
		totalFiles++
		if e.Size == 0 {
			totalChunks++
		} else {
			totalChunks += int((e.Size + chunkSize - 1) / chunkSize)
		}
	}
	return totalChunks, totalFiles
}

func (m *Manager) launchTask(taskID string, cfg config.ServerConfig, prebuiltManifest *RemoteManifest) {
	ctx, cancel := context.WithCancel(context.Background())
	doneCh := make(chan struct{})

	m.mu.Lock()
	m.active[taskID] = &activeControl{cancel: cancel, done: doneCh}
	m.mu.Unlock()

	go func() {
		defer close(doneCh)
		defer func() {
			m.mu.Lock()
			delete(m.active, taskID)
			m.mu.Unlock()
		}()

		m.mu.RLock()
		t, ok := m.tasks[taskID]
		if !ok {
			m.mu.RUnlock()
			return
		}
		kind := t.Kind
		m.mu.RUnlock()

		var runErr error
		start := time.Now()
		switch kind {
		case KindFile, KindAttachment:
			runErr = m.runSingleFileTask(ctx, taskID, cfg)
		case KindBatchZip, KindAttachmentDirZip:
			runErr = m.runBatchZipTask(ctx, taskID, cfg, prebuiltManifest)
		}

		m.finishTaskExecution(taskID, cfg, runErr, time.Since(start))
	}()
}

func (m *Manager) finishTaskExecution(taskID string, cfg config.ServerConfig, runErr error, elapsed time.Duration) {
	m.mu.Lock()
	t, ok := m.tasks[taskID]
	if !ok {
		m.mu.Unlock()
		return
	}

	now := time.Now()
	t.UpdatedAt = now
	t.SpeedBytesPerSec = 0
	t.EtaSeconds = 0

	var auditAction, auditTarget, auditStatus, auditOutput, auditErrText string
	switch t.Kind {
	case KindAttachment, KindAttachmentDirZip:
		auditAction = "download_attachment"
		auditTarget = t.RemotePath
	case KindBatchZip:
		auditAction = "batch_download_files"
		auditTarget = t.RemoteBaseDir
	default:
		auditAction = "download_file"
		auditTarget = t.RemotePath
	}

	if runErr == nil {
		t.Status = StatusCompleted
		t.Stage = StageCompleted
		t.ProgressPercent = 100
		t.PackingPercent = 100
		t.Resumable = false
		t.Error = ""
		t.CompletedBytes = t.TotalBytes
		t.CompletedChunks = t.TotalChunks
		t.CompletedFiles = t.TotalFiles
		completedAt := now
		t.CompletedAt = &completedAt
		savedDir := t.TargetDir
		savedPath := t.TargetPath
		totalBytes := t.TotalBytes
		m.persistStoreLocked()
		m.mu.Unlock()

		if m.localPrefs != nil && savedDir != "" {
			m.localPrefs.SetLastDownloadDir(savedDir)
		}
		auditStatus = "success"
		auditOutput = fmt.Sprintf("%d bytes -> %s", totalBytes, savedPath)
	} else if errors.Is(runErr, context.Canceled) {
		if t.Status != StatusPaused {
			t.Status = StatusPaused
		}
		t.Resumable = hasResumeArtifacts(t)
		t.Error = ""
		m.persistStoreLocked()
		m.mu.Unlock()
		return
	} else {
		t.Status = StatusFailed
		t.Resumable = hasResumeArtifacts(t)
		t.Error = runErr.Error()
		m.persistStoreLocked()
		m.mu.Unlock()

		auditStatus = "failed"
		auditErrText = runErr.Error()
	}

	if m.auditMgr != nil && auditAction != "" {
		m.auditMgr.Record(cfg.ID, cfg.Name, auditAction, auditTarget, "Local-User", auditStatus, elapsed, auditOutput, auditErrText)
	}
}

// Pause 暂停正在运行的任务，保留所有已完成分片断点
func (m *Manager) Pause(taskID string) (TaskSnapshot, error) {
	m.mu.Lock()
	t, ok := m.tasks[taskID]
	if !ok {
		m.mu.Unlock()
		return TaskSnapshot{}, errors.New("未找到指定的下载任务")
	}
	ctrl := m.active[taskID]
	if t.Status == StatusRunning {
		t.Status = StatusPaused
		t.SpeedBytesPerSec = 0
		t.EtaSeconds = 0
		t.UpdatedAt = time.Now()
		m.persistStoreLocked()
	}
	m.mu.Unlock()

	if ctrl != nil {
		ctrl.cancel()
		<-ctrl.done
	}

	snap, ok := m.Get(taskID)
	if !ok {
		return TaskSnapshot{}, errors.New("任务已被移除")
	}
	return snap, nil
}

// Resume 从上次断点继续执行指定任务
func (m *Manager) Resume(taskID string, cfg config.ServerConfig) (TaskSnapshot, error) {
	m.mu.Lock()
	t, ok := m.tasks[taskID]
	if !ok {
		m.mu.Unlock()
		return TaskSnapshot{}, errors.New("未找到指定的下载任务")
	}
	if t.Status == StatusCompleted {
		snap := cloneSnapshot(t)
		m.mu.Unlock()
		return snap, nil
	}
	if t.Status == StatusRunning && m.active[taskID] != nil {
		snap := cloneSnapshot(t)
		m.mu.Unlock()
		return snap, nil
	}
	if !hasResumeArtifacts(t) {
		t.Resumable = false
		t.Status = StatusFailed
		t.Error = "本地断点文件已被移除，无法继续下载，请重新发起下载"
		m.persistStoreLocked()
		m.mu.Unlock()
		return TaskSnapshot{}, errors.New(t.Error)
	}

	t.Status = StatusRunning
	t.Stage = StageDownloading
	t.Error = ""
	t.SpeedBytesPerSec = 0
	t.EtaSeconds = 0
	t.UpdatedAt = time.Now()
	m.persistStoreLocked()
	snap := cloneSnapshot(t)
	m.mu.Unlock()

	m.launchTask(taskID, cfg, nil)
	return snap, nil
}

// Delete 取消并删除任务；对未完成任务同时清理其隐藏临时断点文件（绝不删除已完成文件）
func (m *Manager) Delete(taskID string) error {
	m.mu.RLock()
	ctrl := m.active[taskID]
	_, exists := m.tasks[taskID]
	m.mu.RUnlock()

	if !exists {
		return nil
	}
	if ctrl != nil {
		ctrl.cancel()
		<-ctrl.done
	}

	m.mu.Lock()
	t, ok := m.tasks[taskID]
	if ok {
		if t.Status != StatusCompleted {
			cleanupTaskArtifacts(t)
		}
		delete(m.tasks, taskID)
		filtered := make([]string, 0, len(m.order))
		for _, id := range m.order {
			if id != taskID {
				filtered = append(filtered, id)
			}
		}
		m.order = filtered
		m.persistStoreLocked()
	}
	m.mu.Unlock()
	return nil
}

// ClearCompleted 清理所有已完成任务记录（不删除本机已保存的成品文件）
func (m *Manager) ClearCompleted() {
	m.mu.Lock()
	defer m.mu.Unlock()
	filtered := make([]string, 0, len(m.order))
	for _, id := range m.order {
		t, ok := m.tasks[id]
		if !ok {
			continue
		}
		if t.Status == StatusCompleted {
			delete(m.tasks, id)
			continue
		}
		filtered = append(filtered, id)
	}
	m.order = filtered
	m.persistStoreLocked()
}

// Shutdown 优雅暂停全部活跃任务并落盘断点，供程序退出前调用
func (m *Manager) Shutdown() {
	m.mu.RLock()
	ctrls := make([]*activeControl, 0, len(m.active))
	for _, c := range m.active {
		ctrls = append(ctrls, c)
	}
	m.mu.RUnlock()

	for _, c := range ctrls {
		c.cancel()
	}
	for _, c := range ctrls {
		<-c.done
	}
}

type progressTracker struct {
	mgr        *Manager
	taskID     string
	totalBytes int64
	mu         sync.Mutex
	verified   int64
	inflight   int64
	lastSample time.Time
	lastBytes  int64
	ewmaSpeed  float64
}

func newProgressTracker(mgr *Manager, taskID string, totalBytes, initialVerified int64) *progressTracker {
	return &progressTracker{
		mgr:        mgr,
		taskID:     taskID,
		totalBytes: totalBytes,
		verified:   initialVerified,
		lastSample: time.Now(),
		lastBytes:  initialVerified,
	}
}

func (pt *progressTracker) addInflight(delta int64) {
	pt.mu.Lock()
	pt.inflight += delta
	if pt.inflight < 0 {
		pt.inflight = 0
	}
	pt.flushLocked(false, -1, -1)
	pt.mu.Unlock()
}

func (pt *progressTracker) commitChunk(chunkBytes, inflightConsumed int64, doneChunks, doneFiles int) {
	pt.mu.Lock()
	pt.inflight -= inflightConsumed
	if pt.inflight < 0 {
		pt.inflight = 0
	}
	pt.verified += chunkBytes
	pt.flushLocked(true, doneChunks, doneFiles)
	pt.mu.Unlock()
}

func (pt *progressTracker) rollbackInflight(inflightConsumed int64) {
	if inflightConsumed <= 0 {
		return
	}
	pt.mu.Lock()
	pt.inflight -= inflightConsumed
	if pt.inflight < 0 {
		pt.inflight = 0
	}
	pt.flushLocked(true, -1, -1)
	pt.mu.Unlock()
}

func (pt *progressTracker) flushLocked(force bool, doneChunks, doneFiles int) {
	now := time.Now()
	dt := now.Sub(pt.lastSample).Seconds()
	if !force && dt < 0.35 {
		return
	}
	current := pt.verified + pt.inflight
	if pt.totalBytes > 0 && current > pt.totalBytes {
		current = pt.totalBytes
	}

	if dt >= 0.35 {
		delta := current - pt.lastBytes
		if delta < 0 {
			delta = 0
		}
		instSpeed := float64(delta) / dt
		if pt.ewmaSpeed <= 0 {
			pt.ewmaSpeed = instSpeed
		} else {
			pt.ewmaSpeed = 0.35*instSpeed + 0.65*pt.ewmaSpeed
		}
		pt.lastSample = now
		pt.lastBytes = current
	}

	var pct float64
	if pt.totalBytes > 0 {
		pct = float64(current) * 100.0 / float64(pt.totalBytes)
		if pct > 99.9 && current < pt.totalBytes {
			pct = 99.9
		}
	}

	var eta int64
	speed := int64(pt.ewmaSpeed)
	if speed > 0 && pt.totalBytes > current {
		eta = (pt.totalBytes - current) / speed
	}

	pt.mgr.mu.Lock()
	if t, ok := pt.mgr.tasks[pt.taskID]; ok {
		t.CompletedBytes = current
		t.ProgressPercent = pct
		t.SpeedBytesPerSec = speed
		t.EtaSeconds = eta
		if doneChunks >= 0 {
			t.CompletedChunks = doneChunks
		}
		if doneFiles >= 0 {
			t.CompletedFiles = doneFiles
		}
		t.UpdatedAt = now
	}
	pt.mgr.mu.Unlock()
}

type chunkProgressWriter struct {
	dst      io.Writer
	tracker  *progressTracker
	written  atomic.Int64
	recorded int64
}

func (w *chunkProgressWriter) Write(p []byte) (int, error) {
	n, err := w.dst.Write(p)
	if n > 0 {
		w.written.Add(int64(n))
		w.recorded += int64(n)
		w.tracker.addInflight(int64(n))
	}
	return n, err
}

func (m *Manager) runSingleFileTask(ctx context.Context, taskID string, cfg config.ServerConfig) error {
	m.mu.RLock()
	t, ok := m.tasks[taskID]
	if !ok {
		m.mu.RUnlock()
		return errors.New("任务不存在")
	}
	snap := cloneSnapshot(t)
	m.mu.RUnlock()

	// 校验远端当前文件状态，确认文件未发生篡改
	remoteMeta, err := m.fetcher.InspectFile(ctx, cfg, snap.Kind, snap.RemoteRoot, snap.RemotePath)
	if err != nil {
		return err
	}

	chunkSize := m.getChunkSize()
	totalChunks := int((remoteMeta.Size + chunkSize - 1) / chunkSize)
	if remoteMeta.Size == 0 {
		totalChunks = 1
	}

	meta := singleFileMeta{
		RemoteSize:  remoteMeta.Size,
		RemoteMtime: remoteMeta.ModTimeUnix,
		ChunkSize:   chunkSize,
		DoneChunks:  make([]bool, totalChunks),
	}

	needReset := true
	if rawMeta, readErr := os.ReadFile(snap.MetaPath); readErr == nil {
		var saved singleFileMeta
		if json.Unmarshal(rawMeta, &saved) == nil &&
			saved.RemoteSize == remoteMeta.Size &&
			saved.RemoteMtime == remoteMeta.ModTimeUnix &&
			saved.ChunkSize == chunkSize &&
			len(saved.DoneChunks) == totalChunks {
			if info, statErr := os.Stat(snap.PartPath); statErr == nil && info.Size() == remoteMeta.Size {
				meta = saved
				needReset = false
			}
		}
	}

	partFlags := os.O_CREATE | os.O_RDWR
	if needReset {
		partFlags |= os.O_TRUNC
	}
	partFile, err := os.OpenFile(snap.PartPath, partFlags, 0644)
	if err != nil {
		return fmt.Errorf("打开本地断点文件失败: %w", err)
	}

	closed := false
	closePart := func() error {
		if closed {
			return nil
		}
		closed = true
		return partFile.Close()
	}
	defer func() { _ = closePart() }()

	if needReset && remoteMeta.Size > 0 {
		if err := partFile.Truncate(remoteMeta.Size); err != nil {
			return fmt.Errorf("预分配本地文件空间失败: %w", err)
		}
		rawMeta, _ := json.Marshal(meta)
		_ = writeFileAtomic(snap.MetaPath, rawMeta)
	}

	var verifiedBytes int64
	doneCount := 0
	pendingIdx := make([]int, 0, totalChunks)
	for i := 0; i < totalChunks; i++ {
		cLen := chunkLengthAt(remoteMeta.Size, chunkSize, i)
		if meta.DoneChunks[i] {
			doneCount++
			verifiedBytes += cLen
		} else {
			pendingIdx = append(pendingIdx, i)
		}
	}

	m.mu.Lock()
	if cur, exists := m.tasks[taskID]; exists {
		cur.TotalBytes = remoteMeta.Size
		cur.TotalChunks = totalChunks
		cur.CompletedChunks = doneCount
		cur.CompletedBytes = verifiedBytes
		if remoteMeta.Size > 0 {
			cur.ProgressPercent = float64(verifiedBytes) * 100.0 / float64(remoteMeta.Size)
		}
		cur.RemoteSize = remoteMeta.Size
		cur.RemoteMtime = remoteMeta.ModTimeUnix
		cur.HasGzip = remoteMeta.HasGzip
	}
	m.mu.Unlock()

	tracker := newProgressTracker(m, taskID, remoteMeta.Size, verifiedBytes)

	if remoteMeta.Size > 0 && len(pendingIdx) > 0 {
		var metaMu sync.Mutex
		jobs := make(chan int, len(pendingIdx))
		for _, idx := range pendingIdx {
			jobs <- idx
		}
		close(jobs)

		workerCtx, cancelWorkers := context.WithCancel(ctx)
		defer cancelWorkers()

		workers := MaxChunkWorkers
		if len(pendingIdx) < workers {
			workers = len(pendingIdx)
		}

		var firstErr error
		var errOnce sync.Once
		var wg sync.WaitGroup

		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range jobs {
					if workerCtx.Err() != nil {
						return
					}
					offset := int64(idx) * chunkSize
					length := chunkLengthAt(remoteMeta.Size, chunkSize, idx)
					useGzip := shouldCompressChunk(remoteMeta.HasGzip, remoteMeta.FileName, length)

					err := m.fetchChunkWithRetries(workerCtx, cfg, remoteMeta.RealTarget, offset, length, useGzip, partFile, tracker)
					if err != nil {
						errOnce.Do(func() {
							firstErr = err
							cancelWorkers()
						})
						return
					}

					metaMu.Lock()
					meta.DoneChunks[idx] = true
					doneCount++
					curDone := doneCount
					rawMeta, _ := json.Marshal(meta)
					_ = writeFileAtomic(snap.MetaPath, rawMeta)
					metaMu.Unlock()

					tracker.commitChunk(length, length, curDone, 0)
				}
			}()
		}
		wg.Wait()

		if firstErr != nil {
			return firstErr
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}

	if err := partFile.Sync(); err != nil {
		return fmt.Errorf("刷新本地磁盘缓存失败: %w", err)
	}
	if err := closePart(); err != nil {
		return fmt.Errorf("关闭临时文件失败: %w", err)
	}

	if info, statErr := os.Stat(snap.PartPath); statErr != nil || info.Size() != remoteMeta.Size {
		return fmt.Errorf("本地合并校验失败: 文件大小与远端不一致")
	}

	if err := os.Rename(snap.PartPath, snap.TargetPath); err != nil {
		return fmt.Errorf("落盘最终文件失败: %w", err)
	}
	_ = os.Remove(snap.MetaPath)
	return nil
}

func (m *Manager) fetchChunkWithRetries(
	ctx context.Context,
	cfg config.ServerConfig,
	realPath string,
	offset int64,
	length int64,
	useGzip bool,
	partFile *os.File,
	tracker *progressTracker,
) error {
	var lastErr error
	for attempt := 0; attempt < MaxChunkRetries; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if attempt > 0 {
			backoff := time.Duration(attempt) * 800 * time.Millisecond
			timer := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}

		ow := io.NewOffsetWriter(partFile, offset)
		pw := &chunkProgressWriter{dst: ow, tracker: tracker}
		written, err := m.fetcher.FetchChunk(ctx, cfg, realPath, offset, length, useGzip, pw)
		if err == nil && written == length {
			return nil
		}
		tracker.rollbackInflight(pw.recorded)
		if err == nil {
			err = fmt.Errorf("分片长度校验失败 (%d != %d)", written, length)
		}
		lastErr = err
		if errors.Is(err, context.Canceled) {
			return err
		}
	}
	return lastErr
}

func chunkLengthAt(totalSize, chunkSize int64, idx int) int64 {
	if totalSize <= 0 {
		return 0
	}
	offset := int64(idx) * chunkSize
	rem := totalSize - offset
	if rem > chunkSize {
		return chunkSize
	}
	if rem < 0 {
		return 0
	}
	return rem
}

type stagingChunkJob struct {
	entryIdx int
	chunkIdx int
	offset   int64
	length   int64
}

type stagingFileHandle struct {
	mu           sync.Mutex
	file         *os.File
	partPath     string
	finalPath    string
	remainChunks int
}

func (m *Manager) runBatchZipTask(ctx context.Context, taskID string, cfg config.ServerConfig, prebuilt *RemoteManifest) error {
	m.mu.RLock()
	t, ok := m.tasks[taskID]
	if !ok {
		m.mu.RUnlock()
		return errors.New("任务不存在")
	}
	snap := cloneSnapshot(t)
	m.mu.RUnlock()

	manifestPath := filepath.Join(snap.StagingDir, "manifest.json")
	filesRoot := filepath.Join(snap.StagingDir, "files")

	var manifest RemoteManifest
	if prebuilt != nil {
		manifest = *prebuilt
	} else {
		raw, err := os.ReadFile(manifestPath)
		if err != nil {
			return fmt.Errorf("读取断点清单失败: %w", err)
		}
		if err := json.Unmarshal(raw, &manifest); err != nil {
			return fmt.Errorf("解析断点清单失败: %w", err)
		}
	}

	chunkSize := m.getChunkSize()
	totalChunks, totalFiles := countManifestWork(manifest.Entries, chunkSize)

	var verifiedBytes int64
	doneChunks := 0
	doneFiles := 0

	var jobs []stagingChunkJob
	handles := make(map[int]*stagingFileHandle)

	closeAllHandles := func() {
		for _, h := range handles {
			h.mu.Lock()
			if h.file != nil {
				_ = h.file.Close()
				h.file = nil
			}
			h.mu.Unlock()
		}
	}
	defer closeAllHandles()

	for idx := range manifest.Entries {
		entry := &manifest.Entries[idx]
		if entry.Type != "file" {
			continue
		}

		localFinal := filepath.Join(filesRoot, filepath.FromSlash(entry.RelPath))
		if err := os.MkdirAll(filepath.Dir(localFinal), 0755); err != nil {
			return fmt.Errorf("创建暂存子目录失败: %w", err)
		}

		if entry.Done {
			if info, statErr := os.Stat(localFinal); statErr == nil && info.Size() == entry.Size {
				fc := int((entry.Size + chunkSize - 1) / chunkSize)
				if entry.Size == 0 {
					fc = 1
				}
				doneChunks += fc
				doneFiles++
				verifiedBytes += entry.Size
				continue
			}
			// 磁盘文件遗失，重置该条目状态
			entry.Done = false
			entry.DoneChunks = nil
		}

		if entry.Size == 0 {
			f, err := os.OpenFile(localFinal, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
			if err != nil {
				return fmt.Errorf("创建空文件失败: %w", err)
			}
			_ = f.Close()
			entry.Done = true
			doneChunks++
			doneFiles++
			continue
		}

		numChunks := int((entry.Size + chunkSize - 1) / chunkSize)
		localPart := localFinal + ".monitor-part"
		needInitPart := len(entry.DoneChunks) != numChunks
		if !needInitPart {
			if info, statErr := os.Stat(localPart); statErr != nil || info.Size() != entry.Size {
				needInitPart = true
			}
		}
		if needInitPart {
			entry.DoneChunks = make([]bool, numChunks)
		}

		flags := os.O_CREATE | os.O_RDWR
		if needInitPart {
			flags |= os.O_TRUNC
		}
		partFile, err := os.OpenFile(localPart, flags, 0644)
		if err != nil {
			return fmt.Errorf("打开暂存分片文件失败: %w", err)
		}
		if needInitPart {
			if err := partFile.Truncate(entry.Size); err != nil {
				_ = partFile.Close()
				return fmt.Errorf("分配暂存空间失败: %w", err)
			}
		}

		remain := 0
		for ci := 0; ci < numChunks; ci++ {
			cLen := chunkLengthAt(entry.Size, chunkSize, ci)
			if entry.DoneChunks[ci] {
				doneChunks++
				verifiedBytes += cLen
			} else {
				remain++
				jobs = append(jobs, stagingChunkJob{
					entryIdx: idx,
					chunkIdx: ci,
					offset:   int64(ci) * chunkSize,
					length:   cLen,
				})
			}
		}

		if remain == 0 {
			_ = partFile.Sync()
			_ = partFile.Close()
			if err := os.Rename(localPart, localFinal); err != nil {
				return fmt.Errorf("落盘暂存子文件失败: %w", err)
			}
			entry.Done = true
			doneFiles++
			continue
		}

		handles[idx] = &stagingFileHandle{
			file:         partFile,
			partPath:     localPart,
			finalPath:    localFinal,
			remainChunks: remain,
		}
	}

	// 保存一次已规范化的清单状态
	if manifestBytes, err := json.MarshalIndent(manifest, "", "  "); err == nil {
		_ = writeFileAtomic(manifestPath, manifestBytes)
	}

	m.mu.Lock()
	if cur, exists := m.tasks[taskID]; exists {
		cur.Stage = StageDownloading
		cur.TotalBytes = manifest.TotalBytes
		cur.TotalChunks = totalChunks
		cur.TotalFiles = totalFiles
		cur.CompletedChunks = doneChunks
		cur.CompletedFiles = doneFiles
		cur.CompletedBytes = verifiedBytes
		if manifest.TotalBytes > 0 {
			cur.ProgressPercent = float64(verifiedBytes) * 100.0 / float64(manifest.TotalBytes)
		}
	}
	m.mu.Unlock()

	tracker := newProgressTracker(m, taskID, manifest.TotalBytes, verifiedBytes)

	if len(jobs) > 0 {
		var manifestMu sync.Mutex
		jobCh := make(chan stagingChunkJob, len(jobs))
		for _, j := range jobs {
			jobCh <- j
		}
		close(jobCh)

		workerCtx, cancelWorkers := context.WithCancel(ctx)
		defer cancelWorkers()

		workers := MaxChunkWorkers
		if len(jobs) < workers {
			workers = len(jobs)
		}

		var firstErr error
		var errOnce sync.Once
		var wg sync.WaitGroup

		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for job := range jobCh {
					if workerCtx.Err() != nil {
						return
					}
					entry := manifest.Entries[job.entryIdx]
					h := handles[job.entryIdx]
					useGzip := shouldCompressChunk(manifest.HasGzip, entry.RelPath, job.length)

					err := m.fetchChunkWithRetries(workerCtx, cfg, entry.RealPath, job.offset, job.length, useGzip, h.file, tracker)
					if err != nil {
						errOnce.Do(func() {
							firstErr = err
							cancelWorkers()
						})
						return
					}

					fileCompletedNow := false
					h.mu.Lock()
					h.remainChunks--
					if h.remainChunks == 0 && h.file != nil {
						_ = h.file.Sync()
						_ = h.file.Close()
						h.file = nil
						if renameErr := os.Rename(h.partPath, h.finalPath); renameErr != nil {
							h.mu.Unlock()
							errOnce.Do(func() {
								firstErr = fmt.Errorf("重命名暂存子文件失败: %w", renameErr)
								cancelWorkers()
							})
							return
						}
						fileCompletedNow = true
					}
					h.mu.Unlock()

					manifestMu.Lock()
					manifest.Entries[job.entryIdx].DoneChunks[job.chunkIdx] = true
					doneChunks++
					if fileCompletedNow {
						manifest.Entries[job.entryIdx].Done = true
						doneFiles++
					}
					curDoneChunks := doneChunks
					curDoneFiles := doneFiles
					if raw, mErr := json.MarshalIndent(manifest, "", "  "); mErr == nil {
						_ = writeFileAtomic(manifestPath, raw)
					}
					manifestMu.Unlock()

					tracker.commitChunk(job.length, job.length, curDoneChunks, curDoneFiles)
				}
			}()
		}
		wg.Wait()

		if firstErr != nil {
			return firstErr
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}

	closeAllHandles()

	// 所有文件拉取完成，在本机封装为单个标准 ZIP 包
	m.mu.Lock()
	if cur, exists := m.tasks[taskID]; exists {
		cur.Stage = StagePacking
		cur.SpeedBytesPerSec = 0
		cur.EtaSeconds = 0
		cur.ProgressPercent = 100
		cur.PackingPercent = 0
		cur.UpdatedAt = time.Now()
	}
	m.mu.Unlock()

	if err := m.packStagingToZip(ctx, taskID, snap.TargetPath, filesRoot, manifest.Entries); err != nil {
		return err
	}

	_ = os.RemoveAll(snap.StagingDir)
	return nil
}

func (m *Manager) packStagingToZip(
	ctx context.Context,
	taskID string,
	targetZipPath string,
	filesRoot string,
	entries []ManifestEntry,
) error {
	zipPartPath := targetZipPath + ".monitor-zip-part"
	zipFile, err := os.OpenFile(zipPartPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return fmt.Errorf("创建目标 ZIP 文件失败: %w", err)
	}

	cleanupZipPart := true
	defer func() {
		if cleanupZipPart {
			_ = zipFile.Close()
			_ = os.Remove(zipPartPath)
		}
	}()

	zw := zip.NewWriter(zipFile)
	totalEntries := len(entries)
	if totalEntries == 0 {
		totalEntries = 1
	}

	for i, entry := range entries {
		if ctx.Err() != nil {
			_ = zw.Close()
			return ctx.Err()
		}

		cleanRel, ok := storage.SanitizeZipEntryName(entry.RelPath)
		if !ok {
			continue
		}
		modTime := time.Unix(entry.ModTimeUnix, 0)
		if entry.ModTimeUnix <= 0 {
			modTime = time.Now()
		}

		switch entry.Type {
		case "dir":
			zh := &zip.FileHeader{
				Name:     cleanRel + "/",
				Method:   zip.Store,
				Modified: modTime,
			}
			perm := fs.FileMode(entry.Mode & 0o777)
			if perm == 0 {
				perm = 0o755
			}
			zh.SetMode(fs.ModeDir | perm)
			if _, err := zw.CreateHeader(zh); err != nil {
				_ = zw.Close()
				return fmt.Errorf("写入 ZIP 目录条目失败: %w", err)
			}

		case "file":
			localPath := filepath.Join(filesRoot, filepath.FromSlash(cleanRel))
			zh := &zip.FileHeader{
				Name:     cleanRel,
				Method:   storage.ChooseZipMethod(cleanRel),
				Modified: modTime,
			}
			perm := fs.FileMode(entry.Mode & 0o777)
			if perm == 0 {
				perm = 0o644
			}
			zh.SetMode(perm)

			w, err := zw.CreateHeader(zh)
			if err != nil {
				_ = zw.Close()
				return fmt.Errorf("创建 ZIP 文件条目失败: %w", err)
			}
			srcFile, err := os.Open(localPath)
			if err != nil {
				_ = zw.Close()
				return fmt.Errorf("打开暂存文件 [%s] 失败: %w", cleanRel, err)
			}
			_, copyErr := io.Copy(w, srcFile)
			_ = srcFile.Close()
			if copyErr != nil {
				_ = zw.Close()
				return fmt.Errorf("封装 ZIP 文件 [%s] 失败: %w", cleanRel, copyErr)
			}

		case "symlink":
			zh := &zip.FileHeader{
				Name:     cleanRel,
				Method:   zip.Store,
				Modified: modTime,
			}
			zh.SetMode(fs.ModeSymlink | 0o777)
			w, err := zw.CreateHeader(zh)
			if err != nil {
				_ = zw.Close()
				return fmt.Errorf("创建 ZIP 软链条目失败: %w", err)
			}
			if _, err := io.WriteString(w, entry.LinkTarget); err != nil {
				_ = zw.Close()
				return fmt.Errorf("写入 ZIP 软链目标失败: %w", err)
			}
		}

		packPct := float64(i+1) * 100.0 / float64(totalEntries)
		m.mu.Lock()
		if cur, exists := m.tasks[taskID]; exists {
			cur.PackingPercent = packPct
			cur.UpdatedAt = time.Now()
		}
		m.mu.Unlock()
	}

	if err := zw.Close(); err != nil {
		return fmt.Errorf("完成 ZIP 索引写入失败: %w", err)
	}
	if err := zipFile.Sync(); err != nil {
		return fmt.Errorf("刷新 ZIP 磁盘缓存失败: %w", err)
	}
	if err := zipFile.Close(); err != nil {
		return fmt.Errorf("关闭 ZIP 文件失败: %w", err)
	}
	if err := os.Rename(zipPartPath, targetZipPath); err != nil {
		return fmt.Errorf("生成最终 ZIP 压缩包失败: %w", err)
	}
	cleanupZipPart = false
	return nil
}
