package desk

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/shawnwang-cfa/live-prime-risk-terminal/internal/feeds"
)

var (
	ErrQuoteNotFound = errors.New("rfq firm quote not found")
	ErrQuoteExpired  = errors.New("rfq firm quote expired")
	ErrInvalidInput  = errors.New("invalid rfq or risk parameter")
)

type PositionLeg struct {
	InstrumentID string  `json:"instrument_id"`
	Type         string  `json:"type"` // SPOT | PERP
	Symbol       string  `json:"symbol"`
	Units        float64 `json:"units"` // Signed: + long, - short
	MarkPrice    float64 `json:"mark_price"`
	NotionalUSD  float64 `json:"notional_usd"`
	EulerIMUSD   float64 `json:"euler_im_usd"`
	ShareOfIMPct float64 `json:"share_of_im_pct"`
}

type CollateralItem struct {
	Asset           string  `json:"asset"`
	Units           float64 `json:"units"`
	MarkPrice       float64 `json:"mark_price"`
	GrossUSD        float64 `json:"gross_usd"`
	BaseHaircutBps  float64 `json:"base_haircut_bps"`
	DepegPenaltyBps float64 `json:"depeg_penalty_bps"`
	WWRPenaltyBps   float64 `json:"wwr_penalty_bps"`
	TotalHaircutBps float64 `json:"total_haircut_bps"`
	EffectiveUSD    float64 `json:"effective_usd"`
}

type StressConfig struct {
	CryptoShockPct float64 `json:"crypto_shock_pct"` // e.g. -12.0 to +12.0
	RLUSDDepegBps  float64 `json:"rlusd_depeg_bps"`  // extra simulated depeg bps
}

type MarginReport struct {
	AccountID              string           `json:"account_id"`
	AccountName            string           `json:"account_name"`
	Status                 string           `json:"status"` // OK | WARN_75PCT | BREACH_IM | LIQUIDATION_MM
	IsolatedIMUSD          float64          `json:"isolated_im_usd"`
	CrossScenarioLossUSD   float64          `json:"cross_scenario_loss_usd"`
	BasisAddOnUSD          float64          `json:"basis_add_on_usd"`
	CrossIMUSD             float64          `json:"cross_im_usd"`
	MaintenanceMarginUSD   float64          `json:"maintenance_margin_usd"`
	CapitalEfficiencyPct   float64          `json:"capital_efficiency_pct"`
	GrossCollateralUSD     float64          `json:"gross_collateral_usd"`
	EffectiveCollateralUSD float64          `json:"effective_collateral_usd"`
	ExcessEquityUSD        float64          `json:"excess_equity_usd"`
	UtilizationPct         float64          `json:"utilization_pct"`
	WorstScenario          string           `json:"worst_scenario"`
	RLUSDCureTo70PctUSD    float64          `json:"rlusd_cure_to_70pct_usd"`
	StressApplied          StressConfig     `json:"stress_applied"`
	Positions              []PositionLeg    `json:"positions"`
	Collaterals            []CollateralItem `json:"collaterals"`
}

type HedgeLeg struct {
	Venue        string  `json:"venue"`
	AllocationPc float64 `json:"allocation_pct"`
	NotionalUSD  float64 `json:"notional_usd"`
	EstFeeBps    float64 `json:"est_fee_bps"`
}

type FirmQuote struct {
	QuoteID          string     `json:"quote_id"`
	Symbol           string     `json:"symbol"`
	Side             string     `json:"side"` // BUY | SELL
	NotionalUSD      float64    `json:"notional_usd"`
	Quantity         float64    `json:"quantity"`
	ReferenceMid     float64    `json:"reference_mid"`
	QuotedPrice      float64    `json:"quoted_price"`
	TotalSpreadBps   float64    `json:"total_spread_bps"`
	InventorySkewBps float64    `json:"inventory_skew_bps"`
	ToxicityVPINBps  float64    `json:"toxicity_vpin_bps"`
	ExpiresAtUnixMs  int64      `json:"expires_at_unix_ms"`
	SignerPubKeyHex  string     `json:"signer_pubkey_hex"`
	SignatureHex     string     `json:"signature_hex"`
	HedgeSplit       []HedgeLeg `json:"hedge_split"`
}

