package docker

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"monitor-server/internal/config"
)

var (
	ErrVolumeInUse   = errors.New("volume is currently in use by container")
	ErrNetworkInUse  = errors.New("network is currently in use by container")
	ErrSystemNetwork = errors.New("system built-in network cannot be removed")
)

type EnvEntry struct {
	Key         string `json:"key"`
	Value       string `json:"value"`
	MaskedValue string `json:"maskedValue"`
	Sensitive   bool   `json:"sensitive"`
}

type ContainerInspectState struct {
	Status       string `json:"status"`
	Running      bool   `json:"running"`
	Paused       bool   `json:"paused"`
	Restarting   bool   `json:"restarting"`
	OOMKilled    bool   `json:"oomKilled"`
	PID          int    `json:"pid"`
	ExitCode     int    `json:"exitCode"`
	StartedAt    string `json:"startedAt"`
	FinishedAt   string `json:"finishedAt"`
	RestartCount int    `json:"restartCount"`
}

type ContainerInspectConfig struct {
	Hostname   string            `json:"hostname"`
	User       string            `json:"user"`
	WorkingDir string            `json:"workingDir"`
	Entrypoint []string          `json:"entrypoint"`
	Cmd        []string          `json:"cmd"`
	Env        []EnvEntry        `json:"env"`
	Labels     map[string]string `json:"labels"`
}

type ContainerInspectHostConfig struct {
	NetworkMode   string   `json:"networkMode"`
	RestartPolicy string   `json:"restartPolicy"`
	Privileged    bool     `json:"privileged"`
	MemoryLimit   int64    `json:"memoryLimit"`
	NanoCPUs      int64    `json:"nanoCpus"`
	LogDriver     string   `json:"logDriver"`
	ExtraHosts    []string `json:"extraHosts"`
}

