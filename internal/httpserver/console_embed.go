package httpserver

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed console/index.html console/assets/app.css console/assets/app.js
var consoleFS embed.FS

func mustConsoleAssetsSubtree() fs.FS {
	subtree, err := fs.Sub(consoleFS, "console/assets")
	if err != nil {
		panic(err)
	}
	return subtree
}

func (r *Router) handleConsoleIndex(w http.ResponseWriter, req *http.Request) {
	if req.URL.Path != "/console" && req.URL.Path != "/console/" {
		http.NotFound(w, req)
		return
	}
	body, err := consoleFS.ReadFile("console/index.html")
	if err != nil {
		http.Error(w, "console not found", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}
