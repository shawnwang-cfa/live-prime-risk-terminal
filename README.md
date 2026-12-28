# live-prime-risk-terminal

[![CI](https://github.com/shawnwang-cfa/live-prime-risk-terminal/actions/workflows/ci.yml/badge.svg)](https://github.com/shawnwang-cfa/live-prime-risk-terminal/actions/workflows/ci.yml)
![Go 1.24](https://img.shields.io/badge/Go-1.24-00ADD8?logo=go&logoColor=white)
![Release](https://img.shields.io/badge/version-v0.1.0-blue)

A **live institutional crypto Prime Risk, OTC RFQ & Multilateral Netting terminal** streaming real-time **Coinbase Exchange L2**, **Kraken (`RLUSD/USD`, `USDC/USD`)**, and **XRPL Mainnet (`RLUSD` CLOB & obligations)** feeds into a unified trading & risk workbench.

## Milestones

- [x] **Phase 1 (`v0.1.0`)**: Live zero-key multi-venue aggregator (`Coinbase`, `Kraken`, `XRPL Mainnet`) with deterministic replay fallback, SSE streaming hub, and [`ADR-001`](docs/adr/001-live-multivenue-aggregation-and-sse.md).
- [ ] **Phase 2 (`v0.2.0`)**: Avellaneda-Stoikov Ed25519 RFQ quoter + convex hedge splitter, 9-point Cross-Margin/WWR stress engine, and 3-stage Multilateral Netting API.
- [ ] **Phase 3 (`v0.3.0`)**: Institutional `Console (graphite)` Vanilla CSS + ES-Module real-time workbench UI & `docker compose up`.
- [ ] **Phase 4 (`v1.0.0`)**: Live mainnet retina screenshots, end-to-end UI/API smoke suite, and `v1.0.0` release.
