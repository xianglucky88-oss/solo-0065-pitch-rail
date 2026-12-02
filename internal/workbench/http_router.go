package workbench

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed ui
var assets embed.FS

func Handler() http.Handler {
	ui, err := fs.Sub(assets, "ui")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/demo", func(w http.ResponseWriter, r *http.Request) { reply(w, http.StatusOK, demo()) })
	mux.HandleFunc("POST /api/run", runHTTP)
	mux.HandleFunc("GET /api/review/scenario", scenarioHTTP)
	mux.HandleFunc("POST /api/review/draft", draftHTTP)
	mux.HandleFunc("POST /api/review/enrich", enrichHTTP)
	mux.HandleFunc("POST /api/review/fingerprint", fingerprintHTTP)
	mux.HandleFunc("POST /api/review/merge", mergeHTTP)
	mux.Handle("GET /", http.FileServer(http.FS(ui)))
	return mux
}
