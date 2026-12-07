// A pretend shell for the Terminal tab in `npm run dev`, told through the
// same events as the real one (internal/desktop/terminal.go): a few commands over the demo
// project's files.

import type { TerminalView } from './api';
import { demoFolder } from './mockfiles';

type Emit = (event: string, payload: unknown) => void;

interface Shell {
  id: string;
  agent: string;
  drawn: Uint8Array[];
  told: number;
  line: string;
  cwd: string;
  cols: number;
  rows: number;
  running: boolean;
  code: number;
}

const shells = new Map<string, Shell>(); // by agent
let count = 0;
const encoder = new TextEncoder();

function base64(data: Uint8Array): string {
  let text = '';
  data.forEach((b) => (text += String.fromCharCode(b)));
  return btoa(text);
}

export function demoTerminals(emit: Emit) {
  const draw = (sh: Shell, text: string) => {
    const data = encoder.encode(text.replace(/\r?\n/g, '\r\n'));
    sh.drawn.push(data);
    const from = sh.told;
    sh.told += data.length;
    setTimeout(() => emit('terminal:output', { id: sh.id, data: base64(data), from }), 5);
  };
  const prompt = (sh: Shell) => draw(sh, `\x1b[32mdemo@${sh.agent}\x1b[0m:\x1b[34m${sh.cwd}\x1b[0m$ `);
  const view = (sh: Shell): TerminalView => {
    const all = new Uint8Array(sh.told);
    let at = 0;
    for (const part of sh.drawn) {
      all.set(part, at);
      at += part.length;
    }
    return { id: sh.id, running: sh.running, drawn: base64(all), at: sh.told, code: sh.code, note: '' };
  };
  const start = (agent: string, cols: number, rows: number): TerminalView => {
    const sh: Shell = { id: `${agent}#${++count}`, agent, drawn: [], told: 0, line: '', cwd: '/workspace', cols, rows, running: true, code: 0 };
    shells.set(agent, sh);
    draw(sh, '\x1b[2mSpark demo terminal: a pretend shell. Try ls, cd, pwd, echo, clear, exit.\x1b[0m\n');
    prompt(sh);
    return view(sh);
  };
  const end = (sh: Shell, code: number) => {
    sh.running = false;
    sh.code = code;
    setTimeout(() => emit('terminal:exit', { id: sh.id, code, note: '' }), 10);
  };
  const run = (sh: Shell, text: string) => {
    const [cmd = '', ...args] = text.trim().split(/\s+/);
    const target = (p = '') => (p.startsWith('/') ? p : `${sh.cwd}/${p}`).replace(/\/+$/, '').replace(/\/\.$/, '') || '/workspace';
    switch (cmd) {
      case '':
        break;
      case 'exit':
        end(sh, Number(args[0] ?? 0) || 0);
        return;
      case 'pwd':
        draw(sh, `${sh.cwd}\n`);
        break;
      case 'echo':
        draw(sh, `${args.join(' ')}\n`);
        break;
      case 'clear':
        draw(sh, '\x1b[2J\x1b[H');
        break;
      case 'stty':
        draw(sh, `${sh.rows} ${sh.cols}\n`);
        break;
      case 'cd':
        try {
          const to = args[0] ? target(args[0]) : '/workspace';
          demoFolder(to);
          sh.cwd = to;
        } catch {
          draw(sh, `bash: cd: ${args[0]}: No such file or directory\n`);
        }
        break;
      case 'ls':
        try {
          const names = demoFolder(target(args[0])).entries.map((e) => (e.dir ? `\x1b[1;34m${e.name}\x1b[0m` : e.name));
          if (names.length) draw(sh, `${names.join('  ')}\n`);
        } catch {
          draw(sh, `ls: cannot access '${args[0]}': No such file or directory\n`);
        }
        break;
      default:
        draw(sh, `bash: ${cmd}: command not found (demo terminal)\n`);
    }
    prompt(sh);
  };
  const byId = (id: string) => [...shells.values()].find((s) => s.id === id && s.running);

  return {
    async TerminalOpen(agent: string, cols: number, rows: number) {
      const sh = shells.get(agent);
      return sh ? view(sh) : start(agent, cols, rows);
    },
    async TerminalRestart(agent: string, replace: string, cols: number, rows: number) {
      const sh = shells.get(agent);
      if (sh && sh.id !== replace) return view(sh);
      shells.delete(agent);
      return start(agent, cols, rows);
    },
    async TerminalEnd(agent: string) {
      shells.delete(agent);
    },
    async TerminalWrite(id: string, data: string) {
      const sh = byId(id);
      if (!sh) throw "the terminal's shell has ended";
      // Arrow keys and the like are not in the demo.
      for (const ch of data.replace(/\x1b(\[[0-9;?]*[@-~]|O.)/g, '')) {
        if (!sh.running) return;
        if (ch === '\r') {
          draw(sh, '\n');
          const text = sh.line;
          sh.line = '';
          run(sh, text);
        } else if (ch === '\x7f') {
          if (sh.line) {
            sh.line = sh.line.slice(0, -1);
            draw(sh, '\b \b');
          }
        } else if (ch === '\x03') {
          sh.line = '';
          draw(sh, '^C\n');
          prompt(sh);
        } else if (ch >= ' ') {
          sh.line += ch;
          draw(sh, ch);
        }
      }
    },
    async TerminalResize(id: string, cols: number, rows: number) {
      const sh = byId(id);
      if (sh) Object.assign(sh, { cols, rows });
    },
  };
}
