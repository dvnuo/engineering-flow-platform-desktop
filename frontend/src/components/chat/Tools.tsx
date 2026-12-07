// How the work of a turn is drawn: the tool calls and the thinking between
// the replies' text. A run of several steps folds into one line that says how
// many there were; it stays open while the agent is in the middle of it. A
// change to a file is shown as a diff, the agent's to-do list as a list, and a
// subagent with the steps it took.

import { memo, useEffect, useMemo, useRef, useState } from 'react';
import type { Part, Step, Todo } from '../../api';
import { renderMarkdown } from '../../markdown';
import { showPreview, useStore, useT } from '../../store';
import type { Key } from '../../i18n';
import {
  IconBox, IconBrain, IconCheck, IconChevron, IconCopy, IconFile, IconGlobe, IconHelp, IconList, IconPlug, IconSearch,
  IconTerminal, IconTool, IconX,
} from '../../icons';
import { copyText, Spinner } from '../Common';
import { showPictures } from './Images';
import { showDiagrams } from '../../diagrams';

/**
 * Markdown of a reply, or of a file shown in the preview panel: then `agent`
 * is the assistant whose project holds it, and `folder` its folder, where its
 * relative links and pictures start.
 */
export const Markdown = memo(function Markdown(props: { text: string; streaming: boolean; agent?: string; folder?: string }) {
  const { text, streaming, folder } = props;
  const selected = useStore((s) => s.agent);
  const agent = props.agent ?? selected;
  const dark = useStore((s) => s.dark);
  const box = useRef<HTMLDivElement>(null);
  const shown = useSmoothText(text, streaming);
  const html = useMemo(() => renderMarkdown(shown, folder), [shown, folder]);
  // A picture of the project folder the text shows is read once it is drawn.
  useEffect(() => showPictures(box.current, agent), [html, agent]);
  // A diagram is drawn once its source is whole: when the reply is written.
  useEffect(() => {
    if (!streaming) showDiagrams(box.current, dark);
  }, [html, dark, streaming]);
  return <div ref={box} className={`md${streaming ? ' streaming' : ''}`} dangerouslySetInnerHTML={{ __html: html }} />;
});

/**
 * What of a reply being written is shown. The text arrives in chunks; it is
 * let out at an even pace that catches up with what has come, faster the
 * further behind it is, so that it reads as typed rather than jumping a line
 * at a time. What was there when it was first drawn is shown at once, and so
 * is all of it once the writing ends.
 */
function useSmoothText(text: string, streaming: boolean): string {
  const [length, setLength] = useState(text.length);
  const at = useRef(text.length);
  const goal = useRef(text.length);
  goal.current = text.length;

  useEffect(() => {
    if (!streaming) return;
    let frame = 0;
    let last = performance.now();
    const tick = (now: number) => {
      const behind = goal.current - at.current;
      if (behind !== 0) {
        const pace = Math.max(120, behind * 6); // characters a second
        const step = Math.max(1, Math.round(((now - last) / 1000) * pace));
        at.current = behind < 0 ? goal.current : Math.min(goal.current, at.current + step);
        setLength(at.current);
      }
      last = now;
      frame = requestAnimationFrame(tick);
    };
    frame = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(frame);
  }, [streaming]);

  if (!streaming || length >= text.length) return text;
  // Not between the two halves of a character outside the BMP.
  const end = /[\uD800-\uDBFF]/.test(text.charAt(length - 1)) ? length + 1 : length;
  return text.slice(0, end);
}

// --- what a tool is called ---

const labels: Array<[RegExp, Key]> = [
  [/^(bash|shell)$/, 'toolRun'],
  [/^read$/, 'toolRead'],
  [/^(edit|multiedit|patch|apply_patch)$/, 'toolEdit'],
  [/^write$/, 'toolWrite'],
  [/^(grep|glob|codesearch)$/, 'toolSearch'],
  [/^(list|ls)$/, 'toolList'],
  [/^webfetch$/, 'toolFetch'],
  [/^websearch$/, 'toolWebSearch'],
  [/^task$/, 'toolTask'],
  [/^(todowrite|todoread)$/, 'toolTodo'],
  [/^skill$/, 'toolSkill'],
  [/^question$/, 'toolQuestion'],
];

