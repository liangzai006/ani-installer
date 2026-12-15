package webinstaller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

func (s *Server) serveEvents(w http.ResponseWriter, r *http.Request, id string) {
	if !s.hasRun(id) {
		writeError(w, http.StatusNotFound, "run_not_found")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "stream_unavailable")
		return
	}
	var last uint64
	if raw := r.Header.Get("Last-Event-ID"); raw != "" {
		v, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || v == ^uint64(0) {
			writeError(w, http.StatusBadRequest, "invalid_event_id")
			return
		}
		last = v
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		if !s.hasRun(id) {
			return
		}
		events, notify, stale := s.events.since(last)
		if stale {
			snapID := s.events.nextID(last)
			snapRaw, err := json.Marshal(s.snapshotEvent(id))
			if err != nil {
				return
			}
			if _, err := fmt.Fprintf(w, "id: %d\nevent: snapshot\ndata: %s\n\n", snapID, snapRaw); err != nil {
				return
			}
			flusher.Flush()
			last = snapID
			continue
		}
		for _, event := range events {
			if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", event.ID, event.Type, event.Data); err != nil {
				return
			}
			last = event.ID
		}
		if len(events) > 0 {
			flusher.Flush()
		}
		select {
		case <-r.Context().Done():
			return
		case <-notify:
		case <-ticker.C:
			hbID, idle := s.events.idleID(last)
			if !idle {
				continue
			}
			if _, err := fmt.Fprintf(w, "id: %d\nevent: heartbeat\ndata: {}\n\n", hbID); err != nil {
				return
			}
			flusher.Flush()
			last = hbID
		}
	}
}
