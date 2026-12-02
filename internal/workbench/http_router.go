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
	mux.HandleFunc("POST /api/rehearsal/proof", handleProof)
	mux.HandleFunc("GET /api/rehearsal/{id}", handleState)
	mux.HandleFunc("POST /api/rehearsal/{id}/confirm", handleConfirm)
	mux.HandleFunc("POST /api/rehearsal/{id}/choice", handleChoice)
	mux.HandleFunc("GET /api/rehearsal/{id}/listen", handleListen)
	mux.HandleFunc("GET /api/rehearsal/{id}/frames.csv", handleRehearsalCSV)
	mux.Handle("GET /", http.FileServer(http.FS(ui)))
	return mux
}
