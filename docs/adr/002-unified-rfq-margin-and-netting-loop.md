# ADR-002: Unified Closed-Loop RFQ, Cross-Margin & Multilateral Netting State

- **Status**: Accepted (`v0.2.0`)
- **Date**: 2026-12-28
- **Deciders**: Shawn Wang

## Context

Most portfolio dashboards display static charts disconnected from execution state. On an institutional OTC & Prime Brokerage desk, executing a `$1M` RFQ fill simultaneously alters: (1) desk inventory skew for subsequent quotes, (2) cross-margined portfolio Initial Margin and Wrong-Way Risk (WWR) collateral haircuts, and (3) multi-venue bilateral/multilateral settlement obligations.

## Decision

Couple all three engines inside `internal/desk.Engine` behind a single atomic mutex and live `feeds.MarketBundle`:

1. **Ed25519 Firm RFQ Quoter**: Computes half-spread from live L2 depth + orderbook-imbalance toxicity + Avellaneda-Stoikov inventory skew, signs a `15s`-TTL firm quote with Ed25519, and outputs a 3-leg convex hedge split across `Coinbase`, `Kraken`, `XRPL Native CLOB`, and the desk's internalization buffer.
2. **Closed-Loop Fill Execution**: `ExecuteRFQ` verifies the Ed25519 signature, books the internalized residual delta into the desk's cross-margined positions, and appends the external hedge leg into the multilateral netting graph.
3. **Exact Euler IM Attribution & Instant `RLUSD` Cure**: Decomposes portfolio `CrossIM` across legs so `∑ EulerIM == CrossIM` and computes exact `RLUSD` top-up needed to restore `70%` utilization under interactive price/depeg stress shocks.

## Consequences

- **Positive**: Every click in the browser workbench triggers real cryptographic verification, margin recalculation, and graph cycle elimination in microseconds.
- **Trade-off**: State is held in-memory per process instance for zero-setup demos (`docker compose up`).
