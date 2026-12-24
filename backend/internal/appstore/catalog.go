package appstore

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
)

// AppParamField 描述应用安装表单中的可配置字段
type AppParamField struct {
	Key          string `json:"key"`
	Label        string `json:"label"`
	Type         string `json:"type"` // "text" | "password"
	Required     bool   `json:"required"`
	DefaultValue string `json:"defaultValue,omitempty"`
	Placeholder  string `json:"placeholder,omitempty"`
	HelpText     string `json:"helpText,omitempty"`
}

// AppTemplate 描述应用商店中单个可一键安装应用的模板元信息
type AppTemplate struct {
	ID                   string          `json:"id"`
	Name                 string          `json:"name"`
	Category             string          `json:"category"`
	Description          string          `json:"description"`
	IconAbbr             string          `json:"iconAbbr"`
	Version              string          `json:"version"`
	DefaultImage         string          `json:"defaultImage"`
	DeployModes          []string        `json:"deployModes"` // "docker" | "host"
	RecommendedMode      string          `json:"recommendedMode"`
	DefaultPort          int             `json:"defaultPort"`
	SecondaryPort        int             `json:"secondaryPort,omitempty"`
	SecondaryPortLabel   string          `json:"secondaryPortLabel,omitempty"`
	DefaultContainerName string          `json:"defaultContainerName"`
	DefaultDataDir       string          `json:"defaultDataDir"`
	DefaultMemoryLimit   string          `json:"defaultMemoryLimit,omitempty"`
	MinDiskMB            int             `json:"minDiskMB"`
	MinMemMB             int             `json:"minMemMB"`
	PortsLabel           string          `json:"portsLabel"`
	Fields               []AppParamField `json:"fields,omitempty"`
	PostInstallHints     []string        `json:"postInstallHints,omitempty"`
}

// InstallRequest 描述用户提交的预检/安装参数
type InstallRequest struct {
	AppID         string            `json:"appId"`
	DeployMode    string            `json:"deployMode"` // "docker" | "host"
	ContainerName string            `json:"containerName,omitempty"`
	Image         string            `json:"image,omitempty"`
	Port          int               `json:"port"`
	SecondaryPort int               `json:"secondaryPort,omitempty"`
	DataDir       string            `json:"dataDir,omitempty"`
	MemoryLimit   string            `json:"memoryLimit,omitempty"`
	Params        map[string]string `json:"params,omitempty"`
}

// InstallPlan 经过严格白名单校验与转义后的安装执行计划
type InstallPlan struct {
	Template       AppTemplate
	DeployMode     string
	ContainerName  string
	Image          string
	Port           int
	SecondaryPort  int
	DataDir        string
	MemoryLimit    string
	Params         map[string]string
	DownloadSource string
	ExecScript     string
	PreviewScript  string
	SecretsToMask  []string
	PlanHash       string
	ExpectedPhrase string
}

