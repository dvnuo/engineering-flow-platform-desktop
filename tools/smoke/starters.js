// The start of a conversation, in the built app: without a kit the demo's
// assistant offers the app's own three suggestions; given the Developer type
// of the stand-in Portal, whose kit has a portal/welcome.md and a
// portal/cards.yaml, the start screen shows the welcome and the cards. A card
// with a form asks for its fields (the empty required ones are marked) and
// sends what its template makes of them, the optional line left out. A field
// that names a list picks from the stand-in Portal's: under the box for a card
// of one value, over the form for a form's field, a pick filling the fields it
// knows and a list that reads another field asking again when that one changes.
(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.desktop && window.go.desktop.Smoke)) await sleep(100);
  const report = (line) => window.go.desktop.Smoke.Report(String(line));
  const until = async (what, test, timeout = 90000) => {
    const start = Date.now();
    while (Date.now() - start < timeout) {
      try { const v = test(); if (v) return v; } catch (e) {}
      await sleep(200);
    }
    throw new Error('timed out waiting for ' + what + ' | page: ' + document.body.innerText.slice(0, 600).replace(/\n/g, ' / '));
  };
  const shot = async (name) => { await report('SHOT ' + name); await sleep(4500); };
  const one = (sel) => document.querySelector(sel);
  const all = (sel) => [...document.querySelectorAll(sel)];
  const click = (pattern) => { const b = all('button').find((b) => pattern.test(b.textContent) && !b.disabled); if (!b) throw new Error('no button ' + pattern); b.click(); };
  const nav = (id) => one('.rail [data-nav="' + id + '"]').click();
  const fill = (el, text) => {
    const proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    Object.getOwnPropertyDescriptor(proto, 'value').set.call(el, text);
    el.dispatchEvent(new Event('input', { bubbles: true }));
  };
  const idle = () => !one('.send.stop') && !one('.working');
  const expect = (ok, what) => { if (!ok) throw new Error('not as expected: ' + what); };
  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the agent to connect', () => one('.pill.ready'));
    await until('the start screen', () => one('.home .chips'));
    await report('without a kit: chips=' + all('.home .chip').length + ' cards=' + all('.starter').length + ' welcome=' + !!one('.home-welcome'));
    expect(all('.home .chip').length === 3 && !one('.starter') && !one('.home-welcome'), "the app's own three suggestions");

    // Sign in to the stand-in Portal and give the agent its Developer type.
    nav('connectors');
    await until('the connectors', () => one('[data-connector="portal"]'));
    one('[data-connector="portal"]').click();
    await until('the Portal panel', () => one('[data-action="portal-sign-in"]'));
    one('[data-action="portal-sign-in"]').click();
    await until('the sign-in', () => one('[data-action="portal-sign-out"]'));
    nav('agents');
    await until('the start screen again', () => one('.home'));
    one('.agent.selected .row-more').click();
    await until("the agent's menu", () => all('.menu [role="menuitem"]').length >= 4);
    all('.menu [role="menuitem"]')[2].click();
    const source = await until('the dialog for instructions and skills', () => one('.modal [data-field="kit"]'));
    await until('what the agent has now', () => one('.modal [data-kit]'));
    Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value').set.call(source, 'type:type-developer');
    source.dispatchEvent(new Event('change', { bubbles: true }));
    const apply = () => one('[data-action="kit-apply"]');
    await until('the save button', () => !apply().disabled);
    apply().click();
    await until('the agent to start with them', () => all('.kit-skills li').length > 0 && one('.pill.ready') && !apply().disabled, 180000);
    const facts = one('.kit .facts').innerText.replace(/\s+/g, ' ');
    await report('kit: ' + facts.slice(0, 260));
    expect(/开始页|開始頁|Start screen/.test(facts) && /9/.test(facts), 'the dialog names the start screen and its nine cards');
    await shot('starters-kit');
    click(/关闭|關閉|Close/);
    await until('the dialog to close', () => !one('.modal'));

    // The welcome under the greeting, and six of the nine cards, the rest a click away.
    await until('the cards', () => all('.starter').length > 0 && one('.home-welcome'));
    await report('welcome: ' + one('.home-welcome').innerText.replace(/\s+/g, ' ').slice(0, 120));
    await report('cards shown: ' + all('.starter strong').map((e) => e.textContent).join(' | ') + ' | more: ' + (one('.starters-more') ? one('.starters-more').textContent : '-'));
    expect(all('.starter').length === 6 && !one('.home .chips') && /9/.test(one('.starters-more').textContent), 'six cards and a way to the rest');
    const box = one('.home').getBoundingClientRect();
    const inner = one('.home-inner').getBoundingClientRect();
    await report('home: ' + Math.round(box.height) + 'px tall, content ' + Math.round(inner.height) + 'px from ' + Math.round(inner.top - box.top) + 'px');
    await shot('starters-home');
    one('.starters-more').click();
    await until('all the cards', () => all('.starter').length === 9);
    // Every card shown, the screen scrolls from its top: nothing is out of reach above.
    expect(one('.home-inner').getBoundingClientRect().top >= one('.home').getBoundingClientRect().top - 1 || one('.home').scrollTop >= 0, 'the top in reach');
    await report('all cards: ' + all('.starter').length + ' | scrolls: ' + (one('.home').scrollHeight > one('.home').clientHeight));
    await shot('starters-all');

    // A card of one value that names a list: the list is under the box as the
    // dialog opens, in the stand-in Portal's groups; typing searches the
    // Portal, and a pick answers at once. Cancelled here: one card is sent below.
    const card = (title) => all('.starter').find((b) => title.test(b.textContent)).click();
    const rowsOf = (where) => all(where + ' .pick-row').map((r) => r.querySelector('.pick-title').textContent);
    const groupsOf = (where) => all(where + ' [data-pick-group]').map((g) => g.dataset.pickGroup).join(',');
    card(/Review a pull request/);
    await until('the list under the box', () => one('.modal [data-pick-inline] .pick-row'));
    await report('pull requests: ' + groupsOf('.modal') + ' | ' + rowsOf('.modal').join(' | '));
    expect(groupsOf('.modal') === 'review_requested,mine' && rowsOf('.modal').length === 3, 'two waiting for review and one of the member\'s own');
    expect(one('.modal [data-pick-inline]').getBoundingClientRect().height > 200, 'a list with a place of its own');
    await shot('starters-picker');
    const box1 = one('.modal input[role="combobox"]');
    fill(box1, 'login');
    await until('the search', () => groupsOf('.modal') === 'results');
    expect(rowsOf('.modal').join() === 'Keep the language on the login page', 'what the Portal found');
    click(/取消|Cancel/);
    await until('the dialog to close', () => !one('.modal'));

    // A form whose branch knows where it merges: the pick fills the empty field.
    card(/Open a pull request/);
    await until('the form', () => one('.modal [data-starter-field="branch"] input'));
    expect(!one('[data-pick-pop]'), 'no list before it is asked for');
    one('.modal [data-starter-field="branch"] input').click();
    await until('the branches', () => all('[data-pick-pop] .pick-row').length === 2);
    await report('branches: ' + groupsOf('[data-pick-pop]') + ' | ' + rowsOf('[data-pick-pop]').join(' | '));
    await shot('starters-pop');
    const pick = (where, title) => all(where + ' .pick-row').find((r) => title.test(r.textContent)).dispatchEvent(new MouseEvent('mousedown', { bubbles: true, cancelable: true }));
    pick('[data-pick-pop]', /feat\/retry-timeout/);
    await until('the base filled', () => one('.modal [data-starter-field="base"] input').value === 'main');
    expect(one('.modal [data-starter-field="branch"] input').value === 'branch feat/retry-timeout of example/payments (default branch main)' && !one('[data-pick-pop]'),
      "the row's value, and the list closed");
    click(/取消|Cancel/);
    await until('the dialog to close', () => !one('.modal'));

    // A list that reads another field: the paths of the repository picked.
    card(/Explain unfamiliar code/);
    await until('the form', () => one('.modal [data-starter-field="repo"] input'));
    one('.modal [data-starter-field="repo"] input').click();
    await until('the repositories', () => all('[data-pick-pop] .pick-row').length === 2);
    pick('[data-pick-pop]', /example\/web/);
    await until('the path field', () => document.activeElement === one('.modal [data-starter-field="path"] input'));
    one('.modal [data-starter-field="path"] input').click();
    await until("the repository's paths", () => rowsOf('[data-pick-pop]').join() === 'src/login/LoginPage.tsx,src/i18n');
    await report('paths of example/web: ' + rowsOf('[data-pick-pop]').join(' | '));
    click(/取消|Cancel/);
    await until('the dialog to close', () => !one('.modal'));

    // A form: Send with nothing filled marks the two required fields.
    all('.starter').find((b) => /Troubleshoot a service/.test(b.textContent)).click();
    await until('the form', () => one('.modal .starter-form'));
    // Opened from the centred start screen, the dialog still reads from the left.
    expect(getComputedStyle(one('.modal .starter-label')).textAlign !== 'center', 'the form not centred');
    await report('form: ' + one('.modal h2').textContent + ' | fields: ' + all('.modal .starter-label').map((e) => e.textContent).join(', '));
    one('.modal .btn.primary').click();
    await until('the fields marked', () => all('.modal .starter-field.invalid').length > 0);
    const marked = all('.modal .starter-field.invalid').map((e) => e.dataset.starterField);
    await report('marked: ' + marked.join(','));
    expect(marked.join(',') === 'service,environment', 'the two required fields, not the optional one');
    await shot('starters-form');
    fill(one('.modal [data-starter-field="service"] input'), 'payments-api');
    // The environment is one of the member's AWS accounts, picked from the list, and typing still works.
    const env = one('.modal [data-starter-field="environment"] input');
    env.click();
    await until('the accounts', () => rowsOf('[data-pick-pop]').join() === 'cps-dev,cps-prod');
    fill(env, 'prod');
    await until('the accounts filtered', () => rowsOf('[data-pick-pop]').join() === 'cps-prod');
    env.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true }));
    // Keys come one at a time: Enter waits for the row the arrow marked.
    await until('the row marked', () => env.getAttribute('aria-activedescendant'));
    env.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }));
    await until('the account picked', () => env.value === 'cps-prod' && !one('[data-pick-pop]'));
    one('.modal .btn.primary').click();
    await until('the form to close', () => !one('.modal'));
    const asked = await until('the message', () => all('.msg.user').pop());
    const said = asked.innerText.trim();
    await report('sent: ' + said.replace(/\n/g, ' / '));
    expect(/^Troubleshoot payments-api in cps-prod\./.test(said) && !/What was reported/.test(said) && /Stay read-only/.test(said), 'the template, filled, the optional line left out');
    await until('the reply', () => all('.msg.assistant').length > 0 && idle());
    await shot('starters-sent');
    await report('PASSED');
    await report('DONE');
  } catch (e) {
    await report('FAILED ' + (e && e.message ? e.message : e));
    await shot('failed');
    await report('DONE');
  }
})();
