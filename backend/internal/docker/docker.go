package docker

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"monitor-server/internal/config"
	"monitor-server/internal/sshpool"
)

type ContainerInfo struct {
	ID         string `json:"id"`
	Names      string `json:"names"`
	Image      string `json:"image"`
	Command    string `json:"command"`
	CreatedAt  string `json:"createdAt"`
	RunningFor string `json:"runningFor"`
	Ports      string `json:"ports"`
	State      string `json:"state"`  // "running", "exited", "paused", "restarting"
	Status     string `json:"status"` // e.g. "Up 2 hours", "Exited (0) 5 minutes ago"

	// 实时性能指标 (通过 docker stats 关联)
	CPUPerc  string `json:"cpuPerc,omitempty"`
	MemUsage string `json:"memUsage,omitempty"`
	MemPerc  string `json:"memPerc,omitempty"`
	NetIO    string `json:"netIO,omitempty"`
	BlockIO  string `json:"blockIO,omitempty"`
	PIDs     string `json:"pids,omitempty"`
}

type RawStats struct {
	ID       string `json:"ID"`
	Name     string `json:"Name"`
	CPUPerc  string `json:"CPUPerc"`
	MemUsage string `json:"MemUsage"`
	MemPerc  string `json:"MemPerc"`
	NetIO    string `json:"NetIO"`
	BlockIO  string `json:"BlockIO"`
	PIDs     string `json:"PIDs"`
}

type RawContainer struct {
	ID         string `json:"ID"`
	Names      string `json:"Names"`
	Image      string `json:"Image"`
	Command    string `json:"Command"`
	CreatedAt  string `json:"CreatedAt"`
	RunningFor string `json:"RunningFor"`
	Ports      string `json:"Ports"`
	State      string `json:"State"`
	Status     string `json:"Status"`
}

type ImageInfo struct {
	ID           string   `json:"id"`
	Repository   string   `json:"repository"`
	Tag          string   `json:"tag"`
	CreatedSince string   `json:"createdSince"`
	CreatedAt    string   `json:"createdAt"`
	Size         string   `json:"size"`
	UsedBy       []string `json:"usedBy"`
}

type RawImage struct {
	ID           string `json:"ID"`
	Repository   string `json:"Repository"`
	Tag          string `json:"Tag"`
	CreatedSince string `json:"CreatedSince"`
	CreatedAt    string `json:"CreatedAt"`
	Size         string `json:"Size"`
}

type DockerManager struct {
	pool *sshpool.Pool
}

var ErrDockerNotInstalled = errors.New("docker is not installed on this server")
var ErrImageInUse = errors.New("image is currently in use by container")

func isDockerNotInstalledError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "status 127") ||
		strings.Contains(msg, "exit status 127") ||
		strings.Contains(msg, "command not found") ||
		strings.Contains(msg, "not found: docker") ||
		strings.Contains(msg, "docker: not found") ||
		strings.Contains(msg, "no such file or directory")
}

func NewDockerManager(pool *sshpool.Pool) *DockerManager {
	return &DockerManager{pool: pool}
}

// CheckDockerInstalled 检查目标服务器是否安装并启动了 Docker
func (dm *DockerManager) CheckDockerInstalled(cfg config.ServerConfig) (bool, string, error) {
	out, err := dm.pool.RunCommand(cfg, "docker version --format '{{.Server.Version}}' 2>/dev/null || docker -v 2>/dev/null", 10*time.Second)
	if err != nil || strings.TrimSpace(out) == "" {
		return false, "", err
	}
	return true, strings.TrimSpace(out), nil
}

// ListContainers 获取容器列表及其实时资源占用 (通过连接池并发合并 + 短 TTL 缓存控制目标机负载)
func (dm *DockerManager) ListContainers(cfg config.ServerConfig, includeStats bool) ([]ContainerInfo, error) {
	return dm.ListContainersWithOptions(cfg, includeStats, false)
}

func (dm *DockerManager) ListContainersWithOptions(cfg config.ServerConfig, includeStats, force bool) ([]ContainerInfo, error) {
	ttl := 4 * time.Second
	mode := "ps"
	if includeStats {
		ttl = 15 * time.Second
		mode = "stats"
	}
	key := fmt.Sprintf("docker-containers:%s|%s", mode, sshpool.ServerCachePrefix(cfg))
	val, err := dm.pool.DoCoalesced(key, ttl, force, func() (any, error) {
		return dm.listContainersUncached(cfg, includeStats)
	})
	if err != nil {
		return nil, err
	}
	list, _ := val.([]ContainerInfo)
	return list, nil
}

