package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestGroupTagsAndSortedGetAll(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "servers.json")
	cm, err := NewConfigManager(cfgPath)
	if err != nil {
		t.Fatal(err)
	}

	_ = cm.Upsert(ServerConfig{ID: "s3", Name: "通用网关", Host: "10.0.0.3"})
	_ = cm.Upsert(ServerConfig{ID: "s1", Name: "物管-主库", Host: "10.0.0.1", Group: "  物管 ", Tags: []string{"核心", " 核心 ", "", "数据库"}})
	_ = cm.Upsert(ServerConfig{ID: "s2", Name: "团餐-应用", Host: "10.0.0.2", Group: "团餐", Tags: []string{"应用"}})
	_ = cm.Upsert(ServerConfig{ID: "s4", Name: "物管-应用", Host: "10.0.0.4", Group: "物管"})

	all := cm.GetAll(true)
	if len(all) != 4 {
		t.Fatalf("expected 4 servers, got %d", len(all))
	}

	first := all[0].(SafeServerConfig)
	second := all[1].(SafeServerConfig)
	third := all[2].(SafeServerConfig)
	fourth := all[3].(SafeServerConfig)

	if first.Group != "团餐" {
		t.Fatalf("expected 团餐 sorted first, got %q", first.Group)
	}
	if second.Group != "物管" || third.Group != "物管" {
		t.Fatalf("expected two 物管 grouped together, got %q and %q", second.Group, third.Group)
	}
	if len(second.Tags) != 2 && len(third.Tags) != 2 {
		t.Fatalf("expected deduplicated tags of len 2, got %+v / %+v", second.Tags, third.Tags)
	}
	if fourth.Group != "" || fourth.Name != "通用网关" {
		t.Fatalf("expected ungrouped server sorted last, got %+v", fourth)
	}
}

func TestImportWithOptionsPreservesCredentials(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "servers.json")
	cm, err := NewConfigManager(cfgPath)
	if err != nil {
		t.Fatal(err)
	}

	_ = cm.Upsert(ServerConfig{
		ID:       "s1",
		Name:     "物管-服务器1",
		Host:     "10.0.0.1",
		Port:     22,
		User:     "root",
		AuthType: "password",
		Password: "secret-password",
		Group:    "物管",
	})

	// Merge 导入脱敏配置（密码为空）与一台新主机，应自动保留原有 s1 的密码
	res, err := cm.ImportWithOptions([]ServerConfig{
		{ID: "s1", Name: "物管-服务器1-改名", Host: "10.0.0.1", Port: 22, User: "root", Group: "物管", Tags: []string{"核心"}},
		{ID: "s2", Name: "团餐-服务器1", Host: "10.0.0.2", Port: 22, User: "ubuntu", Group: "团餐"},
	}, "merge")
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 1 || res.Updated != 1 || res.Total != 2 {
		t.Fatalf("unexpected merge import result: %+v", res)
	}

	s1, ok := cm.Get("s1")
	if !ok || s1.Password != "secret-password" || s1.Name != "物管-服务器1-改名" {
		t.Fatalf("expected s1 credential preserved and name updated, got %+v", s1)
	}

	// Replace 模式只保留本次导入的列表
	resRep, err := cm.ImportWithOptions([]ServerConfig{
		{ID: "s2", Name: "团餐-服务器1", Host: "10.0.0.2", Port: 22, User: "ubuntu", Group: "团餐"},
	}, "replace")
	if err != nil {
		t.Fatal(err)
	}
	if resRep.Total != 1 || resRep.Updated != 1 {
		t.Fatalf("unexpected replace import result: %+v", resRep)
	}
	if _, exists := cm.Get("s1"); exists {
		t.Fatal("expected s1 removed in replace mode")
	}
}

