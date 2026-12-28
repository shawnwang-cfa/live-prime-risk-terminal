package desk

import (
	"math"
	"testing"

	"github.com/shawnwang-cfa/live-prime-risk-terminal/internal/feeds"
)

func TestRFQQuoteExecuteMarginStressAndNetting(t *testing.T) {
	eng, err := NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	mkt := feeds.DeterministicFallbackBundle()

	snap := eng.Snapshot(mkt)
	if !snap.Netting.ConservationVerified || snap.Netting.VolumeCompressionPct < 40.0 {
		t.Fatalf("unexpected netting summary: %+v", snap.Netting)
	}
	// Verify Euler IM sums to CrossIM.
	var eulerSum float64
	for _, leg := range snap.Margin.Positions {
		eulerSum += leg.EulerIMUSD
	}
	if math.Abs(eulerSum-snap.Margin.CrossIMUSD) > 1.0 {
		t.Fatalf("euler attribution mismatch: sum=%.2f crossIM=%.2f", eulerSum, snap.Margin.CrossIMUSD)
	}

	// Quote & execute $1M RLUSD-USD RFQ.
	q, err := eng.QuoteRFQ(mkt, "RLUSD-USD", "BUY", 1_000_000)
	if err != nil || q.SignatureHex == "" || len(q.HedgeSplit) != 3 {
		t.Fatalf("unexpected quote: %+v err=%v", q, err)
	}
	fill, _, err := eng.ExecuteRFQ(q.QuoteID, mkt)
	if err != nil || fill.QuoteID != q.QuoteID {
		t.Fatalf("execute rfq failed: %+v err=%v", fill, err)
	}

	// Apply -25% crash + 60 bps RLUSD depeg stress and verify utilization rises, then cure with RLUSD.
	stressed := eng.SetStress(StressConfig{CryptoShockPct: -25.0, RLUSDDepegBps: 60.0}, mkt)
	if stressed.Collaterals[0].DepegPenaltyBps <= 0 {
		t.Fatalf("expected positive depeg surcharge under 60 bps shock: %+v", stressed.Collaterals[0])
	}
	cured, err := eng.ApplyRLUSDCure(500_000, mkt)
	if err != nil || cured.EffectiveCollateralUSD <= stressed.EffectiveCollateralUSD {
		t.Fatalf("expected cure to increase effective collateral: before=%.2f after=%.2f err=%v", stressed.EffectiveCollateralUSD, cured.EffectiveCollateralUSD, err)
	}
}

func BenchmarkTerminalSnapshotAndRFQQuote(b *testing.B) {
	eng, _ := NewEngine()
	mkt := feeds.DeterministicFallbackBundle()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = eng.Snapshot(mkt)
		if _, err := eng.QuoteRFQ(mkt, "BTC-USD", "BUY", 1_000_000); err != nil {
			b.Fatal(err)
		}
	}
}
