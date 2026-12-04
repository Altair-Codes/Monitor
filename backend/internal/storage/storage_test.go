package storage

import (
	"fmt"
	"testing"
	"time"

	"monitor-server/internal/config"
)

func TestValidatePathWithinRootAndPrefixCollision(t *testing.T) {
	root := "/dataext/fastdfs/store_path/data/"

	valid, err := ValidatePathWithinRoot(root, "/dataext/fastdfs/store_path/data/00/02/test.jpg")
	if err != nil {
		t.Fatalf("expected valid path, got err: %v", err)
	}
	if valid != "/dataext/fastdfs/store_path/data/00/02/test.jpg" {
		t.Fatalf("unexpected cleaned path: %q", valid)
	}

	// 同前缀越界目录碰撞测试
	if _, err := ValidatePathWithinRoot("/dataext/fastdfs", "/dataext/fastdfs2/secret.jpg"); err == nil {
		t.Fatal("expected prefix collision rejected")
	}

	// 路径穿越拦截测试
	if _, err := ValidatePathWithinRoot(root, "/dataext/fastdfs/store_path/data/../../etc/passwd"); err == nil {
		t.Fatal("expected traversal rejected")
	}
	if _, _, err := ResolveSubPath(root, "../secret"); err == nil {
		t.Fatal("expected subpath traversal rejected")
	}
}

func TestNormalizeFastDFSRelPathAndSplitTerms(t *testing.T) {
	cases := map[string]string{
		"group1/M00/00/02/wKgAbc.jpg": "00/02/wKgAbc.jpg",
		"/M00/01/0F/doc.pdf":          "01/0F/doc.pdf",
		"00/02/wKgAbc.jpg":            "00/02/wKgAbc.jpg",
		"invoice.pdf":                 "invoice.pdf",
	}
	for input, want := range cases {
		if got := NormalizeFastDFSRelPath(input); got != want {
			t.Fatalf("NormalizeFastDFSRelPath(%q) = %q, want %q", input, got, want)
		}
	}

	terms := SplitSearchTerms("00/02/a.jpg、invoice.pdf , M00/01/b.png、INVoice.pdf")
	if len(terms) != 3 {
		t.Fatalf("expected 3 deduplicated terms, got %+v", terms)
	}
}

func TestParseOverviewAndBrowseOutput(t *testing.T) {
	now := time.Date(2026, 12, 4, 11, 30, 0, 0, time.UTC)
	recentEpoch := now.Add(-15 * time.Minute).Unix()
	olderEpoch := now.Add(-48 * time.Hour).Unix()

	rawOverview := fmt.Sprintf(`===ROOT_START===|0|/dataext/fastdfs/store_path/data
EXISTS=1
DF=/dev/vdb1 107374182400 32212254720 75161927680 30%% /dataext
SIZE_TIMEOUT=0
DU=204800	/dataext/fastdfs/store_path/data
COUNT=1240
RECENT24=18
FILES_BEGIN
%d.123|1048576|/dataext/fastdfs/store_path/data/00/02/wKgLatest.png
%d.000|2048|/dataext/fastdfs/store_path/data/00/01/wKgOld.txt
FILES_END
===ROOT_END===`, recentEpoch, olderEpoch)

	paths := []config.AttachmentPath{{Name: "FastDFS 主存储", Path: "/dataext/fastdfs/store_path/data"}}
	report := ParseOverviewOutput(paths, rawOverview, now, 20)

	if len(report.Directories) != 1 {
		t.Fatalf("expected 1 directory, got %d", len(report.Directories))
	}
	d := report.Directories[0]
	if !d.Exists || d.FileCount != 1240 || d.Recent24hCount != 18 || d.SizeBytes != 204800*1024 || d.MountPoint != "/dataext" {
		t.Fatalf("unexpected directory stat: %+v", d)
	}
	if len(report.RecentFiles) != 2 || report.RecentFiles[0].Name != "wKgLatest.png" || report.RecentFiles[0].RelPath != "00/02/wKgLatest.png" {
		t.Fatalf("unexpected recent files: %+v", report.RecentFiles)
	}

	rawBrowse := fmt.Sprintf("d|%d.0|4096|/dataext/fastdfs/store_path/data/00\nf|%d.0|512|/dataext/fastdfs/store_path/data/readme.txt\n", olderEpoch, recentEpoch)
	browseRes, err := ParseBrowseOutput("/dataext/fastdfs/store_path/data", "", "", rawBrowse, 100, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(browseRes.Items) != 2 || browseRes.Items[0].Type != "dir" || browseRes.Items[1].Type != "file" {
		t.Fatalf("expected dirs sorted before files, got %+v", browseRes.Items)
	}
}
