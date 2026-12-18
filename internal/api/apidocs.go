package api

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
)

// The API reference: Swagger UI (Apache-2.0, files unchanged, see apidocs/NOTICE) pointed at the description this
// server publishes, so the page can never describe a different API than the one running. It is for signed-in people
// only. Every file is served from this site, because the app's content-security policy allows nothing else.
//
//go:embed apidocs
var apidocsFS embed.FS

// docsCSP lets the page run scripts only from this site (Swagger UI needs inline styles), fetch only from it, and never
// be framed.
const docsCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; " +
	"frame-ancestors 'none'; base-uri 'none'; form-action 'none'"

// docsFiles are the only files under /api/docs.
var docsFiles = map[string]string{
	"swagger-ui-bundle.js": "text/javascript; charset=utf-8",
	"swagger-ui.css":       "text/css; charset=utf-8",
	"docs.js":              "text/javascript; charset=utf-8",
	"docs.css":             "text/css; charset=utf-8",
	"favicon-32x32.png":    "image/png",
}

// docsPage serves the viewer (name "") or one of its files.
func (s *Server) docsPage(w http.ResponseWriter, r *http.Request) {
	name, ctype := "index.html", "text/html; charset=utf-8"
	if f := r.PathValue("file"); f != "" {
		c, ok := docsFiles[path.Base(f)]
		if !ok || path.Base(f) != f {
			writeErr(w, http.StatusNotFound, "not found")
			return
		}
		name, ctype = f, c
	}
	b, err := fs.ReadFile(apidocsFS, "apidocs/"+name)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Content-Security-Policy", docsCSP)
	h.Set("Cache-Control", "private, no-cache") // behind sign-in: never kept by a shared cache
	_, _ = w.Write(b)
}
