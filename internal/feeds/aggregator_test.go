package feeds

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFallbackAndMockedLiveRefresh(t *testing.T) {
	fb := DeterministicFallbackBundle()
	if len(fb.Books) != 5 || fb.Books["RLUSD-USD"].BestBid <= 0 {
		t.Fatalf("invalid fallback bundle: %+v", fb)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/products/", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"bids": [][]any{{"50000.00", "1.5"}, {"49998.00", "2.0"}},
			"asks": [][]any{{"50001.00", "1.2"}, {"50003.00", "3.0"}},
		})
	})
	mux.HandleFunc("/0/public/Depth", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": []string{},
			"result": map[string]any{
				"RLUSDUSD": map[string]any{
					"bids": [][]any{{"0.99995", "100000", 1}},
					"asks": [][]any{{"1.00000", "100000", 1}},
				},
			},
		})
	})
	mux.HandleFunc("/xrpl", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"result": map[string]any{
				"info": map[string]any{
					"server_state":     "full",
					"validated_ledger": map[string]any{"seq": 109290000},
				},
				"obligations": map[string]any{"RLUSD": "692810000.00"},
				"offers":      []any{},
			},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	agg := NewAggregator(srv.Client())
	agg.coinbaseBase = srv.URL
	agg.krakenBase = srv.URL
	agg.xrplRPC = srv.URL + "/xrpl"

	bundle := agg.Refresh(context.Background())
	if bundle.Mode != "LIVE_MAINNET" {
		t.Fatalf("expected LIVE_MAINNET mode, got %s", bundle.Mode)
	}
	if bundle.Books["BTC-USD"].BestBid != 50000.00 || bundle.XRPL.LedgerIndex != 109290000 {
		t.Fatalf("unexpected refreshed state: %+v", bundle)
	}
}
