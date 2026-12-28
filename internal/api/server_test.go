package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/shawnwang-cfa/live-prime-risk-terminal/internal/desk"
	"github.com/shawnwang-cfa/live-prime-risk-terminal/internal/feeds"
	"github.com/shawnwang-cfa/live-prime-risk-terminal/internal/stream"
)

func TestAPISnapshotRFQStressAndCure(t *testing.T) {
	agg := feeds.NewAggregator(nil)
	eng, err := desk.NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	hub := stream.NewHub()
	srv := NewServer(agg, eng, hub, nil)
	h := srv.Handler()

	doReq(t, h, http.MethodGet, "/healthz", nil, http.StatusOK)
	doReq(t, h, http.MethodGet, "/v1/snapshot", nil, http.StatusOK)

	qRec := doReq(t, h, http.MethodPost, "/v1/rfq/quote", map[string]any{
		"symbol": "BTC-USD", "side": "BUY", "notional_usd": 500_000,
	}, http.StatusOK)
	var q desk.FirmQuote
	_ = json.Unmarshal(qRec.Body.Bytes(), &q)

	doReq(t, h, http.MethodPost, "/v1/rfq/execute", map[string]any{"quote_id": q.QuoteID}, http.StatusOK)
	doReq(t, h, http.MethodPost, "/v1/risk/stress", map[string]any{"crypto_shock_pct": -15.0, "rlusd_depeg_bps": 40.0}, http.StatusOK)
	doReq(t, h, http.MethodPost, "/v1/risk/cure", map[string]any{"amount_usd": 250_000}, http.StatusOK)

	mRec := httptest.NewRecorder()
	h.ServeHTTP(mRec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if !bytes.Contains(mRec.Body.Bytes(), []byte("terminal_rfq_executions_total 1")) {
		t.Fatalf("unexpected metrics: %s", mRec.Body.String())
	}
}

func doReq(t *testing.T, h http.Handler, method, path string, body any, want int) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != want {
		t.Fatalf("%s %s: expected %d, got %d (%s)", method, path, want, rec.Code, rec.Body.String())
	}
	return rec
}
