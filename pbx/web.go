package pbx

import (
	"io/fs"
	"log/slog"
	"os"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// ServeSPA serves an embedded single-page console from fsys at /, with
// index.html for any path that is not a file, so the client-side router
// resolves it. A missing path with an extension is a real 404, since it is an
// asset that does not exist. Paths under /api/ and /_/ are never answered with
// the console: an unknown API route stays a 404 rather than an HTML page.
//
// fsys is the build output, usually fs.Sub of an embed.FS. Register it from
// OnServe, after every other route.
func ServeSPA(se *core.ServeEvent, fsys fs.FS) {
	se.Router.GET("/{path...}", func(re *core.RequestEvent) error {
		p := re.Request.PathValue("path")
		if p == "api" || p == "_" || strings.HasPrefix(p, "api/") || strings.HasPrefix(p, "_/") {
			return re.NotFoundError("Not found", nil)
		}
		if p == "" {
			return re.FileFS(fsys, "index.html")
		}
		if f, err := fsys.Open(p); err == nil {
			info, statErr := f.Stat()
			_ = f.Close()
			if statErr == nil && !info.IsDir() {
				return re.FileFS(fsys, p)
			}
		}
		if strings.Contains(p[strings.LastIndex(p, "/")+1:], ".") {
			return re.NotFoundError("File not found", nil)
		}
		return re.FileFS(fsys, "index.html")
	})
}

// Branding serves the operator's branding overlay at /branding/*, from the
// directory dir on the host: theme.css, logo.svg, branding.json and anything
// else the console asks for. A console links theme.css and fetches
// branding.json unconditionally, so when dir is empty, or lacks either file,
// those two are answered with an empty stylesheet and an empty object instead
// of a 404 in every browser console. Any other missing file is a 404.
//
// log may be nil. Register it from OnServe, before ServeSPA.
func Branding(se *core.ServeEvent, dir string, log *slog.Logger) {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	var overlay fs.FS
	if dir != "" {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			log.Warn("branding directory is not usable; serving the defaults", "dir", dir)
		} else {
			overlay = os.DirFS(dir)
			log.Info("branding overlay", "dir", dir)
		}
	}
	se.Router.GET("/branding/{path...}", func(re *core.RequestEvent) error {
		p := re.Request.PathValue("path")
		if p == "" || !fs.ValidPath(p) {
			return re.NotFoundError("Not found", nil)
		}
		if overlay != nil {
			if f, err := overlay.Open(p); err == nil {
				info, statErr := f.Stat()
				_ = f.Close()
				if statErr == nil && !info.IsDir() {
					return re.FileFS(overlay, p)
				}
			}
		}
		switch p {
		case "theme.css":
			return re.Blob(200, "text/css; charset=utf-8", nil)
		case "branding.json":
			return re.Blob(200, "application/json", []byte("{}"))
		}
		return re.NotFoundError("Not found", nil)
	})
}
