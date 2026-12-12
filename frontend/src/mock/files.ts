// Files of a demo project folder for the preview panel in `npm run dev`: a
// report an assistant wrote, its data as csv and as a workbook, a document, a
// diagram. A page and a picture are served as blob: addresses, as Spark's
// loopback server would serve them.

import type { FileEntry, FileList, Preview, PreviewKind } from '../api';

interface DemoFile {
  kind: PreviewKind;
  text?: string;
  language?: string;
  sheets?: Preview['sheets'];
  data?: string;
  mime?: string;
  openable?: boolean;
}

const versions = new Map<string, number>();

const page = (title: string, body: string) => `<!doctype html><html><head><meta charset="utf-8"><title>${title}</title>
<style>body{font:14px system-ui,sans-serif;margin:24px;color:#212121}h1{font-size:20px}table{border-collapse:collapse}td,th{border:1px solid #ddd;padding:4px 10px}.bar{fill:#525252}</style>
</head><body>${body}<p id="time"></p><script>document.getElementById('time').textContent='Drawn at '+new Date().toLocaleTimeString()</script></body></html>`;

function reportPage(final: boolean): string {
  const values = final ? [42, 55, 61, 73] : [42, 55];
  const bars = values.map((v, i) => `<rect class="bar" x="${20 + i * 60}" y="${120 - v}" width="40" height="${v}"/><text x="${40 + i * 60}" y="138" text-anchor="middle" font-size="11">Q${i + 1}</text>`).join('');
  return page('Quarterly report', `<h1>Quarterly report${final ? '' : ' (draft)'}</h1><svg width="280" height="145">${bars}</svg>
<table><tr><th>Quarter</th><th>Sales</th></tr>${values.map((v, i) => `<tr><td>Q${i + 1}</td><td>${v}</td></tr>`).join('')}</table>`);
}

const files = new Map<string, DemoFile>([
  ['/workspace/output/report.html', { kind: 'page', text: reportPage(true), mime: 'text/html' }],
  ['/workspace/output/sales.csv', { kind: 'csv', text: 'Quarter,Region,Sales,Growth\nQ1,East,42,"1,5%"\nQ2,East,55,31%\nQ3,"West, coast",61,11%\nQ4,West,73,20%\n', openable: true }],
  ['/workspace/output/sales.xlsx', {
    kind: 'sheet', openable: true,
    sheets: [
      { name: 'Summary', rows: [['Quarter', 'Sales', 'Date'], ['Q1', '42', '2026-03-31'], ['Q2', '55', '2026-06-30'], ['Q3', '61', '2026-09-30'], ['Q4', '73', '2026-12-31'], ['Total', '231', '']] },
      { name: 'Raw', hidden: true, rows: Array.from({ length: 700 }, (_, i) => [`row ${i + 1}`, String((i * 37) % 100), `${(i % 9) + 1}.5%`]) },
    ],
  }],
  ['/workspace/output/summary.md', { kind: 'markdown', openable: true, text: '# Summary\n\nSales grew **74%** over the year. The trend fits $s(t) = 42 \\cdot 1.2^t$.\n\n| Quarter | Sales |\n|---|---|\n| Q1 | 42 |\n| Q4 | 73 |\n\nSee [the data](sales.csv).\n' }],
  ['/workspace/output/flow.mmd', { kind: 'diagram', text: 'flowchart LR\n  A[Collect data] --> B{Clean?}\n  B -- yes --> C[Analyse]\n  B -- no --> D[Fix] --> B\n  C --> E[Report]\n' }],
  ['/workspace/output/memo.docx', { kind: 'docx', openable: true, data: memoDocx() }],
  ['/workspace/output/deck.pptx', { kind: 'other', openable: true }],
  ['/workspace/output/chart.svg', { kind: 'image', mime: 'image/svg+xml', text: '<svg xmlns="http://www.w3.org/2000/svg" width="240" height="120"><rect width="240" height="120" fill="#f0f0f0"/><circle cx="60" cy="60" r="40" fill="#525252"/><text x="120" y="66" font-size="16" font-family="sans-serif">chart.svg</text></svg>' }],
  ['/workspace/src/server.go', { kind: 'text', language: 'go', text: 'package main\n\nimport "net/http"\n\nfunc main() {\n\thttp.ListenAndServe(":9090", nil)\n}\n' }],
]);

/** The report is written twice by the demo's turn: first a draft, then the whole of it. */
export function writeDemoReport(final: boolean) {
  const file = files.get('/workspace/output/report.html')!;
  file.text = reportPage(final);
  versions.set('/workspace/output/report.html', (versions.get('/workspace/output/report.html') ?? 0) + 1);
}

/** Writes a plan Markdown file in the demo project folder. */
export function writeDemoPlan(sessionId: string, path: string, content: string): Preview {
  const clean = path && path.startsWith('/workspace/') && /\.md$/i.test(path)
    ? path
    : `/workspace/.opencode/plans/${(sessionId || 'plan').replace(/[^A-Za-z0-9._-]/g, '') || 'plan'}.md`;
  files.set(clean, { kind: 'markdown', openable: true, text: content });
  versions.set(clean, (versions.get(clean) ?? 0) + 1);
  return demoPreviewFile(clean);
}

export function demoStamp(path: string): string {
  if (!files.has(path)) throw `${path} is not in the project folder (any more)`;
  return `v${versions.get(path) ?? 0}`;
}

const served = new Map<string, string>();
let next = 0;

function serve(text: string, mime: string): { id: string; url: string } {
  const id = `demo-${++next}`;
  const url = URL.createObjectURL(new Blob([text], { type: mime }));
  served.set(id, url);
  return { id, url };
}

