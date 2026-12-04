package backup

import (
	"bufio"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"monitor-server/internal/config"
	"monitor-server/internal/sshpool"
)

type BackupFile struct {
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	Directory string    `json:"directory"`
	SizeBytes int64     `json:"sizeBytes"`
	SizeHuman string    `json:"sizeHuman"`
	ModTime   time.Time `json:"modTime"`
	ModTimeStr string   `json:"modTimeStr"`
	Ext       string    `json:"ext"`
	IsToday   bool      `json:"isToday"`
	AgeHours  float64   `json:"ageHours"`
	AgeHuman  string    `json:"ageHuman"`
	Status    string    `json:"status"` // "healthy" (<24h), "warning" (24-48h), "stale" (>48h)
}

type BackupReport struct {
	Timestamp      time.Time    `json:"timestamp"`
	PathsScanned   []string     `json:"pathsScanned"`
	TotalFiles     int          `json:"totalFiles"`
	TotalSizeBytes int64        `json:"totalSizeBytes"`
	TotalSizeHuman string       `json:"totalSizeHuman"`
	LatestBackup   *BackupFile  `json:"latestBackup,omitempty"`
	Files          []BackupFile `json:"files"`
}

type BackupManager struct {
	pool *sshpool.Pool
}

func NewBackupManager(pool *sshpool.Pool) *BackupManager {
	return &BackupManager{pool: pool}
}

func backupShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

// BuildScanScript 校验备份目录列表并生成单引号安全转义的远程扫描脚本
func BuildScanScript(targetPaths []string) (string, []string, error) {
	if len(targetPaths) == 0 {
		targetPaths = []string{"/data/backup", "/var/backups", "/www/backup", "/backup"}
	}

	cleaned := make([]string, 0, len(targetPaths))
	seen := make(map[string]struct{}, len(targetPaths))
	for _, raw := range targetPaths {
		p := strings.TrimSpace(raw)
		if p == "" || strings.ContainsRune(p, '\x00') || strings.Contains(p, "..") {
			continue
		}
		norm := path.Clean(strings.ReplaceAll(p, "\\", "/"))
		if !strings.HasPrefix(norm, "/") {
			continue
		}
		if _, ok := seen[norm]; ok {
			continue
		}
		seen[norm] = struct{}{}
		cleaned = append(cleaned, norm)
	}
	if len(cleaned) == 0 {
		return "", nil, errors.New("未包含任何有效备份目录绝对路径")
	}

	var sb strings.Builder
	sb.WriteString("for d in ")
	for _, p := range cleaned {
		sb.WriteString(backupShellQuote(p))
		sb.WriteByte(' ')
	}
	sb.WriteString("; do\n")
	sb.WriteString("  if [ -d \"$d\" ]; then\n")
	sb.WriteString("    echo \"===DIR===$d\"\n")
	sb.WriteString("    find \"$d\" -maxdepth 2 -type f -exec stat -c \"%n|%s|%Y\" {} + 2>/dev/null || ls -l --time-style=+%s \"$d\" 2>/dev/null\n")
	sb.WriteString("  fi\n")
	sb.WriteString("done\n")
	return sb.String(), cleaned, nil
}

// ScanBackups 扫描配置中的备份路径并统计文件
func (bm *BackupManager) ScanBackups(cfg config.ServerConfig, targetPaths []string) (*BackupReport, error) {
	if len(targetPaths) == 0 {
		targetPaths = cfg.BackupPaths
	}
	script, cleanedPaths, err := BuildScanScript(targetPaths)
	if err != nil {
		return nil, err
	}

	out, err := bm.pool.RunCommand(cfg, script, 15*time.Second)
	if err != nil {
		return nil, fmt.Errorf("执行备份文件扫描失败: %w", err)
	}

	report := &BackupReport{
		Timestamp:    time.Now(),
		PathsScanned: cleanedPaths,
		Files:        make([]BackupFile, 0),
	}

	var currentDir string
	scanner := bufio.NewScanner(strings.NewReader(out))
	now := time.Now()

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "===DIR===") {
			currentDir = strings.TrimPrefix(line, "===DIR===")
			continue
		}
		if line == "" {
			continue
		}

		parts := strings.Split(line, "|")
		if len(parts) >= 3 {
			filePath := parts[0]
			sizeBytes, _ := strconv.ParseInt(parts[1], 10, 64)
			epochSec, _ := strconv.ParseInt(parts[2], 10, 64)
			modTime := time.Unix(epochSec, 0)

			fileName := filepath.Base(filePath)
			ext := filepath.Ext(fileName)
			ageDuration := now.Sub(modTime)
			ageHours := ageDuration.Hours()

			isToday := modTime.Year() == now.Year() && modTime.YearDay() == now.YearDay()

			status := "healthy"
			if ageHours > 48 {
				status = "stale"
			} else if ageHours > 24 {
				status = "warning"
			}

			bf := BackupFile{
				Name:        fileName,
				Path:        filePath,
				Directory:   currentDir,
				SizeBytes:   sizeBytes,
				SizeHuman:   formatBytes(sizeBytes),
				ModTime:     modTime,
				ModTimeStr:  modTime.Format("2006-01-02 15:04:05"),
				Ext:         ext,
				IsToday:     isToday,
				AgeHours:    ageHours,
				AgeHuman:    formatAge(ageDuration),
				Status:      status,
			}

			report.Files = append(report.Files, bf)
			report.TotalSizeBytes += sizeBytes
			if report.LatestBackup == nil || bf.ModTime.After(report.LatestBackup.ModTime) {
				cp := bf
				report.LatestBackup = &cp
			}
		}
	}

	report.TotalFiles = len(report.Files)
	report.TotalSizeHuman = formatBytes(report.TotalSizeBytes)
	return report, nil
}

// ExecuteBackupTask 手动执行远程服务器的备份脚本
func (bm *BackupManager) ExecuteBackupTask(cfg config.ServerConfig, customCommand string) (string, error) {
	cmd := customCommand
	if strings.TrimSpace(cmd) == "" {
		cmd = cfg.BackupCommand
	}
	if strings.TrimSpace(cmd) == "" {
		return "", errors.New("未指定备份执行命令或脚本路径")
	}

	return bm.pool.RunCommand(cfg, cmd, 300*time.Second) // 备份可能耗时较长，给予 5 分钟超时
}

func formatBytes(bytes int64) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	}
	div := float64(1024)
	if float64(bytes) < div*1024 {
		return fmt.Sprintf("%.2f KB", float64(bytes)/div)
	}
	div *= 1024
	if float64(bytes) < div*1024 {
		return fmt.Sprintf("%.2f MB", float64(bytes)/div)
	}
	div *= 1024
	if float64(bytes) < div*1024 {
		return fmt.Sprintf("%.2f GB", float64(bytes)/div)
	}
	div *= 1024
	return fmt.Sprintf("%.2f TB", float64(bytes)/div)
}

func formatAge(d time.Duration) string {
	if d < 0 {
		return "刚刚"
	}
	hours := int(d.Hours())
	if hours < 1 {
		mins := int(d.Minutes())
		if mins < 1 {
			return "刚刚"
		}
		return fmt.Sprintf("%d分钟前", mins)
	}
	if hours < 24 {
		return fmt.Sprintf("%d小时前", hours)
	}
	days := hours / 24
	return fmt.Sprintf("%d天前", days)
}