var catalogTemplates = []AppTemplate{
	{
		ID:                   "jenkins",
		Name:                 "Jenkins LTS",
		Category:             "CI/CD 与构建",
		Description:          "主流开源持续集成与自动化部署平台，支持流水线、插件生态与分布式构建节点。",
		IconAbbr:             "JK",
		Version:              "LTS (JDK 17)",
		DefaultImage:         "jenkins/jenkins:lts-jdk17",
		DeployModes:          []string{"docker", "host"},
		RecommendedMode:      "docker",
		DefaultPort:          8080,
		SecondaryPort:        50000,
		SecondaryPortLabel:   "Agent 通信端口",
		DefaultContainerName: "jenkins",
		DefaultDataDir:       "/opt/monitor-apps/jenkins_home",
		DefaultMemoryLimit:   "2g",
		MinDiskMB:            2048,
		MinMemMB:             1024,
		PortsLabel:           "Web 8080 / Agent 50000",
		PostInstallHints: []string{
			"首次访问需输入初始管理员解锁密码，可在安装完成后直接点击「读取初始管理员密码」。",
			"进入 Jenkins 后在「右上角用户 → Configure → API Token」创建令牌，即可在本软件内管理任务与实时构建日志。",
		},
	},
	{
		ID:                   "mysql",
		Name:                 "MySQL 8.0",
		Category:             "数据库",
		Description:          "稳定可靠的关系型数据库管理系统，默认开启 utf8mb4 字符集并持久化数据卷。",
		IconAbbr:             "MY",
		Version:              "8.0",
		DefaultImage:         "mysql:8.0",
		DeployModes:          []string{"docker"},
		RecommendedMode:      "docker",
		DefaultPort:          3306,
		DefaultContainerName: "mysql8",
		DefaultDataDir:       "/opt/monitor-apps/mysql",
		DefaultMemoryLimit:   "1g",
		MinDiskMB:            2048,
		MinMemMB:             768,
		PortsLabel:           "MySQL 3306",
		Fields: []AppParamField{
			{Key: "rootPassword", Label: "Root 初始密码", Type: "password", Required: true, Placeholder: "至少 6 位强密码"},
			{Key: "database", Label: "默认数据库名", Type: "text", Required: false, DefaultValue: "app_db", Placeholder: "可选，启动时自动创建"},
		},
		PostInstallHints: []string{"安装完成后请及时在防火墙中限制 3306 端口仅对可信内网开放。"},
	},
	{
		ID:                   "postgresql",
		Name:                 "PostgreSQL 16",
		Category:             "数据库",
		Description:          "高性能开源对象关系型数据库，适合核心业务与高并发分析场景。",
		IconAbbr:             "PG",
		Version:              "16",
		DefaultImage:         "postgres:16-alpine",
		DeployModes:          []string{"docker"},
		RecommendedMode:      "docker",
		DefaultPort:          5432,
		DefaultContainerName: "postgres16",
		DefaultDataDir:       "/opt/monitor-apps/postgres",
		DefaultMemoryLimit:   "1g",
		MinDiskMB:            1536,
		MinMemMB:             512,
		PortsLabel:           "PostgreSQL 5432",
		Fields: []AppParamField{
			{Key: "username", Label: "管理员用户名", Type: "text", Required: true, DefaultValue: "postgres"},
			{Key: "password", Label: "管理员密码", Type: "password", Required: true, Placeholder: "至少 6 位强密码"},
			{Key: "database", Label: "默认数据库名", Type: "text", Required: false, DefaultValue: "postgres"},
		},
	},
	{
		ID:                   "redis",
		Name:                 "Redis 7",
		Category:             "键值缓存",
		Description:          "高性能内存键值数据库，默认开启 AOF 持久化策略，支持可选访问密码。",
		IconAbbr:             "RD",
		Version:              "7-alpine",
		DefaultImage:         "redis:7-alpine",
		DeployModes:          []string{"docker"},
		RecommendedMode:      "docker",
		DefaultPort:          6379,
		DefaultContainerName: "redis7",
		DefaultDataDir:       "/opt/monitor-apps/redis",
		DefaultMemoryLimit:   "512m",
		MinDiskMB:            512,
		MinMemMB:             256,
		PortsLabel:           "Redis 6379",
		Fields: []AppParamField{
			{Key: "password", Label: "访问密码", Type: "password", Required: false, Placeholder: "建议设置至少 6 位密码（留空则无密码）"},
		},
		PostInstallHints: []string{"如面向公网暴露，务必设置访问密码并在防火墙中收紧 6379 端口。"},
	},
	{
		ID:                   "nginx",
		Name:                 "Nginx",
		Category:             "Web 与网关",
		Description:          "轻量级高性能反向代理、负载均衡与静态资源 Web 服务器。",
		IconAbbr:             "NX",
		Version:              "stable",
		DefaultImage:         "nginx:stable-alpine",
		DeployModes:          []string{"docker", "host"},
		RecommendedMode:      "docker",
		DefaultPort:          80,
		DefaultContainerName: "nginx",
		DefaultDataDir:       "/opt/monitor-apps/nginx",
		DefaultMemoryLimit:   "256m",
		MinDiskMB:            512,
		MinMemMB:             128,
		PortsLabel:           "HTTP 80",
		PostInstallHints: []string{"安装完成后可在「中间件与数据库 → Nginx 配置」中在线查看与校验站点配置。"},
	},
	{
		ID:                   "minio",
		Name:                 "MinIO 对象存储",
		Category:             "对象存储",
		Description:          "兼容 S3 协议的高性能私有对象存储服务，内置可视化 Web 管理控制台。",
		IconAbbr:             "S3",
		Version:              "latest",
		DefaultImage:         "minio/minio:latest",
		DeployModes:          []string{"docker"},
		RecommendedMode:      "docker",
		DefaultPort:          9000,
		SecondaryPort:        9001,
		SecondaryPortLabel:   "Web 控制台端口",
		DefaultContainerName: "minio",
		DefaultDataDir:       "/opt/monitor-apps/minio",
		DefaultMemoryLimit:   "1g",
		MinDiskMB:            2048,
		MinMemMB:             512,
		PortsLabel:           "API 9000 / 控制台 9001",
		Fields: []AppParamField{
			{Key: "rootUser", Label: "管理员账号", Type: "text", Required: true, DefaultValue: "minioadmin"},
			{Key: "rootPassword", Label: "管理员密码", Type: "password", Required: true, Placeholder: "至少 8 位强密码"},
		},
	},
	{
		ID:                   "rabbitmq",
		Name:                 "RabbitMQ（含管理台）",
		Category:             "消息队列",
		Description:          "成熟可靠的 AMQP 消息中间件，预装 Web 管理台插件方便队列与路由监控。",
		IconAbbr:             "MQ",
		Version:              "3.13-management",
		DefaultImage:         "rabbitmq:3.13-management-alpine",
		DeployModes:          []string{"docker"},
		RecommendedMode:      "docker",
		DefaultPort:          5672,
		SecondaryPort:        15672,
		SecondaryPortLabel:   "Web 管理台端口",
		DefaultContainerName: "rabbitmq",
		DefaultDataDir:       "/opt/monitor-apps/rabbitmq",
		DefaultMemoryLimit:   "1g",
		MinDiskMB:            1024,
		MinMemMB:             512,
		PortsLabel:           "AMQP 5672 / UI 15672",
		Fields: []AppParamField{
			{Key: "username", Label: "管理员账号", Type: "text", Required: true, DefaultValue: "admin"},
			{Key: "password", Label: "管理员密码", Type: "password", Required: true, Placeholder: "至少 6 位强密码"},
		},
	},
	{
		ID:                   "nacos",
		Name:                 "Nacos 2（单机）",
		Category:             "网关与注册中心",
		Description:          "微服务服务发现与配置管理中心，以 standalone 模式快速开箱即用。",
		IconAbbr:             "NC",
		Version:              "v2.3.2",
		DefaultImage:         "nacos/nacos-server:v2.3.2",
		DeployModes:          []string{"docker"},
		RecommendedMode:      "docker",
		DefaultPort:          8848,
		SecondaryPort:        9848,
		SecondaryPortLabel:   "gRPC 通信端口",
		DefaultContainerName: "nacos",
		DefaultDataDir:       "/opt/monitor-apps/nacos",
		DefaultMemoryLimit:   "1g",
		MinDiskMB:            1024,
		MinMemMB:             768,
		PortsLabel:           "HTTP 8848 / gRPC 9848",
		PostInstallHints: []string{"控制台地址为 http://<主机IP>:<端口>/nacos，建议在反向代理后开启鉴权并限制公网访问。"},
	},
}

