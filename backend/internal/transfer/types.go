package transfer

import (
	"context"
	"io"
	"time"

	"monitor-server/internal/config"
)

const (
	// MaxTransferBytes 本地桌面/环回传输单任务上限：4 GiB
	MaxTransferBytes int64 = 4 * 1024 * 1024 * 1024
	// DefaultChunkSize 默认分段拆包尺寸：8 MiB
	DefaultChunkSize int64 = 8 * 1024 * 1024
	// MaxChunkWorkers 单任务并发拉取分片的 SSH 通道数
	MaxChunkWorkers = 2
	// MaxChunkRetries 单个分片网络异常时的自动重试次数
	MaxChunkRetries = 3
	// MaxManifestEntries 目录打包最大扫描条目数上限
	MaxManifestEntries = 50000
	// MinGzipChunkBytes 小于该字节数的分段不走远端 gzip 管道，减少开销
	MinGzipChunkBytes int64 = 64 * 1024
)

type TaskKind string

const (
	KindFile             TaskKind = "file"
	KindAttachment       TaskKind = "attachment"
	KindBatchZip         TaskKind = "batch_zip"
	KindAttachmentDirZip TaskKind = "attachment_dir_zip"
)

type TaskStatus string

const (
	StatusRunning   TaskStatus = "running"
	StatusPaused    TaskStatus = "paused"
	StatusFailed    TaskStatus = "failed"
	StatusCompleted TaskStatus = "completed"
)

type TaskStage string

const (
	StageScanning    TaskStage = "scanning"
	StageDownloading TaskStage = "downloading"
	StagePacking     TaskStage = "packing"
	StageCompleted   TaskStage = "completed"
)

// StartRequest 启动或接续一个分段下载任务
type StartRequest struct {
	ServerID string   `json:"serverId"`
	Kind     TaskKind `json:"kind"`
	Path     string   `json:"path,omitempty"`
	Root     string   `json:"root,omitempty"`
	BaseDir  string   `json:"baseDir,omitempty"`
	Names    []string `json:"names,omitempty"`
	SavePath string   `json:"savePath,omitempty"`
	SaveDir  string   `json:"saveDir,omitempty"`
}

// StartResult 返回任务快照以及是否命中既有断点恢复
type StartResult struct {
	Task    TaskSnapshot `json:"task"`
	Resumed bool         `json:"resumed"`
}

// TaskSnapshot 为前端展示与本地持久化的传输任务状态
type TaskSnapshot struct {
	ID               string     `json:"id"`
	Fingerprint      string     `json:"fingerprint"`
	ServerID         string     `json:"serverId"`
	ServerName       string     `json:"serverName"`
	Kind             TaskKind   `json:"kind"`
	Status           TaskStatus `json:"status"`
	Stage            TaskStage  `json:"stage"`
	FileName         string     `json:"fileName"`
	TargetPath       string     `json:"targetPath"`
	TargetDir        string     `json:"targetDir"`
	Resumable        bool       `json:"resumable"`
	TotalBytes       int64      `json:"totalBytes"`
	CompletedBytes   int64      `json:"completedBytes"`
	TotalChunks      int        `json:"totalChunks"`
	CompletedChunks  int        `json:"completedChunks"`
	TotalFiles       int        `json:"totalFiles"`
	CompletedFiles   int        `json:"completedFiles"`
	SpeedBytesPerSec int64      `json:"speedBytesPerSec"`
	EtaSeconds       int64      `json:"etaSeconds"`
	ProgressPercent  float64    `json:"progressPercent"`
	PackingPercent   float64    `json:"packingPercent"`
	Error            string     `json:"error,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
	CompletedAt      *time.Time `json:"completedAt,omitempty"`

	// 持久化恢复所需参数
	RemotePath    string   `json:"remotePath,omitempty"`
	RemoteRoot    string   `json:"remoteRoot,omitempty"`
	RemoteBaseDir string   `json:"remoteBaseDir,omitempty"`
	RemoteNames   []string `json:"remoteNames,omitempty"`
	PartPath      string   `json:"partPath,omitempty"`
	MetaPath      string   `json:"metaPath,omitempty"`
	StagingDir    string   `json:"stagingDir,omitempty"`
	RemoteSize    int64    `json:"remoteSize,omitempty"`
	RemoteMtime   int64    `json:"remoteMtime,omitempty"`
	HasGzip       bool     `json:"hasGzip,omitempty"`
}

// RemoteFileMeta 描述远端单个可读普通文件的元数据
type RemoteFileMeta struct {
	CleanTarget string
	RealTarget  string
	FileName    string
	Size        int64
	ModTimeUnix int64
	HasGzip     bool
}

// ManifestEntry 描述目录扫描得到的单条文件/目录/软链记录
type ManifestEntry struct {
	RelPath     string `json:"relPath"`
	RealPath    string `json:"realPath,omitempty"`
	Type        string `json:"type"` // "file" | "dir" | "symlink"
	Size        int64  `json:"size"`
	ModTimeUnix int64  `json:"modTimeUnix"`
	Mode        uint32 `json:"mode"`
	LinkTarget  string `json:"linkTarget,omitempty"`
	Done        bool   `json:"done,omitempty"`
	DoneChunks  []bool `json:"doneChunks,omitempty"`
}

// RemoteManifest 描述目录打包任务的扫描清单
type RemoteManifest struct {
	BaseDir     string          `json:"baseDir"`
	ArchiveName string          `json:"archiveName"`
	TotalBytes  int64           `json:"totalBytes"`
	HasGzip     bool            `json:"hasGzip"`
	Entries     []ManifestEntry `json:"entries"`
}

// RemoteFetcher 抽象远端文件探测、清单扫描与分段拉取，便于单元测试 Mock
type RemoteFetcher interface {
	InspectFile(ctx context.Context, cfg config.ServerConfig, kind TaskKind, rootPath, targetPath string) (RemoteFileMeta, error)
	ScanManifest(ctx context.Context, cfg config.ServerConfig, kind TaskKind, rootPath, baseDir string, names []string) (RemoteManifest, error)
	FetchChunk(ctx context.Context, cfg config.ServerConfig, realPath string, offset, length int64, useGzip bool, dst io.Writer) (int64, error)
}
