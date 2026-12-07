import { useEffect, useId, useRef, useState, type JSX, type KeyboardEvent as KeyEvent, type MouseEvent } from 'react';
import { api, errorText, type AgentView, type Attachment, type StarterCard, type StarterField } from '../api';
import { getState, loadKit, send, useStore, useT } from '../store';
import {
  IconAlert, IconBook, IconBookText, IconBox, IconBranch, IconBrain, IconBug, IconBuilding, IconChat, IconClipboard, IconClipboardList, IconCode,
  IconCompass, IconEdit, IconEye, IconFile, IconFileText, IconFolder, IconFork, IconGauge, IconGlobe, IconGrid, IconLayers, IconList, IconPackageSearch,
  IconPhone, IconPlay, IconPlug, IconPullRequest, IconRefresh, IconRocket, IconScroll, IconSearch, IconServer, IconSettings, IconShield, IconSparkles,
  IconStethoscope, IconTerminal, IconTool, IconUsers, IconWorkflow, IconX,
} from '../icons';
import { Modal } from './Common';
import { previewClick } from './Preview';
import { Markdown } from './Tools';

// What a conversation with no messages yet offers, from the kit's
// portal/welcome.md and portal/cards.yaml (internal/kit/starters.go): words
// under the greeting, and cards that start the conversation. A card does what
// it does in the Portal's chat: it sends at once, or asks for what it needs in
// a small form first and then sends what the form makes of the answers.

/** The cards' icons, by their Lucide names; any other is the sparkles. */
const icons: Record<string, (p: { size?: number }) => JSX.Element> = {
  sparkles: IconSparkles, 'file-text': IconFileText, file: IconFile, 'clipboard-check': IconClipboard, 'clipboard-list': IconClipboardList,
  'book-open': IconBook, 'book-text': IconBookText, 'git-pull-request': IconPullRequest, 'git-branch': IconBranch, 'git-fork': IconFork,
  'package-search': IconPackageSearch, package: IconBox, box: IconBox, 'scroll-text': IconScroll, smartphone: IconPhone,
  stethoscope: IconStethoscope, 'triangle-alert': IconAlert, 'alert-triangle': IconAlert, workflow: IconWorkflow, bug: IconBug,
  code: IconCode, 'code-xml': IconCode, search: IconSearch, gauge: IconGauge, 'server-cog': IconServer, server: IconServer, layers: IconLayers,
  rocket: IconRocket, compass: IconCompass, terminal: IconTerminal, globe: IconGlobe, users: IconUsers, folder: IconFolder, wrench: IconTool,
  shield: IconShield, 'shield-check': IconShield, brain: IconBrain, list: IconList, 'list-checks': IconList, settings: IconSettings,
  'message-square': IconChat, 'message-circle': IconChat, building: IconBuilding, play: IconPlay, eye: IconEye, 'layout-grid': IconGrid,
  'refresh-cw': IconRefresh, pencil: IconEdit, plug: IconPlug,
};

function StarterIcon({ name }: { name: string }) {
  const Shown = icons[name] ?? IconSparkles;
  return <Shown size={16} />;
}

/** What the agent's kit says a conversation starts with; read when it is not known yet. No agent, nothing. */
export function useStarters(agent: string): { welcome: string; cards: StarterCard[] } {
  const status = useStore((s) => s.kits[agent]?.status);
  const known = status !== undefined;
  useEffect(() => {
    if (agent && !known) void loadKit(agent, true);
  }, [agent, known]);
  return { welcome: status?.welcome ?? '', cards: status?.cards ?? [] };
}

/** A file of the project or a block opens in the preview, as in a reply; a web link opens in the browser, not in the app's window. */
function followLink(e: MouseEvent) {
  const link = (e.target as HTMLElement).closest<HTMLAnchorElement>('a[href]');
  if (!link) return;
  e.preventDefault();
  if (/^https?:/i.test(link.getAttribute('href') ?? '')) void api.OpenExternal(link.href);
}

export function Welcome({ agent, text }: { agent: string; text: string }) {
  return (
    <div className="home-welcome" onClick={(e) => previewClick(e, agent) || followLink(e)}>
      <Markdown text={text} streaming={false} agent={agent} />
    </div>
  );
}

const isForm = (card: StarterCard) => Boolean(card.fields?.length && card.template);

/** The cards first shown; the rest are a click away. */
const firstShown = 6;

