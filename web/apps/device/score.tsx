// Score entry (task 29; 7.1, 7.3, 7.7–7.9, 23.5): keypad with the value
// shown large and a distinct submit control; held / sending / received /
// failed; one current score per position, revisable only after the head judge
// reopens it. What the judge sees of published routines stands beside it
// (previous.tsx).
//
// Above the pad stand the guide's range, where the event has one, and the
// highest score the panel takes. A score outside the range has a warning
// triangle beside it (7.7), which blocks nothing: while the judge types it
// waits until the value has stood for half a second, since the 1 of 10 is no
// error, and from Submit it is there at once and stays until the publish.
//
// A submitted score is held on the device for the competition's undo window
// before it is sent (7.10, task 93): the judge who typed 8.6 for 8.8 presses
// Undo and has the value back in the pad, and nothing was sent. The server,
// the log and the head judge's screen know nothing of a held score. When the
// routine is published or leaves the floor, or the device's position changes,
// during the hold, the score is not sent: the server would refuse it, or
// after a seat move take it for another position. The judge is told by a
// notice that stays until read. A reload during the hold loses the held
// score with the page; the empty pad says so.
//
// Once the score is submitted the judge can ask the head judge to reopen it
// (7.11, ask.tsx).
import { useEffect, useRef, useState } from 'preact/hooks';
import { t } from '../../shared/i18n';
import { sync } from '../../shared/device';
import { useTick } from '../../shared/store';
import { Keypad, WarnSign, formatScore, inRange } from '../../shared/ui';
import type { Hint, Panel, Routine } from '../../shared/types';
import { rejection } from '../../sync/sync';
import { AskReopen } from './ask';
import { useLastToSubmit } from './last';

type Status = { kind: 'idle' } | { kind: 'held'; value: string; total: number; until: number } | { kind: 'sending'; value: string }
  | { kind: 'received'; value: string } | { kind: 'failed'; value: string; reason: string };

/** How long a value being typed stands before it is held against the guide (7.7). */
const settleMs = 500;

/** Whether a score is under the guide's lowest or over its highest: both ends are inside, and without a guide nothing is outside. */
function outsideGuide(value: string, guide?: Hint): boolean {
  if (!guide || !/^\d+\.?\d*$/.test(value)) return false;
  return Number(value) < Number(guide.min) || Number(value) > Number(guide.max);
}

