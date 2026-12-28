package appstore

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// AppParamOption 描述下拉选择参数的候选值
type AppParamOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// AppParamField 描述应用安装表单中的可配置字段
type AppParamField struct {
	Key          string           `json:"key"`
	Label        string           `json:"label"`
	Type         string           `json:"type"` // "text" | "password" | "select"
	Required     bool             `json:"required"`
	DefaultValue string           `json:"defaultValue,omitempty"`
	Placeholder  string           `json:"placeholder,omitempty"`
	HelpText     string           `json:"helpText,omitempty"`
	Options      []AppParamOption `json:"options,omitempty"`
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
	NoPort               bool            `json:"noPort,omitempty"`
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
		ID:                   "docker",
		Name:                 "Docker 引擎",
		Category:             "容器引擎",
		Description:          "一键安装 Docker Engine (CE) 与 Compose v2 插件，完成后即可在本面板管理容器并支持将其他应用安装到 Docker 中。",
		IconAbbr:             "DK",
		Version:              "CE + Compose v2",
		DefaultImage:         "",
		DeployModes:          []string{"host"},
		RecommendedMode:      "host",
		NoPort:               true,
		DefaultPort:          0,
		DefaultContainerName: "",
		DefaultDataDir:       "/var/lib/docker",
		MinDiskMB:            2048,
		MinMemMB:             512,
		PortsLabel:           "系统引擎服务（无监听端口）",
		Fields: []AppParamField{
			{
				Key:          "mirrorSource",
				Label:        "安装软件源",
				Type:         "select",
				Required:     true,
				DefaultValue: "aliyun",
				HelpText:     "国内云服务器推荐阿里云或清华大学镜像源，海外主机可选择官方源。",
				Options: []AppParamOption{
					{Label: "阿里云镜像源（推荐）", Value: "aliyun"},
					{Label: "清华大学镜像源", Value: "tsinghua"},
					{Label: "Docker 官方源", Value: "official"},
				},
			},
			{
				Key:         "registryMirrors",
				Label:       "镜像加速地址",
				Type:        "text",
				Required:    false,
				Placeholder: "可选，多个地址用英文逗号分隔（如 https://docker.m.daocloud.io）",
				HelpText:    "安装或修复时将备份并更新 /etc/docker/daemon.json 中的 registry-mirrors。",
			},
		},
		PostInstallHints: []string{
			"安装完成后本软件将自动解锁「Docker 容器管理」「镜像仓库」「Compose 编排栈」「数据卷」与「网络管理」。",
			"若已安装但原服务处于停止状态，可执行本次安装以修复配置并启动 systemd docker 服务。",
		},
	},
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
		ID:                   "gitea",
		Name:                 "Gitea",
		Category:             "CI/CD 与构建",
		Description:          "轻量级自托管 Git 代码托管与协作平台，资源占用极低，内置 Issue、PR 与 CI Actions。",
		IconAbbr:             "GT",
		Version:              "1.22",
		DefaultImage:         "gitea/gitea:1.22",
		DeployModes:          []string{"docker"},
		RecommendedMode:      "docker",
		DefaultPort:          3000,
		SecondaryPort:        2222,
		SecondaryPortLabel:   "Git SSH 端口",
		DefaultContainerName: "gitea",
		DefaultDataDir:       "/opt/monitor-apps/gitea",
		DefaultMemoryLimit:   "512m",
		MinDiskMB:            1024,
		MinMemMB:             256,
		PortsLabel:           "Web 3000 / SSH 2222",
		PostInstallHints: []string{
			"首次访问 http://<主机IP>:<端口> 完成初始化向导，默认使用 SQLite 即可开箱使用。",
		},
	},
	{
		ID:                   "portainer",
		Name:                 "Portainer CE",
		Category:             "容器管理",
		Description:          "轻量可视化 Docker 容器 Web 管理面板，支持容器、镜像、栈与网络图形化维护。",
		IconAbbr:             "PT",
		Version:              "CE LTS",
		DefaultImage:         "portainer/portainer-ce:lts",
		DeployModes:          []string{"docker"},
		RecommendedMode:      "docker",
		DefaultPort:          9443,
		SecondaryPort:        9000,
		SecondaryPortLabel:   "HTTP 端口",
		DefaultContainerName: "portainer",
		DefaultDataDir:       "/opt/monitor-apps/portainer",
		DefaultMemoryLimit:   "256m",
		MinDiskMB:            512,
		MinMemMB:             256,
		PortsLabel:           "HTTPS 9443 / HTTP 9000",
		PostInstallHints: []string{
			"该容器挂载了宿主机 /var/run/docker.sock，请在安装后立即创建强管理员密码并限制公网访问。",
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
		ID:                   "mariadb",
		Name:                 "MariaDB 11",
		Category:             "数据库",
		Description:          "高度兼容 MySQL 协议的开源关系型数据库，默认 utf8mb4 字符集并支持数据持久化。",
		IconAbbr:             "MB",
		Version:              "11",
		DefaultImage:         "mariadb:11",
		DeployModes:          []string{"docker"},
		RecommendedMode:      "docker",
		DefaultPort:          3306,
		DefaultContainerName: "mariadb11",
		DefaultDataDir:       "/opt/monitor-apps/mariadb",
		DefaultMemoryLimit:   "1g",
		MinDiskMB:            2048,
		MinMemMB:             768,
		PortsLabel:           "MariaDB 3306",
		Fields: []AppParamField{
			{Key: "rootPassword", Label: "Root 初始密码", Type: "password", Required: true, Placeholder: "至少 6 位强密码"},
			{Key: "database", Label: "默认数据库名", Type: "text", Required: false, DefaultValue: "app_db", Placeholder: "可选，启动时自动创建"},
		},
		PostInstallHints: []string{"安装完成后建议限制 3306 端口仅对可信内网开放。"},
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
		ID:                   "mongodb",
		Name:                 "MongoDB 7",
		Category:             "数据库",
		Description:          "面向文档的 NoSQL 数据库，内置管理员鉴权与数据目录持久化映射。",
		IconAbbr:             "MG",
		Version:              "7",
		DefaultImage:         "mongo:7",
		DeployModes:          []string{"docker"},
		RecommendedMode:      "docker",
		DefaultPort:          27017,
		DefaultContainerName: "mongodb7",
		DefaultDataDir:       "/opt/monitor-apps/mongodb",
		DefaultMemoryLimit:   "1g",
		MinDiskMB:            2048,
		MinMemMB:             768,
		PortsLabel:           "MongoDB 27017",
		Fields: []AppParamField{
			{Key: "rootUser", Label: "管理员账号", Type: "text", Required: true, DefaultValue: "admin"},
			{Key: "rootPassword", Label: "管理员密码", Type: "password", Required: true, Placeholder: "至少 6 位强密码"},
		},
	},
	{
		ID:                   "clickhouse",
		Name:                 "ClickHouse 24",
		Category:             "数据库",
		Description:          "高性能列式分析型数据库（OLAP），适合日志聚合、实时指标与海量报表查询。",
		IconAbbr:             "CH",
		Version:              "24-alpine",
		DefaultImage:         "clickhouse/clickhouse-server:24-alpine",
		DeployModes:          []string{"docker"},
		RecommendedMode:      "docker",
		DefaultPort:          8123,
		SecondaryPort:        9000,
		SecondaryPortLabel:   "Native TCP 端口",
		DefaultContainerName: "clickhouse",
		DefaultDataDir:       "/opt/monitor-apps/clickhouse",
		DefaultMemoryLimit:   "2g",
		MinDiskMB:            2048,
		MinMemMB:             1024,
		PortsLabel:           "HTTP 8123 / Native 9000",
		Fields: []AppParamField{
			{Key: "username", Label: "管理员账号", Type: "text", Required: true, DefaultValue: "default"},
			{Key: "password", Label: "管理员密码", Type: "password", Required: true, Placeholder: "至少 6 位强密码"},
		},
	},
	{
		ID:                   "redis",
		Name:                 "Redis 7",
		Category:             "键值缓存",
		Description:          "高性能内存键值数据库，默认开启 AOF 持久化策略，支持可选访问密码与双模式部署。",
		IconAbbr:             "RD",
		Version:              "7-alpine",
		DefaultImage:         "redis:7-alpine",
		DeployModes:          []string{"docker", "host"},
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
		ID:                   "memcached",
		Name:                 "Memcached",
		Category:             "键值缓存",
		Description:          "简洁高速的分布式内存对象缓存系统，适合会话与热数据加速。",
		IconAbbr:             "MC",
		Version:              "1.6-alpine",
		DefaultImage:         "memcached:1.6-alpine",
		DeployModes:          []string{"docker"},
		RecommendedMode:      "docker",
		DefaultPort:          11211,
		DefaultContainerName: "memcached",
		DefaultDataDir:       "/opt/monitor-apps/memcached",
		DefaultMemoryLimit:   "256m",
		MinDiskMB:            256,
		MinMemMB:             128,
		PortsLabel:           "Memcached 11211",
		Fields: []AppParamField{
			{Key: "maxMemoryMB", Label: "缓存上限 (MB)", Type: "text", Required: true, DefaultValue: "128", Placeholder: "16~65536"},
		},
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
		ID:                   "caddy",
		Name:                 "Caddy 2",
		Category:             "Web 与网关",
		Description:          "现代化 Web 服务器与反向代理，内置自动 HTTPS 证书申请与简洁 Caddyfile 配置。",
		IconAbbr:             "CD",
		Version:              "2-alpine",
		DefaultImage:         "caddy:2-alpine",
		DeployModes:          []string{"docker"},
		RecommendedMode:      "docker",
		DefaultPort:          80,
		SecondaryPort:        443,
		SecondaryPortLabel:   "HTTPS 端口",
		DefaultContainerName: "caddy",
		DefaultDataDir:       "/opt/monitor-apps/caddy",
		DefaultMemoryLimit:   "256m",
		MinDiskMB:            512,
		MinMemMB:             128,
		PortsLabel:           "HTTP 80 / HTTPS 443",
		PostInstallHints: []string{"默认配置文件已生成在数据目录下的 Caddyfile 中，修改后重启容器即可生效。"},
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
	{
		ID:                   "zookeeper",
		Name:                 "ZooKeeper 3.9",
		Category:             "网关与注册中心",
		Description:          "经典分布式协调、命名与配置同步服务，常用于 Dubbo、Hadoop 与 Kafka 生态。",
		IconAbbr:             "ZK",
		Version:              "3.9",
		DefaultImage:         "zookeeper:3.9",
		DeployModes:          []string{"docker"},
		RecommendedMode:      "docker",
		DefaultPort:          2181,
		DefaultContainerName: "zookeeper",
		DefaultDataDir:       "/opt/monitor-apps/zookeeper",
		DefaultMemoryLimit:   "512m",
		MinDiskMB:            512,
		MinMemMB:             256,
		PortsLabel:           "Client 2181",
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
		ID:                   "kafka",
		Name:                 "Kafka 3.8（KRaft）",
		Category:             "消息队列",
		Description:          "无 ZooKeeper 依赖的单节点 KRaft 模式 Apache Kafka，开箱支持高吞吐事件流处理。",
		IconAbbr:             "KF",
		Version:              "3.8.0 (KRaft)",
		DefaultImage:         "apache/kafka:3.8.0",
		DeployModes:          []string{"docker"},
		RecommendedMode:      "docker",
		DefaultPort:          9092,
		DefaultContainerName: "kafka",
		DefaultDataDir:       "/opt/monitor-apps/kafka",
		DefaultMemoryLimit:   "2g",
		MinDiskMB:            2048,
		MinMemMB:             1024,
		PortsLabel:           "Broker 9092",
		Fields: []AppParamField{
			{
				Key:         "advertisedHost",
				Label:       "对外通告地址",
				Type:        "text",
				Required:    false,
				Placeholder: "服务器 IP 或域名（留空默认 localhost）",
				HelpText:    "供外部客户端连接使用，仅允许字母、数字、点、下划线和中划线。",
			},
		},
	},
	{
		ID:                   "elasticsearch",
		Name:                 "Elasticsearch 8",
		Category:             "搜索引擎",
		Description:          "单节点分布式全文检索与日志分析引擎，支持自定义 JVM 堆内存与可选安全密码。",
		IconAbbr:             "ES",
		Version:              "8.15.3",
		DefaultImage:         "elasticsearch:8.15.3",
		DeployModes:          []string{"docker"},
		RecommendedMode:      "docker",
		DefaultPort:          9200,
		DefaultContainerName: "elasticsearch",
		DefaultDataDir:       "/opt/monitor-apps/elasticsearch",
		DefaultMemoryLimit:   "2g",
		MinDiskMB:            4096,
		MinMemMB:             2048,
		PortsLabel:           "HTTP 9200",
		Fields: []AppParamField{
			{
				Key:          "heapSize",
				Label:        "JVM 堆内存",
				Type:         "select",
				Required:     true,
				DefaultValue: "1g",
				Options: []AppParamOption{
					{Label: "512m（轻量测试）", Value: "512m"},
					{Label: "1g（推荐默认）", Value: "1g"},
					{Label: "2g（中等数据量）", Value: "2g"},
					{Label: "4g（高负载场景）", Value: "4g"},
				},
			},
			{
				Key:         "elasticPassword",
				Label:       "elastic 密码",
				Type:        "password",
				Required:    false,
				Placeholder: "可选，至少 6 位；留空则关闭认证（仅限内网）",
			},
		},
		PostInstallHints: []string{"如遇 vm.max_map_count 过低导致启动失败，请在宿主机配置 vm.max_map_count=262144。"},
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
		ID:                   "prometheus",
		Name:                 "Prometheus",
		Category:             "监控与可观测",
		Description:          "云原生时序指标采集与告警核心系统，启动时自动初始化基础 prometheus.yml 配置。",
		IconAbbr:             "PM",
		Version:              "v2.55.1",
		DefaultImage:         "prom/prometheus:v2.55.1",
		DeployModes:          []string{"docker"},
		RecommendedMode:      "docker",
		DefaultPort:          9090,
		DefaultContainerName: "prometheus",
		DefaultDataDir:       "/opt/monitor-apps/prometheus",
		DefaultMemoryLimit:   "1g",
		MinDiskMB:            2048,
		MinMemMB:             512,
		PortsLabel:           "Web 9090",
	},
	{
		ID:                   "grafana",
		Name:                 "Grafana OSS",
		Category:             "监控与可观测",
		Description:          "开源可观测性仪表盘平台，可无缝对接 Prometheus、MySQL、PostgreSQL 等数据源。",
		IconAbbr:             "GF",
		Version:              "11.3.0",
		DefaultImage:         "grafana/grafana-oss:11.3.0",
		DeployModes:          []string{"docker"},
		RecommendedMode:      "docker",
		DefaultPort:          3000,
		DefaultContainerName: "grafana",
		DefaultDataDir:       "/opt/monitor-apps/grafana",
		DefaultMemoryLimit:   "512m",
		MinDiskMB:            1024,
		MinMemMB:             256,
		PortsLabel:           "Web 3000",
		Fields: []AppParamField{
			{Key: "adminUser", Label: "管理员账号", Type: "text", Required: true, DefaultValue: "admin"},
			{Key: "adminPassword", Label: "管理员密码", Type: "password", Required: true, Placeholder: "至少 6 位管理员密码"},
		},
	},
	{
		ID:                   "uptime-kuma",
		Name:                 "Uptime Kuma",
		Category:             "监控与可观测",
		Description:          "简洁美观的自托管站点与端口可用性拨测面板，支持 HTTP/TCP/Ping 监控与多渠道通知。",
		IconAbbr:             "UK",
		Version:              "1",
		DefaultImage:         "louislam/uptime-kuma:1",
		DeployModes:          []string{"docker"},
		RecommendedMode:      "docker",
		DefaultPort:          3001,
		DefaultContainerName: "uptime-kuma",
		DefaultDataDir:       "/opt/monitor-apps/uptime-kuma",
		DefaultMemoryLimit:   "512m",
		MinDiskMB:            512,
		MinMemMB:             256,
		PortsLabel:           "Web 3001",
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
			clone.Fields = make([]AppParamField, len(tpl.Fields))
			for j, f := range tpl.Fields {
				fc := f
				if len(f.Options) > 0 {
					fc.Options = append([]AppParamOption(nil), f.Options...)
				}
				clone.Fields[j] = fc
			}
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
	reContainerName  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)
	reImageRef       = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/:@-]{1,200}$`)
	reMemLimit       = regexp.MustCompile(`^[1-9][0-9]{0,3}[mMgG]$`)
	reSimpleIdent    = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,64}$`)
	reAdvertisedHost = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,128}$`)
	reRegistryMirror = regexp.MustCompile(`^https?://[a-zA-Z0-9._:/-]+$`)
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

