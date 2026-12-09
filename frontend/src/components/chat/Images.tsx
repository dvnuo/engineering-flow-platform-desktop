// Pictures in a conversation: the ones attached to a message and the ones a
// reply shows from the project folder. They are read through Go, by their
// path in the sandbox, and shown small; a click opens one at full size, where
// it can be copied or saved to this computer.

import { useEffect, useRef, useState } from 'react';
import { api } from '../../api';
import { fail, openDialog, saveDrawn, showPreview, takePicture, useT } from '../../store';
import { dataOf, pngOf } from '../../pictures';
import { IconCopy, IconDownload, IconFile, IconFolder, IconX } from '../../icons';

/** Names of the pictures that are shown, not only named: raster formats, never SVG. */
const PICTURE = /\.(png|jpe?g|gif|webp|bmp)$/i;

export const isPicture = (name: string) => PICTURE.test(name);

// What was read, by agent, path and the version of the file (its size and when
// it was written): a picture is read once, and again once it is written anew,
// as when an agent redraws chart.png. The most recent ones are kept, since
// each can be large.
const KEEP = 48;
const read = new Map<string, Promise<string>>();

export async function pictureOf(agent: string, path: string): Promise<string> {
  const stamp = await api.ImageStamp(agent, path).catch(() => '');
  const of = `${agent}\n${path}\n`;
  const key = of + stamp;
  let found = read.get(key);
  if (found) {
    read.delete(key); // to the end: the most recently used
    read.set(key, found);
    return found;
  }
  for (const old of [...read.keys()]) if (old.startsWith(of)) read.delete(old); // an older version
  found = api.ReadImage(agent, path);
  // One that could not be read is tried again the next time it is shown.
  found.catch(() => read.delete(key));
  read.set(key, found);
  while (read.size > KEEP) read.delete(read.keys().next().value as string);
  return found;
}

/** A picture's data: address once it is read; null while it is being read, '' when it cannot be. */
function usePicture(agent: string, path: string, given?: string): string | null {
  const [src, setSrc] = useState<string | null>(given ?? null);
  useEffect(() => {
    if (given || !path) {
      setSrc(given ?? '');
      return;
    }
    let live = true;
    setSrc(null);
    pictureOf(agent, path).then(
      (data) => live && setSrc(data),
      () => live && setSrc(''),
    );
    return () => {
      live = false;
    };
  }, [agent, path, given]);
  return src;
}

/** A folder attached to a message: its path ends in a slash. */
const isFolder = (path?: string) => !!path?.endsWith('/');

const KindIcon = ({ path }: { path?: string }) => (isFolder(path) ? <IconFolder size={14} /> : <IconFile size={14} />);

export function FileChip({ name, title }: { name: string; title?: string }) {
  return <span className="file-chip" title={title}><KindIcon path={title} /><span className="file-name">{name}</span></span>;
}

/**
 * A file of a message: a picture shown small, which opens at full size, or
 * the file's name, which opens it in the preview panel (a folder in the file
 * manager).
 */
export function Attached({ agent, name, path }: { agent: string; name: string; path: string }) {
  const t = useT();
  if (isPicture(name)) return <Thumb agent={agent} name={name} path={path} />;
  const open = () =>
    isFolder(path) ? void api.OpenFile(agent, path).catch(fail) : void showPreview({ kind: 'file', agent, path });
  return (
    <button type="button" className="file-chip openable" title={isFolder(path) ? path : `${path}\n${t('previewOpenFile')}`} onClick={open}>
      <KindIcon path={path} /><span className="file-name">{name}</span>
    </button>
  );
}

function Thumb({ agent, name, path }: { agent: string; name: string; path: string }) {
  const t = useT();
  const src = usePicture(agent, path);
  if (src === '') return <FileChip name={name} title={path} />;
  return (
    <button
      type="button" className={`thumb${src ? '' : ' loading'}`} title={`${name}\n${t('imageOpen')}`} aria-label={name}
      disabled={!src} onClick={() => src && openDialog({ kind: 'image', src, name })}
    >
      {src && <img src={src} alt="" draggable={false} />}
    </button>
  );
}

