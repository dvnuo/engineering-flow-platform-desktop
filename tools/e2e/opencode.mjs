// Asks a real OpenCode what Spark takes for granted about it.
//
//     node tools/e2e/opencode.mjs <path to opencode> [work dir]
//
// Spark's tests run against a stand-in OpenCode (internal/demo/fakeopencode),
// which behaves as Spark believes OpenCode does. This script checks those
// beliefs against the real one, for the parts the main assistant rests on:
//
// - A. The files of the instructions are read again on every turn: what Spark
//   writes into .spark/TOOLS.md between two turns reaches the model on the
//   next one, without the server being started again. The main assistant's
//   note is told this way (internal/desktop/mainassistant.go).
// - B. A part marked synthetic is given to the model and comes back from the
//   server with that mark and its metadata: the conversation can fold it away
//   under the message it came with. A skill is sent this way, and what an
//   assistant replied to an errand (opencode.SkillParts, opencode.NoteParts).
// - C. A message sent while a turn runs is taken at once and the model is
//   asked again with it: an errand's outcome that arrives while the main
//   assistant is busy is neither refused nor lost.
//
// No model is needed, and no key: a stand-in for a model provider, started
// here on a local port, records word for word what OpenCode asks it and
// answers one line. What the model is given is then read off the record.
// It says nothing of what a real model does with it: that takes a real model.
//
// The server is started in an empty project under the work dir, with its own
// configuration, data and cache folders there, and is told not to fetch its
// catalogue of models or its updates. It ends with 0 when everything holds.

import { spawn } from 'node:child_process';
import fs from 'node:fs';
import http from 'node:http';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';

const [binary, given] = process.argv.slice(2);
if (!binary) {
  console.error('usage: node tools/e2e/opencode.mjs <path to opencode> [work dir]');
  process.exit(2);
}
const work = given ? path.resolve(given) : fs.mkdtempSync(path.join(os.tmpdir(), 'spark-opencode-'));
const project = path.join(work, 'project');
const note = path.join(project, '.spark', 'TOOLS.md');
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// --- the stand-in for a model provider (OpenAI's chat completions, streamed) ---

const asked = []; // every request for a completion, in order
let slow = 0; // how long it takes to answer, in milliseconds

const provider = http.createServer((req, res) => {
  let body = '';
  req.on('data', (chunk) => (body += chunk));
  req.on('end', async () => {
    if (!req.url.includes('/chat/completions')) {
      res.writeHead(200, { 'content-type': 'application/json' });
      res.end(JSON.stringify({ object: 'list', data: [{ id: 'stub-1', object: 'model' }] }));
      return;
    }
    asked.push(JSON.parse(body || '{}'));
    const n = asked.length;
    if (slow) await sleep(slow);
    res.writeHead(200, { 'content-type': 'text/event-stream', 'cache-control': 'no-cache' });
    const chunk = (choices, usage) => res.write(`data: ${JSON.stringify({
      id: `cmpl-${n}`, object: 'chat.completion.chunk', created: Math.floor(Date.now() / 1000), model: 'stub-1', choices, usage,
    })}\n\n`);
    chunk([{ index: 0, delta: { role: 'assistant', content: `stub reply ${n}` }, finish_reason: null }]);
    chunk([{ index: 0, delta: {}, finish_reason: 'stop' }]);
    chunk([], { prompt_tokens: 10, completion_tokens: 3, total_tokens: 13 });
    res.end('data: [DONE]\n\n');
  });
});

const textOf = (m) => (typeof m.content === 'string' ? m.content : (m.content ?? []).map((c) => c.text ?? '').join('\n'));
const whole = (request) => request.messages.map((m) => `[${m.role}] ${textOf(m)}`).join('\n');
const saidByUser = (request) => request.messages.filter((m) => m.role === 'user').map(textOf).join('\n');

/**
 * The request for a reply that carries the user's words, once it has come.
 * Not the one that asks for a title of the conversation, which has a prompt of its own.
 */
async function requestWith(words, from = 0, within = 40000) {
  for (const end = Date.now() + within; Date.now() < end; await sleep(150)) {
    const hit = asked.slice(from).find((r) => !whole(r).includes('title generator') && saidByUser(r).includes(words));
    if (hit) return hit;
  }
  return null;
}

const freePort = () => new Promise((resolve, reject) => {
  const probe = net.createServer();
  probe.once('error', reject);
  probe.listen(0, '127.0.0.1', () => {
    const { port } = probe.address();
    probe.close(() => resolve(port));
  });
});

// --- the real OpenCode ---

let server = null;
let log = '';

function end(code) {
  // It does not end on a plain request to; it is in a session of its own (below).
  if (server?.pid) {
    try { process.kill(-server.pid, 'SIGKILL'); } catch { server.kill('SIGKILL'); }
  }
  provider.close();
  if (code !== 0 && log) console.error(`\nwhat opencode said:\n${log.slice(-3000)}`);
  process.exit(code);
}

let failed = 0;
function check(label, holds, detail = '') {
  if (!holds) failed++;
  console.log(`${holds ? 'ok  ' : 'FAIL'}  ${label}${detail ? `  (${detail})` : ''}`);
}