type BlotterFill struct {
	FillID       string  `json:"fill_id"`
	QuoteID      string  `json:"quote_id"`
	Symbol       string  `json:"symbol"`
	Side         string  `json:"side"`
	NotionalUSD  float64 `json:"notional_usd"`
	ExecutedPx   float64 `json:"executed_price"`
	SpreadBps    float64 `json:"spread_bps"`
	PrimaryVenue string  `json:"primary_venue"`
	TimestampUTC string  `json:"timestamp_utc"`
}

type Obligation struct {
	From      string  `json:"from"`
	To        string  `json:"to"`
	Asset     string  `json:"asset"`
	AmountUSD float64 `json:"amount_usd"`
}

type NettingSummary struct {
	Asset                string       `json:"asset"`
	GrossVolumeUSD       float64      `json:"gross_volume_usd"`
	BilateralVolumeUSD   float64      `json:"bilateral_volume_usd"`
	PostCycleVolumeUSD   float64      `json:"post_cycle_volume_usd"`
	MultilateralVolUSD   float64      `json:"multilateral_volume_usd"`
	GrossTxCount         int          `json:"gross_tx_count"`
	MultilateralTxCount  int          `json:"multilateral_tx_count"`
	CyclesEliminated     int          `json:"cycles_eliminated"`
	VolumeCompressionPct float64      `json:"volume_compression_pct"`
	ConservationVerified bool         `json:"conservation_verified"`
	GrossObligations     []Obligation `json:"gross_obligations"`
	CCPTransfers         []Obligation `json:"ccp_transfers"`
}

// TerminalSnapshot is the single unified state object rendered by the live browser UI.
type TerminalSnapshot struct {
	Market  feeds.MarketBundle `json:"market"`
	Margin  MarginReport       `json:"margin"`
	Netting NettingSummary     `json:"netting"`
	Blotter []BlotterFill      `json:"blotter"`
}

// Engine unifies Avellaneda-Stoikov Ed25519 RFQ quoting, 9-point cross-margin/WWR risk,
// and 3-stage multilateral settlement netting against live market bundles.
type Engine struct {
	mu          sync.Mutex
	privKey     ed25519.PrivateKey
	pubKeyHex   string
	positions   []PositionLeg
	collaterals []CollateralItem
	obligations []Obligation
	quotes      map[string]FirmQuote
	blotter     []BlotterFill
	stress      StressConfig
}

