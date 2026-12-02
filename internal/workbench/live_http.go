package workbench

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

type liveStartRequest struct {
	Rate int `json:"rate"`
	request
}

type liveStartResponse struct {
	ID string `json:"id"`
}

type liveChunkRequest struct {
	ID    string `json:"id"`
	First int    `json:"first"`
	PCM   string `json:"pcm"` // base64 编码的小端 PCM16 单声道
}

type liveLossRequest struct {
	ID     string        `json:"id"`
	Ranges []sampleRange `json:"ranges"`
}

type liveIDRequest struct {
	ID string `json:"id"`
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	body := http.MaxBytesReader(w, r.Body, 16<<20)
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			reply(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "请求体超过 16 MiB"})
		} else {
			reply(w, http.StatusBadRequest, map[string]string{"error": "无效请求：" + err.Error()})
		}
		return false
	}
	if decoder.Decode(new(any)) != io.EOF {
		reply(w, http.StatusBadRequest, map[string]string{"error": "请求必须只有一个 JSON 对象"})
		return false
	}
	return true
}

func liveStartHTTP(w http.ResponseWriter, r *http.Request) {
	var in liveStartRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	id, err := defaultHub.Start(in.request, in.Rate)
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, liveStartResponse{id})
}

func liveChunkHTTP(w http.ResponseWriter, r *http.Request) {
	var in liveChunkRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	session, err := defaultHub.get(in.ID)
	if err != nil {
		reply(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	raw, err := decodeBase64(in.PCM)
	if err != nil || len(raw)%2 != 0 {
		reply(w, http.StatusBadRequest, map[string]string{"error": "PCM 必须是偶数字节的 base64 数据"})
		return
	}
	samples := make([]int16, len(raw)/2)
	for i := range samples {
		samples[i] = int16(binary.LittleEndian.Uint16(raw[2*i:]))
	}
	if err := session.Chunk(in.First, samples); err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, session.Snapshot())
}

func liveLossHTTP(w http.ResponseWriter, r *http.Request) {
	var in liveLossRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	session, err := defaultHub.get(in.ID)
	if err != nil {
		reply(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	if err := session.MarkLoss(in.Ranges); err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, session.Snapshot())
}

func liveSnapshotHTTP(w http.ResponseWriter, r *http.Request) {
	var in liveIDRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	session, err := defaultHub.get(in.ID)
	if err != nil {
		reply(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, session.Snapshot())
}

func liveFinishHTTP(w http.ResponseWriter, r *http.Request) {
	var in liveIDRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	session, err := defaultHub.get(in.ID)
	if err != nil {
		reply(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	final, err := session.Finish()
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, final)
}
