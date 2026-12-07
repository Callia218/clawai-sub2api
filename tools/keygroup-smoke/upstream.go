package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type upstreams struct {
	servers []*http.Server
	mu      sync.Mutex
	calls   [4]int
	gate    chan struct{}
	arrived [2]bool
}

// All four listeners count *every* arrival, including invalid routes and auth, before checking it.
func startUpstreams(stage string) *upstreams {
	u := &upstreams{}
	tokens := strings.Split(sql("SELECT credentials->>'api_key' FROM accounts WHERE id BETWEEN 5201 AND 5204 ORDER BY id"), "\n")
	require(len(tokens) == 4, "provider fixtures missing")
	for i, model := range models {
		l, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", 18081+i))
		require(err == nil, "fixture listener unavailable: %d", 18081+i)
		server := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u.mu.Lock()
			u.calls[i]++
			seq := u.calls[i]
			gate := u.gate
			u.mu.Unlock()
			var wire struct {
				Model    string            `json:"model"`
				Messages []json.RawMessage `json:"messages"`
			}
			err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&wire)
			if r.Method != "POST" || r.URL.Path != "/v1/messages" || err != nil || wire.Model != model || len(wire.Messages) == 0 || r.Header.Get("x-api-key") != tokens[i] {
				http.Error(w, "synthetic fixture rejected wrong endpoint, model, or account credential", 400)
				return
			}
			// Both distinct, correctly routed upstream requests must be in flight before either can reply.
			if gate != nil && i < 2 {
				u.mu.Lock()
				u.arrived[i] = true
				if u.arrived[0] && u.arrived[1] && u.gate != nil {
					close(u.gate)
					u.gate = nil
				}
				u.mu.Unlock()
				select {
				case <-gate:
				case <-r.Context().Done():
					return
				case <-time.After(7 * time.Second):
					http.Error(w, "second distinct model did not arrive", 409)
					return
				}
			}
			id := fmt.Sprintf("kg-%s-%d-%d", stage, i, seq)
			w.Header().Set("content-type", "application/json")
			w.Header().Set("request-id", id)
			w.Header().Set("x-request-id", id)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "msg_" + id, "type": "message", "role": "assistant", "model": model, "content": []any{map[string]any{"type": "text", "text": "served:" + model}}, "stop_reason": "end_turn", "stop_sequence": nil, "usage": map[string]int{"input_tokens": 1000, "output_tokens": 100}})
		})}
		u.servers = append(u.servers, server)
		go func() { _ = server.Serve(l) }()
	}
	return u
}
func (u *upstreams) close() {
	for _, s := range u.servers {
		_ = s.Close()
	}
}
func (u *upstreams) requireOverlap() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.gate = make(chan struct{})
	u.arrived = [2]bool{}
}
func (u *upstreams) didOverlap() {
	u.mu.Lock()
	defer u.mu.Unlock()
	require(u.arrived == [2]bool{true, true} && u.gate == nil, "A/B requests did not overlap at two upstreams")
}
func (u *upstreams) countsAre(want [4]int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	require(u.calls == want, "upstream arrivals=%v; expected=%v", u.calls, want)
}
func infer(key string, i int) result {
	return httpCall("POST", "/v1/messages", key, map[string]any{"model": models[i], "max_tokens": 128, "stream": false, "messages": []any{map[string]string{"role": "user", "content": "Report this synthetic fixture result."}}})
}
func accepted(r result, kid int64, i int) receipt {
	r.checkStatus("infer "+models[i], 200)
	var v struct {
		Type, Model string
		Content     []struct{ Text string }
		Usage       struct {
			In  int `json:"input_tokens"`
			Out int `json:"output_tokens"`
		}
	}
	require(json.Unmarshal(r.body, &v) == nil && v.Type == "message" && v.Model == models[i] && len(v.Content) == 1 && v.Content[0].Text == "served:"+models[i] && v.Usage.In == 1000 && v.Usage.Out == 100, "bad synthetic response for %s", models[i])
	require(safeWord.MatchString(r.requestID), "gateway response did not carry a safe correlation ID")
	return receipt{r.requestID, models[i], groupA + i, 5201 + i, kid}
}
