package workbench

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

const handoverMaxBody = 16 << 20

func decodeHandoverJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	body := http.MaxBytesReader(w, r.Body, handoverMaxBody)
	decoder := json.NewDecoder(body)
	if err := decoder.Decode(dst); err != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": "无效 JSON 请求：" + err.Error()})
		return false
	}
	if decoder.Decode(new(any)) != io.EOF {
		reply(w, http.StatusBadRequest, map[string]string{"error": "请求必须只有一个 JSON 对象"})
		return false
	}
	return true
}

func handoverBuildHTTP(w http.ResponseWriter, r *http.Request) {
	var req BuildRequest
	if !decodeHandoverJSON(w, r, &req) {
		return
	}
	out, err := BuildHandover(req)
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, out)
}

func handoverRecoveryHTTP(w http.ResponseWriter, r *http.Request) {
	var req RecoveryRequest
	if !decodeHandoverJSON(w, r, &req) {
		return
	}
	rec, err := BuildRecovery(req)
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, rec)
}

func handoverReviewHTTP(w http.ResponseWriter, r *http.Request) {
	var h Handover
	if !decodeHandoverJSON(w, r, &h) {
		return
	}
	normalized, err := h.Normalized()
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	review, err := ReviewHandover(normalized)
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, review)
}

type applyRecoveryRequest struct {
	Handover Handover `json:"handover"`
	Recovery Recovery `json:"recovery"`
}

type applyRecoveryResponse struct {
	Handover *Handover    `json:"handover"`
	Review   *Review      `json:"review"`
	Report   *ApplyReport `json:"report"`
}

func handoverApplyHTTP(w http.ResponseWriter, r *http.Request) {
	var req applyRecoveryRequest
	if !decodeHandoverJSON(w, r, &req) {
		return
	}
	h, err := req.Handover.Normalized()
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": "主件无效：" + err.Error()})
		return
	}
	updated, report, err := ApplyRecovery(h, &req.Recovery)
	if err != nil {
		if errors.Is(err, ErrBatchMismatch) {
			reply(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": "batch-mismatch"})
			return
		}
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	review, err := ReviewHandover(updated)
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, applyRecoveryResponse{Handover: updated, Review: review, Report: report})
}

type auditionRequest struct {
	Handover   Handover `json:"handover"`
	FrameIndex int      `json:"frameIndex"`
}

func handoverAuditionHTTP(w http.ResponseWriter, r *http.Request) {
	var req auditionRequest
	if !decodeHandoverJSON(w, r, &req) {
		return
	}
	h, err := req.Handover.Normalized()
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	wavBytes, wr, err := AuditionWAV(h, req.FrameIndex)
	if err != nil {
		status := http.StatusUnprocessableEntity
		if wr != nil && wr.Status != WindowReady {
			status = http.StatusConflict
		}
		reply(w, status, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(wavBytes)
}

func handoverScenarioHTTP(w http.ResponseWriter, r *http.Request) {
	bundle, err := BuildScenario()
	if err != nil {
		reply(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, bundle)
}
