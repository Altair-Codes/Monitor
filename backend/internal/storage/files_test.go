package storage

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"strings"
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

func TestValidateMutablePath(t *testing.T) {
	blocked := []string{
		"/",
		"/etc",
		"/www",
		"/dataext/",
		"/www/server/../..",
		"relative/file",
		"/tmp/bad\x00name",
		"",
	}
	for _, p := range blocked {
		if _, err := ValidateMutablePath(p); err == nil {
			t.Fatalf("expected mutable path %q to be blocked", p)
		}
	}

	allowed := []string{
		"/www/wwwroot",
		"/www/server/nginx/conf/nginx.conf",
		"/dataext/fastdfs/data/test.png",
	}
	for _, p := range allowed {
		if _, err := ValidateMutablePath(p); err != nil {
			t.Fatalf("expected mutable path %q to be allowed, got: %v", p, err)
		}
	}
}

func TestValidateChmodModeAndOwnerSpec(t *testing.T) {
	goodModes := []string{"644", "755", "0755", " 600 "}
	for _, m := range goodModes {
		if _, err := ValidateChmodMode(m); err != nil {
			t.Fatalf("expected mode %q valid, got: %v", m, err)
		}
	}
	badModes := []string{"", "75", "888", "75555", "755;id", "$(whoami)", "rwxr-xr-x"}
	for _, m := range badModes {
		if _, err := ValidateChmodMode(m); err == nil {
			t.Fatalf("expected invalid mode %q rejected", m)
		}
	}

	goodOwners := []string{"", "root", "www:www", "mysql:mysql", "ubuntu.user:www-data", "nginx:"}
	for _, o := range goodOwners {
		if _, err := ValidateOwnerSpec(o); err != nil {
			t.Fatalf("expected owner %q valid, got: %v", o, err)
		}
	}
	badOwners := []string{"root;rm -rf /", "$(id)", "www www", "root:group:extra", "bad/user"}
	for _, o := range badOwners {
		if _, err := ValidateOwnerSpec(o); err == nil {
			t.Fatalf("expected invalid owner %q rejected", o)
		}
	}
}

func TestValidateBatchDownloadPaths(t *testing.T) {
	if _, _, err := ValidateBatchDownloadPaths("/www", nil); err == nil {
		t.Fatal("expected empty selection to fail")
	}
	if _, _, err := ValidateBatchDownloadPaths("relative", []string{"a.txt"}); err == nil {
		t.Fatal("expected relative baseDir to fail")
	}
	if _, _, err := ValidateBatchDownloadPaths("/www", []string{"../etc/passwd"}); err == nil {
		t.Fatal("expected path traversal entry to fail")
	}
	if _, _, err := ValidateBatchDownloadPaths("/www", []string{"sub/file.txt"}); err == nil {
		t.Fatal("expected nested slash entry to fail")
	}
	overLimit := make([]string, 201)
	for i := range overLimit {
		overLimit[i] = fmt.Sprintf("f-%d.txt", i)
	}
	if _, _, err := ValidateBatchDownloadPaths("/www", overLimit); err == nil {
		t.Fatal("expected >200 entries to be rejected")
	}

	base, names, err := ValidateBatchDownloadPaths("/www/wwwroot/", []string{"index.html", "assets", "index.html"})
	if err != nil {
		t.Fatalf("expected valid batch list, got: %v", err)
	}
	if base != "/www/wwwroot" || len(names) != 2 {
		t.Fatalf("unexpected deduped result base=%q names=%v", base, names)
	}
}

func TestValidateBatchDeletePaths(t *testing.T) {
	if _, _, err := ValidateBatchDeletePaths("/", []string{"boot", "etc"}, "DELETE 2"); err == nil {
		t.Fatal("expected root / batch delete to be blocked")
	}
	if _, _, err := ValidateBatchDeletePaths("/www", nil, "DELETE 0"); err == nil {
		t.Fatal("expected empty batch delete selection to fail")
	}
	if _, _, err := ValidateBatchDeletePaths("relative", []string{"a.txt"}, "DELETE 1"); err == nil {
		t.Fatal("expected relative baseDir to fail")
	}
	if _, _, err := ValidateBatchDeletePaths("/www/wwwroot", []string{"../etc/passwd"}, "DELETE 1"); err == nil {
		t.Fatal("expected traversal entry to fail")
	}
	if _, _, err := ValidateBatchDeletePaths("/www/wwwroot", []string{"sub/file.txt"}, "DELETE 1"); err == nil {
		t.Fatal("expected nested slash entry to fail")
	}
	if _, _, err := ValidateBatchDeletePaths("/www/wwwroot", []string{"a.log", "b.log"}, "DELETE 1"); err == nil {
		t.Fatal("expected mismatched confirmToken to fail")
	}
	overLimit := make([]string, 201)
	for i := range overLimit {
		overLimit[i] = fmt.Sprintf("f-%d.txt", i)
	}
	if _, _, err := ValidateBatchDeletePaths("/www/wwwroot", overLimit, "DELETE 201"); err == nil {
		t.Fatal("expected >200 batch delete entries to be rejected")
	}

	base, names, err := ValidateBatchDeletePaths("/www/wwwroot/", []string{"a.log", "tmp-dir", "a.log"}, "DELETE 2")
	if err != nil {
		t.Fatalf("expected valid batch delete list, got: %v", err)
	}
	if base != "/www/wwwroot" || len(names) != 2 {
		t.Fatalf("unexpected deduped batch delete result base=%q names=%v", base, names)
	}
}

