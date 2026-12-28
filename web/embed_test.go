package web

import (
	"io"
	"strings"
	"testing"
)

func TestEmbeddedAssetsMountCleanly(t *testing.T) {
	fsys, err := FileSystem()
	if err != nil {
		t.Fatalf("FileSystem() error: %v", err)
	}
	for _, path := range []string{"/index.html", "/app.js", "/styles/tokens.css", "/styles/terminal.css"} {
		f, err := fsys.Open(path)
		if err != nil {
			t.Fatalf("failed to open embedded %s: %v", path, err)
		}
		raw, err := io.ReadAll(f)
		_ = f.Close()
		if err != nil || len(raw) == 0 {
			t.Fatalf("empty or unreadable embedded asset %s", path)
		}
		if path == "/index.html" && !strings.Contains(string(raw), "Prime Risk") {
			t.Fatalf("unexpected index.html content")
		}
	}
}
