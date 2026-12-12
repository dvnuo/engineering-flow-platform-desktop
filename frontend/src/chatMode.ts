import type { Message, QuestionRequest } from './api/chat';

export type ChatMode = 'plan' | 'build';

export interface PlanArtifact {
  /** Identifies the turn or file version so auto-open triggers once per plan update. */
  key: string;
  /** Guest path inside the sandbox (/workspace/.opencode/plans/...). */
  path: string;
  /** Assistant reply text to seed the plan file when the model replied inline. */
  fallbackText: string;
  /** Short title read from the first Markdown heading or filename. */
  title: string;
  /** Estimated line count for the plan card. */
  lines: number;
  /** True when OpenCode wrote a .opencode/plans/*.md file directly. */
  fromFile: boolean;
}

export interface PlanSection {
  id: string;
  heading: string;
  startLine: number;
  endLine: number;
  body: string;
}

export interface ProposedCodeBlock {
  id: string;
  sectionId: string;
  /** Resolved guest path in /workspace/... when a target file was identified. */
  path: string;
  lang: string;
  code: string;
  rawFence: string;
  isExplicitDiff: boolean;
}

export type SectionSegment =
  | { kind: 'markdown'; text: string }
  | { kind: 'proposal'; proposal: ProposedCodeBlock };

/** Recover the primary agent from history, including native tool transitions. */
export function historyMode(messages: Message[]): ChatMode {
  for (let i = messages.length - 1; i >= 0; i--) {
    const m = messages[i];
    for (let j = m.parts.length - 1; j >= 0; j--) {
      const p = m.parts[j];
      if (p.type !== 'tool' || p.status !== 'completed') continue;
      if (p.tool === 'plan_exit') return 'build';
      if (p.tool === 'plan_enter') return 'plan';
    }
    if (m.agent === 'plan' || m.agent === 'build') return m.agent;
  }
  return 'build';
}

function safePlanBase(raw: string): string {
  const base = raw.trim().replace(/\\/g, '/').split('/').pop() ?? '';
  const cleaned = base.replace(/[^A-Za-z0-9._-]/g, '').replace(/^\.+|\.+$/g, '');
  if (!cleaned) return 'plan.md';
  return /\.md$/i.test(cleaned) ? cleaned : `${cleaned}.md`;
}

/** True when a path refers to an OpenCode plan Markdown file. */
export function isPlanFilePath(path: string | undefined): boolean {
  if (!path) return false;
  const norm = path.trim().replace(/\\/g, '/');
  return (
    norm.startsWith('.opencode/plans/') ||
    norm.includes('/.opencode/plans/') ||
    norm.includes('/.local/share/opencode/plans/')
  ) && /\.md$/i.test(norm);
}

/** Normalizes any OpenCode plan path to its shared /workspace/.opencode/plans/*.md guest path. */
export function normalizePlanPath(raw: string | undefined, sessionId = ''): string {
  const norm = (raw ?? '').trim().replace(/\\/g, '/');
  if (norm.startsWith('.opencode/plans/') || norm.includes('/.opencode/plans/') || norm.includes('/.local/share/opencode/plans/')) {
    return `/workspace/.opencode/plans/${safePlanBase(norm)}`;
  }
  if (norm.startsWith('/workspace/') && /\.md$/i.test(norm)) {
    return norm;
  }
  return `/workspace/.opencode/plans/${safePlanBase(sessionId || 'plan')}`;
}

function extractToolPlan(summary?: string, input?: string): { path: string; content: string } {
  let path = summary && isPlanFilePath(summary) ? summary.trim() : '';
  let content = '';
  if (input) {
    try {
      const parsed = JSON.parse(input) as { filePath?: string; path?: string; content?: string; newString?: string };
      const candidate = parsed.filePath ?? parsed.path ?? '';
      if (!path && isPlanFilePath(candidate)) path = candidate;
      if (typeof parsed.content === 'string') content = parsed.content;
      else if (typeof parsed.newString === 'string') content = parsed.newString;
    } catch {
      // Ignore truncated JSON input; extract a first Markdown heading if present.
      const m = /"content"\s*:\s*"#+\s+([^"\\]+)/.exec(input);
      if (m?.[1]) content = `# ${m[1]}`;
    }
  }
  return { path, content };
}

