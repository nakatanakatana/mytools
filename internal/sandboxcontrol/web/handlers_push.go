package web

import (
	"encoding/json"
	"net/http"

	"github.com/nakatanakatana/mytools/internal/webpush"
)

func (s *Server) handleServiceWorker(w http.ResponseWriter, _ *http.Request) {
	data, err := templateFS.ReadFile("templates/sw.js")
	if err != nil {
		http.Error(w, "missing service worker", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Service-Worker-Allowed", "/")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

func (s *Server) handleManifest(w http.ResponseWriter, _ *http.Request) {
	data, err := templateFS.ReadFile("templates/manifest.json")
	if err != nil {
		http.Error(w, "missing manifest", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
	_, _ = w.Write(data)
}

func (s *Server) handleVAPIDPublicKey(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireOwner(w, r); !ok {
		return
	}
	if s.pushSvc == nil {
		http.Error(w, "web push is not enabled", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"public_key": s.pushSvc.PublicKey()})
}

func (s *Server) handlePushSubscribe(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.pushSvc == nil {
		http.Error(w, "web push is not enabled", http.StatusNotFound)
		return
	}
	var sub webpush.Subscription
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&sub); err != nil {
		http.Error(w, "invalid push subscription: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.pushSvc.Subscribe(requester, sub); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write([]byte(`{"status":"subscribed"}`))
}

func (s *Server) handlePushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.pushSvc == nil {
		http.Error(w, "web push is not enabled", http.StatusNotFound)
		return
	}
	var body struct {
		Endpoint string `json:"endpoint"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		http.Error(w, "invalid request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.pushSvc.Unsubscribe(requester, body.Endpoint); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"status":"unsubscribed"}`))
}
