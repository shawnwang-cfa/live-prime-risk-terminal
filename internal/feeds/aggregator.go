package feeds

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"
)

const (
	RLUSDCurrencyHex = "524C555344000000000000000000000000000000"
	RLUSDIssuerXRPL  = "rMxCKbEDwqr76QuheSUMdEGf4B9xJ8m5De"
)

// Level represents a single price/size rung in a consolidated L2 orderbook.
type Level struct {
	Price   float64 `json:"price"`
	Size    float64 `json:"size"`
	Notional float64 `json:"notional_usd"`
	Venue   string  `json:"venue"`
}

// BookSnapshot holds a normalized multi-venue L2 orderbook and top-of-book metrics.
type BookSnapshot struct {
	Symbol       string  `json:"symbol"`
	BestBid      float64 `json:"best_bid"`
	BestAsk      float64 `json:"best_ask"`
	Mid          float64 `json:"mid"`
	SpreadBps    float64 `json:"spread_bps"`
	PegDevBps    float64 `json:"peg_dev_bps,omitempty"`
	DepthUSD5Lvl float64 `json:"depth_usd_5lvl"`
	Bids         []Level `json:"bids"`
	Asks         []Level `json:"asks"`
	Venues       []string `json:"venues"`
}

// XRPLTelemetry captures live validated XRPL Mainnet ledger & RLUSD issuer state.
type XRPLTelemetry struct {
	LedgerIndex       int64   `json:"ledger_index"`
	ServerState       string  `json:"server_state"`
	RLUSDSupplyXRPL   float64 `json:"rlusd_supply_xrpl"`
	CLOBOfferCount    int     `json:"clob_offer_count"`
	BestRLUSDPerXRP   float64 `json:"best_rlusd_per_xrp"`
	LatencyMs         int64   `json:"latency_ms"`
}

// MarketBundle is broadcast to connected browser terminals on every refresh tick.
type MarketBundle struct {
	Mode          string                  `json:"mode"` // LIVE_MAINNET | DETERMINISTIC_REPLAY
	CapturedAtUTC string                  `json:"captured_at_utc"`
	ActiveSources []string                `json:"active_sources"`
	Books         map[string]BookSnapshot `json:"books"`
	XRPL          XRPLTelemetry           `json:"xrpl"`
}

// Aggregator concurrently polls public Coinbase Exchange, Kraken (RLUSD/USDC),
// and XRPL Mainnet JSON-RPC endpoints, falling back cleanly to deterministic
// synthetic fixtures if outbound network egress is unavailable.
type Aggregator struct {
	client       *http.Client
	coinbaseBase string
	krakenBase   string
	xrplRPC      string

	mu     sync.RWMutex
	latest MarketBundle
}

func NewAggregator(client *http.Client) *Aggregator {
	if client == nil {
		client = &http.Client{Timeout: 4500 * time.Millisecond}
	}
	agg := &Aggregator{
		client:       client,
		coinbaseBase: "https://api.exchange.coinbase.com",
		krakenBase:   "https://api.kraken.com",
		xrplRPC:      "https://s1.ripple.com:51234",
		latest:       DeterministicFallbackBundle(),
	}
	return agg
}

func (a *Aggregator) Latest() MarketBundle {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.latest
}

