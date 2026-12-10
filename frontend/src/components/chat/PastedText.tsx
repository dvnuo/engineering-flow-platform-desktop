import { useMemo, useRef } from 'react';
import { chatKey, emptyDraft, focusComposer, getState, setDraft, showPreview, undoDraft, useStore, useT } from '../../store';
import { newPaste, pastedLines, pasteNumber, type PastedText } from '../../pastedText';
import { isMac } from '../../platform';
import { IconFile, IconX } from '../../icons';
import { changedEnd, useUndoStep } from './typing';

/** A pasted text's name as the member reads it: one named here is said in their language. */
export function pasteLabel(name: string, t: ReturnType<typeof useT>): string {
  const n = pasteNumber(name);
  return n ? t('pastedName', { n: String(n) }) : name;
}

/** A text box shows a line's end as one character, whatever the text has there. */
const asShown = (text: string) => text.replace(/\r\n?/g, '\n');

/**
 * A pasted text beside a message. One of a draft (draftKey) can be changed
 * where it opens and taken off; onRemove takes one off anything else, such as
 * a message being changed.
 */
export function PasteChip({ artifact, draftKey, onRemove }: { artifact: PastedText; draftKey?: string; onRemove?: () => void }) {
  const t = useT();
  const remove = onRemove ?? (() => {
    const draft = draftKey ? getState().drafts[draftKey] : undefined;
    if (draft && draftKey) setDraft(draftKey, { ...draft, pastes: draft.pastes?.filter((p) => p.id !== artifact.id) });
  });
  return (
    <span className="file-chip pasted-chip">
      <button type="button" className="paste-open" data-action="paste-preview" onClick={() => void showPreview({ kind: 'paste', artifact, draftKey })}>
        <IconFile size={14} />
        <span>{pasteLabel(artifact.name, t)}</span>
        <span className="muted">{t('pastedLineCount', { count: String(pastedLines(artifact.content)) })}</span>
      </button>
      {(draftKey || onRemove) && (
        <button type="button" className="chip-x" aria-label={t('delete')} data-action="paste-remove" onClick={remove}>
          <IconX size={12} />
        </button>
      )}
    </span>
  );
}

export function PastedTextEditor({ artifact, draftKey }: { artifact: PastedText; draftKey?: string }) {
  const t = useT();
  const draft = useStore((s) => (draftKey ? s.drafts[draftKey] : undefined));
  const activeKey = useStore((s) => chatKey(s.agent, s.session));
  const area = useRef<HTMLTextAreaElement>(null);
  const step = useUndoStep(`paste:${artifact.id}`);
  const current = draft?.pastes?.find((p) => p.id === artifact.id);
  // A stale viewer can never write into another conversation or recreate a sent draft.
  const mine = !!draftKey && draftKey === activeKey;
  const editable = !!current && mine;
  const content = current?.content ?? artifact.content;
  // As the box holds it: given a text it would hold otherwise, the box is filled anew, and its caret lost, at every render.
  const shown = useMemo(() => asShown(content), [content]);
  const change = (value: string) => {
    const latest = draftKey ? getState().drafts[draftKey] : undefined;
    if (!editable || !latest || !draftKey) return;
    const { group, within } = step.of();
    setDraft(draftKey, { ...latest, pastes: latest.pastes?.map((p) => (p.id === artifact.id ? { ...p, content: value } : p)) }, group, within);
  };
  const restore = () => {
    if (!editable || !draft || !draftKey) return;
    setDraft(draftKey, {
      ...draft, text: draft.text + (draft.text ? '\n\n' : '') + shown,
      pastes: draft.pastes?.filter((p) => p.id !== artifact.id),
    });
    focusComposer();
  };
  const copyToDraft = () => {
    const d = getState().drafts[activeKey] ?? emptyDraft;
    const pasted = newPaste(d.pastes ?? [], content);
    setDraft(activeKey, { ...d, pastes: [...(d.pastes ?? []), pasted] });
    void showPreview({ kind: 'paste', artifact: pasted, draftKey: activeKey });
  };
  // The draft's steps are undone here as in the message box; the caret goes to where this text changed.
  const undo = (redo: boolean) => {
    if (!draftKey) return;
    const held = () => getState().drafts[draftKey]?.pastes?.find((p) => p.id === artifact.id)?.content;
    const was = held();
    if (!undoDraft(draftKey, redo)) return;
    const now = held();
    if (was === undefined || now === undefined || was === now) return;
    const at = changedEnd(was, now);
    requestAnimationFrame(() => area.current?.setSelectionRange(at, at));
  };
  return (
    <div className="pasted-editor">
      <div className="pasted-editor-bar">
        <span role="status">{t(editable ? 'pastedSaved' : 'pastedReadOnly')}</span>
        <span>
          {t('pastedLineCount', { count: String(pastedLines(content)) })} · {t('pastedCharCount', { count: content.length.toLocaleString() })}
        </span>
        <button type="button" className="btn small" data-action="paste-restore" onClick={editable ? restore : copyToDraft}>
          {t(editable ? 'pastedRestore' : 'pastedCopyToDraft')}
        </button>
      </div>
      <textarea
        ref={area} key={artifact.id} aria-label={t('pastedContent')} data-action="paste-editor" spellCheck={false} readOnly={!editable} value={shown}
        onChange={(e) => change(e.target.value)}
        onCompositionStart={step.onCompositionStart} onCompositionEnd={step.onCompositionEnd}
        onKeyDown={(e) => {
          // Also for a text an undo here has just taken off the message: the redo gives it back.
          if (e.nativeEvent.isComposing || !(isMac ? e.metaKey : e.ctrlKey) || e.altKey || !mine) return;
          const key = e.key.toLowerCase();
          if (key === 'z' || (!isMac && key === 'y')) {
            e.preventDefault();
            undo(e.shiftKey || key === 'y');
          }
        }}
      />
    </div>
  );
}