/** What a built-in tool does, in words; any other tool (an MCP server's) by its own name. */
export function useToolLabel() {
  const t = useT();
  return (tool: string) => {
    const name = tool.toLowerCase();
    const found = labels.find(([test]) => test.test(name));
    return found ? t(found[1]) : tool;
  };
}

function toolIcon(tool: string) {
  const name = tool.toLowerCase();
  if (name === 'bash' || name === 'shell') return <IconTerminal size={15} />;
  if (/^(read|write|edit|patch|multiedit|apply_patch)$/.test(name)) return <IconFile size={15} />;
  if (/^(grep|glob|list|ls|codesearch)$/.test(name) || name.includes('search')) return <IconSearch size={15} />;
  if (name.includes('fetch') || name.includes('web')) return <IconGlobe size={15} />;
  if (name === 'todowrite' || name === 'todoread') return <IconList size={15} />;
  if (name === 'skill' || name === 'task') return <IconBox size={15} />;
  if (name === 'question') return <IconHelp size={15} />;
  if (name.includes('mcp') || name.includes('jira') || name.includes('confluence')) return <IconPlug size={15} />;
  return <IconTool size={15} />;
}

// --- diffs ---

export interface DiffLine {
  kind: 'add' | 'del' | 'ctx' | 'hunk' | 'file';
  text: string;
  no?: number; // the line's number in the file after the change (before it, for a removed line)
}

/**
 * Reads a unified diff, or the patch format some models write (*** Update
 * File: …). Line numbers are known only from a hunk's header.
 */
export function parseDiff(text: string): { lines: DiffLine[]; add: number; del: number } {
  const lines: DiffLine[] = [];
  let add = 0;
  let del = 0;
  let oldNo = 0;
  let newNo = 0;
  let numbered = false;
  let header = true; // before a file's first hunk, --- and +++ name the file
  const rows = text.replace(/\r/g, '').split('\n');
  for (const [i, raw] of rows.entries()) {
    // Another file's header; in `diff -u` nothing else comes before it.
    if (/^(Index: |diff --git |={6,})/.test(raw) || (/^--- /.test(raw) && /^\+\+\+ /.test(rows[i + 1] ?? ''))) {
      header = true;
      continue;
    }
    if (header && /^(--- |\+\+\+ )/.test(raw)) continue;
    if (/^\\ No newline/.test(raw)) continue;
    const hunk = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@(.*)$/.exec(raw);
    if (hunk) {
      oldNo = Number(hunk[1]);
      newNo = Number(hunk[2]);
      numbered = true;
      header = false;
      lines.push({ kind: 'hunk', text: hunk[3].trim() });
      continue;
    }
    if (raw.startsWith('*** ')) {
      if (!/^\*\*\* (Begin|End) Patch/.test(raw)) lines.push({ kind: 'file', text: raw.slice(4) });
      header = false;
      continue;
    }
    if (raw.startsWith('@@')) {
      header = false;
      lines.push({ kind: 'hunk', text: raw.replace(/^@@\s*/, '').replace(/\s*@@$/, '') });
      continue;
    }
    header = false;
    if (raw.startsWith('+')) {
      add++;
      lines.push({ kind: 'add', text: raw.slice(1), no: numbered ? newNo++ : undefined });
    } else if (raw.startsWith('-')) {
      del++;
      lines.push({ kind: 'del', text: raw.slice(1), no: numbered ? oldNo++ : undefined });
    } else if (raw.startsWith(' ')) {
      lines.push({ kind: 'ctx', text: raw.slice(1), no: numbered ? newNo : undefined });
      if (numbered) {
        oldNo++;
        newNo++;
      }
    } else if (raw !== '') {
      lines.push({ kind: 'ctx', text: raw });
    }
  }
  // A context line that is only the end of the last line says nothing.
  while (lines.length && lines[lines.length - 1].kind === 'ctx' && lines[lines.length - 1].text === '') lines.pop();
  return { lines, add, del };
}

type Input = Record<string, unknown>;

function parseInput(input: string | undefined): Input | null {
  if (!input) return null;
  try {
    const value: unknown = JSON.parse(input);
    return value && typeof value === 'object' && !Array.isArray(value) ? (value as Input) : null;
  } catch {
    return null; // cut short: the app keeps only the start of a long input
  }
}

const signed = (text: string, sign: string) => text.replace(/\r/g, '').split('\n').map((line) => sign + line).join('\n');

