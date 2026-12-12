// The Preview tab of the panel beside a conversation: a file of the project folder (a
// page, a PDF, a workbook, a document, a picture, text) or a block a reply
// wrote out (a page, a picture, a diagram). Pages, PDFs, pictures and videos
// come from Spark's loopback server in a frame (internal/desktop/preview.go); the rest is
// drawn here from what Go read. A file shown is read again when an assistant
// writes it anew.
//
// What is shown can be taken to this computer: Copy puts it on the clipboard
// in the form that pastes best (text, a table, a document, a picture as a
// PNG; a file that is none of these as the file itself), Download saves a
// copy where the member says, and a right click offers every way there is.

import { useEffect, useLayoutEffect, useMemo, useRef, useState, type MouseEvent as ReactMouseEvent, type RefObject } from 'react';
import { api, type Preview, type Sheet } from '../../api';
import {
  fail, getState, saveCopy, saveDrawn, showPreview, takeCells, takeDocument, takeFile, takePath, takePicture, takeText, useStore, useT,
  type PreviewState, type TakenFile,
} from '../../store';
import { highlight, parseTable, separatorOf } from '../../markdown';
import { diagramPicture, drawDiagram, fitDiagram } from '../../diagrams';
import { pngOf, pngOfSvg } from '../../pictures';
import { IconCopy, IconDownload, IconFile, IconFolder, IconRefresh, IconWindow } from '../../icons';
import { PointMenu, Spinner, type MenuAt, type MenuItem } from '../Common';
import { Markdown } from '../chat/Tools';
import { PastedTextEditor, pasteLabel } from '../chat/PastedText';
import { extractPlanTitle, isPlanFilePath, normalizePlanPath } from '../../chatMode';
import { PlanReview } from './PlanReview';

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
    const rawPath = file.dataset.file;
    if (isPlanFilePath(rawPath)) {
      const sessionId = getState().session;
      void showPreview({ kind: 'plan', agent, sessionId, path: normalizePlanPath(rawPath, sessionId) });
    } else {
      void showPreview({ kind: 'file', agent, path: rawPath });
    }
    return true;
  }
  return false;
}

/** How often a file shown is looked at for a new version, in milliseconds. */
const WATCH_EVERY = 2000;

export function PreviewTab() {
  const t = useT();
  const preview = useStore((s) => s.preview);
  useWatch(preview);
  const body = useRef<HTMLDivElement>(null);
  // The sheet of a workbook that is shown: the first that is not hidden, until another is picked.
  const [picked, setPicked] = useState(-1);
  const [menu, setMenu] = useState<MenuAt | null>(null);
  const source = preview?.source;
  const of = !source
    ? ''
    : source.kind === 'file' || source.kind === 'plan'
      ? `${source.kind}:${source.agent}\n${source.path}`
      : source.kind === 'paste'
        ? source.artifact.id
        : `${source.lang}\n${source.text}`;
  useEffect(() => {
    setPicked(-1);
    setMenu(null);
  }, [of]);
  if (!preview) return <div className="panel-note">{t('previewEmpty')}</div>;
  const sheets = preview.shown?.sheets ?? [];
  const sheet = picked >= 0 && picked < sheets.length ? picked : Math.max(0, sheets.findIndex((s) => !s.hidden));
  const taking = takingOf(preview, t, body, sheet);
  // A page and a PDF are in frames, with the engine's own menu; everywhere else in the panel it is this one.
  const openMenu = (e: ReactMouseEvent) => {
    const items = menuOf(taking, t, selectedIn(body.current));
    if (items.length === 0) return;
    e.preventDefault();
    setMenu({ x: e.clientX, y: e.clientY, items });
  };
  return (
    <>
      <PreviewHead preview={preview} taking={taking} onContextMenu={source?.kind === 'paste' ? () => undefined : openMenu} />
      <div className="preview-body" ref={body} onContextMenu={source?.kind === 'paste' ? undefined : openMenu}>
        <PreviewBody preview={preview} sheet={sheet} pickSheet={setPicked} />
      </div>
      {menu && <PointMenu at={menu} onClose={() => setMenu(null)} />}
    </>
  );
}

type Tell = ReturnType<typeof useT>;

/** One way to take what is shown: what the member reads, and what it does. */
interface Way {
  label: string;
  /** Names it in the page, for the smoke runs. */
  name: string;
  run: () => void;
}

/**
 * The ways to take what the panel shows: onto the clipboard, the first being
 * what a click on Copy does, and as a file, the first being Download's.
 */
interface Taking {
  file: TakenFile | null;
  openable: boolean;
  copies: Way[];
  saves: Way[];
}

