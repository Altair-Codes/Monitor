package docker

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"monitor-server/internal/config"
)

type RollbackPreview struct {
	ContainerID     string   `json:"containerId"`
	ContainerName   string   `json:"containerName"`
	CurrentImage    string   `json:"currentImage"`
	TargetImage     string   `json:"targetImage"`
	NetworkMode     string   `json:"networkMode"`
	ExtraNetworks   []string `json:"extraNetworks"`
	RestartPolicy   string   `json:"restartPolicy"`
	MountCount      int      `json:"mountCount"`
	PortCount       int      `json:"portCount"`
	EnvCount        int      `json:"envCount"`
	CommandPreview  string   `json:"commandPreview"`
	Notes           []string `json:"notes"`
}

type RollbackResult struct {
	ContainerName   string `json:"containerName"`
	PreviousImage   string `json:"previousImage"`
	TargetImage     string `json:"targetImage"`
	NewContainerID  string `json:"newContainerId"`
	Output          string `json:"output"`
}

type inspectContainer struct {
	ID    string `json:"Id"`
	Name  string `json:"Name"`
	Image string `json:"Image"`
	State struct {
		Running bool   `json:"Running"`
		Status  string `json:"Status"`
	} `json:"State"`
	Config struct {
		Hostname   string            `json:"Hostname"`
		User       string            `json:"User"`
		Env        []string          `json:"Env"`
		Image      string            `json:"Image"`
		WorkingDir string            `json:"WorkingDir"`
		Entrypoint []string          `json:"Entrypoint"`
		Cmd        []string          `json:"Cmd"`
		Labels     map[string]string `json:"Labels"`
	} `json:"Config"`
	HostConfig struct {
		Binds         []string `json:"Binds"`
		NetworkMode   string   `json:"NetworkMode"`
		RestartPolicy struct {
			Name              string `json:"Name"`
			MaximumRetryCount int    `json:"MaximumRetryCount"`
		} `json:"RestartPolicy"`
		Privileged   bool                `json:"Privileged"`
		ExtraHosts   []string            `json:"ExtraHosts"`
		VolumesFrom  []string            `json:"VolumesFrom"`
		ShmSize      int64               `json:"ShmSize"`
		CapAdd       []string            `json:"CapAdd"`
		CapDrop      []string            `json:"CapDrop"`
		LogConfig    struct {
			Type   string            `json:"Type"`
			Config map[string]string `json:"Config"`
		} `json:"LogConfig"`
		PortBindings map[string][]struct {
			HostIP   string `json:"HostIp"`
			HostPort string `json:"HostPort"`
		} `json:"PortBindings"`
	} `json:"HostConfig"`
	NetworkSettings struct {
		Networks map[string]struct {
			Aliases []string `json:"Aliases"`
		} `json:"Networks"`
	} `json:"NetworkSettings"`
}

type inspectImage struct {
	Config struct {
		Entrypoint []string `json:"Entrypoint"`
		Cmd        []string `json:"Cmd"`
	} `json:"Config"`
}

