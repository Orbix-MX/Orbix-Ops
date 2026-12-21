package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var embeddedDist embed.FS

const missingBundleHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>Orbix Deploy Web UI</title>
  <style>
    body { font-family: system-ui, -apple-system, sans-serif; background: #0b0f19; color: #e2e8f0; display: grid; place-items: center; min-height: 100vh; margin: 0; padding: 24px; }
    .card { max-width: 560px; background: #0f1624; border: 1px solid #1e293b; border-radius: 12px; padding: 24px; }
    h1 { margin: 0 0 12px; font-size: 20px; }
    p { color: #94a3b8; line-height: 1.5; font-size: 14px; }
    code { background: #1e293b; padding: 2px 6px; border-radius: 6px; color: #a5b4fc; font-size: 13px; }
  </style>
</head>
<body>
  <div class="card">
    <h1>Orbix Deploy Web UI bundle not embedded</h1>
    <p>This <code>orbixd</code> binary was built without compiling the frontend assets into <code>internal/webui/dist</code>.</p>
    <p>Build the frontend first with <code>cd cmd/orbix-desktop/frontend &amp;&amp; npm ci &amp;&amp; npm run build</code> and then rebuild <code>orbixd</code>.</p>
  </div>
</body>
</html>
`

// HasBundle reports whether a compiled index.html is embedded in this binary.
func HasBundle() bool {
	_, err := fs.Stat(embeddedDist, "dist/index.html")
	return err == nil
}

// Handler returns an HTTP handler serving the embedded Web UI SPA.
func Handler() http.Handler {
	sub, err := fs.Sub(embeddedDist, "dist")
	if err != nil {
		return fallbackHandler()
	}
	return HandlerFromFS(sub)
}

// HandlerFromFS serves a built SPA from any fs.FS (used by embedded assets and tests).
func HandlerFromFS(root fs.FS) http.Handler {
	indexBytes, err := fs.ReadFile(root, "index.html")
	if err != nil {
		return fallbackHandler()
	}

	fileServer := http.FileServer(http.FS(root))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		cleanPath := path.Clean("/" + r.URL.Path)
		if strings.HasPrefix(cleanPath, "/api/") || cleanPath == "/api" {
			http.NotFound(w, r)
			return
		}

		rel := strings.TrimPrefix(cleanPath, "/")
		if rel == "" || rel == "index.html" {
			serveIndex(w, r, indexBytes)
			return
		}

		if info, err := fs.Stat(root, rel); err == nil && !info.IsDir() {
			if strings.HasPrefix(cleanPath, "/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			fileServer.ServeHTTP(w, r)
			return
		}

		// Return 404 for missing static asset files, SPA index.html for client routes.
		if strings.HasPrefix(cleanPath, "/assets/") || strings.Contains(path.Base(cleanPath), ".") {
			http.NotFound(w, r)
			return
		}
		serveIndex(w, r, indexBytes)
	})
}

func serveIndex(w http.ResponseWriter, r *http.Request, indexBytes []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(indexBytes)
	}
}

func fallbackHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusServiceUnavailable)
		if r.Method != http.MethodHead {
			_, _ = w.Write([]byte(missingBundleHTML))
		}
	})
}
