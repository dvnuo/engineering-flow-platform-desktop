// Drives an update of the app itself: run.ps1 -Script update.js -Exe <a build>.
//
// The build must be made with -tags smoke, with a Portal address and with the
// public half of a release key (README, "Releases and updates"), and that
// Portal must offer a newer build signed with the other half. The script
// waits for the app to notice it, presses "Update and restart", and the newer
// build, started in the old one's place, runs this same script, finds nothing
// newer and ends the run. The report then reads: running <old>, the dialog,
// the phases, running <new>, nothing newer.
(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.main && window.go.main.Smoke)) await sleep(100);
  const app = window.go.main.App;
  const report = (line) => window.go.main.Smoke.Report(String(line));
  const one = (sel) => document.querySelector(sel);
  const shot = async (name) => { await report('SHOT ' + name); await sleep(4500); };
  try {
    while (!one('.app')) await sleep(100);
    const env = await app.Environment();
    await report('running ' + env.version + ' | Portal: ' + (env.settings.portalUrl || env.portalDefault || 'none'));

    // The app asks the Portal by itself a few seconds after it starts.
    let state = await app.UpdateState();
    for (let waited = 0; !state.checked && !state.error && waited < 60000; waited += 500) {
      await sleep(500);
      state = await app.UpdateState();
    }
    await report('the Portal offers: ' + (state.available || 'nothing newer') + (state.required ? ' | this build is too old for it' : '')
      + (state.blocked ? ' | cannot install by itself: ' + state.blocked : '') + (state.error ? ' | ' + state.error : ''));
    const mark = one('.rail [data-nav="update"]');
    await report('the rail shows the update: ' + !!mark + (mark && mark.classList.contains('must') ? ' (required)' : ''));
    if (!state.available || state.blocked) {
      await shot('update-nothing-to-install');
      await report('DONE');
      return;
    }

    if (!one('.modal')) mark.click(); // a required update opens its dialog unasked
    await sleep(400);
    await report('dialog: ' + one('.modal').innerText.replace(/\n+/g, ' / '));
    await shot('update-dialog');
    one('[data-action="update-install"]').click();
    // From here the window closes under the script; the new build reports next.
    let last = '';
    for (;;) {
      await sleep(150);
      const now = await app.UpdateState();
      const line = now.phase + (now.error ? ' | ' + now.error : '');
      if (line !== last) {
        last = line;
        await report('phase: ' + (line || 'none'));
      }
      if (!now.phase) {
        await shot('update-failed');
        await report('FAILED the update did not go through: ' + now.error);
        await report('DONE');
        return;
      }
    }
  } catch (e) {
    await report('FAILED ' + (e && e.message ? e.message : e));
    await report('DONE');
  }
})();
