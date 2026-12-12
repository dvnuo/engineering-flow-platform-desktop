import { useEffect, useMemo, useRef, useState, type MouseEvent } from 'react';
import { DEFAULT_LEVEL, api, type Preview, type QuestionRequest } from '../../api';
import {
  computeCodeProposalDiff, computePlanDiff, diffStatsOf, extractProposedCodeBlocks,
  splitPlanSections, splitSectionCodeProposals, type ProposedCodeBlock,
} from '../../chatMode';
import { IconCheck, IconCode, IconEdit, IconEye, IconPlus, IconTrash, IconX } from '../../icons';
import { isMac } from '../../platform';
import { pastedLines } from '../../pastedText';
import { chatOf, closePanel, fail, getState, putPlanPreview, rejectQuestion, replyQuestion, sendTo, setLevel, useStore, useT } from '../../store';
import { copyText, Spinner } from '../Common';
import { DiffView, Markdown } from '../chat/Tools';
import { previewClick } from './Preview';

function CodeProposalCard({ proposal, diff, agent }: { proposal: ProposedCodeBlock; diff: string; agent: string }) {
  const t = useT();
  const [view, setView] = useState<'diff' | 'code'>('diff');
  const showDiff = view === 'diff' && !!diff;
  return (
    <div className="plan-code-proposal" data-proposal-path={proposal.path}>
      {diff && (
        <div className="plan-code-proposal-bar">
          <span className="plan-section-meta">{proposal.path || t('planDiffTitle')}</span>
          <div className="segmented compact">
            <button
              type="button" className={showDiff ? 'on' : ''} data-action="proposal-view-diff"
              onClick={() => setView('diff')}
            >
              {t('planViewDiff')}
            </button>
            <button
              type="button" className={!showDiff ? 'on' : ''} data-action="proposal-view-code"
              onClick={() => setView('code')}
            >
              { proposal.lang || 'code' }
            </button>
          </div>
        </div>
      )}
      {showDiff ? (
        <DiffView text={diff} title={proposal.path || t('planDiffTitle')} />
      ) : (
        <Markdown text={proposal.rawFence} streaming={false} agent={agent} />
      )}
    </div>
  );
}

export interface PlanNote {
  id: string;
  sectionId: string;
  target: string;
  comment: string;
  kind?: 'comment' | 'replace' | 'delete';
  original?: string;
  replacement?: string;
}

function findPlanExitQuestion(questions: QuestionRequest[]): QuestionRequest | undefined {
  return questions.find((q) =>
    q.questions.some((item) => item.header === 'Build Agent' || /^Plan at .+ is complete\./.test(item.text.trim())),
  );
}

