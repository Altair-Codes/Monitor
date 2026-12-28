package jenkins

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"monitor-server/internal/config"
)

func TestStoreEncryptsCredentialsAtRest(t *testing.T) {
	dir := t.TempDir()
	key := []byte("0123456789abcdef0123456789abcdef")
	vault, err := config.NewVaultWithKey(key)
	if err != nil {
		t.Fatalf("NewVaultWithKey: %v", err)
	}
	storePath := filepath.Join(dir, "jenkins_instances.json")
	store, err := NewStore(storePath, vault)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	safe, err := store.Upsert(JenkinsInstance{
		Name:     "Prod CI",
		URL:      "http://127.0.0.1:8080/",
		Username: "admin",
		APIToken: "super-secret-token-xyz",
		ServerID: "srv-1",
	})
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if !safe.HasToken || safe.URL != "http://127.0.0.1:8080" {
		t.Fatalf("unexpected safe instance: %+v", safe)
	}

	rawBytes, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	raw := string(rawBytes)
	if strings.Contains(raw, "super-secret-token-xyz") || !strings.Contains(raw, config.CipherPrefix) {
		t.Fatalf("expected apiToken encrypted on disk, got: %s", raw)
	}

	// 更新时留空 APIToken 应保留原有密文凭据
	if _, err := store.Upsert(JenkinsInstance{
		ID:       safe.ID,
		Name:     "Prod CI Renamed",
		URL:      "http://127.0.0.1:8080",
		Username: "admin",
		APIToken: "",
	}); err != nil {
		t.Fatalf("Upsert update: %v", err)
	}

	reloaded, err := NewStore(storePath, vault)
	if err != nil {
		t.Fatalf("Reload NewStore: %v", err)
	}
	got, ok := reloaded.Get(safe.ID)
	if !ok {
		t.Fatalf("expected instance reloaded")
	}
	if got.APIToken != "super-secret-token-xyz" || got.Name != "Prod CI Renamed" {
		t.Fatalf("unexpected reloaded instance: %+v", got)
	}
}

func TestListSafeForServerIsolation(t *testing.T) {
	dir := t.TempDir()
	key := []byte("0123456789abcdef0123456789abcdef")
	vault, err := config.NewVaultWithKey(key)
	if err != nil {
		t.Fatalf("NewVaultWithKey: %v", err)
	}
	store, err := NewStore(filepath.Join(dir, "jenkins_instances.json"), vault)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	if _, err := store.Upsert(JenkinsInstance{
		Name:     "Server A Jenkins",
		URL:      "http://172.18.154.177:8080",
		Username: "admin",
		APIToken: "tok-a",
		ServerID: "srv-a",
	}); err != nil {
		t.Fatalf("Upsert A: %v", err)
	}
	if _, err := store.Upsert(JenkinsInstance{
		Name:     "Unbound Matching Host",
		URL:      "http://49.234.184.237:8080",
		Username: "admin",
		APIToken: "tok-b",
		ServerID: "",
	}); err != nil {
		t.Fatalf("Upsert B: %v", err)
	}
	if _, err := store.Upsert(JenkinsInstance{
		Name:     "Standalone CI",
		URL:      "https://ci.example.com",
		Username: "admin",
		APIToken: "tok-c",
		ServerID: "",
	}); err != nil {
		t.Fatalf("Upsert C: %v", err)
	}

	// 全局模式返回全部 3 个实例
	if all := store.ListSafeForServer("", ""); len(all) != 3 {
		t.Fatalf("expected 3 global instances, got %d", len(all))
	}

	// srv-a 仅看到绑定到 srv-a 的实例，不包含未绑定或其它主机实例
	listA := store.ListSafeForServer("srv-a", "172.18.154.177")
	if len(listA) != 1 || listA[0].Name != "Server A Jenkins" {
		t.Fatalf("expected only Server A Jenkins for srv-a, got %+v", listA)
	}

	// srv-b 仅看到 URL 主机名精确匹配的未绑定实例，不会串载 srv-a
	listB := store.ListSafeForServer("srv-b", "49.234.184.237")
	if len(listB) != 1 || listB[0].Name != "Unbound Matching Host" {
		t.Fatalf("expected only Unbound Matching Host for srv-b, got %+v", listB)
	}

	// 无 Jenkins 的主机 srv-empty 返回空列表，绝不回退展示其它主机 Jenkins
	listEmpty := store.ListSafeForServer("srv-empty", "10.0.0.99")
	if len(listEmpty) != 0 {
		t.Fatalf("expected 0 instances for srv-empty, got %+v", listEmpty)
	}
}

