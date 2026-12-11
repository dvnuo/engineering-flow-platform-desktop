// The Connectors view: what an agent can reach besides its project folder.
//
// Two kinds are listed. MCP servers come first: they are the ones the agent's
// OpenCode is configured with (on Lorica, those Vibe-Proxy provides), everyone
// has them, and their switches belong to one agent. The EFP Portal comes
// second and is optional: a member who signs in gets the connectors they set
// up there, as command-line tools the app itself runs on the member's own
// network; those switches belong to this PC. Last, what belongs to this
// computer alone: the browser beside a conversation, whose settings and
// saved sign-ins are never sent to the Portal (BrowserConnector.tsx), and the
// proxy the connectors' tools go through (ProxyConnector.tsx).

import { useEffect } from 'react';
import { api, type AgentView, type McpServer, type ToolConnector, type ToolsStatus } from '../../api';
import {
  agentOf, connect, loadMcp, loadProxy, loadTools, openConnector, openDialog, portalCancelSignIn, portalSignIn, portalSignOut,
  refreshTools, selectAgent, setMcp, setToolConnector, useStore, useT, type McpOf,
} from '../../store';
import type { Key } from '../../i18n';
import { IconAlert, IconChevronDown, IconPlug, IconRefresh } from '../../icons';
import { BROWSER, BrowserConnector } from './BrowserConnector';
import { PROXY, ProxyConnector } from './ProxyConnector';
import { AgentShown, megabytes, Menu, Spinner } from '../Common';
import { shownName, whoIs } from '../../names';
import { ConnectorSettings } from './ConnectorForm';
import { LocalDevicesCheck } from './LocalDevices';
import { Header } from '../chat/Chat';

const PORTAL = 'portal';
const mcpId = (name: string) => `mcp:${name}`;
const toolId = (id: string) => `tool:${id}`;

function statusKey(status: string): Key | null {
  switch (status) {
    case 'connected': return 'mcpConnected';
    case 'disabled': return 'mcpDisabled';
    case 'failed': return 'mcpFailed';
    case 'needs_auth': return 'mcpNeedsAuth';
    case 'needs_client_registration': return 'mcpNeedsRegistration';
  }
  return null;
}

function dotOf(status: string) {
  if (status === 'connected') return 'ready';
  if (status === 'disabled') return 'stopped';
  return status === 'failed' ? 'error' : 'starting still';
}

function toolDot(c: ToolConnector) {
  switch (c.state) {
    case 'ready': return 'ready';
    case 'downloading': return 'starting';
    case 'failed': return 'error';
  }
  return 'stopped';
}

/** OpenCode names a server's tools "<server>_<tool>", with anything but letters, digits, _ and - made _. */
const toolPrefix = (server: string) => `${server.replace(/[^a-zA-Z0-9_-]/g, '_')}_`;

function useMcp(): { agent: AgentView | undefined; ready: boolean; mcp: McpOf | undefined } {
  const agent = useStore((s) => agentOf(s, s.agent));
  const mcp = useStore((s) => s.mcp[s.agent]);
  return { agent, ready: agent?.state === 'ready', mcp };
}

/**
 * What is open: what was picked or, until something is, the first thing
 * there is to show. For a member that is the Portal's page; without a sign-in
 * it is the agent's first MCP server, since the Portal is not theirs to need.
 */
function useOpen(): string {
  const { ready, mcp } = useMcp();
  const signedIn = useStore((s) => s.tools?.signedIn === true);
  const picked = useStore((s) => s.connector);
  if (picked) return picked;
  if (signedIn) return PORTAL;
  return mcpId(ready ? mcp?.list[0]?.name ?? '' : '');
}

