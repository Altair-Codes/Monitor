package config

import (
	"path/filepath"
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