func TestAttachmentPathsNormalizationAndUpdate(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "servers.json")
	cm, err := NewConfigManager(cfgPath)
	if err != nil {
		t.Fatal(err)
	}

	err = cm.Upsert(ServerConfig{
		ID:       "s1",
		Name:     "FastDFS节点1",
		Host:     "10.0.0.10",
		Port:     22,
		User:     "root",
		AuthType: "password",
		Password: "secret",
		AttachmentPaths: []AttachmentPath{
			{Name: " FastDFS主存储 ", Path: "/dataext/fastdfs/store_path/data/"},
			{Name: "重复路径", Path: "/dataext/fastdfs/store_path/data"},
			{Name: "非法相对路径", Path: "relative/path"},
			{Name: "空路径", Path: "   "},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	got, ok := cm.Get("s1")
	if !ok {
		t.Fatal("expected s1")
	}
	if len(got.AttachmentPaths) != 1 {
		t.Fatalf("expected 1 cleaned attachment path, got %+v", got.AttachmentPaths)
	}
	if got.AttachmentPaths[0].Name != "FastDFS主存储" || got.AttachmentPaths[0].Path != "/dataext/fastdfs/store_path/data" {
		t.Fatalf("unexpected cleaned attachment path: %+v", got.AttachmentPaths[0])
	}

	safe, err := cm.UpdateAttachmentPaths("s1", []AttachmentPath{
		{Name: "主附件", Path: "/dataext/fastdfs/store_path/data/"},
		{Name: "归档附件", Path: "/mnt/attachments/"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(safe.AttachmentPaths) != 2 || safe.AttachmentPaths[1].Path != "/mnt/attachments" {
		t.Fatalf("unexpected updated attachment paths: %+v", safe.AttachmentPaths)
	}

	// 确认密码凭据未因局部更新而丢失
	after, _ := cm.Get("s1")
	if after.Password != "secret" {
		t.Fatalf("expected password preserved, got %q", after.Password)
	}
}

func TestReorderPersistenceAndUpsertPreservesSortOrder(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "servers.json")
	cm, err := NewConfigManager(cfgPath)
	if err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"a", "b", "c", "d"} {
		_ = cm.Upsert(ServerConfig{ID: id, Name: "节点-" + id, Host: "10.0.0.1", Password: "pw-" + id})
	}

	// 只传部分有序 ID + 重复 ID + 不存在 ID，应正确顺延并落盘
	ordered, err := cm.Reorder([]string{"c", "invalid-id", "a", "c"})
	if err != nil {
		t.Fatalf("Reorder failed: %v", err)
	}
	if len(ordered) != 4 {
		t.Fatalf("expected 4 items after reorder, got %d", len(ordered))
	}
	gotIDs := []string{ordered[0].ID, ordered[1].ID, ordered[2].ID, ordered[3].ID}
	wantIDs := []string{"c", "a", "b", "d"}
	for i := range wantIDs {
		if gotIDs[i] != wantIDs[i] || ordered[i].SortOrder != i+1 {
			t.Fatalf("unexpected order at idx %d: got %v (sortOrder=%d), want %s", i, gotIDs, ordered[i].SortOrder, wantIDs[i])
		}
	}

	// 编辑已有节点而不传 sortOrder，应保持排序位置不变；新增节点应追加到末尾
	if err := cm.Upsert(ServerConfig{ID: "c", Name: "节点-c-已改名", Host: "10.0.0.9"}); err != nil {
		t.Fatal(err)
	}
	if err := cm.Upsert(ServerConfig{ID: "e", Name: "节点-e", Host: "10.0.0.5"}); err != nil {
		t.Fatal(err)
	}

	// 重新从磁盘加载，验证持久化生效且顺序为 c, a, b, d, e
	reloaded, err := NewConfigManager(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	all := reloaded.GetAll(true)
	wantAfterReload := []string{"c", "a", "b", "d", "e"}
	if len(all) != len(wantAfterReload) {
		t.Fatalf("expected %d servers after reload, got %d", len(wantAfterReload), len(all))
	}
	for i, wantID := range wantAfterReload {
		item := all[i].(SafeServerConfig)
		if item.ID != wantID {
			t.Fatalf("after reload idx %d got %s, want %s", i, item.ID, wantID)
		}
	}
	sc, _ := reloaded.Get("c")
	if sc.Password != "pw-c" || sc.Name != "节点-c-已改名" {
		t.Fatalf("expected password & rename preserved, got %+v", sc)
	}
}

func TestReorderConcurrencyStress(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "servers.json")
	cm, err := NewConfigManager(cfgPath)
	if err != nil {
		t.Fatal(err)
	}

	const hostCount = 40
	baseIDs := make([]string, 0, hostCount)
	for i := 0; i < hostCount; i++ {
		id := fmt.Sprintf("host-%02d", i)
		baseIDs = append(baseIDs, id)
		if err := cm.Upsert(ServerConfig{
			ID:       id,
			Name:     fmt.Sprintf("压测节点-%02d", i),
			Host:     fmt.Sprintf("192.0.2.%d", i+1),
			Password: "pwd",
			Group:    fmt.Sprintf("分组-%d", i%4),
		}); err != nil {
			t.Fatal(err)
		}
	}

	const workers = 32
	const iters = 30
	var wg sync.WaitGroup
	errCh := make(chan error, workers*iters)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(seed int64) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(seed))
			for step := 0; step < iters; step++ {
				switch step % 3 {
				case 0:
					perm := append([]string(nil), baseIDs...)
					rng.Shuffle(len(perm), func(i, j int) { perm[i], perm[j] = perm[j], perm[i] })
					res, rErr := cm.Reorder(perm)
					if rErr != nil {
						errCh <- rErr
						return
					}
					if len(res) != hostCount {
						errCh <- fmt.Errorf("reorder returned %d items, want %d", len(res), hostCount)
						return
					}
				case 1:
					all := cm.GetAll(true)
					if len(all) != hostCount {
						errCh <- fmt.Errorf("GetAll returned %d items, want %d", len(all), hostCount)
						return
					}
				case 2:
					pick := baseIDs[rng.Intn(len(baseIDs))]
					if uErr := cm.Upsert(ServerConfig{ID: pick, Name: "压测节点-" + pick, Host: "192.0.2.99"}); uErr != nil {
						errCh <- uErr
						return
					}
				}
			}
		}(int64(w + 100))
	}

	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatalf("concurrent reorder stress error: %v", e)
	}

	// 验证最终落盘的 JSON 无损且包含全部 40 个唯一节点
	reloaded, err := NewConfigManager(cfgPath)
	if err != nil {
		t.Fatalf("failed to reload json after stress test: %v", err)
	}
	all := reloaded.GetAll(true)
	if len(all) != hostCount {
		t.Fatalf("expected %d hosts after stress, got %d", hostCount, len(all))
	}
	seen := make(map[string]struct{}, hostCount)
	for idx, raw := range all {
		item := raw.(SafeServerConfig)
		seen[item.ID] = struct{}{}
		if item.SortOrder != idx+1 {
			t.Fatalf("expected contiguous sortOrder %d at idx %d, got %d", idx+1, idx, item.SortOrder)
		}
	}
	if len(seen) != hostCount {
		t.Fatalf("expected %d unique host IDs, got %d", hostCount, len(seen))
	}
}

