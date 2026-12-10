package webdist_test

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/EricChan-dev/aerotest/apps/server/internal/webdist"
)

func TestFS_AlwaysContainsIndexHTML(t *testing.T) {
	webFS := webdist.FS()
	if webFS == nil {
		t.Fatal("webdist.FS() returned nil")
	}
	raw, err := fs.ReadFile(webFS, "index.html")
	if err != nil {
		t.Fatalf("fs.ReadFile(webdist.FS(), index.html) error: %v", err)
	}
	if !strings.Contains(strings.ToLower(string(raw)), "<!doctype html>") {
		t.Fatalf("expected HTML doctype in index.html, got: %s", string(raw))
	}
}
