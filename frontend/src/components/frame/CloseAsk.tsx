import { useEffect, useState } from 'react';
import { answerClose, useStore, useT } from '../../store';
import { Modal } from '../Common';

/**
 * What closing the window should do, asked when the member closes it on
 * Windows and has not chosen once for all: Spark goes on in the notification
 * area, or quits. "Don't ask again" keeps the answer; Settings changes it.
 *
 * It lies over whatever dialog was open, which stays as it was: Escape here
 * answers this question alone.
 */
export function CloseAsk() {
  const t = useT();
  const asked = useStore((s) => s.closeAsk);
  const running = useStore((s) => Object.values(s.chats).filter((c) => c.busy).length);
  const [remember, setRemember] = useState(false);

  useEffect(() => {
    if (!asked) return undefined;
    setRemember(false);
    // Before the dialog underneath hears it: Escape keeps the window, and nothing else.
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      e.stopPropagation();
      void answerClose('', false);
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, [asked]);

  if (!asked) return null;
  return (
    <Modal
      title={t('closeAskTitle')} onClose={() => void answerClose('', false)} className="close-ask"
      footer={
        <>
          <span className="grow" />
          <button type="button" className="btn" data-action="close-quit" onClick={() => void answerClose('quit', remember)}>{t('closeAskQuit')}</button>
          <button type="button" className="btn primary" data-action="close-background" onClick={() => void answerClose('background', remember)} data-autofocus>
            {t('closeAskBackground')}
          </button>
        </>
      }
    >
      <p className="lead">{t('closeAskBody')}</p>
      {running > 0 && <p className="lead" data-close-running={running}>{running === 1 ? t('closeAskRunningOne') : t('closeAskRunning', { count: String(running) })}</p>}
      <label className="check" data-field="close-remember">
        <input type="checkbox" checked={remember} onChange={(e) => setRemember(e.target.checked)} />
        <span>{t('closeAskRemember')}</span>
        <small>{t('closeAskChange')}</small>
      </label>
    </Modal>
  );
}