/** The change a tool makes, from what it says it did or, before that, from its input. */
function diffOf(part: Part, input: Input | null): string {
  if (part.diff) return part.diff;
  if (!input) return '';
  const name = (part.tool ?? '').toLowerCase();
  const str = (v: unknown) => (typeof v === 'string' ? v : null);
  if (name === 'edit' && str(input.oldString) !== null && str(input.newString) !== null) {
    return `${signed(str(input.oldString)!, '-')}\n${signed(str(input.newString)!, '+')}`;
  }
  if (name === 'multiedit' && Array.isArray(input.edits)) {
    return (input.edits as Input[])
      .filter((e) => str(e?.oldString) !== null && str(e?.newString) !== null)
      .map((e) => `@@\n${signed(str(e.oldString)!, '-')}\n${signed(str(e.newString)!, '+')}`)
      .join('\n');
  }
  if (name === 'write' && str(input.content) !== null) return signed(str(input.content)!, '+');
  if (name === 'apply_patch' || name === 'patch') return str(input.patchText) ?? str(input.patch) ?? '';
  return '';
}

const maxDiffLines = 600;

export function DiffView({ text, title }: { text: string; title?: string }) {
  const t = useT();
  const { lines, add, del } = useMemo(() => parseDiff(text), [text]);
  const shown = lines.slice(0, maxDiffLines);
  return (
    <div className="diff">
      <div className="diff-head">
        <span className="diff-title">{title ?? ''}</span>
        <DiffStat add={add} del={del} />
        <CopyButton text={text} />
      </div>
      <div className="diff-body">
        {shown.map((line, i) =>
          line.kind === 'hunk' || line.kind === 'file' ? (
            <div key={i} className={`dl ${line.kind}`}><span className="ln">⋯</span><span className="dt">{line.text}</span></div>
          ) : (
            <div key={i} className={`dl ${line.kind}`}>
              <span className="ln">{line.no ?? ''}</span>
              <span className="sign">{line.kind === 'add' ? '+' : line.kind === 'del' ? '-' : ' '}</span>
              <span className="dt">{line.text}</span>
            </div>
          ),
        )}
        {lines.length > shown.length && <div className="dl more">{t('diffMore', { count: String(lines.length - shown.length) })}</div>}
      </div>
    </div>
  );
}

function DiffStat({ add, del }: { add: number; del: number }) {
  if (!add && !del) return null;
  return (
    <span className="diff-stat">
      {add > 0 && <span className="plus">+{add}</span>}
      {del > 0 && <span className="minus">−{del}</span>}
    </span>
  );
}

// --- small pieces ---

export function CopyButton({ text }: { text: string }) {
  const t = useT();
  const [done, setDone] = useState(false);
  return (
    <button
      type="button" className="icon-btn sm copy-btn" title={t('copy')}
      onClick={(e) => {
        e.stopPropagation();
        void copyText(text).then((ok) => {
          setDone(ok);
          setTimeout(() => setDone(false), 1600);
        });
      }}
    >
      {done ? <IconCheck size={14} /> : <IconCopy size={14} />}
    </button>
  );
}

function Block({ label, text, className }: { label?: string; text: string; className?: string }) {
  return (
    <div className={`tool-block${className ? ` ${className}` : ''}`}>
      {label && <div className="tool-label">{label}</div>}
      <div className="tool-pre">
        <pre>{text}</pre>
        <CopyButton text={text} />
      </div>
    </div>
  );
}

function StateMark({ status, stale }: { status?: string; stale: boolean }) {
  if (status === 'completed') return <IconCheck size={14} />;
  if (status === 'error') return <IconX size={14} />;
  // A call left pending by a turn that is over will never finish.
  if ((status === 'pending' || status === 'running') && !stale) return <Spinner size={12} />;
  return null;
}

export function TodoList({ todos }: { todos: Todo[] }) {
  return (
    <ul className="todos">
      {todos.map((todo, i) => (
        <li key={i} className={`todo ${todo.status}`}>
          <span className="todo-mark">
            {todo.status === 'completed' ? <IconCheck size={12} /> : todo.status === 'cancelled' ? <IconX size={12} /> : null}
          </span>
          <span className="todo-text">{todo.content}</span>
        </li>
      ))}
    </ul>
  );
}

const done = (todos: Todo[]) => todos.filter((x) => x.status === 'completed').length;

