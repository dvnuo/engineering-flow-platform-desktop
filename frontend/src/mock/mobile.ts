// A pretend recording core, Appium and project files for the Mobile tab and
// the phones of this computer in `npm run dev` (internal/desktop/mobile.go):
// a device starts in two seconds, the Inspector is a page that counts taps,
// and replays pass after three seconds.

import type { AppiumStatus, LocalReport, MobileAnswer, MobileItem, MobileStatus, ToolConnector } from '../api';

interface DemoRecording {
  id: string;
  provider: string;
  session_id: string;
  platform: string;
  device: string;
  os_version: string;
  app: string;
  hold_deadline?: string;
  segment: string;
  status: string;
  progress?: string;
  summary: { actions: number; secrets: number };
  replay?: { id: string; status: string; progress?: string; segments: string[]; start: string };
  started: number;
  saved: number;
  replayAt: number;
}

const ok = (data: unknown): MobileAnswer => ({ ok: true, data });
const fail = (code: string, message: string, data?: unknown): MobileAnswer => ({ ok: false, error: { code, message }, data });

/** A small picture, as the replay's screenshots. */
const PNG = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkqPhfDwAEhgHAZ3tYVQAAAABJRU5ErkJggg==';

/** The Inspector's stand-in: a phone screen to tap. */
function inspectorPage(id: string) {
  const html = `<!doctype html><meta charset="utf-8"><style>
body{margin:0;font:13px system-ui;background:#f4f4f5;display:flex;gap:16px;padding:16px;color:#18181b}
.phone{width:220px;height:440px;border-radius:26px;background:#111;padding:12px;flex:0 0 auto}
.screen{height:100%;border-radius:16px;background:linear-gradient(#e0f2fe,#fff);display:flex;flex-direction:column;align-items:center;justify-content:center;gap:10px;cursor:crosshair}
button{padding:6px 14px;border-radius:8px;border:1px solid #2563eb;background:#2563eb;color:#fff}
.side{flex:1;min-width:0}code{background:#e4e4e7;padding:1px 5px;border-radius:4px}
</style><div class="phone"><div class="screen" id="s"><b>Demo app</b><button>Sign in</button><span id="n">0 taps</span></div></div>
<div class="side"><h3 style="margin-top:0">Appium Inspector (demo)</h3><p>Recording <code>${id}</code>. Tap the screen: each tap is an action mobile-auto records.</p></div>
<script>let n=0;document.getElementById('s').onclick=()=>{n++;document.getElementById('n').textContent=n+' taps';parent.postMessage({demoTap:'${id}'},'*')}</script>`;
  return `data:text/html;charset=utf-8,${encodeURIComponent(html)}`;
}

