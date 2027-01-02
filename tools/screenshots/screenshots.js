"use strict";
// Regenerates the README UI screenshots against a running claimsgen UI.
// Usage: `claimsgen ui --port 8093 --no-open` in one shell, then `npm install &&
// node screenshots.js` here. Requires a local Chrome install, or Firefox with
// CLAIMSGEN_BROWSER=firefox. CHROME_PATH or FIREFOX_PATH names a browser
// installed somewhere else.
const puppeteer = require("puppeteer-core");
const path = require("path");

const OUT = path.join(__dirname, "..", "..", "docs", "screenshots");
const URL = process.env.CLAIMSGEN_URL || "http://127.0.0.1:8093";

const BROWSER = process.env.CLAIMSGEN_BROWSER || "chrome";

function defaultPath() {
  const firefox = BROWSER === "firefox";
  switch (process.platform) {
    case "win32": return firefox
      ? "C:\\Program Files\\Mozilla Firefox\\firefox.exe"
      : "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe";
    case "darwin": return firefox
      ? "/Applications/Firefox.app/Contents/MacOS/firefox"
      : "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
    default: return firefox ? "/usr/bin/firefox" : "/usr/bin/google-chrome";
  }
}
const EXECUTABLE = process.env[BROWSER === "firefox" ? "FIREFOX_PATH" : "CHROME_PATH"] || defaultPath();

async function generateAndWait(page) {
  await page.click("#generate-btn");
  // Resolve on either a finished run or a visible error banner, so a failed
  // generation rejects immediately instead of hanging the full timeout.
  const handle = await page.waitForFunction(
    () => {
      const err = document.querySelector("#error-banner");
      if (err && !err.hidden) return { error: err.textContent };
      const btn = document.querySelector("#generate-btn");
      if (!btn.disabled && !document.querySelector("#results").hidden) return { ok: true };
      return false;
    },
    { timeout: 120000 }
  );
  const outcome = await handle.jsonValue();
  if (outcome.error) throw new Error(`generation failed: ${outcome.error}`);
}

async function shootResults(page, file) {
  const el = await page.$("main.results");
  await el.screenshot({ path: path.join(OUT, file) });
}

async function openPage(browser) {
  const page = await browser.newPage();
  await page.setViewport({ width: 1384, height: 905, deviceScaleFactor: 1 });
  await page.goto(URL, { waitUntil: "networkidle0" });
  await page.waitForFunction(() => document.querySelectorAll("#lob-select option").length > 0);
  await page.waitForSelector("#preset-overview:not([hidden])");
  return page;
}

// The injury surge demo, run as it is and again with a bigger surge, so the
// tab has a last run to show.
async function shootProjection(browser) {
  const page = await openPage(browser);
  await page.select("#lob-select", "motor-injury-surge");
  await page.waitForSelector(".change-row .change-factor");
  await generateAndWait(page);
  await page.$eval(".change-row .change-factor", (input) => {
    input.value = "3";
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await generateAndWait(page);
  await selectTab(page, "projection");
  await page.waitForFunction(() => document.querySelector("#projection-status").textContent === "" &&
    document.querySelector("#projection-result").textContent.includes("Changed since the last run"));
  await page.screenshot({ path: path.join(OUT, "ui-projection.png") });
}

async function selectTab(page, tab) {
  await page.click(`#tabs button[data-tab="${tab}"]`);
  await new Promise((r) => setTimeout(r, 300));
}

(async () => {
  const browser = await puppeteer.launch({
    browser: BROWSER,
    executablePath: EXECUTABLE,
    headless: true,
    args: BROWSER === "chrome" ? ["--force-device-scale-factor=1"] : [],
  });
  const page = await openPage(browser);
  await page.screenshot({ path: path.join(OUT, "ui-preset.png") });

  await generateAndWait(page);
  await new Promise((r) => setTimeout(r, 300));
  await page.screenshot({ path: path.join(OUT, "ui-summary.png") });

  await selectTab(page, "triangles");
  await shootResults(page, "ui-triangles.png");

  await selectTab(page, "distributions");
  await shootResults(page, "ui-distributions.png");

  // The optional realism check, on the sections the reference can speak for.
  await selectTab(page, "check");
  await page.select("#check-reference", "private_passenger_auto");
  for (const name of ["third_party_property", "third_party_injury"]) {
    await page.click(`#check-sections input[value="${name}"]`);
  }
  await page.click("#check-btn");
  await page.waitForSelector("#check-result .banner", { timeout: 120000 });
  await shootResults(page, "ui-check.png");

  await shootProjection(browser);

  await browser.close();
  console.log("done");
})().catch((e) => { console.error(e); process.exit(1); });
