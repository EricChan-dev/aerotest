package webdist

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var distEmbedFS embed.FS

//go:embed fallback/index.html
var fallbackEmbedFS embed.FS

// FS returns the embedded React 19 Web Studio SPA filesystem when compiled via `make build` / Docker,
// or a minimal fallback filesystem containing `index.html` on a fresh clone prior to `pnpm build`.
func FS() fs.FS {
	if sub, err := fs.Sub(distEmbedFS, "dist"); err == nil {
		if _, statErr := fs.Stat(sub, "index.html"); statErr == nil {
			return sub
		}
	}
	fb, _ := fs.Sub(fallbackEmbedFS, "fallback")
	return fb
}