export function ScoreEntry(props: { routine: Routine; panel: Panel; position: string; /** The undo window in milliseconds, 0 for none (7.10). */ undo?: number }) {
  const { routine, panel } = props;
  const [value, setValue] = useState('');
  const [status, setStatus] = useState<Status>({ kind: 'idle' });
  useTick(250, status.kind === 'held');
  const own = ((routine.inputs && routine.inputs.Scores) || [])[0];
  const range = panel.range!;
  const locked = !!own && !own.reopened && routine.state !== 'published';
  const canEnter = routine.state !== 'published' && (!own || own.reopened);

  // The value that has stood long enough to be held against the guide.
  const [settled, setSettled] = useState('');
  useEffect(() => {
    if (!value) return;
    const id = window.setTimeout(() => setSettled(value), settleMs);
    return () => window.clearTimeout(id);
  }, [value]);
  const guide = routine.hint;
  const from = guide ? formatScore(guide.min, range) : '', to = guide ? formatScore(guide.max, range) : '';
  const outside = guide ? t('score.outside', { from, to }) : '';
  const last = useLastToSubmit(routine);

  // A new routine (or a reopen) resets the pad.
  useEffect(() => { setValue(''); setSettled(''); setStatus({ kind: 'idle' }); }, [routine.entry, !!(own && own.reopened)]);

  const send = async (v: string) => {
    setStatus({ kind: 'sending', value: v });
    const a = await sync().command('score.submit', routine.entry, { entry: routine.entry, value: v });
    if (a.accepted) setStatus({ kind: 'received', value: v });
    else setStatus({ kind: 'failed', value: v, reason: rejection(a) });
  };
  const submit = () => {
    if (!inRange(value, range) || status.kind === 'held' || status.kind === 'sending') return;
    setSettled(value);
    const total = props.undo || 0;
    if (total > 0) setStatus({ kind: 'held', value, total, until: performance.now() + total });
    else void send(value);
  };
  // The hold runs out: the score is sent, and from there it is as it was without one.
  useEffect(() => {
    if (status.kind !== 'held') return;
    const v = status.value;
    const id = window.setTimeout(() => void send(v), status.total);
    return () => window.clearTimeout(id);
  }, [status]);

  // A held score that will not be sent (see above). What is held is kept in a
  // reference so that the page leaving can still say what it was.
  const heldNow = useRef<{ value: string; competitor: string; entry: string } | null>(null);
  heldNow.current = status.kind === 'held' ? { value: status.value, competitor: routine.competitor.name, entry: routine.entry } : null;
  const drop = () => {
    const h = heldNow.current;
    if (!h) return;
    heldNow.current = null;
    sync().notice({ id: 'dropped-' + h.entry, source: 'system', severity: 'warning', lifetime: 'until-read', kind: 'score-dropped', text: h.value + '|' + h.competitor });
  };
  // The routine is published, or the device's position changes, under the hold.
  const seen = useRef({ state: routine.state, position: props.position });
  useEffect(() => {
    const before = seen.current;
    seen.current = { state: routine.state, position: props.position };
    if (before.position === props.position && !(routine.state === 'published' && before.state !== 'published')) return;
    if (heldNow.current) { drop(); setStatus({ kind: 'idle' }); }
  }, [routine.state, props.position]);
  // The score entry leaves the screen: another routine is on the floor (each has its own entry
  // here), the seat is lost, the ring is paused.
  useEffect(() => () => drop(), []);

  return (
    <div class="score" data-testid="score" data-undo={props.undo || 0}>
      <p class="hint" data-testid="hint">{guide ? t('score.hint', { from, to, max: formatScore(range.max, range) }) : t('score.hint.max', { max: formatScore(range.max, range) })}</p>
      {locked ? (
        <div data-testid="score-locked">
          <div class="submitted-row">
            {outsideGuide(own!.value, guide) ? <WarnSign label={outside} testid="outside-guide" class="warn-sign value-sign" size={36} /> : null}
            <div class="submitted-value" data-testid="submitted-value">{formatScore(own!.value, range)}</div>
          </div>
          <p class="status received">{t('score.locked')}</p>
          <AskReopen routine={routine} position={props.position} />
        </div>
      ) : routine.state === 'published' ? (
        <div class="submitted-value" data-testid="submitted-value">{own ? formatScore(own.value, range) : '—'}</div>
      ) : (
        <div>
          {own && own.reopened ? <p class="status failed" data-testid="score-reopened">
            {routine.reopened_panel ? t('score.reopened.panel') : t('score.reopened', { value: formatScore(own.value, range) })}
          </p> : null}
          <Keypad value={value} onChange={(v) => { setValue(v); setSettled(''); if (status.kind !== 'sending') setStatus({ kind: 'idle' }); }} range={range}
            onSubmit={submit} submitLabel={t('score.submit')} valid={inRange(value, range)} disabled={!canEnter || status.kind === 'sending'}
            hold={status.kind === 'held' ? { total: status.total } : undefined} onUndo={() => setStatus({ kind: 'idle' })} undoLabel={t('score.undo')}
            warning={settled === value && outsideGuide(value, guide) ? outside : undefined}
            pulse={status.kind === 'idle' || status.kind === 'failed' ? last : undefined} />
        </div>
      )}
      <StatusLine status={status} />
    </div>
  );
}

function StatusLine(props: { status: Status }) {
  const s = props.status;
  const offline = sync().connection() !== 'connected' && sync().connection() !== 'not-ready';
  // Held is not submitted (7.3): the line counts the seconds left and says how to take it back.
  if (s.kind === 'held') return <p class="status held" data-testid="status" data-status="held">{t('score.held', { n: Math.max(1, Math.ceil((s.until - performance.now()) / 1000)) })}</p>;
  if (s.kind === 'sending') return <p class="status sending" data-testid="status" data-status="sending">{offline ? t('score.unsent') : t('score.sending')}</p>;
  if (s.kind === 'received') return <p class="status received" data-testid="status" data-status="received">{t('score.received')} · {t('score.submitted', { value: s.value })}</p>;
  if (s.kind === 'failed') return <p class="status failed" data-testid="status" data-status="failed">{t('score.failed', { reason: s.reason })}</p>;
  return null;
}
