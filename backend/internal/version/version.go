package version

import "runtime"

var (
	// Version 构建时通过 -ldflags "-X monitor-server/internal/version.Version=x.y.z" 注入
	Version = "1.0.0"
	// Commit Git 短哈希
	Commit = "dev"
	// BuildTime 构建时间 (UTC)
	BuildTime = "unknown"
	// Repo GitHub 仓库路径
	Repo = "Altair-Codes/Monitor"
)

// PlatformKey 返回标准平台标识，如 darwin-arm64、windows-amd64
func PlatformKey() string {
	return runtime.GOOS + "-" + runtime.GOARCH
}