// GetCatalog 返回应用商店内置模板列表（深拷贝避免外部篡改）
func GetCatalog() []AppTemplate {
	out := make([]AppTemplate, len(catalogTemplates))
	for i, tpl := range catalogTemplates {
		clone := tpl
		if len(tpl.DeployModes) > 0 {
			clone.DeployModes = append([]string(nil), tpl.DeployModes...)
		}
		if len(tpl.Fields) > 0 {
			clone.Fields = append([]AppParamField(nil), tpl.Fields...)
		}
		if len(tpl.PostInstallHints) > 0 {
			clone.PostInstallHints = append([]string(nil), tpl.PostInstallHints...)
		}
		out[i] = clone
	}
	return out
}

// FindTemplate 按 ID 查询内置应用模板
func FindTemplate(id string) (AppTemplate, bool) {
	target := strings.ToLower(strings.TrimSpace(id))
	for _, tpl := range catalogTemplates {
		if tpl.ID == target {
			return tpl, true
		}
	}
	return AppTemplate{}, false
}

var (
	reContainerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)
	reImageRef      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/:@-]{1,200}$`)
	reMemLimit      = regexp.MustCompile(`^[1-9][0-9]{0,3}[mMgG]$`)
	reSimpleIdent   = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,64}$`)
)

var forbiddenDataDirs = []string{
	"/", "/etc", "/bin", "/sbin", "/usr", "/lib", "/lib64", "/boot", "/proc", "/sys", "/dev", "/root",
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func validateDataDir(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", errors.New("数据目录不能为空")
	}
	if strings.ContainsRune(p, '\x00') || strings.ContainsAny(p, "\r\n") {
		return "", errors.New("数据目录包含非法控制字符")
	}
	if !strings.HasPrefix(p, "/") {
		return "", errors.New("数据目录必须是绝对路径（以 / 开头）")
	}
	if strings.Contains(p, "..") {
		return "", errors.New("数据目录不允许包含 .. 路径穿越")
	}
	clean := path.Clean(p)
	for _, forbidden := range forbiddenDataDirs {
		if clean == forbidden {
			return "", fmt.Errorf("禁止使用系统关键目录作为数据目录: %s", clean)
		}
	}
	return clean, nil
}

