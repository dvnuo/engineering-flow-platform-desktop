// The preview panel beside a conversation: a file of the project folder (a
// page, a PDF, a workbook, a document, a picture, text) or a block a reply
// wrote out (a page, a picture, a diagram). Pages, PDFs, pictures and videos
// come from Spark's loopback server in a frame (preview.go); the rest is
// drawn here from what Go read. A file shown is read again when an assistant
// writes it anew.

import { useEffect, useLayoutEffect, useMemo, useRef, useState, type MouseEvent as ReactMouseEvent } from 'react';
import { api, type Preview, type Sheet } from '../api';
import { closePreview, fail, getState, showPreview, useStore, useT, type PreviewState } from '../store';
import { highlight, parseTable, separatorOf } from '../markdown';
import { drawDiagram, fitDiagram } from '../diagrams';
import { IconCopy, IconFile, IconFolder, IconRefresh, IconWindow, IconX } from '../icons';
import { copyText, Spinner } from './Common';
import { Markdown } from './Tools';

/**
 * What a click in a reply asks for beyond following a link: a file of the
 * project folder or a block of the reply in the preview panel. True when it
 * was one of those.
 */
export function previewClick(e: ReactMouseEvent | MouseEvent, agent: string): boolean {
  const target = e.target as HTMLElement;
  const block = target.closest<HTMLElement>('[data-preview]');
  if (block) {
    const lang = block.dataset.preview as 'html' | 'svg' | 'mermaid';
    const text = block.closest('.code')?.querySelector('code')?.textContent ?? '';
    void showPreview({ kind: 'block', lang, text });
    return true;
  }
  const file = target.closest<HTMLElement>('[data-file]');
  if (file?.dataset.file) {
    e.preventDefault();
    void showPreview({ kind: 'file', agent, path: file.dataset.file });
    return true;
  }
  return false;
}

/** How often a file shown is looked at for a new version, in milliseconds. */
const WATCH_EVERY = 2000;

const WIDTH_KEY = 'spark.previewWidth';
const MIN_WIDTH = 300;

function keptWidth(): number {
  const kept = Number(localStorage.getItem(WIDTH_KEY));
  return Number.isFinite(kept) && kept >= MIN_WIDTH ? kept : 520;
}

export function PreviewPanel() {
  const preview = useStore((s) => s.preview);
  const [width, setWidth] = useState(keptWidth);
  const panel = useRef<HTMLElement>(null);
  useWatch(preview);

  // Escape closes the panel when nothing else has it.
  useEffect(() => {
    if (!preview) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented || getState().dialog || document.querySelector('.menu')) return;
      if (!panel.current?.contains(document.activeElement)) return;
      e.preventDefault();
      closePreview();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [preview]);

  if (!preview) return null;

  const drag = (e: ReactMouseEvent) => {
    e.preventDefault();
    const startX = e.clientX;
    const startWidth = panel.current?.offsetWidth ?? width;
    const room = (panel.current?.parentElement?.clientWidth ?? 1200) - 320;
    let latest = startWidth;
    const move = (m: MouseEvent) => {
      latest = Math.max(MIN_WIDTH, Math.min(room, startWidth + startX - m.clientX));
      setWidth(latest);
    };
    const up = () => {
      document.removeEventListener('mousemove', move);
      document.removeEventListener('mouseup', up);
      document.body.classList.remove('resizing');
      localStorage.setItem(WIDTH_KEY, String(Math.round(latest)));
    };
    document.body.classList.add('resizing');
    document.addEventListener('mousemove', move);
    document.addEventListener('mouseup', up);
  };

  return (
    <aside ref={panel} className="preview-panel" style={{ width }} aria-label={preview.shown?.name}>
      <ResizeHandle onMouseDown={drag} />
      <PreviewHead preview={preview} />
      <div className="preview-body">
        <PreviewBody preview={preview} />
      </div>
    </aside>
  );
}

function ResizeHandle({ onMouseDown }: { onMouseDown: (e: ReactMouseEvent) => void }) {
  const t = useT();
  return <div className="preview-resize" title={t('previewResize')} onMouseDown={onMouseDown} />;
}

