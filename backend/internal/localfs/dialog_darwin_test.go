//go:build darwin

package localfs

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDarwinAppleScriptsCompileCleanly(t *testing.T) {
	if _, err := exec.LookPath("osacompile"); err != nil {
		t.Skip("osacompile unavailable")
	}
	tmpDir := t.TempDir()
	cases := []struct {
		name   string
		script string
	}{
		{name: "save_panel.scpt", script: macSavePanelScript},
		{name: "pick_dir.scpt", script: macPickDirScript},
		{name: "pick_files.scpt", script: macPickFilesScript},
	}

	for _, tc := range cases {
		outPath := filepath.Join(tmpDir, tc.name)
		cmd := exec.Command("osacompile", "-l", "AppleScript", "-o", outPath, "-")
		cmd.Stdin = strings.NewReader(tc.script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s failed to compile: %v (%s)", tc.name, err, strings.TrimSpace(string(out)))
		}
	}
}

func TestParsePickedFilesOutput(t *testing.T) {
	if got := parsePickedFilesOutput("   \n"); len(got) != 0 {
		t.Fatalf("expected empty output, got %v", got)
	}
	raw := "/Users/test/a.txt\x1e /Users/test/中文 目录/b.log \x1e\x1e/Users/test/a.txt\n"
	got := parsePickedFilesOutput(raw)
	if len(got) != 2 {
		t.Fatalf("expected 2 deduplicated paths, got %d: %v", len(got), got)
	}
	if got[0] != "/Users/test/a.txt" || got[1] != "/Users/test/中文 目录/b.log" {
		t.Fatalf("unexpected parsed paths: %v", got)
	}
}