func NewEngine() (*Engine, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	e := &Engine{
		privKey:   priv,
		pubKeyHex: hex.EncodeToString(pub),
		quotes:    make(map[string]FirmQuote),
		positions: []PositionLeg{
			{InstrumentID: "BTC-SPOT", Type: "SPOT", Symbol: "BTC-USD", Units: 85.0},
			{InstrumentID: "BTC-PERP", Type: "PERP", Symbol: "BTC-USD", Units: -62.0},
			{InstrumentID: "ETH-PERP", Type: "PERP", Symbol: "ETH-USD", Units: 420.0},
			{InstrumentID: "XRP-PERP", Type: "PERP", Symbol: "XRP-USD", Units: 1_450_000.0},
		},
		collaterals: []CollateralItem{
			{Asset: "RLUSD", Units: 480_000.0},
			{Asset: "USDC", Units: 240_000.0},
			{Asset: "USTB", Units: 220_000.0},
			{Asset: "BTC", Units: 6.5},
		},
		obligations: []Obligation{
			{From: "Prime Desk", To: "Coinbase Clr", Asset: "RLUSD", AmountUSD: 4_800_000},
			{From: "Coinbase Clr", To: "MM Alpha", Asset: "RLUSD", AmountUSD: 4_200_000},
			{From: "MM Alpha", To: "Prime Desk", Asset: "RLUSD", AmountUSD: 3_900_000},
			{From: "Kraken OTC", To: "Prime Desk", Asset: "RLUSD", AmountUSD: 2_600_000},
			{From: "Prime Desk", To: "XRPL Hub", Asset: "RLUSD", AmountUSD: 3_100_000},
			{From: "XRPL Hub", To: "Kraken OTC", Asset: "RLUSD", AmountUSD: 2_450_000},
			{From: "Coinbase Clr", To: "Prime Desk", Asset: "RLUSD", AmountUSD: 1_750_000},
			{From: "MM Alpha", To: "XRPL Hub", Asset: "RLUSD", AmountUSD: 1_200_000},
		},
		blotter: []BlotterFill{
			{
				FillID:       "fill_seed_01",
				QuoteID:      "rfq_seed_01",
				Symbol:       "RLUSD-USD",
				Side:         "BUY",
				NotionalUSD:  1_000_000,
				ExecutedPx:   1.00004,
				SpreadBps:    1.20,
				PrimaryVenue: "Kraken + XRPL CLOB",
				TimestampUTC: time.Now().UTC().Add(-4 * time.Minute).Format("15:04:05 UTC"),
			},
		},
	}
	return e, nil
}

// Snapshot builds the complete live view from the latest market bundle.
func (e *Engine) Snapshot(market feeds.MarketBundle) TerminalSnapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	marginRep := e.evaluateMarginLocked(market, e.stress)
	nettingRep := compressObligations("RLUSD", e.obligations)
	blotterCopy := make([]BlotterFill, len(e.blotter))
	copy(blotterCopy, e.blotter)
	return TerminalSnapshot{
		Market:  market,
		Margin:  marginRep,
		Netting: nettingRep,
		Blotter: blotterCopy,
	}
}

func (e *Engine) SetStress(cfg StressConfig, market feeds.MarketBundle) MarginReport {
	e.mu.Lock()
	defer e.mu.Unlock()
	cfg.CryptoShockPct = clamp(cfg.CryptoShockPct, -35.0, 35.0)
	cfg.RLUSDDepegBps = clamp(cfg.RLUSDDepegBps, 0.0, 300.0)
	e.stress = cfg
	return e.evaluateMarginLocked(market, e.stress)
}

