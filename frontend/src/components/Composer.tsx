import { useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import { api, type AgentView, type Attachment } from '../api';
import { abort, fail, send, setModel, useStore, useT, type Chat } from '../store';
import { IconArrowUp, IconChevronDown, IconClip, IconFile, IconStop, IconX } from '../icons';
import { Menu, type MenuItem } from './Common';

const noCommands: never[] = [];

export function Composer({ agent, chat, seed }: { agent: AgentView; chat: Chat; seed: { text: string; nonce: number } }) {
  const t = useT();
  const [text, setText] = useState('');
  const [files, setFiles] = useState<Attachment[]>([]);
  const [pick, setPick] = useState(0);
  const [menuOff, setMenuOff] = useState(false); // the user closed the skill menu with Escape
  const area = useRef<HTMLTextAreaElement>(null);
  const commands = useStore((s) => s.commands[agent.name]) ?? noCommands;
  const models = useStore((s) => s.models[agent.name]);
  const seeded = useRef(seed.nonce);

  // A suggestion chip fills the box; the user still decides to send.
  useEffect(() => {
    if (seed.nonce !== seeded.current) {
      seeded.current = seed.nonce;
      setText(seed.text);
      area.current?.focus();
    }
  }, [seed]);

  useEffect(() => {
    area.current?.focus();
  }, []);

  useLayoutEffect(() => {
    const el = area.current;
    if (!el) return;
    el.style.height = 'auto';
    el.style.height = `${Math.min(el.scrollHeight, 260)}px`;
  }, [text]);

  // The skill menu shows while the box holds only "/" and part of a name.
  const typed = /^\/([\w.:-]*)$/.exec(text);
  const matches = useMemo(() => {
    if (!typed) return noCommands;
    const q = typed[1].toLowerCase();
    return commands.filter((c) => c.name.toLowerCase().includes(q)).sort((a, b) => {
      const pa = a.name.toLowerCase().startsWith(q) ? 0 : 1;
      const pb = b.name.toLowerCase().startsWith(q) ? 0 : 1;
      return pa - pb || a.name.localeCompare(b.name);
    });
  }, [typed?.[1], commands]); // eslint-disable-line react-hooks/exhaustive-deps
  const menuOpen = !!typed && !menuOff && matches.length > 0;
  const chosen = Math.min(pick, Math.max(0, matches.length - 1));

  const change = (value: string) => {
    setText(value);
    setPick(0);
    setMenuOff(false);
  };

  const complete = (name: string) => {
    change(`/${name} `);
    area.current?.focus();
  };

  const canSend = text.trim().length > 0 && !chat.busy && agent.sandbox !== 'missing';

  const submit = () => {
    if (!canSend) return;
    const message = text;
    const attached = files;
    setText('');
    setFiles([]);
    void send(message, attached);
  };

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing || e.keyCode === 229) return; // an input method is still composing
    if (menuOpen) {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        const step = e.key === 'ArrowDown' ? 1 : -1;
        setPick((chosen + step + matches.length) % matches.length);
        return;
      }
      if (e.key === 'Enter' || e.key === 'Tab') {
        e.preventDefault();
        complete(matches[chosen].name);
        return;
      }
      if (e.key === 'Escape') {
        e.preventDefault();
        setMenuOff(true);
        return;
      }
    }
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      submit();
    }
  };

  const attach = async () => {
    try {
      const picked = await api.AttachFiles(agent.name);
      if (picked?.length) setFiles((old) => [...old, ...picked.filter((p) => !old.some((o) => o.path === p.path))]);
    } catch (e) {
      fail(e);
    }
    area.current?.focus();
  };

  const modelItems: MenuItem[] = [];
  let modelLabel = t('model');
  if (models) {
    const fallback = models.items.find((m) => m.id === models.default);
    const current = models.items.find((m) => m.id === agent.model);
    modelLabel = current?.name ?? fallback?.name ?? t('defaultModel');
    modelItems.push({
      label: t('defaultModel'), hint: fallback?.name, checked: !current,
      onSelect: () => void setModel(agent.name, ''),
    });
    let provider = '';
    for (const m of models.items) {
      if (m.provider !== provider) {
        provider = m.provider;
        modelItems.push({ label: m.providerName, heading: true });
      }
      modelItems.push({ label: m.name, checked: m.id === agent.model, onSelect: () => void setModel(agent.name, m.id) });
    }
  }

  return (
    <div className="composer-wrap">
      {menuOpen && (
        <div className="slash" role="listbox" aria-label={t('skills')}>
          <div className="slash-title">{t('skills')}</div>
          {matches.map((c, i) => (
            <button
              key={c.name} type="button" role="option" aria-selected={i === chosen}
              className={`slash-item${i === chosen ? ' active' : ''}`}
              onMouseEnter={() => setPick(i)}
              onMouseDown={(e) => {
                e.preventDefault();
                complete(c.name);
              }}
            >
              <span className="slash-name">/{c.name}</span>
              <span className="slash-desc">{c.description}</span>
            </button>
          ))}
        </div>
      )}
      <div className="composer">
        {files.length > 0 && (
          <div className="attachments">
            {files.map((f) => (
              <span key={f.path} className="file-chip" title={f.path}>
                <IconFile size={14} />
                {f.name}
                <button type="button" className="chip-x" aria-label={t('delete')} onClick={() => setFiles(files.filter((x) => x.path !== f.path))}>
                  <IconX size={12} />
                </button>
              </span>
            ))}
          </div>
        )}
        <textarea
          ref={area} rows={1} value={text} spellCheck={false}
          placeholder={t('placeholder', { agent: agent.name })}
          onChange={(e) => change(e.target.value)}
          onKeyDown={onKeyDown}
        />
        <div className="composer-bar">
          <button type="button" className="icon-btn" title={t('attach')} onClick={() => void attach()}><IconClip /></button>
          <Menu items={modelItems} className="model-btn" up title={t('model')} disabled={!models}>
            <span>{modelLabel}</span>
            <IconChevronDown size={14} />
          </Menu>
          <span className="grow" />
          {chat.busy ? (
            <button type="button" className="send stop" title={t('stopTurn')} onClick={() => void abort()}><IconStop /></button>
          ) : (
            <button type="button" className="send" title={t('send')} disabled={!canSend} onClick={submit}><IconArrowUp /></button>
          )}
        </div>
      </div>
    </div>
  );
}
