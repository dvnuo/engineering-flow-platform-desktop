// The Files tab of the panel beside a conversation: the assistant's project
// folder as a tree, read one folder at a time. A file opens in the Preview
// tab. The folders shown are read again when a turn of the assistant ends,
// when the window comes back to the front, and with the refresh button.

import { useCallback, useEffect, useRef, useState } from 'react';
import { api, errorText, type AgentView, type FileList } from '../../api';
import { fail, showPreview, useStore, useT } from '../../store';
import { IconChevron, IconFile, IconFolder, IconRefresh, IconWindow } from '../../icons';
import { Spinner } from '../Common';

const ROOT = '/workspace';

interface Folder {
  list: FileList | null;
  error: string;
}

/** Which folders were open, by assistant: they stay open when the tab comes back. */
const openBefore = new Map<string, Set<string>>();

export function FilesTab({ agent }: { agent: AgentView }) {
  const t = useT();
  const [folders, setFolders] = useState<Record<string, Folder>>({});
  const [open, setOpen] = useState<Set<string>>(() => openBefore.get(agent.name) ?? new Set([ROOT]));
  const [busy, setBusy] = useState(false);
  const shown = useStore((s) => (s.preview?.source.kind === 'file' && s.preview.source.agent === agent.name ? s.preview.source.path : ''));
  // Whether a turn of this assistant is running, in any of its conversations.
  const working = useStore((s) => Object.entries(s.chats).some(([key, c]) => c.busy && key.startsWith(`${agent.name}\n`)));
  const openRef = useRef(open);
  openRef.current = open;
  // The latest reading asked for, by folder: an answer to an older one that comes later is left out.
  const asked = useRef(new Map<string, number>());

  useEffect(() => {
    openBefore.set(agent.name, open);
  }, [agent.name, open]);

  const read = useCallback(
    async (paths: string[]) => {
      const read = await Promise.all(
        paths.map(async (path): Promise<[string, Folder, number]> => {
          const n = (asked.current.get(path) ?? 0) + 1;
          asked.current.set(path, n);
          try {
            return [path, { list: await api.ProjectFiles(agent.name, path), error: '' }, n];
          } catch (e) {
            return [path, { list: null, error: errorText(e) }, n];
          }
        }),
      );
      const latest = read.filter(([path, , n]) => asked.current.get(path) === n);
      if (latest.length) setFolders((before) => ({ ...before, ...Object.fromEntries(latest.map(([path, folder]) => [path, folder])) }));
    },
    [agent.name],
  );

  const readOpen = useCallback(async () => {
    setBusy(true);
    try {
      await read([...openRef.current]);
    } finally {
      setBusy(false);
    }
  }, [read]);

  // At first, and when a turn ends: the assistant may have written files.
  useEffect(() => {
    if (!working) void readOpen();
  }, [working, readOpen]);

  useEffect(() => {
    const back = () => {
      if (document.visibilityState === 'visible') void readOpen();
    };
    window.addEventListener('focus', back);
    document.addEventListener('visibilitychange', back);
    return () => {
      window.removeEventListener('focus', back);
      document.removeEventListener('visibilitychange', back);
    };
  }, [readOpen]);

  const toggle = (path: string) => {
    const next = new Set(open);
    if (next.has(path)) {
      for (const p of next) if (p === path || p.startsWith(`${path}/`)) next.delete(p);
    } else {
      next.add(path);
      void read([path]);
    }
    setOpen(next);
  };

  const folderName = agent.workspace.split(/[\\/]/).filter(Boolean).pop() ?? agent.workspace;
  return (
    <div className="files-tab">
      <div className="files-head">
        <IconFolder size={14} />
        <span className="files-name" title={agent.workspace}>{folderName}</span>
        {busy && <Spinner />}
        <span className="grow" />
        <button type="button" className="icon-btn" title={t('filesRefresh')} data-action="files-refresh" onClick={() => void readOpen()}>
          <IconRefresh size={15} />
        </button>
        <button type="button" className="icon-btn" title={t('openFolder')} onClick={() => void api.OpenWorkspace(agent.name).catch(fail)}>
          <IconWindow size={15} />
        </button>
      </div>
      <div className="files-tree" role="tree" aria-label={folderName}>
        <Rows path={ROOT} depth={0} folders={folders} open={open} shown={shown} toggle={toggle} agent={agent.name} />
      </div>
    </div>
  );
}

function Rows(props: {
  path: string;
  depth: number;
  folders: Record<string, Folder>;
  open: Set<string>;
  shown: string;
  toggle: (path: string) => void;
  agent: string;
}) {
  const t = useT();
  const { path, depth, folders, open, shown, toggle, agent } = props;
  const folder = folders[path];
  const pad = { paddingLeft: 8 + depth * 14 };
  if (!folder) return <div className="files-note" style={pad}><Spinner /></div>;
  if (folder.error) return <div className="files-note error" style={pad} title={folder.error}>{folder.error}</div>;
  const list = folder.list!;
  if (list.entries.length === 0) return <div className="files-note" style={pad}>{t('filesEmpty')}</div>;
  return (
    <>
      {list.entries.map((e) => {
        const expanded = e.dir && open.has(e.path);
        return (
          <div key={e.path} role="none">
            <button
              type="button" role="treeitem" aria-expanded={e.dir ? expanded : undefined} aria-selected={e.path === shown}
              className={`files-row${e.path === shown ? ' on' : ''}${e.dir ? ' dir' : ''}`} style={pad} title={e.path}
              data-path={e.path}
              onClick={() => (e.dir ? toggle(e.path) : void showPreview({ kind: 'file', agent, path: e.path }))}
            >
              <span className={`files-chevron${expanded ? ' open' : ''}`}>{e.dir && <IconChevron size={12} />}</span>
              {e.dir ? <IconFolder size={14} /> : <IconFile size={14} />}
              <span className="files-label">{e.name}</span>
            </button>
            {expanded && <Rows {...props} path={e.path} depth={depth + 1} />}
          </div>
        );
      })}
      {list.more && <div className="files-note" style={pad}>{t('filesMore', { count: String(list.entries.length) })}</div>}
    </>
  );
}
