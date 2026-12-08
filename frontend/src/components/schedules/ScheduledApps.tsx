// Scheduled app runs: each loads its app's page in a frame that is never
// shown, kept off the window, while the member does anything else or Spark
// waits in the notification area (internal/desktop/schedules_app.go). The
// page learns its task from spark.ready and ends the run itself; what needs
// the member is refused (apphost.ts).

import { useMemo, useRef } from 'react';
import type { AppOpening, ScheduledAppView } from '../../api';
import { useAppHost } from '../../apphost';
import { useStore } from '../../store';

export function ScheduledApps() {
  const runs = useStore((s) => s.appRuns);
  if (runs.length === 0) return null;
  return (
    <div className="app-runs" aria-hidden="true">
      {runs.map((run) => <ScheduledFrame key={run.session} run={run} />)}
    </div>
  );
}

function ScheduledFrame({ run }: { run: ScheduledAppView }) {
  const frame = useRef<HTMLIFrameElement>(null);
  const opening = useMemo<AppOpening>(() => ({ ask: false, app: run.app, session: run.session, url: run.url, allowed: run.allowed }), [run]);
  const scheduled = useMemo(() => ({ task: run.task, due: run.due }), [run]);
  useAppHost(frame, opening, false, scheduled);
  return (
    // No allow-same-origin, as for an app shown: its pages reach nothing of Spark's.
    <iframe
      ref={frame} title={run.app.name} src={run.url} tabIndex={-1} data-app-run={run.session}
      sandbox="allow-scripts allow-forms" referrerPolicy="no-referrer"
    />
  );
}
