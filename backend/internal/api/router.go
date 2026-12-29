package api

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"monitor-server/internal/appstore"
	"monitor-server/internal/audit"
	"monitor-server/internal/backup"
	"monitor-server/internal/collector"
	"monitor-server/internal/config"
	"monitor-server/internal/detector"
	"monitor-server/internal/docker"
	"monitor-server/internal/jenkins"
	"monitor-server/internal/localfs"
	"monitor-server/internal/sshpool"
	"monitor-server/internal/storage"
	"monitor-server/internal/terminal"
	"monitor-server/internal/transfer"
	"monitor-server/internal/updater"
)

type ServerApp struct {
	Mode      string // "bridge", "server", "standalone"
	Config    *config.ConfigManager
	Pool      *sshpool.Pool
	Collector *collector.Collector
	Docker    *docker.DockerManager
	Backup    *backup.BackupManager
	Storage   *storage.AttachmentManager
	Audit     *audit.AuditManager
	Terminal  *terminal.TerminalHandler
	Detector  *detector.Detector
	Updater       *updater.Manager
	LocalFS       *localfs.PreferencesManager
	PickedFiles   *localfs.PickedFileStore
	Transfers     *transfer.Manager
	JenkinsStore  *jenkins.Store
	JenkinsClient *jenkins.Client
	AppStore      *appstore.Manager
}

func NewServerApp(mode string, cfgMgr *config.ConfigManager, updaterMgr *updater.Manager, dataDir ...string) *ServerApp {
	pool := sshpool.NewPool()
	var resolvedDataDir string
	if len(dataDir) > 0 {
		resolvedDataDir = strings.TrimSpace(dataDir[0])
	}
	if resolvedDataDir == "" {
		resolvedDataDir = os.TempDir()
	}
	localPrefs, _ := localfs.NewPreferencesManager(resolvedDataDir)
	auditMgr := audit.NewAuditManager(300)
	transferMgr := transfer.NewManager(resolvedDataDir, transfer.NewSSHFetcher(pool), localPrefs, auditMgr)
	det := detector.NewDetector(pool)
	var vault *config.Vault
	if cfgMgr != nil {
		vault = cfgMgr.Vault()
	}
	jkStore, _ := jenkins.NewStore(filepath.Join(resolvedDataDir, "jenkins_instances.json"), vault)

	return &ServerApp{
		Mode:          mode,
		Config:        cfgMgr,
		Pool:          pool,
		Collector:     collector.NewCollector(pool),
		Docker:        docker.NewDockerManager(pool),
		Backup:        backup.NewBackupManager(pool),
		Storage:       storage.NewAttachmentManager(pool),
		Audit:         auditMgr,
		Terminal:      terminal.NewTerminalHandler(pool),
		Detector:      det,
		Updater:       updaterMgr,
		LocalFS:       localPrefs,
		PickedFiles:   localfs.NewPickedFileStore(),
		Transfers:     transferMgr,
		JenkinsStore:  jkStore,
		JenkinsClient: jenkins.NewClient(),
		AppStore:      appstore.NewManager(pool, det, auditMgr),
	}
}

func (app *ServerApp) isLocalFSAllowed(c *gin.Context) bool {
	if app.LocalFS == nil || (app.Mode != "standalone" && app.Mode != "bridge") {
		return false
	}
	ip := net.ParseIP(strings.TrimSpace(c.ClientIP()))
	return ip != nil && ip.IsLoopback()
}

// CorsMiddleware 允许浏览器跨域访问本地 Bridge 网关 (包含 Chrome Private Network Access PNA 规范支持)
func CorsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Writer.Header().Set("Access-Control-Allow-Origin", "*")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "POST, GET, OPTIONS, PUT, DELETE, UPDATE")
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Origin, Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, Access-Control-Request-Private-Network")
		c.Writer.Header().Set("Access-Control-Allow-Private-Network", "true")
		c.Writer.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Disposition")
		c.Writer.Header().Set("Access-Control-Allow-Credentials", "true")

		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// resolveServer 解析请求对应的服务器配置，统一从本地加密配置管理器读取
func (app *ServerApp) resolveServer(_ *gin.Context, id string) (config.ServerConfig, error) {
	cfg, ok := app.Config.Get(id)
	if !ok {
		return config.ServerConfig{}, fmt.Errorf("服务器 [%s] 不存在", id)
	}
	return cfg, nil
}