function takingOf(preview: PreviewState, t: Tell, body: RefObject<HTMLDivElement | null>, sheet: number): Taking {
  const { source, shown } = preview;
  const file: TakenFile | null = source.kind === 'file' || source.kind === 'plan' ? { agent: source.agent, path: shown?.path || source.path } : null;
  const copies: Way[] = [];
  const saves: Way[] = [];
  const text = (label: string, name: string, words: string, part = false): Way => ({ label, name, run: () => void takeText(words, part) });
  const picture = (png: () => Promise<Blob>): Way => ({ label: t('takeCopyPicture'), name: 'copy-picture', run: () => void takePicture(png) });
  const asPicture = (name: string, png: () => Promise<Blob>): Way => ({ label: t('takeSavePicture'), name: 'save-picture', run: () => void saveDrawn(name, png) });
  const base = (shown?.name ?? '').replace(/\.[^.]+$/, '') || 'picture';
  if (source.kind === 'paste') {
    const name = `${pasteLabel(source.artifact.name, t)}.txt`;
    saves.push({ label: t('takeSave'), name: 'save-paste', run: () => void saveDrawn(name, shown?.text ?? source.artifact.content) });
  }
  switch (shown?.kind) {
    // An empty file has no text to copy: Copy is then the file itself.
    case 'markdown':
    case 'text':
      if (shown.text) copies.push(text(t('takeCopyText'), 'copy-text', shown.text, shown.more));
      break;
    case 'csv': {
      const words = shown.text ?? '';
      if (!words) break;
      const rows = () => parseTable(words, /\.tsv$/i.test(shown.name) ? '\t' : separatorOf(words));
      copies.push({ label: t('takeCopyTable'), name: 'copy-table', run: () => void takeCells(rows(), shown.more) });
      copies.push(text(t('takeCopyText'), 'copy-text', words, shown.more));
      break;
    }
    case 'sheet': {
      const one = shown.sheets?.[sheet];
      if (one) copies.push({ label: t('takeCopyTable'), name: 'copy-table', run: () => void takeCells(one.rows, one.more) });
      break;
    }
    case 'docx':
      copies.push({
        label: t('takeCopyDocument'), name: 'copy-document',
        // One still being drawn, or that could not be, goes as the file itself.
        run: () => {
          const doc = body.current?.querySelector<HTMLElement>('.preview-doc.docx');
          if (doc) void takeDocument(doc.innerHTML, doc.innerText);
          else if (file) void takeFile(file);
        },
      });
      break;
    case 'diagram': {
      const words = shown.text ?? '';
      const png = async () => pngOfSvg(await diagramPicture(words));
      copies.push(picture(png), text(t('takeCopySource'), 'copy-source', words, shown.more));
      saves.push(asPicture(`${file ? base : 'diagram'}.png`, png));
      if (!file) saves.push({ label: t('takeSaveSource'), name: 'save-source', run: () => void saveDrawn('diagram.mmd', words) });
      break;
    }
    case 'image':
      if (file) {
        const png = async () => pngOf(await api.PictureData(file.agent, file.path));
        copies.push(picture(png));
        if (/\.svg$/i.test(file.path)) saves.push(asPicture(`${base}.png`, png));
      } else if (source.kind === 'block') {
        const png = async () => pngOfSvg(source.text);
        copies.push(picture(png), text(t('takeCopySource'), 'copy-source', source.text));
        saves.push({ label: t('takeSaveBlock'), name: 'save', run: () => void saveDrawn('picture.svg', source.text) }, asPicture('picture.png', png));
      }
      break;
    case 'page':
      if (source.kind === 'block') {
        copies.push(text(t('takeCopySource'), 'copy-source', source.text));
        saves.push({ label: t('takeSaveBlock'), name: 'save', run: () => void saveDrawn('page.html', source.text) });
      }
      break;
  }
  if (file) {
    // A file that is none of the above (a PDF, a video, a page, one Spark does not show) is copied as the file itself.
    copies.push(
      { label: t('takeCopyFile'), name: 'copy-file', run: () => void takeFile(file) },
      { label: t('takeCopyPath'), name: 'copy-path', run: () => void takePath(file) },
    );
    saves.unshift({ label: t('takeSave'), name: 'save', run: () => void saveCopy(file) });
  }
  return { file, openable: !!shown?.openable, copies, saves };
}

/** What a right click in the panel offers: every way to take what is shown, and where its file is. */
function menuOf(taking: Taking, t: Tell, selected: string): MenuItem[] {
  const item = (way: Way): MenuItem => ({ label: way.label, name: way.name, onSelect: way.run });
  const { file } = taking;
  const groups: MenuItem[][] = [
    [...(selected ? [{ label: t('takeCopySelection'), name: 'copy-selection', onSelect: () => void takeText(selected) }] : []), ...taking.copies.map(item)],
    taking.saves.map(item),
    file
      ? [
          ...(taking.openable ? [{ label: t('previewOpenApp'), name: 'open', onSelect: () => void api.OpenFile(file.agent, file.path).catch(fail) }] : []),
          { label: t('previewReveal'), name: 'reveal', onSelect: () => void api.RevealFile(file.agent, file.path).catch(fail) },
        ]
      : [],
  ];
  return groups.filter((group) => group.length > 0).flatMap((group, i) => (i ? [{ label: '', divider: true }, ...group] : group));
}