// ValidateAndBuildInstallPlan 严格校验所有安装参数并生成实际执行脚本与脱敏预览脚本
func ValidateAndBuildInstallPlan(sshPort int, req InstallRequest) (*InstallPlan, error) {
	tpl, ok := FindTemplate(req.AppID)
	if !ok {
		return nil, fmt.Errorf("应用商店中不存在应用: %q", req.AppID)
	}

	deployMode := strings.ToLower(strings.TrimSpace(req.DeployMode))
	if deployMode == "" {
		deployMode = tpl.RecommendedMode
	}
	if !containsString(tpl.DeployModes, deployMode) {
		return nil, fmt.Errorf("应用 %s 不支持部署方式: %s", tpl.Name, deployMode)
	}

	port := req.Port
	if port == 0 {
		port = tpl.DefaultPort
	}
	if port < 1 || port > 65535 {
		return nil, errors.New("主端口必须在 1 到 65535 之间")
	}
	if port == 22 || (sshPort > 0 && port == sshPort) {
		return nil, fmt.Errorf("主端口 %d 与 SSH 登录端口冲突，请更换其他端口", port)
	}

	secondaryPort := req.SecondaryPort
	if tpl.SecondaryPort > 0 {
		if secondaryPort == 0 {
			secondaryPort = tpl.SecondaryPort
		}
		if secondaryPort < 1 || secondaryPort > 65535 {
			return nil, errors.New("辅助端口必须在 1 到 65535 之间")
		}
		if secondaryPort == 22 || (sshPort > 0 && secondaryPort == sshPort) {
			return nil, fmt.Errorf("辅助端口 %d 与 SSH 登录端口冲突，请更换其他端口", secondaryPort)
		}
		if secondaryPort == port {
			return nil, errors.New("主端口与辅助端口不能相同")
		}
	} else {
		secondaryPort = 0
	}

	containerName := strings.TrimSpace(req.ContainerName)
	if containerName == "" {
		containerName = tpl.DefaultContainerName
	}
	image := strings.TrimSpace(req.Image)
	if image == "" {
		image = tpl.DefaultImage
	}
	dataDir := strings.TrimSpace(req.DataDir)
	if dataDir == "" {
		dataDir = tpl.DefaultDataDir
	}
	memLimit := strings.TrimSpace(req.MemoryLimit)
	if memLimit == "" && deployMode == "docker" {
		memLimit = tpl.DefaultMemoryLimit
	}

	if deployMode == "docker" {
		if !reContainerName.MatchString(containerName) {
			return nil, errors.New("容器名称仅支持字母、数字、下划线、点和中划线，且须以字母或数字开头（1-64 位）")
		}
		if !reImageRef.MatchString(image) || strings.Contains(image, "..") {
			return nil, errors.New("镜像地址格式非法，禁止包含空格或特殊 shell 字符")
		}
		cleanDir, err := validateDataDir(dataDir)
		if err != nil {
			return nil, err
		}
		dataDir = cleanDir
		if memLimit != "" && !reMemLimit.MatchString(memLimit) {
			return nil, errors.New("内存限制格式非法（示例：512m、1g、2g）")
		}
	}

	cleanParams := make(map[string]string, len(tpl.Fields))
	var secrets []string
	for _, f := range tpl.Fields {
		val := strings.TrimSpace(req.Params[f.Key])
		if val == "" && f.DefaultValue != "" {
			val = f.DefaultValue
		}
		if f.Required && val == "" {
			return nil, fmt.Errorf("参数「%s」不能为空", f.Label)
		}
		if strings.ContainsRune(val, '\x00') || strings.ContainsAny(val, "\r\n") {
			return nil, fmt.Errorf("参数「%s」包含非法换行或控制字符", f.Label)
		}
		if f.Type == "password" && val != "" {
			minLen := 6
			if tpl.ID == "minio" && f.Key == "rootPassword" {
				minLen = 8
			}
			if len(val) < minLen {
				return nil, fmt.Errorf("「%s」长度至少为 %d 位", f.Label, minLen)
			}
			secrets = append(secrets, val)
		} else if (f.Key == "database" || f.Key == "username" || f.Key == "rootUser") && val != "" {
			if !reSimpleIdent.MatchString(val) {
				return nil, fmt.Errorf("「%s」仅支持字母、数字、下划线、点和中划线", f.Label)
			}
		}
		cleanParams[f.Key] = val
	}

	var (
		execScript     string
		previewScript  string
		downloadSource string
	)

	if deployMode == "docker" {
		execScript, previewScript = buildDockerInstallScripts(tpl, containerName, image, port, secondaryPort, dataDir, memLimit, cleanParams)
		downloadSource = "Docker 镜像：" + image
	} else {
		execScript, previewScript, downloadSource = buildHostInstallScripts(tpl, port)
	}

	plan := &InstallPlan{
		Template:       tpl,
		DeployMode:     deployMode,
		ContainerName:  containerName,
		Image:          image,
		Port:           port,
		SecondaryPort:  secondaryPort,
		DataDir:        dataDir,
		MemoryLimit:    memLimit,
		Params:         cleanParams,
		DownloadSource: downloadSource,
		ExecScript:     execScript,
		PreviewScript:  previewScript,
		SecretsToMask:  secrets,
		ExpectedPhrase: "INSTALL " + tpl.ID,
	}
	plan.PlanHash = computePlanHash(plan)
	return plan, nil
}