func SetupRouter(app *ServerApp) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(CorsMiddleware())

	api := r.Group("/api")
	{
		// 1. 健康检查与探活（供前端检测本地 Bridge 是否已拉起）
		api.GET("/health", func(c *gin.Context) {
			resp := gin.H{
				"status":  "ok",
				"mode":    app.Mode,
				"version": "1.0.0",
				"time":    time.Now().Format("2006-01-02 15:04:05"),
			}
			if app.Updater != nil {
				info := app.Updater.GetInfo()
				resp["version"] = info.Version
				resp["frontendVersion"] = info.FrontendVersion
				resp["os"] = info.OS
				resp["arch"] = info.Arch
				resp["platform"] = info.Platform
				resp["hasWebOverride"] = info.HasWebOverride
				resp["updateSupported"] = info.UpdateSupported
			}
			c.JSON(http.StatusOK, resp)
		})

		// 1.5 双轨热更新与版本检查
		updateGroup := api.Group("/update")
		{
			updateGroup.GET("/info", func(c *gin.Context) {
				if app.Updater == nil {
					c.JSON(http.StatusServiceUnavailable, gin.H{"error": "热更新模块未启用"})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": app.Updater.GetInfo()})
			})

			updateGroup.GET("/check", func(c *gin.Context) {
				if app.Updater == nil {
					c.JSON(http.StatusServiceUnavailable, gin.H{"error": "热更新模块未启用"})
					return
				}
				res, err := app.Updater.CheckUpdate(c.Request.Context())
				if err != nil {
					c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": res})
			})

			updateGroup.POST("/apply", func(c *gin.Context) {
				if app.Updater == nil {
					c.JSON(http.StatusServiceUnavailable, gin.H{"error": "热更新模块未启用"})
					return
				}
				var req struct {
					Target string `json:"target"` // "all" | "frontend" | "core"
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				switch req.Target {
				case "all":
					res, err := app.Updater.ApplyFullUpdate(c.Request.Context())
					if err != nil {
						c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
						return
					}
					c.JSON(http.StatusOK, gin.H{"data": res})
				case "frontend":
					res, err := app.Updater.ApplyFrontendUpdate(c.Request.Context())
					if err != nil {
						c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
						return
					}
					c.JSON(http.StatusOK, gin.H{"data": res})
				case "core":
					res, err := app.Updater.ApplyCoreUpdate(c.Request.Context())
					if err != nil {
						c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
						return
					}
					c.JSON(http.StatusOK, gin.H{"data": res})
				default:
					c.JSON(http.StatusBadRequest, gin.H{"error": "无效的更新目标，仅支持 all、frontend 或 core"})
				}
			})

			updateGroup.POST("/rollback-frontend", func(c *gin.Context) {
				if app.Updater == nil {
					c.JSON(http.StatusServiceUnavailable, gin.H{"error": "热更新模块未启用"})
					return
				}
				if err := app.Updater.RollbackFrontend(); err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "已回退至出厂内置前端"})
			})
		}

		// 1.6 低占用事件驱动运行时状态与内存/连接即时释放
		systemGroup := api.Group("/system")
		{
			systemGroup.GET("/runtime-stats", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{"data": buildRuntimeStatsSnapshot(app)})
			})

			systemGroup.POST("/low-power/trim", func(c *gin.Context) {
				releasedConns := 0
				if app.Pool != nil {
					releasedConns = app.Pool.ReleaseIdle()
					app.Pool.ClearCache()
				}
				runtime.GC()
				debug.FreeOSMemory()
				stats := buildRuntimeStatsSnapshot(app)
				stats["releasedConnections"] = releasedConns
				c.JSON(http.StatusOK, gin.H{"data": stats})
			})
		}

		// 2. 服务器列表与配置（恒定返回脱敏结构，禁止下发密码与私钥明文）
		api.GET("/servers", func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"data": app.Config.GetAll(true)})
		})

		api.GET("/servers/:id", func(c *gin.Context) {
			id := c.Param("id")
			cfg, ok := app.Config.Get(id)
			if !ok {
				c.JSON(http.StatusNotFound, gin.H{"error": "服务器不存在"})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": cfg.ToSafe()})
		})

		api.POST("/servers", func(c *gin.Context) {
			var s config.ServerConfig
			if err := c.ShouldBindJSON(&s); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			if err := app.Config.Upsert(s); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"message": "保存成功"})
		})

		api.PUT("/servers/reorder", func(c *gin.Context) {
			var req struct {
				OrderedIDs []string `json:"orderedIds"`
			}
			if err := c.ShouldBindJSON(&req); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			start := time.Now()
			ordered, err := app.Config.Reorder(req.OrderedIDs)
			status := "success"
			errStr := ""
			if err != nil {
				status = "failed"
				errStr = err.Error()
			}
			app.Audit.Record("global", "全局主机排序", "reorder_servers", fmt.Sprintf("%d 台主机", len(req.OrderedIDs)), "Web-User", status, time.Since(start), "", errStr)

			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"message": "排序已保存", "data": ordered})
		})

		api.DELETE("/servers/:id", func(c *gin.Context) {
			id := c.Param("id")
			if err := app.Config.Delete(id); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"message": "删除成功"})
		})

		// 测试 SSH 连通性（编辑已有主机时自动沿用本地已加密保存但前端留空的凭据）
		api.POST("/servers/test", func(c *gin.Context) {
			var s config.ServerConfig
			if err := c.ShouldBindJSON(&s); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			if s.ID != "" {
				if saved, ok := app.Config.Get(s.ID); ok {
					mergeMissingServerCredentials(&s, saved)
				}
			}

			duration, err := app.Pool.TestConnection(s)
			if err != nil {
				c.JSON(http.StatusOK, gin.H{
					"success": false,
					"error":   err.Error(),
				})
				return
			}
			c.JSON(http.StatusOK, gin.H{
				"success": true,
				"latency": fmt.Sprintf("%dms", duration.Milliseconds()),
			})
		})

		// 导出、预览解密与批量导入（支持传输口令加密信封及旧版明文格式兼容）
		api.POST("/servers/export", app.handleExportServers)
		api.POST("/servers/import-preview", app.handleImportPreview)
		api.POST("/servers/import", app.handleImportServers)

		// 3. 基础指标采集 (CPU, 内存, 磁盘, 负载)
		api.GET("/servers/:id/metrics", func(c *gin.Context) {
			id := c.Param("id")
			cfg, err := app.resolveServer(c, id)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}

			force := c.Query("force") == "1" || c.Query("force") == "true"
			metrics, err := app.Collector.CollectWithOptions(cfg, force)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": metrics})
		})

		// 中间件与数据库智能雷达嗅探
		api.GET("/servers/:id/middlewares", func(c *gin.Context) {
			id := c.Param("id")
			cfg, err := app.resolveServer(c, id)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}

			force := c.Query("force") == "1" || c.Query("force") == "true"
			list, err := app.Detector.DetectWithOptions(cfg, force)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": list})
		})

		// 服务器监听端口、实时出入站连接与防火墙策略总览
		api.GET("/servers/:id/ports", func(c *gin.Context) {
			id := c.Param("id")
			cfg, err := app.resolveServer(c, id)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}

			force := c.Query("force") == "1" || c.Query("force") == "true"
			report, err := app.Detector.InspectPorts(cfg, force)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": report})
		})

		// 开启或关闭远端主机的系统防火墙服务（启用前自动确保放行当前 SSH 端口）
		api.POST("/servers/:id/ports/firewall/toggle", func(c *gin.Context) {
			id := c.Param("id")
			cfg, err := app.resolveServer(c, id)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}

			var req detector.FirewallToggleRequest
			if err := c.ShouldBindJSON(&req); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数格式非法: " + err.Error()})
				return
			}
			if eng := strings.ToLower(strings.TrimSpace(req.Engine)); eng != "" && eng != "firewalld" && eng != "ufw" {
				c.JSON(http.StatusBadRequest, gin.H{"error": "总开关仅支持 firewalld 或 ufw 引擎"})
				return
			}

			start := time.Now()
			msg, opErr := app.Detector.ToggleFirewall(cfg, req)
			actionName := "disable_firewall"
			if req.Enabled {
				actionName = "enable_firewall"
			}
			status := "success"
			if opErr != nil {
				status = "failed"
			}
			app.Audit.Record(cfg.ID, cfg.Name, actionName, req.Engine, "Web-User", status, time.Since(start), msg, errString(opErr))
			if opErr != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": opErr.Error()})
				return
			}

			report, _ := app.Detector.InspectPorts(cfg, true)
			c.JSON(http.StatusOK, gin.H{
				"message": msg,
				"data":    report,
			})
		})

		// 新增或移除防火墙出入站端口放行/拦截规则
		api.POST("/servers/:id/ports/firewall/rule", func(c *gin.Context) {
			id := c.Param("id")
			cfg, err := app.resolveServer(c, id)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}

			var req detector.FirewallPortRuleRequest
			if err := c.ShouldBindJSON(&req); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数格式非法: " + err.Error()})
				return
			}
			sshPort := cfg.Port
			if sshPort <= 0 {
				sshPort = 22
			}
			if valErr := detector.ValidateFirewallPortRuleRequest(req, sshPort); valErr != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": valErr.Error()})
				return
			}

			start := time.Now()
			msg, opErr := app.Detector.ApplyFirewallPortRule(cfg, req)
			status := "success"
			if opErr != nil {
				status = "failed"
			}
			targetDesc := fmt.Sprintf("%s %s %s/%s (%s)", req.Operation, req.Direction, req.PortSpec, req.Protocol, req.Action)
			app.Audit.Record(cfg.ID, cfg.Name, "firewall_port_rule", targetDesc, "Web-User", status, time.Since(start), msg, errString(opErr))
			if opErr != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": opErr.Error()})
				return
			}

			report, _ := app.Detector.InspectPorts(cfg, true)
			c.JSON(http.StatusOK, gin.H{
				"message": msg,
				"data":    report,
			})
		})

		// Nginx 配置拓扑与文件树
		api.GET("/servers/:id/nginx/configs", func(c *gin.Context) {
			id := c.Param("id")
			cfg, err := app.resolveServer(c, id)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			res, err := app.Detector.GetNginxConfigs(cfg)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": res})
		})

		// Nginx 单个配置文件内容读取
		api.GET("/servers/:id/nginx/config-content", func(c *gin.Context) {
			id := c.Param("id")
			cfg, err := app.resolveServer(c, id)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			path := c.Query("path")
			if path == "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": "path 参数不能为空"})
				return
			}
			res, err := app.Detector.GetNginxConfigContent(cfg, path)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": res})
		})

		// 宿主机服务日志文件列表 (Nginx, MySQL 等)
		api.GET("/servers/:id/service-logs/list", func(c *gin.Context) {
			id := c.Param("id")
			cfg, err := app.resolveServer(c, id)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			serviceType := c.DefaultQuery("type", "nginx")
			list, err := app.Detector.ListServiceLogs(cfg, serviceType)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": list})
		})

		// 宿主机服务日志 WebSocket 实时流式读取 (tail -f)
		api.GET("/servers/:id/service-logs/ws", func(c *gin.Context) {
			id := c.Param("id")
			cfg, err := app.resolveServer(c, id)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			path := c.Query("path")
			if path == "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": "path 参数不能为空"})
				return
			}
			tail, _ := strconv.Atoi(c.DefaultQuery("tail", "200"))
			app.Detector.StreamHostLogs(c, cfg, path, tail)
		})

		// 4. Docker 容器管理
		dockerGroup := api.Group("/servers/:id/docker")
		{
			// 检查 Docker 安装情况
			dockerGroup.GET("/check", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				installed, ver, err := app.Docker.CheckDockerInstalled(cfg)
				c.JSON(http.StatusOK, gin.H{
					"installed": installed,
					"version":   ver,
					"error":     errString(err),
				})
			})

			// 容器列表 (支持无 Docker 主机优雅静默降级)
			dockerGroup.GET("/containers", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				withStats := c.DefaultQuery("stats", "true") == "true"
				force := c.Query("force") == "1" || c.Query("force") == "true"
				list, err := app.Docker.ListContainersWithOptions(cfg, withStats, force)
				if err != nil {
					if errors.Is(err, docker.ErrDockerNotInstalled) {
						c.JSON(http.StatusOK, gin.H{
							"data":      []docker.ContainerInfo{},
							"installed": false,
						})
						return
					}
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{
					"data":      list,
					"installed": true,
				})
			})

			// 启动容器
			dockerGroup.POST("/containers/start", func(c *gin.Context) {
				handleContainerAction(app, c, "start", func(cfg config.ServerConfig, id string) (string, error) {
					return app.Docker.StartContainer(cfg, id)
				})
			})

			// 停止容器
			dockerGroup.POST("/containers/stop", func(c *gin.Context) {
				handleContainerAction(app, c, "stop", func(cfg config.ServerConfig, id string) (string, error) {
					return app.Docker.StopContainer(cfg, id)
				})
			})

			// 重启容器
			dockerGroup.POST("/containers/restart", func(c *gin.Context) {
				handleContainerAction(app, c, "restart", func(cfg config.ServerConfig, id string) (string, error) {
					return app.Docker.RestartContainer(cfg, id)
				})
			})

			// 删除容器
			dockerGroup.POST("/containers/remove", func(c *gin.Context) {
				var req struct {
					ContainerID string `json:"containerId"`
					Force       bool   `json:"force"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				out, err := app.Docker.RemoveContainer(cfg, req.ContainerID, req.Force)
				status := "success"
				errStr := ""
				if err != nil {
					status = "failed"
					errStr = err.Error()
				}
				app.Audit.Record(cfg.ID, cfg.Name, "remove_container", req.ContainerID, "Web-User", status, time.Since(start), out, errStr)

				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "删除容器成功", "output": out})
			})

			// 容器日志 (静态快照)
			dockerGroup.GET("/containers/:cid/logs", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cid := c.Param("cid")
				tail, _ := strconv.Atoi(c.DefaultQuery("tail", "200"))
				logs, err := app.Docker.GetContainerLogs(cfg, cid, tail)
				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": logs})
			})

			// 容器日志 (WebSocket 实时流式传输)
			dockerGroup.GET("/containers/:cid/logs/ws", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cid := c.Param("cid")
				tail, _ := strconv.Atoi(c.DefaultQuery("tail", "200"))
				app.Docker.StreamLogs(c, cfg, cid, tail)
			})

			// 容器宿主机关联日志文件探测与写入诊断
			dockerGroup.GET("/containers/:cid/host-logs", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				report, err := app.Docker.DiscoverContainerHostLogs(cfg, c.Param("cid"))
				if err != nil {
					if errors.Is(err, docker.ErrDockerNotInstalled) {
						c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
						return
					}
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": report})
			})

			// 容器关联宿主机或容器内部日志文件 WebSocket 实时追踪
			dockerGroup.GET("/containers/:cid/host-logs/ws", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				sourceType := c.DefaultQuery("sourceType", docker.LogSourceHostMount)
				targetPath := c.Query("path")
				if strings.TrimSpace(targetPath) == "" {
					c.JSON(http.StatusBadRequest, gin.H{"error": "path 参数不能为空"})
					return
				}
				tail, _ := strconv.Atoi(c.DefaultQuery("tail", "200"))
				app.Docker.StreamContainerHostLogWS(c, cfg, c.Param("cid"), sourceType, targetPath, tail)
			})

			// 下载容器标准输出日志 (docker logs 流式直出，支持 tail / since / gzip)
			dockerGroup.GET("/containers/:cid/logs/download", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cid := c.Param("cid")
				tail, _ := strconv.Atoi(c.DefaultQuery("tail", "0"))
				since := c.Query("since")
				useGzip := c.Query("gzip") == "1" || c.Query("gzip") == "true"
				fileName := strings.TrimSpace(c.Query("fileName"))
				if fileName == "" {
					fileName = docker.DefaultContainerLogFileName(cid, "", useGzip)
				}

				start := time.Now()
				written, err := app.Docker.StreamDockerLogsToWriter(c.Request.Context(), cfg, cid, tail, since, useGzip, c.Writer, func() {
					docker.WriteDownloadHeaders(c, fileName, useGzip)
				})
				if err != nil {
					app.Audit.Record(cfg.ID, cfg.Name, "download_container_logs", cid, "Web-User", "failed", time.Since(start), "", err.Error())
					if !c.Writer.Written() {
						c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					}
					return
				}
				app.Audit.Record(cfg.ID, cfg.Name, "download_container_logs", cid, "Web-User", "success", time.Since(start), fmt.Sprintf("%d bytes", written), "")
			})

			// 本地桌面/中继模式：将容器标准输出日志直接原子保存到本机磁盘
			dockerGroup.POST("/containers/:cid/logs/download-local", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) {
					c.JSON(http.StatusForbidden, gin.H{"error": "仅本地桌面/本地中继环回模式支持直接写入本机磁盘"})
					return
				}
				var req struct {
					Tail     int    `json:"tail"`
					Since    string `json:"since"`
					Gzip     bool   `json:"gzip"`
					FileName string `json:"fileName"`
					SavePath string `json:"savePath"`
					SaveDir  string `json:"saveDir"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cid := c.Param("cid")
				fileName := strings.TrimSpace(req.FileName)
				if fileName == "" {
					fileName = docker.DefaultContainerLogFileName(cid, "", req.Gzip)
				}

				start := time.Now()
				saved, saveErr := localfs.AtomicSave(localfs.SaveOptions{
					SavePath: req.SavePath,
					SaveDir:  req.SaveDir,
					FileName: fileName,
				}, func(w io.Writer) (int64, error) {
					return app.Docker.StreamDockerLogsToWriter(c.Request.Context(), cfg, cid, req.Tail, req.Since, req.Gzip, w, nil)
				})
				if saveErr != nil {
					app.Audit.Record(cfg.ID, cfg.Name, "download_container_logs", cid, "Local-User", "failed", time.Since(start), "", saveErr.Error())
					c.JSON(http.StatusBadRequest, gin.H{"error": saveErr.Error()})
					return
				}
				if strings.TrimSpace(req.SavePath) != "" && saved.Dir != "" {
					app.LocalFS.SetLastDownloadDir(saved.Dir)
				}
				app.Audit.Record(cfg.ID, cfg.Name, "download_container_logs", cid, "Local-User", "success", time.Since(start), fmt.Sprintf("%d bytes -> %s", saved.Size, saved.SavedPath), "")
				c.JSON(http.StatusOK, gin.H{"data": saved})
			})

			// 下载容器关联的宿主机文件或容器内文件 (支持末尾行数截取与 gzip 压缩)
			dockerGroup.GET("/containers/:cid/host-logs/download", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cid := c.Param("cid")
				sourceType := c.DefaultQuery("sourceType", docker.LogSourceHostMount)
				targetPath := c.Query("path")
				if strings.TrimSpace(targetPath) == "" {
					c.JSON(http.StatusBadRequest, gin.H{"error": "path 参数不能为空"})
					return
				}
				tail, _ := strconv.Atoi(c.DefaultQuery("tail", "0"))
				useGzip := c.Query("gzip") == "1" || c.Query("gzip") == "true"
				fileName := strings.TrimSpace(c.Query("fileName"))
				if fileName == "" {
					fileName = docker.DefaultContainerLogFileName(cid, path.Base(targetPath), useGzip)
				}

				start := time.Now()
				written, _, _, err := app.Docker.StreamContainerHostLogToWriter(c.Request.Context(), cfg, cid, sourceType, targetPath, tail, useGzip, c.Writer, func() {
					docker.WriteDownloadHeaders(c, fileName, useGzip)
				})
				if err != nil {
					app.Audit.Record(cfg.ID, cfg.Name, "download_container_host_log", targetPath, "Web-User", "failed", time.Since(start), "", err.Error())
					if !c.Writer.Written() {
						c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					}
					return
				}
				app.Audit.Record(cfg.ID, cfg.Name, "download_container_host_log", targetPath, "Web-User", "success", time.Since(start), fmt.Sprintf("%d bytes", written), "")
			})

			// 本地桌面/中继模式：将容器关联宿主机或容器内日志文件直接原子保存到本机磁盘
			dockerGroup.POST("/containers/:cid/host-logs/download-local", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) {
					c.JSON(http.StatusForbidden, gin.H{"error": "仅本地桌面/本地中继环回模式支持直接写入本机磁盘"})
					return
				}
				var req struct {
					SourceType string `json:"sourceType"`
					Path       string `json:"path"`
					Tail       int    `json:"tail"`
					Gzip       bool   `json:"gzip"`
					FileName   string `json:"fileName"`
					SavePath   string `json:"savePath"`
					SaveDir    string `json:"saveDir"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				if strings.TrimSpace(req.Path) == "" {
					c.JSON(http.StatusBadRequest, gin.H{"error": "path 参数不能为空"})
					return
				}
				if strings.TrimSpace(req.SourceType) == "" {
					req.SourceType = docker.LogSourceHostMount
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cid := c.Param("cid")
				fileName := strings.TrimSpace(req.FileName)
				if fileName == "" {
					fileName = docker.DefaultContainerLogFileName(cid, path.Base(req.Path), req.Gzip)
				}

				start := time.Now()
				saved, saveErr := localfs.AtomicSave(localfs.SaveOptions{
					SavePath: req.SavePath,
					SaveDir:  req.SaveDir,
					FileName: fileName,
				}, func(w io.Writer) (int64, error) {
					written, _, _, streamErr := app.Docker.StreamContainerHostLogToWriter(c.Request.Context(), cfg, cid, req.SourceType, req.Path, req.Tail, req.Gzip, w, nil)
					return written, streamErr
				})
				if saveErr != nil {
					app.Audit.Record(cfg.ID, cfg.Name, "download_container_host_log", req.Path, "Local-User", "failed", time.Since(start), "", saveErr.Error())
					c.JSON(http.StatusBadRequest, gin.H{"error": saveErr.Error()})
					return
				}
				if strings.TrimSpace(req.SavePath) != "" && saved.Dir != "" {
					app.LocalFS.SetLastDownloadDir(saved.Dir)
				}
				app.Audit.Record(cfg.ID, cfg.Name, "download_container_host_log", req.Path, "Local-User", "success", time.Since(start), fmt.Sprintf("%d bytes -> %s", saved.Size, saved.SavedPath), "")
				c.JSON(http.StatusOK, gin.H{"data": saved})
			})

			// 镜像列表
			dockerGroup.GET("/images", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				force := c.Query("force") == "1" || c.Query("force") == "true"
				list, err := app.Docker.ListImagesWithOptions(cfg, force)
				if err != nil {
					if errors.Is(err, docker.ErrDockerNotInstalled) {
						c.JSON(http.StatusOK, gin.H{
							"data":      []docker.ImageInfo{},
							"installed": false,
						})
						return
					}
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{
					"data":      list,
					"installed": true,
				})
			})

			// 删除镜像
			dockerGroup.POST("/images/remove", func(c *gin.Context) {
				var req struct {
					ImageID string `json:"imageId"`
					Force   bool   `json:"force"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				out, err := app.Docker.RemoveImage(cfg, req.ImageID, req.Force)
				status := "success"
				errStr := ""
				if err != nil {
					status = "failed"
					errStr = err.Error()
				}
				app.Audit.Record(cfg.ID, cfg.Name, "remove_image", req.ImageID, "Web-User", status, time.Since(start), out, errStr)

				if err != nil {
					if errors.Is(err, docker.ErrImageInUse) {
						c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
						return
					}
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "删除镜像成功", "output": out})
			})

			// 容器历史镜像回滚预览
			dockerGroup.POST("/containers/rollback-preview", func(c *gin.Context) {
				var req struct {
					ContainerID string `json:"containerId"`
					TargetImage string `json:"targetImage"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				preview, err := app.Docker.PreviewRollback(cfg, req.ContainerID, req.TargetImage)
				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": preview})
			})

			// 容器安全回滚执行
			dockerGroup.POST("/containers/rollback", func(c *gin.Context) {
				var req struct {
					ContainerID string `json:"containerId"`
					TargetImage string `json:"targetImage"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				res, err := app.Docker.RollbackContainer(cfg, req.ContainerID, req.TargetImage)
				status := "success"
				errStr := ""
				out := ""
				targetLabel := fmt.Sprintf("%s -> %s", req.ContainerID, req.TargetImage)
				if res != nil {
					out = res.Output
					targetLabel = fmt.Sprintf("%s -> %s", res.ContainerName, res.TargetImage)
				}
				if err != nil {
					status = "failed"
					errStr = err.Error()
				}
				app.Audit.Record(cfg.ID, cfg.Name, "rollback_container", targetLabel, "Web-User", status, time.Since(start), out, errStr)

				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "容器已安全还原至指定镜像", "data": res})
			})

			// 清理镜像
			dockerGroup.POST("/images/prune", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				start := time.Now()
				out, err := app.Docker.PruneImages(cfg)
				status := "success"
				errStr := ""
				if err != nil {
					status = "failed"
					errStr = err.Error()
				}
				app.Audit.Record(cfg.ID, cfg.Name, "prune_images", "all", "Web-User", status, time.Since(start), out, errStr)

				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "清理镜像成功", "output": out})
			})

			// 一键智能清理旧镜像预览（保留一周内及上一次构建可还原镜像）
			dockerGroup.POST("/images/smart-prune-preview", func(c *gin.Context) {
				var req docker.SmartPruneOptions
				if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				plan, err := app.Docker.PreviewSmartPruneImages(cfg, req)
				if err != nil {
					if errors.Is(err, docker.ErrInvalidSmartPruneOption) {
						c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
						return
					}
					if errors.Is(err, docker.ErrDockerNotInstalled) {
						c.JSON(http.StatusBadRequest, gin.H{"error": "当前服务器未安装或未运行 Docker"})
						return
					}
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": plan})
			})

			// 一键智能清理旧镜像执行（保留一周内及上一次构建可还原镜像）
			dockerGroup.POST("/images/smart-prune", func(c *gin.Context) {
				var req docker.SmartPruneOptions
				if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				res, err := app.Docker.ExecuteSmartPruneImages(cfg, req)
				status := "success"
				errStr := ""
				auditOut := ""
				targetSummary := "保留7天+可还原镜像"
				if err != nil {
					status = "failed"
					errStr = err.Error()
				} else if res != nil {
					days := 7
					if res.Plan != nil && res.Plan.RetentionDays > 0 {
						days = res.Plan.RetentionDays
					}
					auditOut = res.Output
					reclaimText := res.EstimatedReclaimable
					reclaimPrefix := "预计释放"
					if res.HasActualReclaimed {
						reclaimText = res.ActualReclaimed
						reclaimPrefix = "实测释放"
					}
					if res.BuildCachePruned {
						targetSummary = fmt.Sprintf("保留%d天+可还原镜像 (镜像 %d/%d + BuildCache %s, %s %s)",
							days, res.DeletedCount, res.Attempted, res.BuildCacheReclaimed, reclaimPrefix, reclaimText)
					} else {
						targetSummary = fmt.Sprintf("保留%d天+可还原镜像 (清理 %d/%d 个, %s %s)",
							days, res.DeletedCount, res.Attempted, reclaimPrefix, reclaimText)
					}
					if res.FailedCount > 0 && res.DeletedCount == 0 && !res.BuildCachePruned {
						status = "failed"
						errStr = fmt.Sprintf("%d 个镜像清理失败", res.FailedCount)
					} else if res.FailedCount > 0 {
						errStr = fmt.Sprintf("部分失败: %d 个镜像未能清理", res.FailedCount)
					}
					if res.BuildCacheError != "" {
						if errStr != "" {
							errStr += "; "
						}
						errStr += "Build Cache 清理失败: " + res.BuildCacheError
						if res.DeletedCount == 0 && res.Attempted == 0 {
							status = "failed"
						}
					}
				}
				app.Audit.Record(cfg.ID, cfg.Name, "smart_prune_images", targetSummary, "Web-User", status, time.Since(start), auditOut, errStr)

				if err != nil {
					if errors.Is(err, docker.ErrInvalidSmartPruneOption) {
						c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
						return
					}
					if errors.Is(err, docker.ErrDockerNotInstalled) {
						c.JSON(http.StatusBadRequest, gin.H{"error": "当前服务器未安装或未运行 Docker"})
						return
					}
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}

				mountSuffix := ""
				if res.DockerStorageAfter != nil && res.DockerStorageAfter.MountPoint != "" {
					mountSuffix = fmt.Sprintf("（Docker 分区 %s）", res.DockerStorageAfter.MountPoint)
				} else if res.Plan != nil && res.Plan.DockerStorage != nil && res.Plan.DockerStorage.MountPoint != "" {
					mountSuffix = fmt.Sprintf("（Docker 分区 %s）", res.Plan.DockerStorage.MountPoint)
				}

				reclaimLabel := fmt.Sprintf("预计释放 %s", res.EstimatedReclaimable)
				if res.HasActualReclaimed {
					reclaimLabel = fmt.Sprintf("实测释放 %s", res.ActualReclaimed)
				}

				msg := "没有需要清理的历史未使用镜像"
				if res.Attempted > 0 || res.BuildCachePruned || res.BuildCacheError != "" {
					var parts []string
					if res.Attempted > 0 {
						if res.FailedCount > 0 {
							parts = append(parts, fmt.Sprintf("已清理 %d 个旧镜像（%d 个未能删除）", res.DeletedCount, res.FailedCount))
						} else {
							parts = append(parts, fmt.Sprintf("已清理 %d 个旧镜像", res.DeletedCount))
						}
					}
					if res.BuildCachePruned {
						parts = append(parts, fmt.Sprintf("构建缓存释放 %s", res.BuildCacheReclaimed))
					} else if res.BuildCacheError != "" {
						parts = append(parts, "构建缓存清理失败")
					}
					msg = fmt.Sprintf("%s，%s%s", strings.Join(parts, "，"), reclaimLabel, mountSuffix)
				}
				c.JSON(http.StatusOK, gin.H{"message": msg, "data": res})
			})

			// 镜像导出备份
			dockerGroup.POST("/images/save", func(c *gin.Context) {
				var req struct {
					ImageTag   string `json:"imageTag"`
					TargetPath string `json:"targetPath"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				out, err := app.Docker.SaveImageBackup(cfg, req.ImageTag, req.TargetPath)
				status := "success"
				errStr := ""
				if err != nil {
					status = "failed"
					errStr = err.Error()
				}
				app.Audit.Record(cfg.ID, cfg.Name, "save_image", req.ImageTag, "Web-User", status, time.Since(start), out, errStr)

				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "镜像备份导出成功", "output": out})
			})

			// 容器全量配置详情 (docker inspect)
			dockerGroup.GET("/containers/:cid/inspect", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				detail, err := app.Docker.InspectContainerDetail(cfg, c.Param("cid"))
				if err != nil {
					if errors.Is(err, docker.ErrDockerNotInstalled) {
						c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
						return
					}
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": detail})
			})

			// 容器内部交互式终端 (docker exec -it WebSocket)
			dockerGroup.GET("/containers/:cid/exec/ws", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cid := c.Param("cid")
				shell := c.DefaultQuery("shell", "auto")
				app.Docker.StreamContainerExec(c, cfg, cid, shell)
			})

			// 批量容器操作 (start | stop | restart)
			dockerGroup.POST("/containers/batch", func(c *gin.Context) {
				var req struct {
					ContainerIDs []string `json:"containerIds"`
					Action       string   `json:"action"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				res, err := app.Docker.BatchOperateContainers(cfg, req.ContainerIDs, req.Action)
				status := "success"
				errStr := ""
				outSummary := ""
				if err != nil {
					status = "failed"
					errStr = err.Error()
				} else if res != nil {
					outSummary = fmt.Sprintf("action=%s total=%d succeeded=%d failed=%d", res.Action, res.Total, res.Succeeded, res.Failed)
					if res.Failed > 0 {
						status = "partial"
					}
				}
				app.Audit.Record(cfg.ID, cfg.Name, "batch_containers", fmt.Sprintf("%s (%d)", req.Action, len(req.ContainerIDs)), "Web-User", status, time.Since(start), outSummary, errStr)

				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "批量容器操作执行完毕", "data": res})
			})

			// 可视化部署/新建容器 (docker run)
			dockerGroup.POST("/containers/create", func(c *gin.Context) {
				var req docker.CreateContainerRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				res, err := app.Docker.CreateContainer(cfg, req)
				status := "success"
				errStr := ""
				out := ""
				if res != nil {
					out = res.Output
				}
				if err != nil {
					status = "failed"
					errStr = err.Error()
				}
				target := req.Image
				if req.Name != "" {
					target = fmt.Sprintf("%s (%s)", req.Name, req.Image)
				}
				app.Audit.Record(cfg.ID, cfg.Name, "create_container", target, "Web-User", status, time.Since(start), out, errStr)

				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "容器已成功创建并启动", "data": res})
			})

			// 从远程仓库拉取镜像 (docker pull)
			dockerGroup.POST("/images/pull", func(c *gin.Context) {
				var req struct {
					Image string `json:"image"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				out, err := app.Docker.PullImage(cfg, req.Image)
				status := "success"
				errStr := ""
				if err != nil {
					status = "failed"
					errStr = err.Error()
				}
				app.Audit.Record(cfg.ID, cfg.Name, "pull_image", req.Image, "Web-User", status, time.Since(start), out, errStr)

				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error(), "output": out})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "镜像拉取成功", "output": out})
			})

			// Compose 编排栈列表
			dockerGroup.GET("/compose", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				list, err := app.Docker.ListComposeStacks(cfg)
				if err != nil {
					if errors.Is(err, docker.ErrDockerNotInstalled) {
						c.JSON(http.StatusOK, gin.H{"data": []docker.ComposeStackInfo{}, "installed": false})
						return
					}
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": list, "installed": true})
			})

			// Compose 编排栈级操作
			dockerGroup.POST("/compose/action", func(c *gin.Context) {
				var req struct {
					Project string `json:"project"`
					Action  string `json:"action"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				out, err := app.Docker.OperateComposeStack(cfg, req.Project, req.Action)
				status := "success"
				errStr := ""
				if err != nil {
					status = "failed"
					errStr = err.Error()
				}
				app.Audit.Record(cfg.ID, cfg.Name, "compose_action", fmt.Sprintf("%s:%s", req.Project, req.Action), "Web-User", status, time.Since(start), out, errStr)

				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": fmt.Sprintf("Compose 项目 [%s] 操作成功", req.Project), "output": out})
			})

			// 数据卷管理列表
			dockerGroup.GET("/volumes", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				list, err := app.Docker.ListVolumes(cfg)
				if err != nil {
					if errors.Is(err, docker.ErrDockerNotInstalled) {
						c.JSON(http.StatusOK, gin.H{"data": []docker.VolumeInfo{}, "installed": false})
						return
					}
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": list, "installed": true})
			})

			// 删除数据卷
			dockerGroup.POST("/volumes/remove", func(c *gin.Context) {
				var req struct {
					Name string `json:"name"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				out, err := app.Docker.RemoveVolume(cfg, req.Name)
				status := "success"
				errStr := ""
				if err != nil {
					status = "failed"
					errStr = err.Error()
				}
				app.Audit.Record(cfg.ID, cfg.Name, "remove_volume", req.Name, "Web-User", status, time.Since(start), out, errStr)

				if err != nil {
					if errors.Is(err, docker.ErrVolumeInUse) {
						c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
						return
					}
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "数据卷已安全删除", "output": out})
			})

			// 清理未使用数据卷
			dockerGroup.POST("/volumes/prune", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				out, err := app.Docker.PruneVolumes(cfg)
				status := "success"
				errStr := ""
				if err != nil {
					status = "failed"
					errStr = err.Error()
				}
				app.Audit.Record(cfg.ID, cfg.Name, "prune_volumes", "unused", "Web-User", status, time.Since(start), out, errStr)

				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "未使用数据卷清理完成", "output": out})
			})

			// 网络管理列表
			dockerGroup.GET("/networks", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				list, err := app.Docker.ListNetworks(cfg)
				if err != nil {
					if errors.Is(err, docker.ErrDockerNotInstalled) {
						c.JSON(http.StatusOK, gin.H{"data": []docker.NetworkInfo{}, "installed": false})
						return
					}
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": list, "installed": true})
			})

			// 创建自定义网络
			dockerGroup.POST("/networks/create", func(c *gin.Context) {
				var req docker.CreateNetworkRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				out, err := app.Docker.CreateNetwork(cfg, req)
				status := "success"
				errStr := ""
				if err != nil {
					status = "failed"
					errStr = err.Error()
				}
				app.Audit.Record(cfg.ID, cfg.Name, "create_network", req.Name, "Web-User", status, time.Since(start), out, errStr)

				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "Docker 网络创建成功", "output": out})
			})

			// 删除自定义网络
			dockerGroup.POST("/networks/remove", func(c *gin.Context) {
				var req struct {
					NetworkID string `json:"networkId"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				out, err := app.Docker.RemoveNetwork(cfg, req.NetworkID)
				status := "success"
				errStr := ""
				if err != nil {
					status = "failed"
					errStr = err.Error()
				}
				app.Audit.Record(cfg.ID, cfg.Name, "remove_network", req.NetworkID, "Web-User", status, time.Since(start), out, errStr)

				if err != nil {
					if errors.Is(err, docker.ErrNetworkInUse) || errors.Is(err, docker.ErrSystemNetwork) {
						c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
						return
					}
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "Docker 网络已安全删除", "output": out})
			})
		}

		// 5. 备份文件扫描与管理
		backupGroup := api.Group("/servers/:id/backups")
		{
			backupGroup.GET("", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				var paths []string
				if p := c.Query("paths"); p != "" {
					paths = parseCommaList(p)
				}
				report, err := app.Backup.ScanBackups(cfg, paths)
				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": report})
			})

			backupGroup.POST("/execute", func(c *gin.Context) {
				var req struct {
					Command string `json:"command"`
				}
				_ = c.ShouldBindJSON(&req)
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				out, err := app.Backup.ExecuteBackupTask(cfg, req.Command)
				status := "success"
				errStr := ""
				if err != nil {
					status = "failed"
					errStr = err.Error()
				}
				app.Audit.Record(cfg.ID, cfg.Name, "backup_task", req.Command, "Web-User", status, time.Since(start), out, errStr)

				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "备份任务执行完毕", "output": out})
			})
		}

		// 5.5 附件存储目录配置、容量监控、检索与下载
		attachGroup := api.Group("/servers/:id/attachments")
		{
			attachGroup.PUT("/paths", func(c *gin.Context) {
				var req struct {
					AttachmentPaths []config.AttachmentPath `json:"attachmentPaths"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				id := c.Param("id")
				safe, err := app.Config.UpdateAttachmentPaths(id, req.AttachmentPaths)
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				app.Audit.Record(safe.ID, safe.Name, "update_attachment_paths", fmt.Sprintf("%d directories", len(safe.AttachmentPaths)), "Web-User", "success", 0, "", "")
				c.JSON(http.StatusOK, gin.H{"message": "附件存储目录已更新", "data": safe})
			})

			attachGroup.GET("/overview", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				limit, _ := strconv.Atoi(c.DefaultQuery("limit", "30"))
				report, err := app.Storage.GetOverview(cfg, limit)
				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": report})
			})

			attachGroup.GET("/browse", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				rootPath := c.Query("root")
				subPath := c.Query("subpath")
				query := c.Query("q")
				limit, _ := strconv.Atoi(c.DefaultQuery("limit", "200"))

				res, err := app.Storage.BrowseOrSearch(cfg, rootPath, subPath, query, limit)
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": res})
			})

			attachGroup.GET("/download", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				rootPath := c.Query("root")
				targetPath := c.Query("path")
				inline := c.Query("inline") == "1" || c.Query("inline") == "true"

				start := time.Now()
				cleanTarget, written, err := app.Storage.StreamDownload(cfg, rootPath, targetPath, inline, c)
				if err != nil {
					app.Audit.Record(cfg.ID, cfg.Name, "download_attachment", targetPath, "Web-User", "failed", time.Since(start), "", err.Error())
					if !c.Writer.Written() {
						c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					}
					return
				}
				app.Audit.Record(cfg.ID, cfg.Name, "download_attachment", cleanTarget, "Web-User", "success", time.Since(start), fmt.Sprintf("%d bytes", written), "")
			})

			attachGroup.POST("/download-local", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) {
					c.JSON(http.StatusForbidden, gin.H{"error": "仅本地桌面/本地中继环回模式支持直接写入本机磁盘"})
					return
				}
				var req struct {
					Root     string `json:"root"`
					Path     string `json:"path"`
					SavePath string `json:"savePath"`
					SaveDir  string `json:"saveDir"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				var saved localfs.SaveResult
				cleanTarget, written, err := app.Storage.StreamAttachmentToConsumer(cfg, req.Root, req.Path, func(fileName string, _ int64, src io.Reader) (int64, error) {
					res, saveErr := localfs.AtomicSave(localfs.SaveOptions{
						SavePath: req.SavePath,
						SaveDir:  req.SaveDir,
						FileName: fileName,
					}, func(w io.Writer) (int64, error) {
						return io.Copy(w, src)
					})
					if saveErr != nil {
						return 0, saveErr
					}
					saved = res
					return res.Size, nil
				})
				if err != nil {
					app.Audit.Record(cfg.ID, cfg.Name, "download_attachment", req.Path, "Local-User", "failed", time.Since(start), "", err.Error())
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				if strings.TrimSpace(req.SavePath) != "" && saved.Dir != "" {
					app.LocalFS.SetLastDownloadDir(saved.Dir)
				}
				app.Audit.Record(cfg.ID, cfg.Name, "download_attachment", cleanTarget, "Local-User", "success", time.Since(start), fmt.Sprintf("%d bytes -> %s", written, saved.SavedPath), "")
				c.JSON(http.StatusOK, gin.H{"data": saved})
			})

			attachGroup.POST("/download-dir", func(c *gin.Context) {
				var req struct {
					Root string `json:"root"`
					Path string `json:"path"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				cleanTarget, written, err := app.Storage.StreamAttachmentDirDownload(cfg, req.Root, req.Path, c)
				if err != nil {
					app.Audit.Record(cfg.ID, cfg.Name, "download_attachment", req.Path, "Web-User", "failed", time.Since(start), "", err.Error())
					if !c.Writer.Written() {
						c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					}
					return
				}
				app.Audit.Record(cfg.ID, cfg.Name, "download_attachment", cleanTarget, "Web-User", "success", time.Since(start), fmt.Sprintf("%d bytes (zip)", written), "")
			})

			attachGroup.POST("/download-dir-local", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) {
					c.JSON(http.StatusForbidden, gin.H{"error": "仅本地桌面/本地中继环回模式支持直接写入本机磁盘"})
					return
				}
				var req struct {
					Root     string `json:"root"`
					Path     string `json:"path"`
					SavePath string `json:"savePath"`
					SaveDir  string `json:"saveDir"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				var saved localfs.SaveResult
				cleanTarget, written, err := app.Storage.StreamAttachmentDirToZip(cfg, req.Root, req.Path, func(archiveName string, writeZip func(dst io.Writer) (int64, error)) (int64, error) {
					res, saveErr := localfs.AtomicSave(localfs.SaveOptions{
						SavePath: req.SavePath,
						SaveDir:  req.SaveDir,
						FileName: archiveName,
					}, writeZip)
					if saveErr != nil {
						return 0, saveErr
					}
					saved = res
					return res.Size, nil
				})
				if err != nil {
					app.Audit.Record(cfg.ID, cfg.Name, "download_attachment", req.Path, "Local-User", "failed", time.Since(start), "", err.Error())
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				if strings.TrimSpace(req.SavePath) != "" && saved.Dir != "" {
					app.LocalFS.SetLastDownloadDir(saved.Dir)
				}
				app.Audit.Record(cfg.ID, cfg.Name, "download_attachment", cleanTarget, "Local-User", "success", time.Since(start), fmt.Sprintf("%d bytes (zip) -> %s", written, saved.SavedPath), "")
				c.JSON(http.StatusOK, gin.H{"data": saved})
			})
		}

		// 5.6 服务器目录读取、上传下载与双重确认删除（文件管理）
		filesGroup := api.Group("/servers/:id/files")
		{
			filesGroup.GET("/list", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				dirPath := c.DefaultQuery("path", "/")
				showHidden := c.Query("showHidden") == "1" || c.Query("showHidden") == "true"
				limit, _ := strconv.Atoi(c.DefaultQuery("limit", "500"))

				res, err := app.Storage.ListDirectory(cfg, dirPath, showHidden, limit)
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": res})
			})

			filesGroup.GET("/search", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				dirPath := c.DefaultQuery("path", "/")
				query := strings.TrimSpace(c.Query("query"))
				recursive := c.Query("recursive") == "1" || c.Query("recursive") == "true"
				showHidden := c.Query("showHidden") == "1" || c.Query("showHidden") == "true"
				maxDepth, _ := strconv.Atoi(c.DefaultQuery("maxDepth", "5"))
				limit, _ := strconv.Atoi(c.DefaultQuery("limit", "300"))

				res, err := app.Storage.SearchDirectoryFiles(cfg, dirPath, query, recursive, showHidden, maxDepth, limit)
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": res})
			})

			filesGroup.GET("/download", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				targetPath := c.Query("path")
				inline := c.Query("inline") == "1" || c.Query("inline") == "true"

				start := time.Now()
				cleanTarget, written, err := app.Storage.StreamFileDownload(cfg, targetPath, inline, c)
				if err != nil {
					app.Audit.Record(cfg.ID, cfg.Name, "download_file", targetPath, "Web-User", "failed", time.Since(start), "", err.Error())
					if !c.Writer.Written() {
						c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					}
					return
				}
				app.Audit.Record(cfg.ID, cfg.Name, "download_file", cleanTarget, "Web-User", "success", time.Since(start), fmt.Sprintf("%d bytes", written), "")
			})

			filesGroup.POST("/download-local", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) {
					c.JSON(http.StatusForbidden, gin.H{"error": "仅本地桌面/本地中继环回模式支持直接写入本机磁盘"})
					return
				}
				var req struct {
					Path     string `json:"path"`
					SavePath string `json:"savePath"`
					SaveDir  string `json:"saveDir"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				var saved localfs.SaveResult
				cleanTarget, written, err := app.Storage.StreamFileToConsumer(cfg, req.Path, func(fileName string, _ int64, src io.Reader) (int64, error) {
					res, saveErr := localfs.AtomicSave(localfs.SaveOptions{
						SavePath: req.SavePath,
						SaveDir:  req.SaveDir,
						FileName: fileName,
					}, func(w io.Writer) (int64, error) {
						return io.Copy(w, src)
					})
					if saveErr != nil {
						return 0, saveErr
					}
					saved = res
					return res.Size, nil
				})
				if err != nil {
					app.Audit.Record(cfg.ID, cfg.Name, "download_file", req.Path, "Local-User", "failed", time.Since(start), "", err.Error())
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				if strings.TrimSpace(req.SavePath) != "" && saved.Dir != "" {
					app.LocalFS.SetLastDownloadDir(saved.Dir)
				}
				app.Audit.Record(cfg.ID, cfg.Name, "download_file", cleanTarget, "Local-User", "success", time.Since(start), fmt.Sprintf("%d bytes -> %s", written, saved.SavedPath), "")
				c.JSON(http.StatusOK, gin.H{"data": saved})
			})

			filesGroup.POST("/upload", func(c *gin.Context) {
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				destDir := c.PostForm("dir")
				overwrite := c.PostForm("overwrite") == "1" || c.PostForm("overwrite") == "true"
				fileHeader, err := c.FormFile("file")
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("读取上传文件失败: %v", err)})
					return
				}
				src, err := fileHeader.Open()
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				defer src.Close()
				if c.Request.MultipartForm != nil {
					defer func() { _ = c.Request.MultipartForm.RemoveAll() }()
				}

				start := time.Now()
				finalPath, written, err := app.Storage.UploadFile(cfg, destDir, fileHeader.Filename, overwrite, src)
				status := "success"
				errStr := ""
				target := fmt.Sprintf("%s/%s", destDir, fileHeader.Filename)
				if finalPath != "" {
					target = finalPath
				}
				if err != nil {
					status = "failed"
					errStr = err.Error()
				}
				app.Audit.Record(cfg.ID, cfg.Name, "upload_file", target, "Web-User", status, time.Since(start), fmt.Sprintf("%d bytes", written), errStr)

				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "文件上传成功", "path": finalPath, "size": written})
			})

			filesGroup.POST("/upload-picked", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) {
					c.JSON(http.StatusForbidden, gin.H{"error": "当前模式不支持通过本机选择凭据上传文件"})
					return
				}
				var req struct {
					Token     string `json:"token"`
					Dir       string `json:"dir"`
					Overwrite bool   `json:"overwrite"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				localPath, fileName, ok := app.PickedFiles.Resolve(strings.TrimSpace(req.Token))
				if !ok {
					c.JSON(http.StatusBadRequest, gin.H{"error": "文件选择凭据已失效，请重新选择本地文件"})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				info, err := os.Stat(localPath)
				if err != nil || info.IsDir() || !info.Mode().IsRegular() {
					app.PickedFiles.Release(req.Token)
					c.JSON(http.StatusBadRequest, gin.H{"error": "本地文件已不存在或不是常规文件"})
					return
				}
				f, err := os.Open(localPath)
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("读取本地文件失败: %v", err)})
					return
				}
				defer f.Close()

				start := time.Now()
				finalPath, written, err := app.Storage.UploadFile(cfg, req.Dir, fileName, req.Overwrite, f)
				status := "success"
				errStr := ""
				target := fmt.Sprintf("%s/%s", req.Dir, fileName)
				if finalPath != "" {
					target = finalPath
				}
				if err != nil {
					status = "failed"
					errStr = err.Error()
				}
				app.Audit.Record(cfg.ID, cfg.Name, "upload_file", target, "Local-User", status, time.Since(start), fmt.Sprintf("%d bytes", written), errStr)
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				app.PickedFiles.Release(req.Token)
				c.JSON(http.StatusOK, gin.H{"message": "文件上传成功", "path": finalPath, "size": written})
			})

			filesGroup.POST("/mkdir", func(c *gin.Context) {
				var req struct {
					Dir  string `json:"dir"`
					Name string `json:"name"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				target, err := app.Storage.CreateDirectory(cfg, req.Dir, req.Name)
				status := "success"
				errStr := ""
				if err != nil {
					status = "failed"
					errStr = err.Error()
				}
				app.Audit.Record(cfg.ID, cfg.Name, "create_dir", req.Dir+"/"+req.Name, "Web-User", status, time.Since(start), target, errStr)

				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "目录创建成功", "path": target})
			})

			filesGroup.POST("/delete", func(c *gin.Context) {
				var req struct {
					Path        string `json:"path"`
					ConfirmName string `json:"confirmName"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				cleanTarget, err := app.Storage.DeletePath(cfg, req.Path, req.ConfirmName)
				status := "success"
				errStr := ""
				if err != nil {
					status = "failed"
					errStr = err.Error()
				}
				app.Audit.Record(cfg.ID, cfg.Name, "delete_file", req.Path, "Web-User", status, time.Since(start), cleanTarget, errStr)

				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "目标已安全删除", "path": cleanTarget})
			})

			filesGroup.POST("/batch-delete", func(c *gin.Context) {
				var req struct {
					BaseDir      string   `json:"baseDir"`
					Names        []string `json:"names"`
					ConfirmToken string   `json:"confirmToken"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				res, err := app.Storage.BatchDeletePaths(cfg, req.BaseDir, req.Names, req.ConfirmToken)
				status := "success"
				errStr := ""
				summary := fmt.Sprintf("requested=%d", len(req.Names))
				if res != nil {
					summary = fmt.Sprintf("deleted=%d missing=%d failed=%d", len(res.Deleted), len(res.Missing), len(res.Failed))
				}
				if err != nil {
					status = "failed"
					errStr = err.Error()
				} else if res != nil && len(res.Failed) > 0 {
					status = "partial"
					errStr = fmt.Sprintf("%s: %s", res.Failed[0].Name, res.Failed[0].Reason)
				}
				app.Audit.Record(cfg.ID, cfg.Name, "batch_delete_files", req.BaseDir, "Web-User", status, time.Since(start), summary, errStr)

				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "批量删除已执行", "data": res})
			})

			filesGroup.POST("/rename", func(c *gin.Context) {
				var req struct {
					Path    string `json:"path"`
					NewName string `json:"newName"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				newPath, err := app.Storage.RenamePath(cfg, req.Path, req.NewName)
				status := "success"
				errStr := ""
				if err != nil {
					status = "failed"
					errStr = err.Error()
				}
				app.Audit.Record(cfg.ID, cfg.Name, "rename_file", req.Path, "Web-User", status, time.Since(start), newPath, errStr)

				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "重命名成功", "path": newPath})
			})

			filesGroup.POST("/chmod", func(c *gin.Context) {
				var req struct {
					Path      string `json:"path"`
					Mode      string `json:"mode"`
					Owner     string `json:"owner"`
					Recursive bool   `json:"recursive"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				err = app.Storage.UpdatePermissions(cfg, req.Path, req.Mode, req.Owner, req.Recursive)
				status := "success"
				errStr := ""
				if err != nil {
					status = "failed"
					errStr = err.Error()
				}
				summary := fmt.Sprintf("mode=%s owner=%s recursive=%v", req.Mode, req.Owner, req.Recursive)
				app.Audit.Record(cfg.ID, cfg.Name, "chmod_file", req.Path, "Web-User", status, time.Since(start), summary, errStr)

				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "权限设置已应用"})
			})

			filesGroup.POST("/batch-download", func(c *gin.Context) {
				var req struct {
					BaseDir string   `json:"baseDir"`
					Names   []string `json:"names"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				written, err := app.Storage.StreamBatchDownload(cfg, req.BaseDir, req.Names, c)
				if err != nil {
					app.Audit.Record(cfg.ID, cfg.Name, "batch_download_files", req.BaseDir, "Web-User", "failed", time.Since(start), fmt.Sprintf("%d items", len(req.Names)), err.Error())
					if !c.Writer.Written() {
						c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					}
					return
				}
				app.Audit.Record(cfg.ID, cfg.Name, "batch_download_files", req.BaseDir, "Web-User", "success", time.Since(start), fmt.Sprintf("%d items (%d bytes)", len(req.Names), written), "")
			})

			filesGroup.POST("/batch-download-local", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) {
					c.JSON(http.StatusForbidden, gin.H{"error": "仅本地桌面/本地中继环回模式支持直接写入本机磁盘"})
					return
				}
				var req struct {
					BaseDir  string   `json:"baseDir"`
					Names    []string `json:"names"`
					SavePath string   `json:"savePath"`
					SaveDir  string   `json:"saveDir"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, c.Param("id"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}

				start := time.Now()
				var saved localfs.SaveResult
				written, err := app.Storage.StreamBatchToZipConsumer(cfg, req.BaseDir, req.Names, func(archiveName string, writeZip func(dst io.Writer) (int64, error)) (int64, error) {
					res, saveErr := localfs.AtomicSave(localfs.SaveOptions{
						SavePath: req.SavePath,
						SaveDir:  req.SaveDir,
						FileName: archiveName,
					}, writeZip)
					if saveErr != nil {
						return 0, saveErr
					}
					saved = res
					return res.Size, nil
				})
				if err != nil {
					app.Audit.Record(cfg.ID, cfg.Name, "batch_download_files", req.BaseDir, "Local-User", "failed", time.Since(start), fmt.Sprintf("%d items", len(req.Names)), err.Error())
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				if strings.TrimSpace(req.SavePath) != "" && saved.Dir != "" {
					app.LocalFS.SetLastDownloadDir(saved.Dir)
				}
				app.Audit.Record(cfg.ID, cfg.Name, "batch_download_files", req.BaseDir, "Local-User", "success", time.Since(start), fmt.Sprintf("%d items (%d bytes -> %s)", len(req.Names), written, saved.SavedPath), "")
				c.JSON(http.StatusOK, gin.H{"data": saved})
			})
		}

		// 5.8 本机下载目录偏好与原生文件弹窗（仅限本地环回请求）
		localGroup := api.Group("/local")
		{
			localGroup.GET("/preferences", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) {
					c.JSON(http.StatusOK, gin.H{"supported": false})
					return
				}
				c.JSON(http.StatusOK, gin.H{
					"supported": true,
					"data":      app.LocalFS.GetStatus(),
				})
			})

			localGroup.PUT("/preferences", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) {
					c.JSON(http.StatusForbidden, gin.H{"error": "当前模式不支持修改本机下载目录设置"})
					return
				}
				var req struct {
					DownloadDir string `json:"downloadDir"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				status, err := app.LocalFS.SetDownloadDir(req.DownloadDir)
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"supported": true, "data": status})
			})

			localGroup.POST("/pick-save-path", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) {
					c.JSON(http.StatusForbidden, gin.H{"error": "当前模式不支持调起本机保存弹窗"})
					return
				}
				var req struct {
					SuggestedName string `json:"suggestedName"`
					InitialDir    string `json:"initialDir"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				res, err := localfs.PickSavePath(req.SuggestedName, req.InitialDir)
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": res})
			})

			localGroup.POST("/pick-directory", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) {
					c.JSON(http.StatusForbidden, gin.H{"error": "当前模式不支持调起本机文件夹弹窗"})
					return
				}
				var req struct {
					InitialDir string `json:"initialDir"`
					Prompt     string `json:"prompt"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				res, err := localfs.PickDirectory(req.InitialDir, req.Prompt)
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": res})
			})

			localGroup.POST("/pick-files", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) {
					c.JSON(http.StatusForbidden, gin.H{"error": "当前模式不支持调起本机文件选择弹窗"})
					return
				}
				var req struct {
					InitialDir string `json:"initialDir"`
					Prompt     string `json:"prompt"`
					Multiple   bool   `json:"multiple"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				paths, cancelled, err := localfs.PickFiles(req.InitialDir, req.Prompt, req.Multiple)
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				if cancelled || len(paths) == 0 {
					c.JSON(http.StatusOK, gin.H{"data": localfs.PickFilesResult{Cancelled: true, Files: []localfs.PickedFileMeta{}}})
					return
				}
				files := app.PickedFiles.RegisterPaths(paths)
				c.JSON(http.StatusOK, gin.H{"data": localfs.PickFilesResult{Cancelled: len(files) == 0, Files: files}})
			})

			localGroup.POST("/release-picked", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) {
					c.JSON(http.StatusForbidden, gin.H{"error": "当前模式不支持释放本机文件凭据"})
					return
				}
				var req struct {
					Tokens []string `json:"tokens"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				app.PickedFiles.Release(req.Tokens...)
				c.JSON(http.StatusOK, gin.H{"ok": true})
			})

			localGroup.POST("/reveal", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) {
					c.JSON(http.StatusForbidden, gin.H{"error": "当前模式不支持打开本机目录"})
					return
				}
				var req struct {
					Path string `json:"path"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				if err := localfs.RevealPath(req.Path); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "已打开目录"})
			})

			localGroup.POST("/save-content", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) {
					c.JSON(http.StatusForbidden, gin.H{"error": "当前模式不支持写入本机文件"})
					return
				}
				var req struct {
					FileName string `json:"fileName"`
					Content  string `json:"content"`
					SavePath string `json:"savePath"`
					SaveDir  string `json:"saveDir"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				saved, err := localfs.AtomicSave(localfs.SaveOptions{
					SavePath: req.SavePath,
					SaveDir:  req.SaveDir,
					FileName: req.FileName,
				}, func(w io.Writer) (int64, error) {
					n, writeErr := io.WriteString(w, req.Content)
					return int64(n), writeErr
				})
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				if strings.TrimSpace(req.SavePath) != "" && saved.Dir != "" {
					app.LocalFS.SetLastDownloadDir(saved.Dir)
				}
				c.JSON(http.StatusOK, gin.H{"data": saved})
			})
		}

		// 5.85 无状态 Office 文档结构化预览解析（Excel .xlsx/.xls, Word .docx/.doc）
		api.POST("/tools/office-preview", func(c *gin.Context) {
			const maxBody = 16 * 1024 * 1024
			data, err := io.ReadAll(io.LimitReader(c.Request.Body, maxBody+1))
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("读取预览文件内容失败: %v", err)})
				return
			}
			if len(data) > maxBody {
				c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "文档超过 16MB 预览上限，请下载到本地查看"})
				return
			}
			fileName := strings.TrimSpace(c.Query("filename"))
			res, err := storage.ParseOfficePreview(fileName, data)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": res})
		})

		// 5.9 分段断点续传下载任务队列（仅限本地环回请求）
		transferGroup := api.Group("/transfers")
		{
			transferGroup.GET("", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) || app.Transfers == nil {
					c.JSON(http.StatusOK, gin.H{"supported": false, "data": []any{}})
					return
				}
				c.JSON(http.StatusOK, gin.H{
					"supported": true,
					"data":      app.Transfers.List(),
				})
			})

			transferGroup.POST("/start", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) || app.Transfers == nil {
					c.JSON(http.StatusForbidden, gin.H{"error": "仅本地桌面/本地中继环回模式支持分段断点下载"})
					return
				}
				var req transfer.StartRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				cfg, err := app.resolveServer(c, req.ServerID)
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				res, err := app.Transfers.Start(cfg, req)
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": res.Task, "resumed": res.Resumed})
			})

			transferGroup.POST("/:taskId/pause", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) || app.Transfers == nil {
					c.JSON(http.StatusForbidden, gin.H{"error": "当前模式不支持操作本地下载队列"})
					return
				}
				snap, err := app.Transfers.Pause(c.Param("taskId"))
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": snap})
			})

			transferGroup.POST("/:taskId/resume", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) || app.Transfers == nil {
					c.JSON(http.StatusForbidden, gin.H{"error": "当前模式不支持操作本地下载队列"})
					return
				}
				taskID := c.Param("taskId")
				existing, ok := app.Transfers.Get(taskID)
				if !ok {
					c.JSON(http.StatusNotFound, gin.H{"error": "未找到指定的下载任务"})
					return
				}
				cfg, err := app.resolveServer(c, existing.ServerID)
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				snap, err := app.Transfers.Resume(taskID, cfg)
				if err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"data": snap})
			})

			transferGroup.DELETE("/:taskId", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) || app.Transfers == nil {
					c.JSON(http.StatusForbidden, gin.H{"error": "当前模式不支持操作本地下载队列"})
					return
				}
				if err := app.Transfers.Delete(c.Param("taskId")); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"message": "已移除任务"})
			})

			transferGroup.POST("/clear-completed", func(c *gin.Context) {
				if !app.isLocalFSAllowed(c) || app.Transfers == nil {
					c.JSON(http.StatusForbidden, gin.H{"error": "当前模式不支持操作本地下载队列"})
					return
				}
				app.Transfers.ClearCompleted()
				c.JSON(http.StatusOK, gin.H{"message": "已清理已完成记录"})
			})
		}

		// 6. Web SSH 终端 (WebSocket)
		api.GET("/servers/:id/terminal/ws", func(c *gin.Context) {
			cfg, err := app.resolveServer(c, c.Param("id"))
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			app.Terminal.HandleTerminal(c, cfg)
		})

		// 7. 操作审计日志
		api.GET("/audit", func(c *gin.Context) {
			limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
			c.JSON(http.StatusOK, gin.H{"data": app.Audit.List(limit)})
		})

		// 8. Jenkins CI/CD 构建管理与服务器应用商店（强制双重确认安装）
		registerJenkinsAndAppStoreRoutes(api, app)
	}

	return r
}