/** A file shown is read again when it changes in the folder: an assistant wrote it anew. */
function useWatch(preview: PreviewState | null) {
  const source = preview?.source;
  const file = source?.kind === 'file' ? source : null;
  // The version last read, or last tried: one that could not be shown is not read again until it changes.
  const stamp = preview?.stamp ?? '';
  const loading = preview?.loading ?? false;
  useEffect(() => {
    if (!file || loading) return;
    let live = true;
    const look = async () => {
      if (document.visibilityState !== 'visible') return;
      const now = await api.PreviewStamp(file.agent, file.path).catch(() => '');
      if (live && now && now !== stamp) void showPreview(file);
    };
    const timer = setInterval(() => void look(), WATCH_EVERY);
    return () => {
      live = false;
      clearInterval(timer);
    };
  }, [file?.agent, file?.path, stamp, loading]); // eslint-disable-line react-hooks/exhaustive-deps
}

function PreviewHead({ preview }: { preview: PreviewState }) {
  const t = useT();
  const { source, shown } = preview;
  const file = source.kind === 'file' ? source : null;
  const name = shown?.name ?? (file ? file.path.split('/').pop() : '') ?? '';
  const text = shown && ['markdown', 'text', 'csv', 'diagram'].includes(shown.kind) ? shown.text ?? '' : '';
  return (
    <div className="preview-head">
      <IconFile size={14} />
      <div className="preview-name" title={file?.path ?? t('previewOfReply')}>
        <span>{file ? name : t('previewOfReply')}</span>
        {shown && shown.size > 0 && <span className="preview-size">{sizeText(shown.size)}</span>}
      </div>
      {preview.loading && <Spinner />}
      <span className="grow" />
      {text && (
        <button type="button" className="icon-btn" title={t('previewCopy')} onClick={() => void copyText(text)}>
          <IconCopy size={15} />
        </button>
      )}
      {file && (
        <>
          <button type="button" className="icon-btn" title={t('previewRefresh')} data-action="preview-refresh" onClick={() => void showPreview(file)}>
            <IconRefresh size={15} />
          </button>
          {shown?.openable && (
            <button type="button" className="icon-btn" title={t('previewOpenApp')} data-action="preview-open" onClick={() => void api.OpenFile(file.agent, file.path).catch(fail)}>
              <IconWindow size={15} />
            </button>
          )}
          <button type="button" className="icon-btn" title={t('previewReveal')} data-action="preview-reveal" onClick={() => void api.RevealFile(file.agent, file.path).catch(fail)}>
            <IconFolder size={15} />
          </button>
        </>
      )}
      <button type="button" className="icon-btn" title={t('previewClose')} aria-label={t('previewClose')} data-action="preview-close" onClick={closePreview}>
        <IconX size={15} />
      </button>
    </div>
  );
}

function PreviewBody({ preview }: { preview: PreviewState }) {
  const t = useT();
  const { shown, error, source } = preview;
  if (error) return <div className="preview-note error">{error}</div>;
  if (!shown) return <div className="preview-note"><Spinner /> {t('previewLoading')}</div>;
  const agent = source.kind === 'file' ? source.agent : getState().agent;
  const cut = shown.more && shown.kind !== 'sheet' ? <div className="preview-cut">{t('previewCut')}</div> : null;
  switch (shown.kind) {
    case 'page':
      // Its scripts run, sandboxed, with no origin: the server's policy keeps it to its own folder.
      return <iframe key={shown.url} className="preview-frame" src={shown.url} sandbox="allow-scripts" referrerPolicy="no-referrer" title={shown.name} />;
    case 'pdf':
      // The browser's own viewer draws it, which a sandbox would stop.
      return <iframe key={shown.url} className="preview-frame" src={shown.url} referrerPolicy="no-referrer" title={shown.name} />;
    case 'image':
      return <div className="preview-media"><img src={shown.url} alt={shown.name} draggable={false} /></div>;
    case 'video':
      return <div className="preview-media"><video src={shown.url} controls /></div>;
    case 'audio':
      return <div className="preview-media"><audio src={shown.url} controls /></div>;
    case 'markdown':
      return (
        <div className="preview-doc" onClick={(e) => previewClick(e, agent) || followLink(e)}>
          {cut}
          <Markdown text={shown.text ?? ''} streaming={false} agent={agent} folder={folderOf(shown.path)} />
        </div>
      );
    case 'text':
      return <>{cut}<CodeView text={shown.text ?? ''} language={shown.language ?? ''} /></>;
    case 'csv':
      return <>{cut}<CsvView text={shown.text ?? ''} tabs={/\.tsv$/i.test(shown.name)} /></>;
    case 'sheet':
      return <SheetView sheets={shown.sheets ?? []} />;
    case 'docx':
      return <DocView data={shown.data ?? ''} />;
    case 'diagram':
      return <DiagramView text={shown.text ?? ''} />;
    default:
      return <OtherView shown={shown} source={source} />;
  }
}