/** The text selected in the panel, if any. */
function selectedIn(root: HTMLElement | null): string {
  const selection = window.getSelection();
  if (!root || !selection || selection.isCollapsed || !selection.anchorNode || !root.contains(selection.anchorNode)) return '';
  return selection.toString();
}

/** A file shown is read again when it changes in the folder: an assistant wrote it anew. */
function useWatch(preview: PreviewState | null) {
  const source = preview?.source;
  const file = source?.kind === 'file' || source?.kind === 'plan' ? source : null;
  // The version last read, or last tried: one that could not be shown is not read again until it changes.
  const stamp = preview?.stamp ?? '';
  const loading = preview?.loading ?? false;
  useEffect(() => {
    if (!file || loading) return;
    let live = true;
    const look = async () => {
      if (document.visibilityState !== 'visible') return;
      const now = await api.PreviewStamp(file.agent, file.path).catch(() => '');
      if (live && now && now !== stamp) void showPreview(file, false);
    };
    const timer = setInterval(() => void look(), WATCH_EVERY);
    return () => {
      live = false;
      clearInterval(timer);
    };
  }, [file?.agent, file?.path, stamp, loading]); // eslint-disable-line react-hooks/exhaustive-deps
}

function PreviewHead(props: { preview: PreviewState; taking: Taking; onContextMenu: (e: ReactMouseEvent) => void }) {
  const t = useT();
  const { preview, taking } = props;
  const { source, shown } = preview;
  const file = source.kind === 'file' || source.kind === 'plan' ? source : null;
  const pasted = source.kind === 'paste' ? pasteLabel(source.artifact.name, t) : '';
  const planTitle = source.kind === 'plan' ? extractPlanTitle(shown?.text ?? source.fallbackText ?? '') : '';
  const name = planTitle || pasted || (shown?.name ?? (file ? file.path.split('/').pop() : '') ?? '');
  // Once it is known what the file is: until then Copy would say one thing and then another.
  const known = !!shown || !!preview.error;
  const copy = known ? taking.copies[0] : undefined;
  const save = known ? taking.saves[0] : undefined;
  return (
    <div className="preview-head" onContextMenu={props.onContextMenu}>
      <IconFile size={14} />
      <div className="preview-name" title={file?.path ?? (pasted || t('previewOfReply'))}>
        <span>{file || pasted ? name : t('previewOfReply')}</span>
        {shown && shown.size > 0 && <span className="preview-size">{sizeText(shown.size)}</span>}
      </div>
      {preview.loading && <Spinner />}
      <span className="grow" />
      {copy && (
        <button type="button" className="icon-btn" title={copy.label} data-action="preview-copy" data-way={copy.name} onClick={copy.run}>
          <IconCopy size={15} />
        </button>
      )}
      {save && (
        <button type="button" className="icon-btn" title={save.label} data-action="preview-save" data-way={save.name} onClick={save.run}>
          <IconDownload size={15} />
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
    </div>
  );
}

function PreviewBody({ preview, sheet, pickSheet }: { preview: PreviewState; sheet: number; pickSheet: (at: number) => void }) {
  const t = useT();
  const { shown, error, source } = preview;
  if (source.kind === 'paste') return <PastedTextEditor artifact={source.artifact} draftKey={source.draftKey} />;
  if (source.kind === 'plan' && (shown || source.fallbackText)) {
    return (
      <PlanReview
        key={`${source.agent}:${source.sessionId}:${source.path}`}
        agent={source.agent} sessionId={source.sessionId} path={source.path}
        shown={shown} fallbackText={source.fallbackText}
      />
    );
  }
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
      return <SheetView sheets={shown.sheets ?? []} at={sheet} pick={pickSheet} />;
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

function SheetView({ sheets, at, pick }: { sheets: Sheet[]; at: number; pick: (at: number) => void }) {
  const t = useT();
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
              title={s.hidden ? `${s.name} (${t('previewHidden')})` : s.name} onClick={() => pick(i)}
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
          <button type="button" className="btn small" data-action="other-save" onClick={() => void saveCopy(file)}>
            {t('takeSave')}
          </button>
          <button type="button" className="btn small" onClick={() => void api.RevealFile(file.agent, file.path).catch(fail)}>
            {t('previewReveal')}
          </button>
        </div>
      )}
    </div>
  );
}
