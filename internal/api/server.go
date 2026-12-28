package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/shawnwang-cfa/live-prime-risk-terminal/internal/desk"
	"github.com/shawnwang-cfa/live-prime-risk-terminal/internal/feeds"
	"github.com/shawnwang-cfa/live-prime-risk-terminal/internal/stream"
)

// Server wires REST endpoints, SSE live streaming, Prometheus metrics, and static UI serving.
type Server struct {
	agg         *feeds.Aggregator
	desk        *desk.Engine
	hub         *stream.Hub
	uiFS        http.FileSystem
	mux         *http.ServeMux
	rfqQuoted   atomic.Int64
	rfqExecuted atomic.Int64
}

func NewServer(agg *feeds.Aggregator, deskEng *desk.Engine, hub *stream.Hub, uiFS http.FileSystem) *Server {
	s := &Server{
		agg:  agg,
		desk: deskEng,
		hub:  hub,
		uiFS: uiFS,
		mux:  http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /metrics", s.handleMetrics)
	s.mux.HandleFunc("GET /v1/snapshot", s.handleSnapshot)
	s.mux.HandleFunc("GET /v1/stream", s.handleStream)
	s.mux.HandleFunc("POST /v1/rfq/quote", s.handleRFQQuote)
	s.mux.HandleFunc("POST /v1/rfq/execute", s.handleRFQExecute)
	s.mux.HandleFunc("POST /v1/risk/stress", s.handleStress)
	s.mux.HandleFunc("POST /v1/risk/cure", s.handleCure)
	if s.uiFS != nil {
		s.mux.Handle("/", http.FileServer(s.uiFS))
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	mkt := s.agg.Latest()
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"service":        "live-prime-risk-terminal",
		"feed_mode":      mkt.Mode,
		"xrpl_ledger":    mkt.XRPL.LedgerIndex,
		"active_sources": mkt.ActiveSources,
	})
}

func (s *Server) handleMetrics(w http.ResponseWriter, _ *http.Request) {
	activeSSE, broadcasts := s.hub.Stats()
	snap := s.desk.Snapshot(s.agg.Latest())
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	var b strings.Builder
	fmt.Fprintf(&b, "# TYPE terminal_sse_clients gauge\nterminal_sse_clients %d\n", activeSSE)
	fmt.Fprintf(&b, "# TYPE terminal_sse_broadcasts_total counter\nterminal_sse_broadcasts_total %d\n", broadcasts)
	fmt.Fprintf(&b, "# TYPE terminal_rfq_quotes_total counter\nterminal_rfq_quotes_total %d\n", s.rfqQuoted.Load())
	fmt.Fprintf(&b, "# TYPE terminal_rfq_executions_total counter\nterminal_rfq_executions_total %d\n", s.rfqExecuted.Load())
	fmt.Fprintf(&b, "# TYPE terminal_margin_utilization_pct gauge\nterminal_margin_utilization_pct %.2f\n", snap.Margin.UtilizationPct)
	fmt.Fprintf(&b, "# TYPE terminal_netting_compression_pct gauge\nterminal_netting_compression_pct %.2f\n", snap.Netting.VolumeCompressionPct)
	_, _ = w.Write([]byte(b.String()))
}

func (s *Server) handleSnapshot(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.desk.Snapshot(s.agg.Latest()))
}

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	s.hub.ServeSSE(w, r, s.desk.Snapshot(s.agg.Latest()))
}

func (s *Server) handleRFQQuote(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Symbol      string  `json:"symbol"`
		Side        string  `json:"side"`
		NotionalUSD float64 `json:"notional_usd"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	q, err := s.desk.QuoteRFQ(s.agg.Latest(), req.Symbol, req.Side, req.NotionalUSD)
	if err != nil {
		writeDomainErr(w, err)
		return
	}
	s.rfqQuoted.Add(1)
	writeJSON(w, http.StatusOK, q)
}

func (s *Server) handleRFQExecute(w http.ResponseWriter, r *http.Request) {
	var req struct {
		QuoteID string `json:"quote_id"`
	}
	if err := decodeJSON(r, &req); err != nil || req.QuoteID == "" {
		writeErr(w, http.StatusBadRequest, "quote_id is required")
		return
	}
	mkt := s.agg.Latest()
	fill, marginRep, err := s.desk.ExecuteRFQ(req.QuoteID, mkt)
	if err != nil {
		writeDomainErr(w, err)
		return
	}
	s.rfqExecuted.Add(1)
	snap := s.desk.Snapshot(mkt)
	s.hub.Broadcast(snap)
	writeJSON(w, http.StatusOK, map[string]any{
		"fill":     fill,
		"margin":   marginRep,
		"snapshot": snap,
	})
}

func (s *Server) handleStress(w http.ResponseWriter, r *http.Request) {
	var cfg desk.StressConfig
	if err := decodeJSON(r, &cfg); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid stress JSON payload")
		return
	}
	mkt := s.agg.Latest()
	_ = s.desk.SetStress(cfg, mkt)
	snap := s.desk.Snapshot(mkt)
	s.hub.Broadcast(snap)
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleCure(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AmountUSD float64 `json:"amount_usd"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid cure JSON payload")
		return
	}
	mkt := s.agg.Latest()
	if _, err := s.desk.ApplyRLUSDCure(req.AmountUSD, mkt); err != nil {
		writeDomainErr(w, err)
		return
	}
	snap := s.desk.Snapshot(mkt)
	s.hub.Broadcast(snap)
	writeJSON(w, http.StatusOK, snap)
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func writeDomainErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, desk.ErrQuoteNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, desk.ErrQuoteExpired):
		writeErr(w, http.StatusGone, err.Error())
	default:
		writeErr(w, http.StatusBadRequest, err.Error())
	}
}
