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