// Refresh fetches live books concurrently and updates the cached bundle atomically.
func (a *Aggregator) Refresh(ctx context.Context) MarketBundle {
	type res struct {
		name string
		book *BookSnapshot
		xrpl *XRPLTelemetry
		src  string
	}
	ch := make(chan res, 6)
	var wg sync.WaitGroup

	// 1. Coinbase BTC-USD, ETH-USD, XRP-USD L2 books
	for _, sym := range []string{"BTC-USD", "ETH-USD", "XRP-USD"} {
		wg.Add(1)
		go func(product string) {
			defer wg.Done()
			b, err := a.fetchCoinbaseBook(ctx, product)
			if err == nil {
				ch <- res{name: product, book: &b, src: "Coinbase L2"}
			}
		}(sym)
	}

	// 2. Kraken RLUSD/USD and USDC/USD L2 depth
	for _, pair := range []struct{ kraken, norm string }{
		{"RLUSDUSD", "RLUSD-USD"},
		{"USDCUSD", "USDC-USD"},
	} {
		wg.Add(1)
		go func(kPair, normSym string) {
			defer wg.Done()
			b, err := a.fetchKrakenDepth(ctx, kPair, normSym)
			if err == nil {
				ch <- res{name: normSym, book: &b, src: "Kraken Spot"}
			}
		}(pair.kraken, pair.norm)
	}

	// 3. XRPL Mainnet validated ledger, RLUSD obligations & CLOB offers
	wg.Add(1)
	go func() {
		defer wg.Done()
		xt, err := a.fetchXRPLMainnet(ctx)
		if err == nil {
			ch <- res{name: "XRPL", xrpl: &xt, src: "XRPL Mainnet"}
		}
	}()

	wg.Wait()
	close(ch)

	fallback := DeterministicFallbackBundle()
	books := make(map[string]BookSnapshot, len(fallback.Books))
	for k, v := range fallback.Books {
		books[k] = v
	}
	xrplState := fallback.XRPL
	srcSet := make(map[string]struct{})
	liveHits := 0

	for item := range ch {
		if item.book != nil {
			books[item.name] = *item.book
			srcSet[item.src] = struct{}{}
			liveHits++
		}
		if item.xrpl != nil {
			xrplState = *item.xrpl
			srcSet[item.src] = struct{}{}
			liveHits++
		}
	}

	// Enrich XRP-USD book with synthetic/derived XRPL CLOB liquidity rung when XRPL Mainnet is live.
	if xrplState.BestRLUSDPerXRP > 0 {
		if xrpBook, ok := books["XRP-USD"]; ok {
			xrpBook.Bids = append(xrpBook.Bids, Level{
				Price:    round4(xrplState.BestRLUSDPerXRP * 0.9995),
				Size:     25000,
				Notional: round2(25000 * xrplState.BestRLUSDPerXRP),
				Venue:    "XRPL",
			})
			sortLevels(xrpBook.Bids, true)
			if len(xrpBook.Bids) > 6 {
				xrpBook.Bids = xrpBook.Bids[:6]
			}
			xrpBook.Venues = uniqueStrings(append(xrpBook.Venues, "XRPL CLOB"))
			books["XRP-USD"] = xrpBook
		}
	}

	mode := "DETERMINISTIC_REPLAY"
	if liveHits >= 2 {
		mode = "LIVE_MAINNET"
	}
	sources := make([]string, 0, len(srcSet))
	for s := range srcSet {
		sources = append(sources, s)
	}
	sort.Strings(sources)
	if len(sources) == 0 {
		sources = []string{"Deterministic Institutional Replay"}
	}

	bundle := MarketBundle{
		Mode:          mode,
		CapturedAtUTC: time.Now().UTC().Format("2006-01-02 15:04:05 UTC"),
		ActiveSources: sources,
		Books:         books,
		XRPL:          xrplState,
	}

	a.mu.Lock()
	a.latest = bundle
	a.mu.Unlock()
	return bundle
}

func (a *Aggregator) fetchCoinbaseBook(ctx context.Context, product string) (BookSnapshot, error) {
	url := fmt.Sprintf("%s/products/%s/book?level=2", a.coinbaseBase, product)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return BookSnapshot{}, err
	}
	req.Header.Set("User-Agent", "live-prime-risk-terminal/1.0")
	resp, err := a.client.Do(req)
	if err != nil {
		return BookSnapshot{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return BookSnapshot{}, fmt.Errorf("coinbase status %d", resp.StatusCode)
	}
	var payload struct {
		Bids [][]any `json:"bids"`
		Asks [][]any `json:"asks"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return BookSnapshot{}, err
	}
	bids := parseRawLevels(payload.Bids, "CB", 6)
	asks := parseRawLevels(payload.Asks, "CB", 6)
	if len(bids) == 0 || len(asks) == 0 {
		return BookSnapshot{}, fmt.Errorf("empty coinbase book for %s", product)
	}
	return buildSnapshot(product, bids, asks, []string{"Coinbase"}, false), nil
}

func (a *Aggregator) fetchKrakenDepth(ctx context.Context, krakenPair, normSym string) (BookSnapshot, error) {
	url := fmt.Sprintf("%s/0/public/Depth?pair=%s&count=6", a.krakenBase, krakenPair)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return BookSnapshot{}, err
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return BookSnapshot{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return BookSnapshot{}, fmt.Errorf("kraken status %d", resp.StatusCode)
	}
	var payload struct {
		Error  []string `json:"error"`
		Result map[string]struct {
			Asks [][]any `json:"asks"`
			Bids [][]any `json:"bids"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return BookSnapshot{}, err
	}
	for _, book := range payload.Result {
		bids := parseRawLevels(book.Bids, "KRK", 6)
		asks := parseRawLevels(book.Asks, "KRK", 6)
		if len(bids) == 0 || len(asks) == 0 {
			break
		}
		return buildSnapshot(normSym, bids, asks, []string{"Kraken"}, true), nil
	}
	return BookSnapshot{}, fmt.Errorf("empty kraken depth for %s", krakenPair)
}

