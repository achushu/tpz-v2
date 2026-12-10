// Leave, at the right of every seated device's top bar: the judge gives up
// the seat this device holds, after one confirmation (20.4), and the join
// screen follows so that another seat can be chosen. A refusal is shown in
// the notice area.
import { useState } from 'preact/hooks';
import { leaveSeat, state, sync } from './device';
import { t } from './i18n';
import { useStore } from './store';
import { Button, Confirm } from './ui';
import { rejection } from '../sync/sync';

export function LeaveButton(props: { seat: string }) {
  const s = useStore(state);
  const [ask, setAsk] = useState(false);
  const [busy, setBusy] = useState(false);
  // Offline, the release would wait in the queue and take effect later, unseen.
  const online = s.connection === 'connected' || s.connection === 'not-ready';

  const leave = async () => {
    setAsk(false);
    setBusy(true);
    const a = await leaveSeat();
    setBusy(false);
    if (!a.accepted) {
      sync().notice({ id: 'leave-refused', source: 'system', severity: 'error', lifetime: 'until-read',
        text: t('shell.leave.refused', { reason: rejection(a) }) });
    }
  };

  return (
    <>
      <Button class="leave" disabled={busy || !online} onClick={() => setAsk(true)} testid="leave">{t('shell.leave')}</Button>
      {ask ? (
        <Confirm text={t('shell.leave.confirm', { seat: props.seat })} yes={t('shell.leave')} danger
          onYes={() => void leave()} onNo={() => setAsk(false)} testid="leave-confirm" />
      ) : null}
    </>
  );
}
