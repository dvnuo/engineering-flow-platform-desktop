// What carries an open app's calls: its frame posts JSON-RPC messages to
// Spark's page, which answers the few that are the page's own (the start, a
// link, a copy) and hands every other to Spark (AppCall), where what the
// member allowed the app is checked. Only messages from the app's own frame
// are heard; the frame has no origin of its own, so it is known by its window.

import { useEffect, type RefObject } from 'react';
import { api, type AppOpening, type AppTask } from './api';
import { getState, openDialog, useStore } from './store';
import { heldBack, memberIsInTrial, trialCallFailed } from './trial';

/** The most a message of an app may carry: a file's worth with room. */
const maxMessage = 32 << 20;

interface Request {
  jsonrpc: '2.0';
  id: number;
  method: string;
  params?: Record<string, unknown>;
}

function isRequest(data: unknown): data is Request {
  if (!data || typeof data !== 'object') return false;
  const m = data as Record<string, unknown>;
  return m.jsonrpc === '2.0' && typeof m.id === 'number' && Number.isSafeInteger(m.id) && typeof m.method === 'string' &&
    m.method.length <= 100 && (m.params === undefined || (typeof m.params === 'object' && m.params !== null && !Array.isArray(m.params)));
}

const NotAllowed = -32001;
const BadParams = -32602;

/**
 * Calls that put something in front of the member or into their clipboard,
 * or remove what is on their phone: only while they are working in the app
 * (its frame has the focus, it is the page shown) and Spark asks them nothing
 * else, so that an app cannot pop dialogs over Spark, change the clipboard or
 * empty a phone behind their back.
 */
const forTheMember = new Set([
  'spark.ui.openLink', 'spark.ui.copy', 'spark.files.pickFolder', 'spark.files.pickFiles', 'spark.files.save', 'spark.device.remove',
]);

function memberIsInApp(frame: HTMLIFrameElement | null) {
  const s = getState();
  return !!frame && s.view === 'apps' && !s.dialog && document.hasFocus() && document.activeElement === frame;
}

/** Asks the member whether to open a link of an app in their browser. */
function askToOpen(app: string, url: string): Promise<boolean> {
  return new Promise((resolve) => openDialog({ kind: 'app-link', app, url, answer: resolve }));
}

/**
 * Hears the calls of the app open in frame and answers them. trial is set for
 * an app being made, tried beside its assistant's conversation (trial.ts):
 * the member's own calls need the member there and not the assistant, calls
 * to the member's files and connectors may be held back, and what fails is
 * logged for the assistant. scheduled is set for one of the app's tasks run
 * on a schedule in a frame never shown: no one is watching, so the member's
 * own calls are refused, and the page learns its task from spark.ready.
 */
export function useAppHost(
  frame: RefObject<HTMLIFrameElement | null>, running: AppOpening, trial = false, scheduled?: { task: AppTask; due?: string },
) {
  const dark = useStore((s) => s.dark);
  const lang = useStore((s) => s.lang);
  const context = { theme: dark ? 'dark' : 'light', language: lang };

  // The look follows Spark's, and changes with it.
  useEffect(() => {
    frame.current?.contentWindow?.postMessage({ jsonrpc: '2.0', method: 'spark.context', params: context }, '*');
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [dark, lang]);

  useEffect(() => {
    const session = running.session;
    const reply = (target: Window, id: number, answer: { result?: unknown; error?: { code: number; message: string } }) => {
      target.postMessage({ jsonrpc: '2.0', id, ...answer }, '*');
    };
    const onMessage = async (event: MessageEvent) => {
      const target = frame.current?.contentWindow;
      if (!target || event.source !== target) return; // only the app's own frame
      const msg = event.data;
      if (!isRequest(msg)) return;
      const params = msg.params ?? {};
      let text: string;
      try {
        text = JSON.stringify(params);
      } catch {
        reply(target, msg.id, { error: { code: BadParams, message: 'the parameters cannot be sent' } });
        return;
      }
      if (text.length > maxMessage) {
        reply(target, msg.id, { error: { code: BadParams, message: 'the call is too large' } });
        return;
      }
      if (forTheMember.has(msg.method) && (scheduled || !(trial ? memberIsInTrial(frame.current) : memberIsInApp(frame.current)))) {
        const message = scheduled
          ? 'a scheduled run has no one watching'
          : 'only while the member is working in the app (call it from a click)';
        if (trial) trialCallFailed(msg.method, message);
        reply(target, msg.id, { error: { code: NotAllowed, message } });
        return;
      }
      const held = trial ? heldBack(msg.method) : '';
      if (held) {
        trialCallFailed(msg.method, held);
        reply(target, msg.id, { error: { code: NotAllowed, message: held } });
        return;
      }
      switch (msg.method) {
        case 'spark.initialize': {
          reply(target, msg.id, {
            result: {
              app: { id: running.app.id, name: running.app.name, owner: running.app.owner, version: running.app.version },
              permissions: running.allowed,
              context: { theme: document.documentElement.dataset.theme === 'dark' ? 'dark' : 'light', language: document.documentElement.lang || 'en' },
              scheduled: scheduled ? { task: scheduled.task.id, name: scheduled.task.name, due: scheduled.due ?? null } : null,
            },
          });
          // Spark gives a scheduled run's page a while to start; it has.
          if (scheduled) void api.AppCall(session, 'spark.schedule.started', '{}').catch(() => undefined);
          return;
        }
        case 'spark.ui.openLink': {
          const url = String(params.url ?? '');
          let parsed: URL | null = null;
          try {
            parsed = new URL(url);
          } catch {
            parsed = null;
          }
          if (!parsed || (parsed.protocol !== 'https:' && parsed.protocol !== 'http:')) {
            reply(target, msg.id, { error: { code: BadParams, message: 'only http and https addresses open in the browser' } });
            return;
          }
          const open = await askToOpen(running.app.name, parsed.href);
          if (trial && !open) trialCallFailed(msg.method, 'the member did not open the link');
          if (open) void api.OpenExternal(parsed.href);
          reply(target, msg.id, open ? { result: { opened: true } } : { error: { code: NotAllowed, message: 'the member did not open the link' } });
          return;
        }
        case 'spark.ui.copy': {
          try {
            await navigator.clipboard.writeText(String(params.text ?? '').slice(0, 1 << 20));
            reply(target, msg.id, { result: {} });
          } catch (e) {
            reply(target, msg.id, { error: { code: -32000, message: String(e) } });
          }
          return;
        }
      }
      try {
        const answer = await api.AppCall(session, msg.method, text);
        if (trial && answer.error) trialCallFailed(msg.method, answer.error.message);
        reply(target, msg.id, answer.error ? { error: answer.error } : { result: answer.result ?? {} });
      } catch (e) {
        const message = e instanceof Error ? e.message : String(e);
        if (trial) trialCallFailed(msg.method, message);
        reply(target, msg.id, { error: { code: -32000, message } });
      }
    };
    window.addEventListener('message', onMessage);
    return () => window.removeEventListener('message', onMessage);
  }, [frame, running, trial, scheduled]);

  return context;
}
