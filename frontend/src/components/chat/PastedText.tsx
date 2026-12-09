import { useStore, useT, getState, setDraft, showPreview, focusComposer, undoDraft, chatKey, emptyDraft } from '../../store';
import { pastedLines, type PastedText } from '../../pastedText';
import { isMac } from '../../platform';
import { IconFile, IconX } from '../../icons';

export function PasteChip({ artifact, draftKey }: { artifact: PastedText; draftKey?: string }) {
  const t = useT();
  const remove = () => {
    const draft = draftKey ? getState().drafts[draftKey] : undefined;
    if (draft && draftKey) setDraft(draftKey, { ...draft, pastes: draft.pastes?.filter((p) => p.id !== artifact.id) });
  };
  return <span className="file-chip pasted-chip">
    <button type="button" className="paste-open" data-action="paste-preview" onClick={() => void showPreview({ kind: 'paste', artifact, draftKey })}>
      <IconFile size={14} /><span>{artifact.name}</span><span className="muted">{t('pastedLineCount', { count: String(pastedLines(artifact.content)) })}</span>
    </button>
    {draftKey && <button type="button" className="chip-x" aria-label={t('delete')} data-action="paste-remove" onClick={remove}><IconX size={12} /></button>}
  </span>;
}

export function PastedTextEditor({ artifact, draftKey }: { artifact: PastedText; draftKey?: string }) {
  const t = useT();
  const draft = useStore((s) => draftKey ? s.drafts[draftKey] : undefined);
  const activeKey = useStore((s) => chatKey(s.agent, s.session));
  const current = draft?.pastes?.find((p) => p.id === artifact.id);
  // A stale viewer can never write into another conversation or recreate a sent draft.
  const editable = !!current && draftKey === activeKey;
  const content = current?.content ?? artifact.content;
  const change = (value: string) => {
    const latest = draftKey ? getState().drafts[draftKey] : undefined;
    if (!editable || !latest || !draftKey) return;
    setDraft(draftKey, { ...latest, pastes: latest.pastes?.map((p) => p.id === artifact.id ? { ...p, content: value } : p) }, `paste:${artifact.id}`);
  };
  const restore = () => {
    if (!editable || !draft || !draftKey) return;
    setDraft(draftKey, { ...draft, text: draft.text + (draft.text ? '\n\n' : '') + content,
      pastes: draft.pastes?.filter((p) => p.id !== artifact.id) });
    focusComposer();
  };
  const copyToDraft = () => {
    const d = getState().drafts[activeKey] ?? emptyDraft;
    let n = 1;
    while (d.pastes?.some((p) => p.name === `Pasted text #${n}`)) n++;
    const pasted = { ...artifact, id: crypto.randomUUID(), name: `Pasted text #${n}`, content };
    setDraft(activeKey, { ...d, pastes: [...(d.pastes ?? []), pasted] });
    void showPreview({ kind: 'paste', artifact: pasted, draftKey: activeKey });
  };
  return <div className="pasted-editor">
    <div className="pasted-editor-bar"><span role="status">{t(editable ? 'pastedSaved' : 'pastedReadOnly')}</span>
      <span>{t('pastedLineCount', { count: String(pastedLines(content)) })} · {content.length.toLocaleString()}</span>
      <button type="button" className="btn small" data-action="paste-restore" onClick={editable ? restore : copyToDraft}>{t(editable ? 'pastedRestore' : 'pastedCopyToDraft')}</button>
    </div>
    <textarea key={artifact.id} aria-label={t('pastedContent')} data-action="paste-editor" spellCheck={false} readOnly={!editable} value={content}
      onChange={(e) => change(e.target.value)} onKeyDown={(e) => {
        if (e.nativeEvent.isComposing || !(isMac ? e.metaKey : e.ctrlKey) || e.altKey || !editable || !draftKey) return;
        if (e.key.toLowerCase() === 'z' || (!isMac && e.key.toLowerCase() === 'y')) {
          e.preventDefault(); undoDraft(draftKey, e.shiftKey || e.key.toLowerCase() === 'y');
        }
      }} />
  </div>;
}
