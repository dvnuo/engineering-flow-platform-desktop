// Markdown to HTML for assistant text. Raw HTML in the source is escaped, so
// the result is safe to set as innerHTML. Beyond plain Markdown it draws:
//
//   - math, $...$ and \(...\) in a line, $$...$$ and \[...\] as a block, with KaTeX
//     (which refuses \href and the like: trust is off);
//   - a mermaid block as a diagram, once the reply is written (diagrams.ts);
//   - a csv or tsv block as a table;
//   - an HTML or SVG block with a Preview button, for the preview panel;
//   - a path of the project folder, as a link or in code, as something the
//     preview panel opens (data-file holds its path in the sandbox).

import MarkdownIt, { type StateBlock, type StateInline } from 'markdown-it';
import katex from 'katex';
import 'katex/dist/katex.min.css';
import hljs from 'highlight.js/lib/core';
import bash from 'highlight.js/lib/languages/bash';
import cpp from 'highlight.js/lib/languages/cpp';
import csharp from 'highlight.js/lib/languages/csharp';
import css from 'highlight.js/lib/languages/css';
import diff from 'highlight.js/lib/languages/diff';
import dockerfile from 'highlight.js/lib/languages/dockerfile';
import go from 'highlight.js/lib/languages/go';
import groovy from 'highlight.js/lib/languages/groovy';
import ini from 'highlight.js/lib/languages/ini';
import java from 'highlight.js/lib/languages/java';
import javascript from 'highlight.js/lib/languages/javascript';
import json from 'highlight.js/lib/languages/json';
import kotlin from 'highlight.js/lib/languages/kotlin';
import markdown from 'highlight.js/lib/languages/markdown';
import powershell from 'highlight.js/lib/languages/powershell';
import python from 'highlight.js/lib/languages/python';
import rust from 'highlight.js/lib/languages/rust';
import shell from 'highlight.js/lib/languages/shell';
import sql from 'highlight.js/lib/languages/sql';
import typescript from 'highlight.js/lib/languages/typescript';
import xml from 'highlight.js/lib/languages/xml';
import yaml from 'highlight.js/lib/languages/yaml';
import { cjkFriendly } from './cjk';

const languages = {
  bash, cpp, csharp, css, diff, dockerfile, go, groovy, ini, java, javascript, json, kotlin, markdown,
  powershell, python, rust, shell, sql, typescript, xml, yaml,
};
for (const [name, definition] of Object.entries(languages)) hljs.registerLanguage(name, definition);

const aliases: Record<string, string> = {
  sh: 'bash', zsh: 'bash', console: 'shell', js: 'javascript', jsx: 'javascript', ts: 'typescript', tsx: 'typescript',
  py: 'python', yml: 'yaml', html: 'xml', svg: 'xml', golang: 'go', 'c++': 'cpp', c: 'cpp', cs: 'csharp',
  ps1: 'powershell', toml: 'ini', md: 'markdown', jenkinsfile: 'groovy', docker: 'dockerfile', kt: 'kotlin', rs: 'rust',
};

const md = new MarkdownIt({ html: false, linkify: true, breaks: false });
md.use(cjkFriendly);

const escapeHtml = md.utils.escapeHtml;

/** Code as highlighted HTML, by the name of its language or an alias of it; escaped when it is none known. */
export function highlight(code: string, label: string): string {
  const language = aliases[label.toLowerCase()] ?? label.toLowerCase();
  try {
    if (hljs.getLanguage(language)) return hljs.highlight(code, { language, ignoreIllegals: true }).value;
  } catch {
    // shown as it is
  }
  return escapeHtml(code);
}

/** The most rows a table block of a reply shows. */
const BLOCK_ROWS = 200;

