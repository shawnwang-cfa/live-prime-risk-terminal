package stream

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
)

// Hub manages non-blocking Server-Sent Events (SSE) fan-out to connected browser terminals.
type Hub struct {
	mu          sync.RWMutex
	clients     map[chan []byte]struct{}
	broadcasts  atomic.Int64
	activeConns atomic.Int64
}

func NewHub() *Hub {
	return &Hub{
		clients: make(map[chan []byte]struct{}),
	}
}

func (h *Hub) Broadcast(payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	h.broadcasts.Add(1)
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.clients {
		select {
		case ch <- raw:
		default:
			// Drop slow consumer frame rather than blocking live market fan-out.
		}
	}
}

func (h *Hub) ServeSSE(w http.ResponseWriter, r *http.Request, initialPayload any) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan []byte, 8)
	h.mu.Lock()
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
	h.activeConns.Add(1)

	defer func() {
		h.mu.Lock()
		delete(h.clients, ch)
		h.mu.Unlock()
		h.activeConns.Add(-1)
	}()

	if initialPayload != nil {
		if initBytes, err := json.Marshal(initialPayload); err == nil {
			_, _ = fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", initBytes)
			flusher.Flush()
		}
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-ch:
			_, _ = fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", msg)
			flusher.Flush()
		}
	}
}

func (h *Hub) Stats() (active, broadcasts int64) {
	return h.activeConns.Load(), h.broadcasts.Load()
}