func TestBuildBatchZipName(t *testing.T) {
	if got := BuildBatchZipName([]string{"20261205-191611"}); got != "20261205-191611.zip" {
		t.Fatalf("expected single folder zip name, got %q", got)
	}
	multi := BuildBatchZipName([]string{"a.log", "logs"})
	if !strings.HasPrefix(multi, "files-") || !strings.HasSuffix(multi, ".zip") {
		t.Fatalf("expected files-*.zip for multiple entries, got %q", multi)
	}
}

func TestConvertTarGzStreamToZip(t *testing.T) {
	var tarGzBuf bytes.Buffer
	gzw := gzip.NewWriter(&tarGzBuf)
	tw := tar.NewWriter(gzw)

	now := time.Date(2026, 12, 5, 19, 20, 0, 0, time.UTC)

	// 1. 嵌套目录与空目录
	if err := tw.WriteHeader(&tar.Header{
		Name:     "20261205-191611/",
		Typeflag: tar.TypeDir,
		Mode:     0o755,
		ModTime:  now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{
		Name:     "20261205-191611/empty-sub/",
		Typeflag: tar.TypeDir,
		Mode:     0o755,
		ModTime:  now,
	}); err != nil {
		t.Fatal(err)
	}

	// 2. 中文 UTF-8 文件名与普通文件
	logContent := []byte("line1: 中文日志\nline2: ok\n")
	if err := tw.WriteHeader(&tar.Header{
		Name:     "./20261205-191611/应用日志-测试.log",
		Typeflag: tar.TypeReg,
		Mode:     0o644,
		Size:     int64(len(logContent)),
		ModTime:  now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(logContent); err != nil {
		t.Fatal(err)
	}

	// 3. 已压缩图片格式（Store 模式）
	pngStub := []byte("\x89PNG\r\n\x1a\nfake-png-bytes")
	if err := tw.WriteHeader(&tar.Header{
		Name:     "20261205-191611/preview.png",
		Typeflag: tar.TypeReg,
		Mode:     0o644,
		Size:     int64(len(pngStub)),
		ModTime:  now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(pngStub); err != nil {
		t.Fatal(err)
	}

	// 4. 非法路径穿越条目（必须被忽略）
	evil := []byte("pwned")
	if err := tw.WriteHeader(&tar.Header{
		Name:     "../../etc/evil.txt",
		Typeflag: tar.TypeReg,
		Mode:     0o644,
		Size:     int64(len(evil)),
		ModTime:  now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(evil); err != nil {
		t.Fatal(err)
	}

	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatal(err)
	}

	var zipBuf bytes.Buffer
	written, err := convertTarGzStreamToZip(&tarGzBuf, &zipBuf)
	if err != nil {
		t.Fatalf("convertTarGzStreamToZip failed: %v", err)
	}
	if written != int64(zipBuf.Len()) || written == 0 {
		t.Fatalf("unexpected written byte count: written=%d buf=%d", written, zipBuf.Len())
	}

	zr, err := zip.NewReader(bytes.NewReader(zipBuf.Bytes()), int64(zipBuf.Len()))
	if err != nil {
		t.Fatalf("zip.NewReader failed: %v", err)
	}

	found := make(map[string]string)
	for _, f := range zr.File {
		if strings.Contains(f.Name, "..") {
			t.Fatalf("zip-slip entry leaked into archive: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			found[f.Name] = "<DIR>"
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		found[f.Name] = string(data)
		if f.Name == "20261205-191611/preview.png" && f.Method != zip.Store {
			t.Fatalf("expected Store method for png, got %d", f.Method)
		}
	}

	if found["20261205-191611/"] != "<DIR>" || found["20261205-191611/empty-sub/"] != "<DIR>" {
		t.Fatalf("missing expected directories in zip: %+v", found)
	}
	if found["20261205-191611/应用日志-测试.log"] != string(logContent) {
		t.Fatalf("utf8 file content mismatch: %+v", found)
	}
	if found["20261205-191611/preview.png"] != string(pngStub) {
		t.Fatalf("binary png content mismatch: %+v", found)
	}
	if len(found) != 4 {
		t.Fatalf("expected exactly 4 entries, got %d: %+v", len(found), found)
	}
}
