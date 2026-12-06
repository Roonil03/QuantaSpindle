package gui

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
	"net/http"
	"strings"
	"time"
)

//go:generate go -C assetgen run .

//go:embed static/index.html
var indexHTML string

//go:embed static/styles.min.css
var stylesCSS string

//go:embed static/app.min.js
var appJS string

//go:embed static/terrain.svg
var terrainSVG string

//go:embed static/favicon.svg
var faviconSVG string

type staticAsset struct {
	contentType string
	content     string
	etag        string
}

func newStaticAsset(contentType, content string) staticAsset {
	return staticAsset{
		contentType: contentType,
		content:     content,
		etag:        fmt.Sprintf(`"%x"`, sha256.Sum256([]byte(content))),
	}
}

func newStaticHandler() http.Handler {
	assets := map[string]staticAsset{
		"/":            newStaticAsset("text/html; charset=utf-8", indexHTML),
		"/styles.css":  newStaticAsset("text/css; charset=utf-8", stylesCSS),
		"/app.js":      newStaticAsset("text/javascript; charset=utf-8", appJS),
		"/terrain.svg": newStaticAsset("image/svg+xml", terrainSVG),
		"/favicon.svg": newStaticAsset("image/svg+xml", faviconSVG),
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.html" {
			http.Redirect(w, r, "./", http.StatusMovedPermanently)
			return
		}
		asset, ok := assets[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "private, no-cache")
		w.Header().Set("Content-Type", asset.contentType)
		w.Header().Set("ETag", asset.etag)
		http.ServeContent(w, r, r.URL.Path, time.Time{}, strings.NewReader(asset.content))
	})
}
