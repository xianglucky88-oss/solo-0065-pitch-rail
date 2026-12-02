package workbench

import (
	"errors"
	"io"
	"net/http"
)

func pairHTTP(w http.ResponseWriter, r *http.Request) {
	var req pairRequest
	body := http.MaxBytesReader(w, r.Body, 32<<20)
	decoder := jsonDecoder(body)
	if err := decoder.Decode(&req); err != nil {
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			reply(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "JSON 超过 32 MiB"})
			return
		}
		reply(w, http.StatusBadRequest, map[string]string{"error": "无效请求：" + err.Error()})
		return
	}
	if decoder.Decode(new(any)) != io.EOF {
		reply(w, http.StatusBadRequest, map[string]string{"error": "请求必须只有一个 JSON 对象"})
		return
	}
	out, err := runPair(req)
	if err != nil {
		status := http.StatusUnprocessableEntity
		var pairErr pairError
		if errors.As(err, &pairErr) {
			status = http.StatusBadRequest
		}
		reply(w, status, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, out)
}
