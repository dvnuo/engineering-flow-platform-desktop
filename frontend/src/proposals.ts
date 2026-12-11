// The changes to a connector that the main assistant proposed: when a saved
// one is still a line in its conversation, and the refusals of a save or a
// decline that are said in the member's language.

import type { Message } from './api';

/**
 * Where the line of a saved change ends: at the first message of the member's
 * after the last message of its conversation when it was saved, or, when the
 * page had none of its messages then (it was saved in another window, and this
 * one never showed the conversation), after the time it was saved.
 */
export type SavedMark = { after: string } | { since: number };

/** The mark of a change saved now: ended is when Go says it was saved, now the page's clock. */
export function savedMark(messages: Message[], ended: string | undefined, now: number): SavedMark {
  const last = messages[messages.length - 1];
  if (last) return { after: last.id };
  const at = ended ? Date.parse(ended) : NaN;
  return { since: Number.isFinite(at) ? at : now };
}

/** Whether a saved change is still a line: no message of the member's came after its mark. */
export function savedStill(mark: SavedMark | undefined, messages: Message[]): boolean {
  if (!mark) return false;
  return !messages.some((m) => m.role === 'user' && ('after' in mark ? m.id > mark.after : m.created > mark.since));
}

/**
 * The words of a refusal that Go gives a code to (internal/desktop/
 * connectors_answer.go), by that code at the start of the error: the key of
 * the member's own words for it, or '' for any other error.
 */
export function proposalRefusal(error: string): 'connProposalAnswering' | 'connProposalAnswered' | '' {
  if (error.startsWith('proposal_answering:')) return 'connProposalAnswering';
  if (error.startsWith('proposal_answered:')) return 'connProposalAnswered';
  return '';
}
