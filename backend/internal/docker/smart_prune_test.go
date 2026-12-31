package docker

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func boolPtr(v bool) *bool { return &v }
func intPtr(v int) *int    { return &v }

func TestParseDockerCreatedAt(t *testing.T) {
	cases := []struct {
		raw      string
		wantOK   bool
		wantYear int
		wantMon  time.Month
		wantDay  int
	}{
		{"2026-12-01 15:20:30 +0800 CST", true, 2026, time.December, 1},
		{"2026-12-01 07:20:30 +0000 UTC", true, 2026, time.December, 1},
		{"2026-12-01 15:20:30 +0800 +08", true, 2026, time.December, 1},
		{"2026-12-01 15:20:30 +0800 +0800", true, 2026, time.December, 1},
		{"2026-12-01T15:20:30+08:00", true, 2026, time.December, 1},
		{"", false, 0, 0, 0},
		{"not-a-date", false, 0, 0, 0},
	}

	for _, tc := range cases {
		got, ok := parseDockerCreatedAt(tc.raw)
		if ok != tc.wantOK {
			t.Fatalf("parseDockerCreatedAt(%q) ok=%v, want %v", tc.raw, ok, tc.wantOK)
		}
		if ok {
			if got.Year() != tc.wantYear || got.Month() != tc.wantMon || got.Day() != tc.wantDay {
				t.Fatalf("parseDockerCreatedAt(%q) = %v, want %04d-%02d-%02d", tc.raw, got, tc.wantYear, tc.wantMon, tc.wantDay)
			}
		}
	}
}

func TestParseDockerSizeBytesAndFormat(t *testing.T) {
	if got := parseDockerSizeBytes("512B"); got != 512 {
		t.Fatalf("512B = %d, want 512", got)
	}
	if got := parseDockerSizeBytes("125MB"); got != 125_000_000 {
		t.Fatalf("125MB = %d, want 125000000", got)
	}
	if got := parseDockerSizeBytes("1.5GB"); got != 1_500_000_000 {
		t.Fatalf("1.5GB = %d, want 1500000000", got)
	}
	if got := parseDockerSizeBytes("2MiB"); got != 2*1024*1024 {
		t.Fatalf("2MiB = %d, want %d", got, 2*1024*1024)
	}
	if got := parseDockerSizeBytes("1GiB"); got != 1024*1024*1024 {
		t.Fatalf("1GiB = %d, want %d", got, 1024*1024*1024)
	}
	if got := formatBytesHuman(1_500_000_000); got != "1.50 GB" {
		t.Fatalf("formatBytesHuman(1.5e9) = %q, want 1.50 GB", got)
	}
}

func TestParseSmartPruneSnapshot(t *testing.T) {
	sample := `===IMAGES===
{"ID":"sha256:aaa1111111111111","Repository":"registry.local/api","Tag":"v2","CreatedSince":"2 days ago","CreatedAt":"2026-12-16 10:00:00 +0800 CST","Size":"200MB"}
{"ID":"sha256:bbb2222222222222","Repository":"<none>","Tag":"<none>","CreatedSince":"3 weeks ago","CreatedAt":"2026-11-20 09:00:00 +0800 CST","Size":"150MB"}
===CONTAINERS===
/api-prod|sha256:aaa1111111111111|running
/api-old|sha256:bbb2222222222222|exited
`
	images, used := parseSmartPruneSnapshot(sample)
	if len(images) != 2 {
		t.Fatalf("expected 2 images, got %d", len(images))
	}
	if got := used["sha256:aaa1111111111111"]; len(got) != 1 || got[0] != "api-prod (running)" {
		t.Fatalf("unexpected used map for aaa: %v", got)
	}
	if got := used["sha256:bbb2222222222222"]; len(got) != 1 || got[0] != "api-old (exited)" {
		t.Fatalf("unexpected used map for bbb: %v", got)
	}
}

func makeTestImage(hexID, repo, tag, createdAt, size string) ImageInfo {
	return ImageInfo{
		ID:        "sha256:" + hexID + strings.Repeat("0", 64-len(hexID)),
		Repository: repo,
		Tag:       tag,
		CreatedAt: createdAt,
		Size:      size,
	}
}

func fullTestID(hexID string) string {
	return "sha256:" + hexID + strings.Repeat("0", 64-len(hexID))
}

