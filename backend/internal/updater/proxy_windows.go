//go:build windows

package updater

import (
	"context"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	winProxyMu      sync.Mutex
	winProxyCached  *url.URL
	winProxyExpires time.Time
)

func getWindowsSystemProxy() *url.URL {
	winProxyMu.Lock()
	defer winProxyMu.Unlock()

	if time.Now().Before(winProxyExpires) {
		return winProxyCached
	}
	winProxyExpires = time.Now().Add(30 * time.Second)
	winProxyCached = nil

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	key := `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`
	enableCmd := exec.CommandContext(ctx, "reg", "query", key, "/v", "ProxyEnable")
	enableCmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}
	enableOut, err := enableCmd.Output()
	if err != nil {
		return nil
	}
	enabled := false
	for _, line := range strings.Split(string(enableOut), "\n") {
		if strings.Contains(line, "ProxyEnable") && (strings.Contains(line, "0x1") || strings.HasSuffix(strings.TrimSpace(line), "1")) {
			enabled = true
			break
		}
	}
	if !enabled {
		return nil
	}

	serverCmd := exec.CommandContext(ctx, "reg", "query", key, "/v", "ProxyServer")
	serverCmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}
	serverOut, err := serverCmd.Output()
	if err != nil {
		return nil
	}
	for _, line := range strings.Split(string(serverOut), "\n") {
		if !strings.Contains(line, "ProxyServer") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 3 {
			winProxyCached = parseWindowsProxyServer(fields[len(fields)-1])
			return winProxyCached
		}
	}
	return nil
}