type rollbackPlan struct {
	ContainerName   string
	CurrentImage    string
	TargetImage     string
	WasRunning      bool
	NetworkMode     string
	ExtraNetworks   []string
	RestartPolicy   string
	MountCount      int
	PortCount       int
	EnvCount        int
	RunCommand      string
	PreviewCommand  string
	ConnectCommands []string
	Notes           []string
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func maskSensitiveEnv(env string) string {
	idx := strings.IndexByte(env, '=')
	if idx <= 0 {
		return env
	}
	key := env[:idx]
	upper := strings.ToUpper(key)
	for _, marker := range []string{"PASS", "SECRET", "TOKEN", "KEY", "CREDENTIAL", "AUTH"} {
		if strings.Contains(upper, marker) {
			return key + "=***"
		}
	}
	return env
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func buildRollbackPlan(c *inspectContainer, baseImg *inspectImage, targetImage string) (*rollbackPlan, error) {
	cName := strings.TrimPrefix(strings.TrimSpace(c.Name), "/")
	if cName == "" {
		return nil, errors.New("无法解析原容器名称")
	}

	buildCmd := func(maskEnv bool) (string, []string, int, int, int, string, []string, string) {
		args := []string{"docker", "run", "-d", "--name", shellQuote(cName)}
		notes := make([]string, 0)

		// 重启策略
		restartStr := ""
		rp := strings.TrimSpace(c.HostConfig.RestartPolicy.Name)
		if rp != "" && rp != "no" {
			if rp == "on-failure" && c.HostConfig.RestartPolicy.MaximumRetryCount > 0 {
				restartStr = fmt.Sprintf("on-failure:%d", c.HostConfig.RestartPolicy.MaximumRetryCount)
			} else {
				restartStr = rp
			}
			args = append(args, "--restart", shellQuote(restartStr))
		} else {
			restartStr = "no"
		}

		// 主网络模式
		netMode := strings.TrimSpace(c.HostConfig.NetworkMode)
		if netMode != "" && netMode != "default" {
			args = append(args, "--network", shellQuote(netMode))
		} else if netMode == "" {
			netMode = "default"
		}

		// 附加自定义网络
		extraNets := make([]string, 0)
		connectCmds := make([]string, 0)
		for netName := range c.NetworkSettings.Networks {
			if netName == "" || netName == "bridge" || netName == "host" || netName == "none" || netName == netMode {
				continue
			}
			extraNets = append(extraNets, netName)
		}
		sort.Strings(extraNets)
		for _, netName := range extraNets {
			connectCmds = append(connectCmds, fmt.Sprintf("docker network connect %s %s", shellQuote(netName), shellQuote(cName)))
		}

		if c.HostConfig.Privileged {
			args = append(args, "--privileged")
		}
		if c.Config.User != "" {
			args = append(args, "--user", shellQuote(c.Config.User))
		}
		if c.Config.WorkingDir != "" {
			args = append(args, "--workdir", shellQuote(c.Config.WorkingDir))
		}
		if c.Config.Hostname != "" && netMode != "host" && !strings.HasPrefix(c.ID, c.Config.Hostname) {
			args = append(args, "--hostname", shellQuote(c.Config.Hostname))
		}
		if c.HostConfig.ShmSize > 0 && c.HostConfig.ShmSize != 67108864 {
			args = append(args, "--shm-size", fmt.Sprintf("%d", c.HostConfig.ShmSize))
		}

		// 端口映射
		portCount := 0
		portKeys := make([]string, 0, len(c.HostConfig.PortBindings))
		for k := range c.HostConfig.PortBindings {
			portKeys = append(portKeys, k)
		}
		sort.Strings(portKeys)
		for _, containerPort := range portKeys {
			for _, binding := range c.HostConfig.PortBindings[containerPort] {
				portCount++
				spec := ""
				if binding.HostIP != "" && binding.HostIP != "0.0.0.0" {
					if binding.HostPort != "" {
						spec = fmt.Sprintf("%s:%s:%s", binding.HostIP, binding.HostPort, containerPort)
					} else {
						spec = fmt.Sprintf("%s::%s", binding.HostIP, containerPort)
					}
				} else if binding.HostPort != "" {
					spec = fmt.Sprintf("%s:%s", binding.HostPort, containerPort)
				} else {
					spec = containerPort
				}
				args = append(args, "-p", shellQuote(spec))
			}
		}

		// 卷挂载
		mountCount := 0
		for _, bind := range c.HostConfig.Binds {
			if strings.TrimSpace(bind) == "" {
				continue
			}
			mountCount++
			args = append(args, "-v", shellQuote(bind))
		}
		for _, vf := range c.HostConfig.VolumesFrom {
			if strings.TrimSpace(vf) != "" {
				mountCount++
				args = append(args, "--volumes-from", shellQuote(vf))
			}
		}

		for _, eh := range c.HostConfig.ExtraHosts {
			if strings.TrimSpace(eh) != "" {
				args = append(args, "--add-host", shellQuote(eh))
			}
		}
		for _, capAdd := range c.HostConfig.CapAdd {
			if strings.TrimSpace(capAdd) != "" {
				args = append(args, "--cap-add", shellQuote(capAdd))
			}
		}
		for _, capDrop := range c.HostConfig.CapDrop {
			if strings.TrimSpace(capDrop) != "" {
				args = append(args, "--cap-drop", shellQuote(capDrop))
			}
		}

		if c.HostConfig.LogConfig.Type != "" && c.HostConfig.LogConfig.Type != "json-file" {
			args = append(args, "--log-driver", shellQuote(c.HostConfig.LogConfig.Type))
			optKeys := make([]string, 0, len(c.HostConfig.LogConfig.Config))
			for k := range c.HostConfig.LogConfig.Config {
				optKeys = append(optKeys, k)
			}
			sort.Strings(optKeys)
			for _, k := range optKeys {
				args = append(args, "--log-opt", shellQuote(fmt.Sprintf("%s=%s", k, c.HostConfig.LogConfig.Config[k])))
			}
		}

		// 环境变量（跳过标准 PATH 以保持目标镜像内置 PATH）
		envCount := 0
		for _, env := range c.Config.Env {
			if strings.HasPrefix(env, "PATH=") {
				continue
			}
			envCount++
			val := env
			if maskEnv {
				val = maskSensitiveEnv(env)
			}
			args = append(args, "-e", shellQuote(val))
		}

		// 自定义 Labels（过滤 compose 内部元数据以外的标签保留，或全部保留以兼容现有路由发现）
		labelKeys := make([]string, 0, len(c.Config.Labels))
		for k := range c.Config.Labels {
			if strings.HasPrefix(k, "com.docker.compose.") {
				continue
			}
			labelKeys = append(labelKeys, k)
		}
		sort.Strings(labelKeys)
		for _, k := range labelKeys {
			args = append(args, "--label", shellQuote(fmt.Sprintf("%s=%s", k, c.Config.Labels[k])))
		}

		// 仅当原容器明确覆盖了基础镜像的 Entrypoint 时才显式传参，否则继承目标镜像默认值
		if len(c.Config.Entrypoint) > 0 && (baseImg == nil || !stringSlicesEqual(c.Config.Entrypoint, baseImg.Config.Entrypoint)) {
			if len(c.Config.Entrypoint) == 1 {
				args = append(args, "--entrypoint", shellQuote(c.Config.Entrypoint[0]))
			} else {
				notes = append(notes, "原容器包含多段自定义 Entrypoint，将继承目标镜像默认入口以保障兼容性")
			}
		}

		args = append(args, shellQuote(targetImage))

		// 仅当原容器明确覆写了基础镜像的 Cmd 时才追加 Cmd 参数
		if len(c.Config.Cmd) > 0 && (baseImg == nil || !stringSlicesEqual(c.Config.Cmd, baseImg.Config.Cmd)) {
			for _, cmdArg := range c.Config.Cmd {
				args = append(args, shellQuote(cmdArg))
			}
		}

		return strings.Join(args, " "), extraNets, mountCount, portCount, envCount, netMode, notes, strings.Join(connectCmds, " && ")
	}

	realRun, extraNets, mountCount, portCount, envCount, netMode, notes, connectJoined := buildCmd(false)
	previewRun, _, _, _, _, _, _, _ := buildCmd(true)
	if connectJoined != "" {
		previewRun = previewRun + " && " + connectJoined
	}

	var connectList []string
	for _, netName := range extraNets {
		connectList = append(connectList, fmt.Sprintf("docker network connect %s %s", shellQuote(netName), shellQuote(cName)))
	}

	notes = append(notes, "切换前会自动保留原容器备份；若新容器启动失败将自动回退恢复原服务。")

	return &rollbackPlan{
		ContainerName:   cName,
		CurrentImage:    c.Config.Image,
		TargetImage:     targetImage,
		WasRunning:      c.State.Running,
		NetworkMode:     netMode,
		ExtraNetworks:   extraNets,
		RestartPolicy:   strings.TrimSpace(c.HostConfig.RestartPolicy.Name),
		MountCount:      mountCount,
		PortCount:       portCount,
		EnvCount:        envCount,
		RunCommand:      realRun,
		PreviewCommand:  previewRun,
		ConnectCommands: connectList,
		Notes:           notes,
	}, nil
}

func (dm *DockerManager) inspectRollbackTarget(cfg config.ServerConfig, containerID, targetImage string) (*rollbackPlan, error) {
	if strings.TrimSpace(containerID) == "" || strings.TrimSpace(targetImage) == "" {
		return nil, errors.New("容器标识与目标镜像不能为空")
	}

	out, err := dm.pool.RunCommand(cfg, fmt.Sprintf("docker inspect %s", shellQuote(containerID)), 15*time.Second)
	if err != nil {
		return nil, fmt.Errorf("读取容器配置失败: %w", err)
	}

	var containers []inspectContainer
	if err := json.Unmarshal([]byte(out), &containers); err != nil || len(containers) == 0 {
		return nil, fmt.Errorf("解析容器配置失败: %v", err)
	}
	c := &containers[0]

	var baseImg *inspectImage
	if c.Config.Image != "" {
		if imgOut, imgErr := dm.pool.RunCommand(cfg, fmt.Sprintf("docker image inspect %s 2>/dev/null", shellQuote(c.Config.Image)), 10*time.Second); imgErr == nil {
			var imgs []inspectImage
			if json.Unmarshal([]byte(imgOut), &imgs) == nil && len(imgs) > 0 {
				baseImg = &imgs[0]
			}
		}
	}

	return buildRollbackPlan(c, baseImg, strings.TrimSpace(targetImage))
}

// PreviewRollback 预览容器还原到指定历史镜像后的配置摘要与重建命令
func (dm *DockerManager) PreviewRollback(cfg config.ServerConfig, containerID, targetImage string) (*RollbackPreview, error) {
	plan, err := dm.inspectRollbackTarget(cfg, containerID, targetImage)
	if err != nil {
		return nil, err
	}
	return &RollbackPreview{
		ContainerID:    containerID,
		ContainerName:  plan.ContainerName,
		CurrentImage:   plan.CurrentImage,
		TargetImage:    plan.TargetImage,
		NetworkMode:    plan.NetworkMode,
		ExtraNetworks:  plan.ExtraNetworks,
		RestartPolicy:  plan.RestartPolicy,
		MountCount:     plan.MountCount,
		PortCount:      plan.PortCount,
		EnvCount:       plan.EnvCount,
		CommandPreview: plan.PreviewCommand,
		Notes:          plan.Notes,
	}, nil
}

// RollbackContainer 将指定容器安全重建切换至目标镜像（失败自动恢复原容器）
func (dm *DockerManager) RollbackContainer(cfg config.ServerConfig, containerID, targetImage string) (*RollbackResult, error) {
	plan, err := dm.inspectRollbackTarget(cfg, containerID, targetImage)
	if err != nil {
		return nil, err
	}

	backupName := fmt.Sprintf("%s_rollback_bak_%d", plan.ContainerName, time.Now().Unix())
	var sb strings.Builder
	sb.WriteString("set -e\n")
	sb.WriteString(fmt.Sprintf("OLD=%s\n", shellQuote(plan.ContainerName)))
	sb.WriteString(fmt.Sprintf("BAK=%s\n", shellQuote(backupName)))
	sb.WriteString(fmt.Sprintf("WAS_RUNNING=%t\n", plan.WasRunning))
	sb.WriteString(`restore_old() {
  docker rm -f "$OLD" >/dev/null 2>&1 || true
  if docker inspect "$BAK" >/dev/null 2>&1; then
    docker rename "$BAK" "$OLD" >/dev/null 2>&1 || true
    if [ "$WAS_RUNNING" = "true" ]; then
      docker start "$OLD" >/dev/null 2>&1 || true
    fi
  fi
}
`)
	if plan.WasRunning {
		sb.WriteString(`docker stop "$OLD" >/dev/null` + "\n")
	}
	sb.WriteString(`docker rename "$OLD" "$BAK"` + "\n")
	sb.WriteString(fmt.Sprintf(`if NEW_ID=$(%s); then`+"\n", plan.RunCommand))
	for _, connCmd := range plan.ConnectCommands {
		sb.WriteString(fmt.Sprintf(`  if ! %s; then restore_old; echo "附加网络失败，已自动恢复原容器" >&2; exit 1; fi`+"\n", connCmd))
	}
	sb.WriteString(`  docker rm "$BAK" >/dev/null 2>&1 || true` + "\n")
	sb.WriteString(`  echo "$NEW_ID"` + "\n")
	sb.WriteString(`else
  restore_old
  echo "新镜像容器启动失败，已自动恢复原容器" >&2
  exit 1
fi
`)

	out, err := dm.pool.RunCommand(cfg, sb.String(), 60*time.Second)
	if err != nil {
		return nil, fmt.Errorf("容器回滚失败: %w", err)
	}

	lines := strings.Split(strings.TrimSpace(out), "\n")
	newID := ""
	if len(lines) > 0 {
		newID = strings.TrimSpace(lines[len(lines)-1])
	}

	return &RollbackResult{
		ContainerName:  plan.ContainerName,
		PreviousImage:  plan.CurrentImage,
		TargetImage:    plan.TargetImage,
		NewContainerID: newID,
		Output:         strings.TrimSpace(out),
	}, nil
}