func computePlanHash(p *InstallPlan) string {
	hashObj := struct {
		AppID         string            `json:"appId"`
		DeployMode    string            `json:"deployMode"`
		ContainerName string            `json:"containerName"`
		Image         string            `json:"image"`
		Port          int               `json:"port"`
		SecondaryPort int               `json:"secondaryPort"`
		DataDir       string            `json:"dataDir"`
		MemoryLimit   string            `json:"memoryLimit"`
		Params        map[string]string `json:"params"`
	}{
		AppID:         p.Template.ID,
		DeployMode:    p.DeployMode,
		ContainerName: p.ContainerName,
		Image:         p.Image,
		Port:          p.Port,
		SecondaryPort: p.SecondaryPort,
		DataDir:       p.DataDir,
		MemoryLimit:   p.MemoryLimit,
		Params:        p.Params,
	}
	b, _ := json.Marshal(hashObj)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}

func buildDockerInstallScripts(tpl AppTemplate, containerName, image string, port, secondaryPort int, dataDir, memLimit string, params map[string]string) (string, string) {
	render := func(maskSecrets bool) string {
		valFor := func(key string, isSecret bool) string {
			v := params[key]
			if maskSecrets && isSecret && v != "" {
				return "******"
			}
			return v
		}

		var lines []string
		lines = append(lines, "set -euo pipefail")
		lines = append(lines, "echo '[1/4] 检查目标目录并准备持久化空间...'")
		lines = append(lines, fmt.Sprintf("mkdir -p %s", shellQuote(dataDir)))

		var runArgs []string
		runArgs = append(runArgs, "docker run -d", "--restart=unless-stopped")
		runArgs = append(runArgs, "--name "+shellQuote(containerName))
		if memLimit != "" {
			runArgs = append(runArgs, "--memory "+shellQuote(memLimit))
		}

		switch tpl.ID {
		case "jenkins":
			lines = append(lines, fmt.Sprintf("chown -R 1000:1000 %s || true", shellQuote(dataDir)))
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:8080", port),
				"-p "+fmt.Sprintf("%d:50000", secondaryPort),
				"-v "+shellQuote(dataDir+":/var/jenkins_home"),
			)
		case "mysql":
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:3306", port),
				"-v "+shellQuote(dataDir+":/var/lib/mysql"),
				"-e "+shellQuote("MYSQL_ROOT_PASSWORD="+valFor("rootPassword", true)),
			)
			if db := valFor("database", false); db != "" {
				runArgs = append(runArgs, "-e "+shellQuote("MYSQL_DATABASE="+db))
			}
		case "postgresql":
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:5432", port),
				"-v "+shellQuote(dataDir+":/var/lib/postgresql/data"),
				"-e "+shellQuote("POSTGRES_USER="+valFor("username", false)),
				"-e "+shellQuote("POSTGRES_PASSWORD="+valFor("password", true)),
			)
			if db := valFor("database", false); db != "" {
				runArgs = append(runArgs, "-e "+shellQuote("POSTGRES_DB="+db))
			}
		case "redis":
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:6379", port),
				"-v "+shellQuote(dataDir+":/data"),
			)
		case "nginx":
			lines = append(lines, fmt.Sprintf("mkdir -p %s/html %s/conf.d", shellQuote(dataDir), shellQuote(dataDir)))
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:80", port),
				"-v "+shellQuote(dataDir+"/html:/usr/share/nginx/html"),
				"-v "+shellQuote(dataDir+"/conf.d:/etc/nginx/conf.d"),
			)
		case "minio":
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:9000", port),
				"-p "+fmt.Sprintf("%d:9001", secondaryPort),
				"-v "+shellQuote(dataDir+":/data"),
				"-e "+shellQuote("MINIO_ROOT_USER="+valFor("rootUser", false)),
				"-e "+shellQuote("MINIO_ROOT_PASSWORD="+valFor("rootPassword", true)),
			)
		case "rabbitmq":
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:5672", port),
				"-p "+fmt.Sprintf("%d:15672", secondaryPort),
				"-v "+shellQuote(dataDir+":/var/lib/rabbitmq"),
				"-e "+shellQuote("RABBITMQ_DEFAULT_USER="+valFor("username", false)),
				"-e "+shellQuote("RABBITMQ_DEFAULT_PASS="+valFor("password", true)),
			)
		case "nacos":
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:8848", port),
				"-p "+fmt.Sprintf("%d:9848", secondaryPort),
				"-v "+shellQuote(dataDir+":/home/nacos/logs"),
				"-e MODE=standalone",
			)
		}

		runArgs = append(runArgs, shellQuote(image))

		switch tpl.ID {
		case "mysql":
			runArgs = append(runArgs, "--character-set-server=utf8mb4", "--collation-server=utf8mb4_unicode_ci")
		case "redis":
			runArgs = append(runArgs, "redis-server", "--appendonly", "yes")
			if pw := valFor("password", true); pw != "" {
				runArgs = append(runArgs, "--requirepass", shellQuote(pw))
			}
		case "minio":
			runArgs = append(runArgs, "server", "/data", "--console-address", ":9001")
		}

		lines = append(lines, fmt.Sprintf("echo '[2/4] 拉取镜像: %s ...'", image))
		lines = append(lines, "docker pull "+shellQuote(image))
		lines = append(lines, fmt.Sprintf("echo '[3/4] 启动容器: %s ...'", containerName))
		lines = append(lines, strings.Join(runArgs, " \\\n  "))
		lines = append(lines, "echo '[4/4] 校验容器运行状态...'")
		lines = append(lines, "sleep 2")
		lines = append(lines, fmt.Sprintf("docker ps --filter name=^/%s$ --format 'table {{.ID}}\t{{.Names}}\t{{.Status}}\t{{.Ports}}'", containerName))
		if tpl.ID == "jenkins" {
			lines = append(lines, "echo '=== 提示: Jenkins 正在初始化，约 20~60 秒后可点击「读取初始管理员密码」 ==='")
		}
		lines = append(lines, "echo 'INSTALL_COMPLETE_OK'")
		return strings.Join(lines, "\n")
	}
	return render(false), render(true)
}

