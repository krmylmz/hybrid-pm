// Package web embeds the built single-page app (web/dist) into the server
// binary. Run `npm run build` in web/ before `go build` to include it; without
// a build only dist/.gitkeep is embedded and the server answers 404 for pages.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Dist returns the built app rooted at dist/.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // dist/ is always embedded (dist/.gitkeep)
	}
	return sub
}
