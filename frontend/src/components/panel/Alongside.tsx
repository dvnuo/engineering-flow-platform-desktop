// The Errand tab: the conversation of an errand the main assistant handed
// over, read only, beside the main assistant's, so that the member sees what
// the other assistant did without leaving the conversation they talk in. It
// has no message box: what the errand asks is answered on its card in the
// main conversation, or in its own conversation.

import { useEffect } from 'react';
import { chatOf, loadTranscript, shownOf, useStore, useT } from '../../store';
import { Spinner } from '../Common';
import { TurnView, turnsOf } from '../chat/Chat';

export function AlongsideTab() {
  const t = useT();
  const at = useStore((s) => s.alongside);
  const chat = useStore((s) => (at ? chatOf(s, at.agent, at.session) : null));
  const who = useStore((s) => (at ? shownOf(s, at.agent) : ''));
  const loaded = !!chat?.loaded;
  useEffect(() => {
    if (at && !loaded) void loadTranscript(at.agent, at.session);
  }, [at?.agent, at?.session, loaded]); // eslint-disable-line react-hooks/exhaustive-deps
  if (!at || !chat) return null;
  const turns = turnsOf(chat.messages);
  return (
    <div className="alongside" data-alongside={at.session}>
      <div className="alongside-head" title={at.title}>
        <b>{who}</b>
        <span>{at.title}</span>
        <span className="tag">{t('alongsideReadOnly')}</span>
      </div>
      <div className="alongside-thread">
        <div className="column">
          {!loaded && <Spinner />}
          {turns.map((turn, i) => (
            <TurnView
              key={turn.key} user={turn.user} replies={turn.replies} live={chat.busy && i === turns.length - 1}
              again={false} editable={false} forkAt={null} run={0}
            />
          ))}
        </div>
      </div>
    </div>
  );
}
