// Shared helpers for the merge checks: a page with every console line and page error kept.
const { chromium } = require('playwright');
const BASE = process.env.BASE || 'http://localhost:5191/';

async function open(browser, urlExtra = '', label = '') {
  const context = await browser.newContext({ viewport: { width: 1500, height: 950 }, deviceScaleFactor: 1 });
  // An error the window hears of that is no thrown exception (a ResizeObserver loop, a resource that fails) reaches
  // neither the console nor 'pageerror': it is put on the console here, so every script's console check sees it.
  await context.addInitScript(() => window.addEventListener('error', (e) => console.error('[window error event] ' + (e.message || (e.target && e.target.src) || 'unknown'))));
  const page = await context.newPage();
  const log = [];
  const t0 = Date.now();
  page.on('console', (m) => log.push({ at: Date.now() - t0, type: m.type(), text: m.text() }));
  page.on('pageerror', (e) => log.push({ at: Date.now() - t0, type: 'pageerror', text: String(e && e.stack ? e.stack : e) }));
  page.on('requestfailed', (r) => log.push({ at: Date.now() - t0, type: 'requestfailed', text: r.url() + ' ' + (r.failure() && r.failure().errorText) }));
  await page.goto(BASE + urlExtra, { waitUntil: 'load' });
  await page.waitForSelector('.app', { timeout: 20000 });
  return { context, page, log, label };
}

/** Console lines that matter: everything but Vite's own chatter and React's DevTools advert. */
function noise(l) {
  return /^\[vite\] (connecting|connected)/.test(l.text) || /Download the React DevTools/.test(l.text);
}
function problems(log) {
  return log.filter((l) => !noise(l) && (l.type === 'error' || l.type === 'warning' || l.type === 'pageerror' || l.type === 'requestfailed'));
}
function printLog(log, label) {
  const rest = log.filter((l) => !noise(l));
  console.log(`--- console of ${label}: ${log.length} lines, ${rest.length} besides Vite/DevTools chatter, ${problems(log).length} errors/warnings`);
  for (const l of rest) console.log(`   [${l.type} @${l.at}ms] ${l.text.slice(0, 1500)}`);
}

const results = [];
function check(ok, what, evidence = '') {
  results.push({ ok: !!ok, what, evidence });
  console.log(`${ok ? 'PASS' : 'FAIL'} ${what}${evidence ? ' | ' + evidence : ''}`);
  return !!ok;
}
function summary() {
  const bad = results.filter((r) => !r.ok);
  console.log(`\n=== ${results.length - bad.length} passed, ${bad.length} failed ===`);
  for (const r of bad) console.log(`FAILED: ${r.what} | ${r.evidence}`);
}

async function until(page, what, fn, arg, timeout = 30000) {
  const start = Date.now();
  let last;
  while (Date.now() - start < timeout) {
    try { last = await page.evaluate(fn, arg); if (last) return last; } catch (e) { last = 'error: ' + e.message; }
    await page.waitForTimeout(100);
  }
  throw new Error(`timed out waiting for ${what} (last: ${JSON.stringify(last)})`);
}

/** The thread from top to bottom, as the page shows it. */
const threadFn = () => [...document.querySelectorAll('.thread .msg')].map((m) => {
  const user = m.classList.contains('user');
  const bubble = m.querySelector('.bubble');
  return {
    role: user ? 'user' : 'assistant',
    pending: m.classList.contains('pending'),
    id: m.getAttribute('data-msg') || '',
    text: user ? (bubble ? [...bubble.childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent).join('').trim() : m.textContent.trim().slice(0, 200))
      : (m.querySelector(':scope > .md') ? m.querySelector(':scope > .md').textContent.trim().slice(0, 90) : m.textContent.trim().slice(0, 90)),
    quotes: [...m.querySelectorAll('.bubble .quoted-text')].map((q) => q.textContent),
    note: m.querySelector('[data-note]') ? m.querySelector('[data-note]').getAttribute('data-note') : '',
    actions: [...m.querySelectorAll('.msg-actions [data-action]')].map((b) => b.getAttribute('data-action')),
    actionTitles: [...m.querySelectorAll('.msg-actions button')].map((b) => b.getAttribute('title') || ''),
  };
});

module.exports = { chromium, BASE, open, problems, printLog, check, summary, until, threadFn, results };