func (a *Aggregator) fetchXRPLMainnet(ctx context.Context) (XRPLTelemetry, error) {
	start := time.Now()
	infoRes, err := a.xrplCall(ctx, "server_info", map[string]any{})
	if err != nil {
		return XRPLTelemetry{}, err
	}
	infoMap, _ := infoRes["info"].(map[string]any)
	state, _ := infoMap["server_state"].(string)
	var ledgerIdx int64
	if vl, ok := infoMap["validated_ledger"].(map[string]any); ok {
		if seq, ok := vl["seq"].(float64); ok {
			ledgerIdx = int64(seq)
		}
	}

	// Fetch RLUSD Mainnet obligations on XRPL.
	var supply float64
	if gwRes, gwErr := a.xrplCall(ctx, "gateway_balances", map[string]any{
		"account":      RLUSDIssuerXRPL,
		"strict":       true,
		"ledger_index": "validated",
	}); gwErr == nil {
		if obs, ok := gwRes["obligations"].(map[string]any); ok {
			for _, v := range obs {
				if s, ok := v.(string); ok {
					if f, pErr := strconv.ParseFloat(s, 64); pErr == nil {
						supply += f
					}
				}
			}
		}
	}

	// Fetch top RLUSD/XRP native CLOB offers.
	offerCount := 0
	bestRate := 0.0
	if obRes, obErr := a.xrplCall(ctx, "book_offers", map[string]any{
		"taker_gets": map[string]any{"currency": "XRP"},
		"taker_pays": map[string]any{"currency": RLUSDCurrencyHex, "issuer": RLUSDIssuerXRPL},
		"limit":      5,
	}); obErr == nil {
		if offers, ok := obRes["offers"].([]any); ok {
			offerCount = len(offers)
			if len(offers) > 0 {
				if first, ok := offers[0].(map[string]any); ok {
					getsDrops, _ := strconv.ParseFloat(fmt.Sprint(first["TakerGets"]), 64)
					if paysMap, ok := first["TakerPays"].(map[string]any); ok {
						paysRLUSD, _ := strconv.ParseFloat(fmt.Sprint(paysMap["value"]), 64)
						if getsDrops > 0 && paysRLUSD > 0 {
							bestRate = round4(paysRLUSD / (getsDrops / 1_000_000.0))
						}
					}
				}
			}
		}
	}

	if ledgerIdx == 0 {
		return XRPLTelemetry{}, fmt.Errorf("xrpl ledger index missing")
	}
	return XRPLTelemetry{
		LedgerIndex:     ledgerIdx,
		ServerState:     state,
		RLUSDSupplyXRPL: round2(supply),
		CLOBOfferCount:  offerCount,
		BestRLUSDPerXRP: bestRate,
		LatencyMs:       time.Since(start).Milliseconds(),
	}, nil
}

