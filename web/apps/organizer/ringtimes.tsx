// When a ring finishes and when it is planned to start, as the events board
// and the ring cards of Operations show them (26.1, 26.13, 20.14).
import { t } from '../../shared/i18n';
import { useDraft, useStore } from '../../shared/store';
import { Button, Field } from '../../shared/ui';
import type { ManageRing, RingEstimate } from '../../shared/orgtypes';
import { saveSettings, state } from './org';
import { clock, lasting, plannedStart } from './timingdata';

/**
 * When a ring finishes and how long it has to go, or, where its times count
 * from nothing, how long it takes alone. `at` is when the timing page was made:
 * a ring that counts from then is under way, and what it takes is what is left.
 */
export function RingFinish(props: { estimate: RingEstimate; at: string }) {
  const e = props.estimate;
  const time = lasting(e.length);
  if (!e.finish) return e.length ? <span class="muted" data-testid="ring-length">{t('org.timing.about', { time })}</span> : null;
  return (
    <span>{t('org.timing.ring_finish')}: <strong data-testid="ring-finish">{clock(e.finish)}</strong>
      {e.length ? <span class="muted" data-testid="ring-length"> · {e.from === props.at ? t('org.timing.left', { time }) : time}</span> : null}
    </span>
  );
}

/** An instant as a datetime-local control holds it: this machine's time, to the minute. */
function local(iso: string): string {
  const d = new Date(iso);
  return new Date(d.getTime() - d.getTimezoneOffset() * 60e3).toISOString().slice(0, 16);
}

/**
 * The planned start of the competition, or of a ring, which is the
 * competition's until it is given its own and again when that is cleared.
 */
export function PlannedStart(props: { ring?: ManageRing }) {
  const s = useStore(state);
  const competition = s.manage!.competition!;
  const settings = competition.settings || {};
  const key = props.ring ? plannedStart + ':' + props.ring.id : plannedStart;
  const own = settings[key] as string | undefined;
  const shown = own || (settings[plannedStart] as string | undefined);
  const value = shown ? local(shown) : '';
  const [draft, setDraft] = useDraft(value);
  const name = props.ring ? props.ring.name : competition.name;
  const save = () => void saveSettings({ [key]: draft ? new Date(draft).toISOString() : null },
    { label: t('org.undo.start', { name }), steps: [{ kind: 'competition.update', target: 'competition', payload: { settings: { [key]: own || null } } }] });
  const testid = props.ring ? 'ring-start' : 'competition-start';
  return (
    <span class="row-fields">
      <Field inline label={t('org.timing.start')}>
        <input type="datetime-local" class={props.ring && !own ? 'muted' : ''} value={draft} onInput={(e) => setDraft(e.currentTarget.value)} data-testid={testid} />
      </Field>
      {draft !== value && (draft || own) ? <Button onClick={save} testid={testid + '-save'}>{t('org.setup.save')}</Button> : null}
    </span>
  );
}