md.renderer.rules.fence = (tokens, index) => {
  const token = tokens[index];
  const label = token.info.trim().split(/\s+/)[0] ?? '';
  const kind = label.toLowerCase();
  const head = (extra = '') =>
    `<div class="code-head"><span>${escapeHtml(label)}</span><span class="code-tools">${extra}` +
    `<button type="button" class="code-copy" data-copy></button></span></div>`;
  // The source stays in the block: it is what Copy copies, and what is shown
  // while a diagram is drawn or when it cannot be.
  const source = (body: string) => `<pre><code class="hljs">${body}</code></pre>`;
  if (kind === 'mermaid') {
    return (
      `<div class="code diagram" data-diagram>${head('<button type="button" class="code-preview" data-preview="mermaid"></button>')}` +
      `<div class="diagram-view"></div>${source(escapeHtml(token.content))}</div>\n`
    );
  }
  if (kind === 'csv' || kind === 'tsv') {
    const rows = parseTable(token.content, kind === 'tsv' ? '\t' : separatorOf(token.content));
    return `<div class="code sheet">${head()}${tableHtml(rows, BLOCK_ROWS)}<pre hidden><code>${escapeHtml(token.content)}</code></pre></div>\n`;
  }
  const page = kind === 'html' || kind === 'htm' ? 'html' : kind === 'svg' ? 'svg' : '';
  const preview = page ? `<button type="button" class="code-preview" data-preview="${page}"></button>` : '';
  return `<div class="code">${head(preview)}${source(highlight(token.content, label))}</div>\n`;
};

// --- tables of comma-separated values ---

/** The separator of comma-separated values: a semicolon where Excel of some languages writes one. */
export function separatorOf(text: string): string {
  const end = text.indexOf('\n');
  const first = end < 0 ? text : text.slice(0, end);
  const count = (c: string) => first.split(c).length - 1;
  if (count('\t') > 0 && count('\t') >= count(',')) return '\t';
  return count(';') > count(',') ? ';' : ',';
}

/** Rows of comma-separated values: quoted fields may hold the separator, quotes doubled and line breaks. */
export function parseTable(text: string, separator: string, limit = Infinity): string[][] {
  const rows: string[][] = [];
  let row: string[] = [];
  let field = '';
  let quoted = false;
  let i = text.charCodeAt(0) === 0xfeff ? 1 : 0;
  for (; i < text.length && rows.length < limit; i++) {
    const c = text[i];
    if (quoted) {
      if (c === '"' && text[i + 1] === '"') {
        field += '"';
        i++;
      } else if (c === '"') quoted = false;
      else field += c;
    } else if (c === '"' && field === '') quoted = true;
    else if (c === separator) {
      row.push(field);
      field = '';
    } else if (c === '\n' || c === '\r') {
      if (c === '\r' && text[i + 1] === '\n') i++;
      row.push(field);
      rows.push(row);
      row = [];
      field = '';
    } else field += c;
  }
  if ((field !== '' || row.length > 0) && rows.length < limit) {
    row.push(field);
    rows.push(row);
  }
  return rows;
}

/** A table of rows, the first its head, at most `limit` rows of the rest. */
export function tableHtml(rows: string[][], limit: number): string {
  if (rows.length === 0) return '';
  const width = Math.max(...rows.slice(0, limit + 1).map((r) => r.length));
  const cells = (row: string[], tag: string) =>
    Array.from({ length: width }, (_, i) => `<${tag}>${escapeHtml(row[i] ?? '')}</${tag}>`).join('');
  const body = rows.slice(1, limit + 1).map((r) => `<tr>${cells(r, 'td')}</tr>`).join('');
  const more = rows.length - 1 > limit ? `<div class="table-more">+${rows.length - 1 - limit}</div>` : '';
  return `<div class="table-wrap"><table><thead><tr>${cells(rows[0], 'th')}</tr></thead><tbody>${body}</tbody></table></div>${more}`;
}

// A wide table scrolls inside its own box instead of stretching the chat.
md.renderer.rules.table_open = () => '<div class="table-wrap"><table>\n';
md.renderer.rules.table_close = () => '</table></div>\n';

// Links open in the system browser, and a link to a file of the project
// folder in the preview panel; the click is handled by the view.
const linkOpen =
  md.renderer.rules.link_open ?? ((tokens, index, options, _env, self) => self.renderToken(tokens, index, options));
md.renderer.rules.link_open = (tokens, index, options, env, self) => {
  const token = tokens[index];
  const file = linkedFile(String(token.attrGet('href') ?? ''), (env as Env).folder);
  if (file) {
    token.attrSet('data-file', file);
    token.attrSet('title', file);
  } else {
    token.attrSet('target', '_blank');
    token.attrSet('rel', 'noreferrer');
  }
  return linkOpen(tokens, index, options, env, self);
};

