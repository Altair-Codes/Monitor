package main

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

func getRequiredEnv(key string) string {
	val := strings.TrimSpace(os.Getenv(key))
	if val == "" {
		log.Fatalf("缺少必填环境变量 %s，请先配置部署目标信息后再执行", key)
	}
	return val
}

func getEnvOrDefault(key, fallback string) string {
	if val := strings.TrimSpace(os.Getenv(key)); val != "" {
		return val
	}
	return fallback
}

func main() {
	host := getRequiredEnv("DEPLOY_HOST")
	portStr := getEnvOrDefault("DEPLOY_PORT", "22")
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 {
		log.Fatalf("无效的 DEPLOY_PORT: %s", portStr)
	}
	user := getRequiredEnv("DEPLOY_USER")
	pass := getRequiredEnv("DEPLOY_PASSWORD")
	webDir := getRequiredEnv("DEPLOY_WEB_DIR")
	binDir := getEnvOrDefault("DEPLOY_BIN_DIR", "/opt/monitor-server")
	nginxProxyConf := strings.TrimSpace(os.Getenv("DEPLOY_NGINX_PROXY_CONF"))

	log.Printf("正在建立 SSH 连接到 %s:%d (%s)...", host, port, user)
	clientConfig := &ssh.ClientConfig{
		User: user,
		Auth: []ssh.AuthMethod{
			ssh.Password(pass),
		},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         10 * time.Second,
	}

	client, err := ssh.Dial("tcp", fmt.Sprintf("%s:%d", host, port), clientConfig)
	if err != nil {
		log.Fatalf("SSH 连接失败: %v", err)
	}
	defer client.Close()
	log.Println("SSH 连接建立成功！")

	// 1. 上传前端压缩包
	log.Println("正在上传前端产物 frontend.tar.gz ...")
	if err := uploadFile(client, "../frontend.tar.gz", "/tmp/frontend.tar.gz"); err != nil {
		log.Fatalf("上传前端产物失败: %v", err)
	}
	log.Printf("前端包上传完成，解压至 %s ...", webDir)

	unzipCmd := fmt.Sprintf(`
sudo chattr -i %q/.user.ini 2>/dev/null || true
sudo rm -rf %q/assets %q/index.html
sudo tar -xzf /tmp/frontend.tar.gz -C %q/
`, webDir, webDir, webDir, webDir)

	if out, err := runCmd(client, unzipCmd); err != nil {
		log.Fatalf("解压前端失败: %v, 输出: %s", err, out)
	}
	log.Println("前端部署完成！")

	// 2. 上传后端 Go 二进制
	log.Println("正在上传 Linux 版 Go 可执行文件 monitor-server-linux-amd64 ...")
	if err := uploadFile(client, "monitor-server-linux-amd64", "/tmp/monitor-server"); err != nil {
		log.Fatalf("上传 Go 二进制失败: %v", err)
	}

	setupBackendCmd := fmt.Sprintf(`
sudo mkdir -p %q/configs
sudo cp /tmp/monitor-server %q/monitor-server
sudo chmod +x %q/monitor-server
`, binDir, binDir, binDir)

	if out, err := runCmd(client, setupBackendCmd); err != nil {
		log.Fatalf("配置后端目录失败: %v, 输出: %s", err, out)
	}
	log.Printf("Go 后端可执行文件部署至 %s/monitor-server 完成！", binDir)

	// 3. 可选配置 Nginx 反向代理扩展 (将 /api 反向代理至本地 28800)
	if nginxProxyConf != "" {
		log.Println("配置 Nginx /api 反向代理...")
		nginxConf := `location /api/ {
    proxy_pass http://127.0.0.1:28800;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
}
`
		nginxConfCmd := fmt.Sprintf(`
sudo tee %q > /dev/null << 'EOF'
%s
EOF
sudo nginx -s reload
`, nginxProxyConf, nginxConf)
		if out, err := runCmd(client, nginxConfCmd); err != nil {
			log.Printf("重载 Nginx 警告: %v, 输出: %s", err, out)
		} else {
			log.Println("Nginx 反向代理配置完成并成功 reload！")
		}
	}

	log.Println("==================================================================")
	log.Println(" 部署完成：")
	log.Printf(" 1. 前端静态目录: %s", webDir)
	log.Printf(" 2. 后端服务路径: %s/monitor-server -mode=standalone -port=28800", binDir)
	log.Println("==================================================================")
}

func uploadFile(client *ssh.Client, localPath, remotePath string) error {
	localFile, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer localFile.Close()

	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()

	session.Stdin = localFile
	return session.Run(fmt.Sprintf("cat > %s", remotePath))
}

func runCmd(client *ssh.Client, command string) (string, error) {
	session, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()

	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr

	err = session.Run(command)
	out := stdout.String() + "\n" + stderr.String()
	return out, err
}