export function extractPlanTitle(text: string): string {
  for (const line of text.split(/\r?\n/)) {
    const m = /^#{1,3}\s+(.+?)\s*$/.exec(line.trim());
    if (m?.[1]) return m[1].replace(/[`*_~]/g, '').trim();
  }
  return 'Implementation Plan';
}

function looksLikeStructuredPlan(text: string): boolean {
  const trimmed = text.trim();
  if (trimmed.length < 80) return false;
  const hasHeading = /^#{1,4}\s+\S/m.test(trimmed);
  const listMatches = trimmed.match(/^[ \t]*(?:\d+\.|[-*])\s+\S/gm);
  return hasHeading || (listMatches !== null && listMatches.length >= 2);
}

/**
 * Inspects one turn (a user message and its assistant replies) and returns its
 * plan artifact when the turn wrote a plan file, called plan_exit, or finished
 * a structured Plan-mode response.
 */
export function planArtifactOfTurn(
  user: Message | undefined,
  replies: Message[],
  sessionId = '',
  questions: QuestionRequest[] = [],
): PlanArtifact | null {
  if (replies.length === 0) return null;
  const isPlanTurn = user?.agent === 'plan' || replies.some((m) => m.agent === 'plan');
  let filePath = '';
  let filePartId = '';
  let toolContent = '';
  let hasPlanExit = false;

  for (const m of replies) {
    for (const p of m.parts) {
      if (p.type !== 'tool') continue;
      if ((p.tool === 'write' || p.tool === 'edit') && p.status === 'completed') {
        const found = extractToolPlan(p.summary, p.input);
        if (found.path) {
          filePath = found.path;
          filePartId = p.id;
          if (found.content) toolContent = found.content;
        }
      }
      if (p.tool === 'plan_exit' && (p.status === 'running' || p.status === 'completed' || p.status === 'pending')) {
        hasPlanExit = true;
        filePartId = p.id;
      }
    }
  }

  for (const q of questions) {
    for (const item of q.questions) {
      const m = /^Plan at ([^\s]+) is complete\./.exec(item.text.trim());
      if (m?.[1]) {
        filePath = m[1];
        hasPlanExit = true;
      }
    }
  }

  const replyText = replies
    .flatMap((m) => m.parts.filter((p) => p.type === 'text' && p.text).map((p) => p.text!.trim()))
    .filter(Boolean)
    .join('\n\n');

  const last = replies[replies.length - 1];
  const turnCompleted = !!last && last.completed > 0 && !last.error;
  const askingClarification = questions.length > 0 && !hasPlanExit;

  if (filePath || hasPlanExit) {
    const path = normalizePlanPath(filePath, sessionId || last.id);
    const seed = toolContent || replyText;
    const lines = seed ? seed.split(/\r?\n/).length : 0;
    return {
      key: `${last.id}:${filePartId || path}`,
      path,
      fallbackText: seed,
      title: extractPlanTitle(seed),
      lines,
      fromFile: true,
    };
  }

  if (isPlanTurn && turnCompleted && !askingClarification && looksLikeStructuredPlan(replyText)) {
    const path = normalizePlanPath('', sessionId || user?.id || last.id);
    const lines = replyText.split(/\r?\n/).length;
    return {
      key: `${last.id}:reply`,
      path,
      fallbackText: replyText,
      title: extractPlanTitle(replyText),
      lines,
      fromFile: false,
    };
  }

  return null;
}

/** Splits a Markdown plan into heading-delimited sections while keeping code fences intact. */
export function splitPlanSections(markdown: string): PlanSection[] {
  const lines = markdown.replace(/\r\n?/g, '\n').split('\n');
  const sections: PlanSection[] = [];
  let fence = '';
  let currentHeading = '';
  let currentStart = 1;
  let currentLines: string[] = [];

  const flush = (endLine: number) => {
    const body = currentLines.join('\n').trim();
    if (!body && !currentHeading) return;
    const index = sections.length + 1;
    sections.push({
      id: `sec-${index}-${currentStart}`,
      heading: currentHeading || (index === 1 ? 'Overview' : `Section ${index}`),
      startLine: currentStart,
      endLine,
      body: currentLines.join('\n'),
    });
  };

  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    const lineNo = i + 1;
    const fenceMatch = /^(`{3,}|~{3,})/.exec(line.trim());
    if (fenceMatch) {
      if (!fence) fence = fenceMatch[1][0];
      else if (line.trim().startsWith(fence.repeat(3))) fence = '';
    }
    const headingMatch = !fence ? /^(#{1,4})\s+(.+?)\s*$/.exec(line) : null;
    if (headingMatch) {
      if (currentLines.length > 0 && (currentHeading || currentLines.join('').trim())) {
        flush(lineNo - 1);
      }
      currentHeading = headingMatch[2].replace(/[`*_~]/g, '').trim();
      currentStart = lineNo;
      currentLines = [line];
    } else {
      currentLines.push(line);
    }
  }
  flush(lines.length);
  return sections;
}

/**
 * Computes a unified diff (with 3 lines of context per hunk) between two
 * versions of a plan or snippet so DiffView can render before/after changes.
 */
export function computePlanDiff(before: string, after: string, contextLines = 3): string {
  const a = before.replace(/\r\n?/g, '\n').split('\n');
  const b = after.replace(/\r\n?/g, '\n').split('\n');
  if (before.replace(/\r\n?/g, '\n') === after.replace(/\r\n?/g, '\n')) return '';

  const n = a.length;
  const m = b.length;
  type Op = { kind: 'ctx' | 'del' | 'add'; text: string; oldNo: number; newNo: number };
  let ops: Op[] = [];

  // Use full LCS matrix for typical plan sizes; fall back to prefix/suffix diff for very large files.
  if (n * m <= 250_000) {
    const dp = new Uint16Array((n + 1) * (m + 1));
    const width = m + 1;
    for (let i = n - 1; i >= 0; i--) {
      for (let j = m - 1; j >= 0; j--) {
        dp[i * width + j] = a[i] === b[j]
          ? dp[(i + 1) * width + (j + 1)] + 1
          : Math.max(dp[(i + 1) * width + j], dp[i * width + (j + 1)]);
      }
    }
    let i = 0;
    let j = 0;
    while (i < n && j < m) {
      if (a[i] === b[j]) {
        ops.push({ kind: 'ctx', text: a[i], oldNo: i + 1, newNo: j + 1 });
        i++;
        j++;
      } else if (dp[(i + 1) * width + j] >= dp[i * width + (j + 1)]) {
        ops.push({ kind: 'del', text: a[i], oldNo: i + 1, newNo: j + 1 });
        i++;
      } else {
        ops.push({ kind: 'add', text: b[j], oldNo: i + 1, newNo: j + 1 });
        j++;
      }
    }
    while (i < n) {
      ops.push({ kind: 'del', text: a[i], oldNo: i + 1, newNo: m + 1 });
      i++;
    }
    while (j < m) {
      ops.push({ kind: 'add', text: b[j], oldNo: n + 1, newNo: j + 1 });
      j++;
    }
  } else {
    let start = 0;
    while (start < n && start < m && a[start] === b[start]) {
      ops.push({ kind: 'ctx', text: a[start], oldNo: start + 1, newNo: start + 1 });
      start++;
    }
    let endA = n - 1;
    let endB = m - 1;
    const tail: Op[] = [];
    while (endA >= start && endB >= start && a[endA] === b[endB]) {
      tail.unshift({ kind: 'ctx', text: a[endA], oldNo: endA + 1, newNo: endB + 1 });
      endA--;
      endB--;
    }
    for (let i = start; i <= endA; i++) ops.push({ kind: 'del', text: a[i], oldNo: i + 1, newNo: start + 1 });
    for (let j = start; j <= endB; j++) ops.push({ kind: 'add', text: b[j], oldNo: endA + 1, newNo: j + 1 });
    ops = ops.concat(tail);
  }

  const changedIndices: number[] = [];
  for (let idx = 0; idx < ops.length; idx++) {
    if (ops[idx].kind !== 'ctx') changedIndices.push(idx);
  }
  if (changedIndices.length === 0) return '';

  const hunks: Array<[number, number]> = [];
  for (const idx of changedIndices) {
    const start = Math.max(0, idx - contextLines);
    const end = Math.min(ops.length - 1, idx + contextLines);
    const prev = hunks[hunks.length - 1];
    if (prev && start <= prev[1] + 1) {
      prev[1] = Math.max(prev[1], end);
    } else {
      hunks.push([start, end]);
    }
  }

  const out: string[] = [];
  for (const [start, end] of hunks) {
    const slice = ops.slice(start, end + 1);
    const oldStart = slice.find((op) => op.kind !== 'add')?.oldNo ?? slice[0].oldNo;
    const newStart = slice.find((op) => op.kind !== 'del')?.newNo ?? slice[0].newNo;
    const oldCount = slice.filter((op) => op.kind !== 'add').length;
    const newCount = slice.filter((op) => op.kind !== 'del').length;
    out.push(`@@ -${oldStart},${oldCount} +${newStart},${newCount} @@`);
    for (const op of slice) {
      const prefix = op.kind === 'add' ? '+' : op.kind === 'del' ? '-' : ' ';
      out.push(`${prefix}${op.text}`);
    }
  }
  return out.join('\n');
}

export function diffStatsOf(diffText: string): { add: number; del: number } {
  if (!diffText) return { add: 0, del: 0 };
  let add = 0;
  let del = 0;
  for (const line of diffText.split('\n')) {
    if (line.startsWith('+') && !line.startsWith('+++')) add++;
    else if (line.startsWith('-') && !line.startsWith('---')) del++;
  }
  return { add, del };
}

const SHELL_LANGS = new Set(['bash', 'sh', 'zsh', 'shell', 'console', 'powershell', 'ps1', 'cmd', 'bat', 'text', 'plaintext']);
const NON_CODE_LANGS = new Set(['mermaid', 'csv', 'tsv']);
const FILE_PATH_RE = /(?:\/workspace\/[A-Za-z0-9._/-]+\.[A-Za-z0-9]+|(?:[A-Za-z0-9._-]+\/)*[A-Za-z0-9._-]+\.(?:py|go|ts|tsx|js|jsx|mjs|cjs|json|ya?ml|toml|ini|cfg|conf|html?|css|scss|sql|java|kt|rs|c|cc|cpp|h|hpp|cs|sh|ps1|xml|gradle|properties|md))\b/g;

function collectWorkspacePaths(markdown: string): string[] {
  const found = new Set<string>();
  const matches = markdown.match(/\/workspace\/[A-Za-z0-9._/-]+/g) ?? [];
  for (const raw of matches) {
    const clean = raw.replace(/[),.:;'"`]+$/, '');
    if (clean.length > '/workspace/'.length && !isPlanFilePath(clean)) found.add(clean);
  }
  return [...found];
}

function resolveGuestPath(candidate: string, workspacePaths: string[]): string {
  const clean = candidate.trim().replace(/^['"`(]+|['"`),.:;]+$/g, '').replace(/\\/g, '/');
  if (!clean || isPlanFilePath(clean)) return '';
  if (clean.startsWith('/workspace/')) return clean;
  const rel = clean.replace(/^\.\//, '');
  // Match against any full /workspace/... path mentioned in the plan.
  for (const full of workspacePaths) {
    if (full === `/workspace/${rel}` || full.endsWith(`/${rel}`)) return full;
  }
  // If the plan mentions a common /workspace/<project>/ directory, resolve relative to it.
  const dirCounts = new Map<string, number>();
  for (const full of workspacePaths) {
    const parts = full.split('/');
    if (parts.length >= 4) {
      const rootDir = `/workspace/${parts[2]}`;
      dirCounts.set(rootDir, (dirCounts.get(rootDir) ?? 0) + 1);
    }
  }
  let bestRoot = '';
  let bestCount = 0;
  for (const [dir, count] of dirCounts) {
    if (count > bestCount) {
      bestRoot = dir;
      bestCount = count;
    }
  }
  if (bestRoot && !rel.startsWith(`${bestRoot.slice('/workspace/'.length)}/`)) {
    return `${bestRoot}/${rel}`;
  }
  return `/workspace/${rel}`;
}

function findLastPathInText(text: string, workspacePaths: string[]): string {
  const matches = [...text.matchAll(FILE_PATH_RE)];
  for (let i = matches.length - 1; i >= 0; i--) {
    const resolved = resolveGuestPath(matches[i][0], workspacePaths);
    if (resolved) return resolved;
  }
  return '';
}

/**
 * Splits a section's Markdown into interleaved prose and proposed code blocks
 * so PlanReview can render before/after file diffs inline and in the Diff tab.
 */
export function splitSectionCodeProposals(
  section: PlanSection,
  fullPlanMarkdown: string,
): SectionSegment[] {
  const workspacePaths = collectWorkspacePaths(fullPlanMarkdown);
  const sectionPath = findLastPathInText(section.heading, workspacePaths);
  const lines = section.body.replace(/\r\n?/g, '\n').split('\n');
  const segments: SectionSegment[] = [];

  let mdLines: string[] = [];
  let inFence = false;
  let fenceChar = '';
  let fenceLen = 0;
  let fenceInfo = '';
  let fenceStartLine = 0;
  let codeLines: string[] = [];
  let proposalCount = 0;

  const flushMd = () => {
    if (mdLines.length > 0) {
      const text = mdLines.join('\n');
      if (text.trim()) segments.push({ kind: 'markdown', text });
      mdLines = [];
    }
  };

  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    const trimmed = line.trim();
    if (!inFence) {
      const m = /^(`{3,}|~{3,})(.*)$/.exec(trimmed);
      if (m) {
        inFence = true;
        fenceChar = m[1][0];
        fenceLen = m[1].length;
        fenceInfo = m[2].trim();
        fenceStartLine = i;
        codeLines = [];
        continue;
      }
      mdLines.push(line);
    } else {
      const closeRe = new RegExp(`^${fenceChar}{${fenceLen},}\\s*$`);
      if (closeRe.test(trimmed)) {
        inFence = false;
        const tokens = fenceInfo.split(/\s+/).filter(Boolean);
        const lang = (tokens[0] ?? '').toLowerCase();
        const isExplicitDiff = lang === 'diff' || lang === 'patch';
        const code = codeLines.join('\n');
        const rawFence = [lines[fenceStartLine], ...codeLines, line].join('\n');

        // Look for a target file path in: fence info, first comment line, recent prose, or section heading.
        let path = '';
        if (tokens.length > 1) path = findLastPathInText(tokens.slice(1).join(' '), workspacePaths);
        if (!path && codeLines.length > 0) {
          const firstLine = codeLines[0].trim();
          if (/^(?:\/\/|#|\/\*|--)\s*/.test(firstLine)) {
            path = findLastPathInText(firstLine, workspacePaths);
          } else if (isExplicitDiff) {
            const headerLines = codeLines.slice(0, 4).join('\n');
            path = findLastPathInText(headerLines, workspacePaths);
          }
        }
        if (!path) {
          const recentProse = mdLines.slice(-8).join('\n');
          path = findLastPathInText(recentProse, workspacePaths);
        }
        if (!path) path = sectionPath;

        const isShellWithoutScript = SHELL_LANGS.has(lang) && !/\.(?:sh|bash|zsh|ps1)$/i.test(path);
        const isNonCode = NON_CODE_LANGS.has(lang);

        if ((isExplicitDiff || (path && !isShellWithoutScript)) && !isNonCode && code.trim()) {
          flushMd();
          proposalCount++;
          segments.push({
            kind: 'proposal',
            proposal: {
              id: `${section.id}-prop-${proposalCount}`,
              sectionId: section.id,
              path,
              lang,
              code,
              rawFence,
              isExplicitDiff,
            },
          });
        } else {
          mdLines.push(rawFence);
        }
      } else {
        codeLines.push(line);
      }
    }
  }

  if (inFence) {
    mdLines.push(lines[fenceStartLine], ...codeLines);
  }
  flushMd();
  return segments;
}

/** Extracts all proposed code blocks across a plan document. */
export function extractProposedCodeBlocks(markdown: string): ProposedCodeBlock[] {
  const sections = splitPlanSections(markdown);
  const out: ProposedCodeBlock[] = [];
  for (const sec of sections) {
    for (const seg of splitSectionCodeProposals(sec, markdown)) {
      if (seg.kind === 'proposal') out.push(seg.proposal);
    }
  }
  return out;
}

const DECL_RE = /^([ \t]*)(?:export\s+)?(?:default\s+)?(?:async\s+)?(def|class|func|function|interface|type)\s+(?:\([^)]+\)\s*)?([A-Za-z_$][A-Za-z0-9_$]*)\b/;
const PLACEHOLDER_LINE_RE = /^[ \t]*(?:(?:#|\/\/|\/\*)\s*\.\.\..*|(?:\.\.\.|…))\s*$/;

function findBlockEnd(lines: string[], startIdx: number, isPythonLike: boolean): number {
  const startLine = lines[startIdx];
  const baseIndent = (/^[ \t]*/.exec(startLine)?.[0] ?? '').length;

  if (!isPythonLike && (startLine.includes('{') || lines[startIdx + 1]?.trim().startsWith('{'))) {
    let depth = 0;
    let seenOpen = false;
    for (let i = startIdx; i < lines.length; i++) {
      for (const ch of lines[i]) {
        if (ch === '{') {
          depth++;
          seenOpen = true;
        } else if (ch === '}') {
          depth--;
        }
      }
      if (seenOpen && depth <= 0) return i;
    }
  }

  let lastContentIdx = startIdx;
  let inSignatureParens = (startLine.match(/\(/g)?.length ?? 0) - (startLine.match(/\)/g)?.length ?? 0);
  for (let i = startIdx + 1; i < lines.length; i++) {
    const raw = lines[i];
    const trimmed = raw.trim();
    if (!trimmed) continue;
    const indent = (/^[ \t]*/.exec(raw)?.[0] ?? '').length;
    if (inSignatureParens > 0) {
      inSignatureParens += (raw.match(/\(/g)?.length ?? 0) - (raw.match(/\)/g)?.length ?? 0);
      lastContentIdx = i;
      continue;
    }
    if (indent > baseIndent) {
      lastContentIdx = i;
      continue;
    }
    break;
  }
  return lastContentIdx;
}

function spliceProposalIntoFile(orig: string, prop: string, lang: string): string {
  const origLines = orig.split('\n');
  let propLines = prop.split('\n');

  // Strip a leading file-path comment if the snippet starts with one not in orig.
  if (propLines.length > 1 && /^(?:\/\/|#)\s*(?:\/workspace\/|[A-Za-z0-9._/-]+\.[A-Za-z0-9]+)/.test(propLines[0].trim()) &&
      origLines[0]?.trim() !== propLines[0].trim()) {
    propLines = propLines.slice(1);
  }

  // If the snippet contains `...` / `# ... existing code ...` placeholders, apply each non-placeholder chunk.
  if (propLines.some((l) => PLACEHOLDER_LINE_RE.test(l))) {
    const chunks: string[][] = [];
    let cur: string[] = [];
    for (const l of propLines) {
      if (PLACEHOLDER_LINE_RE.test(l)) {
        if (cur.length > 0) chunks.push(cur);
        cur = [];
      } else {
        cur.push(l);
      }
    }
    if (cur.length > 0) chunks.push(cur);
    let working = orig;
    for (const chunk of chunks) {
      const text = chunk.join('\n').trim();
      if (text) working = spliceProposalIntoFile(working, text, lang);
    }
    return working;
  }

  const firstProp = propLines.find((l) => l.trim().length > 0)?.trim() ?? '';
  const lastProp = [...propLines].reverse().find((l) => l.trim().length > 0)?.trim() ?? '';
  const firstOrig = origLines.find((l) => l.trim().length > 0)?.trim() ?? '';
  const lastOrig = [...origLines].reverse().find((l) => l.trim().length > 0)?.trim() ?? '';

  // Case 1: Full-file replacement (matches top and bottom, or covers most of the file).
  if (firstProp === firstOrig && (lastProp === lastOrig || propLines.length >= origLines.length * 0.7)) {
    return propLines.join('\n');
  }

  // Case 2: Named declaration(s) (def, class, func, function, interface, type).
  const isPythonLike = lang === 'python' || lang === 'py' || (!lang && propLines.some((l) => /^\s*def\s+\w+/.test(l)));
  const propDecls: Array<{ name: string; kind: string }> = [];
  for (const l of propLines) {
    const m = DECL_RE.exec(l);
    if (m) propDecls.push({ kind: m[2], name: m[3] });
  }

  if (propDecls.length > 0) {
    let firstMatchStart = -1;
    let lastMatchEnd = -1;
    for (const decl of propDecls) {
      for (let i = 0; i < origLines.length; i++) {
        const m = DECL_RE.exec(origLines[i]);
        if (m && m[2] === decl.kind && m[3] === decl.name) {
          if (firstMatchStart < 0) firstMatchStart = i;
          lastMatchEnd = Math.max(lastMatchEnd, findBlockEnd(origLines, i, isPythonLike));
          break;
        }
      }
    }
    if (firstMatchStart >= 0 && lastMatchEnd >= firstMatchStart) {
      return [
        ...origLines.slice(0, firstMatchStart),
        ...propLines,
        ...origLines.slice(lastMatchEnd + 1),
      ].join('\n');
    }
    // New function/class being added to an existing file.
    if (propLines.length < origLines.length * 0.85) {
      return `${origLines.join('\n')}\n\n${propLines.join('\n')}`;
    }
  }

  // Case 3: Anchor line span match inside the file.
  if (firstProp.length >= 4) {
    const startIdx = origLines.findIndex((l) => l.trim() === firstProp);
    if (startIdx >= 0) {
      let endIdx = -1;
      if (lastProp.length >= 1) {
        for (let i = startIdx; i < Math.min(origLines.length, startIdx + propLines.length * 2 + 15); i++) {
          if (origLines[i].trim() === lastProp) endIdx = i;
        }
      }
      if (endIdx < startIdx) {
        endIdx = Math.min(origLines.length - 1, startIdx + propLines.length - 1);
      }
      return [
        ...origLines.slice(0, startIdx),
        ...propLines,
        ...origLines.slice(endIdx + 1),
      ].join('\n');
    }
  }

  return propLines.join('\n');
}

/**
 * Computes a unified diff showing what a plan's proposed code block changes
 * relative to the current file content in the project.
 */
export function computeCodeProposalDiff(
  currentFileText: string | null,
  proposal: Pick<ProposedCodeBlock, 'code' | 'lang' | 'isExplicitDiff'>,
): string {
  const code = proposal.code.replace(/\r\n?/g, '\n').trimEnd();
  if (!code) return '';
  if (proposal.isExplicitDiff || /^@@ -\d+/m.test(code) || /^diff --git /m.test(code)) {
    return /^@@ /m.test(code) ? code : `@@ -1 +1 @@\n${code}`;
  }
  if (currentFileText === null || currentFileText === '') {
    return computePlanDiff('', code, 3);
  }
  const orig = currentFileText.replace(/\r\n?/g, '\n').trimEnd();
  if (orig === code) return '';
  const spliced = spliceProposalIntoFile(orig, code, proposal.lang);
  return computePlanDiff(orig, spliced, 3);
}