// Code that names a file of the project folder opens it in the preview panel.
md.renderer.rules.code_inline = (tokens, index) => {
  const text = tokens[index].content;
  const file = codeFile(text);
  if (!file) return `<code>${escapeHtml(text)}</code>`;
  return `<code class="file-ref" data-file="${escapeHtml(file)}" title="${escapeHtml(file)}">${escapeHtml(text)}</code>`;
};

/**
 * The file of the project folder a link leads to: workspace:output/x.pptx
 * (from the project folder), /workspace/..., or a path relative to `folder`.
 */
export function linkedFile(href: string, folder = ROOT): string {
  let path = href.trim();
  if (/^workspace:/i.test(path)) {
    path = path.slice('workspace:'.length).replace(/^\/+/, '');
    folder = ROOT;
    path = path.startsWith('workspace/') ? `/${path}` : path;
  }
  path = path.replace(/[?#].*$/, ''); // a file has no query or anchor
  return path ? workspacePath(path, folder) : '';
}

/** What files are known to be, by their extension: code that ends in one names a file. */
const FILE_EXT =
  /\.(html?|pdf|png|jpe?g|gif|webp|bmp|svg|mp4|webm|mov|mp3|wav|ogg|md|markdown|csv|tsv|xlsx|xlsm|docx|pptx|mmd|mermaid|txt|log|json|ya?ml|xml|toml|ini|go|ts|tsx|js|jsx|mjs|py|java|kt|rs|cs|cpp|cc|h|hpp|sh|ps1|bat|sql|css|scss|groovy|gradle|properties)$/i;

/** The path in the sandbox a piece of code names (src/app.ts, src/app.ts:42, /workspace/...); '' when it names none. */
export function codeFile(text: string): string {
  const path = text.trim().replace(/:\d+(?::\d+)?$/, ''); // a line, and a column
  if (!path || path.length > 260 || /[\s*?<>|"'`$]/.test(path) || !FILE_EXT.test(path)) return '';
  if (path.startsWith('/workspace/')) return path;
  // Not a path elsewhere on the computer, nor an address.
  if (/^([a-z][a-z0-9+.-]*:|[/\\~])/i.test(path)) return '';
  return workspacePath(path);
}

// --- math ---

/** Math as KaTeX draws it; what KaTeX cannot read is shown in its colour for errors, and nothing it reads runs. */
function mathHtml(tex: string, display: boolean): string {
  try {
    return katex.renderToString(tex, { displayMode: display, throwOnError: false, trust: false, strict: 'ignore', maxExpand: 500 });
  } catch {
    return `<code>${escapeHtml(tex)}</code>`;
  }
}

/**
 * Math in a line: $...$, $$...$$, \(...\). A dollar sign opens math only
 * before something other than a space, and closes it only after something
 * other than a space and before no letter or digit, so that prices ($5 and
 * $10) and variables ($HOME/$USER) stay text.
 */
function mathInline(state: StateInline, silent: boolean): boolean {
  const { src, pos, posMax } = state;
  let open: string;
  let close: string;
  if (src.startsWith('\\(', pos)) [open, close] = ['\\(', '\\)'];
  else if (src.startsWith('$$', pos)) [open, close] = ['$$', '$$'];
  else if (src.charCodeAt(pos) === 0x24) [open, close] = ['$', '$'];
  else return false;
  const start = pos + open.length;
  if (open === '$' && (start >= posMax || /\s/.test(src[start]))) return false;
  let end = start;
  for (;;) {
    end = src.indexOf(close, end);
    if (end < 0 || end + close.length > posMax) return false;
    if (src[end - 1] === '\\' && close !== '\\)') {
      end += 1; // an escaped dollar sign is part of the math
      continue;
    }
    // The first dollar sign closes it or nothing does: $HOME/$PATH is no math.
    if (open === '$' && (/\s/.test(src[end - 1]) || /[0-9A-Za-z]/.test(src[end + 1] ?? ''))) return false;
    break;
  }
  if (end === start) return false;
  if (!silent) {
    const token = state.push('math_inline', 'math', 0);
    token.content = src.slice(start, end);
    token.markup = open;
  }
  state.pos = end + close.length;
  return true;
}

/** Math as a block: lines from one that starts with $$ or \[ to one that ends with $$ or \]. */
function mathBlock(state: StateBlock, startLine: number, endLine: number, silent: boolean): boolean {
  if (state.sCount[startLine] - state.blkIndent >= 4) return false;
  const lineOf = (n: number) => state.src.slice(state.bMarks[n] + state.tShift[n], state.eMarks[n]);
  const first = lineOf(startLine);
  const close = first.startsWith('$$') ? '$$' : first.startsWith('\\[') ? '\\]' : '';
  if (!close) return false;
  const rest = first.slice(2).trimEnd();
  let content: string;
  let last = startLine;
  if (rest.endsWith(close)) {
    content = rest.slice(0, -close.length);
  } else if (rest.includes(close)) {
    // $$a$$ and more, or \[1\] as a reference: math in a line, or none, not a block.
    return false;
  } else {
    // Until the line that closes it; one that never comes, as while a reply
    // is being written, leaves the lines as text.
    const lines = [rest];
    for (last = startLine + 1; ; last++) {
      if (last >= endLine) return false;
      const line = lineOf(last).trimEnd();
      if (line.endsWith(close)) {
        lines.push(line.slice(0, -close.length));
        break;
      }
      lines.push(line);
    }
    content = lines.join('\n');
  }
  if (!content.trim()) return false;
  if (silent) return true;
  const token = state.push('math_block', 'math', 0);
  token.block = true;
  token.content = content;
  token.map = [startLine, last + 1];
  state.line = last + 1;
  return true;
}

md.inline.ruler.before('escape', 'math_inline', mathInline);
md.block.ruler.before('fence', 'math_block', mathBlock, { alt: ['paragraph', 'reference', 'blockquote', 'list'] });
md.renderer.rules.math_inline = (tokens, index) => mathHtml(tokens[index].content, tokens[index].markup === '$$');
md.renderer.rules.math_block = (tokens, index) => `<div class="math">${mathHtml(tokens[index].content, true)}</div>\n`;

// A picture in the project folder, as /workspace/... or a path relative to it,
// is not something the page can load: it is drawn without an address and the
// chat view reads it through Go (data-workspace-src). Web addresses are left
// as they are.
const image = md.renderer.rules.image!;
md.renderer.rules.image = (tokens, index, options, env, self) => {
  const token = tokens[index];
  const guest = workspacePath(String(token.attrGet('src') ?? ''), (env as Env).folder);
  if (!guest) return image(tokens, index, options, env, self);
  const alt = self.renderInlineAsText(token.children ?? [], options, env);
  return `<img data-workspace-src="${escapeHtml(guest)}" alt="${escapeHtml(alt)}">`;
};

/** The folder of the project a reply's relative paths start from. */
const ROOT = '/workspace';

/**
 * The path in the sandbox an address names, or '' when it is not one in the
 * project folder. A relative one starts from `folder`: the project folder
 * for a reply, the file's own folder for a Markdown file shown.
 */
export function workspacePath(src: string, folder = ROOT): string {
  let path = src.trim();
  try {
    path = decodeURI(path); // markdown-it percent-encodes what is not ASCII
  } catch {
    return '';
  }
  if (path.startsWith(`${ROOT}/`)) return path;
  // Anything with a scheme (https:, data:), an absolute path elsewhere, or an anchor is not.
  if (!path || /^[a-z][a-z0-9+.-]*:/i.test(path) || path.startsWith('/') || path.startsWith('#') || path.startsWith('\\')) return '';
  const parts = folder.split('/').filter(Boolean);
  for (const part of path.split('/')) {
    if (part === '..') parts.pop();
    else if (part && part !== '.') parts.push(part);
  }
  const joined = `/${parts.join('/')}`;
  return joined.startsWith(`${ROOT}/`) ? joined : ''; // not above the project folder
}

/** What a render is given: the folder relative paths start from. */
type Env = { folder?: string };

const cache = new Map<string, string>();

/** Markdown as HTML; `folder` is where its relative links and pictures start (the project folder by default). */
export function renderMarkdown(source: string, folder = ROOT): string {
  const key = `${folder}\n${source}`;
  const hit = cache.get(key);
  if (hit !== undefined) return hit;
  const env: Env = { folder };
  const html = md.render(source, env);
  if (cache.size > 400) cache.clear();
  cache.set(key, html);
  return html;
}