/** The list column of the Connectors view. */
export function ConnectorsPane() {
  const t = useT();
  const { agent, ready, mcp } = useMcp();
  const agents = useStore((s) => s.agents);
  const tools = useStore((s) => s.tools);
  const busy = useStore((s) => s.toolsBusy);
  const open = useOpen();
  const hasBrowser = useStore((s) => s.env?.browser === true);
  const browserOff = useStore((s) => s.env?.settings.noBrowser === true);
  const proxyMode = useStore((s) => s.proxy?.mode);
  const managed = agents.filter((a) => a.managed);
  const name = agent?.name ?? '';
  // "MCP servers of {agent}", with the picker where the name goes.
  // A text that lost its {agent} still names the servers.
  const parts = t('mcpServersOf', { agent: '\u0000' }).split('\u0000');
  const ofAgent = parts.length === 2 ? { before: parts[0].trim(), after: parts[1].trim() } : { before: t('mcpServers'), after: '' };
  const refresh = () => {
    void refreshTools();
    if (ready) void loadMcp(name);
  };

  return (
    <aside className="pane">
      <div className="pane-head">
        <span className="pane-title">{t('connectors')}</span>
        <span className="grow" />
        <button type="button" className="icon-btn sm" title={t('refresh')} disabled={busy === 'refresh'} onClick={refresh}>
          <IconRefresh size={14} />
        </button>
      </div>
      <div className="side-scroll">
        {managed.length > 1 && agent ? (
          // The MCP servers are an assistant's own: the heading names whose,
          // and picks another, so the pick does not read as a server.
          <div className="side-label mcp-of" data-label="mcp-of">
            {ofAgent.before && <span>{ofAgent.before}</span>}
            <Menu
              className="agent-pick inline" title={t('mcpPickAgent')} data={{ 'data-action': 'mcp-agent' }}
              items={managed.map((a) => ({ label: shownName(a), checked: a.name === name, onSelect: () => selectAgent(a.name, '', 'connectors') }))}
            >
              <span className={`dot ${agent.state}`} />
              <span className="agent-name" title={whoIs(agent)}>{shownName(agent)}</span>
              <IconChevronDown size={12} />
            </Menu>
            {ofAgent.after && <span>{ofAgent.after}</span>}
          </div>
        ) : (
          <div className="side-label"><span>{t('mcpServers')}</span></div>
        )}
        {ready && mcp?.list.map((s) => (
          <div key={s.name} className={`nav-row${open === mcpId(s.name) ? ' open' : ''}`} data-connector={mcpId(s.name)} onClick={() => openConnector(mcpId(s.name))}>
            <span className={`dot ${dotOf(s.status)}`} />
            <span className="agent-name" title={s.name}>{s.name}</span>
          </div>
        ))}
        {ready && mcp?.loaded && mcp.list.length === 0 && !mcp.error && <div className="session-empty">{t('connectorsNone')}</div>}
        {!ready && <div className="session-empty">{t('connectorsNeedAgent')}</div>}

        <div className="side-label"><span>{t('thisComputer')}</span></div>
        {hasBrowser && (
          <div className={`nav-row${open === BROWSER ? ' open' : ''}`} data-connector={BROWSER} onClick={() => openConnector(BROWSER)}>
            <span className={`dot ${browserOff ? 'stopped' : 'ready'}`} />
            <span className="agent-name">{t('browserConnector')}</span>
          </div>
        )}
        <div className={`nav-row${open === PROXY ? ' open' : ''}`} data-connector={PROXY} onClick={() => openConnector(PROXY)}>
          <span className="dot ready" />
          <span className="agent-name">{t('proxyConnector')}</span>
          {proxyMode && proxyMode !== 'system' && (
            <span className="side-note">{t(proxyMode === 'none' ? 'proxyNoneShort' : 'proxyManualShort')}</span>
          )}
        </div>

        <div className="side-label">
          <span>{t('portal')}</span>
          {tools && !tools.signedIn && <span className="side-note">{t('optional')}</span>}
        </div>
        <div className={`nav-row${open === PORTAL ? ' open' : ''}`} data-connector={PORTAL} onClick={() => openConnector(PORTAL)}>
          <span className={`dot ${tools?.signedIn ? 'ready' : tools?.signingIn ? 'starting' : 'stopped'}`} />
          <span className="agent-name" title={tools?.signedIn ? tools.user : undefined}>{tools?.signedIn ? tools.user || t('portal') : t('portalSignInRow')}</span>
        </div>
        {tools?.connectors.map((c) => (
          <div
            key={c.id} className={`nav-row${open === toolId(c.id) ? ' open' : ''}`} data-connector={toolId(c.id)}
            onClick={() => openConnector(toolId(c.id))}
          >
            <span className={`dot ${toolDot(c)}`} />
            <span className="agent-name" title={c.title}>{c.title}</span>
          </div>
        ))}
      </div>
    </aside>
  );
}