/** The folder of a file in the sandbox, where its relative links start. */
function folderOf(path: string | undefined): string | undefined {
  return path ? path.slice(0, path.lastIndexOf('/')) || undefined : undefined;
}

/** A link in a document shown: one to a file of the project opens here, one to the web in the browser. */
function followLink(e: ReactMouseEvent) {
  const link = (e.target as HTMLElement).closest<HTMLAnchorElement>('a[href]');
  if (!link) return;
  e.preventDefault();
  const href = link.getAttribute('href') ?? '';
  if (href.startsWith('#')) {
    // A place in the document itself.
    const name = CSS.escape(decodeURIComponent(href.slice(1)));
    link.closest('.preview-body')?.querySelector(`[id="${name}"], [name="${name}"]`)?.scrollIntoView({ block: 'start' });
    return;
  }
  if (/^https?:/i.test(href)) void api.OpenExternal(link.href);
}

function sizeText(size: number): string {
  if (size < 1024) return `${size} B`;
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(size < 10 * 1024 ? 1 : 0)} KB`;
  return `${(size / 1024 / 1024).toFixed(1)} MB`;
}

/** Highlighting a long file would hold the page up; past this it is shown plain. */
const HIGHLIGHT_UP_TO = 200_000;

function CodeView({ text, language }: { text: string; language: string }) {
  const html = useMemo(() => (text.length <= HIGHLIGHT_UP_TO ? highlight(text, language) : escape(text)), [text, language]);
  return (
    <div className="preview-code md">
      <pre><code className="hljs" dangerouslySetInnerHTML={{ __html: html }} /></pre>
    </div>
  );
}

function escape(text: string): string {
  return text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
}

/** How many rows of a table are drawn at first, and with each "show more". */
const ROWS_AT_ONCE = 300;

function CsvView({ text, tabs }: { text: string; tabs: boolean }) {
  const rows = useMemo(() => parseTable(text, tabs ? '\t' : separatorOf(text)), [text, tabs]);
  return <TableView rows={rows} head />;
}

function SheetView({ sheets }: { sheets: Sheet[] }) {
  const t = useT();
  const first = Math.max(0, sheets.findIndex((s) => !s.hidden));
  const [at, setAt] = useState(first);
  const sheet = sheets[at];
  if (!sheet) return <div className="preview-note">{t('previewNone')}</div>;
  return (
    <div className="sheet-view">
      <TableView key={at} rows={sheet.rows} numbered />
      {sheet.more && <div className="preview-cut">{t('previewRowsCut', { count: String(sheet.rows.length) })}</div>}
      {sheets.length > 1 && (
        <div className="sheet-tabs" role="tablist">
          {sheets.map((s, i) => (
            <button
              key={i} type="button" role="tab" aria-selected={i === at} className={`sheet-tab${i === at ? ' on' : ''}${s.hidden ? ' hidden-sheet' : ''}`}
              title={s.hidden ? `${s.name} (${t('previewHidden')})` : s.name} onClick={() => setAt(i)}
            >
              {s.name}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

/** A spreadsheet's column name: A, B, ... Z, AA. */
function columnName(index: number): string {
  let name = '';
  for (let n = index + 1; n > 0; n = Math.floor((n - 1) / 26)) name = String.fromCharCode(65 + ((n - 1) % 26)) + name;
  return name;
}

/** Rows as a table: the first as its head (csv), or numbered with lettered columns as Excel shows a sheet. */
function TableView({ rows, head, numbered }: { rows: string[][]; head?: boolean; numbered?: boolean }) {
  const t = useT();
  const [shown, setShown] = useState(ROWS_AT_ONCE);
  const body = head ? rows.slice(1) : rows;
  const width = useMemo(() => rows.reduce((w, r) => Math.max(w, r.length), 0), [rows]);
  const columns = Array.from({ length: width }, (_, i) => i);
  if (rows.length === 0) return <div className="preview-note" />;
  const left = body.length - shown;
  return (
    <div className="preview-table">
      <table>
        <thead>
          <tr>
            {numbered && <th className="row-no" />}
            {columns.map((i) => <th key={i}>{numbered ? columnName(i) : rows[0][i] ?? ''}</th>)}
          </tr>
        </thead>
        <tbody>
          {body.slice(0, shown).map((row, r) => (
            <tr key={r}>
              {numbered && <th className="row-no">{r + 1}</th>}
              {columns.map((i) => <td key={i}>{row[i] ?? ''}</td>)}
            </tr>
          ))}
        </tbody>
      </table>
      {left > 0 && (
        <button type="button" className="link-btn table-more" onClick={() => setShown(shown + ROWS_AT_ONCE)}>
          {t('previewShowMore', { count: String(Math.min(left, ROWS_AT_ONCE)) })}
        </button>
      )}
    </div>
  );
}

/** A Word document, turned into HTML here (mammoth) and cleaned before it is shown. */
function DocView({ data }: { data: string }) {
  const t = useT();
  const [html, setHtml] = useState<string | null>(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let live = true;
    setHtml(null);
    setFailed(false);
    (async () => {
      const [{ default: mammoth }, { default: DOMPurify }] = await Promise.all([import('mammoth/mammoth.browser.js'), import('dompurify')]);
      const bytes = Uint8Array.from(atob(data), (c) => c.charCodeAt(0));
      const { value } = await mammoth.convertToHtml({ arrayBuffer: bytes.buffer });
      return DOMPurify.sanitize(value, { FORBID_TAGS: ['style'], FORBID_ATTR: ['style'] });
    })().then(
      (clean) => live && setHtml(clean),
      () => live && setFailed(true),
    );
    return () => {
      live = false;
    };
  }, [data]);
  if (failed) return <div className="preview-note error">{t('previewDocFailed')}</div>;
  if (html === null) return <div className="preview-note"><Spinner /> {t('previewLoading')}</div>;
  return <div className="preview-doc md docx" onClick={followLink} dangerouslySetInnerHTML={{ __html: html }} />;
}

function DiagramView({ text }: { text: string }) {
  const t = useT();
  const dark = useStore((s) => s.dark);
  const [svg, setSvg] = useState<string | null>(null);
  const [failed, setFailed] = useState('');
  const view = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => fitDiagram(view.current), [svg]);
  useEffect(() => {
    let live = true;
    setFailed('');
    drawDiagram(text, dark).then(
      (drawn) => live && setSvg(drawn),
      (e: unknown) => live && setFailed(e instanceof Error ? e.message : String(e)),
    );
    return () => {
      live = false;
    };
  }, [text, dark]);
  if (failed) {
    return (
      <>
        <div className="preview-note error" title={failed}>{t('previewDiagramFailed')}</div>
        <CodeView text={text} language="" />
      </>
    );
  }
  if (svg === null) return <div className="preview-note"><Spinner /> {t('previewLoading')}</div>;
  return <div ref={view} className="preview-diagram" dangerouslySetInnerHTML={{ __html: svg }} />;
}

function OtherView({ shown, source }: { shown: Preview; source: PreviewState['source'] }) {
  const t = useT();
  const file = source.kind === 'file' ? source : null;
  const slides = /\.pptx?$/i.test(shown.name);
  return (
    <div className="preview-other">
      <IconFile size={36} />
      <div className="preview-other-name">{shown.name}</div>
      <div className="muted">{slides ? t('previewPptx') : t('previewNone')}</div>
      {file && (
        <div className="preview-other-actions">
          {shown.openable && (
            <button type="button" className="btn small primary" onClick={() => void api.OpenFile(file.agent, file.path).catch(fail)}>
              {t('previewOpenApp')}
            </button>
          )}
          <button type="button" className="btn small" onClick={() => void api.RevealFile(file.agent, file.path).catch(fail)}>
            {t('previewReveal')}
          </button>
        </div>
      )}
    </div>
  );
}

