// Mermaid diagrams, drawn on this computer: mermaid is loaded the first time
// one is shown, runs in its strict mode (no scripts, no clicks, labels
// cleaned) and what it draws is cleaned once more before it is put in the
// page. A diagram is drawn once per source and theme.

type Mermaid = typeof import('mermaid').default;

let loading: Promise<Mermaid> | null = null;
let theme = '';
let queue: Promise<unknown> = Promise.resolve();
let count = 0;

const drawn = new Map<string, Promise<string>>();
const KEEP = 64;

function load(): Promise<Mermaid> {
  loading ??= import('mermaid').then((m) => m.default);
  return loading;
}

/** The SVG of a diagram; rejects with mermaid's reason when the source is not one it reads. */
export function drawDiagram(source: string, dark: boolean): Promise<string> {
  const key = `${dark ? 'dark' : 'light'}\n${source}`;
  let found = drawn.get(key);
  if (found) return found;
  // One at a time: mermaid's settings are its own, for the whole page.
  found = queue.then(() => draw(source, dark));
  queue = found.catch(() => undefined);
  found.catch(() => drawn.delete(key));
  drawn.set(key, found);
  while (drawn.size > KEEP) drawn.delete(drawn.keys().next().value as string);
  return found;
}

async function draw(source: string, dark: boolean): Promise<string> {
  const [mermaid, { default: DOMPurify }] = await Promise.all([load(), import('dompurify')]);
  const wanted = dark ? 'dark' : 'neutral';
  if (theme !== wanted) {
    mermaid.initialize({
      startOnLoad: false,
      securityLevel: 'strict',
      theme: wanted,
      fontFamily: getComputedStyle(document.documentElement).getPropertyValue('--font') || undefined,
      suppressErrorRendering: true,
      // Labels as SVG text: HTML in the SVG is what the second cleaning takes out.
      htmlLabels: false,
    });
    theme = wanted;
  }
  const { svg } = await mermaid.render(`spark-diagram-${++count}`, source);
  return DOMPurify.sanitize(svg, { USE_PROFILES: { svg: true, svgFilters: true } });
}

/**
 * Fits a diagram's view to what it holds, once it is in the page. Mermaid
 * measures the drawing while it draws; in WebView2 that measure can miss
 * part of it (the font is not the one it is drawn in yet), and the view
 * then cuts the diagram off.
 */
export function fitDiagram(root: Element | null) {
  const svg = root?.querySelector('svg');
  if (!svg) return;
  let box: DOMRect;
  try {
    box = svg.getBBox();
  } catch {
    return; // not drawn: not in the page, or hidden
  }
  if (!box.width || !box.height) return;
  const pad = 8;
  svg.setAttribute('viewBox', `${box.x - pad} ${box.y - pad} ${box.width + 2 * pad} ${box.height + 2 * pad}`);
  svg.style.maxWidth = `${box.width + 2 * pad}px`;
}

/**
 * A diagram as an SVG picture to take out of the page: drawn for a light
 * ground whatever the theme, since it is pasted onto a white page more often
 * than not, and fitted as one in the page is.
 */
export async function diagramPicture(source: string): Promise<string> {
  const markup = await drawDiagram(source, false);
  const stage = document.createElement('div');
  stage.style.cssText = 'position:fixed;left:-20000px;top:0;width:4000px;visibility:hidden';
  stage.innerHTML = markup; // cleaned where it was drawn
  document.body.appendChild(stage);
  try {
    fitDiagram(stage);
    const svg = stage.querySelector('svg');
    if (!svg) throw new Error('the diagram was not drawn');
    return new XMLSerializer().serializeToString(svg);
  } finally {
    stage.remove();
  }
}

/**
 * Draws the diagram blocks of a reply (markdown.ts puts them there). The
 * source stays in the block, shown when the diagram cannot be drawn; a block
 * already drawn in this theme is left alone.
 */
export function showDiagrams(root: HTMLElement | null, dark: boolean) {
  root?.querySelectorAll<HTMLElement>('[data-diagram]').forEach((block) => {
    const source = block.querySelector('code')?.textContent ?? '';
    const want = `${dark ? 'dark' : 'light'}`;
    if (!source.trim() || block.dataset.drawn === want) return;
    block.dataset.drawn = want;
    drawDiagram(source, dark).then(
      (svg) => {
        const view = block.querySelector<HTMLElement>('.diagram-view');
        if (!view || block.dataset.drawn !== want) return;
        view.innerHTML = svg;
        block.classList.add('drawn');
        block.classList.remove('failed');
        fitDiagram(view);
      },
      (e: unknown) => {
        block.classList.add('failed');
        block.title = e instanceof Error ? e.message : String(e);
      },
    );
  });
}
