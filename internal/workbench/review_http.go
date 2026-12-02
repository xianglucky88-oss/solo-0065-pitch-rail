package workbench

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

func decodeStrict(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) bool {
	body := http.MaxBytesReader(w, r.Body, maxBytes)
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			reply(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "JSON 超过 16 MiB"})
			return false
		}
		reply(w, http.StatusBadRequest, map[string]string{"error": "无效请求：" + err.Error()})
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		reply(w, http.StatusBadRequest, map[string]string{"error": "请求必须只有一个 JSON 对象"})
		return false
	}
	return true
}

func reviewError(w http.ResponseWriter, err error) {
	var sm *sourceMismatchError
	if errors.As(err, &sm) {
		reply(w, http.StatusUnprocessableEntity, map[string]any{
			"error": err.Error(), "code": "SOURCE_MISMATCH",
			"expected": sm.Expected, "actual": sm.Actual,
		})
		return
	}
	var bm *baseMismatchError
	if errors.As(err, &bm) {
		reply(w, http.StatusUnprocessableEntity, map[string]any{
			"error": err.Error(), "code": "BASE_MISMATCH",
		})
		return
	}
	reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
}

func draftHTTP(w http.ResponseWriter, r *http.Request) {
	var req DraftRequest
	if !decodeStrict(w, r, &req, 16<<20) {
		return
	}
	draft, err := buildDraft(req)
	if err != nil {
		reviewError(w, err)
		return
	}
	reply(w, http.StatusOK, draft)
}

func enrichHTTP(w http.ResponseWriter, r *http.Request) {
	var req EnrichRequest
	if !decodeStrict(w, r, &req, 16<<20) {
		return
	}
	segs, err := enrichSegments(req.Segments, req.Frames, req.Params, req.Duration)
	if err != nil {
		reviewError(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"segments": segs})
}

func fingerprintHTTP(w http.ResponseWriter, r *http.Request) {
	var req FingerprintRequest
	if !decodeStrict(w, r, &req, 16<<20) {
		return
	}
	info, err := sourceInfoFromWAV(req.WAV, req.Name)
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, info)
}

func mergeHTTP(w http.ResponseWriter, r *http.Request) {
	var req MergeRequest
	if !decodeStrict(w, r, &req, 16<<20) {
		return
	}
	result, err := mergeDrafts(req)
	if err != nil {
		reviewError(w, err)
		return
	}
	reply(w, http.StatusOK, result)
}

func scenarioHTTP(w http.ResponseWriter, r *http.Request) {
	sc, err := BuildScenario()
	if err != nil {
		reply(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, sc)
}
