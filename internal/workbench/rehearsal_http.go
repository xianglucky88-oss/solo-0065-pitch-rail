package workbench

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
)

type rehearsalStore struct {
	mu       sync.Mutex
	sessions map[string]*rehearsalSession
}

var rehearsalSessions = &rehearsalStore{sessions: map[string]*rehearsalSession{}}

func (st *rehearsalStore) put(s *rehearsalSession) string {
	raw := make([]byte, 8)
	_, _ = rand.Read(raw)
	id := hex.EncodeToString(raw)
	st.mu.Lock()
	st.sessions[id] = s
	st.mu.Unlock()
	return id
}

func (st *rehearsalStore) get(id string) (*rehearsalSession, bool) {
	st.mu.Lock()
	s, ok := st.sessions[id]
	st.mu.Unlock()
	return s, ok
}

type proofRequest struct {
	Mode string `json:"mode"`
}

type rehearsalState struct {
	Timeline int              `json:"timeline"`
	Clips    []clipView       `json:"clips"`
	Choices  []Choice         `json:"choices"`
	Frames   []RehearsalFrame `json:"frames"`
	Notes    []RehearsalNote  `json:"notes"`
}

func stateOf(s *rehearsalSession) rehearsalState {
	s.mu.Lock()
	defer s.mu.Unlock()
	choices := append([]Choice(nil), s.choices...)
	return rehearsalState{
		Timeline: s.timeline,
		Clips:    s.view(),
		Choices:  choices,
		Frames:   s.frames,
		Notes:    s.notes(),
	}
}

func handleProof(w http.ResponseWriter, r *http.Request) {
	var req proofRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "无效请求：" + err.Error()})
			return
		}
	}
	if req.Mode != "" && req.Mode != "unique" && req.Mode != "periodic" {
		reply(w, http.StatusBadRequest, map[string]string{"error": "mode 只能是 unique 或 periodic"})
		return
	}
	session, err := proofSession(req.Mode)
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	id := rehearsalSessions.put(session)
	reply(w, http.StatusOK, map[string]any{"session": id, "state": stateOf(session)})
}

func handleConfirm(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Clip  string `json:"clip"`
		Start int    `json:"start"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": "无效请求：" + err.Error()})
		return
	}
	session, ok := rehearsalSessions.get(r.PathValue("id"))
	if !ok {
		reply(w, http.StatusNotFound, map[string]string{"error": "排练会话不存在"})
		return
	}
	if err := session.confirm(req.Clip, req.Start); err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, stateOf(session))
}

func handleChoice(w http.ResponseWriter, r *http.Request) {
	var req struct {
		From int    `json:"from"`
		To   int    `json:"to"`
		Clip string `json:"clip"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": "无效请求：" + err.Error()})
		return
	}
	session, ok := rehearsalSessions.get(r.PathValue("id"))
	if !ok {
		reply(w, http.StatusNotFound, map[string]string{"error": "排练会话不存在"})
		return
	}
	if err := session.setChoice(req.From, req.To, req.Clip); err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, stateOf(session))
}

func handleState(w http.ResponseWriter, r *http.Request) {
	session, ok := rehearsalSessions.get(r.PathValue("id"))
	if !ok {
		reply(w, http.StatusNotFound, map[string]string{"error": "排练会话不存在"})
		return
	}
	reply(w, http.StatusOK, stateOf(session))
}

// handleListen 从指定排练帧开始渲染当前选源下的 WAV；
// 暂停位置确认改选后，仍可用同一排练帧继续听。
func handleListen(w http.ResponseWriter, r *http.Request) {
	session, ok := rehearsalSessions.get(r.PathValue("id"))
	if !ok {
		reply(w, http.StatusNotFound, map[string]string{"error": "排练会话不存在"})
		return
	}
	frame, err := strconv.Atoi(r.URL.Query().Get("frame"))
	if err != nil || frame < 0 {
		reply(w, http.StatusBadRequest, map[string]string{"error": "frame 必须是非负整数"})
		return
	}
	session.mu.Lock()
	pcm := session.mixdown()
	session.mu.Unlock()
	if frame > len(pcm) {
		frame = len(pcm)
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(wave(pcm[frame:], proofRate))
}

// handleRehearsalCSV 下载逐帧结果，带来源片段与零基帧号，缺录处留空。
func handleRehearsalCSV(w http.ResponseWriter, r *http.Request) {
	session, ok := rehearsalSessions.get(r.PathValue("id"))
	if !ok {
		reply(w, http.StatusNotFound, map[string]string{"error": "排练会话不存在"})
		return
	}
	session.mu.Lock()
	csv := rehearsalCSV(session.frames)
	session.mu.Unlock()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="rehearsal-frames.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(csv)
}
