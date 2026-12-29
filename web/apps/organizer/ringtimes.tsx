// When a ring finishes and when it is planned to start, as the events board
// and the ring cards of Operations show them (26.1, 26.13, 20.14).
import { t } from '../../shared/i18n';
import type { Competition, RingEstimate } from '../../shared/orgtypes';
import { saveSettings } from './org';
import type { Step } from './org';
import { outcome, SaveCard, Setting, useCard } from './setting';
import type { CardField, Value } from './setting';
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

const keyOf = (ring?: string) => (ring ? plannedStart + ':' + ring : plannedStart);

/**
 * The planned start of the competition, or of a ring, which is the
 * competition's until it is given its own and again when that is cleared: as a
 * field of its card, and as the settings that save it with the step that puts
 * them back.
 */
export function startField(settings: Record<string, unknown>, ring?: string): CardField {
  const at = (settings[keyOf(ring)] || settings[plannedStart]) as string | undefined;
  return { label: t('org.timing.start'), value: at ? local(at) : '', instant: true };
}

export function startPatch(settings: Record<string, unknown>, v: Value, ring?: string): { patch: Record<string, unknown>; back: Step } {
  const key = keyOf(ring);
  return { patch: { [key]: v ? new Date(String(v)).toISOString() : null }, back: { kind: 'competition.update', target: 'competition', payload: { settings: { [key]: settings[key] || null } } } };
}

/** The card of the competition's planned start. */
export function PlannedStart(props: { competition: Competition }) {
  const settings = props.competition.settings || {};
  const card = useCard('planned-start', t('org.timing.start'), { start: startField(settings) }, async (changed, v) => {
    const { patch, back } = startPatch(settings, v.start);
    return outcome(await saveSettings(patch, { label: t('org.undo.start', { name: props.competition.name }), steps: [back] }), changed);
  });
  return (
    <SaveCard card={card} testid="competition-start-card">
      <div class="form-grid"><Setting card={card} name="start" testid="competition-start" /></div>
    </SaveCard>
  );
}
