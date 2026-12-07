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
