package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

	"monitor-server/internal/config"
)

func TestHTTPReorderStress(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "servers.json")
	cfgMgr, err := config.NewConfigManager(cfgPath)
	if err != nil {
		t.Fatal(err)
	}

	const hostCount = 100
	baseIDs := make([]string, 0, hostCount)
	for i := 0; i < hostCount; i++ {
		id := fmt.Sprintf("stress-%03d", i)
		baseIDs = append(baseIDs, id)
		if err := cfgMgr.Upsert(config.ServerConfig{
			ID:       id,
			Name:     fmt.Sprintf("压测节点-%03d", i),
			Host:     fmt.Sprintf("192.0.2.%d", (i%200)+1),
			Port:     22,
			User:     "root",
			AuthType: "password",
			Password: "pwd-" + id,
			Group:    fmt.Sprintf("分组-%d", i%5),
		}); err != nil {
			t.Fatal(err)
		}
	}

	app := NewServerApp("standalone", cfgMgr, nil)
	ts := httptest.NewServer(SetupRouter(app))
	defer ts.Close()

	// 先校验空请求 / 无效 ID 会返回 400
	badBody, _ := json.Marshal(map[string]any{"orderedIds": []string{"not-exist"}})
	badReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/servers/reorder", bytes.NewReader(badBody))
	badReq.Header.Set("Content-Type", "application/json")
	badResp, err := http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid orderedIds, got %d", badResp.StatusCode)
	}

	const workers = 20
	const reqsPerWorker = 10 // 200 次并发 HTTP PUT /api/servers/reorder + GET /api/servers
	var wg sync.WaitGroup
	var mu sync.Mutex
	latencies := make([]time.Duration, 0, workers*reqsPerWorker)
	errCh := make(chan error, workers*reqsPerWorker*2)

	benchStart := time.Now()
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(seed int64) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(seed))
			client := &http.Client{Timeout: 10 * time.Second}

			for i := 0; i < reqsPerWorker; i++ {
				perm := append([]string(nil), baseIDs...)
				rng.Shuffle(len(perm), func(a, b int) { perm[a], perm[b] = perm[b], perm[a] })
				body, _ := json.Marshal(map[string]any{"orderedIds": perm})

				t0 := time.Now()
				req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/servers/reorder", bytes.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				resp, rErr := client.Do(req)
				lat := time.Since(t0)
				if rErr != nil {
					errCh <- rErr
					return
				}
				var parsed struct {
					Data []config.SafeServerConfig `json:"data"`
				}
				decErr := json.NewDecoder(resp.Body).Decode(&parsed)
				_ = resp.Body.Close()
				if resp.StatusCode != http.StatusOK || decErr != nil {
					errCh <- fmt.Errorf("PUT status=%d decErr=%v", resp.StatusCode, decErr)
					return
				}
				if len(parsed.Data) != hostCount {
					errCh <- fmt.Errorf("PUT returned %d servers, want %d", len(parsed.Data), hostCount)
					return
				}

				mu.Lock()
				latencies = append(latencies, lat)
				mu.Unlock()

				// 紧接着并发 GET 验证读写安全与数量守恒
				getResp, gErr := client.Get(ts.URL + "/api/servers")
				if gErr != nil {
					errCh <- gErr
					return
				}
				var getParsed struct {
					Data []config.SafeServerConfig `json:"data"`
				}
				gDecErr := json.NewDecoder(getResp.Body).Decode(&getParsed)
				_ = getResp.Body.Close()
				if getResp.StatusCode != http.StatusOK || gDecErr != nil || len(getParsed.Data) != hostCount {
					errCh <- fmt.Errorf("GET status=%d count=%d err=%v", getResp.StatusCode, len(getParsed.Data), gDecErr)
					return
				}
			}
		}(int64(w + 700))
	}

	wg.Wait()
	totalDur := time.Since(benchStart)
	close(errCh)
	for e := range errCh {
		t.Fatalf("HTTP reorder stress failure: %v", e)
	}

	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	p95 := latencies[int(float64(len(latencies))*0.95)]
	maxLat := latencies[len(latencies)-1]
	t.Logf("HTTP Reorder Stress Summary: %d hosts, %d concurrent PUTs in %v (%.1f PUT/s), p95=%v, max=%v",
		hostCount, len(latencies), totalDur, float64(len(latencies))/totalDur.Seconds(), p95, maxLat)

	// 验证最终落盘完整无损与凭据保留
	reloaded, err := config.NewConfigManager(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	all := reloaded.GetAll(false)
	if len(all) != hostCount {
		t.Fatalf("expected %d reloaded hosts, got %d", hostCount, len(all))
	}
	for idx, raw := range all {
		sc := raw.(config.ServerConfig)
		if sc.SortOrder != idx+1 {
			t.Fatalf("expected sortOrder %d at idx %d, got %d", idx+1, idx, sc.SortOrder)
		}
		if sc.Password != "pwd-"+sc.ID {
			t.Fatalf("expected password preserved for %s, got %q", sc.ID, sc.Password)
		}
	}
}