func TestClientOverviewCrumbBuildStopConsole(t *testing.T) {
	var triggeredWithParam atomic.Bool
	var stoppedBuild atomic.Bool
	var canceledQueue atomic.Bool

	mux := http.NewServeMux()
	mux.HandleFunc("/crumbIssuer/api/json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"crumbRequestField": "Jenkins-Crumb",
			"crumb":             "crumb-abc",
		})
	})
	mux.HandleFunc("/api/json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Jenkins", "2.462.3")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"mode":            "NORMAL",
			"nodeDescription": "the Jenkins controller",
			"numExecutors":    6,
			"views": []map[string]string{
				{"name": "all", "url": "http://mock/"},
				{"name": "frontend", "url": "http://mock/view/frontend/"},
			},
			"jobs": []map[string]any{
				{
					"name":      "web-app",
					"fullName":  "web-app",
					"url":       "http://mock/job/web-app/",
					"color":     "blue_anime",
					"buildable": true,
					"inQueue":   false,
					"healthReport": []map[string]any{
						{"score": 80, "description": "Build stability: 4/5"},
					},
					"lastBuild": map[string]any{"number": 12, "building": true, "timestamp": 1700000000000, "duration": 0},
					"property": []map[string]any{
						{
							"parameterDefinitions": []map[string]any{
								{"name": "BRANCH", "type": "StringParameterDefinition", "defaultParameterValue": map[string]any{"value": "main"}},
							},
						},
					},
				},
			},
		})
	})
	mux.HandleFunc("/queue/api/json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"items": []map[string]any{
				{"id": 99, "inQueueSince": 1700000001000, "why": "Waiting for executor", "task": map[string]string{"name": "api-svc"}},
			},
		})
	})
	mux.HandleFunc("/computer/api/json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"busyExecutors":  1,
			"totalExecutors": 6,
			"computer": []map[string]any{
				{
					"displayName": "Built-In Node",
					"executors": []map[string]any{
						{
							"number":   0,
							"progress": 65,
							"currentExecutable": map[string]any{
								"number":            12,
								"url":               "http://mock/job/web-app/12/",
								"fullDisplayName":   "web-app #12",
								"timestamp":         1700000000000,
								"estimatedDuration": 60000,
							},
						},
					},
				},
			},
		})
	})
	mux.HandleFunc("/job/web-app/buildWithParameters", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Jenkins-Crumb") != "crumb-abc" {
			http.Error(w, "missing crumb", http.StatusForbidden)
			return
		}
		if err := r.ParseForm(); err == nil && r.FormValue("BRANCH") == "release" {
			triggeredWithParam.Store(true)
		}
		w.Header().Set("Location", "http://mock/queue/item/100/")
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("/job/web-app/12/stop", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Jenkins-Crumb") != "crumb-abc" {
			http.Error(w, "missing crumb", http.StatusForbidden)
			return
		}
		stoppedBuild.Store(true)
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/queue/cancelItem", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Jenkins-Crumb") != "crumb-abc" || r.URL.Query().Get("id") != "99" {
			http.Error(w, "bad cancel", http.StatusBadRequest)
			return
		}
		canceledQueue.Store(true)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/job/web-app/12/logText/progressiveText", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Text-Size", "18")
		w.Header().Set("X-More-Data", "true")
		_, _ = w.Write([]byte("Building step 1...\n"))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := NewClient()
	inst := JenkinsInstance{ID: "jk-1", Name: "Mock", URL: srv.URL, Username: "admin", APIToken: "tok"}
	ctx := context.Background()

	testRes, err := client.TestConnection(ctx, inst)
	if err != nil || !testRes.OK || testRes.Version != "2.462.3" || testRes.NumExecutors != 6 {
		t.Fatalf("unexpected TestConnection: res=%+v err=%v", testRes, err)
	}

	ov, err := client.GetOverview(ctx, inst, "all")
	if err != nil {
		t.Fatalf("GetOverview: %v", err)
	}
	if ov.Version != "2.462.3" || len(ov.Jobs) != 1 || ov.Jobs[0].Status != "building" || !ov.Jobs[0].HasParameters {
		t.Fatalf("unexpected overview jobs: %+v", ov)
	}
	if len(ov.Queue) != 1 || ov.Executors.BusyExecutors != 1 || ov.Executors.Running[0].JobName != "web-app" {
		t.Fatalf("unexpected queue/executors: %+v / %+v", ov.Queue, ov.Executors)
	}

	if _, err := client.TriggerBuild(ctx, inst, "web-app", map[string]string{"BRANCH": "release"}); err != nil || !triggeredWithParam.Load() {
		t.Fatalf("TriggerBuild failed: err=%v flag=%v", err, triggeredWithParam.Load())
	}
	if err := client.StopBuild(ctx, inst, "web-app", 12); err != nil || !stoppedBuild.Load() {
		t.Fatalf("StopBuild failed: err=%v flag=%v", err, stoppedBuild.Load())
	}
	if err := client.CancelQueueItem(ctx, inst, 99); err != nil || !canceledQueue.Load() {
		t.Fatalf("CancelQueueItem failed: err=%v flag=%v", err, canceledQueue.Load())
	}
	chunk, err := client.GetBuildConsole(ctx, inst, "web-app", 12, 0)
	if err != nil || !chunk.HasMore || chunk.NextStart != 18 || !strings.Contains(chunk.Text, "Building step 1") {
		t.Fatalf("unexpected console chunk: %+v err=%v", chunk, err)
	}
}