func handleContainerAction(app *ServerApp, c *gin.Context, actionName string, fn func(config.ServerConfig, string) (string, error)) {
	var req struct {
		ContainerID string `json:"containerId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	cfg, err := app.resolveServer(c, c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	start := time.Now()
	out, err := fn(cfg, req.ContainerID)
	status := "success"
	errStr := ""
	if err != nil {
		status = "failed"
		errStr = err.Error()
	}
	app.Audit.Record(cfg.ID, cfg.Name, actionName, req.ContainerID, "Web-User", status, time.Since(start), out, errStr)

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": fmt.Sprintf("容器操作 [%s] 执行成功", actionName), "output": out})
}

func parseCommaList(s string) []string {
	parts := strings.Split(s, ",")
	var res []string
	for _, item := range parts {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" {
			res = append(res, trimmed)
		}
	}
	return res
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func buildRuntimeStatsSnapshot(app *ServerApp) gin.H {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	var approxFootprint uint64
	if ms.Sys > ms.HeapReleased {
		approxFootprint = ms.Sys - ms.HeapReleased
	} else {
		approxFootprint = ms.HeapInuse + ms.StackInuse
	}

	var poolStats sshpool.PoolStats
	if app != nil && app.Pool != nil {
		poolStats = app.Pool.Stats()
	}

	appVer := "1.0.0"
	if app != nil && app.Updater != nil {
		appVer = app.Updater.GetInfo().Version
	}

	return gin.H{
		"version":            appVer,
		"eventDriven":        true,
		"budgetBytes":        uint64(100 << 20),
		"memoryLimitBytes":   uint64(48 << 20),
		"heapAllocBytes":     ms.HeapAlloc,
		"heapInuseBytes":     ms.HeapInuse,
		"stackInuseBytes":    ms.StackInuse,
		"sysBytes":           ms.Sys,
		"heapReleasedBytes":  ms.HeapReleased,
		"coreFootprintBytes": approxFootprint,
		"numGoroutine":       runtime.NumGoroutine(),
		"numGC":              ms.NumGC,
		"sshPool":            poolStats,
	}
}
