// Reading preferences belong to this computer's UI, not to an assistant.
import { useSyncExternalStore } from 'react';

export type ChatWidth = 'standard' | 'wide' | 'full';
export interface ChatLook { zoom: number; width: ChatWidth }
export const MIN_CHAT_ZOOM = 80;
export const MAX_CHAT_ZOOM = 160;
const key = 'spark.chatLook';
const defaults: ChatLook = { zoom: 100, width: 'standard' };

export function normalizeChatLook(value: unknown): ChatLook {
  const v = value && typeof value === 'object' ? value as Partial<ChatLook> : {};
  return {
    zoom: typeof v.zoom === 'number' && Number.isFinite(v.zoom)
      ? Math.max(MIN_CHAT_ZOOM, Math.min(MAX_CHAT_ZOOM, Math.round(v.zoom / 10) * 10)) : defaults.zoom,
    width: v.width === 'wide' || v.width === 'full' ? v.width : 'standard',
  };
}

function read(): ChatLook {
  try { return normalizeChatLook(JSON.parse(localStorage.getItem(key) ?? 'null')); }
  catch { return { ...defaults }; }
}

let look = read();
const listeners = new Set<() => void>();
function apply(next: ChatLook) {
  look = next;
  document.documentElement.style.setProperty('--chat-text-scale', String(look.zoom / 100));
  document.documentElement.style.setProperty('--chat-width', look.width === 'full' ? '100%' : look.width === 'wide' ? '1040px' : '816px');
  document.documentElement.style.setProperty('--chat-home-width', look.width === 'standard' ? '680px' : look.width === 'wide' ? '1040px' : '100%');
  listeners.forEach((listener) => listener());
}
apply(look);

export function setChatLook(patch: Partial<ChatLook>) {
  apply(normalizeChatLook({ ...look, ...patch }));
  try { localStorage.setItem(key, JSON.stringify(look)); }
  catch { /* The preference still applies when storage is unavailable. */ }
}
export function zoomChat(step: number) { setChatLook({ zoom: look.zoom + step }); }
export function resetChatLook() { setChatLook(defaults); }
export function useChatLook() {
  return useSyncExternalStore((listener) => {
    listeners.add(listener);
    return () => listeners.delete(listener);
  }, () => look);
}
window.addEventListener('storage', (event) => {
  if (event.key === key || event.key === null) apply(read());
});
