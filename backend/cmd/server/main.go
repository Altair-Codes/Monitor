package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"monitor-server/internal/api"
	"monitor-server/internal/config"
	"monitor-server/internal/updater"
	"monitor-server/internal/version"
)

//go:embed all:dist
var embeddedDist embed.FS

func init() {
	// 显式锁定常见前端资源 MIME 类型，防止部分 Windows 主机注册表 HKCR\.js 值为 text/plain 导致 WebView2 拒绝加载 ES Module 而白屏
	_ = mime.AddExtensionType(".js", "application/javascript; charset=utf-8")
	_ = mime.AddExtensionType(".mjs", "application/javascript; charset=utf-8")
	_ = mime.AddExtensionType(".css", "text/css; charset=utf-8")
	_ = mime.AddExtensionType(".svg", "image/svg+xml")
}

func resolveWebContentType(ext string, data []byte) string {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".js", ".mjs":
		return "application/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".ico":
		return "image/x-icon"
	case ".woff":
		return "font/woff"
	case ".woff2":
		return "font/woff2"
	case ".ttf":
		return "font/ttf"
	case ".eot":
		return "application/vnd.ms-fontobject"
	case ".map":
		return "application/json; charset=utf-8"
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return http.DetectContentType(data)
}

func main() {
	// 极致低内存模式：压缩堆增长比率并设置 48 MiB 软上限，确保总运行占用严控在 100 MB 以内
	debug.SetGCPercent(35)
	debug.SetMemoryLimit(48 << 20)

	mode := flag.String("mode", "standalone", "运行模式: standalone(本地一体化全功能), bridge(纯本地网关中继), server(仅远程Web控制台)")
	port := flag.Int("port", 28800, "服务监听端口")
	cfgPath := flag.String("config", "configs/servers.json", "服务器配置文件路径")
	dataDir := flag.String("data-dir", "", "应用运行数据目录（用于存储前端热更新缓存与状态）")
	_ = flag.String("static", "dist", "前端静态资源目录 (已优先使用动态热更新与内嵌资源)")
	flag.Parse()

	resolvedDataDir := strings.TrimSpace(*dataDir)
	if resolvedDataDir == "" {
		resolvedDataDir = filepath.Dir(*cfgPath)
	}

	// 初始化配置管理器
	cfgMgr, err := config.NewConfigManager(*cfgPath)
	if err != nil {
		log.Fatalf("初始化配置文件失败: %v", err)
	}

	restartCh := make(chan struct{}, 1)
	updaterMgr := updater.NewManager(resolvedDataDir, "", "", func() {
		select {
		case restartCh <- struct{}{}:
		default:
		}
	})

	app := api.NewServerApp(*mode, cfgMgr, updaterMgr, resolvedDataDir)
	router := api.SetupRouter(app)

	// 如果处于 standalone 或 server 模式，挂载动态热更新优先 + 内嵌兜底 SPA 前端
	if *mode != "bridge" {
		mountSPA(router, updaterMgr)
	}

	addr := fmt.Sprintf("0.0.0.0:%d", *port)
	if *mode == "bridge" {
		addr = fmt.Sprintf("127.0.0.1:%d", *port)
	}

	srv := &http.Server{
		Addr:    addr,
		Handler: router,
	}

	printBanner(*mode, *port, *cfgPath, resolvedDataDir)

	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("启动 HTTP 监听失败: %v", err)
		}
	}()

	// 优雅关机或热更新重启监听
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	exitCode := 0
	select {
	case <-quit:
		log.Println("正在关闭监控系统服务...")
	case <-restartCh:
		log.Println("核心引擎热更新完成，正在关闭旧服务以拉起新版本...")
		exitCode = updater.ExitCodeRestartForUpdate
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if app.Transfers != nil {
		app.Transfers.Shutdown()
	}
	if app.Pool != nil {
		app.Pool.CloseAll()
	}
	if err := srv.Shutdown(ctx); err != nil {
		log.Fatalf("服务强制关闭: %v", err)
	}
	log.Println("服务已完全退出")
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}

