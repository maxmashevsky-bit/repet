import { createRequire } from "node:module";

const env = process.env;
const base = new URL(env.REPET_P1_WEB_URL ?? "http://127.0.0.1:3100");
if (base.protocol !== "http:" || base.hostname !== "127.0.0.1" || base.origin !== base.href.slice(0, -1)) {
  throw new Error("Use a loopback standalone Next.js server");
}
const { chromium, devices } = createRequire(import.meta.url)(env.REPET_PLAYWRIGHT_MODULE ?? "playwright");
const browser = await chromium.launch({ executablePath: env.REPET_CHROME_PATH || undefined });
const report = { browser: browser.version(), kind: "lab-login", runs: [] };
try {
  for (const mobile of [false, true]) {
    for (let run = 1; run <= 3; run++) {
      const context = await browser.newContext(mobile ? devices["Pixel 7"] : { viewport: {width: 1440, height: 900} });
      const page = await context.newPage();
      await page.addInitScript(() => {
        const readings = {lcp: null, cls: 0, interactions: [], session: {start: 0, last: 0, score: 0}};
        window.repetPerformance = readings;
        new PerformanceObserver(list => {
          readings.lcp = list.getEntries().at(-1)?.startTime ?? readings.lcp;
        }).observe({type: "largest-contentful-paint", buffered: true});
        new PerformanceObserver(list => {
          for (const {hadRecentInput, startTime, value} of list.getEntries()) {
            if (hadRecentInput) continue;
            let session = readings.session;
            if (!session.score || startTime - session.last >= 1000 || startTime - session.start >= 5000) {
              session = readings.session = {start: startTime, last: startTime, score: 0};
            }
            session.last = startTime;
            session.score += value;
            readings.cls = Math.max(readings.cls, session.score);
          }
        }).observe({type: "layout-shift", buffered: true});
        new PerformanceObserver(list => {
          for (const {interactionId, duration} of list.getEntries()) {
            if (interactionId) readings.interactions.push(duration);
          }
        }).observe({type: "event", durationThreshold: 16, buffered: true});
      });
      if (mobile) {
        const cdp = await context.newCDPSession(page);
        await cdp.send("Network.enable");
        await cdp.send("Network.emulateNetworkConditions", {
          offline: false, latency: 150, downloadThroughput: 200000, uploadThroughput: 93750, connectionType: "cellular3g",
        });
        await cdp.send("Emulation.setCPUThrottlingRate", {rate: 4});
      }
      const response = await page.goto(new URL("/login", base).href, {waitUntil: "networkidle"});
      if (!response?.ok()) throw new Error("Login page did not load");
      const email = page.locator('input[type="email"]').first();
      await email.click();
      await email.pressSequentially("lab@example.test");
      await page.locator('input[type="password"]').first().click();
      await page.waitForTimeout(250);
      const readings = await page.evaluate(() => {
        const {lcp, cls, interactions} = window.repetPerformance;
        const resources = performance.getEntriesByType("resource");
        const assets = resources.filter(entry => entry.name.includes("/_next/static/"));
        const bytes = suffix => assets.filter(entry => entry.name.endsWith(suffix))
          .reduce((sum, entry) => sum + entry.encodedBodySize, 0);
        return {lcp_ms: lcp, cls, sampled_interaction_max_ms: interactions.length ? Math.max(...interactions) : null,
          interaction_count: performance.interactionCount ?? null, javascript_body_bytes: bytes(".js"), css_body_bytes: bytes(".css")};
      });
      const start = performance.now();
      const navigation = page.waitForURL("**/forgot-password", {waitUntil: "domcontentloaded"});
      await page.locator('a[href="/forgot-password"]').click();
      await navigation;
      report.runs.push({profile: mobile ? "mobile-3g-4x-cpu" : "desktop", run, ...readings,
        recovery_navigation_ms: Math.round(performance.now() - start)});
      await context.close();
    }
  }
  console.log(JSON.stringify(report, null, 2));
} finally {
  await browser.close();
}
