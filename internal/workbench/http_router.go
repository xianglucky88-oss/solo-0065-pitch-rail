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
	mux.HandleFunc("GET /api/bend-proof", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, bendProofRequest())
	})
	mux.HandleFunc("POST /api/run", runHTTP)
	mux.HandleFunc("POST /api/bend-review", runBendReviewHTTP)
	mux.HandleFunc("POST /api/bend", runBendReviewHTTP)
	mux.HandleFunc("POST /api/review", runBendReviewHTTP)
	mux.Handle("GET /", http.FileServer(http.FS(ui)))
	return mux
}