func TestBuildSmartPrunePlan_CutoffBoundary(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 18, 10, 20, 36, 0, loc)
	// 当天 00:00 为 2026-12-18 00:00:00 +0800；往前 7 天为 2026-12-11 00:00:00 +0800
	// 使用悬空镜像排除仓库最近构建保护，纯验证时间边界
	images := []ImageInfo{
		makeTestImage("1111", "<none>", "<none>", "2026-12-11 00:00:00 +0800 +08", "100MB"), // 边界整点，保留
		makeTestImage("2222", "<none>", "<none>", "2026-12-10 23:59:59 +0800 +08", "100MB"), // 边界前1秒，清理
		makeTestImage("3333", "<none>", "<none>", "2026-12-10 15:59:59 +0000 UTC", "100MB"), // 等价UTC边界前1秒，清理
		makeTestImage("4444", "<none>", "<none>", "2026-12-10 16:00:00 +0000 UTC", "100MB"), // 等价CST 2026-12-11 00:00:00，保留
	}

	plan, err := buildSmartPrunePlan(images, map[string][]string{}, now, SmartPruneOptions{
		RetentionDays:   7,
		TZOffsetMinutes: intPtr(480),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if plan.DeleteCount != 2 || plan.KeepCount != 2 {
		t.Fatalf("got delete=%d keep=%d, want delete=2 keep=2", plan.DeleteCount, plan.KeepCount)
	}
	if plan.CutoffDisplay != "2026-12-11 00:00:00" {
		t.Fatalf("cutoffDisplay = %q, want 2026-12-11 00:00:00", plan.CutoffDisplay)
	}
}

func TestBuildSmartPrunePlan_ActiveRepoRollbackAndRetention(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 18, 10, 20, 36, 0, loc)

	// 场景 A：上一版本在一周内 -> v10(使用中,2d)、v9(未使用,5d)、v8(未使用,10d)、v7(未使用,20d)
	// 场景 B：上一版本早于一周 -> b2(使用中,2d)、b1(未使用,15d)、b0(未使用,30d) -> b1必须因可还原保护而保留！
	// 场景 C：运行中镜像本身早于一周 -> c2(使用中,20d)、c1(未使用,35d)、c0(未使用,50d) -> c2+c1保留，c0清理
	images := []ImageInfo{
		makeTestImage("a10", "app/a", "v10", "2026-12-16 10:00:00 +0800 CST", "100MB"),
		makeTestImage("a09", "app/a", "v9", "2026-12-13 10:00:00 +0800 CST", "100MB"),
		makeTestImage("a08", "app/a", "v8", "2026-12-08 10:00:00 +0800 CST", "100MB"),
		makeTestImage("a07", "app/a", "v7", "2026-11-28 10:00:00 +0800 CST", "100MB"),

		makeTestImage("b02", "app/b", "v2", "2026-12-16 10:00:00 +0800 CST", "200MB"),
		makeTestImage("b01", "app/b", "v1", "2026-12-03 10:00:00 +0800 CST", "200MB"),
		makeTestImage("b00", "app/b", "v0", "2026-11-18 10:00:00 +0800 CST", "200MB"),

		makeTestImage("c02", "app/c", "v2", "2026-11-28 10:00:00 +0800 CST", "300MB"),
		makeTestImage("c01", "app/c", "v1", "2026-11-13 10:00:00 +0800 CST", "300MB"),
		makeTestImage("c00", "app/c", "v0", "2026-10-29 10:00:00 +0800 CST", "300MB"),
	}
	used := map[string][]string{
		fullTestID("a10"): {"svc-a (running)"},
		fullTestID("b02"): {"svc-b (running)"},
		fullTestID("c02"): {"svc-c (exited)"}, // 已停止容器同样受保护
	}

	plan, err := buildSmartPrunePlan(images, used, now, SmartPruneOptions{RetentionDays: 7})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	deletedRefs := make(map[string]bool)
	for _, d := range plan.ToDelete {
		deletedRefs[d.DeleteRef] = true
	}
	expectedDeleted := []string{"app/a:v8", "app/a:v7", "app/b:v0", "app/c:v0"}
	if len(deletedRefs) != len(expectedDeleted) {
		t.Fatalf("deleted = %v, want %v", deletedRefs, expectedDeleted)
	}
	for _, ref := range expectedDeleted {
		if !deletedRefs[ref] {
			t.Fatalf("expected %s to be deleted, got %v", ref, deletedRefs)
		}
	}

	keptByRef := make(map[string]SmartPruneImageItem)
	for _, k := range plan.ToKeep {
		keptByRef[k.DeleteRef] = k
	}
	if keptByRef["app/b:v1"].Reason != KeepReasonRollback || !keptByRef["app/b:v1"].IsRollback {
		t.Fatalf("expected app/b:v1 protected as rollback, got %+v", keptByRef["app/b:v1"])
	}
	if keptByRef["app/c:v1"].Reason != KeepReasonRollback {
		t.Fatalf("expected app/c:v1 protected as rollback, got %+v", keptByRef["app/c:v1"])
	}
	if keptByRef["app/c:v2"].Reason != KeepReasonInUse {
		t.Fatalf("expected app/c:v2 (exited container) protected as in_use, got %+v", keptByRef["app/c:v2"])
	}
}