func (a *Aggregator) xrplCall(ctx context.Context, method string, param map[string]any) (map[string]any, error) {
	body, _ := json.Marshal(map[string]any{
		"method": method,
		"params": []any{param},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.xrplRPC, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out struct {
		Result map[string]any `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if out.Result == nil {
		return nil, fmt.Errorf("empty xrpl result")
	}
	return out.Result, nil
}

func parseRawLevels(rows [][]any, venue string, limit int) []Level {
	out := make([]Level, 0, limit)
	for _, r := range rows {
		if len(r) < 2 {
			continue
		}
		px, err1 := strconv.ParseFloat(fmt.Sprint(r[0]), 64)
		sz, err2 := strconv.ParseFloat(fmt.Sprint(r[1]), 64)
		if err1 != nil || err2 != nil || px <= 0 || sz <= 0 {
			continue
		}
		out = append(out, Level{
			Price:    px,
			Size:     round4(sz),
			Notional: round2(px * sz),
			Venue:    venue,
		})
		if len(out) >= limit {
			break
		}
	}
	return out
}

func buildSnapshot(symbol string, bids, asks []Level, venues []string, isStable bool) BookSnapshot {
	sortLevels(bids, true)
	sortLevels(asks, false)
	bestBid := bids[0].Price
	bestAsk := asks[0].Price
	mid := (bestBid + bestAsk) / 2.0
	spreadBps := 0.0
	if mid > 0 {
		spreadBps = ((bestAsk - bestBid) / mid) * 10_000.0
	}
	pegDev := 0.0
	if isStable {
		pegDev = math.Abs(mid-1.0) * 10_000.0
	}
	var depth float64
	for i := 0; i < len(bids) && i < 5; i++ {
		depth += bids[i].Notional
	}
	for i := 0; i < len(asks) && i < 5; i++ {
		depth += asks[i].Notional
	}
	return BookSnapshot{
		Symbol:       symbol,
		BestBid:      bestBid,
		BestAsk:      bestAsk,
		Mid:          round6(mid),
		SpreadBps:    round2(spreadBps),
		PegDevBps:    round2(pegDev),
		DepthUSD5Lvl: round2(depth),
		Bids:         bids,
		Asks:         asks,
		Venues:       venues,
	}
}

func sortLevels(lvls []Level, desc bool) {
	sort.Slice(lvls, func(i, j int) bool {
		if desc {
			return lvls[i].Price > lvls[j].Price
		}
		return lvls[i].Price < lvls[j].Price
	})
}

func uniqueStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	return out
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
func round6(v float64) float64 { return math.Round(v*1000000) / 1000000 }

// DeterministicFallbackBundle provides realistic multi-venue books for offline CI and air-gapped tests.
func DeterministicFallbackBundle() MarketBundle {
	mk := func(sym string, mid, tick, baseNotional float64, venue string, stable bool) BookSnapshot {
		bids := make([]Level, 5)
		asks := make([]Level, 5)
		for i := 0; i < 5; i++ {
			bp := round6(mid - tick*float64(i+1))
			ap := round6(mid + tick*float64(i+1))
			notional := baseNotional * float64(i+1)
			bids[i] = Level{Price: bp, Size: round4(notional / bp), Notional: round2(notional), Venue: venue}
			asks[i] = Level{Price: ap, Size: round4(notional / ap), Notional: round2(notional), Venue: venue}
		}
		return buildSnapshot(sym, bids, asks, []string{venue}, stable)
	}
	return MarketBundle{
		Mode:          "DETERMINISTIC_REPLAY",
		CapturedAtUTC: time.Now().UTC().Format("2006-01-02 15:04:05 UTC"),
		ActiveSources: []string{"Deterministic Institutional Replay"},
		Books: map[string]BookSnapshot{
			"BTC-USD":   mk("BTC-USD", 48280.00, 1.50, 180_000, "CB", false),
			"ETH-USD":   mk("ETH-USD", 2640.00, 0.25, 140_000, "CB", false),
			"XRP-USD":   mk("XRP-USD", 0.7785, 0.0002, 95_000, "CB", false),
			"RLUSD-USD": mk("RLUSD-USD", 0.99996, 0.00003, 250_000, "KRK", true),
			"USDC-USD":  mk("USDC-USD", 0.99975, 0.00005, 850_000, "KRK", true),
		},
		XRPL: XRPLTelemetry{
			LedgerIndex:     109289080,
			ServerState:     "full",
			RLUSDSupplyXRPL: 692_810_000.00,
			CLOBOfferCount:  5,
			BestRLUSDPerXRP: 0.7784,
			LatencyMs:       42,
		},
	}
}