/** A file of the message being written: a picture shows itself small and opens at full size. */
export function ComposerFile(props: { agent: string; name: string; path: string; preview?: string; onRemove: () => void }) {
  const t = useT();
  const { agent, name, path, preview } = props;
  const src = usePicture(agent, isPicture(name) || preview ? path : '', preview);
  return (
    <span className={`file-chip${src ? ' has-preview' : ''}`} title={path}>
      {src ? (
        <button type="button" className="file-preview" title={t('imageOpen')} aria-label={name} onClick={() => openDialog({ kind: 'image', src, name })}>
          <img src={src} alt="" draggable={false} />
        </button>
      ) : <KindIcon path={path} />}
      <span className="file-name">{name}</span>
      <button type="button" className="chip-x" aria-label={t('delete')} onClick={props.onRemove}>
        <IconX size={12} />
      </button>
    </span>
  );
}

/** Pictures of the project folder that a reply's text shows: they are read and put in place. */
export function showPictures(root: HTMLElement | null, agent: string) {
  root?.querySelectorAll<HTMLImageElement>('img[data-workspace-src]').forEach((img) => {
    const path = img.dataset.workspaceSrc ?? '';
    if (!path || img.dataset.shown === path) return;
    img.dataset.shown = path;
    pictureOf(agent, path).then(
      (src) => {
        if (img.dataset.shown === path) img.src = src;
      },
      () => img.classList.add('missing'),
    );
  });
}

/** What each kind of picture is saved as. */
const SAVED_AS: Record<string, string> = { 'image/png': 'png', 'image/jpeg': 'jpg', 'image/gif': 'gif', 'image/webp': 'webp', 'image/bmp': 'bmp' };

/**
 * A picture shown at full size, as a file to save: its own bytes under its
 * own name where the page holds them, and drawn as a PNG where it does not.
 */
function savedPicture(src: string, name: string): { name: string; made: () => Promise<Blob> } {
  const base = name.replace(/\.[^.]+$/, '') || 'picture';
  if (!src.startsWith('data:')) return { name: `${base}.png`, made: () => pngOf(src) };
  const { type, bytes } = dataOf(src);
  return { name: isPicture(name) ? name : `${base}.${SAVED_AS[type] ?? 'png'}`, made: async () => new Blob([bytes], { type }) };
}

/** One picture at full size, over the window. Escape, the close button and a click beside it close it. */
export function PictureView({ src, name }: { src: string; name: string }) {
  const t = useT();
  const close = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    close.current?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') openDialog(null);
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, []);
  return (
    <div className="lightbox" role="dialog" aria-modal="true" aria-label={name || t('image')} onMouseDown={(e) => e.target === e.currentTarget && openDialog(null)}>
      <div className="overlay-drag" />
      <div className="lightbox-bar">
        <span className="lightbox-name" title={name}>{name}</span>
        <button type="button" className="icon-btn" aria-label={t('takeCopyPicture')} title={t('takeCopyPicture')} data-action="picture-copy" onClick={() => void takePicture(() => pngOf(src))}>
          <IconCopy />
        </button>
        <button
          type="button" className="icon-btn" aria-label={t('takeSave')} title={t('takeSave')} data-action="picture-save"
          onClick={() => {
            const saved = savedPicture(src, name);
            void saveDrawn(saved.name, saved.made);
          }}
        >
          <IconDownload />
        </button>
        <button ref={close} type="button" className="icon-btn" aria-label={t('close')} title={t('close')} onClick={() => openDialog(null)}>
          <IconX />
        </button>
      </div>
      <img className="lightbox-img" src={src} alt={name} draggable={false} />
    </div>
  );
}
