package workbench

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// runBendReviewHTTP 处理推弦复核请求：请求结构与 POST /api/run 相同，
// 直接返回 ReviewReport（含细帧、发声事件与推弦三位置）。
func runBendReviewHTTP(w http.ResponseWriter, r *http.Request) {
	var req request
	body := http.MaxBytesReader(w, r.Body, 16<<20)
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			reply(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "JSON 超过 16 MiB"})
			return
		}
		reply(w, http.StatusBadRequest, map[string]string{"error": "无效请求：" + err.Error()})
		return
	}
	if decoder.Decode(new(any)) != io.EOF {
		reply(w, http.StatusBadRequest, map[string]string{"error": "请求必须只有一个 JSON 对象"})
		return
	}
	report, err := reviewForRequest(req)
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, report)
}

func reviewForRequest(r request) (ReviewReport, error) {
	if err := validate(r); err != nil {
		return ReviewReport{}, err
	}
	samples, err := loadAnalysisSamples(r.WAV)
	if err != nil {
		return ReviewReport{}, err
	}
	return analyzeReview(samples, r), nil
}