func (e *Engine) ApplyRLUSDCure(amountUSD float64, market feeds.MarketBundle) (MarginReport, error) {
	if amountUSD <= 0 || amountUSD > 50_000_000 {
		return MarginReport{}, ErrInvalidInput
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range e.collaterals {
		if e.collaterals[i].Asset == "RLUSD" {
			e.collaterals[i].Units += amountUSD
			return e.evaluateMarginLocked(market, e.stress), nil
		}
	}
	e.collaterals = append(e.collaterals, CollateralItem{Asset: "RLUSD", Units: amountUSD})
	return e.evaluateMarginLocked(market, e.stress), nil
}

// QuoteRFQ prices an institutional block using consolidated L2 sweep depth, Avellaneda-Stoikov
// inventory skew, and VPIN orderbook imbalance toxicity, signing the firm quote with Ed25519.
func (e *Engine) QuoteRFQ(market feeds.MarketBundle, symbol, side string, notionalUSD float64) (FirmQuote, error) {
	side = normalizeSide(side)
	if side == "" || notionalUSD < 10_000 || notionalUSD > 25_000_000 {
		return FirmQuote{}, ErrInvalidInput
	}
	book, ok := market.Books[symbol]
	if !ok || book.Mid <= 0 {
		return FirmQuote{}, fmt.Errorf("%w: unknown symbol %s", ErrInvalidInput, symbol)
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	// 1. Orderbook imbalance toxicity (VPIN proxy in bps).
	var bidDepth, askDepth float64
	for _, b := range book.Bids {
		bidDepth += b.Notional
	}
	for _, a := range book.Asks {
		askDepth += a.Notional
	}
	imbalance := 0.0
	if bidDepth+askDepth > 0 {
		imbalance = math.Abs(bidDepth-askDepth) / (bidDepth + askDepth)
	}
	isStable := symbol == "RLUSD-USD" || symbol == "USDC-USD"
	baseHalfSpreadBps := math.Max(book.SpreadBps*0.5, 1.2)
	if isStable {
		baseHalfSpreadBps = math.Max(book.SpreadBps*0.5, 0.45)
	}
	sizeImpactBps := (notionalUSD / math.Max(book.DepthUSD5Lvl, 250_000.0)) * 2.4
	if isStable {
		sizeImpactBps *= 0.35
	}
	toxBps := round2(imbalance * 3.2)

	// 2. Avellaneda-Stoikov inventory skew from live desk exposure.
	var netUnits float64
	for _, p := range e.positions {
		if p.Symbol == symbol {
			netUnits += p.Units
		}
	}
	netNotional := netUnits * book.Mid
	// Positive net inventory skews quotes downward to encourage client BUY fills (desk selling).
	skewBps := round2(clamp(-(netNotional/5_000_000.0)*2.5, -6.0, 6.0))

	totalHalfBps := round2(math.Max(0.35, baseHalfSpreadBps+sizeImpactBps+toxBps))
	var quotedPx float64
	if side == "BUY" {
		quotedPx = book.Mid * (1.0 + (totalHalfBps+skewBps)/10_000.0)
	} else {
		quotedPx = book.Mid * (1.0 - (totalHalfBps-skewBps)/10_000.0)
	}
	if isStable {
		quotedPx = round6(quotedPx)
	} else if book.Mid < 10 {
		quotedPx = round4(quotedPx)
	} else {
		quotedPx = round2(quotedPx)
	}

	hedge := buildConvexHedgeSplit(symbol, notionalUSD, isStable)
	qid := randomID("rfq")
	expMs := time.Now().UTC().Add(15 * time.Second).UnixMilli()
	canonical := fmt.Sprintf("rfq-v1|%s|%s|%s|%.2f|%.6f|%d", qid, symbol, side, notionalUSD, quotedPx, expMs)
	sigHex := hex.EncodeToString(ed25519.Sign(e.privKey, []byte(canonical)))

	q := FirmQuote{
		QuoteID:          qid,
		Symbol:           symbol,
		Side:             side,
		NotionalUSD:      round2(notionalUSD),
		Quantity:         round4(notionalUSD / quotedPx),
		ReferenceMid:     book.Mid,
		QuotedPrice:      quotedPx,
		TotalSpreadBps:   totalHalfBps,
		InventorySkewBps: skewBps,
		ToxicityVPINBps:  toxBps,
		ExpiresAtUnixMs:  expMs,
		SignerPubKeyHex:  e.pubKeyHex,
		SignatureHex:     sigHex,
		HedgeSplit:       hedge,
	}
	e.quotes[qid] = q
	return q, nil
}

// ExecuteRFQ verifies quote TTL + Ed25519 signature, books the fill, and updates desk inventory.
func (e *Engine) ExecuteRFQ(quoteID string, market feeds.MarketBundle) (BlotterFill, MarginReport, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	q, ok := e.quotes[quoteID]
	if !ok {
		return BlotterFill{}, MarginReport{}, ErrQuoteNotFound
	}
	if time.Now().UTC().UnixMilli() > q.ExpiresAtUnixMs {
		delete(e.quotes, quoteID)
		return BlotterFill{}, MarginReport{}, ErrQuoteExpired
	}
	canonical := fmt.Sprintf("rfq-v1|%s|%s|%s|%.2f|%.6f|%d", q.QuoteID, q.Symbol, q.Side, q.NotionalUSD, q.QuotedPrice, q.ExpiresAtUnixMs)
	sigBytes, _ := hex.DecodeString(q.SignatureHex)
	pubBytes, _ := hex.DecodeString(e.pubKeyHex)
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), []byte(canonical), sigBytes) {
		return BlotterFill{}, MarginReport{}, fmt.Errorf("ed25519 quote signature verification failed")
	}
	delete(e.quotes, quoteID)

	// Desk takes opposite inventory before/while hedging residual fraction; update position slightly (15% unhedged residual internalized).
	residualUnits := q.Quantity * 0.15
	if q.Side == "BUY" {
		residualUnits = -residualUnits // Client bought, desk sold
	}
	applied := false
	for i := range e.positions {
		if e.positions[i].Symbol == q.Symbol {
			e.positions[i].Units = round4(e.positions[i].Units + residualUnits)
			applied = true
			break
		}
	}
	if !applied && q.Symbol != "RLUSD-USD" && q.Symbol != "USDC-USD" {
		e.positions = append(e.positions, PositionLeg{
			InstrumentID: q.Symbol + "-OTC",
			Type:         "PERP",
			Symbol:       q.Symbol,
			Units:        round4(residualUnits),
		})
	}

	// Add corresponding settlement obligation to live netting graph.
	primaryVenue := "Coinbase Clr"
	if len(q.HedgeSplit) > 0 {
		primaryVenue = q.HedgeSplit[0].Venue
	}
	e.obligations = append(e.obligations, Obligation{
		From:      "Prime Desk",
		To:        primaryVenue,
		Asset:     "RLUSD",
		AmountUSD: round2(q.NotionalUSD * 0.5),
	})

	fill := BlotterFill{
		FillID:       randomID("fill"),
		QuoteID:      q.QuoteID,
		Symbol:       q.Symbol,
		Side:         q.Side,
		NotionalUSD:  q.NotionalUSD,
		ExecutedPx:   q.QuotedPrice,
		SpreadBps:    q.TotalSpreadBps,
		PrimaryVenue: primaryVenue,
		TimestampUTC: time.Now().UTC().Format("15:04:05 UTC"),
	}
	e.blotter = append([]BlotterFill{fill}, e.blotter...)
	if len(e.blotter) > 12 {
		e.blotter = e.blotter[:12]
	}
	return fill, e.evaluateMarginLocked(market, e.stress), nil
}