func TestCredentialsEncryptedOnDiskAndDecryptedInMemory(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "servers.json")
	cm, err := NewConfigManager(cfgPath)
	if err != nil {
		t.Fatalf("NewConfigManager failed: %v", err)
	}

	want := ServerConfig{
		ID:         "enc-node-1",
		Name:       "加密测试机",
		Host:       "10.10.10.10",
		Port:       2222,
		User:       "ops-deploy",
		Password:   "P@ssw0rd-VerySecret!",
		PrivateKey: "-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjE=\n-----END OPENSSH PRIVATE KEY-----",
		Passphrase: "KeyUnlock#8899",
	}
	if err := cm.Upsert(want); err != nil {
		t.Fatalf("Upsert failed: %v", err)
	}

	// 1. 磁盘 JSON 中禁止出现任何明文凭据，全部须带 enc:v1: 前缀
	rawBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read servers.json failed: %v", err)
	}
	rawText := string(rawBytes)
	for _, secret := range []string{want.User, want.Password, "b3BlbnNzaC1rZXktdjE=", want.Passphrase} {
		if strings.Contains(rawText, secret) {
			t.Fatalf("plaintext secret leaked in servers.json: %q", secret)
		}
	}

	var diskList []ServerConfig
	if err := json.Unmarshal(rawBytes, &diskList); err != nil {
		t.Fatalf("unmarshal disk servers.json failed: %v", err)
	}
	if len(diskList) != 1 {
		t.Fatalf("expected 1 disk entry, got %d", len(diskList))
	}
	diskItem := diskList[0]
	for name, val := range map[string]string{
		"user":       diskItem.User,
		"password":   diskItem.Password,
		"privateKey": diskItem.PrivateKey,
		"passphrase": diskItem.Passphrase,
	} {
		if !strings.HasPrefix(val, CipherPrefix) {
			t.Fatalf("disk field %s expected prefix %s, got %q", name, CipherPrefix, val)
		}
	}

	// 2. 内存与重新加载后的实例均应完整还原明文
	gotMem, ok := cm.Get(want.ID)
	if !ok {
		t.Fatalf("server missing in memory")
	}
	if gotMem.User != want.User || gotMem.Password != want.Password || gotMem.PrivateKey != want.PrivateKey || gotMem.Passphrase != want.Passphrase {
		t.Fatalf("in-memory credentials mismatch: got %+v", gotMem)
	}

	cmReloaded, err := NewConfigManager(cfgPath)
	if err != nil {
		t.Fatalf("reload NewConfigManager failed: %v", err)
	}
	gotReload, ok := cmReloaded.Get(want.ID)
	if !ok {
		t.Fatalf("reloaded server missing")
	}
	if gotReload.User != want.User || gotReload.Password != want.Password || gotReload.PrivateKey != want.PrivateKey || gotReload.Passphrase != want.Passphrase {
		t.Fatalf("reloaded credentials mismatch: got %+v", gotReload)
	}
}