func buildHostInstallScripts(tpl AppTemplate, port int) (string, string, string) {
	switch tpl.ID {
	case "jenkins":
		script := fmt.Sprintf(`set -euo pipefail
echo '[1/4] 识别系统包管理器与环境...'
if command -v apt-get >/dev/null 2>&1; then
  export DEBIAN_FRONTEND=noninteractive
  echo '[2/4] 安装 OpenJDK 17 与 Jenkins LTS 官方软件源...'
  apt-get update -y
  apt-get install -y ca-certificates curl fontconfig openjdk-17-jre gnupg
  mkdir -p /etc/apt/keyrings
  curl -fsSL https://pkg.jenkins.io/debian-stable/jenkins.io-2023.key -o /etc/apt/keyrings/jenkins-keyring.asc
  echo "deb [signed-by=/etc/apt/keyrings/jenkins-keyring.asc] https://pkg.jenkins.io/debian-stable binary/" > /etc/apt/sources.list.d/jenkins.list
  apt-get update -y
  apt-get install -y jenkins
elif command -v dnf >/dev/null 2>&1 || command -v yum >/dev/null 2>&1; then
  PM=yum
  command -v dnf >/dev/null 2>&1 && PM=dnf
  echo "[2/4] 使用 $PM 安装 OpenJDK 17 与 Jenkins LTS 官方软件源..."
  $PM install -y ca-certificates curl fontconfig java-17-openjdk || $PM install -y ca-certificates curl fontconfig java-11-openjdk
  curl -fsSL https://pkg.jenkins.io/redhat-stable/jenkins.repo -o /etc/yum.repos.d/jenkins.repo
  rpm --import https://pkg.jenkins.io/redhat-stable/jenkins.io-2023.key
  $PM install -y jenkins
else
  echo '错误: 未检测到 apt-get / dnf / yum 包管理器，推荐使用 Docker 模式安装。' >&2
  exit 1
fi
echo '[3/4] 配置监听端口 (%d) 并启动 Jenkins systemd 服务...'
if command -v systemctl >/dev/null 2>&1; then
  mkdir -p /etc/systemd/system/jenkins.service.d
  printf '[Service]\nEnvironment="JENKINS_PORT=%d"\n' > /etc/systemd/system/jenkins.service.d/override.conf
  systemctl daemon-reload
  systemctl enable --now jenkins
  sleep 3
  systemctl is-active jenkins
else
  echo '警告: 当前系统无 systemctl，请手动启动 jenkins 服务。'
fi
echo '[4/4] 校验完成'
echo 'INSTALL_COMPLETE_OK'`, port, port)
		return script, script, "官方 Jenkins LTS 软件源 (pkg.jenkins.io)"
	case "nginx":
		script := fmt.Sprintf(`set -euo pipefail
echo '[1/3] 识别系统包管理器并安装 Nginx...'
if command -v apt-get >/dev/null 2>&1; then
  export DEBIAN_FRONTEND=noninteractive
  apt-get update -y
  apt-get install -y nginx
elif command -v dnf >/dev/null 2>&1; then
  dnf install -y nginx
elif command -v yum >/dev/null 2>&1; then
  yum install -y epel-release || true
  yum install -y nginx
else
  echo '错误: 未检测到 apt-get / dnf / yum 包管理器。' >&2
  exit 1
fi
echo '[2/3] 启用并启动 Nginx 服务...'
if command -v systemctl >/dev/null 2>&1; then
  systemctl enable --now nginx
  systemctl is-active nginx
else
  nginx
fi
echo '[3/3] 校验 Nginx 版本（默认端口 80，如需切换端口 %d 请在配置中调整）'
nginx -v 2>&1 || true
echo 'INSTALL_COMPLETE_OK'`, port)
		return script, script, "系统官方包管理器软件源 (apt/dnf/yum)"
	default:
		msg := "echo '不支持该应用的宿主机原生安装模式' >&2; exit 1"
		return msg, msg, "不支持"
	}
}
