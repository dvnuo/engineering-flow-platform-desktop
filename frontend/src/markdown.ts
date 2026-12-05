// Markdown to HTML for assistant text. Raw HTML in the source is escaped, so
// the result is safe to set as innerHTML.

import MarkdownIt from 'markdown-it';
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

md.renderer.rules.fence = (tokens, index) => {
  const token = tokens[index];
  const label = token.info.trim().split(/\s+/)[0] ?? '';
  const language = aliases[label.toLowerCase()] ?? label.toLowerCase();
  let body: string;
  try {
    body = hljs.getLanguage(language)
      ? hljs.highlight(token.content, { language, ignoreIllegals: true }).value
      : escapeHtml(token.content);
  } catch {
    body = escapeHtml(token.content);
  }
  return (
    `<div class="code"><div class="code-head"><span>${escapeHtml(label)}</span>` +
    `<button type="button" class="code-copy" data-copy></button></div>` +
    `<pre><code class="hljs">${body}</code></pre></div>\n`
  );
};

// A wide table scrolls inside its own box instead of stretching the chat.
md.renderer.rules.table_open = () => '<div class="table-wrap"><table>\n';
md.renderer.rules.table_close = () => '</table></div>\n';

// Links open in the system browser; the click is handled by the chat view.
const linkOpen =
  md.renderer.rules.link_open ?? ((tokens, index, options, _env, self) => self.renderToken(tokens, index, options));
md.renderer.rules.link_open = (tokens, index, options, env, self) => {
  tokens[index].attrSet('target', '_blank');
  tokens[index].attrSet('rel', 'noreferrer');
  return linkOpen(tokens, index, options, env, self);
};

// A picture in the project folder, as /workspace/... or a path relative to it,
// is not something the page can load: it is drawn without an address and the
// chat view reads it through Go (data-workspace-src). Web addresses are left
// as they are.
const image = md.renderer.rules.image!;
md.renderer.rules.image = (tokens, index, options, env, self) => {
  const token = tokens[index];
  const guest = workspacePath(String(token.attrGet('src') ?? ''));
  if (!guest) return image(tokens, index, options, env, self);
  const alt = self.renderInlineAsText(token.children ?? [], options, env);
  return `<img data-workspace-src="${escapeHtml(guest)}" alt="${escapeHtml(alt)}">`;
};

/** The path in the sandbox a picture's address names, or '' when it is not one in the project folder. */
export function workspacePath(src: string): string {
  let path = src.trim();
  try {
    path = decodeURI(path); // markdown-it percent-encodes what is not ASCII
  } catch {
    return '';
  }
  if (path.startsWith('/workspace/')) return path;
  // Anything with a scheme (https:, data:), an absolute path elsewhere, or an anchor is not.
  if (!path || /^[a-z][a-z0-9+.-]*:/i.test(path) || path.startsWith('/') || path.startsWith('#') || path.startsWith('\\')) return '';
  return `/workspace/${path.replace(/^(\.\/)+/, '')}`;
}

const cache = new Map<string, string>();

export function renderMarkdown(source: string): string {
  const hit = cache.get(source);
  if (hit !== undefined) return hit;
  const html = md.render(source);
  if (cache.size > 400) cache.clear();
  cache.set(source, html);
  return html;
}
