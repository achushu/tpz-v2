// A device put in a seat, and taken out of one (4.5, 4.10, 20.14). The same command
// is given from two sides: from a seat's row on Seats & layouts, where the
// device is chosen, and from a device's actions on Operations, where the
// seat is. This is the one control for both, so that "now or at the next
// event" and what is sent are written once.
import { useState } from 'preact/hooks';
import { t } from '../../shared/i18n';
import { Button } from '../../shared/ui';
import { command } from './org';

type When = 'now' | 'next-event';

/**
 * Moves a device to a seat. One of the two is given, and the other is chosen
 * from `options`: the devices for a seat, the seats for a device.
 */
export function SeatAssign(props: { seat?: string; device?: string; options: { value: string; label: string }[]; placeholder: string;
  testids: { choice: string; when: string; go: string } }) {
  const [choice, setChoice] = useState('');
  const [when, setWhen] = useState<When>('now');
  const seat = props.seat || choice;
  const device = props.device || choice;
  return (
    <span class="row-fields">
      <select value={choice} onChange={(e) => setChoice((e.target as HTMLSelectElement).value)} data-testid={props.testids.choice}>
        <option value="">{props.placeholder}</option>
        {props.options.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
      </select>
      <select value={when} onChange={(e) => setWhen((e.target as HTMLSelectElement).value as When)} data-testid={props.testids.when}>
        <option value="now">{t('org.rings.now')}</option><option value="next-event">{t('org.rings.next_event')}</option>
      </select>
      <Button disabled={!choice} onClick={() => { void command('seat.assign', seat, { seat, device, when }); setChoice(''); }} testid={props.testids.go}>{t('org.rings.move')}</Button>
    </span>
  );
}

/** Takes the device out of a seat. */
export function ReleaseSeat(props: { seat: string; testid: string }) {
  return <Button onClick={() => void command('seat.release', props.seat, { seat: props.seat })} testid={props.testid}>{t('org.rings.release')}</Button>;
}