try {
  fs.mkdirSync(path.dirname(note), { recursive: true });
  fs.writeFileSync(note, '# Tools\nCANARY-ONE is what Spark tells the assistant now.\n');
  await new Promise((resolve) => provider.listen(0, '127.0.0.1', resolve));
  const port = await freePort();
  const env = { ...process.env, OPENCODE_DISABLE_MODELS_FETCH: 'true', OPENCODE_DISABLE_AUTOUPDATE: 'true', OPENCODE_DISABLE_LSP_DOWNLOAD: 'true' };
  for (const kind of ['data', 'config', 'cache', 'state']) env[`XDG_${kind.toUpperCase()}_HOME`] = path.join(work, 'home', kind);
  // As Spark starts it (internal/chat/hub.go): its configuration in the environment, the note among the instructions.
  env.OPENCODE_CONFIG_CONTENT = JSON.stringify({
    instructions: [note],
    provider: {
      stub: {
        npm: '@ai-sdk/openai-compatible', name: 'Stub',
        options: { baseURL: `http://127.0.0.1:${provider.address().port}/v1`, apiKey: 'none' },
        models: { 'stub-1': { name: 'Stub 1' } },
      },
    },
    model: 'stub/stub-1', small_model: 'stub/stub-1',
  });
  // In a session of its own, as in a sandbox: started from a terminal's foreground it may wait on that terminal and never answer.
  server = spawn(path.resolve(binary), ['serve', '--hostname', '127.0.0.1', '--port', String(port)], {
    cwd: project, env, stdio: ['ignore', 'pipe', 'pipe'], detached: true,
  });
  server.stdout.on('data', (d) => (log += d));
  server.stderr.on('data', (d) => (log += d));

  const call = async (method, url, body) => {
    const res = await fetch(`http://127.0.0.1:${port}${url}`, {
      method, headers: { 'content-type': 'application/json' }, body: body === undefined ? undefined : JSON.stringify(body),
      signal: AbortSignal.timeout(10000),
    });
    const text = await res.text();
    let data = text;
    try { data = JSON.parse(text); } catch { /* not JSON: the text is the answer */ }
    return { status: res.status, data };
  };
  const model = { providerID: 'stub', modelID: 'stub-1' };
  const send = (session, parts) => call('POST', `/session/${session}/prompt_async`, { parts, model });
  const idle = async (session, within = 40000) => {
    for (const end = Date.now() + within; Date.now() < end; await sleep(200)) {
      const status = await call('GET', '/session/status');
      if (status.status === 200 && !status.data[session]) return;
    }
  };

  let health = null;
  for (let i = 0; i < 150 && !health; i++) {
    await sleep(200);
    health = await call('GET', '/global/health').then((r) => (r.status === 200 ? r.data : null), () => null);
  }
  if (!health) {
    console.error('opencode did not start');
    end(2);
  }
  console.log(`opencode ${health.version ?? '?'}, in ${work}\n`);
  const session = (await call('POST', '/session', {})).data.id;

  // A. The note, changed between two turns.
  await send(session, [{ type: 'text', text: 'first words' }]);
  const first = await requestWith('first words');
  if (!first) {
    console.error('the model was never asked for a reply');
    end(2);
  }
  await idle(session);
  fs.writeFileSync(note, '# Tools\nCANARY-TWO is what Spark tells the assistant now.\n');
  let from = asked.length;
  await send(session, [{ type: 'text', text: 'second words' }]);
  const second = await requestWith('second words', from);
  check('A  the first turn is given the note', whole(first).includes('CANARY-ONE'));
  check('A  the next turn is given the note as it was changed, with no restart', !!second && whole(second).includes('CANARY-TWO'));
  check('A  and no longer as it was before', !!second && !whole(second).includes('CANARY-ONE'));
  await idle(session);

  // B. A message of Spark's own: a line that shows, and words that go with it unseen.
  from = asked.length;
  await send(session, [
    { type: 'text', text: 'Errand 1a2b3c is done: hand has replied.' },
    { type: 'text', text: 'HIDDEN-CANARY the invoice numbers are INV-1 to INV-9', synthetic: true, metadata: { sparkNote: 'What hand replied' } },
  ]);
  const third = await requestWith('Errand 1a2b3c', from);
  const said = third ? saidByUser(third) : '';
  check('B  the model is given the part the conversation does not show', said.includes('HIDDEN-CANARY'));
  check('B  after the line that shows', said.includes('HIDDEN-CANARY') && said.indexOf('Errand 1a2b3c') < said.indexOf('HIDDEN-CANARY'));
  await idle(session);
  const listed = (await call('GET', `/session/${session}/message`)).data;
  const hidden = (Array.isArray(listed) ? listed : []).flatMap((m) => m.parts ?? []).find((p) => (p.text ?? '').includes('HIDDEN-CANARY'));
  check('B  the server gives it back marked synthetic', hidden?.synthetic === true);
  check('B  with the metadata it was sent with', hidden?.metadata?.sparkNote === 'What hand replied');

  // C. A message sent while a turn runs.
  slow = 4000;
  from = asked.length;
  await send(session, [{ type: 'text', text: 'slow question' }]);
  await requestWith('slow question', from);
  await sleep(800);
  const taken = await send(session, [{ type: 'text', text: 'sent meanwhile' }]);
  const both = await requestWith('sent meanwhile', from);
  slow = 0;
  await idle(session);
  check('C  a message sent while a turn runs is taken at once', taken.status === 204, `status ${taken.status}`);
  check('C  and the model is asked again with it, after what came before', !!both && saidByUser(both).includes('slow question'));

  console.log(failed ? `\n${failed} of what Spark takes for granted does not hold for this OpenCode.` : '\nEverything holds for this OpenCode.');
  end(failed ? 1 : 0);
} catch (e) {
  console.error('the check itself failed:', e);
  end(2);
}
