package include

import (
	"os"
	"path/filepath"
	"testing"
)

// TWX scripts use Windows-style includes like `include "include\playerInfo"`:
// backslash separators, no extension, and directory case that may not match.
func TestResolveWindowsStyleInclude(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "Include")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "playerInfo.ts")
	if err := os.WriteFile(want, []byte("echo \"hi\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ip := &IncludeProcessor{basePath: base}
	if got := ip.resolveFilePath(`include\playerInfo`); got != want {
		t.Errorf("resolveFilePath = %q, want %q", got, want)
	}
}