func (dm *DockerManager) listContainersUncached(cfg config.ServerConfig, includeStats bool) ([]ContainerInfo, error) {
	// 获取所有容器列表，优先使用精简字段加速解析
	cmd := "docker ps -a --format '{\"ID\":\"{{.ID}}\",\"Names\":\"{{.Names}}\",\"Image\":\"{{.Image}}\",\"Command\":{{json .Command}},\"CreatedAt\":\"{{.CreatedAt}}\",\"RunningFor\":\"{{.RunningFor}}\",\"Ports\":\"{{.Ports}}\",\"State\":\"{{.State}}\",\"Status\":\"{{.Status}}\"}'"
	out, err := dm.pool.RunCommand(cfg, cmd, 35*time.Second)
	if err != nil {
		if isDockerNotInstalledError(err) {
			return nil, ErrDockerNotInstalled
		}
		// 备用兜底指令
		fallbackCmd := "docker ps -a --format '{{json .}}'"
		out, err = dm.pool.RunCommand(cfg, fallbackCmd, 35*time.Second)
		if err != nil {
			if isDockerNotInstalledError(err) {
				return nil, ErrDockerNotInstalled
			}
			return nil, fmt.Errorf("执行 docker ps 失败: %w", err)
		}
	}

	containers := make([]ContainerInfo, 0)
	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var raw RawContainer
		if err := json.Unmarshal([]byte(line), &raw); err == nil {
			containers = append(containers, ContainerInfo{
				ID:         raw.ID,
				Names:      strings.TrimPrefix(raw.Names, "/"),
				Image:      raw.Image,
				Command:    raw.Command,
				CreatedAt:  raw.CreatedAt,
				RunningFor: raw.RunningFor,
				Ports:      raw.Ports,
				State:      strings.ToLower(raw.State),
				Status:     raw.Status,
			})
		}
	}

	// 若需同步 stats 且存在容器，异步容错获取，绝不阻塞容器列表正常展示
	if includeStats && len(containers) > 0 {
		statsMap := dm.fetchStats(cfg)
		for i := range containers {
			c := &containers[i]
			// 根据 ID 或 Name 关联 stats
			if s, ok := statsMap[c.ID]; ok {
				c.CPUPerc = s.CPUPerc
				c.MemUsage = s.MemUsage
				c.MemPerc = s.MemPerc
				c.NetIO = s.NetIO
				c.BlockIO = s.BlockIO
				c.PIDs = s.PIDs
			} else if s, ok := statsMap[c.Names]; ok {
				c.CPUPerc = s.CPUPerc
				c.MemUsage = s.MemUsage
				c.MemPerc = s.MemPerc
				c.NetIO = s.NetIO
				c.BlockIO = s.BlockIO
				c.PIDs = s.PIDs
			}
		}
	}

	return containers, nil
}

func (dm *DockerManager) fetchStats(cfg config.ServerConfig) map[string]RawStats {
	statsMap := make(map[string]RawStats)
	// 一次性获取当前运行中容器的瞬时指标，超时放宽至 25 秒
	cmd := "docker stats --no-stream --format '{{json .}}'"
	out, err := dm.pool.RunCommand(cfg, cmd, 25*time.Second)
	if err != nil {
		// stats 耗时或偶发失败时静默跳过，绝不阻断基础容器列表展示
		return statsMap
	}

	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var s RawStats
		if err := json.Unmarshal([]byte(line), &s); err == nil {
			statsMap[s.ID] = s
			if s.Name != "" {
				statsMap[s.Name] = s
			}
		}
	}
	return statsMap
}

// StartContainer 启动容器
func (dm *DockerManager) StartContainer(cfg config.ServerConfig, idOrName string) (string, error) {
	if strings.TrimSpace(idOrName) == "" {
		return "", errors.New("容器标识不能为空")
	}
	cmd := fmt.Sprintf("docker start %s", safeArg(idOrName))
	out, err := dm.pool.RunCommand(cfg, cmd, 15*time.Second)
	if err == nil {
		dm.pool.InvalidatePrefix(sshpool.ServerCachePrefix(cfg))
	}
	return out, err
}

// StopContainer 停止容器
func (dm *DockerManager) StopContainer(cfg config.ServerConfig, idOrName string) (string, error) {
	if strings.TrimSpace(idOrName) == "" {
		return "", errors.New("容器标识不能为空")
	}
	cmd := fmt.Sprintf("docker stop %s", safeArg(idOrName))
	out, err := dm.pool.RunCommand(cfg, cmd, 20*time.Second)
	if err == nil {
		dm.pool.InvalidatePrefix(sshpool.ServerCachePrefix(cfg))
	}
	return out, err
}

// RestartContainer 重启容器
func (dm *DockerManager) RestartContainer(cfg config.ServerConfig, idOrName string) (string, error) {
	if strings.TrimSpace(idOrName) == "" {
		return "", errors.New("容器标识不能为空")
	}
	cmd := fmt.Sprintf("docker restart %s", safeArg(idOrName))
	out, err := dm.pool.RunCommand(cfg, cmd, 25*time.Second)
	if err == nil {
		dm.pool.InvalidatePrefix(sshpool.ServerCachePrefix(cfg))
	}
	return out, err
}

