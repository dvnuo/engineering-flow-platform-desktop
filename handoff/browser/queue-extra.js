// Extra to check 2: tools/smoke/queue.js is written for the built app (it waits for window.go.desktop.Smoke,
// which only the smoke build has). Here it is given a stand-in for that hook (Report -> console) and run
// against the page's stand-in, from a copy in memory in which the 4.5 s pause for a picture is 60 ms
// (the stand-in's scripted turn is shorter than the built demo's). Nothing in the repository is changed.
const { chromium, open, printLog, problems } = require('./lib');
const REPO = process.env.REPO; // a copy of the page's folder with tools/smoke (round 7)
(async () => {
  const browser = await chromium.launch();
  const { context, page, log } = await open(browser, process.argv[2] || '?lor=missing');
  await page.waitForTimeout(1000);
  console.log('buttons at start: ' + JSON.stringify(await page.evaluate(() => [...document.querySelectorAll('button')].map((b) => b.textContent.trim()).filter(Boolean).slice(0, 20))));
  const lines = [];
  page.on('console', (m) => { if (m.text().startsWith('[smoke] ')) lines.push(m.text().slice(8)); });
  await page.evaluate(async (path) => {
    window.go.desktop.Smoke = { Report: async (line) => { console.info('[smoke] ' + line); } };
    const text = await (await fetch(path + '?raw')).text();
    let src = text;
    if (src.startsWith('export default')) src = (await import(/* @vite-ignore */ path + '?raw')).default;
    window.__patched = (src.match(/await sleep\(4500\)/g) || []).length;
    // eslint-disable-next-line no-eval
    (0, eval)(src.replace(/await sleep\(4500\)/g, 'await sleep(60)'));
  }, `/@fs${REPO}/tools/smoke/queue.js`);
  console.log('pauses shortened: ' + (await page.evaluate(() => window.__patched)));
  const start = Date.now();
  while (Date.now() - start < 240000 && !lines.includes('DONE')) await page.waitForTimeout(250);
  console.log('--- what queue.js reported:');
  for (const l of lines) console.log('   ' + l);
  if (!lines.includes('PASSED')) await page.screenshot({ path: __dirname + '/fail-queue-extra.png' });
  printLog(log.filter((l) => !l.text.startsWith('[smoke] ')), 'queue.js extra');
  console.log('errors/warnings: ' + problems(log).length);
  await context.close();
  await browser.close();
})();