/** The agent's to-do list as it stands at the end of a turn's work, shown open. */
export function TodoCard({ part }: { part: Part }) {
  const t = useT();
  const todos = part.todos ?? [];
  return (
    <div className="todo-card">
      <div className="todo-head">
        <IconList size={15} />
        <span>{t('toolTodo')}</span>
        <span className="todo-count">{t('todoProgress', { done: String(done(todos)), total: String(todos.length) })}</span>
      </div>
      <TodoList todos={todos} />
    </div>
  );
}

function SubtaskSteps({ steps, stale }: { steps: Step[]; stale: boolean }) {
  const label = useToolLabel();
  return (
    <ul className="substeps">
      {steps.map((step, i) => (
        <li key={i}>
          <span className="tool-state"><StateMark status={step.status} stale={stale} /></span>
          <span className="substep-name">{label(step.tool)}</span>
          <span className="substep-title">{step.title}</span>
        </li>
      ))}
    </ul>
  );
}

// --- one tool call ---

function ToolDetail({ part, input, diff, stale }: { part: Part; input: Input | null; diff: string; stale: boolean }) {
  const t = useT();
  const name = (part.tool ?? '').toLowerCase();
  const active = (part.status === 'pending' || part.status === 'running') && !stale;
  const output = part.output || (active ? '' : t('noOutput'));

  if (part.todos?.length) return <div className="tool-body"><TodoList todos={part.todos} /></div>;
  if (name === 'task') {
    const kind = typeof input?.subagent_type === 'string' ? input.subagent_type : '';
    return (
      <div className="tool-body">
        {kind && <div className="tool-label">{t('subagent', { kind })}</div>}
        {part.steps && part.steps.length > 0 && <SubtaskSteps steps={part.steps} stale={stale} />}
        {part.output && <div className="subtask-result"><Markdown text={part.output} streaming={false} /></div>}
      </div>
    );
  }
  if (diff) {
    return (
      <div className="tool-body">
        <DiffView text={diff} title={part.summary} />
        {part.status === 'error' && part.output && <Block text={part.output} className="failed" />}
      </div>
    );
  }
  if ((name === 'bash' || name === 'shell') && typeof input?.command === 'string') {
    return (
      <div className="tool-body">
        <Block text={`$ ${input.command}`} className="command" />
        {output && <Block text={output} />}
      </div>
    );
  }
  return (
    <div className="tool-body">
      {input && Object.keys(input).length > 0 && <Fields input={input} />}
      {!input && part.input && <Block label={t('toolInput')} text={part.input} />}
      {output && <Block label={t('toolOutput')} text={output} />}
    </div>
  );
}

/** A tool's input as names and values: what a model passes is mostly short strings. */
function Fields({ input }: { input: Input }) {
  return (
    <dl className="fields">
      {Object.entries(input).map(([key, value]) => {
        const text = typeof value === 'string' ? value : JSON.stringify(value, null, 2);
        const long = text.length > 120 || text.includes('\n');
        return (
          <div key={key} className={`field-row${long ? ' long' : ''}`}>
            <dt>{key}</dt>
            <dd>{long ? <pre>{text}</pre> : text}</dd>
          </div>
        );
      })}
    </dl>
  );
}

/** One tool call: what it is and its state on one line, what went in and came out when opened. */
/** The tools that write a file, by its path in the input. */
const WRITES = new Set(['write', 'edit', 'multiedit']);

