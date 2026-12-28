# Live Institutional Trading, OTC RFQ & Prime Risk Terminal (`v1.0.0`)

[![CI](https://github.com/shawnwang-cfa/live-prime-risk-terminal/actions/workflows/ci.yml/badge.svg)](https://github.com/shawnwang-cfa/live-prime-risk-terminal/actions/workflows/ci.yml)
[![Go 1.24](https://img.shields.io/badge/Go-1.24-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Release](https://img.shields.io/github/v/release/shawnwang-cfa/live-prime-risk-terminal)](https://github.com/shawnwang-cfa/live-prime-risk-terminal/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](./LICENSE)

A **zero-dependency Go `1.24` institutional trading, OTC RFQ, cross-margin, and multilateral settlement netting terminal** streaming **real-time public exchange L2 orderbooks and validated XRPL Mainnet state** into an embedded single-binary web console (`embed.FS` + SSE) with zero API keys required.

![Live Institutional Trading, OTC RFQ & Cross-Margin Console](./docs/screenshots/live-desk-overview.png)

![3-Stage Multilateral Settlement Netting & CCP Star Compression](./docs/screenshots/multilateral-netting-view.png)

---

## Quickstart (`< 5 Seconds`, Zero API Keys)

```bash
# Option A: Single-command Docker stack
docker compose up --build
# -> Open http://localhost:8090

# Option B: Direct Go 1.24 binary
make run
# -> Open http://localhost:8090
```

If outbound internet access is restricted (e.g., air-gapped CI sandboxes), the aggregator automatically degrades to `DETERMINISTIC_REPLAY` mode with zero crashes.

---

## Live Market & On-Chain Telemetry Sources

On startup and every `2.5s` poll cycle, [`internal/feeds/aggregator.go`](./internal/feeds/aggregator.go) concurrently queries three unauthenticated production market venues under bounded context deadlines:

| Live Venue | Endpoint / Method | Live Instruments & Telemetry |
| :--- | :--- | :--- |
| **Coinbase Exchange** | `GET /products/{id}/book?level=2` | Real-time L2 depth ladders, spread, and 5-level sweep liquidity for `BTC-USD`, `ETH-USD`, `XRP-USD` |
| **Kraken Spot** | `GET /0/public/Depth?pair={RLUSDUSD,USDCUSD}` | Live fiat-backed stablecoin orderbooks (`RLUSD-USD`, `USDC-USD`) and sub-basis-point peg deviation (`peg_dev_bps`) |
| **XRPL Mainnet** | `POST https://s1.ripple.com:51234` (`server_info`, `gateway_balances`, `book_offers`) | Validated Mainnet ledger index, live `RLUSD` issuer obligations (`rMxCKbEDwqr76QuheSUMdEGf4B9xJ8m5De`, 40-hex currency `524C555344...`), and native DEX CLOB `RLUSD/XRP` offers |

---

## End-to-End Closed-Loop Architecture

```mermaid
flowchart LR
    subgraph LiveFeeds["Live Zero-Key Public Venues"]
        CB["Coinbase Exchange\nL2 Orderbooks"]
        KR["Kraken Spot\nRLUSD/USD & USDC/USD L2"]
        XRPL["XRPL Mainnet JSON-RPC\nValidated Ledger + RLUSD CLOB"]
    end

    subgraph GoCore["Go 1.24 Single-Binary Engine (cmd/terminal)"]
        AGG["Concurrent Feed Aggregator\n(internal/feeds · 78.6% cov)"]
        DESK["Unified Desk Engine\n(internal/desk · 90.0% cov)\n• Avellaneda-Stoikov + Ed25519 RFQ\n• Convex 3-Venue SOR Split\n• 9-Point Cross-Margin + Euler IM + WWR\n• 3-Stage Graph CCP Netting"]
        HUB["Non-Blocking SSE Hub\n(internal/stream · 91.7% cov)"]
        API["REST + Prometheus + embed.FS\n(internal/api · 74.1% cov)"]
    end

    subgraph UI["Embedded Graphite Workbench (web/)"]
        VIEW1["Trading & Cross-Margin Desk\n(?tab=desk)"]
        VIEW2["Multilateral Netting SVG View\n(?tab=netting)"]
    end

    CB & KR & XRPL --> AGG
    AGG --> DESK
    DESK --> HUB & API
    HUB == "SSE /v1/stream (2.5s + fills)" ==> VIEW1 & VIEW2
    VIEW1 -- "POST /v1/rfq/{quote,execute}\nPOST /v1/risk/{stress,cure}" --> API
```

### Closed-Loop Institutional Invariants

1. **Cryptographically Signed OTC RFQ & Convex Smart Order Routing ([`internal/desk/engine.go`](./internal/desk/engine.go))**:
   - Computes consolidated orderbook imbalance toxicity (VPIN proxy) and Avellaneda-Stoikov inventory reservation price skew against the desk's live net exposure.
   - Generates a canonical `crypto/ed25519` firm quote (`15s` TTL) alongside a 3-venue convex hedge split across Coinbase Clearing, Kraken OTC/Spot, XRPL Native CLOB, and desk internalization buffer.
   - Executing a firm quote immediately mutates desk inventory, triggers cross-margin re-evaluation, appends settlement obligations to the clearing graph, and fans out the updated `TerminalSnapshot` to all connected SSE clients.
2. **9-Point Portfolio Cross-Margin, Euler Risk Attribution & Dynamic WWR**:
   - Evaluates hedged spot + perpetual basis portfolios (`BTC-SPOT` vs `BTC-PERP`, `ETH-PERP`, `XRP-PERP`) across a 9-scenario correlated stress grid (`65.9%` capital efficiency vs isolated leg margining).
   - Computes finite-difference **Euler Initial Margin attribution** so leg contributions sum cleanly to portfolio `CrossIM` (showing negative marginal IM on offsetting basis hedges).
   - Applies dynamic **Wrong-Way Risk (WWR)** haircuts on correlated `BTC` collateral and live stablecoin peg-deviation penalties on `RLUSD` / `USDC`, with one-click `RLUSD` margin cure sizing back to `70.0%` target utilization.
3. **3-Stage Graph Multilateral Settlement Netting**:
   - Compresses multi-venue `RLUSD` settlement obligations through **(i)** bilateral edge folding, **(ii)** DFS directed cycle elimination, and **(iii)** Central Counterparty (`CCP_CLEARING`) star netting (`84.9%` gross-to-net volume compression) with strict zero-sum node balance conservation verification.

---

## Measured Performance (`BENCHMARKS.md`)

Measured on `Intel(R) Xeon(R) CPU @ 2.30GHz` (`linux/amd64`, Go `1.24`, zero mocks — full 9-point cross-margin + Euler attribution + 3-stage graph netting + `$1M` Ed25519-signed RFQ quote per iteration):

| Benchmark | Latency (`ns/op`) | Throughput | Allocations |
| :--- | :--- | :--- | :--- |
| `BenchmarkTerminalSnapshotAndRFQQuote-4` | **`67,184 ns/op` (`67.18 µs/op`)** | **`~14,884 cycles/sec`** | `4,617 B/op` (`58 allocs/op`) |

See [`BENCHMARKS.md`](./BENCHMARKS.md) for reproduction details.

---

## HTTP, SSE & Observability Endpoints

| Method & Route | Description |
| :--- | :--- |
| `GET /` | Embedded zero-build `Console (graphite)` web workbench (`?tab=desk` and `?tab=netting`) |
| `GET /healthz` | Feed mode (`LIVE_MAINNET` / `DETERMINISTIC_REPLAY`), active sources, and validated XRPL ledger index |
| `GET /metrics` | Prometheus metrics (`terminal_sse_clients`, `terminal_rfq_quotes_total`, `terminal_margin_utilization_pct`, `terminal_netting_compression_pct`) |
| `GET /v1/snapshot` | Unified JSON snapshot (`market`, `margin`, `netting`, `blotter`) |
| `GET /v1/stream` | Non-blocking Server-Sent Events (`event: snapshot`) live stream |
| `POST /v1/rfq/quote` | Price & Ed25519-sign a firm block quote (`{"symbol":"BTC-USD","side":"BUY","notional_usd":1000000}`) |
| `POST /v1/rfq/execute` | Execute an unexpired firm quote (`{"quote_id":"rfq_..."}`), updating inventory, margin, and CCP netting live |
| `POST /v1/risk/stress` | Apply interactive macro price shock (`-25%..+15%`) and simulated `RLUSD` peg stress (`0..120 bps`) |
| `POST /v1/risk/cure` | Post `RLUSD` collateral cure (`{"amount_usd":250000}`) and recompute utilization |

---

## Architecture Decision Records & Verification

- [`ADR-001`](./docs/adr/001-live-multivenue-aggregation-and-sse.md): Zero-Key Multi-Venue Live Feed Aggregation & Graceful Replay Fallback
- [`ADR-002`](./docs/adr/002-unified-rfq-margin-and-netting-loop.md): Closed-Loop Ed25519 RFQ Execution, 9-Point Cross-Margin & 3-Stage CCP Netting
- [`ADR-003`](./docs/adr/003-zero-build-embedded-console-workbench.md): Zero-Build Embedded `embed.FS` Console Workbench

```bash
# Run race-enabled test suite across all packages
make test

# Regenerate @2x retina live mainnet screenshots via Playwright + headless Chrome
python3 scripts/capture_screenshots.py
```

---

*Clean-Room Notice: Built strictly from public exchange REST/JSON-RPC specifications (`Coinbase Exchange`, `Kraken Spot`, `XRPL Mainnet`) and synthetic institutional desk portfolios. Zero proprietary employer code, credentials, or private counterparty data.*
