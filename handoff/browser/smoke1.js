// Check 1: runs tools/smoke/quote.js and tools/smoke/pasted-text.js, each on a fresh page.
const { chromium } = require('playwright');
const REPO = process.env.REPO; // a copy of the page's folder with tools/smoke (round 7)
const BASE = process.env.BASE;

async function run(browser, script, urlExtra = '') {
  const context = await browser.newContext({ viewport: { width: 1400, height: 900 }, deviceScaleFactor: 1 });
  const page = await context.newPage();
  const lines = [];
  page.on('console', (m) => lines.push({ type: m.type(), text: m.text() }));
  page.on('pageerror', (e) => lines.push({ type: 'pageerror', text: String(e && e.stack ? e.stack : e) }));
  page.on('requestfailed', (r) => lines.push({ type: 'requestfailed', text: r.url() + ' ' + (r.failure() && r.failure().errorText) }));
  await page.goto(BASE + urlExtra, { waitUntil: 'load' });
  await page.waitForSelector('.app', { timeout: 20000 });
  await page.evaluate((p) => import(p), `/@fs${REPO}/tools/smoke/${script}`);
  const start = Date.now();
  let ended = '';
  while (Date.now() - start < 90000) {
    const hit = lines.find((l) => l.text === 'DONE' || l.text.startsWith('FAILED'));
    if (hit) { ended = hit.text; break; }
    await page.waitForTimeout(200);
  }
  await page.waitForTimeout(500);
  const title = await page.title();
  console.log(`\n===== ${script}${urlExtra ? ' (' + urlExtra + ')' : ''} =====`);
  const pass = lines.filter((l) => l.text.startsWith('PASS '));
  console.log(`PASS lines: ${pass.length}`);
  for (const l of pass) console.log('  ' + l.text);
  const rest = lines.filter((l) => !l.text.startsWith('PASS '));
  console.log(`Lines that are not PASS: ${rest.length}`);
  for (const l of rest) console.log(`  [${l.type}] ${l.text}`);
  console.log(`ended with: ${ended || '(neither DONE nor FAILED within 90 s)'}`);
  console.log(`page title: ${title}`);
  if (ended !== 'DONE') await page.screenshot({ path: `${__dirname}/fail-${script}.png` });
  await context.close();
}

(async () => {
  const browser = await chromium.launch();
  const which = process.argv.slice(2);
  for (const s of which.length ? which : ['quote.js', 'pasted-text.js']) await run(browser, s);
  await browser.close();
})();
