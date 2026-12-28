# Performance & Throughput Benchmarks

Benchmarks executed on `linux/amd64` (`Intel(R) Xeon(R) CPU @ 2.30GHz`, Go `1.24`, `-race` verified separately):

```text
goos: linux
goarch: amd64
pkg: github.com/shawnwang-cfa/live-prime-risk-terminal/internal/desk
cpu: Intel(R) Xeon(R) CPU @ 2.30GHz
BenchmarkTerminalSnapshotAndRFQQuote-4     17811     67184 ns/op     4617 B/op      58 allocs/op
```

## Workload Profile (`BenchmarkTerminalSnapshotAndRFQQuote`)

Each single benchmark iteration performs the complete hot-path computation loop with zero mocks:

1. **9-Point Portfolio Cross-Margin & Euler Risk Attribution**: Evaluates spot + perpetual basis positions across 9 correlated price/volatility stress grid scenarios, computes numerical finite-difference Euler Initial Margin leg contributions, applies dynamic Wrong-Way Risk (WWR) and stablecoin peg-deviation haircuts on `RLUSD` / `USDC` / `BTC` collateral, and solves exact `RLUSD` cure notional to restore utilization to `70.0%`.
2. **3-Stage Graph Multilateral Settlement Netting**: Executes bilateral edge folding, DFS directed cycle elimination, and central clearinghouse (CCP) star compression with strict zero-sum node balance conservation verification.
3. **Avellaneda-Stoikov RFQ Pricing, Convex SOR Split & Ed25519 Signing**: Prices a `$1,000,000` institutional `BTC-USD` block quote incorporating live L2 micro-price VPIN toxicity and inventory skew, computes a 3-venue convex liquidity split, and signs the canonical quote payload with `crypto/ed25519`.

| Metric | Measured Value | Production Target |
| :--- | :--- | :--- |
| Full Snapshot + Ed25519 Firm Quote Latency | **`67.18 µs/op`** (`67,184 ns/op`) | `< 1,000 µs` (`1 ms`) |
| Single-Core Sustained Throughput | **`~14,884 cycles/sec`** | `> 1,000 cycles/sec` |
| Heap Allocation Footprint | **`4,617 B/op`** (`58 allocs/op`) | `< 16 KB/op` |

## Reproduce Locally

```bash
go test -bench=. -benchmem ./internal/desk/...
go test -race -cover ./...
```
