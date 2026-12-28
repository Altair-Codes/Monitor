package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"monitor-server/internal/appstore"
	"monitor-server/internal/jenkins"
)

func registerJenkinsAndAppStoreRoutes(api *gin.RouterGroup, app *ServerApp) {
	// ======================== Jenkins CI/CD 管理路由 ========================
	jkGroup := api.Group("/jenkins")
	{
		jkGroup.GET("/instances", func(c *gin.Context) {
			if app.JenkinsStore == nil {
				c.JSON(http.StatusOK, gin.H{"data": []jenkins.SafeJenkinsInstance{}})
				return
			}
			serverID := strings.TrimSpace(c.Query("serverId"))
			if serverID != "" {
				serverHost := ""
				if app.Config != nil {
					if cfg, ok := app.Config.Get(serverID); ok {
						serverHost = cfg.Host
					}
				}
				c.JSON(http.StatusOK, gin.H{"data": app.JenkinsStore.ListSafeForServer(serverID, serverHost)})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": app.JenkinsStore.ListSafe()})
		})

		jkGroup.POST("/instances", func(c *gin.Context) {
			if app.JenkinsStore == nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Jenkins 配置存储未初始化"})
				return
			}
			var req jenkins.JenkinsInstance
			if err := c.ShouldBindJSON(&req); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			saved, err := app.JenkinsStore.Upsert(req)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": saved, "message": "Jenkins 实例配置已安全加密保存"})
		})

		jkGroup.DELETE("/instances/:jid", func(c *gin.Context) {
			if app.JenkinsStore == nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Jenkins 配置存储未初始化"})
				return
			}
			if err := app.JenkinsStore.Delete(c.Param("jid")); err != nil {
				c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"message": "已删除 Jenkins 实例配置"})
		})

		jkGroup.POST("/instances/test", func(c *gin.Context) {
			var req jenkins.JenkinsInstance
			if err := c.ShouldBindJSON(&req); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			// 若传了已有 id 且未重填 apiToken，自动复用已加密保存的凭据
			if req.ID != "" && app.JenkinsStore != nil {
				if existing, ok := app.JenkinsStore.Get(req.ID); ok {
					if strings.TrimSpace(req.APIToken) == "" {
						req.APIToken = existing.APIToken
					}
					if strings.TrimSpace(req.Username) == "" {
						req.Username = existing.Username
					}
					if strings.TrimSpace(req.URL) == "" {
						req.URL = existing.URL
					}
				}
			}
			res, err := app.JenkinsClient.TestConnection(c.Request.Context(), req)
			if err != nil {
				c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": res})
		})

		jkGroup.GET("/instances/:jid/overview", func(c *gin.Context) {
			inst, ok := resolveJenkinsInstance(c, app)
			if !ok {
				return
			}
			view := c.Query("view")
			ov, err := app.JenkinsClient.GetOverview(c.Request.Context(), inst, view)
			if err != nil {
				c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": ov})
		})

		jkGroup.GET("/instances/:jid/jobs/detail", func(c *gin.Context) {
			inst, ok := resolveJenkinsInstance(c, app)
			if !ok {
				return
			}
			job := strings.TrimSpace(c.Query("job"))
			if job == "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": "缺少 job 参数"})
				return
			}
			detail, err := app.JenkinsClient.GetJobDetail(c.Request.Context(), inst, job)
			if err != nil {
				c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": detail})
		})

		jkGroup.POST("/instances/:jid/jobs/build", func(c *gin.Context) {
			inst, ok := resolveJenkinsInstance(c, app)
			if !ok {
				return
			}
			var req struct {
				Job    string            `json:"job"`
				Params map[string]string `json:"params"`
			}
			if err := c.ShouldBindJSON(&req); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			start := time.Now()
			loc, err := app.JenkinsClient.TriggerBuild(c.Request.Context(), inst, req.Job, req.Params)
			dur := time.Since(start)
			target := fmt.Sprintf("%s / %s", inst.Name, req.Job)
			if err != nil {
				app.Audit.Record(inst.ServerID, inst.Name, "jenkins_build", target, "web-console", "failed", dur, "", err.Error())
				c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
				return
			}
			app.Audit.Record(inst.ServerID, inst.Name, "jenkins_build", target, "web-console", "success", dur, loc, "")
			c.JSON(http.StatusOK, gin.H{"message": "已成功触发构建任务", "location": loc})
		})

		jkGroup.POST("/instances/:jid/jobs/stop", func(c *gin.Context) {
			inst, ok := resolveJenkinsInstance(c, app)
			if !ok {
				return
			}
			var req struct {
				Job   string `json:"job"`
				Build int    `json:"build"`
			}
			if err := c.ShouldBindJSON(&req); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			start := time.Now()
			err := app.JenkinsClient.StopBuild(c.Request.Context(), inst, req.Job, req.Build)
			dur := time.Since(start)
			target := fmt.Sprintf("%s / %s #%d", inst.Name, req.Job, req.Build)
			if err != nil {
				app.Audit.Record(inst.ServerID, inst.Name, "jenkins_stop_build", target, "web-console", "failed", dur, "", err.Error())
				c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
				return
			}
			app.Audit.Record(inst.ServerID, inst.Name, "jenkins_stop_build", target, "web-console", "success", dur, "已发送中止信号", "")
			c.JSON(http.StatusOK, gin.H{"message": "已发送中止构建请求"})
		})

		jkGroup.POST("/instances/:jid/queue/cancel", func(c *gin.Context) {
			inst, ok := resolveJenkinsInstance(c, app)
			if !ok {
				return
			}
			var req struct {
				QueueID  int64  `json:"queueId"`
				TaskName string `json:"taskName"`
			}
			if err := c.ShouldBindJSON(&req); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			start := time.Now()
			err := app.JenkinsClient.CancelQueueItem(c.Request.Context(), inst, req.QueueID)
			dur := time.Since(start)
			label := req.TaskName
			if label == "" {
				label = fmt.Sprintf("queue-%d", req.QueueID)
			}
			target := fmt.Sprintf("%s / %s", inst.Name, label)
			if err != nil {
				app.Audit.Record(inst.ServerID, inst.Name, "jenkins_cancel_queue", target, "web-console", "failed", dur, "", err.Error())
				c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
				return
			}
			app.Audit.Record(inst.ServerID, inst.Name, "jenkins_cancel_queue", target, "web-console", "success", dur, "已取消排队", "")
			c.JSON(http.StatusOK, gin.H{"message": "已取消排队任务"})
		})

		jkGroup.GET("/instances/:jid/builds/console", func(c *gin.Context) {
			inst, ok := resolveJenkinsInstance(c, app)
			if !ok {
				return
			}
			job := strings.TrimSpace(c.Query("job"))
			buildNum, _ := strconv.Atoi(c.Query("build"))
			startOffset, _ := strconv.ParseInt(c.Query("start"), 10, 64)
			if job == "" || buildNum <= 0 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "缺少有效的 job 或 build 参数"})
				return
			}
			chunk, err := app.JenkinsClient.GetBuildConsole(c.Request.Context(), inst, job, buildNum, startOffset)
			if err != nil {
				c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": chunk})
		})
	}

	// ======================== 服务器应用商店路由 ========================
	storeGroup := api.Group("/servers/:id/appstore")
	{
		storeGroup.GET("/catalog", func(c *gin.Context) {
			cfg, err := app.resolveServer(c, c.Param("id"))
			if err != nil {
				c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
				return
			}
			force := c.Query("force") == "1"
			resp, err := app.AppStore.GetCatalogWithStatus(cfg, force)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": resp.Items, "env": resp.Env})
		})

		storeGroup.POST("/preflight", func(c *gin.Context) {
			cfg, err := app.resolveServer(c, c.Param("id"))
			if err != nil {
				c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
				return
			}
			var req appstore.InstallRequest
			if err := c.ShouldBindJSON(&req); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			res, err := app.AppStore.Preflight(cfg, req)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": res})
		})

		storeGroup.POST("/install", func(c *gin.Context) {
			cfg, err := app.resolveServer(c, c.Param("id"))
			if err != nil {
				c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
				return
			}
			var req appstore.ExecuteInstallRequest
			if err := c.ShouldBindJSON(&req); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			snap, err := app.AppStore.StartInstall(cfg, req)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": snap, "message": "已通过双重确认，开始下载并安装"})
		})

		storeGroup.GET("/tasks", func(c *gin.Context) {
			cfg, err := app.resolveServer(c, c.Param("id"))
			if err != nil {
				c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": app.AppStore.ListServerTasks(cfg.ID)})
		})

		storeGroup.GET("/tasks/:taskId", func(c *gin.Context) {
			cfg, err := app.resolveServer(c, c.Param("id"))
			if err != nil {
				c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
				return
			}
			offset, _ := strconv.Atoi(c.Query("offset"))
			snap, err := app.AppStore.GetTask(cfg.ID, c.Param("taskId"), offset)
			if err != nil {
				c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": snap})
		})

		storeGroup.POST("/tasks/:taskId/cancel", func(c *gin.Context) {
			cfg, err := app.resolveServer(c, c.Param("id"))
			if err != nil {
				c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
				return
			}
			if err := app.AppStore.CancelTask(cfg.ID, c.Param("taskId")); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"message": "已发送中止安装请求"})
		})

		storeGroup.POST("/jenkins-init-password", func(c *gin.Context) {
			cfg, err := app.resolveServer(c, c.Param("id"))
			if err != nil {
				c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
				return
			}
			var req struct {
				DeployMode    string `json:"deployMode"`
				ContainerName string `json:"containerName"`
			}
			_ = c.ShouldBindJSON(&req)
			pw, err := app.AppStore.ReadJenkinsInitialPassword(cfg, req.DeployMode, req.ContainerName)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": gin.H{"password": pw}})
		})
	}
}

func resolveJenkinsInstance(c *gin.Context, app *ServerApp) (jenkins.JenkinsInstance, bool) {
	if app.JenkinsStore == nil || app.JenkinsClient == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Jenkins 模块未初始化"})
		return jenkins.JenkinsInstance{}, false
	}
	inst, ok := app.JenkinsStore.Get(c.Param("jid"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "Jenkins 实例不存在"})
		return jenkins.JenkinsInstance{}, false
	}
	return inst, true
}