export function endDemoPreview(id: string) {
  const url = served.get(id);
  if (url) URL.revokeObjectURL(url);
  served.delete(id);
}

export function demoPreviewFile(path: string): Preview {
  const file = files.get(path.replace(/\/$/, ''));
  if (!file) throw `${path} is not in the project folder (any more)`;
  const name = path.split('/').pop() ?? path;
  const shown: Preview = {
    kind: file.kind, name, path, size: (file.text ?? file.data ?? '').length || 48_000, stamp: demoStamp(path), openable: file.openable,
  };
  if (file.mime) Object.assign(shown, serve(file.text ?? '', file.mime));
  else Object.assign(shown, { text: file.text, language: file.language, sheets: file.sheets, data: file.data });
  return shown;
}

/** A picture of the demo project as a data: address, as Go hands one over to be copied. */
export function demoPicture(path: string): string {
  const file = files.get(path);
  if (!file || file.kind !== 'image' || !file.mime) throw 'that is not a picture that can be copied';
  return `data:${file.mime};base64,${btoa(unescape(encodeURIComponent(file.text ?? '')))}`;
}

/** A folder of the demo project, as the Files tab lists it: folders first. */
export function demoFolder(path: string): FileList {
  const folder = path.replace(/\/$/, '') || '/workspace';
  const all = [...files.keys(), '/workspace/README.md', '/workspace/package.json', '/workspace/docs/'];
  const seen = new Map<string, FileEntry>();
  for (const file of all) {
    if (!file.startsWith(`${folder}/`)) continue;
    const [name, ...rest] = file.slice(folder.length + 1).split('/');
    if (!name || seen.has(name)) continue;
    const dir = rest.length > 0;
    const known = files.get(`${folder}/${name}`);
    seen.set(name, { name, path: `${folder}/${name}`, dir, size: dir ? 0 : (known?.text ?? known?.data ?? '').length || 1_200, modified: Date.now() - 3_600_000 });
  }
  if (seen.size === 0 && folder !== '/workspace' && !all.some((f) => f.startsWith(`${folder}/`))) throw `${folder} is not in the project folder (any more)`;
  const entries = [...seen.values()].sort((a, b) => (a.dir !== b.dir ? (a.dir ? -1 : 1) : a.name.toLowerCase() < b.name.toLowerCase() ? -1 : 1));
  return { path: folder, entries, more: false };
}

export function demoPreviewPage(kind: 'html' | 'svg', content: string): Preview {
  const at = serve(content, kind === 'html' ? 'text/html' : 'image/svg+xml');
  return { ...at, kind: kind === 'html' ? 'page' : 'image', name: kind === 'html' ? 'page.html' : 'picture.svg', size: content.length };
}

// --- a Word document, made here: a zip of its XML, stored without compression ---

function memoDocx(): string {
  const w = 'xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"';
  const para = (text: string, style = '') =>
    `<w:p>${style ? `<w:pPr><w:pStyle w:val="${style}"/></w:pPr>` : ''}<w:r><w:t xml:space="preserve">${text}</w:t></w:r></w:p>`;
  const bold = (text: string) => `<w:p><w:r><w:rPr><w:b/></w:rPr><w:t>${text}</w:t></w:r></w:p>`;
  return zipBase64({
    '[Content_Types].xml': '<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>',
    '_rels/.rels': '<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>',
    'word/document.xml': `<?xml version="1.0" encoding="UTF-8"?><w:document ${w}><w:body>${para('Memo: quarterly sales', 'Heading1')}${para('Sales grew in every quarter; the fourth was the best of the year.')}${bold('Next steps')}${para('Keep the West coast campaign going into the new year.')}</w:body></w:document>`,
  });
}

function zipBase64(parts: Record<string, string>): string {
  const encoder = new TextEncoder();
  const chunks: Uint8Array[] = [];
  const central: Uint8Array[] = [];
  let offset = 0;
  const le = (n: number, size: number) => Array.from({ length: size }, (_, i) => (n >>> (8 * i)) & 0xff);
  for (const [name, body] of Object.entries(parts)) {
    const nameBytes = encoder.encode(name);
    const data = encoder.encode(body);
    const crc = crc32(data);
    const common = [...le(20, 2), ...le(0, 2), ...le(0, 2), ...le(0, 2), ...le(0, 2), ...le(crc, 4), ...le(data.length, 4), ...le(data.length, 4), ...le(nameBytes.length, 2), ...le(0, 2)];
    const local = new Uint8Array([...le(0x04034b50, 4), ...common, ...nameBytes]);
    chunks.push(local, data);
    central.push(new Uint8Array([...le(0x02014b50, 4), ...le(20, 2), ...common, ...le(0, 2), ...le(0, 2), ...le(0, 2), ...le(0, 4), ...le(offset, 4), ...nameBytes]));
    offset += local.length + data.length;
  }
  const size = central.reduce((n, c) => n + c.length, 0);
  const end = new Uint8Array([...le(0x06054b50, 4), ...le(0, 2), ...le(0, 2), ...le(central.length, 2), ...le(central.length, 2), ...le(size, 4), ...le(offset, 4), ...le(0, 2)]);
  const all = [...chunks, ...central, end];
  let binary = '';
  for (const chunk of all) for (const b of chunk) binary += String.fromCharCode(b);
  return btoa(binary);
}

function crc32(data: Uint8Array): number {
  let crc = 0xffffffff;
  for (const byte of data) {
    crc ^= byte;
    for (let k = 0; k < 8; k++) crc = crc & 1 ? (crc >>> 1) ^ 0xedb88320 : crc >>> 1;
  }
  return (crc ^ 0xffffffff) >>> 0;
}