export function PlanReview(props: {
  agent: string;
  sessionId: string;
  path: string;
  shown: Preview | null;
  fallbackText?: string;
}) {
  const t = useT();
  const { agent, sessionId, path, shown, fallbackText } = props;
  const chat = useStore((s) => chatOf(s, agent, sessionId || s.session));
  const initialText = shown?.text ?? fallbackText ?? '';
  const [mode, setMode] = useState<'review' | 'diff' | 'edit'>('review');
  const [text, setText] = useState(initialText);
  const [savedText, setSavedText] = useState(initialText);
  const [baseText, setBaseText] = useState(initialText);
  const [saving, setSaving] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [notes, setNotes] = useState<PlanNote[]>([]);
  const [activeSection, setActiveSection] = useState<string | null>(null);
  const [activeTarget, setActiveTarget] = useState('');
  const [activeKind, setActiveKind] = useState<'comment' | 'replace'>('comment');
  const [activeOriginal, setActiveOriginal] = useState('');
  const [draftReplacement, setDraftReplacement] = useState('');
  const [draftNote, setDraftNote] = useState('');
  const [selectionQuote, setSelectionQuote] = useState('');
  const [selectionSectionId, setSelectionSectionId] = useState('');
  const [overallFeedback, setOverallFeedback] = useState('');
  const editedOnDisk = useRef(false);
  const docRef = useRef<HTMLDivElement>(null);

  // Sync when the assistant writes a newer version of the plan file, keeping
  // the previous version as baseText so the Diff view shows what changed.
  useEffect(() => {
    const incoming = shown?.text ?? fallbackText ?? '';
    if (!incoming) return;
    if (!baseText) setBaseText(incoming);
    if (incoming !== savedText && text === savedText) {
      if (savedText.trim()) setBaseText(savedText);
      setText(incoming);
      setSavedText(incoming);
    }
  }, [shown?.text, fallbackText]); // eslint-disable-line react-hooks/exhaustive-deps

  const dirty = text !== savedText;
  const effectivePath = shown?.path || path;
  const sections = useMemo(() => splitPlanSections(text), [text]);
  const proposals = useMemo(() => extractProposedCodeBlocks(text), [text]);
  const [fileTexts, setFileTexts] = useState<Record<string, string | null>>({});
  const lineCount = useMemo(() => pastedLines(text), [text]);
  const planDiff = useMemo(() => computePlanDiff(baseText, text), [baseText, text]);

  // Read current project files referenced by the plan so we can render before/after code diffs.
  useEffect(() => {
    const needed = [...new Set(proposals.map((p) => p.path).filter((p) => p && !(p in fileTexts)))];
    if (needed.length === 0) return;
    let cancelled = false;
    void Promise.all(
      needed.map(async (filePath) => {
        try {
          const res = await api.PreviewFile(agent, filePath);
          return [filePath, res.kind === 'text' ? (res.text ?? '') : null] as const;
        } catch {
          return [filePath, null] as const;
        }
      }),
    ).then((entries) => {
      if (cancelled) return;
      setFileTexts((prev) => ({ ...prev, ...Object.fromEntries(entries) }));
    });
    return () => {
      cancelled = true;
    };
  }, [agent, proposals, fileTexts]);

  const codeDiffItems = useMemo(() => {
    const items: Array<{ proposal: ProposedCodeBlock; diff: string }> = [];
    for (const p of proposals) {
      if (p.isExplicitDiff) {
        const diff = computeCodeProposalDiff(null, p);
        if (diff) items.push({ proposal: p, diff });
      } else if (p.path && p.path in fileTexts) {
        const diff = computeCodeProposalDiff(fileTexts[p.path], p);
        if (diff) items.push({ proposal: p, diff });
      }
    }
    return items;
  }, [proposals, fileTexts]);

  const proposalDiffById = useMemo(
    () => new Map(codeDiffItems.map((item) => [item.proposal.id, item.diff])),
    [codeDiffItems],
  );

  const diffStats = useMemo(() => {
    let add = 0;
    let del = 0;
    for (const item of codeDiffItems) {
      const s = diffStatsOf(item.diff);
      add += s.add;
      del += s.del;
    }
    if (planDiff) {
      const s = diffStatsOf(planDiff);
      add += s.add;
      del += s.del;
    }
    return { add, del };
  }, [codeDiffItems, planDiff]);

  const saveNow = async (content = text): Promise<string> => {
    if (!content.trim()) return effectivePath;
    setSaving(true);
    try {
      const saved = await api.SavePlan(agent, sessionId, effectivePath, content);
      setSavedText(content);
      editedOnDisk.current = true;
      putPlanPreview(saved);
      return saved.path || effectivePath;
    } catch (e) {
      fail(e);
      return effectivePath;
    } finally {
      setSaving(false);
    }
  };

  // Auto-save edits after a short pause while in Edit mode.
  useEffect(() => {
    if (!dirty || mode !== 'edit') return;
    const timer = window.setTimeout(() => {
      void saveNow(text);
    }, 650);
    return () => window.clearTimeout(timer);
  }, [text, dirty, mode]); // eslint-disable-line react-hooks/exhaustive-deps

  const switchView = async (next: 'review' | 'diff' | 'edit') => {
    if (next === mode) return;
    if (dirty) await saveNow(text);
    setMode(next);
  };

  const openNoteBox = (sectionId: string, target: string, kind: 'comment' | 'replace' = 'comment', original = '') => {
    setActiveSection(sectionId);
    setActiveTarget(target);
    setActiveKind(kind);
    setActiveOriginal(original);
    setDraftReplacement(original);
    setDraftNote('');
  };

  const commitNote = () => {
    if (!activeSection) return;
    if (activeKind === 'replace') {
      if (draftReplacement === activeOriginal && !draftNote.trim()) return;
      setNotes((prev) => [
        ...prev,
        {
          id: `note-${Date.now()}-${prev.length + 1}`,
          sectionId: activeSection,
          target: activeTarget,
          comment: draftNote.trim(),
          kind: 'replace',
          original: activeOriginal,
          replacement: draftReplacement,
        },
      ]);
    } else {
      const comment = draftNote.trim();
      if (!comment) return;
      setNotes((prev) => [
        ...prev,
        { id: `note-${Date.now()}-${prev.length + 1}`, sectionId: activeSection, target: activeTarget, comment, kind: 'comment' },
      ]);
    }
    setActiveSection(null);
    setActiveTarget('');
    setActiveOriginal('');
    setDraftReplacement('');
    setDraftNote('');
    setSelectionQuote('');
  };

  const applySnippetChange = async (original: string, replacement: string, noteId?: string) => {
    if (!original || !text.includes(original)) return;
    // A function, so that $& and the like in the new words stay as written.
    const next = text.replace(original, () => replacement);
    setText(next);
    if (noteId) setNotes((prev) => prev.filter((n) => n.id !== noteId));
    setActiveSection(null);
    setSelectionQuote('');
    await saveNow(next);
  };

  const markSelectionDelete = () => {
    if (!selectionQuote) return;
    const secId = selectionSectionId || sections[0]?.id || 'sec-1-1';
    setNotes((prev) => [
      ...prev,
      {
        id: `note-${Date.now()}-${prev.length + 1}`,
        sectionId: secId,
        target: `“${selectionQuote.length > 60 ? `${selectionQuote.slice(0, 60)}…` : selectionQuote}”`,
        comment: '',
        kind: 'delete',
        original: selectionQuote,
        replacement: '',
      },
    ]);
    setSelectionQuote('');
    window.getSelection()?.removeAllRanges();
  };

  const removeNote = (id: string) => {
    setNotes((prev) => prev.filter((n) => n.id !== id));
  };

  const checkSelection = () => {
    const sel = window.getSelection();
    if (!sel || sel.isCollapsed || !docRef.current || !sel.anchorNode || !docRef.current.contains(sel.anchorNode)) {
      setSelectionQuote('');
      return;
    }
    const picked = sel.toString().trim();
    if (picked.length < 3 || picked.length > 1200) {
      setSelectionQuote('');
      return;
    }
    const anchorEl = sel.anchorNode instanceof HTMLElement ? sel.anchorNode : sel.anchorNode.parentElement;
    const secEl = anchorEl?.closest<HTMLElement>('[data-section]');
    setSelectionSectionId(secEl?.dataset.section ?? sections[0]?.id ?? 'sec-1-1');
    setSelectionQuote(picked);
  };

  const onDocClick = (e: MouseEvent) => {
    const target = e.target as HTMLElement;
    const copy = target.closest<HTMLElement>('[data-copy]');
    if (copy) {
      const code = copy.closest('.code')?.querySelector('code')?.textContent ?? '';
      void copyText(code).then((ok) => {
        if (!ok) return;
        copy.classList.add('done');
        setTimeout(() => copy.classList.remove('done'), 1600);
      });
      return;
    }
    previewClick(e, agent);
  };

  const formatNotesBlock = (): string => {
    const lines: string[] = [];
    for (const n of notes) {
      if (n.kind === 'replace' && n.original !== undefined && n.replacement !== undefined) {
        const diff = computePlanDiff(n.original, n.replacement, 1);
        lines.push(`- **Replace ${n.target}**${n.comment ? `: ${n.comment}` : ''}\n\`\`\`diff\n${diff}\n\`\`\``);
      } else if (n.kind === 'delete' && n.original) {
        lines.push(`- **Remove ${n.target}**${n.comment ? `: ${n.comment}` : ''}`);
      } else {
        lines.push(`- **[${n.target}]**: ${n.comment}`);
      }
    }
    if (overallFeedback.trim()) {
      lines.push(`- **Overall**: ${overallFeedback.trim()}`);
    }
    return lines.join('\n');
  };

  const approveAndBuild = async () => {
    if (submitting) return;
    setSubmitting(true);
    try {
      const savedPath = dirty || !shown?.path ? await saveNow(text) : effectivePath;
      const notesBlock = formatNotesBlock();
      const planExit = findPlanExitQuestion(chat.questions);
      // The plan's own conversation, whichever the window shows now; it
      // leaves the plan level for the default one.
      const at = { agent, session: sessionId || getState().session };
      await setLevel(DEFAULT_LEVEL, at.agent, at.session);

      if (planExit && !notesBlock && !editedOnDisk.current) {
        await replyQuestion(planExit.id, [['Yes']], at);
      } else {
        if (planExit) await rejectQuestion(planExit.id, at);
        const parts = [
          `The plan at \`${savedPath}\` has been reviewed and approved${editedOnDisk.current ? ' (including direct edits saved to the file)' : ''}.`,
          'Please read the latest version of that plan file and implement it.',
        ];
        if (notesBlock) {
          parts.push('', '### Implementation Notes', notesBlock);
        }
        await sendTo(at.agent, at.session, parts.join('\n'), []);
      }
      setNotes([]);
      setOverallFeedback('');
      editedOnDisk.current = false;
      closePanel();
    } finally {
      setSubmitting(false);
    }
  };

  const requestChanges = async () => {
    if (submitting) return;
    const notesBlock = formatNotesBlock();
    if (!notesBlock && !dirty && !editedOnDisk.current) return;
    setSubmitting(true);
    try {
      const savedPath = dirty || !shown?.path ? await saveNow(text) : effectivePath;
      const planExit = findPlanExitQuestion(chat.questions);
      const at = { agent, session: sessionId || getState().session };
      await setLevel('plan', at.agent, at.session);
      if (planExit) await rejectQuestion(planExit.id, at);

      const parts = [
        `Please revise the plan at \`${savedPath}\`${editedOnDisk.current ? ' (I also edited the file directly; read the latest file first)' : ''}.`,
      ];
      if (notesBlock) {
        parts.push('', '### Requested Changes', notesBlock);
      }
      await sendTo(at.agent, at.session, parts.join('\n'), []);
      setNotes([]);
      setOverallFeedback('');
      editedOnDisk.current = false;
      closePanel();
    } finally {
      setSubmitting(false);
    }
  };

  const canRequestChanges = notes.length > 0 || overallFeedback.trim().length > 0 || dirty || editedOnDisk.current;

  return (
    <div className="plan-review" data-plan-path={effectivePath}>
      <div className="plan-review-bar">
        <span className="plan-badge">{t('planReviewBadge')}</span>
        <span className="plan-status" role="status">
          {saving ? t('planSaving') : dirty ? t('planUnsaved') : t('planSaved')}
          {' · '}
          {t('pastedLineCount', { count: String(lineCount) })}
          {notes.length > 0 && ` · ${t('planNotesCount', { count: String(notes.length) })}`}
        </span>
        <span className="grow" />
        {mode === 'edit' && dirty && (
          <button type="button" className="btn small" data-action="plan-save" disabled={saving} onClick={() => void saveNow(text)}>
            {t('save')}
          </button>
        )}
        <div className="segmented compact" role="radiogroup" aria-label={t('planReviewBadge')}>
          <button
            type="button" role="radio" aria-checked={mode === 'review'} data-action="plan-mode-review"
            className={mode === 'review' ? 'on' : ''} onClick={() => void switchView('review')}
          >
            <IconEye size={13} />
            <span>{t('planViewReview')}</span>
          </button>
          <button
            type="button" role="radio" aria-checked={mode === 'diff'} data-action="plan-mode-diff"
            className={mode === 'diff' ? 'on' : ''} onClick={() => void switchView('diff')}
          >
            <IconCode size={13} />
            <span>{t('planViewDiff')}</span>
            {(diffStats.add > 0 || diffStats.del > 0) && (
              <span className="diff-stat">
                {diffStats.add > 0 && <span className="plus">+{diffStats.add}</span>}
                {diffStats.del > 0 && <span className="minus">−{diffStats.del}</span>}
              </span>
            )}
          </button>
          <button
            type="button" role="radio" aria-checked={mode === 'edit'} data-action="plan-mode-edit"
            className={mode === 'edit' ? 'on' : ''} onClick={() => void switchView('edit')}
          >
            <IconEdit size={13} />
            <span>{t('planViewEdit')}</span>
          </button>
        </div>
      </div>

      {mode === 'edit' ? (
        <div className="pasted-editor plan-editor-wrap">
          <textarea
            aria-label={t('planViewEdit')} data-action="plan-editor" spellCheck={false} value={text}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if ((isMac ? e.metaKey : e.ctrlKey) && !e.altKey && e.key.toLowerCase() === 's') {
                e.preventDefault();
                void saveNow(text);
              }
            }}
          />
        </div>
      ) : mode === 'diff' ? (
        <div className="preview-doc plan-doc" data-action="plan-diff-view">
          {codeDiffItems.length > 0 && (
            <div className="plan-code-diffs">
              {codeDiffItems.map((item) => (
                <DiffView key={item.proposal.id} text={item.diff} title={item.proposal.path || t('planDiffTitle')} />
              ))}
            </div>
          )}
          {planDiff && (
            <>
              <div className="plan-diff-bar">
                <span className="plan-section-meta">{t('planDiffTitle')}</span>
                <button
                  type="button" className="btn small ghost" data-action="plan-reset-baseline"
                  onClick={() => setBaseText(text)}
                >
                  {t('planDiffBaselineReset')}
                </button>
              </div>
              <DiffView text={planDiff} title={effectivePath} />
            </>
          )}
          {codeDiffItems.length === 0 && !planDiff && (
            <div className="plan-review-hint">{t('planNoDiff')}</div>
          )}
          {notes.some((n) => n.kind === 'replace' || n.kind === 'delete') && (
            <div className="plan-notes">
              {notes.filter((n) => n.kind === 'replace' || n.kind === 'delete').map((n) => {
                const snippetDiff = computePlanDiff(n.original ?? '', n.replacement ?? '', 2);
                return (
                  <div key={n.id} className="plan-note-card block">
                    <div className="plan-note-head">
                      <span className="plan-note-target">{n.target}</span>
                      {n.original && text.includes(n.original) && (
                        <button
                          type="button" className="btn small" data-action="plan-apply-note"
                          onClick={() => void applySnippetChange(n.original!, n.replacement ?? '', n.id)}
                        >
                          <IconCheck size={12} /> {t('planApplyToPlan')}
                        </button>
                      )}
                      <button type="button" className="icon-btn sm" title={t('delete')} onClick={() => removeNote(n.id)}>
                        <IconX size={13} />
                      </button>
                    </div>
                    {n.comment && <div className="plan-note-body">{n.comment}</div>}
                    {snippetDiff && <DiffView text={snippetDiff} title={n.target} />}
                  </div>
                );
              })}
            </div>
          )}
        </div>
      ) : (
        <div
          ref={docRef} className="preview-doc plan-doc"
          onMouseUp={checkSelection} onKeyUp={checkSelection}
          onClick={onDocClick}
        >
          <div className="plan-review-hint">{t('planAnnotateHint')}</div>
          {selectionQuote && (
            <div className="plan-selection-bar">
              <span className="plan-selection-quote">“{selectionQuote}”</span>
              <button
                type="button" className="btn small" data-action="plan-annotate-selection"
                onClick={() => openNoteBox(selectionSectionId || sections[0]?.id || 'sec-1-1', `“${selectionQuote.length > 60 ? `${selectionQuote.slice(0, 60)}…` : selectionQuote}”`, 'comment')}
              >
                <IconPlus size={12} /> {t('planAddNote')}
              </button>
              <button
                type="button" className="btn small" data-action="plan-replace-selection"
                onClick={() => openNoteBox(selectionSectionId || sections[0]?.id || 'sec-1-1', `“${selectionQuote.length > 60 ? `${selectionQuote.slice(0, 60)}…` : selectionQuote}”`, 'replace', selectionQuote)}
              >
                <IconEdit size={12} /> {t('planReplaceSelection')}
              </button>
              <button
                type="button" className="btn small ghost" data-action="plan-delete-selection"
                onClick={markSelectionDelete}
              >
                <IconTrash size={12} /> {t('planDeleteSelection')}
              </button>
            </div>
          )}
          {sections.map((sec) => {
            const sectionNotes = notes.filter((n) => n.sectionId === sec.id);
            const addingHere = activeSection === sec.id;
            const liveReplaceDiff = addingHere && activeKind === 'replace'
              ? computePlanDiff(activeOriginal, draftReplacement, 2)
              : '';
            const segments = splitSectionCodeProposals(sec, text);
            return (
              <div key={sec.id} className={`plan-section${sectionNotes.length > 0 ? ' annotated' : ''}`} data-section={sec.id}>
                <div className="plan-section-bar">
                  <span className="plan-section-meta">
                    {sec.heading} · L{sec.startLine}–{sec.endLine}
                  </span>
                  <button
                    type="button" className="plan-note-btn" data-action="plan-section-note"
                    onClick={() => openNoteBox(sec.id, `${sec.heading} (L${sec.startLine}–${sec.endLine})`, 'comment')}
                  >
                    <IconPlus size={12} /> {t('planAddNote')}
                  </button>
                </div>
                {segments.map((seg, idx) =>
                  seg.kind === 'markdown' ? (
                    <Markdown key={idx} text={seg.text} streaming={false} agent={agent} />
                  ) : (
                    <CodeProposalCard
                      key={seg.proposal.id}
                      proposal={seg.proposal}
                      diff={proposalDiffById.get(seg.proposal.id) ?? ''}
                      agent={agent}
                    />
                  ),
                )}
                {sectionNotes.length > 0 && (
                  <div className="plan-notes">
                    {sectionNotes.map((n) => {
                      const snippetDiff = (n.kind === 'replace' || n.kind === 'delete') && n.original !== undefined
                        ? computePlanDiff(n.original, n.replacement ?? '', 2)
                        : '';
                      return (
                        <div key={n.id} className={`plan-note-card${snippetDiff ? ' block' : ''}`}>
                          <div className="plan-note-head">
                            <span className="plan-note-target">{n.target}</span>
                            {snippetDiff && n.original && text.includes(n.original) && (
                              <button
                                type="button" className="btn small" data-action="plan-apply-note"
                                onClick={() => void applySnippetChange(n.original!, n.replacement ?? '', n.id)}
                              >
                                <IconCheck size={12} /> {t('planApplyToPlan')}
                              </button>
                            )}
                            <button type="button" className="icon-btn sm" title={t('delete')} onClick={() => removeNote(n.id)}>
                              <IconX size={13} />
                            </button>
                          </div>
                          {n.comment && <div className="plan-note-body">{n.comment}</div>}
                          {snippetDiff && <DiffView text={snippetDiff} title={n.target} />}
                        </div>
                      );
                    })}
                  </div>
                )}
                {addingHere && (
                  <div className="plan-note-composer">
                    <div className="plan-note-composer-head">
                      {activeKind === 'replace' ? `${t('planReplaceSelection')}: ${activeTarget}` : activeTarget}
                    </div>
                    {activeKind === 'replace' && (
                      <>
                        <div className="plan-section-meta">{t('planReplacementLabel')}</div>
                        <textarea
                          rows={Math.min(8, Math.max(3, activeOriginal.split('\n').length + 1))}
                          autoFocus value={draftReplacement} spellCheck={false}
                          className="plan-replace-input" data-action="plan-replace-input"
                          onChange={(e) => setDraftReplacement(e.target.value)}
                        />
                        {liveReplaceDiff && <DiffView text={liveReplaceDiff} title={t('planDiffTitle')} />}
                      </>
                    )}
                    <textarea
                      rows={2} autoFocus={activeKind !== 'replace'} value={draftNote} placeholder={t('planNotePlaceholder')}
                      data-action="plan-note-input"
                      onChange={(e) => setDraftNote(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.nativeEvent.isComposing || e.keyCode === 229) return;
                        if (e.key === 'Escape') {
                          e.preventDefault();
                          setActiveSection(null);
                        } else if (e.key === 'Enter' && !e.shiftKey) {
                          e.preventDefault();
                          commitNote();
                        }
                      }}
                    />
                    <div className="plan-note-composer-actions">
                      <span className="grow" />
                      <button type="button" className="btn small ghost" onClick={() => setActiveSection(null)}>{t('cancel')}</button>
                      {activeKind === 'replace' && activeOriginal && text.includes(activeOriginal) && (
                        <button
                          type="button" className="btn small" data-action="plan-replace-apply"
                          disabled={draftReplacement === activeOriginal}
                          onClick={() => void applySnippetChange(activeOriginal, draftReplacement)}
                        >
                          <IconCheck size={12} /> {t('planApplyToPlan')}
                        </button>
                      )}
                      <button
                        type="button" className="btn small primary" data-action="plan-note-save"
                        disabled={activeKind === 'replace' ? draftReplacement === activeOriginal && !draftNote.trim() : !draftNote.trim()}
                        onClick={commitNote}
                      >
                        {t('planAddNote')}
                      </button>
                    </div>
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}

      <div className="plan-review-foot">
        <input
          className="plan-feedback-input" value={overallFeedback} disabled={submitting}
          placeholder={t('planFeedbackPlaceholder')} data-action="plan-feedback-input"
          onChange={(e) => setOverallFeedback(e.target.value)}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing || e.keyCode === 229) return;
            if (e.key === 'Enter' && canRequestChanges) {
              e.preventDefault();
              void requestChanges();
            }
          }}
        />
        <div className="plan-review-actions">
          <button
            type="button" className="btn small" data-action="plan-request-changes"
            disabled={submitting || !canRequestChanges} onClick={() => void requestChanges()}
          >
            {t('planRequestChanges')}
          </button>
          <span className="grow" />
          <button
            type="button" className="btn small primary" data-action="plan-approve-build"
            disabled={submitting || !text.trim()} onClick={() => void approveAndBuild()}
          >
            {submitting ? <Spinner size={12} /> : <IconCheck size={14} />}
            <span>{t('planApproveBuild')}</span>
          </button>
        </div>
      </div>
    </div>
  );
}
