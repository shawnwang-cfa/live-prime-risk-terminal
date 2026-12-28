(() => {
  "use strict";

  const state = {
    tab: "desk",
    symbol: "BTC-USD",
    side: "BUY",
    notionalUSD: 1000000,
    snapshot: null,
    activeQuote: null,
    sse: null,
    initialQuoteFetched: false,
  };

  const el = (id) => document.getElementById(id);

  function fmtUSD(v, decimals = 0) {
    if (!Number.isFinite(v)) return "$0";
    const sign = v < 0 ? "-" : "";
    return (
      sign +
      "$" +
      Math.abs(v).toLocaleString("en-US", {
        minimumFractionDigits: decimals,
        maximumFractionDigits: decimals,
      })
    );
  }

  function fmtPx(symbol, px) {
    if (!Number.isFinite(px)) return "$0.00";
    if (symbol === "RLUSD-USD" || symbol === "USDC-USD" || symbol === "XRP-USD") {
      return "$" + px.toLocaleString("en-US", { minimumFractionDigits: 4, maximumFractionDigits: 4 });
    }
    return "$" + px.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  }

  function fmtQty(symbol, sz) {
    if (!Number.isFinite(sz)) return "0";
    if (symbol === "BTC-USD" || symbol === "ETH-USD") {
      return sz.toLocaleString("en-US", { minimumFractionDigits: 4, maximumFractionDigits: 4 });
    }
    return sz.toLocaleString("en-US", { minimumFractionDigits: 1, maximumFractionDigits: 1 });
  }

  function readURLState() {
    const params = new URLSearchParams(window.location.search);
    const tab = params.get("tab");
    if (tab === "netting" || tab === "desk") {
      state.tab = tab;
    }
    const sym = params.get("symbol");
    if (sym && ["BTC-USD", "ETH-USD", "XRP-USD", "RLUSD-USD", "USDC-USD"].includes(sym)) {
      state.symbol = sym;
    }
  }

  function syncURLState() {
    const url = new URL(window.location.href);
    url.searchParams.set("tab", state.tab);
    url.searchParams.set("symbol", state.symbol);
    window.history.replaceState({}, "", url.toString());
  }

  function applyTabUI() {
    const isDesk = state.tab === "desk";
    el("tab-btn-desk").setAttribute("aria-selected", String(isDesk));
    el("tab-btn-netting").setAttribute("aria-selected", String(!isDesk));
    el("pane-desk").hidden = !isDesk;
    el("pane-netting").hidden = isDesk;
  }

  function renderTelemetry(snap) {
    const mkt = snap.market;
    const margin = snap.margin;

    const modeChip = el("feed-mode-chip");
    if (mkt.mode === "LIVE_MAINNET") {
      modeChip.textContent = `Live mainnet (${(mkt.active_sources || []).length} feeds)`;
      modeChip.className = "chip chip--cool";
    } else {
      modeChip.textContent = "Deterministic replay";
      modeChip.className = "chip chip--amber";
    }

    if (mkt.xrpl && mkt.xrpl.ledger_index) {
      el("tel-xrpl-ledger").textContent = mkt.xrpl.ledger_index.toLocaleString("en-US");
      el("xrpl-supply-val").textContent =
        Math.round(mkt.xrpl.rlusd_supply_xrpl || 0).toLocaleString("en-US") + " RLUSD";
      el("xrpl-clob-val").textContent = `${(mkt.xrpl.best_rlusd_per_xrp || 0).toFixed(4)} RLUSD (${mkt.xrpl.clob_offer_count || 0} offers)`;
    }

    const rlusd = mkt.books && mkt.books["RLUSD-USD"];
    if (rlusd) {
      const dev = rlusd.peg_dev_bps || 0;
      const sign = dev >= 0 ? "+" : "";
      el("tel-rlusd-mid").textContent = `${fmtPx("RLUSD-USD", rlusd.mid)} (${sign}${dev.toFixed(1)} bps)`;
    }
    const usdc = mkt.books && mkt.books["USDC-USD"];
    if (usdc) {
      const dev = usdc.peg_dev_bps || 0;
      const sign = dev >= 0 ? "+" : "";
      el("tel-usdc-mid").textContent = `${fmtPx("USDC-USD", usdc.mid)} (${sign}${dev.toFixed(1)} bps)`;
    }

    const utilEl = el("tel-margin-util");
    utilEl.textContent = `${margin.utilization_pct.toFixed(1)}%`;
    utilEl.className =
      "telemetry-val " +
      (margin.status === "OK"
        ? "telemetry-val--ok"
        : margin.status === "WARN_75PCT"
          ? "telemetry-val--warn"
          : "telemetry-val--bad");
  }

  function renderOrderbook(snap) {
    const books = (snap.market && snap.market.books) || {};
    const book = books[state.symbol];
    if (!book) return;

    document.querySelectorAll("#symbol-picker .picker-chip").forEach((btn) => {
      btn.classList.toggle("is-active", btn.dataset.symbol === state.symbol);
    });
    el("rfq-symbol-badge").textContent = state.symbol;
    el("book-venues-sub").textContent = (book.venues || []).join(", ");
    el("book-spread-chip").textContent = `${(book.spread_bps || 0).toFixed(2)} bps spread`;
    el("book-best-bid").textContent = fmtPx(state.symbol, book.best_bid);
    el("book-best-ask").textContent = fmtPx(state.symbol, book.best_ask);
    el("book-depth").textContent = fmtUSD(book.depth_usd_5lvl || 0);
    el("book-mid-reading").textContent = fmtPx(state.symbol, book.mid);

    const asks = (book.asks || []).slice(0, 5).reverse();
    const bids = (book.bids || []).slice(0, 5);
    const maxNotional = Math.max(
      1,
      ...asks.map((l) => l.notional_usd || 0),
      ...bids.map((l) => l.notional_usd || 0)
    );

    el("ladder-asks").innerHTML = asks
      .map((lvl) => {
        const pct = Math.min(100, ((lvl.notional_usd || 0) / maxNotional) * 100);
        return `<div class="ladder-row">
          <div class="ladder-bar ladder-bar--ask" style="width:${pct.toFixed(1)}%"></div>
          <span class="px-ask">${fmtPx(state.symbol, lvl.price)}</span>
          <span class="num-right">${fmtQty(state.symbol, lvl.size)}</span>
          <span class="num-right">${fmtUSD(lvl.notional_usd)}</span>
          <span class="venue-tag">${escapeHTML(lvl.venue)}</span>
        </div>`;
      })
      .join("");

    el("ladder-bids").innerHTML = bids
      .map((lvl) => {
        const pct = Math.min(100, ((lvl.notional_usd || 0) / maxNotional) * 100);
        return `<div class="ladder-row">
          <div class="ladder-bar ladder-bar--bid" style="width:${pct.toFixed(1)}%"></div>
          <span class="px-bid">${fmtPx(state.symbol, lvl.price)}</span>
          <span class="num-right">${fmtQty(state.symbol, lvl.size)}</span>
          <span class="num-right">${fmtUSD(lvl.notional_usd)}</span>
          <span class="venue-tag">${escapeHTML(lvl.venue)}</span>
        </div>`;
      })
      .join("");
  }

  function renderQuote() {
    const q = state.activeQuote;
    const execBtn = el("btn-execute-quote");
    if (!q) {
      execBtn.disabled = true;
      return;
    }
    const remMs = q.expires_at_unix_ms - Date.now();
    const expired = remMs <= 0;
    execBtn.disabled = expired;

    el("quote-side-label").textContent = `Firm ${q.side === "BUY" ? "client buy" : "client sell"} quote (${fmtUSD(q.notional_usd)})`;
    el("quote-price-reading").textContent = fmtPx(q.symbol, q.quoted_price);
    el("quote-id-ttl").textContent = expired
      ? `${q.quote_id} (expired)`
      : `${q.quote_id} (${(remMs / 1000).toFixed(1)}s TTL)`;
    el("quote-spread").textContent = `${q.total_spread_bps.toFixed(2)} bps`;
    const skewSign = q.inventory_skew_bps >= 0 ? "+" : "";
    el("quote-skew").textContent = `${skewSign}${q.inventory_skew_bps.toFixed(2)} bps`;
    el("quote-vpin").textContent = `${q.toxicity_vpin_bps.toFixed(2)} bps`;
    el("quote-sig-hex").textContent = `ed25519:${q.signature_hex.slice(0, 36)}... pub:${q.signer_pubkey_hex.slice(0, 16)}`;

    el("sor-hedge-tbody").innerHTML = (q.hedge_split || [])
      .map(
        (h) => `<tr>
          <td>${escapeHTML(h.venue)}</td>
          <td class="num-right measured">${h.allocation_pct.toFixed(1)}%</td>
          <td class="num-right measured">${fmtUSD(h.notional_usd)}</td>
          <td class="num-right measured">${h.est_fee_bps.toFixed(1)} bps</td>
        </tr>`
      )
      .join("");
  }

  function renderBlotter(blotter) {
    const tbody = el("blotter-tbody");
    if (!blotter || blotter.length === 0) {
      tbody.innerHTML = `<tr><td colspan="4" style="color: var(--color-muted);">No block fills executed yet; click Execute &amp; hedge block to clear a signed quote.</td></tr>`;
      return;
    }
    tbody.innerHTML = blotter
      .slice(0, 5)
      .map((f) => {
        const rawTs = String(f.timestamp_utc || "");
        const cleanTime = rawTs.includes("T") && rawTs.includes("-")
          ? rawTs.split("T")[1].replace("Z", "")
          : rawTs.replace(" UTC", "");
        return `<tr>
          <td class="measured">${escapeHTML(cleanTime)}</td>
          <td>${escapeHTML(f.symbol)} <span style="color:${f.side === "BUY" ? "var(--color-ok)" : "var(--color-bad)"}">${escapeHTML(f.side)}</span></td>
          <td class="num-right measured">${fmtUSD(f.notional_usd)}</td>
          <td class="num-right measured">${fmtPx(f.symbol, f.executed_price)}</td>
        </tr>`;
      })
      .join("");
  }

  function renderMargin(margin) {
    el("margin-account-sub").textContent = `${margin.account_name} (${margin.account_id})`;
    const statusChip = el("margin-status-chip");
    const statusMap = {
      OK: { label: "Healthy", cls: "chip chip--ok" },
      WARN_75PCT: { label: "Warning (>75% IM)", cls: "chip chip--amber" },
      BREACH_IM: { label: "IM breach", cls: "chip chip--bad" },
      LIQUIDATION_MM: { label: "Liquidation waterfall", cls: "chip chip--bad" },
    };
    const st = statusMap[margin.status] || statusMap.OK;
    statusChip.textContent = st.label;
    statusChip.className = st.cls;

    el("margin-util-reading").textContent = `${margin.utilization_pct.toFixed(1)}%`;
    el("margin-cap-eff").textContent = `${margin.capital_efficiency_pct.toFixed(1)}% IM saved`;
    el("margin-iso-im").textContent = fmtUSD(margin.isolated_im_usd);
    el("margin-cross-im").textContent = fmtUSD(margin.cross_im_usd);
    el("margin-eff-coll").textContent = fmtUSD(margin.effective_collateral_usd);
    el("worst-scenario-label").textContent = `Worst grid: ${margin.worst_scenario}`;

    const fill = el("margin-meter-fill");
    const ratio = Math.max(0.02, Math.min(1, margin.utilization_pct / 100));
    fill.style.transform = `scaleX(${ratio.toFixed(3)})`;
    fill.className =
      "meter-fill" +
      (margin.status === "OK"
        ? ""
        : margin.status === "WARN_75PCT"
          ? " meter-fill--warn"
          : " meter-fill--bad");

    el("positions-tbody").innerHTML = (margin.positions || [])
      .map(
        (p) => `<tr>
          <td>${escapeHTML(p.instrument_id)}</td>
          <td class="num-right measured" style="color:${p.notional_usd >= 0 ? "var(--color-ok)" : "var(--color-ink)"}">${fmtUSD(p.notional_usd)}</td>
          <td class="num-right measured">${fmtUSD(p.euler_im_usd)}</td>
          <td class="num-right measured">${p.share_of_im_pct.toFixed(1)}%</td>
        </tr>`
      )
      .join("");

    el("collateral-tbody").innerHTML = (margin.collaterals || [])
      .map(
        (c) => `<tr>
          <td>${escapeHTML(c.asset)}</td>
          <td class="num-right measured">${fmtUSD(c.gross_usd)}</td>
          <td class="num-right measured">${(c.total_haircut_bps / 100).toFixed(2)}%</td>
          <td class="num-right measured">${fmtUSD(c.effective_usd)}</td>
        </tr>`
      )
      .join("");

    const needsCure = margin.rlusd_cure_to_70pct_usd > 0;
    const cureAmt = needsCure ? Math.ceil(margin.rlusd_cure_to_70pct_usd / 10000) * 10000 : 250000;
    const cureBtn = el("btn-cure-rlusd");
    cureBtn.dataset.cureUsd = String(cureAmt);
    cureBtn.className = needsCure ? "btn btn--primary" : "btn";
    cureBtn.textContent = needsCure
      ? `Cure breach with ${fmtUSD(cureAmt)} RLUSD`
      : `Post ${fmtUSD(250000)} RLUSD collateral`;
  }

  function renderNetting(net) {
    if (!net) return;
    el("net-compression-reading").textContent = `${net.volume_compression_pct.toFixed(1)}%`;
    el("net-gross-vol").textContent = fmtUSD(net.gross_volume_usd);
    el("net-gross-cnt").textContent = `${net.gross_tx_count} gross obligations`;
    el("net-multi-vol").textContent = fmtUSD(net.multilateral_volume_usd);
    el("net-multi-cnt").textContent = `${net.multilateral_tx_count} CCP star legs`;
    el("net-cycles-cnt").textContent = `${net.cycles_eliminated} cycles`;
    el("net-after-cycle").textContent = `Post-cycle: ${fmtUSD(net.post_cycle_volume_usd)}`;

    const chip = el("netting-conservation-chip");
    chip.textContent = net.conservation_verified
      ? "Zero-sum conservation verified"
      : "Conservation check failed";
    chip.className = net.conservation_verified ? "chip chip--ok" : "chip chip--bad";

    el("ccp-transfers-tbody").innerHTML = (net.ccp_transfers || [])
      .map(
        (t) => `<tr>
          <td>${escapeHTML(t.from)}</td>
          <td>${escapeHTML(t.to)}</td>
          <td class="measured">${escapeHTML(t.asset)}</td>
          <td class="num-right measured" style="color: var(--color-cool);">${fmtUSD(t.amount_usd)}</td>
        </tr>`
      )
      .join("");

    el("gross-obligations-tbody").innerHTML = (net.gross_obligations || [])
      .map(
        (o) => `<tr>
          <td>${escapeHTML(o.from)}</td>
          <td>${escapeHTML(o.to)}</td>
          <td class="num-right measured">${fmtUSD(o.amount_usd)}</td>
        </tr>`
      )
      .join("");

    drawObligationSVG(el("svg-gross-graph"), net.gross_obligations || [], false);
    drawObligationSVG(el("svg-ccp-graph"), net.ccp_transfers || [], true);
  }

  function drawObligationSVG(svgEl, edges, isCCP) {
    const nodesSet = new Set();
    edges.forEach((e) => {
      nodesSet.add(e.from);
      nodesSet.add(e.to);
    });
    const nodes = Array.from(nodesSet);
    if (nodes.length === 0) {
      svgEl.innerHTML = "";
      return;
    }

    const cx = 230;
    const cy = 140;
    const rx = 165;
    const ry = 100;
    const coords = {};

    const ccpIdx = nodes.findIndex((n) => n.includes("CCP"));
    let ringNodes = nodes;
    if (isCCP && ccpIdx >= 0) {
      const ccpName = nodes[ccpIdx];
      coords[ccpName] = { x: cx, y: cy, isHub: true };
      ringNodes = nodes.filter((_, i) => i !== ccpIdx);
    }

    ringNodes.forEach((name, idx) => {
      const angle = -Math.PI / 2 + (2 * Math.PI * idx) / ringNodes.length;
      coords[name] = {
        x: cx + rx * Math.cos(angle),
        y: cy + ry * Math.sin(angle),
        isHub: false,
      };
    });

    const pairGroups = {};
    edges.forEach((e, i) => {
      const key = [e.from, e.to].sort().join("|");
      if (!pairGroups[key]) pairGroups[key] = [];
      pairGroups[key].push(i);
    });

    const markerId = isCCP ? "arrow-ccp" : "arrow-gross";
    const strokeVar = isCCP ? "var(--color-cool)" : "var(--color-accent)";

    let pathsHTML = "";
    let labelsHTML = "";
    edges.forEach((e, idx) => {
      const a = coords[e.from];
      const b = coords[e.to];
      if (!a || !b) return;
      const key = [e.from, e.to].sort().join("|");
      const group = pairGroups[key];
      const rank = group.indexOf(idx);
      const offsetStep = (rank - (group.length - 1) / 2) * 26;

      // Reference canonical axis so parallel edges in opposite directions don't flip normal sign
      const canonA = e.from < e.to ? a : b;
      const canonB = e.from < e.to ? b : a;
      const cdx = canonB.x - canonA.x;
      const cdy = canonB.y - canonA.y;
      const clen = Math.hypot(cdx, cdy) || 1;
      const nx = -cdy / clen;
      const ny = cdx / clen;

      const dx = b.x - a.x;
      const dy = b.y - a.y;
      const len = Math.hypot(dx, dy) || 1;
      const x1 = a.x + (dx / len) * 32;
      const y1 = a.y + (dy / len) * 20;
      const x2 = b.x - (dx / len) * 34;
      const y2 = b.y - (dy / len) * 22;

      const qx = (x1 + x2) / 2 + nx * offsetStep;
      const qy = (y1 + y2) / 2 + ny * offsetStep;
      const lx = 0.25 * x1 + 0.5 * qx + 0.25 * x2;
      const ly = 0.25 * y1 + 0.5 * qy + 0.25 * y2;

      pathsHTML += `
        <path d="M ${x1.toFixed(1)} ${y1.toFixed(1)} Q ${qx.toFixed(1)} ${qy.toFixed(1)} ${x2.toFixed(1)} ${y2.toFixed(1)}"
          fill="none" stroke="${strokeVar}" stroke-width="1.5" marker-end="url(#${markerId})" opacity="0.88" />`;

      const txt = fmtCompactUSD(e.amount_usd);
      labelsHTML += `
        <g transform="translate(${lx.toFixed(1)}, ${ly.toFixed(1)})">
          <rect x="-22" y="-8" width="44" height="15" rx="3" fill="var(--color-paper-3)" stroke="var(--color-rule)" stroke-width="0.8" />
          <text x="0" y="3" text-anchor="middle" fill="var(--color-ink-2)" font-family="var(--font-outlier)" font-size="10">
            ${txt}
          </text>
        </g>`;
    });

    let nodesHTML = "";
    Object.entries(coords).forEach(([name, pt]) => {
      const fill = pt.isHub ? "var(--color-cool-soft)" : "var(--color-paper-2)";
      const stroke = pt.isHub ? "var(--color-cool)" : "var(--color-rule-2)";
      const shortName = name.replace("Exchange", "").replace("Clearing", "").trim();
      nodesHTML += `
        <g transform="translate(${pt.x.toFixed(1)}, ${pt.y.toFixed(1)})">
          <rect x="-46" y="-14" width="92" height="28" rx="6" fill="${fill}" stroke="${stroke}" stroke-width="1.2" />
          <text x="0" y="4" text-anchor="middle" fill="var(--color-ink)" font-family="var(--font-body)" font-size="11" font-weight="500">
            ${escapeHTML(shortName)}
          </text>
        </g>`;
    });

    svgEl.innerHTML = `
      <defs>
        <marker id="${markerId}" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
          <path d="M 0 1 L 10 5 L 0 9 z" fill="${strokeVar}" />
        </marker>
      </defs>
      ${pathsHTML}
      ${nodesHTML}
      ${labelsHTML}
    `;
  }

  function fmtCompactUSD(v) {
    if (v >= 1e6) return "$" + (v / 1e6).toFixed(2) + "M";
    if (v >= 1e3) return "$" + Math.round(v / 1e3) + "K";
    return "$" + Math.round(v);
  }

  function escapeHTML(str) {
    return String(str || "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  function applySnapshot(snap) {
    state.snapshot = snap;
    renderTelemetry(snap);
    renderOrderbook(snap);
    renderMargin(snap.margin);
    renderBlotter(snap.blotter);
    renderNetting(snap.netting);
  }

  async function requestQuote() {
    const btn = el("btn-request-quote");
    btn.disabled = true;
    try {
      const res = await fetch("/v1/rfq/quote", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          symbol: state.symbol,
          side: state.side,
          notional_usd: state.notionalUSD,
        }),
      });
      if (!res.ok) throw new Error(`quote HTTP ${res.status}`);
      state.activeQuote = await res.json();
      renderQuote();
    } catch (err) {
      el("error-banner-text").textContent = `Unable to price RFQ block: ${err.message}`;
      el("error-banner").hidden = false;
    } finally {
      btn.disabled = false;
    }
  }

  async function executeQuote() {
    if (!state.activeQuote) return;
    const btn = el("btn-execute-quote");
    btn.disabled = true;
    try {
      const res = await fetch("/v1/rfq/execute", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ quote_id: state.activeQuote.quote_id }),
      });
      if (!res.ok) throw new Error(`execute HTTP ${res.status}`);
      const payload = await res.json();
      if (payload.snapshot) {
        applySnapshot(payload.snapshot);
      }
      await requestQuote();
    } catch (err) {
      el("error-banner-text").textContent = `Execution rejected: ${err.message}`;
      el("error-banner").hidden = false;
    }
  }

  async function pushStress() {
    const cryptoShock = parseFloat(el("slider-crypto-shock").value) || 0;
    const depegBps = parseFloat(el("slider-depeg-shock").value) || 0;
    el("val-crypto-shock").textContent = `${cryptoShock > 0 ? "+" : ""}${cryptoShock.toFixed(1)}%`;
    el("val-depeg-shock").textContent = `${depegBps.toFixed(0)} bps`;
    try {
      const res = await fetch("/v1/risk/stress", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          crypto_shock_pct: cryptoShock,
          rlusd_depeg_bps: depegBps,
        }),
      });
      if (res.ok) {
        applySnapshot(await res.json());
      }
    } catch (_) {
      // Handled by stream status
    }
  }

  async function postCure() {
    const amt = parseFloat(el("btn-cure-rlusd").dataset.cureUsd) || 250000;
    try {
      const res = await fetch("/v1/risk/cure", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ amount_usd: amt }),
      });
      if (res.ok) {
        applySnapshot(await res.json());
      }
    } catch (err) {
      el("error-banner-text").textContent = `Cure failed: ${err.message}`;
      el("error-banner").hidden = false;
    }
  }

  function connectStream() {
    if (state.sse) {
      state.sse.close();
    }
    const sse = new EventSource("/v1/stream");
    state.sse = sse;

    sse.addEventListener("snapshot", (ev) => {
      el("error-banner").hidden = true;
      try {
        const snap = JSON.parse(ev.data);
        applySnapshot(snap);
        if (!state.initialQuoteFetched) {
          state.initialQuoteFetched = true;
          requestQuote();
        }
      } catch (_) {
        // Ignore malformed frame
      }
    });

    sse.onerror = () => {
      el("error-banner").hidden = false;
    };
  }

  function bindEvents() {
    document.querySelectorAll(".tab-btn").forEach((btn) => {
      btn.addEventListener("click", () => {
        state.tab = btn.dataset.tab;
        applyTabUI();
        syncURLState();
        if (state.snapshot) renderNetting(state.snapshot.netting);
      });
    });

    document.querySelectorAll("#symbol-picker .picker-chip").forEach((btn) => {
      btn.addEventListener("click", () => {
        state.symbol = btn.dataset.symbol;
        syncURLState();
        if (state.snapshot) renderOrderbook(state.snapshot);
        requestQuote();
      });
    });

    document.querySelectorAll(".side-btn").forEach((btn) => {
      btn.addEventListener("click", () => {
        state.side = btn.dataset.side;
        document.querySelectorAll(".side-btn").forEach((b) => {
          b.classList.toggle("is-selected", b.dataset.side === state.side);
        });
        requestQuote();
      });
    });

    const notionalInput = el("rfq-notional-input");
    notionalInput.addEventListener("change", () => {
      const val = Math.max(10000, Math.min(25000000, parseFloat(notionalInput.value) || 1000000));
      notionalInput.value = String(val);
      state.notionalUSD = val;
      document.querySelectorAll("[data-preset]").forEach((b) => {
        b.classList.toggle("is-active", parseFloat(b.dataset.preset) === val);
      });
      requestQuote();
    });

    document.querySelectorAll("[data-preset]").forEach((btn) => {
      btn.addEventListener("click", () => {
        const val = parseFloat(btn.dataset.preset);
        state.notionalUSD = val;
        notionalInput.value = String(val);
        document.querySelectorAll("[data-preset]").forEach((b) => {
          b.classList.toggle("is-active", b === btn);
        });
        requestQuote();
      });
    });

    el("btn-request-quote").addEventListener("click", requestQuote);
    el("btn-execute-quote").addEventListener("click", executeQuote);
    el("slider-crypto-shock").addEventListener("input", pushStress);
    el("slider-depeg-shock").addEventListener("input", pushStress);
    el("btn-reset-stress").addEventListener("click", () => {
      el("slider-crypto-shock").value = "0";
      el("slider-depeg-shock").value = "0";
      pushStress();
    });
    el("btn-cure-rlusd").addEventListener("click", postCure);
    el("btn-reconnect").addEventListener("click", connectStream);

    setInterval(() => {
      if (state.activeQuote) renderQuote();
    }, 500);
  }

  async function boot() {
    readURLState();
    applyTabUI();
    bindEvents();

    try {
      const res = await fetch("/v1/snapshot");
      if (res.ok) {
        applySnapshot(await res.json());
        state.initialQuoteFetched = true;
        await requestQuote();
      }
    } catch (_) {
      // EventSource will retry
    }
    connectStream();
  }

  boot();
})();