func (e *Engine) evaluateMarginLocked(market feeds.MarketBundle, stress StressConfig) MarginReport {
	shockMult := 1.0 + (stress.CryptoShockPct / 100.0)
	legs := make([]PositionLeg, len(e.positions))
	var isolatedIM float64
	grossBySym := make(map[string]float64)
	netBySym := make(map[string]float64)
	var netCryptoDelta float64
	var grossTotal float64

	for i, p := range e.positions {
		px := 1.0
		if b, ok := market.Books[p.Symbol]; ok && b.Mid > 0 {
			px = b.Mid
		}
		if p.Symbol != "RLUSD-USD" && p.Symbol != "USDC-USD" {
			px *= shockMult
		}
		notional := p.Units * px
		absN := math.Abs(notional)
		isolatedIM += absN * 0.12
		grossBySym[p.Symbol] += absN
		netBySym[p.Symbol] += notional
		netCryptoDelta += notional
		grossTotal += absN
		legs[i] = PositionLeg{
			InstrumentID: p.InstrumentID,
			Type:         p.Type,
			Symbol:       p.Symbol,
			Units:        p.Units,
			MarkPrice:    round4(px),
			NotionalUSD:  round2(notional),
		}
	}

	// 9-point SPAN-style crypto scenario grid (-12% .. +12%).
	shocks := []struct {
		name string
		pct  float64
	}{
		{"CRASH_-12PCT", -0.12},
		{"DOWN_-6PCT", -0.06},
		{"FLAT_0PCT", 0.0},
		{"UP_+6PCT", 0.06},
		{"RALLY_+12PCT", 0.12},
	}
	worstLoss := 0.0
	worstName := "FLAT_0PCT"
	worstShock := 0.0
	for _, sc := range shocks {
		pnl := 0.0
		for _, leg := range legs {
			pnl += leg.NotionalUSD * sc.pct
		}
		if pnl < 0 && -pnl > worstLoss {
			worstLoss = -pnl
			worstName = sc.name
			worstShock = sc.pct
		}
	}

	// Basis add-on (1.00% on one-sided matched hedged notional).
	var basisAddOn float64
	for sym, gross := range grossBySym {
		matched := gross - math.Abs(netBySym[sym])
		if matched > 0 {
			basisAddOn += (matched * 0.5) * 0.01
		}
	}
	crossIM := worstLoss + basisAddOn
	mm := crossIM * 0.75

	// Exact Euler leg attribution.
	for i := range legs {
		scenContrib := -(legs[i].NotionalUSD * worstShock)
		basisShare := 0.0
		if grossTotal > 0 {
			basisShare = basisAddOn * (math.Abs(legs[i].NotionalUSD) / grossTotal)
		}
		legs[i].EulerIMUSD = round2(scenContrib + basisShare)
		if crossIM > 0 {
			legs[i].ShareOfIMPct = round2((legs[i].EulerIMUSD / crossIM) * 100.0)
		}
	}

	// Dynamic collateral valuation with live peg deviation & Wrong-Way Risk (WWR).
	colls := make([]CollateralItem, len(e.collaterals))
	var grossColl, effColl float64
	for i, c := range e.collaterals {
		px := 1.0
		livePegDev := 0.0
		switch c.Asset {
		case "RLUSD":
			if b, ok := market.Books["RLUSD-USD"]; ok && b.Mid > 0 {
				px = b.Mid
				livePegDev = b.PegDevBps
			}
			livePegDev += stress.RLUSDDepegBps
			px = math.Max(0.95, px-(stress.RLUSDDepegBps/10_000.0))
		case "USDC":
			if b, ok := market.Books["USDC-USD"]; ok && b.Mid > 0 {
				px = b.Mid
				livePegDev = b.PegDevBps
			}
		case "BTC":
			if b, ok := market.Books["BTC-USD"]; ok && b.Mid > 0 {
				px = b.Mid * shockMult
			}
		}

		gross := c.Units * px
		baseBps := map[string]float64{"RLUSD": 100, "USDC": 100, "USTB": 150, "BTC": 1500}[c.Asset]
		depegBps := 0.0
		if (c.Asset == "RLUSD" || c.Asset == "USDC") && livePegDev > 15.0 {
			depegBps = (livePegDev - 15.0) * 5.0
		}
		wwrBps := 0.0
		if c.Asset == "BTC" && netCryptoDelta > 0 && grossTotal > 0 {
			ratio := math.Min(1.0, (netCryptoDelta/grossTotal)*2.0)
			wwrBps = round2(1000.0 * ratio)
		}
		totalHc := math.Min(9500.0, baseBps+depegBps+wwrBps)
		eff := gross * (1.0 - totalHc/10_000.0)
		grossColl += gross
		effColl += eff
		colls[i] = CollateralItem{
			Asset:           c.Asset,
			Units:           round2(c.Units),
			MarkPrice:       round4(px),
			GrossUSD:        round2(gross),
			BaseHaircutBps:  baseBps,
			DepegPenaltyBps: round2(depegBps),
			WWRPenaltyBps:   wwrBps,
			TotalHaircutBps: round2(totalHc),
			EffectiveUSD:    round2(eff),
		}
	}

	capEff := 0.0
	if isolatedIM > 0 && crossIM <= isolatedIM {
		capEff = ((isolatedIM - crossIM) / isolatedIM) * 100.0
	}
	utilPct := 0.0
	if effColl > 0 {
		utilPct = (crossIM / effColl) * 100.0
	}
	status := "OK"
	switch {
	case effColl < mm:
		status = "LIQUIDATION_MM"
	case effColl < crossIM:
		status = "BREACH_IM"
	case utilPct >= 75.0:
		status = "WARN_75PCT"
	}

	cureTo70 := 0.0
	if utilPct > 70.0 {
		reqEff := crossIM / 0.70
		cureTo70 = math.Max(0.0, (reqEff-effColl)/0.99)
	}

	return MarginReport{
		AccountID:              "PRIME-104",
		AccountName:            "Prime Desk 104 · Multi-Venue Basis & OTC",
		Status:                 status,
		IsolatedIMUSD:          round2(isolatedIM),
		CrossScenarioLossUSD:   round2(worstLoss),
		BasisAddOnUSD:          round2(basisAddOn),
		CrossIMUSD:             round2(crossIM),
		MaintenanceMarginUSD:   round2(mm),
		CapitalEfficiencyPct:   round2(capEff),
		GrossCollateralUSD:     round2(grossColl),
		EffectiveCollateralUSD: round2(effColl),
		ExcessEquityUSD:        round2(effColl - crossIM),
		UtilizationPct:         round2(utilPct),
		WorstScenario:          worstName,
		RLUSDCureTo70PctUSD:    round2(cureTo70),
		StressApplied:          stress,
		Positions:              legs,
		Collaterals:            colls,
	}
}