func TestBuildSmartPrunePlan_SharedImageIDMultiTag(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, loc)

	// v10 与 latest 共用同一 FullID，latest 正被容器使用 -> 必须识别真正前一个不同 ID 的 v9 (15天前) 为可还原！
	// 同时 v8-a 和 v8-b 共用同一旧 FullID -> 两个 tag 都应被清理，且预计可释放空间仅计 1 次 500MB
	images := []ImageInfo{
		makeTestImage("aa10", "app/x", "latest", "2026-12-16 10:00:00 +0800 CST", "400MB"),
		makeTestImage("aa10", "app/x", "v10", "2026-12-16 10:00:00 +0800 CST", "400MB"),
		makeTestImage("aa09", "app/x", "v9", "2026-12-03 10:00:00 +0800 CST", "400MB"),
		makeTestImage("aa08", "app/x", "v8-a", "2026-11-25 10:00:00 +0800 CST", "500MB"),
		makeTestImage("aa08", "app/x", "v8-b", "2026-11-25 10:00:00 +0800 CST", "500MB"),
	}
	used := map[string][]string{
		fullTestID("aa10"): {"svc-x (running)"},
	}

	plan, err := buildSmartPrunePlan(images, used, now, SmartPruneOptions{RetentionDays: 7})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if plan.DeleteCount != 2 {
		t.Fatalf("expected 2 delete items (v8-a, v8-b), got %d (%+v)", plan.DeleteCount, plan.ToDelete)
	}
	if plan.EstimatedReclaimableBytes != 500_000_000 {
		t.Fatalf("expected deduplicated reclaim bytes 500000000, got %d", plan.EstimatedReclaimableBytes)
	}
	foundV9 := false
	for _, k := range plan.ToKeep {
		if k.DeleteRef == "app/x:v9" && k.Reason == KeepReasonRollback {
			foundV9 = true
		}
	}
	if !foundV9 {
		t.Fatalf("expected app/x:v9 protected as rollback when v10 shares ID with running latest")
	}
}

