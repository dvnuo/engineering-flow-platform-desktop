// Pictures made ready to leave the page: any picture as a PNG, which is what
// a clipboard takes and what every program opens. A PNG goes as it is; another
// kind is drawn anew; an SVG picture is drawn on white at a size worth pasting,
// since what it is pasted into is a white page more often than not.

const SVG = 'http://www.w3.org/2000/svg';

/** The longest side of a picture drawn here, in pixels: what every engine's canvas takes. */
const LONGEST = 8192;
/** An SVG picture is drawn at least this wide, and at twice its own size, so it stays sharp where it is pasted. */
const SHARP = 1200;
const SVG_LONGEST = 4096;

/** What a data: address holds. */
export function dataOf(address: string): { type: string; bytes: Uint8Array<ArrayBuffer> } {
  const comma = address.indexOf(',');
  if (!address.startsWith('data:') || comma < 0) throw new Error('not a data: address');
  const head = address.slice(5, comma).split(';');
  const body = address.slice(comma + 1);
  if (head.includes('base64')) return { type: head[0], bytes: Uint8Array.from(atob(body), (c) => c.charCodeAt(0)) };
  return { type: head[0], bytes: new TextEncoder().encode(decodeURIComponent(body)) };
}

/** Bytes in base64, as Go takes a file to save. */
export async function base64Of(blob: Blob): Promise<string> {
  const bytes = new Uint8Array(await blob.arrayBuffer());
  let binary = '';
  for (let i = 0; i < bytes.length; i += 0x8000) binary += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(binary);
}

/** Pixels in each unit an SVG may give its size in; a share of what holds it (%) is no size of its own. */
const UNITS: Record<string, number> = { '': 1, px: 1, in: 96, cm: 96 / 2.54, mm: 96 / 25.4, pt: 96 / 72, pc: 16, em: 16, rem: 16, ex: 8 };

function pixels(length: string | null): number {
  const found = /^\s*(\d*\.?\d+)\s*([a-z]*)\s*$/i.exec(length ?? '');
  const unit = found ? UNITS[found[2].toLowerCase()] : undefined;
  return found && unit ? Number(found[1]) * unit : 0;
}

/**
 * An SVG picture with a size of its own in pixels, as an address an <img>
 * takes: its markup says how large it is in many ways, or not at all.
 */
function sized(markup: string): { address: string; width: number; height: number } {
  let doc = new DOMParser().parseFromString(markup, 'image/svg+xml');
  // Written without its namespace, as a reply sometimes writes one, it is no picture yet.
  if (doc.documentElement.localName === 'svg' && doc.documentElement.namespaceURI !== SVG) {
    doc = new DOMParser().parseFromString(markup.replace(/<svg\b/, `<svg xmlns="${SVG}"`), 'image/svg+xml');
  }
  const root = doc.documentElement;
  if (root.localName !== 'svg' || root.namespaceURI !== SVG) throw new Error('not an SVG picture');
  const box = (root.getAttribute('viewBox') ?? '').trim().split(/[\s,]+/).map(Number);
  let width = pixels(root.getAttribute('width'));
  let height = pixels(root.getAttribute('height'));
  if (!(width > 0 && height > 0)) {
    if (box.length === 4 && box[2] > 0 && box[3] > 0) [width, height] = [box[2], box[3]];
    else [width, height] = [300, 150]; // what an engine gives a picture that says nothing
  }
  if (!root.hasAttribute('viewBox')) root.setAttribute('viewBox', `0 0 ${width} ${height}`);
  const scale = Math.min(Math.max(2, SHARP / width), SVG_LONGEST / width, SVG_LONGEST / height);
  width = Math.max(1, Math.round(width * scale));
  height = Math.max(1, Math.round(height * scale));
  root.setAttribute('width', String(width));
  root.setAttribute('height', String(height));
  root.style?.removeProperty('max-width');
  return { address: `data:image/svg+xml;charset=utf-8,${encodeURIComponent(new XMLSerializer().serializeToString(root))}`, width, height };
}

async function draw(address: string, width: number, height: number, ground: string): Promise<Blob> {
  const picture = new Image();
  picture.src = address;
  await picture.decode();
  let w = width || picture.naturalWidth;
  let h = height || picture.naturalHeight;
  if (!w || !h) throw new Error('the picture has no size');
  const fit = Math.min(1, LONGEST / w, LONGEST / h);
  w = Math.max(1, Math.round(w * fit));
  h = Math.max(1, Math.round(h * fit));
  const canvas = document.createElement('canvas');
  canvas.width = w;
  canvas.height = h;
  const pen = canvas.getContext('2d');
  if (!pen) throw new Error('the picture cannot be drawn here');
  if (ground) {
    pen.fillStyle = ground;
    pen.fillRect(0, 0, w, h);
  }
  pen.drawImage(picture, 0, 0, w, h);
  return new Promise((resolve, reject) => {
    canvas.toBlob((png) => (png ? resolve(png) : reject(new Error('the picture could not be drawn'))), 'image/png');
  });
}

/** An SVG picture, by its markup, as a PNG on white. */
export function pngOfSvg(markup: string): Promise<Blob> {
  const { address, width, height } = sized(markup);
  return draw(address, width, height, '#ffffff');
}

/** A picture, by its data: address (or another the page may read), as a PNG. */
export async function pngOf(address: string): Promise<Blob> {
  if (!address.startsWith('data:')) return draw(address, 0, 0, '');
  const { type, bytes } = dataOf(address);
  if (type === 'image/png') return new Blob([bytes], { type });
  if (type === 'image/svg+xml') return pngOfSvg(new TextDecoder().decode(bytes));
  return draw(address, 0, 0, '');
}
