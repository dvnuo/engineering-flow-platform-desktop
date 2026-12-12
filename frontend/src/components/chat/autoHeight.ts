import { useLayoutEffect, useRef } from 'react';
import type { ChatLook } from '../../chatlook';

function fit(el: HTMLTextAreaElement, limit: number) {
  el.style.height = 'auto';
  el.style.height = `${Math.min(el.scrollHeight, limit)}px`;
}

/** Rewrap a draft or an edit when the window or a side panel changes width. */
export function watchTextWidth(el: HTMLTextAreaElement, limit: number) {
  if (!el.parentElement) return;
  let width = -1;
  let frame: number | undefined;
  const watch = new ResizeObserver(([entry]) => {
    if (entry.contentRect.width === width) return;
    width = entry.contentRect.width;
    // Changing the box height also resizes the observed thread. Let the browser
    // finish delivering this resize before measuring the latest wrapping.
    if (frame === undefined) {
      frame = requestAnimationFrame(() => {
        frame = undefined;
        fit(el, limit);
      });
    }
  });
  watch.observe(el.parentElement);
  return () => {
    watch.disconnect();
    if (frame !== undefined) cancelAnimationFrame(frame);
  };
}

export function useAutoHeight(text: string, limit: number, { zoom, width }: ChatLook) {
  const area = useRef<HTMLTextAreaElement>(null);
  useLayoutEffect(() => {
    if (area.current) fit(area.current, limit);
  }, [text, zoom, width, limit]);
  useLayoutEffect(() => {
    if (area.current) return watchTextWidth(area.current, limit);
  }, [limit]);
  return area;
}
