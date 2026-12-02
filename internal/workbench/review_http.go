package workbench

import "net/http"

// proofHTTP 返回指定单声道校样的完整处理请求（含 WAV 与验收参数）。
// GET /api/proof?id=main|control-strength|control-blip|control-timbre
func proofHTTP(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	req, info, err := ProofRequest(id)
	if err != nil {
		reply(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	// 元数据通过响应头旁路上报不必要；前端可先取 /api/proofs。
	_ = info
	reply(w, http.StatusOK, req)
}