export function ToolRow({ part, stale, nested }: { part: Part; stale: boolean; nested?: boolean }) {
  const label = useToolLabel();
  const t = useT();
  const agent = useStore((s) => s.agent);
  const [open, setOpen] = useState(false);
  const input = useMemo(() => parseInput(part.input), [part.input]);
  const diff = useMemo(() => diffOf(part, input), [part, input]);
  const stat = useMemo(() => (diff ? parseDiff(diff) : null), [diff]);
  const todos = part.todos;
  let summary = part.summary || part.title || '';
  if (todos?.length) summary = t('todoProgress', { done: String(done(todos)), total: String(todos.length) });
  else if (part.tool === 'task' && part.steps?.length) summary = `${summary} · ${stepsText(t, part.steps.length)}`;
  // A file the step wrote opens in the preview panel.
  const written = part.status === 'completed' && WRITES.has(part.tool ?? '') && typeof input?.filePath === 'string' ? input.filePath : '';
  const file = written.startsWith('/workspace/') ? written : '';
  return (
    <div className={`tool${open ? ' open' : ''}${part.status === 'error' ? ' failed' : ''}${nested ? ' nested' : ''}${file ? ' has-file' : ''}`}>
      <button type="button" className="tool-head" onClick={() => setOpen(!open)} title={part.tool}>
        <span className="tool-icon">{toolIcon(part.tool ?? '')}</span>
        <span className="tool-name">{label(part.tool ?? '')}</span>
        <span className="tool-summary">{summary}</span>
        {stat && <DiffStat add={stat.add} del={stat.del} />}
        <span className="tool-state"><StateMark status={part.status} stale={stale} /></span>
        <span className="chev"><IconChevron size={14} /></span>
      </button>
      {file && (
        <button
          type="button" className="icon-btn sm tool-file" title={t('previewOpenFile')} data-action="tool-preview"
          onClick={() => void showPreview({ kind: 'file', agent, path: file })}
        >
          <IconFile size={14} />
        </button>
      )}
      {open && <ToolDetail part={part} input={input} diff={diff} stale={stale} />}
    </div>
  );
}

function stepsText(t: ReturnType<typeof useT>, count: number) {
  return count === 1 ? t('stepOne') : t('steps', { count: String(count) });
}

// --- thinking ---

export function Reasoning({ text, open, nested }: { text: string; open: boolean; nested?: boolean }) {
  const t = useT();
  const [shown, setShown] = useState<boolean | null>(null); // null: follow `open`
  const visible = shown ?? open;
  return (
    <div className={`reasoning${visible ? ' open' : ''}${nested ? ' nested' : ''}`}>
      <button type="button" className="reasoning-head" onClick={() => setShown(!visible)}>
        <IconBrain size={15} />
        <span>{t('reasoning')}</span>
        <span className="chev"><IconChevron size={14} /></span>
      </button>
      {visible && <div className="reasoning-body">{text}</div>}
    </div>
  );
}

// --- a run of steps ---

/**
 * Several steps in a row, folded into one line. While the agent is in the
 * middle of them (`active`) the line says what it is doing and the steps show;
 * once it has moved on they fold away, unless the user opened them.
 */
export function WorkGroup({ parts, active, stale }: { parts: Part[]; active: boolean; stale: boolean }) {
  const t = useT();
  const label = useToolLabel();
  const [open, setOpen] = useState<boolean | null>(null); // null: follow `active`
  const visible = open ?? active;
  const tools = parts.filter((p) => p.type === 'tool');
  const failed = tools.filter((p) => p.status === 'error').length;
  // The run is drawn again with every word of a reply; its changes are read
  // again only when one of its tools has moved on.
  const changed = tools.map((p) => `${p.id}:${p.status}:${p.diff?.length ?? 0}:${p.input?.length ?? 0}`).join(' ');
  const change = useMemo(() => {
    let add = 0;
    let del = 0;
    for (const p of tools) {
      const diff = diffOf(p, parseInput(p.input));
      if (!diff) continue;
      const stat = parseDiff(diff);
      add += stat.add;
      del += stat.del;
    }
    return { add, del };
  }, [changed]); // eslint-disable-line react-hooks/exhaustive-deps

  const last = parts[parts.length - 1];
  let headline = tools.length ? stepsText(t, tools.length) : t('reasoning');
  if (active) {
    headline = last.type === 'tool' ? `${label(last.tool ?? '')} ${last.summary || last.title || ''}`.trim() : t('thinking');
  }
  return (
    <div className={`work${visible ? ' open' : ''}${active ? ' active' : ''}`}>
      <button type="button" className="work-head" onClick={() => setOpen(!visible)}>
        <span className="work-icon">{active ? <Spinner size={12} /> : <IconTool size={14} />}</span>
        <span className="work-title">{headline}</span>
        {failed > 0 && <span className="work-failed">{t('stepsFailed', { count: String(failed) })}</span>}
        <DiffStat add={change.add} del={change.del} />
        <span className="chev"><IconChevron size={14} /></span>
      </button>
      {visible && (
        <div className="work-steps">
          {parts.map((p, i) =>
            p.type === 'reasoning'
              ? <Reasoning key={p.id} text={p.text ?? ''} open={active && i === parts.length - 1} nested />
              : <ToolRow key={p.id} part={p} stale={stale} nested />,
          )}
        </div>
      )}
    </div>
  );
}