// RemoveContainer 删除容器 (可强制)
func (dm *DockerManager) RemoveContainer(cfg config.ServerConfig, idOrName string, force bool) (string, error) {
	if strings.TrimSpace(idOrName) == "" {
		return "", errors.New("容器标识不能为空")
	}
	flag := ""
	if force {
		flag = "-f"
	}
	cmd := fmt.Sprintf("docker rm %s %s", flag, safeArg(idOrName))
	out, err := dm.pool.RunCommand(cfg, cmd, 15*time.Second)
	if err == nil {
		dm.pool.InvalidatePrefix(sshpool.ServerCachePrefix(cfg))
	}
	return out, err
}

// GetContainerLogs 获取指定容器的最近日志
func (dm *DockerManager) GetContainerLogs(cfg config.ServerConfig, idOrName string, tail int) (string, error) {
	if tail <= 0 {
		tail = 200
	}
	if tail > 2000 {
		tail = 2000
	}
	cmd := fmt.Sprintf("docker logs --tail %d --timestamps %s 2>&1", tail, safeArg(idOrName))
	return dm.pool.RunCommand(cfg, cmd, 10*time.Second)
}

// ListImages 获取 Docker 镜像列表 (短 TTL 缓存 + 并发合并)
func (dm *DockerManager) ListImages(cfg config.ServerConfig) ([]ImageInfo, error) {
	return dm.ListImagesWithOptions(cfg, false)
}

func (dm *DockerManager) ListImagesWithOptions(cfg config.ServerConfig, force bool) ([]ImageInfo, error) {
	key := "docker-images|" + sshpool.ServerCachePrefix(cfg)
	val, err := dm.pool.DoCoalesced(key, 10*time.Second, force, func() (any, error) {
		return dm.listImagesUncached(cfg)
	})
	if err != nil {
		return nil, err
	}
	list, _ := val.([]ImageInfo)
	return list, nil
}

func parseListImagesOutput(out string) []ImageInfo {
	type parsedRow struct {
		info   ImageInfo
		fullID string
	}
	rows := make([]parsedRow, 0)
	usedMap := make(map[string]map[string]struct{})
	section := ""
	hasContainersSection := false

	scanner := bufio.NewScanner(strings.NewReader(out))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if line == "===IMAGES===" {
			section = "images"
			continue
		}
		if line == "===CONTAINERS===" {
			section = "containers"
			hasContainersSection = true
			continue
		}

		if (section == "" || section == "images") && strings.HasPrefix(line, "{") {
			var raw RawImage
			if err := json.Unmarshal([]byte(line), &raw); err == nil {
				fullID, shortID := normalizeImageID(raw.ID)
				if shortID == "" {
					shortID = strings.TrimSpace(raw.ID)
				}
				rows = append(rows, parsedRow{
					info: ImageInfo{
						ID:           shortID,
						Repository:   raw.Repository,
						Tag:          raw.Tag,
						CreatedSince: raw.CreatedSince,
						CreatedAt:    raw.CreatedAt,
						Size:         raw.Size,
					},
					fullID: fullID,
				})
			}
		} else if section == "containers" {
			parts := strings.SplitN(line, "|", 2)
			if len(parts) < 2 {
				continue
			}
			cName := strings.TrimPrefix(strings.TrimSpace(parts[0]), "/")
			fullImgID, _ := normalizeImageID(parts[1])
			if cName == "" || fullImgID == "" {
				continue
			}
			if usedMap[fullImgID] == nil {
				usedMap[fullImgID] = make(map[string]struct{})
			}
			usedMap[fullImgID][cName] = struct{}{}
		}
	}

	images := make([]ImageInfo, len(rows))
	for i, r := range rows {
		img := r.info
		if hasContainersSection {
			users := make([]string, 0)
			if set, ok := usedMap[r.fullID]; ok && len(set) > 0 {
				users = make([]string, 0, len(set))
				for name := range set {
					users = append(users, name)
				}
				sort.Strings(users)
			}
			img.UsedBy = users
		}
		images[i] = img
	}
	return images
}

