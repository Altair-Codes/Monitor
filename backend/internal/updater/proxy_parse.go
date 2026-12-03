package updater

import (
	"net/url"
	"strings"
)

// parseWindowsProxyServer 解析 Windows 注册表 Internet Settings ProxyServer 字段
// 支持 "127.0.0.1:7897"、"http://127.0.0.1:7897" 及 "http=127.0.0.1:7897;https=127.0.0.1:7897"
func parseWindowsProxyServer(raw string) *url.URL {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}

	if !strings.Contains(trimmed, "=") {
		target := trimmed
		if !strings.Contains(target, "://") {
			target = "http://" + target
		}
		if u, err := url.Parse(target); err == nil && u.Host != "" {
			return u
		}
		return nil
	}

	entries := make(map[string]string)
	for _, part := range strings.Split(trimmed, ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(kv[0]))
		v := strings.TrimSpace(kv[1])
		if k != "" && v != "" {
			entries[k] = v
		}
	}

	for _, proto := range []string{"https", "http"} {
		if val, ok := entries[proto]; ok {
			target := val
			if !strings.Contains(target, "://") {
				target = "http://" + target
			}
			if u, err := url.Parse(target); err == nil && u.Host != "" {
				return u
			}
		}
	}
	if val, ok := entries["socks"]; ok {
		target := val
		if !strings.Contains(target, "://") {
			target = "socks5://" + target
		}
		if u, err := url.Parse(target); err == nil && u.Host != "" {
			return u
		}
	}
	return nil
}
