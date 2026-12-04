package storage

import (
	"fmt"
	"testing"
	"time"
)

func TestValidateDeletablePathSafetyAndDoubleConfirm(t *testing.T) {
	// 禁止删除根目录和所有一级顶层目录
	blockedPaths := []string{
		"/",
		"/etc",
		"/usr",
		"/var",
		"/dataext",
		"/opt/",
		"/data/../../etc",
		"relative/file.txt",
		"",
	}
	for _, p := range blockedPaths {
		if _, err := ValidateDeletablePath(p, "etc"); err == nil {
			t.Fatalf("expected path %q to be rejected by delete guard", p)
		}
	}

	// 口令不匹配时必须拦截
	target := "/dataext/fastdfs/store_path/data/00/02/test.jpg"
	if _, err := ValidateDeletablePath(target, "wrong-name.jpg"); err == nil {
		t.Fatal("expected mismatch confirmName to be rejected")
	}

	// 二级及以下路径且口令严格一致才允许放行
	clean, err := ValidateDeletablePath(target, "test.jpg")
	if err != nil {
		t.Fatalf("expected valid deletable path, got: %v", err)
	}
	if clean != target {
		t.Fatalf("expected %q, got %q", target, clean)
	}
}

func TestValidateUploadFileName(t *testing.T) {
	invalid := []string{"", "  ", ".", "..", "../a.txt", "sub/a.txt", `sub\a.txt`, "bad\x00.txt"}
	for _, name := range invalid {
		if _, err := ValidateUploadFileName(name); err == nil {
			t.Fatalf("expected invalid upload file name %q to be rejected", name)
		}
	}

	got, err := ValidateUploadFileName("  nginx-prod.conf  ")
	if err != nil || got != "nginx-prod.conf" {
		t.Fatalf("unexpected cleaned name (%q, %v)", got, err)
	}
}

func TestParseDirectoryListOutput(t *testing.T) {
	epoch := time.Date(2026, 12, 4, 11, 0, 0, 0, time.UTC).Unix()
	raw := fmt.Sprintf(
		"f|-rw-r--r--|root:root|2048|%d.0||/dataext/fastdfs/readme.txt\n"+
			"d|drwxr-xr-x|root:root|4096|%d.0||/dataext/fastdfs/store_path\n"+
			"l|lrwxrwxrwx|root:root|12|%d.0|/mnt/real|/dataext/fastdfs/current_link\n",
		epoch, epoch, epoch,
	)

	res, err := ParseDirectoryListOutput("/dataext/fastdfs", false, raw, 200)
	if err != nil {
		t.Fatal(err)
	}
	if res.ParentPath != "/dataext" || len(res.Entries) != 3 {
		t.Fatalf("unexpected result header/count: %+v", res)
	}
	if res.Entries[0].Type != "dir" || res.Entries[1].Type != "link" || res.Entries[2].Type != "file" {
		t.Fatalf("expected sort order dir -> link -> file, got: %+v", res.Entries)
	}
	if !res.Entries[0].CanDelete || !res.Entries[2].CanDelete {
		t.Fatalf("expected second-level entries deletable, got: %+v", res.Entries)
	}

	// 一级目录在根目录列表中应标记 CanDelete=false
	rootRaw := fmt.Sprintf("d|drwxr-xr-x|root:root|4096|%d.0||/etc\n", epoch)
	rootRes, err := ParseDirectoryListOutput("/", false, rootRaw, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(rootRes.Entries) != 1 || rootRes.Entries[0].CanDelete {
		t.Fatalf("expected top-level /etc marked CanDelete=false, got: %+v", rootRes.Entries)
	}
}