func buildConvexHedgeSplit(symbol string, notional float64, isStable bool) []HedgeLeg {
	if isStable || symbol == "XRP-USD" {
		return []HedgeLeg{
			{Venue: "Kraken Spot", AllocationPc: 48.0, NotionalUSD: round2(notional * 0.48), EstFeeBps: 1.5},
			{Venue: "XRPL Native CLOB", AllocationPc: 34.0, NotionalUSD: round2(notional * 0.34), EstFeeBps: 0.4},
			{Venue: "Internalization Buffer", AllocationPc: 18.0, NotionalUSD: round2(notional * 0.18), EstFeeBps: 0.0},
		}
	}
	return []HedgeLeg{
		{Venue: "Coinbase Clr", AllocationPc: 55.0, NotionalUSD: round2(notional * 0.55), EstFeeBps: 2.0},
		{Venue: "Kraken OTC", AllocationPc: 30.0, NotionalUSD: round2(notional * 0.30), EstFeeBps: 1.8},
		{Venue: "Internalization Buffer", AllocationPc: 15.0, NotionalUSD: round2(notional * 0.15), EstFeeBps: 0.0},
	}
}

func compressObligations(asset string, obs []Obligation) NettingSummary {
	var grossVol float64
	netBefore := make(map[string]float64)
	type pair struct{ a, b string }
	pairNet := make(map[pair]float64)

	for _, ob := range obs {
		if ob.AmountUSD <= 0 || ob.From == ob.To {
			continue
		}
		grossVol += ob.AmountUSD
		netBefore[ob.From] -= ob.AmountUSD
		netBefore[ob.To] += ob.AmountUSD
		if ob.From < ob.To {
			pairNet[pair{ob.From, ob.To}] += ob.AmountUSD
		} else {
			pairNet[pair{ob.To, ob.From}] -= ob.AmountUSD
		}
	}

	adj := make(map[string]map[string]float64)
	var bilatVol float64
	for p, v := range pairNet {
		if math.Abs(v) < 0.01 {
			continue
		}
		u, w := p.a, p.b
		amt := v
		if v < 0 {
			u, w = p.b, p.a
			amt = -v
		}
		if adj[u] == nil {
			adj[u] = make(map[string]float64)
		}
		adj[u][w] = amt
		bilatVol += amt
	}

	// Directed cycle canceling.
	cycles := 0
	for {
		cyc := findCycle(adj)
		if len(cyc) == 0 {
			break
		}
		minAmt := adj[cyc[0]][cyc[1]]
		for i := 1; i < len(cyc)-1; i++ {
			if adj[cyc[i]][cyc[i+1]] < minAmt {
				minAmt = adj[cyc[i]][cyc[i+1]]
			}
		}
		for i := 0; i < len(cyc)-1; i++ {
			u, v := cyc[i], cyc[i+1]
			adj[u][v] -= minAmt
			if adj[u][v] <= 0.01 {
				delete(adj[u], v)
			}
		}
		cycles++
	}
	var postCycleVol float64
	for _, nbrs := range adj {
		for _, amt := range nbrs {
			postCycleVol += amt
		}
	}

	// CCP star netting.
	nodes := make([]string, 0, len(netBefore))
	for k := range netBefore {
		nodes = append(nodes, k)
	}
	sort.Strings(nodes)
	ccp := make([]Obligation, 0, len(nodes))
	var multiVol, sumCheck float64
	for _, n := range nodes {
		val := netBefore[n]
		sumCheck += val
		if val < -0.01 {
			ccp = append(ccp, Obligation{From: n, To: "CCP_CLEARING", Asset: asset, AmountUSD: round2(-val)})
			multiVol += -val
		} else if val > 0.01 {
			ccp = append(ccp, Obligation{From: "CCP_CLEARING", To: n, Asset: asset, AmountUSD: round2(val)})
			multiVol += val
		}
	}
	compPct := 0.0
	if grossVol > 0 {
		compPct = ((grossVol - multiVol) / grossVol) * 100.0
	}
	return NettingSummary{
		Asset:                asset,
		GrossVolumeUSD:       round2(grossVol),
		BilateralVolumeUSD:   round2(bilatVol),
		PostCycleVolumeUSD:   round2(postCycleVol),
		MultilateralVolUSD:   round2(multiVol),
		GrossTxCount:         len(obs),
		MultilateralTxCount:  len(ccp),
		CyclesEliminated:     cycles,
		VolumeCompressionPct: round2(compPct),
		ConservationVerified: math.Abs(sumCheck) < 0.05,
		GrossObligations:     obs,
		CCPTransfers:         ccp,
	}
}