func parseAndValidateRegistryMirrors(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		m := strings.TrimSpace(part)
		if m == "" {
			continue
		}
		if len(m) > 200 || !reRegistryMirror.MatchString(m) || strings.Contains(m, "..") {
			return nil, fmt.Errorf("镜像加速地址格式非法: %q（仅允许 http:// 或 https:// 开头的域名/地址）", m)
		}
		out = append(out, m)
	}
	if len(out) > 10 {
		return nil, errors.New("镜像加速地址最多填写 10 个")
	}
	return out, nil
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

	port := 0
	secondaryPort := 0
	if !tpl.NoPort {
		port = req.Port
		if port == 0 {
			port = tpl.DefaultPort
		}
		if port < 1 || port > 65535 {
			return nil, errors.New("主端口必须在 1 到 65535 之间")
		}
		if port == 22 || (sshPort > 0 && port == sshPort) {
			return nil, fmt.Errorf("主端口 %d 与 SSH 登录端口冲突，请更换其他端口", port)
		}

		secondaryPort = req.SecondaryPort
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
		if f.Type == "select" && val != "" {
			allowed := false
			for _, opt := range f.Options {
				if opt.Value == val {
					allowed = true
					break
				}
			}
			if !allowed {
				return nil, fmt.Errorf("参数「%s」取值非法: %q", f.Label, val)
			}
		} else if f.Type == "password" && val != "" {
			minLen := 6
			if tpl.ID == "minio" && f.Key == "rootPassword" {
				minLen = 8
			}
			if len(val) < minLen {
				return nil, fmt.Errorf("「%s」长度至少为 %d 位", f.Label, minLen)
			}
			secrets = append(secrets, val)
		} else if (f.Key == "database" || f.Key == "username" || f.Key == "rootUser" || f.Key == "adminUser") && val != "" {
			if !reSimpleIdent.MatchString(val) {
				return nil, fmt.Errorf("「%s」仅支持字母、数字、下划线、点和中划线", f.Label)
			}
		} else if f.Key == "registryMirrors" && val != "" {
			mirrors, err := parseAndValidateRegistryMirrors(val)
			if err != nil {
				return nil, err
			}
			val = strings.Join(mirrors, ",")
		} else if f.Key == "advertisedHost" && val != "" {
			if !reAdvertisedHost.MatchString(val) {
				return nil, errors.New("对外通告地址仅支持字母、数字、点、下划线和中划线（1-128 位）")
			}
		} else if f.Key == "maxMemoryMB" && val != "" {
			mb, err := strconv.Atoi(val)
			if err != nil || mb < 16 || mb > 65536 {
				return nil, errors.New("缓存上限必须是 16 到 65536 之间的整数（单位 MB）")
			}
			val = strconv.Itoa(mb)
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
		execScript, previewScript, downloadSource = buildHostInstallScripts(tpl, port, cleanParams)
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
		case "gitea":
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:3000", port),
				"-p "+fmt.Sprintf("%d:22", secondaryPort),
				"-v "+shellQuote(dataDir+":/data"),
			)
		case "portainer":
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:9443", port),
				"-p "+fmt.Sprintf("%d:9000", secondaryPort),
				"-v /var/run/docker.sock:/var/run/docker.sock",
				"-v "+shellQuote(dataDir+":/data"),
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
		case "mariadb":
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:3306", port),
				"-v "+shellQuote(dataDir+":/var/lib/mysql"),
				"-e "+shellQuote("MARIADB_ROOT_PASSWORD="+valFor("rootPassword", true)),
			)
			if db := valFor("database", false); db != "" {
				runArgs = append(runArgs, "-e "+shellQuote("MARIADB_DATABASE="+db))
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
		case "mongodb":
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:27017", port),
				"-v "+shellQuote(dataDir+":/data/db"),
				"-e "+shellQuote("MONGO_INITDB_ROOT_USERNAME="+valFor("rootUser", false)),
				"-e "+shellQuote("MONGO_INITDB_ROOT_PASSWORD="+valFor("rootPassword", true)),
			)
		case "clickhouse":
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:8123", port),
				"-p "+fmt.Sprintf("%d:9000", secondaryPort),
				"-v "+shellQuote(dataDir+":/var/lib/clickhouse"),
				"-e "+shellQuote("CLICKHOUSE_USER="+valFor("username", false)),
				"-e "+shellQuote("CLICKHOUSE_PASSWORD="+valFor("password", true)),
			)
		case "redis":
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:6379", port),
				"-v "+shellQuote(dataDir+":/data"),
			)
		case "memcached":
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:11211", port),
			)
		case "nginx":
			lines = append(lines, fmt.Sprintf("mkdir -p %s/html %s/conf.d", shellQuote(dataDir), shellQuote(dataDir)))
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:80", port),
				"-v "+shellQuote(dataDir+"/html:/usr/share/nginx/html"),
				"-v "+shellQuote(dataDir+"/conf.d:/etc/nginx/conf.d"),
			)
		case "caddy":
			lines = append(lines, fmt.Sprintf("mkdir -p %s/data %s/config", shellQuote(dataDir), shellQuote(dataDir)))
			lines = append(lines, fmt.Sprintf("if [ ! -f %s/Caddyfile ]; then printf ':80 {\\n  respond \"Caddy is running\"\\n}\\n' > %s/Caddyfile; fi", shellQuote(dataDir), shellQuote(dataDir)))
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:80", port),
				"-p "+fmt.Sprintf("%d:443", secondaryPort),
				"-v "+shellQuote(dataDir+"/Caddyfile:/etc/caddy/Caddyfile"),
				"-v "+shellQuote(dataDir+"/data:/data"),
				"-v "+shellQuote(dataDir+"/config:/config"),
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
		case "kafka":
			advHost := valFor("advertisedHost", false)
			if advHost == "" {
				advHost = "localhost"
			}
			lines = append(lines, fmt.Sprintf("chown -R 1000:1000 %s || true", shellQuote(dataDir)))
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:9092", port),
				"-v "+shellQuote(dataDir+":/tmp/kraft-combined-logs"),
				"-e KAFKA_NODE_ID=1",
				"-e KAFKA_PROCESS_ROLES=broker,controller",
				"-e KAFKA_LISTENERS=PLAINTEXT://0.0.0.0:9092,CONTROLLER://0.0.0.0:9093",
				"-e "+shellQuote(fmt.Sprintf("KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://%s:%d", advHost, port)),
				"-e KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER",
				"-e KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT",
				"-e KAFKA_CONTROLLER_QUORUM_VOTERS=1@localhost:9093",
				"-e KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=1",
				"-e KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR=1",
				"-e KAFKA_TRANSACTION_STATE_LOG_MIN_ISR=1",
				"-e KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS=0",
				"-e KAFKA_LOG_DIRS=/tmp/kraft-combined-logs",
			)
		case "nacos":
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:8848", port),
				"-p "+fmt.Sprintf("%d:9848", secondaryPort),
				"-v "+shellQuote(dataDir+":/home/nacos/logs"),
				"-e MODE=standalone",
			)
		case "zookeeper":
			lines = append(lines, fmt.Sprintf("mkdir -p %s/data %s/datalog", shellQuote(dataDir), shellQuote(dataDir)))
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:2181", port),
				"-v "+shellQuote(dataDir+"/data:/data"),
				"-v "+shellQuote(dataDir+"/datalog:/datalog"),
			)
		case "elasticsearch":
			heap := valFor("heapSize", false)
			if heap == "" {
				heap = "1g"
			}
			lines = append(lines, fmt.Sprintf("chown -R 1000:1000 %s || true", shellQuote(dataDir)))
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:9200", port),
				"-v "+shellQuote(dataDir+":/usr/share/elasticsearch/data"),
				"-e discovery.type=single-node",
				"-e "+shellQuote(fmt.Sprintf("ES_JAVA_OPTS=-Xms%s -Xmx%s", heap, heap)),
			)
			if pw := valFor("elasticPassword", true); pw != "" {
				runArgs = append(runArgs,
					"-e "+shellQuote("ELASTIC_PASSWORD="+pw),
					"-e xpack.security.enabled=true",
					"-e xpack.security.http.ssl.enabled=false",
				)
			} else {
				runArgs = append(runArgs, "-e xpack.security.enabled=false")
			}
		case "prometheus":
			lines = append(lines, fmt.Sprintf("mkdir -p %s/data && chown -R 65534:65534 %s/data || true", shellQuote(dataDir), shellQuote(dataDir)))
			lines = append(lines, fmt.Sprintf("if [ ! -f %s/prometheus.yml ]; then printf 'global:\\n  scrape_interval: 15s\\nscrape_configs:\\n  - job_name: prometheus\\n    static_configs:\\n      - targets: [\"localhost:9090\"]\\n' > %s/prometheus.yml; fi", shellQuote(dataDir), shellQuote(dataDir)))
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:9090", port),
				"-v "+shellQuote(dataDir+"/prometheus.yml:/etc/prometheus/prometheus.yml:ro"),
				"-v "+shellQuote(dataDir+"/data:/prometheus"),
			)
		case "grafana":
			lines = append(lines, fmt.Sprintf("chown -R 472:472 %s || true", shellQuote(dataDir)))
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:3000", port),
				"-v "+shellQuote(dataDir+":/var/lib/grafana"),
				"-e "+shellQuote("GF_SECURITY_ADMIN_USER="+valFor("adminUser", false)),
				"-e "+shellQuote("GF_SECURITY_ADMIN_PASSWORD="+valFor("adminPassword", true)),
			)
		case "uptime-kuma":
			runArgs = append(runArgs,
				"-p "+fmt.Sprintf("%d:3001", port),
				"-v "+shellQuote(dataDir+":/app/data"),
			)
		}

		runArgs = append(runArgs, shellQuote(image))

		switch tpl.ID {
		case "mysql", "mariadb":
			runArgs = append(runArgs, "--character-set-server=utf8mb4", "--collation-server=utf8mb4_unicode_ci")
		case "redis":
			runArgs = append(runArgs, "redis-server", "--appendonly", "yes")
			if pw := valFor("password", true); pw != "" {
				runArgs = append(runArgs, "--requirepass", shellQuote(pw))
			}
		case "memcached":
			mb := valFor("maxMemoryMB", false)
			if mb == "" {
				mb = "128"
			}
			runArgs = append(runArgs, "memcached", "-m", mb)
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

func buildDockerHostInstallScript(params map[string]string) (string, string) {
	mirror := params["mirrorSource"]
	if mirror == "" {
		mirror = "aliyun"
	}
	var (
		debBase     string
		rpmRepoBase string
		sourceLabel string
	)
	switch mirror {
	case "tsinghua":
		debBase = "https://mirrors.tuna.tsinghua.edu.cn/docker-ce/linux"
		rpmRepoBase = "https://mirrors.tuna.tsinghua.edu.cn/docker-ce/linux"
		sourceLabel = "清华大学 Docker CE 镜像源 (mirrors.tuna.tsinghua.edu.cn)"
	case "official":
		debBase = "https://download.docker.com/linux"
		rpmRepoBase = "https://download.docker.com/linux"
		sourceLabel = "Docker 官方软件源 (download.docker.com)"
	default:
		mirror = "aliyun"
		debBase = "https://mirrors.aliyun.com/docker-ce/linux"
		rpmRepoBase = "https://mirrors.aliyun.com/docker-ce/linux"
		sourceLabel = "阿里云 Docker CE 镜像源 (mirrors.aliyun.com)"
	}

	var mirrors []string
	if raw := strings.TrimSpace(params["registryMirrors"]); raw != "" {
		for _, p := range strings.Split(raw, ",") {
			if m := strings.TrimSpace(p); m != "" {
				mirrors = append(mirrors, m)
			}
		}
	}
	if len(mirrors) > 0 {
		sourceLabel += fmt.Sprintf(" + %d 个镜像加速地址", len(mirrors))
	}

	var b strings.Builder
	b.WriteString("set -euo pipefail\n")
	b.WriteString("echo '[1/4] 检测系统环境与已有 Docker 状态...'\n")
	b.WriteString("OS_ID=unknown\n")
	b.WriteString("if [ -f /etc/os-release ]; then . /etc/os-release; OS_ID=\"${ID:-unknown}\"; fi\n")
	b.WriteString("if command -v docker >/dev/null 2>&1; then\n")
	b.WriteString("  echo '[2/4] 检测到系统已安装 Docker，跳过重复下载安装，仅应用配置并尝试启动服务...'\n")
	b.WriteString("elif command -v apt-get >/dev/null 2>&1; then\n")
	b.WriteString("  export DEBIAN_FRONTEND=noninteractive\n")
	b.WriteString("  echo '[2/4] 使用 apt-get 安装 Docker CE 与 Compose v2...'\n")
	b.WriteString("  apt-get update -y\n")
	b.WriteString("  apt-get install -y ca-certificates curl gnupg\n")
	b.WriteString("  mkdir -p /etc/apt/keyrings\n")
	b.WriteString("  DISTRO=ubuntu\n")
	b.WriteString("  case \"$OS_ID\" in debian) DISTRO=debian;; ubuntu) DISTRO=ubuntu;; esac\n")
	b.WriteString(fmt.Sprintf("  curl -fsSL %s/\"$DISTRO\"/gpg | gpg --dearmor --yes -o /etc/apt/keyrings/docker.gpg\n", shellQuote(debBase)))
	b.WriteString("  chmod a+r /etc/apt/keyrings/docker.gpg\n")
	b.WriteString("  CODENAME=\"${VERSION_CODENAME:-$(lsb_release -cs 2>/dev/null || echo bookworm)}\"\n")
	b.WriteString(fmt.Sprintf("  echo \"deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.gpg] %s/$DISTRO $CODENAME stable\" > /etc/apt/sources.list.d/docker.list\n", debBase))
	b.WriteString("  apt-get update -y\n")
	b.WriteString("  apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin\n")
	b.WriteString("elif command -v dnf >/dev/null 2>&1 || command -v yum >/dev/null 2>&1; then\n")
	b.WriteString("  PM=yum; command -v dnf >/dev/null 2>&1 && PM=dnf\n")
	b.WriteString("  echo \"[2/4] 使用 $PM 安装 Docker CE 与 Compose v2...\"\n")
	b.WriteString("  $PM install -y yum-utils ca-certificates curl || $PM install -y dnf-plugins-core ca-certificates curl\n")
	b.WriteString("  RPM_DISTRO=centos\n")
	b.WriteString("  case \"$OS_ID\" in fedora) RPM_DISTRO=fedora;; rhel) RPM_DISTRO=rhel;; esac\n")
	b.WriteString(fmt.Sprintf("  REPO_URL=%s/\"$RPM_DISTRO\"/docker-ce.repo\n", shellQuote(rpmRepoBase)))
	b.WriteString("  if command -v yum-config-manager >/dev/null 2>&1; then yum-config-manager --add-repo \"$REPO_URL\"; else curl -fsSL \"$REPO_URL\" -o /etc/yum.repos.d/docker-ce.repo; fi\n")
	b.WriteString("  $PM install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin || $PM install -y docker-ce docker-ce-cli containerd.io\n")
	b.WriteString("else\n")
	b.WriteString("  echo '错误: 未检测到 apt-get / dnf / yum 包管理器，无法自动安装 Docker。' >&2\n")
	b.WriteString("  exit 1\n")
	b.WriteString("fi\n")

	if len(mirrors) > 0 {
		mirrorsJSONBytes, _ := json.Marshal(mirrors)
		mirrorsJSON := string(mirrorsJSONBytes)
		b.WriteString("echo '[3/4] 备份并配置 /etc/docker/daemon.json 镜像加速地址...'\n")
		b.WriteString("mkdir -p /etc/docker\n")
		b.WriteString("if [ -f /etc/docker/daemon.json ]; then cp /etc/docker/daemon.json \"/etc/docker/daemon.json.bak.$(date +%Y%m%d%H%M%S)\"; fi\n")
		b.WriteString(fmt.Sprintf("MIRRORS_JSON=%s\n", shellQuote(mirrorsJSON)))
		b.WriteString(`if command -v python3 >/dev/null 2>&1; then
  MIRRORS_JSON="$MIRRORS_JSON" python3 - <<'PY'
import json, os, pathlib
p = pathlib.Path('/etc/docker/daemon.json')
data = {}
if p.exists() and p.read_text(encoding='utf-8').strip():
    data = json.loads(p.read_text(encoding='utf-8'))
data['registry-mirrors'] = json.loads(os.environ['MIRRORS_JSON'])
p.write_text(json.dumps(data, indent=2, ensure_ascii=False) + '\n', encoding='utf-8')
PY
elif [ ! -s /etc/docker/daemon.json ]; then
  printf '{\n  "registry-mirrors": %s\n}\n' "$MIRRORS_JSON" > /etc/docker/daemon.json
else
  echo '警告: 未检测到 python3 且 /etc/docker/daemon.json 已存在内容，为避免覆盖现有配置已跳过自动合并，请手动添加 registry-mirrors。' >&2
fi
`)
	} else {
		b.WriteString("echo '[3/4] 无需修改镜像加速配置，准备启动 Docker 服务...'\n")
	}

	b.WriteString("if command -v systemctl >/dev/null 2>&1; then\n")
	b.WriteString("  systemctl daemon-reload || true\n")
	b.WriteString("  systemctl enable --now docker\n")
	if len(mirrors) > 0 {
		b.WriteString("  systemctl restart docker\n")
	}
	b.WriteString("  sleep 2\n")
	b.WriteString("  systemctl is-active docker\n")
	b.WriteString("else\n")
	b.WriteString("  echo '警告: 当前系统无 systemctl，请手动启动 dockerd。'\n")
	b.WriteString("fi\n")
	b.WriteString("echo '[4/4] 校验 Docker 与 Compose 版本...'\n")
	b.WriteString("docker --version\n")
	b.WriteString("(docker compose version 2>/dev/null || docker-compose --version 2>/dev/null || echo '未检测到 Compose 插件')\n")
	b.WriteString("echo 'INSTALL_COMPLETE_OK'\n")

	return b.String(), sourceLabel
}

func buildHostInstallScripts(tpl AppTemplate, port int, params map[string]string) (string, string, string) {
	switch tpl.ID {
	case "docker":
		script, src := buildDockerHostInstallScript(params)
		return script, script, src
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
	case "redis":
		render := func(maskSecrets bool) string {
			pw := params["password"]
			if maskSecrets && pw != "" {
				pw = "******"
			}
			var b strings.Builder
			b.WriteString("set -euo pipefail\n")
			b.WriteString("echo '[1/4] 识别系统包管理器并安装 Redis...'\n")
			b.WriteString("SVC=redis-server\n")
			b.WriteString("CONF=/etc/redis/redis.conf\n")
			b.WriteString("if command -v apt-get >/dev/null 2>&1; then\n")
			b.WriteString("  export DEBIAN_FRONTEND=noninteractive\n")
			b.WriteString("  apt-get update -y\n")
			b.WriteString("  apt-get install -y redis-server\n")
			b.WriteString("elif command -v dnf >/dev/null 2>&1; then\n")
			b.WriteString("  dnf install -y redis\n")
			b.WriteString("  SVC=redis; CONF=/etc/redis/redis.conf; [ -f /etc/redis.conf ] && CONF=/etc/redis.conf\n")
			b.WriteString("elif command -v yum >/dev/null 2>&1; then\n")
			b.WriteString("  yum install -y epel-release || true\n")
			b.WriteString("  yum install -y redis\n")
			b.WriteString("  SVC=redis; CONF=/etc/redis/redis.conf; [ -f /etc/redis.conf ] && CONF=/etc/redis.conf\n")
			b.WriteString("else\n")
			b.WriteString("  echo '错误: 未检测到 apt-get / dnf / yum 包管理器。' >&2\n")
			b.WriteString("  exit 1\n")
			b.WriteString("fi\n")
			b.WriteString(fmt.Sprintf("echo '[2/4] 调整监听端口 (%d) 与持久化参数...'\n", port))
			b.WriteString("if [ -f \"$CONF\" ]; then\n")
			b.WriteString("  cp \"$CONF\" \"${CONF}.bak.$(date +%Y%m%d%H%M%S)\"\n")
			b.WriteString(fmt.Sprintf("  sed -i -E 's/^port[[:space:]]+[0-9]+/port %d/' \"$CONF\" || true\n", port))
			b.WriteString("  sed -i -E 's/^appendonly[[:space:]]+no/appendonly yes/' \"$CONF\" || true\n")
			if pw != "" {
				escapedRedisPw := strings.ReplaceAll(strings.ReplaceAll(pw, `\`, `\\`), `'`, `\'`)
				b.WriteString("  sed -i -E '/^[[:space:]]*requirepass[[:space:]]+/d' \"$CONF\" || true\n")
				b.WriteString(fmt.Sprintf("  printf \"\\nrequirepass '%%s'\\n\" %s >> \"$CONF\"\n", shellQuote(escapedRedisPw)))
			}
			b.WriteString("fi\n")
			b.WriteString("echo '[3/4] 启用并启动 Redis 服务...'\n")
			b.WriteString("if command -v systemctl >/dev/null 2>&1; then\n")
			b.WriteString("  systemctl enable --now \"$SVC\"\n")
			b.WriteString("  systemctl restart \"$SVC\"\n")
			b.WriteString("  systemctl is-active \"$SVC\"\n")
			b.WriteString("fi\n")
			b.WriteString("echo '[4/4] 校验 Redis 版本...'\n")
			b.WriteString("redis-server -v 2>&1 || true\n")
			b.WriteString("echo 'INSTALL_COMPLETE_OK'\n")
			return b.String()
		}
		return render(false), render(true), "系统官方包管理器软件源 (apt/dnf/yum)"
	default:
		msg := "echo '不支持该应用的宿主机原生安装模式' >&2; exit 1"
		return msg, msg, "不支持"
	}
}
