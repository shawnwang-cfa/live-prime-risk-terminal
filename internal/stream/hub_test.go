package stream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHubServeSSEAndBroadcast(t *testing.T) {
	hub := NewHub()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	req := httptest.NewRequest(http.MethodGet, "/v1/stream", nil).WithContext(ctx)
	rec := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		hub.ServeSSE(rec, req, map[string]string{"hello": "init"})
		close(done)
	}()

	time.Sleep(30 * time.Millisecond)
	hub.Broadcast(map[string]string{"tick": "live"})
	time.Sleep(30 * time.Millisecond)
	active, broadcasts := hub.Stats()
	if active != 1 || broadcasts != 1 {
		t.Fatalf("expected active=1 broadcasts=1, got active=%d broadcasts=%d", active, broadcasts)
	}
	cancel()
	<-done

	body := rec.Body.String()
	if !strings.Contains(body, `"hello":"init"`) || !strings.Contains(body, `"tick":"live"`) {
		t.Fatalf("unexpected SSE body: %s", body)
	}
}
