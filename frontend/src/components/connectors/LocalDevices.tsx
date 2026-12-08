// The phones of this computer, in the BrowserStack connector's card when its
// settings switch them on: what a phone, an emulator or a simulator needs on
// this computer (adb, the Android SDK, Java, Node.js, Appium and its drivers,
// on a Mac Xcode), how to put what is missing in place, the phones adb sees,
// and the Appium Spark runs for them (internal/localdevices).

import { useState } from 'react';
import { api, errorText, type AppiumStatus, type LocalReport } from '../../api';
import { useT } from '../../store';
import type { Key } from '../../i18n';
import { IconAlert, IconCheck, IconPhone, IconRefresh, IconX } from '../../icons';
import { copyText, Spinner } from '../Common';

/** What each row is, and how to put it in place when it is missing. */
const ROWS: Record<string, { name: Key; fix: Key; command?: string }> = {
  adb: { name: 'ldAdb', fix: 'ldFixAdb' },
  phones: { name: 'ldPhones', fix: 'ldFixPhones' },
  sdk: { name: 'ldSdk', fix: 'ldFixSdk' },
  java: { name: 'ldJava', fix: 'ldFixJava' },
  node: { name: 'ldNode', fix: 'ldFixNode' },
  appium: { name: 'ldAppium', fix: 'ldFixAppium', command: 'npm install -g appium' },
  uiautomator2: { name: 'ldUiautomator2', fix: 'ldFixDriver', command: 'appium driver install uiautomator2' },
  xcode: { name: 'ldXcode', fix: 'ldFixXcode', command: 'xcode-select -s /Applications/Xcode.app' },
  simulators: { name: 'ldSimulators', fix: 'ldFixSimulators' },
  xcuitest: { name: 'ldXcuitest', fix: 'ldFixDriver', command: 'appium driver install xcuitest' },
  server: { name: 'ldServer', fix: 'ldFixServer' },
};

function RowIcon({ state }: { state: string }) {
  if (state === 'ok') return <span className="ld-icon ok"><IconCheck size={13} /></span>;
  if (state === 'missing') return <span className="ld-icon bad"><IconX size={13} /></span>;
  if (state === 'warning') return <span className="ld-icon warn"><IconAlert size={13} /></span>;
  if (state === 'starting') return <span className="ld-icon"><Spinner size={12} /></span>;
  return <span className="ld-icon off" />;
}

export function LocalDevicesCheck() {
  const t = useT();
  const [report, setReport] = useState<LocalReport | null>(null);
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [doctor, setDoctor] = useState<{ driver: string; text: string } | null>(null);

  const check = async () => {
    setBusy('check');
    setError('');
    try {
      setReport(await api.LocalDevicesCheck());
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy('');
    }
  };
  const appium = async (start: boolean) => {
    setBusy(start ? 'start' : 'stop');
    setError('');
    let status: AppiumStatus | null = null;
    try {
      status = start ? await api.AppiumStart() : await api.AppiumStop();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy('');
    }
    // The server's row follows what Appium is now.
    if (status) await check();
  };
  const runDoctor = async (driver: string) => {
    setBusy(`doctor:${driver}`);
    setError('');
    try {
      setDoctor({ driver, text: (await api.AppiumDoctor(driver)).trim() });
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy('');
    }
  };

  const server = report?.appium;
  const drivers = report?.os === 'darwin' ? ['uiautomator2', 'xcuitest'] : ['uiautomator2'];
  return (
    <section className="ld" data-section="local-devices">
      <h2 className="page-section ld-head">
        <IconPhone size={15} />
        <span>{t('ldTitle')}</span>
        <span className="grow" />
        <button type="button" className="btn small" data-action="ld-check" disabled={busy !== ''} onClick={() => void check()}>
          {busy === 'check' ? <Spinner /> : <IconRefresh size={13} />}
          <span>{t(report ? 'ldCheckAgain' : 'ldCheck')}</span>
        </button>
      </h2>
      <p className="panel-text">{t('ldIntro')}</p>
      {error && <div className="callout error selectable"><IconAlert size={16} /><div>{error}</div></div>}
      {report && (
        <>
          <div className="ld-rows">
            {report.rows.map((row) => {
              const meta = ROWS[row.id];
              if (!meta) return null;
              const fix = row.state === 'missing' || row.state === 'warning';
              return (
                <div key={row.id} className={`ld-row ${row.state}`} data-row={row.id} data-state={row.state}>
                  <RowIcon state={row.state} />
                  <div className="ld-main">
                    <div className="ld-name">
                      <span>{t(meta.name)}</span>
                      {row.detail && <span className="ld-detail selectable" title={row.detail}>{row.detail}</span>}
                    </div>
                    {row.id === 'server' && row.state === 'off' && <small>{t('ldServerOff')}</small>}
                    {fix && (
                      <small>
                        {t(meta.fix)}
                        {meta.command && (
                          <code className="ld-command" title={t('copy')} onClick={() => void copyText(meta.command!)}>{meta.command}</code>
                        )}
                      </small>
                    )}
                  </div>
                </div>
              );
            })}
          </div>
          {report.phones.length > 0 && (
            <>
              <div className="field-label">{t('ldPhoneList')}</div>
              <ul className="ld-phones">
                {report.phones.map((p) => (
                  <li key={p.serial}>
                    <span className="selectable">{p.model || p.serial}</span>
                    <span className="row-fact selectable">{p.serial}</span>
                    {p.state !== 'device' && <span className="tag bad">{p.state === 'unauthorized' ? t('mobileUnauthorized') : p.state}</span>}
                  </li>
                ))}
              </ul>
            </>
          )}
          <div className="ld-server">
            <span>{t('ldServerNow', { state: t(`ldAppium_${server?.state || 'stopped'}` as Key) })}</span>
            {server?.version && <span className="row-fact">{server.version}</span>}
            <span className="grow" />
            {server?.state === 'running' || server?.state === 'starting' ? (
              <button type="button" className="btn small" data-action="appium-stop" disabled={busy !== ''} onClick={() => void appium(false)}>
                {busy === 'stop' && <Spinner />}<span>{t('ldAppiumStop')}</span>
              </button>
            ) : (
              <button type="button" className="btn small" data-action="appium-start" disabled={busy !== ''} onClick={() => void appium(true)}>
                {busy === 'start' && <Spinner />}<span>{t('ldAppiumStart')}</span>
              </button>
            )}
          </div>
          {server?.error && <small className="ld-error selectable">{server.error}</small>}
          {server?.log && <small className="ld-log selectable">{t('ldAppiumLog', { path: server.log })}</small>}
          <div className="ld-doctors">
            {drivers.map((d) => (
              <button key={d} type="button" className="btn small" data-action={`doctor-${d}`} disabled={busy !== ''} onClick={() => void runDoctor(d)}>
                {busy === `doctor:${d}` && <Spinner />}<span>{t('ldDoctor', { driver: d })}</span>
              </button>
            ))}
          </div>
          {doctor && (
            <div className="ld-doctor">
              <div className="ld-doctor-head">
                <span>{t('ldDoctorSaid', { driver: doctor.driver })}</span>
                <span className="grow" />
                <button type="button" className="icon-btn sm" title={t('close')} aria-label={t('close')} onClick={() => setDoctor(null)}><IconX size={13} /></button>
              </div>
              <pre className="selectable">{doctor.text || t('ldDoctorEmpty')}</pre>
            </div>
          )}
        </>
      )}
      <ul className="notes">
        <li>{t('ldNoteAppium')}</li>
        {report?.os !== 'darwin' && <li>{t('ldNoteIos')}</li>}
      </ul>
    </section>
  );
}