/** The cards of the agent's kit, or the app's own suggestions when it has none. */
export function Starters({ agent, cards }: { agent: AgentView; cards: StarterCard[] }) {
  const t = useT();
  const [all, setAll] = useState(false);
  const [asking, setAsking] = useState<StarterCard | null>(null);
  const off = agent.sandbox === 'missing';

  if (cards.length === 0) {
    // A suggestion is sent as it is, as a message the user could have written.
    return (
      <div className="chips">
        {(['suggest1', 'suggest2', 'suggest3'] as const).map((key) => (
          <button key={key} type="button" className="chip" disabled={off} onClick={() => void send(t(key))}>
            {t(key)}
          </button>
        ))}
      </div>
    );
  }

  const start = (card: StarterCard) => {
    if (isForm(card) || card.input) {
      setAsking(card);
      return;
    }
    const prompt = card.prompt.trim();
    if (prompt) void send(prompt);
  };
  const shown = all ? cards : cards.slice(0, firstShown);
  return (
    <>
      <div className="starters" data-starters={cards.length}>
        {shown.map((card, at) => (
          <button key={at} type="button" className="starter" disabled={off} onClick={() => start(card)} data-starter={at}>
            <span className="starter-icon"><StarterIcon name={card.icon} /></span>
            <span className="starter-text">
              <strong>{card.title}</strong>
              {card.description && <small>{card.description}</small>}
            </span>
          </button>
        ))}
      </div>
      {cards.length > firstShown && (
        <button type="button" className="starters-more" onClick={() => setAll(!all)} aria-expanded={all}>
          {all ? t('starterFewer') : t('starterAll', { count: String(cards.length) })}
        </button>
      )}
      {asking && <CardForm agent={agent.name} card={asking} onClose={() => setAsking(null)} />}
    </>
  );
}

/**
 * A form's prompt: each {{name}} replaced by that field's value, a line whose
 * placeholders all came out empty left out (an optional field left blank takes
 * its sentence with it), and blank runs closed up. As the Portal makes it.
 */
export function composeTemplate(template: string, values: Record<string, string>): string {
  const lines = template.split('\n').flatMap((line) => {
    let named = 0;
    let filled = 0;
    const text = line.replace(/\{\{\s*([a-z][a-z0-9_]*)\s*\}\}/g, (_match, name: string) => {
      named += 1;
      const value = (values[name] ?? '').trim();
      if (value) filled += 1;
      return value;
    });
    return named > 0 && filled === 0 ? [] : [text];
  });
  return lines.join('\n').replace(/\n{3,}/g, '\n\n').trim();
}

/** The one value a card with an input asks for, as a field of the form. */
function inputField(card: StarterCard): StarterField {
  const input = card.input!;
  return { name: 'input', label: input.label || 'Details', type: input.multiline ? 'textarea' : 'text', placeholder: input.placeholder, required: true };
}

const firstOf = (value: StarterField['default']) => (Array.isArray(value) ? value[0] ?? '' : value ?? '');

/**
 * Asks for what a card needs. A list to pick from (a field's source) is not
 * offered yet: such a field is a plain text box.
 */
