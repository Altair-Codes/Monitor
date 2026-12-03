package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"monitor-server/internal/api"
	"monitor-server/internal/config"
)

//go:embed all:dist
var embeddedDist embed.FS

func main() {
	mode := flag.String("mode", "standalone", "运行模式: standalone(本地一体化全功能), bridge(纯本地网关中继), server(仅远程Web控制台)")
	port := flag.Int("port", 28800, "服务监听端口")
	cfgPath := flag.String("config", "configs/servers.json", "服务器配置文件路径")
	_ = flag.String("static", "dist", "前端静态资源目录 (已优先使用内嵌资源)")
	flag.Parse()

	// 初始化配置管理器
	cfgMgr, err := config.NewConfigManager(*cfgPath)
	if err != nil {
		log.Fatalf("初始化配置文件失败: %v", err)
	}

	app := api.NewServerApp(*mode, cfgMgr)
	router := api.SetupRouter(app)

	// 如果处于 standalone 或 server 模式，挂载内嵌的 SPA 前端资源
	if *mode != "bridge" {
		mountEmbeddedSPA(router)
	}

	addr := fmt.Sprintf("0.0.0.0:%d", *port)
	if *mode == "bridge" {
		addr = fmt.Sprintf("127.0.0.1:%d", *port)
	}

	srv := &http.Server{
		Addr:    addr,
		Handler: router,
	}

	printBanner(*mode, *port, *cfgPath)

	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("启动 HTTP 监听失败: %v", err)
		}
	}()

	// 优雅关机监听
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("正在关闭监控系统服务...")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Fatalf("服务强制关闭: %v", err)
	}
	log.Println("服务已完全退出")
}

func mountEmbeddedSPA(r *gin.Engine) {
	sub, err := fs.Sub(embeddedDist, "dist")
	if err != nil {
		log.Printf("读取内嵌静态资源失败: %v", err)
		return
	}

	// 挂载 /assets
	assetsSub, err := fs.Sub(sub, "assets")
	if err == nil {
		r.StaticFS("/assets", http.FS(assetsSub))
	}

	// SPA 兜底路由
	r.NoRoute(func(c *gin.Context) {
		if len(c.Request.URL.Path) >= 4 && c.Request.URL.Path[:4] == "/api" {
			c.JSON(http.StatusNotFound, gin.H{"error": "接口不存在"})
			return
		}
		data, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			c.String(http.StatusNotFound, "Index not found")
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", data)
	})
	log.Println("已成功挂载内存内嵌的高性能 Vue3 SPA 前端")
}

func printBanner(mode string, port int, cfgPath string) {
	fmt.Println("=================================================================")
	fmt.Println("       Multi-Server Monitor (分布式服务器与 Docker/备份运维系统)      ")
	fmt.Println("=================================================================")
	fmt.Printf(" [模式]   : %s\n", mode)
	fmt.Printf(" [端口]   : %d\n", port)
	fmt.Printf(" [配置]   : %s\n", cfgPath)
	if mode == "bridge" {
		fmt.Printf(" [本地中继] : http://127.0.0.1:%d (供远程 Web 前端通过本机 VPN 跨域发起请求)\n", port)
	} else {
		fmt.Printf(" [Web 访问] : http://localhost:%d\n", port)
		fmt.Printf(" [健康检查] : http://127.0.0.1:%d/api/health\n", port)
	}
	fmt.Println("=================================================================")
}
