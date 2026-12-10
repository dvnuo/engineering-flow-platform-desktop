// The certificate authorities the tools trust, in the built app: run with -Script certs.js.
// Signs in to the demo's stand-in Portal, which offers a list of one stand-in
// certificate, switches Jira on and runs it as the assistant's sandbox does.
// The tool is started with AWS_CA_BUNDLE naming a file that holds the
// Portal's certificate and this computer's own trusted roots.
(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.desktop && window.go.desktop.Smoke)) await sleep(100);
  const smoke = window.go.desktop.Smoke;
  const app = window.go.desktop.App;
  const report = (line) => smoke.Report(String(line));
  const until = async (what, test, timeout = 60000) => {
    const start = Date.now();
    while (Date.now() - start < timeout) {
      try { const v = await test(); if (v) return v; } catch (e) {}
      await sleep(300);
    }
    throw new Error('timed out waiting for ' + what);
  };
  const expect = (ok, what) => { if (!ok) throw new Error('not as expected: ' + what); };
  const one = (sel) => document.querySelector(sel);
  try {
    await until('the page', () => one('.app'));
    [...document.querySelectorAll('button')].find((b) => /演示|示範|demo/i.test(b.textContent)).click();
    await until('the agent to connect', () => one('.pill.ready'));
    const list = await app.ListAgents();
    const agent = list.agents.find((a) => a.state === 'ready') || list.agents[0];
    await report('assistant: ' + agent.name + ' at ' + agent.workspace);
    await app.PortalSignIn();
    await app.SetToolConnector('jira', true);
    await until('the Jira tool', async () => (await app.ToolsStatus()).connectors.find((c) => c.id === 'jira').state === 'ready');

    // The file is made a moment after the refresh that fetched the list.
    let handed = null;
    await until('the file of certificate authorities', async () => {
      const out = await smoke.Run(agent.workspace, ['jira', 'version']);
      const json = out.slice(out.indexOf('{'));
      handed = JSON.parse(json).demo;
      return handed.ca_bundle > 0;
    });
    await report('jira was handed: ' + JSON.stringify(handed));
    expect(handed.ca_bundle > 1, 'the Portal\'s certificate and this computer\'s roots');
    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.message ? e.message : e));
  }
  await report('DONE');
})();
