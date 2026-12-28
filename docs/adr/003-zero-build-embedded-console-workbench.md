# ADR-003: Zero-Build Embedded `embed.FS` Console Workbench

## Context
Institutional risk and trading terminals used by prime brokerage desks require deterministic single-artifact deployment without fragile Node.js bundler toolchains, runtime CDN JS dependencies, or separate reverse-proxy static hosting tiers.

## Decision
1. **Single Static Binary via Go `embed.FS`**: Compile `index.html`, `app.js`, and OKLCH token stylesheets directly into `/usr/local/bin/terminal` via `web.FileSystem()`.
2. **Graphite Hairline Instrument Surface**: Implement a high-density, zero-shadow OKLCH graphite interface (`Host Grotesk` for controls and labels; `Atkinson Hyperlegible Mono` with `tabular-nums slashed-zero` strictly for measured telemetry, prices, spreads, Ed25519 signatures, and risk figures).
3. **URL-Addressed Views & Direct SSE Hydration**: Synchronize active desk/netting views and selected instrument pairs to URL query parameters (`?tab=desk&symbol=BTC-USD`) while hydrating live snapshots over `EventSource('/v1/stream')`.

## Consequences
- `docker compose up` or `go run ./cmd/terminal` starts the entire live multi-venue market aggregator, Ed25519 RFQ engine, 9-point cross-margin calculator, 3-stage CCP netter, Prometheus `/metrics`, and interactive browser workbench in under 2 seconds with zero external dependencies.
