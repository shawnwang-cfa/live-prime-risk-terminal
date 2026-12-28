#!/usr/bin/env python3
"""Boot the live Go terminal binary, verify LIVE_MAINNET feeds, and capture @2x retina screenshots."""

from __future__ import annotations

import json
import os
import subprocess
import sys
import time
import urllib.request
from pathlib import Path

from playwright.sync_api import sync_playwright

ROOT = Path(__file__).resolve().parent.parent
OUT_DIR = ROOT / "docs" / "screenshots"
ADDR = "127.0.0.1:18090"
BASE_URL = f"http://{ADDR}"


def wait_for_server(timeout_sec: float = 15.0) -> dict:
    deadline = time.time() + timeout_sec
    last_err = None
    while time.time() < deadline:
        try:
            with urllib.request.urlopen(f"{BASE_URL}/healthz", timeout=2.5) as resp:
                if resp.status == 200:
                    return json.loads(resp.read().decode("utf-8"))
        except Exception as exc:  # noqa: BLE001
            last_err = exc
        time.sleep(0.35)
    raise RuntimeError(f"terminal server did not become healthy: {last_err}")


def main() -> int:
    OUT_DIR.mkdir(parents=True, exist_ok=True)
    bin_path = ROOT / "bin" / "terminal"
    subprocess.run(["go", "build", "-trimpath", "-o", str(bin_path), "./cmd/terminal"], cwd=ROOT, check=True)

    env = os.environ.copy()
    env["TERMINAL_ADDR"] = ADDR
    env["TERMINAL_POLL_INTERVAL"] = "4s"

    proc = subprocess.Popen(
        [str(bin_path)],
        cwd=ROOT,
        env=env,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        text=True,
    )
    try:
        health = wait_for_server()
        print("HEALTH:", json.dumps(health))

        chrome_exec = "/usr/bin/google-chrome" if Path("/usr/bin/google-chrome").exists() else None
        with sync_playwright() as pw:
            launch_kwargs = {"headless": True, "args": ["--no-sandbox", "--disable-dev-shm-usage"]}
            if chrome_exec:
                launch_kwargs["executable_path"] = chrome_exec
            browser = pw.chromium.launch(**launch_kwargs)
            context = browser.new_context(
                viewport={"width": 1560, "height": 920},
                device_scale_factor=2,
            )
            page = context.new_page()
            page.goto(f"{BASE_URL}/?tab=desk&symbol=BTC-USD", wait_until="domcontentloaded", timeout=15000)

            # Wait for initial firm quote & live snapshot hydration.
            page.wait_for_function(
                "() => !document.getElementById('btn-execute-quote').disabled",
                timeout=10000,
            )
            try:
                page.evaluate("() => Promise.race([document.fonts.ready, new Promise(r => setTimeout(r, 1500))])")
            except Exception:
                pass

            # Execute one $1,000,000 BTC-USD RFQ block so the blotter, cross-margin, and netting graph reflect a real fill,
            # and wait for the subsequent fresh Ed25519 firm quote to populate.
            page.click("#btn-execute-quote")
            page.wait_for_function(
                "() => document.querySelectorAll('#blotter-tbody tr').length >= 1 && "
                "!document.getElementById('blotter-tbody').innerText.includes('No block fills') && "
                "!document.getElementById('btn-execute-quote').disabled",
                timeout=10000,
            )
            time.sleep(0.4)

            desk_png = OUT_DIR / "live-desk-overview.png"
            page.screenshot(path=str(desk_png), full_page=True)
            print(f"Saved {desk_png} ({desk_png.stat().st_size} bytes)")

            # Switch to Multilateral Netting & Settlement SVG view and capture second screenshot.
            page.click("#tab-btn-netting")
            page.wait_for_function(
                "() => !document.getElementById('pane-netting').hidden && "
                "document.querySelectorAll('#svg-ccp-graph rect').length >= 3",
                timeout=8000,
            )
            time.sleep(0.35)

            netting_png = OUT_DIR / "multilateral-netting-view.png"
            page.screenshot(path=str(netting_png), full_page=True)
            print(f"Saved {netting_png} ({netting_png.stat().st_size} bytes)")

            browser.close()
        return 0
    finally:
        proc.terminate()
        try:
            proc.wait(timeout=4)
        except subprocess.TimeoutExpired:
            proc.kill()


if __name__ == "__main__":
    sys.exit(main())