/** The main column of the Connectors view: the connector that is open. */
export function ConnectorsView() {
  const t = useT();
  const { agent, ready, mcp } = useMcp();
  const tools = useStore((s) => s.tools);
  const picked = useStore((s) => s.connector);
  const open = useOpen();
  const name = agent?.name ?? '';
  const connector = tools?.connectors.find((c) => toolId(c.id) === open);
  const server = mcp?.list.find((s) => mcpId(s.name) === open);
  const isMcp = open.startsWith('mcp:');
  const isLocal = open === BROWSER || open === PROXY;
  const hasBrowser = useStore((s) => s.env?.browser === true);

  useEffect(() => {
    void loadTools();
    void loadProxy();
  }, []);
  useEffect(() => {
    if (ready) void loadMcp(name);
  }, [ready, name]);

  // What was picked may be gone (signed out, or another agent's server): the
  // view then goes back to showing the first thing there is.
  const gone = (picked.startsWith('tool:') && tools !== null && !connector) || (picked.startsWith('mcp:') && ready && mcp?.loaded === true && !server)
    || (picked === BROWSER && !hasBrowser);
  useEffect(() => {
    if (gone) openConnector('');
  }, [gone]);

  return (
    <>
      <Header title={t('connectors')} agent={isMcp && agent?.managed ? agent : undefined} />
      <div className="page">
        <div className="page-inner">
          {open === BROWSER && <BrowserConnector />}
          {open === PROXY && <ProxyConnector />}
          {!isMcp && !isLocal && !tools && <Spinner />}
          {!isMcp && !isLocal && tools && !connector && <PortalPanel tools={tools} />}
          {connector && <ToolPanel connector={connector} />}
          {isMcp && !agent?.managed && <div className="notice">{t('connectorsNoAgent')}</div>}
          {isMcp && agent?.managed && !ready && (
            <div className="notice">
              <span>{t('connectorsNeedAgent')}</span>
              {agent.state === 'starting' ? <Spinner /> : agent.sandbox !== 'missing' && (
                <button type="button" className="link-btn" onClick={() => void connect(name)}>{t('connect')}</button>
              )}
            </div>
          )}
          {isMcp && ready && mcp?.error && <div className="callout error"><IconAlert size={16} /><div>{mcp.error}</div></div>}
          {isMcp && ready && !mcp?.loaded && <Spinner />}
          {isMcp && ready && server && <McpPanel agent={name} server={server} switching={mcp?.switching === server.name} />}
          {isMcp && ready && mcp?.loaded && !mcp.error && mcp.list.length === 0 && <div className="notice">{t('connectorsNone')}</div>}
          <Overview open={open} />
        </div>
      </div>
    </>
  );
}

/**
 * Every connector at a glance, each with its switch: what the list column
 * names, laid out so that several can be switched in a row.
 */
function Overview({ open }: { open: string }) {
  const t = useT();
  const { agent, ready, mcp } = useMcp();
  const tools = useStore((s) => s.tools);
  const toolsBusy = useStore((s) => s.toolsBusy);
  const servers = ready && agent ? mcp?.list ?? [] : [];
  const connectors = tools?.signedIn ? tools.connectors : [];
  if (servers.length + connectors.length < 2) return null;
  return (
    <>
      <h2 className="page-section">{t('connectorsAll')}</h2>
      <div className="cards small">
        {servers.map((s) => {
          const on = s.status !== 'disabled';
          const label = statusKey(s.status);
          return (
            <div
              key={s.name} className={`mini-card${open === mcpId(s.name) ? ' picked' : ''}`} data-overview={mcpId(s.name)}
              onClick={() => openConnector(mcpId(s.name))}
            >
              <span className={`dot ${dotOf(s.status)}`} />
              <div className="mini-main">
                <b title={s.name}>{s.name}</b>
                <small>{label ? t(label) : s.status} · MCP</small>
              </div>
              <button
                type="button" role="switch" aria-checked={on} aria-label={`${s.name}: ${t('enabled')}`} className="toggle"
                disabled={mcp?.switching === s.name}
                onClick={(e) => { e.stopPropagation(); void setMcp(agent!.name, s.name, !on); }}
              />
            </div>
          );
        })}
        {connectors.map((c) => {
          const canSwitch = c.state !== 'unavailable' && c.state !== 'not_set_up';
          return (
            <div
              key={c.id} className={`mini-card${open === toolId(c.id) ? ' picked' : ''}`} data-overview={toolId(c.id)}
              onClick={() => openConnector(toolId(c.id))}
            >
              <span className={`dot ${toolDot(c)}`} />
              <div className="mini-main">
                <b title={c.title}>{c.title}</b>
                <small>{t(`toolState_${c.state}` as Key, { percent: String(Math.round(c.progress * 100)) })}</small>
              </div>
              <button
                type="button" role="switch" aria-checked={c.on} aria-label={`${c.title}: ${t('enabled')}`} className="toggle"
                disabled={toolsBusy === c.id || !canSwitch}
                onClick={(e) => { e.stopPropagation(); void setToolConnector(c.id, !c.on); }}
              />
            </div>
          );
        })}
      </div>
    </>
  );
}

