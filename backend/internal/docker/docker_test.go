package docker

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestIsDockerNotInstalledError(t *testing.T) {
	cases := []struct {
		err      error
		expected bool
	}{
		{errors.New("Process exited with status 127: bash: docker: command not found"), true},
		{errors.New("exit status 127"), true},
		{errors.New("sh: 1: docker: not found"), true},
		{errors.New("stat /var/run/docker.sock: no such file or directory"), true},
		{errors.New("dial tcp 127.0.0.1:28800: connect: connection refused"), false},
		{errors.New("dial tcp 10.0.0.127:22: i/o timeout"), false},
		{errors.New("dial unix /var/run/docker.sock: connect: connection refused"), false},
		{errors.New("context deadline exceeded"), false},
		{nil, false},
	}

	for _, c := range cases {
		got := isDockerNotInstalledError(c.err)
		if got != c.expected {
			t.Errorf("isDockerNotInstalledError(%v) = %v; want %v", c.err, got, c.expected)
		}
	}
}

func TestWebSocketConcurrentSafeWrite(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	doneCh := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade failed: %v", err)
			return
		}
		defer ws.Close()

		var writeMu sync.Mutex
		safeWrite := func(msgType int, data []byte) error {
			writeMu.Lock()
			defer writeMu.Unlock()
			_ = ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
			return ws.WriteMessage(msgType, data)
		}

		var wg sync.WaitGroup
		for g := 0; g < 2; g++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for i := 0; i < 100; i++ {
					if err := safeWrite(websocket.TextMessage, []byte("stream-line")); err != nil {
						return
					}
				}
			}(g)
		}
		wg.Wait()
		close(doneCh)
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	client, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	defer client.Close()

	count := 0
	for count < 200 {
		if _, _, err := client.ReadMessage(); err != nil {
			t.Fatalf("read failed after %d messages: %v", count, err)
		}
		count++
	}

	select {
	case <-doneCh:
	case <-time.After(5 * time.Second):
		t.Fatal("server goroutines did not finish in time")
	}
}

func TestParseImageUsersOutput(t *testing.T) {
	sample := `TARGET_IMG=sha256:aaa111
/web-app|sha256:aaa111|running
/worker-old|sha256:aaa111|exited
/other-app|sha256:bbb222|running
`
	used := parseImageUsersOutput(sample)
	if len(used) != 2 {
		t.Fatalf("expected 2 containers using image, got %v", used)
	}
	if used[0] != "web-app (running)" || used[1] != "worker-old (exited)" {
		t.Fatalf("unexpected container list: %v", used)
	}

	unusedSample := `TARGET_IMG=sha256:ccc333
/web-app|sha256:aaa111|running
`
	if got := parseImageUsersOutput(unusedSample); len(got) != 0 {
		t.Fatalf("expected 0 containers for unused image, got %v", got)
	}
}

func TestParseListImagesOutputWithUsedBy(t *testing.T) {
	newID := "sha256:7dcb370d9a5a" + strings.Repeat("1", 52)
	oldID := "sha256:cb1b71034baa" + strings.Repeat("2", 52)
	sharedID := "sha256:a1b2c3d4e5f6" + strings.Repeat("3", 52)

	// 1. 多容器去重排序 + 同 Tag 被覆盖后容器运行旧 <none> 镜像的精确归属
	raw := `===IMAGES===
{"ID":"` + newID + `","Repository":"abcsys.cn/roc/ui/roc-ui-compose","Tag":"v20261224-sqprd","CreatedSince":"15 minutes ago","CreatedAt":"2026-12-24 15:28:00 +0800 CST","Size":"5.92GB"}
{"ID":"` + oldID + `","Repository":"abcsys.cn/roc/ui/roc-ui-compose","Tag":"<none>","CreatedSince":"3 hours ago","CreatedAt":"2026-12-24 12:35:00 +0800 CST","Size":"5.92GB"}
{"ID":"` + sharedID + `","Repository":"nginx","Tag":"stable","CreatedSince":"2 days ago","CreatedAt":"2026-12-22 10:00:00 +0800 CST","Size":"142MB"}
===CONTAINERS===
/roc-ui-compose|` + oldID + `
/nginx-b|` + sharedID + `
/nginx-a|` + sharedID + `
/nginx-a|` + sharedID + `
`
	images := parseListImagesOutput(raw)
	if len(images) != 3 {
		t.Fatalf("expected 3 images, got %d", len(images))
	}

	if images[0].ID != "7dcb370d9a5a" || images[0].UsedBy == nil || len(images[0].UsedBy) != 0 {
		t.Fatalf("new overwritten tag should have 12-char ID and empty non-nil UsedBy, got %+v", images[0])
	}
	if images[1].ID != "cb1b71034baa" || len(images[1].UsedBy) != 1 || images[1].UsedBy[0] != "roc-ui-compose" {
		t.Fatalf("old <none> image should match roc-ui-compose by sha256, got %+v", images[1])
	}
	if images[2].ID != "a1b2c3d4e5f6" || len(images[2].UsedBy) != 2 || images[2].UsedBy[0] != "nginx-a" || images[2].UsedBy[1] != "nginx-b" {
		t.Fatalf("shared image should have deduplicated sorted UsedBy [nginx-a nginx-b], got %+v", images[2])
	}

	// 2. 0 容器主机应返回非 nil 空切片 []string{}
	emptyRaw := `===IMAGES===
{"ID":"` + newID + `","Repository":"app/demo","Tag":"latest","CreatedSince":"1 hour ago","CreatedAt":"2026-12-24 14:00:00 +0800 CST","Size":"50MB"}
===CONTAINERS===
`
	emptyImages := parseListImagesOutput(emptyRaw)
	if len(emptyImages) != 1 || emptyImages[0].UsedBy == nil || len(emptyImages[0].UsedBy) != 0 {
		t.Fatalf("expected empty non-nil UsedBy for zero-container host, got %+v", emptyImages)
	}
}