func TestBuildSmartPrunePlan_UnusedRepoAndUnknownTime(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, loc)

	images := []ImageInfo{
		makeTestImage("d02", "app/idle", "v2", "2026-12-01 10:00:00 +0800 CST", "100MB"),
		makeTestImage("d01", "app/idle", "v1", "2026-11-20 10:00:00 +0800 CST", "100MB"),
		makeTestImage("e01", "<none>", "<none>", "2026-11-20 10:00:00 +0800 CST", "100MB"),
		makeTestImage("f01", "app/badtime", "v1", "invalid-timestamp", "100MB"),
	}

	// 默认保留无容器仓库最近 1 次构建
	planKeep, err := buildSmartPrunePlan(images, map[string][]string{}, now, SmartPruneOptions{
		RetentionDays:        7,
		KeepUnusedRepoLatest: boolPtr(true),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if planKeep.DeleteCount != 2 {
		t.Fatalf("KeepUnusedRepoLatest=true: expected 2 deleted (app/idle:v1 + dangling), got %d", planKeep.DeleteCount)
	}
	// app/badtime 应被 fail-safe 保护
	for _, d := range planKeep.ToDelete {
		if d.Repository == "app/badtime" {
			t.Fatalf("image with unknown time should never be deleted")
		}
	}

	// 关闭 KeepUnusedRepoLatest 后，app/idle:v2 也应进入清理范围
	planNoKeep, err := buildSmartPrunePlan(images, map[string][]string{}, now, SmartPruneOptions{
		RetentionDays:        7,
		KeepUnusedRepoLatest: boolPtr(false),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if planNoKeep.DeleteCount != 3 {
		t.Fatalf("KeepUnusedRepoLatest=false: expected 3 deleted, got %d", planNoKeep.DeleteCount)
	}
}

func TestSmartPruneExecTargetsAndParseOutput(t *testing.T) {
	items := []SmartPruneImageItem{
		{ID: "111", FullID: "sha256:111", Repository: "<none>", Tag: "<none>", DeleteRef: "sha256:111", Size: "50MB", SizeBytes: 50_000_000},
		{ID: "222", FullID: "sha256:222", Repository: "app/a", Tag: "v1", DeleteRef: "app/a:v1", Size: "100MB", SizeBytes: 100_000_000},
		{ID: "222", FullID: "sha256:222", Repository: "<none>", Tag: "<none>", DeleteRef: "sha256:222", Size: "100MB", SizeBytes: 100_000_000},
	}

	// 验证有效 Tag 排在 <none> 之前且 targets 交集生效
	targets := buildSmartPruneExecTargets(items, []string{"app/a:v1", "sha256:222"})
	if len(targets) != 2 || targets[0].DeleteRef != "app/a:v1" || targets[1].DeleteRef != "sha256:222" {
		t.Fatalf("unexpected ordered targets: %+v", targets)
	}

	script := buildSmartPruneScript(targets)
	if strings.Contains(script, "docker rmi -f") {
		t.Fatalf("smart prune script must never use -f: %s", script)
	}
	if !strings.Contains(script, "docker rmi 'app/a:v1'") {
		t.Fatalf("expected quoted target in script: %s", script)
	}

	rawOut := fmt.Sprintf(`===SMART_PRUNE_BEGIN|0===
===SMART_PRUNE_STATUS|0|OK===
Untagged: app/a:v1
Deleted: sha256:222
===SMART_PRUNE_END|0===
===SMART_PRUNE_BEGIN|1===
===SMART_PRUNE_STATUS|1|ERR===
Error response from daemon: No such image: sha256:222
===SMART_PRUNE_END|1===`)

	parsed := parseSmartPruneExecOutput(targets, rawOut)
	if len(parsed) != 2 || !parsed[0].Success || !parsed[1].Success {
		t.Fatalf("expected both succeeded (second auto-cleaned by first tag removal), got %+v", parsed)
	}
}

func TestBuildSmartPrunePlan_SameTagOverwriteDanglingRollback(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 24, 15, 45, 0, 0, loc)

	// 模拟同 Tag 被覆盖场景：最新 v20261224-sqprd 正在运行；紧邻 10 天前的上一构建已变为 <none>；
	// 20 天前存在更早的具名 Tag v20261222-sqprd -> 应优先保护 10 天前的紧邻 <none> 构建，而非跳过它去保护 20 天前的旧 Tag。
	images := []ImageInfo{
		makeTestImage("7dcb", "abcsys.cn/roc/ui/roc-ui-compose", "v20261224-sqprd", "2026-12-24 15:28:00 +0800 CST", "5.92GB"),
		makeTestImage("cb1b", "abcsys.cn/roc/ui/roc-ui-compose", "<none>", "2026-12-14 12:35:00 +0800 CST", "5.92GB"),
		makeTestImage("7c95", "abcsys.cn/roc/ui/roc-ui-compose", "v20261222-sqprd", "2026-12-04 17:28:00 +0800 CST", "5.92GB"),
	}
	used := map[string][]string{
		fullTestID("7dcb"): {"roc-ui-compose (running)"},
	}

	plan, err := buildSmartPrunePlan(images, used, now, SmartPruneOptions{RetentionDays: 7})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if plan.DeleteCount != 1 || plan.ToDelete[0].DeleteRef != "abcsys.cn/roc/ui/roc-ui-compose:v20261222-sqprd" {
		t.Fatalf("expected only v20261222-sqprd deleted, got %+v", plan.ToDelete)
	}

	keptByID := make(map[string]SmartPruneImageItem)
	for _, k := range plan.ToKeep {
		keptByID[k.FullID] = k
	}
	if got := keptByID[fullTestID("cb1b")]; got.Reason != KeepReasonRollback || !got.IsRollback {
		t.Fatalf("expected 10d-old adjacent <none> build protected as rollback, got %+v", got)
	}
}

func TestParseSmartPruneSnapshotFull_DockerStorageAndReclaimCap(t *testing.T) {
	sample := `===IMAGES===
{"ID":"sha256:111111111111aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","Repository":"app/svc","Tag":"v1","CreatedSince":"3 weeks ago","CreatedAt":"2026-11-20 10:00:00 +0800 CST","Size":"1.5GB"}
{"ID":"sha256:222222222222bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","Repository":"app/svc","Tag":"v2","CreatedSince":"2 weeks ago","CreatedAt":"2026-12-01 10:00:00 +0800 CST","Size":"1.5GB"}
{"ID":"sha256:333333333333cccccccccccccccccccccccccccccccccccccccccccccccccccc","Repository":"app/svc","Tag":"v3","CreatedSince":"2 days ago","CreatedAt":"2026-12-26 10:00:00 +0800 CST","Size":"1.5GB"}
===CONTAINERS===
===DOCKER_DF===
{"Active":"0","Reclaimable":"1.6GB (100%)","Size":"1.6GB","TotalCount":"3","Type":"Images"}
{"Active":"0","Reclaimable":"397.2GB","Size":"397.2GB","TotalCount":"150","Type":"Build Cache"}
===DOCKER_DF_V===
REPOSITORY   TAG   IMAGE ID       CREATED       SIZE    SHARED SIZE   UNIQUE SIZE   CONTAINERS
app/svc      v1    111111111111   3 weeks ago   1.5GB   1.48GB        20MB          0
app/svc      v2    222222222222   2 weeks ago   1.5GB   1.48GB        25MB          0
app/svc      v3    333333333333   2 days ago    1.5GB   1.48GB        15MB          0
===DOCKER_ROOT===
ROOT=/syswin/docker
/dev/vdb1 516947968 128974848 361758720 27% /syswin
`
	images, used, extra := parseSmartPruneSnapshotFull(sample)
	if len(images) != 3 {
		t.Fatalf("expected 3 images, got %d", len(images))
	}
	if extra.Storage == nil || !extra.Storage.HasSystemDF {
		t.Fatalf("expected docker storage parsed, got %+v", extra.Storage)
	}
	if extra.Storage.RootDir != "/syswin/docker" || extra.Storage.MountPoint != "/syswin" {
		t.Fatalf("unexpected docker root/mount: %+v", extra.Storage)
	}
	if extra.Storage.ImagesReclaimableBytes != 1_600_000_000 {
		t.Fatalf("unexpected images reclaimable: %d", extra.Storage.ImagesReclaimableBytes)
	}
	if extra.Storage.BuildCacheCount != 150 || extra.Storage.BuildCacheReclaimableBytes != 397_200_000_000 {
		t.Fatalf("unexpected build cache stats: %+v", extra.Storage)
	}

	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 28, 16, 0, 0, 0, loc)
	plan, err := buildSmartPrunePlan(images, used, now, SmartPruneOptions{
		RetentionDays:        7,
		KeepUnusedRepoLatest: boolPtr(true),
		TZOffsetMinutes:      intPtr(480),
	})
	if err != nil {
		t.Fatalf("buildSmartPrunePlan failed: %v", err)
	}
	applyDockerStorageToSmartPrunePlan(plan, extra)

	// 待清理 v1 + v2 虚拟累加 3.0GB，但宿主机镜像实际仅占 1.6GB，必须封顶在 1.6GB 且独享保底 45MB
	if plan.VirtualReclaimableBytes != 3_000_000_000 {
		t.Fatalf("expected virtualSum 3GB, got %d", plan.VirtualReclaimableBytes)
	}
	if !plan.EstimatedReclaimableCapped || plan.EstimatedReclaimableBytes != 1_600_000_000 {
		t.Fatalf("expected capped at 1.6GB, got capped=%v bytes=%d label=%q", plan.EstimatedReclaimableCapped, plan.EstimatedReclaimableBytes, plan.EstimatedReclaimable)
	}
	if plan.UniqueReclaimableBytes != 45_000_000 {
		t.Fatalf("expected unique sum 45MB, got %d", plan.UniqueReclaimableBytes)
	}
	if !strings.Contains(plan.EstimatedReclaimable, "45.00 MB") || !strings.Contains(plan.EstimatedReclaimable, "1.60 GB") {
		t.Fatalf("unexpected estimated range label: %q", plan.EstimatedReclaimable)
	}
}

func TestParseBuilderPruneReclaimedBytes(t *testing.T) {
	out := `ID                          RECLAIMABLE   SIZE      LAST ACCESSED
a3slb2kao3kjfkc881g2z8abf   true          1.594GB   6 months ago
Total:  357.8GB`
	if got := parseBuilderPruneReclaimedBytes(out); got != 357_800_000_000 {
		t.Fatalf("expected 357800000000, got %d", got)
	}

	out2 := "Total reclaimed space: 12.5GB\n"
	if got := parseBuilderPruneReclaimedBytes(out2); got != 12_500_000_000 {
		t.Fatalf("expected 12500000000, got %d", got)
	}
}

func TestSmartPrune_DockerSystemDFTimeoutGracefulDegrade(t *testing.T) {
	script := buildBoundedDockerDFScript(6)
	if !strings.Contains(script, "timeout 6 docker system df") || !strings.Contains(script, "===DOCKER_DF_TIMEOUT===") {
		t.Fatalf("expected bounded timeout wrapper in script: %s", script)
	}
	if strings.Contains(script, "docker system df -v") {
		t.Fatalf("script must not run slow docker system df -v: %s", script)
	}

	// 模拟 60+ 容器生产机 docker system df 超时熔断，但 IMAGES / CONTAINERS / DOCKER_ROOT 完整返回
	sample := `===IMAGES===
{"ID":"sha256:111111111111aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","Repository":"app/ui","Tag":"v1","CreatedSince":"3 weeks ago","CreatedAt":"2026-11-20 10:00:00 +0800 CST","Size":"6GB"}
{"ID":"sha256:222222222222bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","Repository":"app/ui","Tag":"v2","CreatedSince":"2 weeks ago","CreatedAt":"2026-12-01 10:00:00 +0800 CST","Size":"6GB"}
{"ID":"sha256:333333333333cccccccccccccccccccccccccccccccccccccccccccccccccccc","Repository":"app/ui","Tag":"v3","CreatedSince":"1 day ago","CreatedAt":"2026-12-30 10:00:00 +0800 CST","Size":"6GB"}
===CONTAINERS===
/ui-prod|sha256:333333333333cccccccccccccccccccccccccccccccccccccccccccccccccccc|running
===DOCKER_ROOT===
ROOT=/var/lib/docker
/dev/vda2 10485760 5242880 5242880 50% /
===DOCKER_DF===
===DOCKER_DF_TIMEOUT===
`
	images, used, extra := parseSmartPruneSnapshotFull(sample)
	if len(images) != 3 {
		t.Fatalf("expected 3 images, got %d", len(images))
	}
	if extra.Storage == nil || !extra.Storage.SystemDFTimedOut || extra.Storage.HasSystemDF {
		t.Fatalf("expected SystemDFTimedOut=true and HasSystemDF=false, got %+v", extra.Storage)
	}
	if extra.Storage.RootDir != "/var/lib/docker" || extra.Storage.MountPoint != "/" {
		t.Fatalf("expected root & mount preserved on timeout, got %+v", extra.Storage)
	}

	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, loc)
	plan, err := buildSmartPrunePlan(images, used, now, SmartPruneOptions{
		RetentionDays:   7,
		TZOffsetMinutes: intPtr(480),
	})
	if err != nil {
		t.Fatalf("buildSmartPrunePlan failed: %v", err)
	}
	applyDockerStorageToSmartPrunePlan(plan, extra)

	// v3 运行中，v2 作为上一版本受保护，仅 v1(6GB) 待清理；分区已用仅 5GiB (5368709120B)，应被封顶不超磁盘已用
	if plan.DeleteCount != 1 {
		t.Fatalf("expected 1 delete item, got %d", plan.DeleteCount)
	}
	if !plan.EstimatedReclaimableCapped || plan.EstimatedReclaimableBytes != 5242880*1024 {
		t.Fatalf("expected estimate capped by mount used bytes, got capped=%v bytes=%d label=%q", plan.EstimatedReclaimableCapped, plan.EstimatedReclaimableBytes, plan.EstimatedReclaimable)
	}
}