type ContainerMountDetail struct {
	Type        string `json:"type"`
	Name        string `json:"name,omitempty"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Mode        string `json:"mode"`
	RW          bool   `json:"rw"`
}

type ContainerPortDetail struct {
	ContainerPort string `json:"containerPort"`
	HostIP        string `json:"hostIp"`
	HostPort      string `json:"hostPort"`
}

type ContainerNetworkDetail struct {
	Name       string   `json:"name"`
	IPAddress  string   `json:"ipAddress"`
	Gateway    string   `json:"gateway"`
	MacAddress string   `json:"macAddress"`
	Aliases    []string `json:"aliases"`
}

type ContainerInspectDetail struct {
	ID         string                     `json:"id"`
	ShortID    string                     `json:"shortId"`
	Name       string                     `json:"name"`
	Image      string                     `json:"image"`
	ImageID    string                     `json:"imageId"`
	Created    string                     `json:"created"`
	Platform   string                     `json:"platform"`
	Driver     string                     `json:"driver"`
	LogPath    string                     `json:"logPath,omitempty"`
	State      ContainerInspectState      `json:"state"`
	Config     ContainerInspectConfig     `json:"config"`
	HostConfig ContainerInspectHostConfig `json:"hostConfig"`
	Mounts     []ContainerMountDetail     `json:"mounts"`
	Ports      []ContainerPortDetail      `json:"ports"`
	Networks   []ContainerNetworkDetail   `json:"networks"`
}

type BatchActionItem struct {
	ContainerID string `json:"containerId"`
	Success     bool   `json:"success"`
	Output      string `json:"output,omitempty"`
	Error       string `json:"error,omitempty"`
}

type BatchActionResult struct {
	Action    string            `json:"action"`
	Total     int               `json:"total"`
	Succeeded int               `json:"succeeded"`
	Failed    int               `json:"failed"`
	Items     []BatchActionItem `json:"items"`
}

type CreateContainerRequest struct {
	Name          string   `json:"name"`
	Image         string   `json:"image"`
	Ports         []string `json:"ports"`
	Volumes       []string `json:"volumes"`
	Envs          []string `json:"envs"`
	Network       string   `json:"network"`
	RestartPolicy string   `json:"restartPolicy"`
	Cmd           string   `json:"cmd"`
	WorkingDir    string   `json:"workingDir"`
	Privileged    bool     `json:"privileged"`
}

type CreateContainerResult struct {
	ContainerID    string `json:"containerId"`
	CommandPreview string `json:"commandPreview"`
	Output         string `json:"output"`
}

type ComposeServiceContainer struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Service string `json:"service"`
	Image   string `json:"image"`
	State   string `json:"state"`
	Status  string `json:"status"`
}

type ComposeStackInfo struct {
	Project         string                    `json:"project"`
	WorkingDir      string                    `json:"workingDir"`
	ConfigFiles     string                    `json:"configFiles"`
	TotalServices   int                       `json:"totalServices"`
	RunningServices int                       `json:"runningServices"`
	StoppedServices int                       `json:"stoppedServices"`
	Status          string                    `json:"status"` // "running" | "partial" | "stopped"
	Services        []ComposeServiceContainer `json:"services"`
}

type VolumeInfo struct {
	Name       string   `json:"name"`
	Driver     string   `json:"driver"`
	Mountpoint string   `json:"mountpoint"`
	Scope      string   `json:"scope"`
	UsedBy     []string `json:"usedBy"`
	InUse      bool     `json:"inUse"`
}

type NetworkInfo struct {
	ID             string   `json:"id"`
	ShortID        string   `json:"shortId"`
	Name           string   `json:"name"`
	Driver         string   `json:"driver"`
	Scope          string   `json:"scope"`
	Internal       bool     `json:"internal"`
	Subnet         string   `json:"subnet"`
	Gateway        string   `json:"gateway"`
	Containers     []string `json:"containers"`
	ContainerCount int      `json:"containerCount"`
	IsSystem       bool     `json:"isSystem"`
}

type CreateNetworkRequest struct {
	Name     string `json:"name"`
	Driver   string `json:"driver"`
	Subnet   string `json:"subnet"`
	Gateway  string `json:"gateway"`
	Internal bool   `json:"internal"`
}

type rawInspectDetail struct {
	ID           string `json:"Id"`
	Name         string `json:"Name"`
	Image        string `json:"Image"`
	Created      string `json:"Created"`
	Platform     string `json:"Platform"`
	Driver       string `json:"Driver"`
	LogPath      string `json:"LogPath"`
	RestartCount int    `json:"RestartCount"`
	State        struct {
		Status     string `json:"Status"`
		Running    bool   `json:"Running"`
		Paused     bool   `json:"Paused"`
		Restarting bool   `json:"Restarting"`
		OOMKilled  bool   `json:"OOMKilled"`
		Pid        int    `json:"Pid"`
		ExitCode   int    `json:"ExitCode"`
		StartedAt  string `json:"StartedAt"`
		FinishedAt string `json:"FinishedAt"`
	} `json:"State"`
	Config struct {
		Hostname   string            `json:"Hostname"`
		User       string            `json:"User"`
		WorkingDir string            `json:"WorkingDir"`
		Entrypoint []string          `json:"Entrypoint"`
		Cmd        []string          `json:"Cmd"`
		Env        []string          `json:"Env"`
		Image      string            `json:"Image"`
		Labels     map[string]string `json:"Labels"`
	} `json:"Config"`
	HostConfig struct {
		NetworkMode   string   `json:"NetworkMode"`
		Privileged    bool     `json:"Privileged"`
		Memory        int64    `json:"Memory"`
		NanoCpus      int64    `json:"NanoCpus"`
		ExtraHosts    []string `json:"ExtraHosts"`
		RestartPolicy struct {
			Name              string `json:"Name"`
			MaximumRetryCount int    `json:"MaximumRetryCount"`
		} `json:"RestartPolicy"`
		LogConfig struct {
			Type string `json:"Type"`
		} `json:"LogConfig"`
		PortBindings map[string][]struct {
			HostIP   string `json:"HostIp"`
			HostPort string `json:"HostPort"`
		} `json:"PortBindings"`
	} `json:"HostConfig"`
	Mounts []struct {
		Type        string `json:"Type"`
		Name        string `json:"Name"`
		Source      string `json:"Source"`
		Destination string `json:"Destination"`
		Mode        string `json:"Mode"`
		RW          bool   `json:"RW"`
	} `json:"Mounts"`
	NetworkSettings struct {
		Ports map[string][]struct {
			HostIP   string `json:"HostIp"`
			HostPort string `json:"HostPort"`
		} `json:"Ports"`
		Networks map[string]struct {
			IPAddress  string   `json:"IPAddress"`
			Gateway    string   `json:"Gateway"`
			MacAddress string   `json:"MacAddress"`
			Aliases    []string `json:"Aliases"`
		} `json:"Networks"`
	} `json:"NetworkSettings"`
}

func isSensitiveEnvKey(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	for _, marker := range []string{"PASS", "SECRET", "TOKEN", "KEY", "CREDENTIAL", "AUTH"} {
		if strings.Contains(upper, marker) {
			return true
		}
	}
	return false
}

func parseInspectContainerDetail(rawJSON string) (*ContainerInspectDetail, error) {
	trimmed := strings.TrimSpace(rawJSON)
	if trimmed == "" {
		return nil, errors.New("docker inspect 返回空结果")
	}

	var list []rawInspectDetail
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
			return nil, fmt.Errorf("解析容器详情失败: %w", err)
		}
	} else {
		var single rawInspectDetail
		if err := json.Unmarshal([]byte(trimmed), &single); err != nil {
			return nil, fmt.Errorf("解析容器详情失败: %w", err)
		}
		list = []rawInspectDetail{single}
	}

	if len(list) == 0 {
		return nil, errors.New("未找到对应容器详情")
	}

	raw := list[0]
	shortID := raw.ID
	if len(shortID) > 12 {
		shortID = shortID[:12]
	}

	restartPolicy := raw.HostConfig.RestartPolicy.Name
	if restartPolicy == "on-failure" && raw.HostConfig.RestartPolicy.MaximumRetryCount > 0 {
		restartPolicy = fmt.Sprintf("on-failure:%d", raw.HostConfig.RestartPolicy.MaximumRetryCount)
	}

	envs := make([]EnvEntry, 0, len(raw.Config.Env))
	for _, item := range raw.Config.Env {
		idx := strings.IndexByte(item, '=')
		if idx <= 0 {
			envs = append(envs, EnvEntry{
				Key:         item,
				Value:       "",
				MaskedValue: "",
				Sensitive:   false,
			})
			continue
		}
		k := item[:idx]
		v := item[idx+1:]
		sensitive := isSensitiveEnvKey(k)
		masked := v
		if sensitive {
			masked = "******"
		}
		envs = append(envs, EnvEntry{
			Key:         k,
			Value:       v,
			MaskedValue: masked,
			Sensitive:   sensitive,
		})
	}

	mounts := make([]ContainerMountDetail, 0, len(raw.Mounts))
	for _, m := range raw.Mounts {
		mounts = append(mounts, ContainerMountDetail{
			Type:        m.Type,
			Name:        m.Name,
			Source:      m.Source,
			Destination: m.Destination,
			Mode:        m.Mode,
			RW:          m.RW,
		})
	}

	portSource := raw.NetworkSettings.Ports
	if len(portSource) == 0 {
		portSource = raw.HostConfig.PortBindings
	}
	portKeys := make([]string, 0, len(portSource))
	for k := range portSource {
		portKeys = append(portKeys, k)
	}
	sort.Strings(portKeys)

	ports := make([]ContainerPortDetail, 0)
	for _, cPort := range portKeys {
		bindings := portSource[cPort]
		if len(bindings) == 0 {
			ports = append(ports, ContainerPortDetail{
				ContainerPort: cPort,
				HostIP:        "-",
				HostPort:      "-",
			})
			continue
		}
		for _, b := range bindings {
			hostIP := b.HostIP
			if hostIP == "" {
				hostIP = "0.0.0.0"
			}
			ports = append(ports, ContainerPortDetail{
				ContainerPort: cPort,
				HostIP:        hostIP,
				HostPort:      b.HostPort,
			})
		}
	}

	netNames := make([]string, 0, len(raw.NetworkSettings.Networks))
	for name := range raw.NetworkSettings.Networks {
		netNames = append(netNames, name)
	}
	sort.Strings(netNames)

	networks := make([]ContainerNetworkDetail, 0, len(netNames))
	for _, name := range netNames {
		n := raw.NetworkSettings.Networks[name]
		aliases := n.Aliases
		if aliases == nil {
			aliases = []string{}
		}
		networks = append(networks, ContainerNetworkDetail{
			Name:       name,
			IPAddress:  n.IPAddress,
			Gateway:    n.Gateway,
			MacAddress: n.MacAddress,
			Aliases:    aliases,
		})
	}

	labels := raw.Config.Labels
	if labels == nil {
		labels = map[string]string{}
	}
	entrypoint := raw.Config.Entrypoint
	if entrypoint == nil {
		entrypoint = []string{}
	}
	cmdSlice := raw.Config.Cmd
	if cmdSlice == nil {
		cmdSlice = []string{}
	}
	extraHosts := raw.HostConfig.ExtraHosts
	if extraHosts == nil {
		extraHosts = []string{}
	}

	return &ContainerInspectDetail{
		ID:       raw.ID,
		ShortID:  shortID,
		Name:     strings.TrimPrefix(raw.Name, "/"),
		Image:    raw.Config.Image,
		ImageID:  raw.Image,
		Created:  raw.Created,
		Platform: raw.Platform,
		Driver:   raw.Driver,
		LogPath:  strings.TrimSpace(raw.LogPath),
		State: ContainerInspectState{
			Status:       strings.ToLower(raw.State.Status),
			Running:      raw.State.Running,
			Paused:       raw.State.Paused,
			Restarting:   raw.State.Restarting,
			OOMKilled:    raw.State.OOMKilled,
			PID:          raw.State.Pid,
			ExitCode:     raw.State.ExitCode,
			StartedAt:    raw.State.StartedAt,
			FinishedAt:   raw.State.FinishedAt,
			RestartCount: raw.RestartCount,
		},
		Config: ContainerInspectConfig{
			Hostname:   raw.Config.Hostname,
			User:       raw.Config.User,
			WorkingDir: raw.Config.WorkingDir,
			Entrypoint: entrypoint,
			Cmd:        cmdSlice,
			Env:        envs,
			Labels:     labels,
		},
		HostConfig: ContainerInspectHostConfig{
			NetworkMode:   raw.HostConfig.NetworkMode,
			RestartPolicy: restartPolicy,
			Privileged:    raw.HostConfig.Privileged,
			MemoryLimit:   raw.HostConfig.Memory,
			NanoCPUs:      raw.HostConfig.NanoCpus,
			LogDriver:     raw.HostConfig.LogConfig.Type,
			ExtraHosts:    extraHosts,
		},
		Mounts:   mounts,
		Ports:    ports,
		Networks: networks,
	}, nil
}

// InspectContainerDetail 获取指定容器的结构化 inspect 详情
func (dm *DockerManager) InspectContainerDetail(cfg config.ServerConfig, cid string) (*ContainerInspectDetail, error) {
	if strings.TrimSpace(cid) == "" {
		return nil, errors.New("容器标识不能为空")
	}
	cmd := fmt.Sprintf("docker inspect %s", shellQuote(strings.TrimSpace(cid)))
	out, err := dm.pool.RunCommand(cfg, cmd, 15*time.Second)
	if err != nil {
		if isDockerNotInstalledError(err) {
			return nil, ErrDockerNotInstalled
		}
		return nil, fmt.Errorf("读取容器详情失败: %w", err)
	}
	return parseInspectContainerDetail(out)
}

// BatchOperateContainers 批量启动、停止或重启多个容器（限并发 4）
func (dm *DockerManager) BatchOperateContainers(cfg config.ServerConfig, containerIDs []string, action string) (*BatchActionResult, error) {
	action = strings.ToLower(strings.TrimSpace(action))
	if action != "start" && action != "stop" && action != "restart" {
		return nil, errors.New("不支持的批量操作类型，仅支持 start / stop / restart")
	}

	uniqueIDs := make([]string, 0, len(containerIDs))
	seen := make(map[string]struct{}, len(containerIDs))
	for _, raw := range containerIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		uniqueIDs = append(uniqueIDs, id)
	}
	if len(uniqueIDs) == 0 {
		return nil, errors.New("请选择至少一个目标容器")
	}

	items := make([]BatchActionItem, len(uniqueIDs))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup

	for i, cid := range uniqueIDs {
		wg.Add(1)
		go func(idx int, id string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			var out string
			var err error
			switch action {
			case "start":
				out, err = dm.StartContainer(cfg, id)
			case "stop":
				out, err = dm.StopContainer(cfg, id)
			case "restart":
				out, err = dm.RestartContainer(cfg, id)
			}
			item := BatchActionItem{
				ContainerID: id,
				Success:     err == nil,
				Output:      strings.TrimSpace(out),
			}
			if err != nil {
				item.Error = err.Error()
			}
			items[idx] = item
		}(i, cid)
	}
	wg.Wait()

	succeeded := 0
	for _, item := range items {
		if item.Success {
			succeeded++
		}
	}

	return &BatchActionResult{
		Action:    action,
		Total:     len(items),
		Succeeded: succeeded,
		Failed:    len(items) - succeeded,
		Items:     items,
	}, nil
}

// PullImage 从远端镜像仓库拉取指定镜像
func (dm *DockerManager) PullImage(cfg config.ServerConfig, imageRef string) (string, error) {
	clean := strings.TrimSpace(imageRef)
	if clean == "" {
		return "", errors.New("镜像地址不能为空")
	}
	if strings.ContainsAny(clean, " \t\r\n") {
		return "", errors.New("镜像地址不能包含空格或换行符")
	}
	cmd := fmt.Sprintf("docker pull %s 2>&1", shellQuote(clean))
	out, err := dm.pool.RunCommand(cfg, cmd, 180*time.Second)
	if err != nil {
		if isDockerNotInstalledError(err) {
			return "", ErrDockerNotInstalled
		}
		return out, fmt.Errorf("拉取镜像失败: %w", err)
	}
	return out, nil
}

func buildCreateContainerCommand(req CreateContainerRequest) (string, string, error) {
	image := strings.TrimSpace(req.Image)
	if image == "" {
		return "", "", errors.New("镜像名称不能为空")
	}

	restart := strings.TrimSpace(req.RestartPolicy)
	switch restart {
	case "", "no", "always", "unless-stopped", "on-failure":
	default:
		return "", "", fmt.Errorf("不支持的重启策略: %s", restart)
	}

	runParts := []string{"docker run -d"}
	previewParts := []string{"docker run -d"}

	if name := strings.TrimSpace(req.Name); name != "" {
		q := shellQuote(name)
		runParts = append(runParts, "--name "+q)
		previewParts = append(previewParts, "--name "+q)
	}
	if restart != "" {
		q := shellQuote(restart)
		runParts = append(runParts, "--restart "+q)
		previewParts = append(previewParts, "--restart "+q)
	}
	if network := strings.TrimSpace(req.Network); network != "" {
		q := shellQuote(network)
		runParts = append(runParts, "--network "+q)
		previewParts = append(previewParts, "--network "+q)
	}
	if req.Privileged {
		runParts = append(runParts, "--privileged")
		previewParts = append(previewParts, "--privileged")
	}
	if workdir := strings.TrimSpace(req.WorkingDir); workdir != "" {
		q := shellQuote(workdir)
		runParts = append(runParts, "-w "+q)
		previewParts = append(previewParts, "-w "+q)
	}
	for _, p := range req.Ports {
		clean := strings.TrimSpace(p)
		if clean == "" {
			continue
		}
		q := shellQuote(clean)
		runParts = append(runParts, "-p "+q)
		previewParts = append(previewParts, "-p "+q)
	}
	for _, v := range req.Volumes {
		clean := strings.TrimSpace(v)
		if clean == "" {
			continue
		}
		q := shellQuote(clean)
		runParts = append(runParts, "-v "+q)
		previewParts = append(previewParts, "-v "+q)
	}
	for _, e := range req.Envs {
		clean := strings.TrimSpace(e)
		if clean == "" {
			continue
		}
		runParts = append(runParts, "-e "+shellQuote(clean))
		previewParts = append(previewParts, "-e "+shellQuote(maskSensitiveEnv(clean)))
	}

	imgQ := shellQuote(image)
	runParts = append(runParts, imgQ)
	previewParts = append(previewParts, imgQ)

	if cmdStr := strings.TrimSpace(req.Cmd); cmdStr != "" {
		for _, tok := range strings.Fields(cmdStr) {
			q := shellQuote(tok)
			runParts = append(runParts, q)
			previewParts = append(previewParts, q)
		}
	}

	return strings.Join(runParts, " "), strings.Join(previewParts, " "), nil
}

// CreateContainer 可视化新建并后台启动容器
func (dm *DockerManager) CreateContainer(cfg config.ServerConfig, req CreateContainerRequest) (*CreateContainerResult, error) {
	runCmd, previewCmd, err := buildCreateContainerCommand(req)
	if err != nil {
		return nil, err
	}
	out, err := dm.pool.RunCommand(cfg, runCmd+" 2>&1", 60*time.Second)
	if err != nil {
		if isDockerNotInstalledError(err) {
			return nil, ErrDockerNotInstalled
		}
		return nil, fmt.Errorf("创建并启动容器失败: %w (%s)", err, strings.TrimSpace(out))
	}

	containerID := ""
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) > 0 {
		containerID = strings.TrimSpace(lines[len(lines)-1])
	}

	return &CreateContainerResult{
		ContainerID:    containerID,
		CommandPreview: previewCmd,
		Output:         strings.TrimSpace(out),
	}, nil
}

func parseComposeStacksOutput(out string) []ComposeStackInfo {
	stackMap := make(map[string]*ComposeStackInfo)
	order := make([]string, 0)

	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 8 {
			continue
		}
		cid := strings.TrimSpace(parts[0])
		name := strings.TrimPrefix(strings.TrimSpace(parts[1]), "/")
		state := strings.ToLower(strings.TrimSpace(parts[2]))
		image := strings.TrimSpace(parts[3])
		project := strings.TrimSpace(parts[4])
		service := strings.TrimSpace(parts[5])
		workDir := strings.TrimSpace(parts[6])
		configFiles := strings.TrimSpace(parts[7])

		if project == "" || project == "<no value>" {
			continue
		}
		if service == "<no value>" {
			service = ""
		}
		if workDir == "<no value>" {
			workDir = ""
		}
		if configFiles == "<no value>" {
			configFiles = ""
		}

		stack, exists := stackMap[project]
		if !exists {
			stack = &ComposeStackInfo{
				Project:     project,
				WorkingDir:  workDir,
				ConfigFiles: configFiles,
				Services:    make([]ComposeServiceContainer, 0),
			}
			stackMap[project] = stack
			order = append(order, project)
		} else {
			if stack.WorkingDir == "" && workDir != "" {
				stack.WorkingDir = workDir
			}
			if stack.ConfigFiles == "" && configFiles != "" {
				stack.ConfigFiles = configFiles
			}
		}

		shortID := cid
		if len(shortID) > 12 {
			shortID = shortID[:12]
		}
		stack.Services = append(stack.Services, ComposeServiceContainer{
			ID:      shortID,
			Name:    name,
			Service: service,
			Image:   image,
			State:   state,
			Status:  state,
		})
		stack.TotalServices++
		if state == "running" {
			stack.RunningServices++
		} else {
			stack.StoppedServices++
		}
	}

	sort.Strings(order)
	result := make([]ComposeStackInfo, 0, len(order))
	for _, project := range order {
		s := stackMap[project]
		sort.Slice(s.Services, func(i, j int) bool {
			if s.Services[i].Service != s.Services[j].Service {
				return s.Services[i].Service < s.Services[j].Service
			}
			return s.Services[i].Name < s.Services[j].Name
		})
		if s.RunningServices == s.TotalServices && s.TotalServices > 0 {
			s.Status = "running"
		} else if s.RunningServices > 0 {
			s.Status = "partial"
		} else {
			s.Status = "stopped"
		}
		result = append(result, *s)
	}
	return result
}

// ListComposeStacks 通过容器标签聚合宿主机上的 Docker Compose 编排栈
func (dm *DockerManager) ListComposeStacks(cfg config.ServerConfig) ([]ComposeStackInfo, error) {
	cmd := `CIDS=$(docker ps -aq --no-trunc 2>/dev/null)
if [ -n "$CIDS" ]; then
  docker inspect --format '{{.Id}}|{{.Name}}|{{.State.Status}}|{{.Config.Image}}|{{index .Config.Labels "com.docker.compose.project"}}|{{index .Config.Labels "com.docker.compose.service"}}|{{index .Config.Labels "com.docker.compose.project.working_dir"}}|{{index .Config.Labels "com.docker.compose.project.config_files"}}' $CIDS 2>/dev/null || true
fi`
	out, err := dm.pool.RunCommand(cfg, cmd, 25*time.Second)
	if err != nil {
		if isDockerNotInstalledError(err) {
			return nil, ErrDockerNotInstalled
		}
		return nil, fmt.Errorf("获取 Compose 编排栈失败: %w", err)
	}
	return parseComposeStacksOutput(out), nil
}

// OperateComposeStack 对指定 Compose 项目下全部容器执行启停或重启
func (dm *DockerManager) OperateComposeStack(cfg config.ServerConfig, project, action string) (string, error) {
	project = strings.TrimSpace(project)
	action = strings.ToLower(strings.TrimSpace(action))
	if project == "" {
		return "", errors.New("Compose 项目名不能为空")
	}
	if action != "start" && action != "stop" && action != "restart" {
		return "", errors.New("不支持的 Compose 操作，仅支持 start / stop / restart")
	}

	stacks, err := dm.ListComposeStacks(cfg)
	if err != nil {
		return "", err
	}
	var target *ComposeStackInfo
	for i := range stacks {
		if stacks[i].Project == project {
			target = &stacks[i]
			break
		}
	}
	if target == nil || len(target.Services) == 0 {
		return "", fmt.Errorf("未找到 Compose 编排栈 [%s] 下的容器", project)
	}

	args := make([]string, 0, len(target.Services))
	for _, svc := range target.Services {
		args = append(args, shellQuote(svc.Name))
	}
	cmd := fmt.Sprintf("docker %s %s 2>&1", action, strings.Join(args, " "))
	out, err := dm.pool.RunCommand(cfg, cmd, 60*time.Second)
	if err != nil {
		return out, fmt.Errorf("执行 Compose [%s %s] 失败: %w", project, action, err)
	}
	return strings.TrimSpace(out), nil
}

func parseVolumesOutput(out string) []VolumeInfo {
	volumes := make([]VolumeInfo, 0)
	volUsers := make(map[string]map[string]struct{})
	section := ""

	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if line == "===VOLUMES===" {
			section = "volumes"
			continue
		}
		if line == "===MOUNTS===" {
			section = "mounts"
			continue
		}
		if section == "volumes" {
			parts := strings.Split(line, "|")
			if len(parts) < 2 {
				continue
			}
			name := strings.TrimSpace(parts[0])
			if name == "" {
				continue
			}
			driver := strings.TrimSpace(parts[1])
			mountpoint := ""
			scope := ""
			if len(parts) > 2 {
				mountpoint = strings.TrimSpace(parts[2])
			}
			if len(parts) > 3 {
				scope = strings.TrimSpace(parts[3])
			}
			volumes = append(volumes, VolumeInfo{
				Name:       name,
				Driver:     driver,
				Mountpoint: mountpoint,
				Scope:      scope,
				UsedBy:     []string{},
			})
		} else if section == "mounts" {
			parts := strings.SplitN(line, "|", 2)
			if len(parts) != 2 {
				continue
			}
			cname := strings.TrimPrefix(strings.TrimSpace(parts[0]), "/")
			if cname == "" {
				continue
			}
			for _, vName := range strings.Split(parts[1], ",") {
				vn := strings.TrimSpace(vName)
				if vn == "" {
					continue
				}
				if volUsers[vn] == nil {
					volUsers[vn] = make(map[string]struct{})
				}
				volUsers[vn][cname] = struct{}{}
			}
		}
	}

	for i := range volumes {
		if usersMap, ok := volUsers[volumes[i].Name]; ok && len(usersMap) > 0 {
			users := make([]string, 0, len(usersMap))
			for u := range usersMap {
				users = append(users, u)
			}
			sort.Strings(users)
			volumes[i].UsedBy = users
			volumes[i].InUse = true
		}
	}

	sort.Slice(volumes, func(i, j int) bool {
		if volumes[i].InUse != volumes[j].InUse {
			return volumes[i].InUse
		}
		return volumes[i].Name < volumes[j].Name
	})
	return volumes
}

// ListVolumes 列出 Docker 数据卷及其容器引用情况
func (dm *DockerManager) ListVolumes(cfg config.ServerConfig) ([]VolumeInfo, error) {
	cmd := `echo "===VOLUMES==="
docker volume ls --format '{{.Name}}|{{.Driver}}|{{.Mountpoint}}|{{.Scope}}' 2>/dev/null || docker volume ls --format '{{.Name}}|{{.Driver}}||' 2>/dev/null
echo "===MOUNTS==="
CIDS=$(docker ps -aq 2>/dev/null)
if [ -n "$CIDS" ]; then
  docker inspect --format '{{.Name}}|{{range .Mounts}}{{if eq .Type "volume"}}{{.Name}},{{end}}{{end}}' $CIDS 2>/dev/null || true
fi`
	out, err := dm.pool.RunCommand(cfg, cmd, 25*time.Second)
	if err != nil {
		if isDockerNotInstalledError(err) {
			return nil, ErrDockerNotInstalled
		}
		return nil, fmt.Errorf("获取 Docker 数据卷列表失败: %w", err)
	}
	return parseVolumesOutput(out), nil
}

// RemoveVolume 删除未使用的数据卷（若正被容器挂载则严格拦截）
func (dm *DockerManager) RemoveVolume(cfg config.ServerConfig, name string) (string, error) {
	clean := strings.TrimSpace(name)
	if clean == "" {
		return "", errors.New("数据卷名称不能为空")
	}
	volumes, err := dm.ListVolumes(cfg)
	if err == nil {
		for _, v := range volumes {
			if v.Name == clean && v.InUse {
				return "", fmt.Errorf("%w: 数据卷正被容器 [%s] 挂载，禁止删除", ErrVolumeInUse, strings.Join(v.UsedBy, ", "))
			}
		}
	}
	cmd := fmt.Sprintf("docker volume rm %s 2>&1", shellQuote(clean))
	out, err := dm.pool.RunCommand(cfg, cmd, 15*time.Second)
	if err != nil {
		if strings.Contains(strings.ToLower(out), "in use") {
			return out, fmt.Errorf("%w: %s", ErrVolumeInUse, strings.TrimSpace(out))
		}
		return out, fmt.Errorf("删除数据卷失败: %w", err)
	}
	return strings.TrimSpace(out), nil
}

// PruneVolumes 清理所有未被容器使用的数据卷
func (dm *DockerManager) PruneVolumes(cfg config.ServerConfig) (string, error) {
	cmd := "docker volume prune -f 2>&1"
	out, err := dm.pool.RunCommand(cfg, cmd, 30*time.Second)
	if err != nil {
		return out, fmt.Errorf("清理未使用数据卷失败: %w", err)
	}
	return strings.TrimSpace(out), nil
}

type rawNetworkInspect struct {
	ID       string `json:"Id"`
	Name     string `json:"Name"`
	Driver   string `json:"Driver"`
	Scope    string `json:"Scope"`
	Internal bool   `json:"Internal"`
	IPAM     struct {
		Config []struct {
			Subnet  string `json:"Subnet"`
			Gateway string `json:"Gateway"`
		} `json:"Config"`
	} `json:"IPAM"`
	Containers map[string]struct {
		Name string `json:"Name"`
	} `json:"Containers"`
}

func isSystemNetworkName(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "bridge", "host", "none":
		return true
	default:
		return false
	}
}

func parseNetworksJSON(rawJSON string) ([]NetworkInfo, error) {
	trimmed := strings.TrimSpace(rawJSON)
	if trimmed == "" {
		return []NetworkInfo{}, nil
	}
	var rawList []rawNetworkInspect
	if err := json.Unmarshal([]byte(trimmed), &rawList); err != nil {
		return nil, fmt.Errorf("解析网络信息失败: %w", err)
	}

	networks := make([]NetworkInfo, 0, len(rawList))
	for _, item := range rawList {
		shortID := item.ID
		if len(shortID) > 12 {
			shortID = shortID[:12]
		}
		subnet := ""
		gateway := ""
		if len(item.IPAM.Config) > 0 {
			subnet = item.IPAM.Config[0].Subnet
			gateway = item.IPAM.Config[0].Gateway
		}
		cNames := make([]string, 0, len(item.Containers))
		for _, c := range item.Containers {
			if c.Name != "" {
				cNames = append(cNames, strings.TrimPrefix(c.Name, "/"))
			}
		}
		sort.Strings(cNames)
		networks = append(networks, NetworkInfo{
			ID:             item.ID,
			ShortID:        shortID,
			Name:           item.Name,
			Driver:         item.Driver,
			Scope:          item.Scope,
			Internal:       item.Internal,
			Subnet:         subnet,
			Gateway:        gateway,
			Containers:     cNames,
			ContainerCount: len(cNames),
			IsSystem:       isSystemNetworkName(item.Name),
		})
	}

	sort.Slice(networks, func(i, j int) bool {
		if networks[i].IsSystem != networks[j].IsSystem {
			return networks[i].IsSystem
		}
		return networks[i].Name < networks[j].Name
	})
	return networks, nil
}

// ListNetworks 获取全部 Docker 网络及其子网、已连接容器详情
func (dm *DockerManager) ListNetworks(cfg config.ServerConfig) ([]NetworkInfo, error) {
	cmd := `NIDS=$(docker network ls -q 2>/dev/null)
if [ -n "$NIDS" ]; then
  docker network inspect $NIDS 2>/dev/null
else
  echo "[]"
fi`
	out, err := dm.pool.RunCommand(cfg, cmd, 25*time.Second)
	if err != nil {
		if isDockerNotInstalledError(err) {
			return nil, ErrDockerNotInstalled
		}
		return nil, fmt.Errorf("获取 Docker 网络列表失败: %w", err)
	}
	return parseNetworksJSON(out)
}

// CreateNetwork 创建自定义 Docker 网络
func (dm *DockerManager) CreateNetwork(cfg config.ServerConfig, req CreateNetworkRequest) (string, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return "", errors.New("网络名称不能为空")
	}
	if strings.ContainsAny(name, " \t\r\n") {
		return "", errors.New("网络名称不能包含空格")
	}
	driver := strings.ToLower(strings.TrimSpace(req.Driver))
	if driver == "" {
		driver = "bridge"
	}
	if driver != "bridge" && driver != "overlay" && driver != "macvlan" {
		return "", fmt.Errorf("不支持的网络驱动: %s", driver)
	}

	parts := []string{"docker network create", "--driver " + shellQuote(driver)}
	if subnet := strings.TrimSpace(req.Subnet); subnet != "" {
		parts = append(parts, "--subnet "+shellQuote(subnet))
	}
	if gateway := strings.TrimSpace(req.Gateway); gateway != "" {
		parts = append(parts, "--gateway "+shellQuote(gateway))
	}
	if req.Internal {
		parts = append(parts, "--internal")
	}
	parts = append(parts, shellQuote(name))

	cmd := strings.Join(parts, " ") + " 2>&1"
	out, err := dm.pool.RunCommand(cfg, cmd, 20*time.Second)
	if err != nil {
		return out, fmt.Errorf("创建网络失败: %w (%s)", err, strings.TrimSpace(out))
	}
	return strings.TrimSpace(out), nil
}

// RemoveNetwork 删除自定义 Docker 网络（禁止删除系统内置网络及仍有容器连接的网络）
func (dm *DockerManager) RemoveNetwork(cfg config.ServerConfig, idOrName string) (string, error) {
	clean := strings.TrimSpace(idOrName)
	if clean == "" {
		return "", errors.New("网络标识不能为空")
	}
	if isSystemNetworkName(clean) {
		return "", fmt.Errorf("%w: 系统内置网络 [%s] 禁止删除", ErrSystemNetwork, clean)
	}

	networks, err := dm.ListNetworks(cfg)
	if err == nil {
		for _, n := range networks {
			if n.ID == clean || n.ShortID == clean || n.Name == clean {
				if n.IsSystem {
					return "", fmt.Errorf("%w: 系统内置网络 [%s] 禁止删除", ErrSystemNetwork, n.Name)
				}
				if n.ContainerCount > 0 {
					return "", fmt.Errorf("%w: 网络 [%s] 仍有 %d 个已连接容器 (%s)，禁止删除",
						ErrNetworkInUse, n.Name, n.ContainerCount, strings.Join(n.Containers, ", "))
				}
				break
			}
		}
	}

	cmd := fmt.Sprintf("docker network rm %s 2>&1", shellQuote(clean))
	out, err := dm.pool.RunCommand(cfg, cmd, 15*time.Second)
	if err != nil {
		return out, fmt.Errorf("删除网络失败: %w", err)
	}
	return strings.TrimSpace(out), nil
}
