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
	mux.HandleFunc("POST /api/live/start", liveStartHTTP)
	mux.HandleFunc("POST /api/live/chunk", liveChunkHTTP)
	mux.HandleFunc("POST /api/live/loss", liveLossHTTP)
	mux.HandleFunc("POST /api/live/snapshot", liveSnapshotHTTP)
	mux.HandleFunc("POST /api/live/finish", liveFinishHTTP)
	mux.Handle("GET /", http.FileServer(http.FS(ui)))
	return mux
}