func mountSPA(r *gin.Engine, updaterMgr *updater.Manager) {
	sub, err := fs.Sub(embeddedDist, "dist")
	if err != nil {
		log.Printf("读取内嵌静态资源失败: %v", err)
		return
	}

	// 动态静态资产路由：优先命中热更新目录 <data-dir>/web-dist/assets，采用流式传输 + 304 协商，避免大文件整块读入堆内存
	r.GET("/assets/*filepath", func(c *gin.Context) {
		rel := strings.TrimPrefix(path.Clean("/"+filepath.ToSlash(c.Param("filepath"))), "/")
		if rel == "" || rel == "." || strings.Contains(rel, "..") {
			c.Status(http.StatusBadRequest)
			return
		}

		ext := path.Ext(rel)
		if ct := resolveWebContentType(ext, nil); ct != "" && !strings.HasPrefix(ct, "application/octet-stream") {
			c.Header("Content-Type", ct)
		}
		if updaterMgr != nil && updaterMgr.HasWebDistOverride() {
			localAsset := filepath.Join(updaterMgr.WebDistDir(), "assets", filepath.FromSlash(rel))
			if f, openErr := os.Open(localAsset); openErr == nil {
				defer f.Close()
				if info, statErr := f.Stat(); statErr == nil && !info.IsDir() {
					c.Header("Cache-Control", "public, max-age=31536000, immutable")
					http.ServeContent(c.Writer, c.Request, info.Name(), info.ModTime(), f)
					return
				}
			}
		}

		f, openErr := sub.Open("assets/" + rel)
		if openErr != nil {
			c.Status(http.StatusNotFound)
			return
		}
		defer f.Close()
		info, statErr := f.Stat()
		if statErr != nil || info.IsDir() {
			c.Status(http.StatusNotFound)
			return
		}
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
		if rs, ok := f.(io.ReadSeeker); ok {
			http.ServeContent(c.Writer, c.Request, info.Name(), info.ModTime(), rs)
			return
		}
		data, readErr := io.ReadAll(f)
		if readErr != nil {
			c.Status(http.StatusNotFound)
			return
		}
		c.Data(http.StatusOK, resolveWebContentType(ext, data), data)
	})

	// SPA 兜底路由：优先返回热更新后的 index.html
	r.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api") {
			c.JSON(http.StatusNotFound, gin.H{"error": "接口不存在"})
			return
		}

		if updaterMgr != nil && updaterMgr.HasWebDistOverride() {
			localIndex := filepath.Join(updaterMgr.WebDistDir(), "index.html")
			if data, readErr := os.ReadFile(localIndex); readErr == nil {
				c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
				c.Data(http.StatusOK, "text/html; charset=utf-8", data)
				return
			}
		}

		data, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			c.String(http.StatusNotFound, "Index not found")
			return
		}
		c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
		c.Data(http.StatusOK, "text/html; charset=utf-8", data)
	})
	log.Println("已挂载动态热更新与内存内嵌双栈 SPA 前端服务")
}

func printBanner(mode string, port int, cfgPath, dataDir string) {
	fmt.Println("=================================================================")
	fmt.Printf("       Multi-Server Monitor v%s (%s)\n", version.Version, version.PlatformKey())
	fmt.Println("=================================================================")
	fmt.Printf(" [模式]     : %s\n", mode)
	fmt.Printf(" [端口]     : %d\n", port)
	fmt.Printf(" [配置]     : %s\n", cfgPath)
	fmt.Printf(" [数据目录] : %s\n", dataDir)
	if mode == "bridge" {
		fmt.Printf(" [本地中继] : http://127.0.0.1:%d (供远程 Web 前端通过本机 VPN 跨域发起请求)\n", port)
	} else {
		fmt.Printf(" [Web 访问] : http://localhost:%d\n", port)
		fmt.Printf(" [健康检查] : http://127.0.0.1:%d/api/health\n", port)
	}
	fmt.Println("=================================================================")
}
