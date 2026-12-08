// A schedule from the chat in the built app (run.ps1 -Script schedules-chat.js):
// the member asks the demo assistant for something every day; it runs
// `efp schedule add` from its shell, through Spark's own command; the
// proposal shows as a card under its reply and as waiting in Scheduled; the
// assistant cannot run it; confirmed on the card it is on and the card turns
// into a line; run now, it replies in the same conversation with the line
// that says which schedule sent it.
(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.desktop && window.go.desktop.Smoke)) await sleep(100);
  const app = window.go.desktop.App;
  const report = (line) => window.go.desktop.Smoke.Report(String(line));
  const until = async (what, test, timeout = 90000) => {
    const start = Date.now();
    while (Date.now() - start < timeout) {
      try { const v = await test(); if (v) return v; } catch (e) {}
      await sleep(250);
    }
    throw new Error('timed out waiting for ' + what + ' | page: ' + document.body.innerText.slice(0, 600).replace(/\n/g, ' / '));
  };
  const shot = async (name) => { await report('SHOT ' + name); await sleep(4500); };
  const one = (sel) => document.querySelector(sel);
  const all = (sel) => [...document.querySelectorAll(sel)];
  const click = (pattern) => { const b = all('button').find((b) => pattern.test(b.textContent) && !b.disabled); if (!b) throw new Error('no button ' + pattern); b.click(); };
  const type = (text) => {
    const el = one('.composer textarea');
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value').set.call(el, text);
    el.dispatchEvent(new Event('input', { bubbles: true }));
  };
  const enter = () => one('.composer textarea').dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }));
  const idle = () => !one('.send.stop') && !one('.working');
  const nav = (id) => one('.rail [data-nav="' + id + '"]').click();
  const expect = (ok, what) => { if (!ok) throw new Error('not as expected: ' + what); };
  const mine = async () => (await app.ListSchedules()).schedules.filter((s) => s.agent === 'demo-project' && s.origin);
  let made = [];
  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the demo agent', () => all('.agent-name').some((e) => e.textContent === 'demo-project'));
    await until('the agent to connect', () => one('.pill.ready'));
    for (const s of await mine()) await app.RemoveSchedule(s.id); // what an earlier run left

    type('每天开机后帮我汇总昨天 Confluence 和 Jira 的更新');
    enter();
    await until('the turn to end', () => all('.msg.assistant .md').length > 0 && idle());
    const card = await until('the proposal card', () => one('[data-proposal]'));
    const proposals = await mine();
    made = proposals.map((s) => s.id);
    expect(proposals.length === 1, 'one proposal');
    const p = proposals[0];
    await report('proposal: ' + JSON.stringify({ id: p.id, name: p.name, proposed: p.proposed, on: p.on, kind: p.rule.kind, at: p.rule.at, days: p.rule.days, session: !!p.session, sameAsOrigin: p.session === p.origin, next: p.next || '' }));
    expect(p.proposed && !p.on && p.rule.kind === 'firstuse' && p.session === p.origin, 'an off proposal replying in its conversation');
    await report('card: ' + card.innerText.replace(/\n/g, ' / '));
    await report('tool step: ' + (all('.tool-head').map((e) => e.innerText).find((x) => /efp schedule/.test(x)) || '(folded)').replace(/\n/g, ' '));
    await shot('1-card');

    let refused = '';
    try { await app.RunScheduleNow(p.id); } catch (e) { refused = String(e); }
    await report('run before confirming: ' + (refused || 'it ran'));
    expect(/confirm/i.test(refused), 'a proposal is not run');

    nav('schedules');
    await until('the proposal in Scheduled', () => one('[data-action="schedule-confirm"]'));
    await report('Scheduled head: ' + one('.panel').innerText.replace(/\n/g, ' / '));
    await shot('2-scheduled');

    // Back to the conversation and confirm there.
    nav('agents');
    const confirm = await until('the card again', () => one('[data-action="proposal-confirm"]'));
    confirm.click();
    const note = await until('the line in place of the card', () => one('[data-schedule-note]'));
    const on = (await mine())[0];
    await report('confirmed: on=' + on.on + ' proposed=' + on.proposed + ' next=' + on.next + ' | line: ' + note.innerText.replace(/\n/g, ' '));
    expect(on.on && !on.proposed && !one('[data-proposal]'), 'on, and no card');

    await app.RunScheduleNow(on.id);
    await until('the run to end', async () => { const s = (await mine())[0]; return s.runs.length && !['running', 'waiting'].includes(s.runs[0].outcome); }, 180000);
    const run = (await mine())[0].runs[0];
    const transcript = await app.GetTranscript('demo-project', on.session);
    const sent = transcript.messages.filter((m) => m.role === 'user').map((m) => m.parts.map((x) => x.text || '').join('')).pop() || '';
    const sessions = (await app.ListSessions('demo-project')).sessions.length;
    await report('run: ' + run.outcome + ' in the same conversation=' + (run.session === on.session) + ' | sent: ' + sent.replace(/\n/g, ' / ').slice(-90) + ' | conversations: ' + sessions);
    expect(run.outcome === 'done' && run.session === on.session && /（由定时任务「|\(Sent by the schedule “/.test(sent), 'a run that replies in its conversation, saying who sent it');
    await until('the reply in view', () => all('.msg.user').some((m) => /由定时任务|Sent by the schedule/.test(m.innerText)));
    await shot('3-run-here');
    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.message ? e.message : e));
    await shot('failed');
  } finally {
    for (const id of made) await app.RemoveSchedule(id).catch(() => undefined);
    await report('DONE');
  }
})();