export function demoMobile(connector: () => { signedIn: boolean; row?: ToolConnector }) {
  const recordings = new Map<string, DemoRecording>();
  const files = new Map<string, Map<string, { text: string; modified: number }>>();
  let count = 0;
  let appium: AppiumStatus = {
    state: 'stopped', url: '', version: '', error: '', program: 'C:\\Users\\me\\AppData\\Roaming\\npm\\appium.cmd',
    log: 'C:\\Users\\me\\AppData\\Roaming\\Spark\\logs\\appium.log',
  };
  const startAppium = () => {
    appium = { ...appium, state: 'running', url: 'http://127.0.0.1:47231', version: '3.1.0' };
  };
  // The demo's taps in the Inspector stand-in are the recorded actions.
  window.addEventListener('message', (e) => {
    const id = (e.data as { demoTap?: string } | null)?.demoTap;
    const rec = id ? recordings.get(id) : undefined;
    if (rec) rec.summary.actions++;
  });

  const project = (agent: string) => {
    let map = files.get(agent);
    if (!map) files.set(agent, (map = new Map()));
    return map;
  };
  const rel = (path: string) => path.replace(/^\/workspace\//, '').replace(/^\//, '');
  const view = (rec: DemoRecording) => {
    if (rec.status === 'starting' && Date.now() - rec.started > 2000) {
      rec.status = 'active';
      delete rec.progress;
      rec.hold_deadline = new Date(Date.now() + 30 * 60000).toISOString();
    }
    if (rec.replay?.status === 'running' && Date.now() - rec.replayAt > 3000) {
      rec.replay.status = 'passed';
      delete rec.replay.progress;
    } else if (rec.replay?.status === 'running') {
      rec.replay.progress = Date.now() - rec.replayAt > 1500 ? 'step 2 of 2' : 'step 1 of 2';
    }
    const { started: _s, saved: _v, replayAt: _r, ...shown } = rec;
    return structuredClone(shown);
  };

  const run = (command: string, p: Record<string, unknown>): MobileAnswer => {
    const str = (k: string) => (typeof p[k] === 'string' ? (p[k] as string) : '');
    const rec = recordings.get(str('id'));
    switch (command) {
      case 'devices.list': {
        const platform = str('platform') || 'android';
        if (str('provider') === 'local') {
          if (platform === 'ios') return ok({ provider: 'local', devices: [], warnings: ['iPhones and simulators need a Mac.'] });
          return ok({ provider: 'local', devices: [
            { provider: 'local', id: 'local:emulator-5554', device: 'Pixel 8 (emulator)', os: 'android', os_version: '15', kind: 'emulator', state: 'device' },
            { provider: 'local', id: 'local:R5CT90ABCDE', device: 'Galaxy S24', os: 'android', os_version: '14', kind: 'real', state: 'unauthorized' },
          ] });
        }
        return ok({ provider: 'browserstack', devices: platform === 'ios'
          ? [{ device: 'iPhone 16', os: 'ios', os_version: '18', form_factor: 'phone', tier: 'public' }, { device: 'iPhone 15', os: 'ios', os_version: '17', form_factor: 'phone', tier: 'public' }]
          : [{ device: 'Google Pixel 9', os: 'android', os_version: '15.0', form_factor: 'phone', tier: 'public' }, { device: 'Samsung Galaxy S24', os: 'android', os_version: '14.0', form_factor: 'phone', tier: 'public' }] });
      }
      case 'apps.list':
        return ok({ apps: [
          { app_name: 'demo-app.apk', app_version: '1.4.2', app_url: 'bs://demo-app', app_id: 'demo-app', custom_id: 'demo', uploaded_at: '2026-12-01T09:00:00Z', platform: 'android' },
          { app_name: 'demo-app.ipa', app_version: '1.4.2', app_url: 'bs://demo-app-ios', app_id: 'demo-app-ios', custom_id: 'demo', uploaded_at: '2026-12-01T09:00:00Z', platform: 'ios' },
        ] });
      case 'apps.upload': {
        const name = str('path').split(/[\\/]/).pop() ?? 'build';
        return ok({ app: { app_name: name, app_version: '', app_url: `bs://uploaded-${Date.now()}`, app_id: 'uploaded', custom_id: '', uploaded_at: new Date().toISOString(), platform: name.endsWith('.ipa') ? 'ios' : 'android' } });
      }
      case 'session.start': {
        const id = `rec-demo-${++count}`;
        const local = str('provider') === 'local' || str('device').startsWith('local:');
        const platform = str('platform') || 'android';
        const created: DemoRecording = {
          id, provider: local ? 'local' : 'browserstack', session_id: `demo-session-${id}`, platform,
          device: local ? 'Pixel 8 (emulator)' : str('device') || (platform === 'ios' ? 'iPhone 16' : 'Google Pixel 9'),
          os_version: local ? '15' : platform === 'ios' ? '18' : '15.0', app: (str('app') || str('app_id')).split(/[\\/]/).pop() ?? '',
          segment: str('segment') || 'recording-1', status: 'starting', progress: 'Starting the app on the device',
          summary: { actions: 0, secrets: 0 }, started: Date.now(), saved: 0, replayAt: 0,
        };
        if (local) startAppium();
        recordings.set(id, created);
        return ok(view(created));
      }
      case 'session.status':
        return rec ? ok(view(rec)) : fail('not_found', 'No such recording.');
      case 'session.extend':
        if (!rec) return fail('not_found', 'No such recording.');
        rec.hold_deadline = new Date(Date.now() + 30 * 60000).toISOString();
        return ok(view(rec));
      case 'session.finish':
        if (!rec) return fail('not_found', 'No such recording.');
        recordings.delete(rec.id);
        return ok({ ...view(rec), status: 'finished' });
      case 'segment.done': {
        if (!rec) return fail('not_found', 'No such recording.');
        if (rec.replay?.status === 'running') return fail('replay_running', 'A replay is running.');
        if (rec.summary.actions === 0) return fail('nothing_recorded', 'Nothing recorded yet.');
        const name = str('segment') || rec.segment;
        const next = str('next_segment') || `${name}-next`;
        const actions = rec.summary.actions;
        const log = { format: 'efp-webdriver-log/v1', platform: rec.platform, segment: name, commands: Array.from({ length: actions }, (_, i) => ({ seq: i + 1, method: 'POST', path: '/actions' })) };
        rec.summary = { actions: 0, secrets: 0 };
        rec.segment = next;
        return ok({ segment: name, next_segment: next, log, summary: { actions, secrets: 0 } });
      }
      case 'script.compile': {
        const name = str('name') || str('file').replace(/\.wdlog\.json$/, '') || 'recording';
        const platform = str('platform') || 'android';
        return ok({ name, platform, script: `# compiled by the demo\nname: ${name}\nplatform: ${platform}\nsteps:\n  - tap: {text: Sign in}\n  - assert_visible: {text: Welcome}\n`, report: { grade: 'A', steps: 2, warnings: [] } });
      }
      case 'recording.replay':
      case 'segment.replay': {
        if (!rec) return fail('not_found', 'No such recording.');
        const secrets = (p.secrets ?? {}) as Record<string, string>;
        const names = command === 'recording.replay' ? [str('name')] : ((p.segments ?? []) as { name: string }[]).map((s) => s.name);
        if (names.some((n) => n.includes('login')) && !secrets.MOBILE_SECRET_PASSWORD) {
          return fail('missing_secrets', 'The replay types values it was not given.', { missing: ['MOBILE_SECRET_PASSWORD'] });
        }
        rec.replay = { id: `replay-${Date.now()}`, status: 'running', progress: 'step 1 of 2', segments: names, start: str('start') || 'restart' };
        rec.replayAt = Date.now();
        return ok({ replay: structuredClone(rec.replay) });
      }
      case 'replay.status': {
        if (!rec?.replay) return fail('no_replay', 'No replay on this recording.');
        const shown = view(rec);
        const replay = shown.replay!;
        if (replay.status === 'running') return ok({ replay });
        const segments = replay.segments.map((n) => ({ name: n, kind: 'recording', status: replay.status === 'cancelled' ? 'not_run' : 'passed', screenshot: `screens/${n}.png` }));
        return ok({ replay, result: { report: { format: 'efp-replay/v1', status: replay.status, segments }, files: Object.fromEntries(replay.segments.map((n) => [`screens/${n}.png`, PNG])) } });
      }
      case 'replay.stop':
        if (!rec?.replay) return fail('no_replay', 'No replay on this recording.');
        if (rec.replay.status === 'running') rec.replay.status = 'cancelled';
        return ok({ replay: structuredClone(rec.replay) });
      case 'recordings.list':
        return ok({ recordings: [...recordings.values()].map(view) });
    }
    return fail('not_allowed', `the Mobile tab does not run ${command}`);
  };

  return {
    async MobileStatus(): Promise<MobileStatus> {
      const { signedIn, row } = connector();
      return {
        connector: !signedIn ? 'signed_out' : row ? row.state : 'none', account: true, localDevices: row?.localDevices === true,
        inspector: true, os: navigator.platform.toLowerCase().includes('mac') ? 'darwin' : 'windows',
      };
    },
    async MobileRun(_agent: string, command: string, params: Record<string, unknown>): Promise<MobileAnswer> {
      await new Promise((r) => setTimeout(r, command === 'apps.upload' ? 1500 : command === 'script.compile' ? 600 : 150));
      return run(command, params ?? {});
    },
    async MobilePickBuild(platform: string, _provider: string) {
      return platform === 'ios' ? 'C:\\Users\\me\\builds\\demo-app.ipa' : 'C:\\Users\\me\\builds\\demo-app.apk';
    },
    async MobileInspector(recording: string) {
      return inspectorPage(recording);
    },
    async MobileWrite(agent: string, path: string, data: string, encoding: string) {
      const r = rel(path);
      if (!/^mobile\/(recordings|segments|scripts|replays|scenarios)\//.test(r)) throw `${r} is not a file of the Mobile tab`;
      project(agent).set(r, { text: encoding === 'base64' ? `(binary, ${data.length} base64 characters)` : data, modified: Date.now() });
      return `/workspace/${r}`;
    },
    async MobileRead(agent: string, path: string) {
      const file = project(agent).get(rel(path));
      if (!file) throw `open ${path}: no such file`;
      return file.text;
    },
    async MobileLibrary(agent: string): Promise<MobileItem[]> {
      const items: MobileItem[] = [];
      for (const [r, file] of project(agent)) {
        const path = `/workspace/${r}`;
        let m = /^mobile\/recordings\/([^/]+)\.wdlog\.json$/.exec(r);
        if (m) items.push({ kind: 'recording', name: m[1], path, modified: file.modified });
        m = /^mobile\/scripts\/(android|ios)\/([^/]+)\.yaml$/.exec(r);
        if (m) {
          const report = project(agent).get(`mobile/scripts/${m[1]}/${m[2]}.report.json`);
          let grade = '';
          try {
            grade = String(JSON.parse(report?.text ?? '{}').grade ?? '');
          } catch {
            // no report
          }
          items.push({ kind: 'script', name: m[2], platform: m[1], path, grade, modified: file.modified });
        }
        m = /^mobile\/replays\/([^/]+)\/report\.json$/.exec(r);
        if (m) {
          const report = JSON.parse(file.text) as { status?: string; segments?: { name: string }[] };
          items.push({ kind: 'replay', name: (report.segments ?? []).map((s) => s.name).join(', '), path, status: report.status, modified: file.modified });
        }
      }
      return items.sort((a, b) => b.modified - a.modified);
    },
    async LocalDevicesCheck(): Promise<LocalReport> {
      await new Promise((r) => setTimeout(r, 900));
      const mac = navigator.platform.toLowerCase().includes('mac');
      const rows = [
        { id: 'adb', state: 'ok', detail: 'C:\\Users\\me\\AppData\\Local\\Android\\Sdk\\platform-tools\\adb.exe' },
        { id: 'phones', state: 'warning', detail: '1/2' },
        { id: 'sdk', state: 'ok', detail: 'C:\\Users\\me\\AppData\\Local\\Android\\Sdk' },
        { id: 'java', state: 'ok', detail: 'openjdk version "21.0.5" — C:\\Program Files\\Eclipse Adoptium\\jdk-21' },
        { id: 'node', state: 'ok', detail: 'C:\\Program Files\\nodejs\\node.exe' },
        { id: 'appium', state: 'ok', detail: '3.1.0' },
        { id: 'uiautomator2', state: 'missing', detail: '' },
        ...(mac ? [{ id: 'xcode', state: 'ok', detail: '/Applications/Xcode.app/Contents/Developer' }, { id: 'simulators', state: 'ok', detail: '6 (0 booted)' }, { id: 'xcuitest', state: 'ok', detail: '9.2.1' }] : []),
        { id: 'server', state: appium.state === 'running' ? 'ok' : appium.state === 'failed' ? 'warning' : 'off', detail: appium.state === 'running' ? appium.url : appium.error },
      ];
      return {
        os: mac ? 'darwin' : 'windows', rows,
        phones: [{ serial: 'emulator-5554', model: 'sdk_gphone64_x86_64', state: 'device' }, { serial: 'R5CT90ABCDE', model: 'SM-S921B', state: 'unauthorized' }],
        appium: { ...appium },
      };
    },
    async AppiumDoctor(driver: string) {
      await new Promise((r) => setTimeout(r, 1200));
      return `info Doctor ### Starting doctor diagnostics for ${driver} ###\ninfo Doctor   ✔ ANDROID_HOME is set to: C:\\Users\\me\\AppData\\Local\\Android\\Sdk\ninfo Doctor   ✔ JAVA_HOME is set to: C:\\Program Files\\Eclipse Adoptium\\jdk-21\ninfo Doctor   ✔ adb, android, emulator exist\ninfo Doctor ### Diagnostic for necessary dependencies completed, no fix needed. ###`;
    },
    async AppiumStart(): Promise<AppiumStatus> {
      await new Promise((r) => setTimeout(r, 800));
      startAppium();
      return { ...appium };
    },
    async AppiumStop(): Promise<AppiumStatus> {
      appium = { ...appium, state: 'stopped', url: '', version: '' };
      return { ...appium };
    },
  };
}