function PortalPanel({ tools }: { tools: ToolsStatus }) {
  const t = useT();
  const busy = useStore((s) => s.toolsBusy);
  const lang = useStore((s) => s.lang);
  const types = tools.assistantTypes ?? [];
  const status = tools.signedIn ? t('portalSignedInAs', { user: tools.user }) : tools.signingIn ? t('portalWaiting') : t('portalSignedOut');
  return (
    <section className="panel" data-panel="portal">
      <div className="panel-head">
        <span className="panel-icon"><IconPlug size={18} /></span>
        <div className="panel-title">
          <h1>{t('portal')}</h1>
          <div className="panel-sub">
            <span className={`dot ${tools.signedIn ? 'ready' : tools.signingIn ? 'starting' : 'stopped'}`} />
            <span>{status}</span>
          </div>
        </div>
        <span className="grow" />
        {(busy === 'refresh' || busy === 'signout') && <Spinner />}
      </div>
      {tools.error && <div className="callout error selectable"><IconAlert size={16} /><div>{tools.error}</div></div>}
      {!tools.portal && (
        <div className="notice">
          <span>{t('portalNoAddress')}</span>
          <button type="button" className="link-btn" onClick={() => openDialog({ kind: 'settings' })}>{t('settings')}</button>
        </div>
      )}
      <p className="panel-text" data-note={tools.signedIn ? 'member' : 'optional'}>{t(tools.signedIn ? 'portalIntro' : 'portalOptional')}</p>
      <div className="panel-actions">
        {!tools.signedIn && !tools.signingIn && (
          <button type="button" className="btn primary" data-action="portal-sign-in" disabled={!tools.portal || busy !== ''} onClick={() => void portalSignIn()}>
            {t('portalSignIn')}
          </button>
        )}
        {tools.signingIn && (
          <>
            <Spinner />
            <button type="button" className="btn" onClick={() => void portalCancelSignIn()}>{t('cancel')}</button>
          </>
        )}
        {tools.signedIn && (
          <>
            <button type="button" className="btn" data-action="portal-sign-out" disabled={busy !== ''} onClick={() => void portalSignOut()}>{t('portalSignOut')}</button>
            {tools.settingsUrl && (
              <button type="button" className="link-btn" onClick={() => void api.OpenExternal(tools.settingsUrl)}>{t('portalOpenSettings')}</button>
            )}
          </>
        )}
      </div>
      <dl className="facts">
        {tools.portal && (<><dt>{t('portalUrl')}</dt><dd>{tools.portal}</dd></>)}
        {tools.signedIn && (<><dt>{t('factRunsOn')}</dt><dd>{t('factRunsOnPc')}</dd></>)}
        {tools.signedIn && types.length > 0 && (<><dt>{t('factTypes')}</dt><dd>{types.map((x) => x.name).join(', ')}</dd></>)}
        {tools.checked > 0 && (
          <><dt>{t('factSynced')}</dt><dd>{new Date(tools.checked * 1000).toLocaleString(lang)}</dd></>
        )}
      </dl>
      {/* How a member's settings and credentials are handled: said to someone about to sign in, and to one who has. */}
      <ul className="notes">
        {tools.signedIn && <li>{t('portalNoteEdit')}</li>}
        <li>{t('portalNoteSecrets')}</li>
        <li>{t('portalNoteProxy')}</li>
        <li data-note="usage">{t('portalNoteUsage')}</li>
      </ul>
      {tools.signedIn && tools.connectors.length === 0 && <div className="notice">{t('toolsNone')}</div>}
    </section>
  );
}

