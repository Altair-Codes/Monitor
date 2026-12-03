package audit

import (
	"fmt"
	"sync"
	"time"
)

type AuditLog struct {
	ID         string    `json:"id"`
	Timestamp  time.Time `json:"timestamp"`
	ServerID   string    `json:"serverId"`
	ServerName string    `json:"serverName"`
	Action     string    `json:"action"` // start, stop, restart, remove_container, remove_image, prune_images, backup
	Target     string    `json:"target"` // 目标容器名/镜像/脚本
	Operator   string    `json:"operator"`
	Status     string    `json:"status"` // success, failed
	DurationMs int64     `json:"durationMs"`
	Output     string    `json:"output"`
	Error      string    `json:"error,omitempty"`
}

type AuditManager struct {
	mu   sync.RWMutex
	logs []AuditLog
	max  int
}

func NewAuditManager(max int) *AuditManager {
	if max <= 0 {
		max = 300
	}
	return &AuditManager{
		logs: make([]AuditLog, 0, max),
		max:  max,
	}
}

func (am *AuditManager) Record(serverID, serverName, action, target, operator, status string, duration time.Duration, output, errStr string) {
	am.mu.Lock()
	defer am.mu.Unlock()

	if len(output) > 2000 {
		output = output[:2000] + "\n...(输出过长已截断)"
	}

	entry := AuditLog{
		ID:         fmt.Sprintf("audit-%d", time.Now().UnixNano()),
		Timestamp:  time.Now(),
		ServerID:   serverID,
		ServerName: serverName,
		Action:     action,
		Target:     target,
		Operator:   operator,
		Status:     status,
		DurationMs: duration.Milliseconds(),
		Output:     output,
		Error:      errStr,
	}

	// 插入到最前面
	am.logs = append([]AuditLog{entry}, am.logs...)
	if len(am.logs) > am.max {
		am.logs = am.logs[:am.max]
	}
}

func (am *AuditManager) List(limit int) []AuditLog {
	am.mu.RLock()
	defer am.mu.RUnlock()

	if limit <= 0 || limit > len(am.logs) {
		limit = len(am.logs)
	}

	res := make([]AuditLog, limit)
	copy(res, am.logs[:limit])
	return res
}
