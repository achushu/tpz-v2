// Ask to reopen (7.11, task 93): a judge whose input is submitted — a score,
// a checklist, or timed marks with Done — asks the head judge to reopen it
// with one tap, instead of catching the head judge's eye across the floor.
// It stands where the submit control stood. The ask decides nothing: the head
// judge's Reopen for the position is marked and a notice shown there, and the
// reopen, if it comes, is the ordinary one.
//
// Whether the ask stands is the view's to say (`reopen_asks` holds the
// position while it does), so a device that takes the seat over shows it too.
// It is not a command and is not queued: asked while the connection is away,
// it is sent when the connection returns, if the input is still locked then,
// and it is sent again after any reconnection that finds it missing from the
// view (a server that restarted has forgotten it). It is sent once for each
// connection: an ask that leaves the view while the connection stays is not
// sent again, since nothing but a restart forgets one, and a screen that
// answered its ask's going by asking again could do so without end.
import { useEffect, useRef, useState } from 'preact/hooks';
import { t } from '../../shared/i18n';
import { state, sync } from '../../shared/device';
import { useStore } from '../../shared/store';
import { Button } from '../../shared/ui';
import type { Routine } from '../../shared/types';

export function AskReopen(props: { routine: Routine; position: string }) {
  const { routine } = props;
  const connection = useStore(state).connection;
  const online = connection === 'connected' || connection === 'not-ready';
  const asked = (routine.reopen_asks || []).indexOf(props.position) >= 0;
  const [wanted, setWanted] = useState(false);
  // Sent once for each connection: at the tap, and after a reconnection whose view is without it.
  const sent = useRef(false);
  if (!online) sent.current = false;
  useEffect(() => {
    if (!wanted || asked || !online || sent.current) return;
    sent.current = true;
    sync().sendNotice('reopen-ask', routine.entry);
  }, [wanted, asked, online, routine.entry]);
  if (routine.state === 'published') return null;
  if (asked || (wanted && online)) return <p class="status asked" data-testid="reopen-asked">{t('reopen.asked')}</p>;
  if (wanted) return <p class="status sending" data-testid="reopen-asked" data-unsent="true">{t('reopen.ask.unsent')}</p>;
  return <div class="ask-reopen"><Button onClick={() => setWanted(true)} testid="reopen-ask">{t('reopen.ask')}</Button></div>;
}