func TestAutoMigrateLegacyPlaintextServersJSON(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "servers.json")
	legacyJSON := `[
  {
    "id": "legacy-1",
    "name": "老版本明文主机",
    "host": "192.168.10.20",
    "port": 22,
    "user": "legacyadmin",
    "password": "LegacyPlainPassword#123",
    "privateKey": "",
    "passphrase": "",
    "sortOrder": 1
  }
]`
	if err := os.WriteFile(cfgPath, []byte(legacyJSON), 0600); err != nil {
		t.Fatalf("write legacy servers.json failed: %v", err)
	}

	cm, err := NewConfigManager(cfgPath)
	if err != nil {
		t.Fatalf("NewConfigManager migration failed: %v", err)
	}
	got, ok := cm.Get("legacy-1")
	if !ok {
		t.Fatalf("migrated server not found in memory")
	}
	if got.User != "legacyadmin" || got.Password != "LegacyPlainPassword#123" {
		t.Fatalf("migrated plaintext mismatch: %+v", got)
	}

	rawAfter, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read migrated servers.json failed: %v", err)
	}
	if strings.Contains(string(rawAfter), "legacyadmin") || strings.Contains(string(rawAfter), "LegacyPlainPassword#123") {
		t.Fatalf("legacy plaintext remained on disk after migration: %s", string(rawAfter))
	}
	var diskList []ServerConfig
	if err := json.Unmarshal(rawAfter, &diskList); err != nil {
		t.Fatalf("unmarshal migrated file failed: %v", err)
	}
	if !strings.HasPrefix(diskList[0].User, CipherPrefix) || !strings.HasPrefix(diskList[0].Password, CipherPrefix) {
		t.Fatalf("expected encrypted fields after migration, got user=%q password=%q", diskList[0].User, diskList[0].Password)
	}
}

func TestDecryptFailWithWrongKeyDoesNotOverwriteFile(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "servers.json")
	v1, err := NewVaultWithKey(bytes.Repeat([]byte{0x11}, 32))
	if err != nil {
		t.Fatal(err)
	}
	v2, err := NewVaultWithKey(bytes.Repeat([]byte{0x22}, 32))
	if err != nil {
		t.Fatal(err)
	}

	cm1, err := NewConfigManagerWithVault(cfgPath, v1)
	if err != nil {
		t.Fatal(err)
	}
	if err := cm1.Upsert(ServerConfig{
		ID:       "s-key",
		Name:     "密钥隔离测试",
		Host:     "10.0.0.8",
		User:     "root",
		Password: "VerySecretPassword",
	}); err != nil {
		t.Fatal(err)
	}

	beforeBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}

	// 错误密钥拒绝启动且不得破坏磁盘文件
	if _, err := NewConfigManagerWithVault(cfgPath, v2); err == nil {
		t.Fatalf("expected error loading encrypted config with wrong vault key")
	}
	afterWrongKeyBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(beforeBytes, afterWrongKeyBytes) {
		t.Fatalf("servers.json was unexpectedly modified on failed key load")
	}

	// 篡改密文后同密钥加载也应报校验错误
	var list []ServerConfig
	if err := json.Unmarshal(beforeBytes, &list); err != nil {
		t.Fatal(err)
	}
	list[0].Password = list[0].Password[:len(list[0].Password)-2] + "AA"
	tamperedBytes, _ := json.MarshalIndent(list, "", "  ")
	if err := os.WriteFile(cfgPath, tamperedBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewConfigManagerWithVault(cfgPath, v1); err == nil {
		t.Fatalf("expected tamper verification error on modified ciphertext")
	}
}

func TestExportEnvelopeEncryptDecryptRoundTrip(t *testing.T) {
	sample := []byte(`[{"id":"n1","user":"root","password":"Secret!@#"}]`)
	if _, err := EncryptExportPayload(sample, "   "); err == nil {
		t.Fatalf("expected error for blank passphrase")
	}
	env, err := EncryptExportPayload(sample, "CrossDevice-Pass-2026")
	if err != nil {
		t.Fatalf("EncryptExportPayload failed: %v", err)
	}
	if env.Algorithm != ExportEncAlgorithm || env.Iterations != ExportEncIterations {
		t.Fatalf("unexpected envelope metadata: %+v", env)
	}
	if _, err := DecryptExportPayload(env, "WrongPass"); err == nil {
		t.Fatalf("expected error decrypting with wrong passphrase")
	}
	plain, err := DecryptExportPayload(env, "CrossDevice-Pass-2026")
	if err != nil {
		t.Fatalf("DecryptExportPayload failed: %v", err)
	}
	if !bytes.Equal(plain, sample) {
		t.Fatalf("decrypted payload mismatch: got %q, want %q", string(plain), string(sample))
	}
}
