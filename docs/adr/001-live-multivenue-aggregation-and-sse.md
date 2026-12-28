# ADR-001: Zero-Key Live Multi-Venue Polling with Non-Blocking SSE Fan-Out

- **Status**: Accepted (`v0.1.0`)
- **Date**: 2026-12-28
- **Deciders**: Shawn Wang

## Context

An institutional trading and prime-risk workbench must ingest real-time L2 depth across centralized exchanges (`Coinbase`, `Kraken` for `RLUSD/USD` and `USDC/USD`) and Layer-1 native orderbooks (`XRPL Mainnet` `book_offers` & `RLUSD` issuer `gateway_balances`) without requiring reviewers or CI runners to provision paid API keys, while remaining 100% deterministic inside air-gapped CI sandboxes.

## Decision

1. **Concurrent Upstream Aggregator with Deterministic Replay Fallback (`internal/feeds`)**:
   - Fan out concurrent bounded-timeout (`4.5s`) HTTP/JSON-RPC requests to Coinbase Exchange L2, Kraken Spot Depth, and XRPL Mainnet (`s1.ripple.com:51234`).
   - Tag every snapshot explicitly with `mode: "LIVE_MAINNET"` when live venues respond, or degrade gracefully to `"DETERMINISTIC_REPLAY"` when offline.
2. **Non-Blocking SSE Push Hub (`internal/stream`)**:
   - Broadcast unified snapshots over Server-Sent Events (`GET /v1/stream`) using buffered per-client channels with drop-on-backpressure semantics so a slow browser tab never stalls market ingestion.

## Consequences

- **Positive**: `docker compose up` or `go run ./cmd/terminal` immediately streams real mainnet prices and XRPL ledger states with zero secrets or `.env` setup.
- **Trade-off**: HTTP L2 polling every `2.5s` trades sub-10ms WebSocket tick granularity for rock-solid zero-dependency portability across corporate firewalls and containers.