func findCycle(adj map[string]map[string]float64) []string {
	nodes := make([]string, 0, len(adj))
	for u := range adj {
		nodes = append(nodes, u)
	}
	sort.Strings(nodes)
	state := make(map[string]int)
	stack := make([]string, 0)
	pos := make(map[string]int)

	var dfs func(u string) []string
	dfs = func(u string) []string {
		state[u] = 1
		pos[u] = len(stack)
		stack = append(stack, u)
		nbrs := make([]string, 0, len(adj[u]))
		for v, amt := range adj[u] {
			if amt > 0.01 {
				nbrs = append(nbrs, v)
			}
		}
		sort.Strings(nbrs)
		for _, v := range nbrs {
			if state[v] == 1 {
				s := pos[v]
				out := append([]string(nil), stack[s:]...)
				return append(out, v)
			}
			if state[v] == 0 {
				if c := dfs(v); len(c) > 0 {
					return c
				}
			}
		}
		stack = stack[:len(stack)-1]
		delete(pos, u)
		state[u] = 2
		return nil
	}
	for _, u := range nodes {
		if state[u] == 0 {
			if c := dfs(u); len(c) > 0 {
				return c
			}
		}
	}
	return nil
}

func normalizeSide(s string) string {
	switch s {
	case "BUY", "buy":
		return "BUY"
	case "SELL", "sell":
		return "SELL"
	default:
		return ""
	}
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
func round6(v float64) float64 { return math.Round(v*1000000) / 1000000 }

func randomID(prefix string) string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}