func (dm *DockerManager) listImagesUncached(cfg config.ServerConfig) ([]ImageInfo, error) {
	cmd := `command -v docker >/dev/null 2>&1 || exit 127
echo "===IMAGES==="
docker images --no-trunc --format '{{json .}}' 2>/dev/null || docker images --no-trunc --format '{"ID":"{{.ID}}","Repository":"{{.Repository}}","Tag":"{{.Tag}}","CreatedSince":"{{.CreatedSince}}","CreatedAt":"{{.CreatedAt}}","Size":"{{.Size}}"}'
echo "===CONTAINERS==="
CIDS=$(docker ps -aq --no-trunc 2>/dev/null)
if [ -n "$CIDS" ]; then
  printf '%s\n' "$CIDS" | xargs docker inspect --format '{{.Name}}|{{.Image}}' 2>/dev/null || true
fi`
	out, err := dm.pool.RunCommand(cfg, cmd, 30*time.Second)
	if err != nil {
		if isDockerNotInstalledError(err) {
			return nil, ErrDockerNotInstalled
		}
		return nil, fmt.Errorf("执行 docker images 失败: %w", err)
	}
	return parseListImagesOutput(out), nil
}

func parseImageUsersOutput(out string) []string {
	var targetImgID string
	var usedBy []string
	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "TARGET_IMG=") {
			targetImgID = strings.TrimSpace(strings.TrimPrefix(line, "TARGET_IMG="))
			continue
		}
		parts := strings.SplitN(line, "|", 3)
		if len(parts) < 2 {
			continue
		}
		cName := strings.TrimPrefix(strings.TrimSpace(parts[0]), "/")
		cImgID := strings.TrimSpace(parts[1])
		cStatus := ""
		if len(parts) >= 3 {
			cStatus = strings.TrimSpace(parts[2])
		}
		if targetImgID != "" && cImgID == targetImgID && cName != "" {
			if cStatus != "" {
				usedBy = append(usedBy, fmt.Sprintf("%s (%s)", cName, cStatus))
			} else {
				usedBy = append(usedBy, cName)
			}
		}
	}
	return usedBy
}

// FindContainersUsingImage 查询指定镜像是否正被任何容器（含已停止）引用
func (dm *DockerManager) FindContainersUsingImage(cfg config.ServerConfig, imageID string) ([]string, error) {
	checkCmd := fmt.Sprintf(`IMG_ID=$(docker image inspect --format '{{.Id}}' %s 2>/dev/null || true)
echo "TARGET_IMG=$IMG_ID"
if [ -n "$IMG_ID" ]; then
  CIDS=$(docker ps -aq --no-trunc 2>/dev/null)
  if [ -n "$CIDS" ]; then
    docker inspect --format '{{.Name}}|{{.Image}}|{{.State.Status}}' $CIDS 2>/dev/null || true
  fi
fi`, shellQuote(strings.TrimSpace(imageID)))
	out, err := dm.pool.RunCommand(cfg, checkCmd, 15*time.Second)
	if err != nil {
		return nil, err
	}
	return parseImageUsersOutput(out), nil
}

// RemoveImage 删除镜像（严格拦截任何正在被容器使用的镜像）
func (dm *DockerManager) RemoveImage(cfg config.ServerConfig, imageID string, force bool) (string, error) {
	if strings.TrimSpace(imageID) == "" {
		return "", errors.New("镜像标识不能为空")
	}
	usedBy, checkErr := dm.FindContainersUsingImage(cfg, imageID)
	if checkErr == nil && len(usedBy) > 0 {
		return "", fmt.Errorf("%w: 该镜像正被容器 [%s] 使用，禁止删除", ErrImageInUse, strings.Join(usedBy, ", "))
	}
	flag := ""
	if force {
		flag = "-f"
	}
	cmd := fmt.Sprintf("docker rmi %s %s", flag, safeArg(imageID))
	out, err := dm.pool.RunCommand(cfg, cmd, 15*time.Second)
	if err == nil {
		dm.pool.InvalidatePrefix(sshpool.ServerCachePrefix(cfg))
	}
	return out, err
}

// PruneImages 清理悬空/未使用镜像
func (dm *DockerManager) PruneImages(cfg config.ServerConfig) (string, error) {
	cmd := "docker image prune -f"
	out, err := dm.pool.RunCommand(cfg, cmd, 30*time.Second)
	if err == nil {
		dm.pool.InvalidatePrefix(sshpool.ServerCachePrefix(cfg))
	}
	return out, err
}

// SaveImageBackup 导出并保存镜像为本地/远程 tar 包备份文件
func (dm *DockerManager) SaveImageBackup(cfg config.ServerConfig, imageTag, targetPath string) (string, error) {
	if strings.TrimSpace(imageTag) == "" || strings.TrimSpace(targetPath) == "" {
		return "", errors.New("镜像标签与目标路径不能为空")
	}
	cmd := fmt.Sprintf("docker save %s -o %s", safeArg(imageTag), safeArg(targetPath))
	return dm.pool.RunCommand(cfg, cmd, 120*time.Second)
}

// safeArg 使用单引号严格转义并剥离换行/空字符，彻底防止命令拼接注入
func safeArg(s string) string {
	clean := strings.Map(func(r rune) rune {
		if r == 0 || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, s)
	return shellQuote(strings.TrimSpace(clean))
}
