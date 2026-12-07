// What every part of the stand-in uses: its events, a pause, the page's URL
// switches and new ids.

import type { KitChoice } from '../api';

export type Handler = (payload: unknown) => void;

export const handlers = new Map<string, Set<Handler>>();
export const emit = (event: string, payload: unknown) => handlers.get(event)?.forEach((h) => h(structuredClone(payload)));
export const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

export const query = new URLSearchParams(location.search);
export const lorAt = query.get('os') === 'mac' ? '/usr/local/bin/lor' : 'C:\\Program Files\\Lorica\\lor.exe';
let seq = 0;
export const id = (prefix: string) => `${prefix}_${Date.now().toString(16).padStart(12, '0')}${String(++seq).padStart(5, '0')}`;

export const none: KitChoice = { kind: '' };
