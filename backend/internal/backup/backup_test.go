package backup

import (
	"strings"
	"testing"
)

func TestBuildScanScriptSecurityAndDefaults(t *testing.T) {
	// 默认应包含 /www/backup 且使用安全单引号
	script, paths, err := BuildScanScript(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) < 3 {
		t.Fatalf("expected default backup paths, got %+v", paths)
	}
	hasBaotaBackup := false
	for _, p := range paths {
		if p == "/www/backup" {
			hasBaotaBackup = true
		}
	}
	if !hasBaotaBackup {
		t.Fatalf("expected /www/backup in default paths, got %+v", paths)
	}
	if !strings.Contains(script, "'/www/backup'") {
		t.Fatalf("expected single-quoted path in script, got %s", script)
	}

	// 恶意命令注入载荷必须被严格转义或拦截
	malicious := []string{
		"/data/backup\"; rm -rf /; \"",
		"/data/$(id)",
		"/data/`whoami`",
		"/data/../etc",
		"relative/backup",
	}
	malScript, malPaths, err := BuildScanScript(malicious)
	if err != nil {
		t.Fatal(err)
	}
	// relative 和 .. 必须直接丢弃
	if len(malPaths) != 3 {
		t.Fatalf("expected 3 sanitized absolute paths, got %+v", malPaths)
	}
	// 生成脚本中只允许出现单引号包裹，绝不允许双引号裸拼接路径
	if strings.Contains(malScript, `for d in "`) {
		t.Fatalf("unsafe double-quoted loop interpolation: %s", malScript)
	}
	if !strings.Contains(malScript, `'/data/$(id)'`) {
		t.Fatalf("expected literal single-quoted command substitution neutralization: %s", malScript)
	}
}
