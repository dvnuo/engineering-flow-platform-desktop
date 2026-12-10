(async () => {
  const browser = await chromium.launch();
  const only = process.argv.slice(2);
  const urls = { H2hans: '?lang=zh-Hans', H2hant: '?lang=zh-Hant-HK', K: '?main=1', L1: '?main=1&portal=in', L2: '?main=1&portal=in', L3: '?main=1&portal=in', L4: '?portal=in', N: '?main=1', N2: '?main=1', S6a: '?main=1', S6b: '?main=1', S6c: '?main=1', S6d: '?main=1', R1: '?main=1', R2: '?main=1', X6: '?main=1' };
  const tally = {};
  let before = 0;
  for (const name of Object.keys(cases)) {
    if (only.length && !only.includes(name)) continue;
    const { context, page, log } = await open(browser, urls[name] || '');
    const T = name + ': ';
    try {
      await cases[name](page, T);
    } catch (e) {
      check(false, T + 'ran to its end', String(e.stack || e.message).slice(0, 600));
      await page.screenshot({ path: `${__dirname}/fail-main8-${process.env.TAG || ''}${name}.png` }).catch(() => null);
      console.log('   state: ' + JSON.stringify(await st(page).catch((x) => String(x))).slice(0, 1800));
    }
    check(problems(log).length === 0, T + 'no console error or warning', problems(log).map((l) => l.text.slice(0, 400)).join(' || '));
    printLog(log, name);
    const mine = results.slice(before);
    before = results.length;
    tally[name] = `${mine.filter((x) => x.ok).length}/${mine.filter((x) => !x.ok).length}`;
    await context.close();
  }
  await browser.close();
  console.log('\nper case (passed/failed): ' + Object.entries(tally).map(([k, v]) => `${k} ${v}`).join(' ; '));
  summary();
})();