function CardForm({ agent, card, onClose }: { agent: string; card: StarterCard; onClose: () => void }) {
  const t = useT();
  const id = useId();
  const box = useRef<HTMLFormElement>(null);
  const form = isForm(card);
  const fields = form ? card.fields! : [inputField(card)];
  const [text, setText] = useState<Record<string, string>>(() =>
    Object.fromEntries(fields.filter((f) => f.type === 'text' || f.type === 'textarea').map((f) => [f.name, firstOf(f.default)])),
  );
  const [chosen, setChosen] = useState<Record<string, string[]>>(() =>
    Object.fromEntries(fields.filter((f) => f.type === 'choice').map((f) => [f.name, f.default === undefined ? [] : ([] as string[]).concat(f.default)])),
  );
  const [files, setFiles] = useState<Record<string, Attachment>>({});
  const [problems, setProblems] = useState<Record<string, string>>({});
  const [picking, setPicking] = useState(false);

  const problem = (name: string, why: string) => setProblems((p) => ({ ...p, [name]: why }));
  const valueOf = (f: StarterField): string => {
    if (f.type === 'choice') return (f.options ?? []).filter((o) => chosen[f.name]?.includes(o.value)).map((o) => o.value).join(', ');
    if (f.type === 'file') return files[f.name]?.name ?? '';
    return (text[f.name] ?? '').trim();
  };

  const pick = async (f: StarterField) => {
    setPicking(true);
    try {
      const file = (await api.AttachFiles(agent)).find((a) => !a.path.endsWith('/'));
      if (!file) return; // cancelled
      const endings = f.accept ?? [];
      if (endings.length && !endings.some((e) => file.name.toLowerCase().endsWith(e))) {
        problem(f.name, t('starterFileType', { types: endings.join(' / ') }));
        return;
      }
      setFiles((all) => ({ ...all, [f.name]: file }));
      problem(f.name, '');
    } catch (e) {
      problem(f.name, errorText(e));
    } finally {
      setPicking(false);
    }
  };

  const submit = () => {
    const values = Object.fromEntries(fields.map((f) => [f.name, valueOf(f)]));
    const missing = fields.filter((f) => f.required !== false && !values[f.name]);
    if (missing.length) {
      setProblems((p) => ({ ...p, ...Object.fromEntries(missing.map((f) => [f.name, t('starterNeeded')])) }));
      box.current?.querySelector<HTMLElement>(`[data-starter-field="${missing[0].name}"] input, [data-starter-field="${missing[0].name}"] textarea, [data-starter-field="${missing[0].name}"] button`)?.focus();
      return;
    }
    const prompt = form ? composeTemplate(card.template!, values) : card.prompt.split('{{input}}').join(values.input).trim();
    const attached = fields.flatMap((f) => (f.type === 'file' && files[f.name] ? [files[f.name]] : []));
    onClose();
    // Nothing is sent to an agent the member has moved away from meanwhile.
    if (prompt && getState().agent === agent) void send(prompt, attached);
  };

  // A long answer has the Enter key for its lines: Ctrl+Enter (Cmd on a Mac) sends it.
  const onKeyDown = (e: KeyEvent<HTMLTextAreaElement>) => {
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
      e.preventDefault();
      submit();
    }
  };

  return (
    <Modal
      title={card.title} onClose={onClose} busy={picking}
      footer={
        <>
          <span className="grow" />
          <button type="button" className="btn" onClick={onClose} disabled={picking}>{t('cancel')}</button>
          <button type="submit" form={id} className="btn primary" disabled={picking}>{t('send')}</button>
        </>
      }
    >
      {card.description && <p className="lead">{card.description}</p>}
      <form
        id={id} ref={box} className="starter-form" noValidate
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        {fields.map((f) => {
          const inputId = `${id}-${f.name}`;
          const why = problems[f.name];
          const label = (
            <label className="starter-label" htmlFor={inputId}>
              {f.label}
              {f.required === false && <span className="starter-optional"> {t('optional')}</span>}
            </label>
          );
          let control: JSX.Element;
          if (f.type === 'choice') {
            const picked = chosen[f.name] ?? [];
            control = (
              <div className="conn-choices" role={f.multiple ? 'group' : 'radiogroup'} aria-label={f.label}>
                {(f.options ?? []).map((o, at) => (
                  <label key={o.value} className={`conn-choice${picked.includes(o.value) ? ' on' : ''}`}>
                    <input
                      id={at === 0 ? inputId : undefined} type={f.multiple ? 'checkbox' : 'radio'} name={inputId} value={o.value}
                      checked={picked.includes(o.value)}
                      onChange={(e) => {
                        const next = f.multiple ? (e.target.checked ? [...picked, o.value] : picked.filter((v) => v !== o.value)) : [o.value];
                        setChosen((all) => ({ ...all, [f.name]: next }));
                        problem(f.name, '');
                      }}
                    />
                    {o.label}
                  </label>
                ))}
              </div>
            );
          } else if (f.type === 'file') {
            const file = files[f.name];
            control = file ? (
              <div className="starter-file">
                <span title={file.path}>{file.name}</span>
                <button
                  type="button" className="icon-btn sm" aria-label={t('cancel')}
                  onClick={() => setFiles((all) => Object.fromEntries(Object.entries(all).filter(([name]) => name !== f.name)))}
                >
                  <IconX size={14} />
                </button>
              </div>
            ) : (
              <button id={inputId} type="button" className="btn" disabled={picking} onClick={() => void pick(f)}>{t('starterPickFile')}</button>
            );
          } else if (f.type === 'textarea') {
            control = (
              <textarea
                id={inputId} rows={3} value={text[f.name] ?? ''} placeholder={f.placeholder} spellCheck={false} onKeyDown={onKeyDown}
                onChange={(e) => {
                  setText((all) => ({ ...all, [f.name]: e.target.value }));
                  problem(f.name, '');
                }}
              />
            );
          } else {
            control = (
              <input
                id={inputId} type="text" value={text[f.name] ?? ''} placeholder={f.placeholder} spellCheck={false} autoComplete="off"
                onChange={(e) => {
                  setText((all) => ({ ...all, [f.name]: e.target.value }));
                  problem(f.name, '');
                }}
              />
            );
          }
          return (
            <div key={f.name} className={`field starter-field${why ? ' invalid' : ''}`} data-starter-field={f.name}>
              {label}
              {control}
              {why && <small className="bad">{why}</small>}
            </div>
          );
        })}
      </form>
    </Modal>
  );
}