function ToolPanel({ connector: c }: { connector: ToolConnector }) {
  const t = useT();
  const busy = useStore((s) => s.toolsBusy) === c.id;
  const canSwitch = c.state !== 'unavailable' && c.state !== 'not_set_up';
  const state = t(`toolState_${c.state}` as Key, { percent: String(Math.round(c.progress * 100)) });
  const commands = c.tools.filter((x) => x.command);
  return (
    <section className="panel" data-panel={toolId(c.id)} data-state={c.state}>
      <div className="panel-head">
        <span className="panel-icon"><IconPlug size={18} /></span>
        <div className="panel-title">
          <h1>{c.title}</h1>
          <div className="panel-sub">
            <span className={`dot ${toolDot(c)}`} />
            <span>{state}</span>
            {c.source && <span className="tag">{t(`toolSource_${c.source}` as Key)}</span>}
          </div>
        </div>
        <span className="grow" />
        {(busy || c.state === 'downloading') && <Spinner />}
        <button
          type="button" role="switch" aria-checked={c.on} aria-label={t('enabled')} className="toggle" disabled={busy || !canSwitch}
          onClick={() => void setToolConnector(c.id, !c.on)}
        />
      </div>
      {c.state === 'downloading' && <div className="progress"><span style={{ width: `${Math.round(c.progress * 100)}%` }} /></div>}
      {c.state === 'failed' && (
        <div className="callout error selectable">
          <IconAlert size={16} />
          <div>
            {c.error}
            <div className="callout-note">
              <button type="button" className="link-btn" onClick={() => void refreshTools()}>{t('retry')}</button>
            </div>
          </div>
        </div>
      )}
      {c.about && <p className="panel-text">{c.about}</p>}
      <dl className="facts">
        {commands.length > 0 && (<><dt>{t('factCommands')}</dt><dd>{commands.map((x) => <code key={x.name} title={x.about}>{x.command}</code>)}</dd></>)}
        <dt>{t('factRunsOn')}</dt><dd>{t('factRunsOnPc')}</dd>
        {c.source && (<><dt>{t('factSettings')}</dt><dd>{t(`toolSource_${c.source}` as Key)}</dd></>)}
        {c.size > 0 && c.state !== 'unavailable' && (<><dt>{t('factDownload')}</dt><dd>{megabytes(c.size)}</dd></>)}
      </dl>
      <ul className="notes">
        <li>{t('toolNoteSwitch')}</li>
        <li>{t('toolNoteAll')}</li>
      </ul>
      {/* The phones of this computer, when its settings switch them on. */}
      {c.localDevices && c.on && <LocalDevicesCheck />}
      {/* Its settings, changed here and stored on the Portal. */}
      <ConnectorSettings id={c.id} ready={c.on && c.state === 'ready'} test={c.test} />
    </section>
  );
}

function McpPanel({ agent, server, switching }: { agent: string; server: McpServer; switching: boolean }) {
  const t = useT();
  const on = server.status !== 'disabled';
  const label = statusKey(server.status);
  return (
    <section className="panel" data-panel={mcpId(server.name)}>
      <div className="panel-head">
        <span className="panel-icon"><IconPlug size={18} /></span>
        <div className="panel-title">
          <h1>{server.name}</h1>
          <div className="panel-sub">
            <span className={`dot ${dotOf(server.status)}`} />
            <span>{label ? t(label) : server.status}</span>
            <span className="tag">MCP</span>
          </div>
        </div>
        <span className="grow" />
        {switching && <Spinner />}
        <button
          type="button" role="switch" aria-checked={on} aria-label={t('enabled')} className="toggle" disabled={switching}
          onClick={() => void setMcp(agent, server.name, !on)}
        />
      </div>
      {server.error && <div className="callout error selectable"><IconAlert size={16} /><div>{server.error}</div></div>}
      {(server.status === 'needs_auth' || server.status === 'needs_client_registration') && <div className="notice">{t('mcpAuthHint')}</div>}
      <dl className="facts">
        <dt>{t('factAgent')}</dt><dd><AgentShown name={agent} /></dd>
        <dt>{t('factTools')}</dt><dd><code>{toolPrefix(server.name)}…</code></dd>
        <dt>{t('factSource')}</dt><dd>{t('factSourceMcp')}</dd>
      </dl>
      <ul className="notes">
        <li>{t('mcpSwitchNote')}</li>
        <li>{t('mcpAuthNote')}</li>
      </ul>
    </section>
  );
}
