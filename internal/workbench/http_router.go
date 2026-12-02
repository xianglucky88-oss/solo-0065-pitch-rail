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

	// 交接选窗 / 主件 / 恢复件 / 接手复测
	mux.HandleFunc("POST /api/handover/build", handoverBuildHTTP)
	mux.HandleFunc("POST /api/handover/recovery", handoverRecoveryHTTP)
	mux.HandleFunc("POST /api/handover/review", handoverReviewHTTP)
	mux.HandleFunc("POST /api/handover/apply", handoverApplyHTTP)
	mux.HandleFunc("POST /api/handover/audition", handoverAuditionHTTP)
	mux.HandleFunc("GET /api/handover/scenario", handoverScenarioHTTP)

	mux.Handle("GET /", http.FileServer(http.FS(ui)))
	return mux
}
