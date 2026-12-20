// Score entry (task 29; 7.1, 7.3, 7.7–7.9, 23.5): keypad with the value
// shown large and a distinct submit control; held / sending / received /
// failed; one current score per position, revisable only after the head judge
// reopens it; the post-publish comparison shown briefly then collapsed to
// an expandable indicator (7.8).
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
import { Button, Keypad, formatScore, inRange } from '../../shared/ui';
import type { Comparison, Panel, Range, Routine } from '../../shared/types';
import { rejection } from '../../sync/sync';
import { AskReopen } from './ask';

type Status = { kind: 'idle' } | { kind: 'held'; value: string; total: number; until: number } | { kind: 'sending'; value: string }
  | { kind: 'received'; value: string } | { kind: 'failed'; value: string; reason: string };

export function ScoreEntry(props: { routine: Routine; panel: Panel; position: string; comparison?: Comparison; /** The undo window in milliseconds, 0 for none (7.10). */ undo?: number }) {
  const { routine, panel } = props;
  const [value, setValue] = useState('');
  const [status, setStatus] = useState<Status>({ kind: 'idle' });
  useTick(250, status.kind === 'held');
  const own = ((routine.inputs && routine.inputs.Scores) || [])[0];
  const range = panel.range!;
  const locked = !!own && !own.reopened && routine.state !== 'published';
  const canEnter = routine.state !== 'published' && (!own || own.reopened);

  // A new routine (or a reopen) resets the pad.
  useEffect(() => { setValue(''); setStatus({ kind: 'idle' }); }, [routine.entry, !!(own && own.reopened)]);

  const send = async (v: string) => {
    setStatus({ kind: 'sending', value: v });
    const a = await sync().command('score.submit', routine.entry, { entry: routine.entry, value: v });
    if (a.accepted) setStatus({ kind: 'received', value: v });
    else setStatus({ kind: 'failed', value: v, reason: rejection(a) });
  };
  const submit = () => {
    if (!inRange(value, range) || status.kind === 'held' || status.kind === 'sending') return;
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
      {routine.hint ? <p class="hint" data-testid="hint">{t('score.hint', { min: formatScore(routine.hint.min, range), max: formatScore(routine.hint.max, range) })}</p> : null}
      {locked ? (
        <div data-testid="score-locked">
          <div class="submitted-value" data-testid="submitted-value">{formatScore(own!.value, range)}</div>
          <p class="status received">{t('score.locked')}</p>
          <AskReopen routine={routine} position={props.position} />
        </div>
      ) : routine.state === 'published' ? (
        <div class="submitted-value" data-testid="submitted-value">{own ? formatScore(own.value, range) : '—'}</div>
      ) : (
        <div>
          {own && own.reopened ? <p class="status failed" data-testid="score-reopened">{t('score.reopened')} ({formatScore(own.value, range)})</p> : null}
          <Keypad value={value} onChange={(v) => { setValue(v); if (status.kind !== 'sending') setStatus({ kind: 'idle' }); }} range={range}
            onSubmit={submit} submitLabel={t('score.submit')} valid={inRange(value, range)} disabled={!canEnter || status.kind === 'sending'}
            hold={status.kind === 'held' ? { total: status.total } : undefined} onUndo={() => setStatus({ kind: 'idle' })} undoLabel={t('score.undo')} />
          <p class="hint">{t('score.range', { min: range.min, max: range.max, inc: range.increment })}</p>
        </div>
      )}
      <StatusLine status={status} />
      {props.comparison ? <ComparisonBox c={props.comparison} range={range} /> : null}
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

/** 7.8: shown for about five seconds after a publish, then collapsed until expanded; until the next routine is published. */
export function ComparisonBox(props: { c: Comparison; range?: Range }) {
  const [open, setOpen] = useState(true);
  const key = props.c.entry + props.c.published;
  useEffect(() => {
    setOpen(true);
    const id = window.setTimeout(() => setOpen(false), 5000);
    return () => window.clearTimeout(id);
  }, [key]);
  const c = props.c;
  if (!open) {
    return (
      <div class="comparison collapsed" data-testid="comparison" data-open="false">
        <Button onClick={() => setOpen(true)} testid="comparison-expand">{t('score.published.show')}: {c.competitor}{c.component ? ` · ${c.component}` : ''}</Button>
      </div>
    );
  }
  return (
    <div class="comparison" data-testid="comparison" data-open="true">
      <div><small>{c.competitor}</small></div>
      {c.own && c.own.length ? <div><small>{t('score.published.own')}</small><div class="big" data-testid="comparison-own">{c.own.map((v) => formatScore(v, props.range)).join(', ')}</div></div> : null}
      {c.component ? <div><small>{t('score.published.panel')} {c.panel}</small><div class="big" data-testid="comparison-panel">{c.component}</div></div> : null}
      {c.result ? <div><small>{t('score.published.final')}</small><div class="big">{c.result}</div></div> : null}
      <Button onClick={() => setOpen(false)} testid="comparison-hide">{t('score.published.hide')}</Button>
    </div>
  );
}
