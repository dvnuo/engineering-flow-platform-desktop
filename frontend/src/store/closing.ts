// Closing the window on Windows: the Go side asks what it should do
// (internal/desktop/background.go), unless the member chose once for all.

import { api, type CloseChoice } from '../api';
import { fail, set } from './core';

/** The window was closed and Spark asks the member: the page says it shows the question. */
export function onCloseAsk() {
  set({ closeAsk: true });
  void api.CloseAsked().catch(() => undefined);
}

/** The member's answer: go on in the background, quit, or '' to keep the window. Kept for the next time with remember. */
export async function answerClose(choice: CloseChoice | '', remember: boolean) {
  set({ closeAsk: false });
  try {
    set({ env: await api.CloseChoice(choice, remember) });
  } catch (e) {
    fail(e);
  }
}
