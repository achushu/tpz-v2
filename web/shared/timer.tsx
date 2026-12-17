// The timer as the head judge and the timekeeper see it (6.1–6.4, 6.7, 6.8).
// Its buttons are the same on both: Start, which is Stop from the start on
// and stays Stop — pressed on a stopped timer it takes the time again from
// the same start (6.4, sent with `again`) — and Reset, which alone discards
// the timing, after its one confirmation, and brings Start back. Taps carry
// their instant in server time; a device without a clock estimate waits
// (6.6). Taps made offline are queued with their instants and shown as
// unsent (16.7).
//
// The timekeeper's is large, a routine under the other for a pair: who
// started or stopped it, Reset, the time (coloured once it is stopped under
// or over the limits, which are not otherwise spoken of there), and Stop as
// wide as the screen, where Start (one for all the routines) stood.
//
// The head judge's is compact: one routine's timer beside its result, where
// `pair` says its start starts both, as it does while neither is started. There the limits are the caller's to
// show (beside the panel's title), the under or over stands under the time,
// on a line kept when there is nothing to say yet so that the panel does not
// change height (a ruleset without limits has no such line), what the caller
// gives as children stands under that line, and what is unsent is counted by
// the connection indicator alone. Reset stands at the left of those three
// and Start or Stop at their right, each as tall as they are together.
import type { ComponentChildren } from 'preact';
import { useRef, useState } from 'preact/hooks';
import type { Sync } from '../sync/sync';
import { t } from './i18n';
import { useTick } from './store';
import { formatClock, formatDuration, timerReading } from './time';
import { Button, Confirm, seatLabel } from './ui';
import type { Routine } from './types';
import { rejection } from '../sync/sync';

/** `limits` only says whether the ruleset has any for the style: the compact timer then keeps the line of the under or over. */
export function TimerPanel(props: { routines: Routine[]; sync: Sync; limits?: string[]; big?: boolean; compact?: boolean; pair?: boolean; children?: ComponentChildren }) {
  const sync = props.sync;
  const [resetting, setResetting] = useState<Routine | null>(null);
  const [late, setLate] = useState<string>('');
  // What the clock shows runs on through a network gap; only a tap needs a fresh estimate (design §6.4).
  const now = sync.reading();
  const anyRunning = props.routines.some((r) => r.timer && r.timer.start && !r.timer.stop);
  useTick(100, anyRunning);
  const ready = sync.ready();
  const unsent = props.compact ? 0 : sync.unsent();
  // A view can arrive just before the answer that settles the command which caused it, so the count
  // read at that render is one too many: look again until it is zero.
  useTick(500, unsent > 0);
  const first = props.routines[0];
  if (!first) return null;
  const limited = !!(props.limits && props.limits.length);
  // Not started and not published: one of a pair alone once only its own timing was reset (6.4).
  const startable = props.routines.filter((r) => !(r.timer && r.timer.start) && r.state !== 'published');
  const together = startable.length === props.routines.length;

  const start = async (r: Routine) => {
    const at = sync.instant();
    if (!at) return;
    const a = await sync.command('timer.start', r.entry, { entry: r.entry, at });
    if (!a.accepted) setLate(rejection(a));
  };
  // A second press on a routine's Stop within this long of the last is the same press (a double
  // click, a bouncing touch), not the time taken again. Each routine of a pair has its own.
  const lastStop = useRef<Record<string, number>>({});
  const stop = async (r: Routine) => {
    const at = sync.instant();
    if (!at) return;
    const pressed = Date.now();
    if (pressed - (lastStop.current[r.entry] || 0) < 400) return;
    lastStop.current[r.entry] = pressed;
    const payload: Record<string, unknown> = { entry: r.entry, at };
    // Pressed on a timer shown as stopped: the time is taken again from the same start (6.4).
    if (r.timer && r.timer.stop) payload.again = true;
    const a = await sync.command('timer.stop', r.entry, payload);
    if (!a.accepted) setLate(rejection(a));
  };
  // Under, over or within the limits (6.7), on the head judge's timer. `kept` draws the line
  // without its words when there is no assessment yet.
  const assessment = (r: Routine, kept?: boolean) => {
    if (!r.time) return kept ? <div class="limits idle" key={r.entry} aria-hidden="true">{t('timer.within')}</div> : null;
    return (
      <div class={`limits ${r.time.Over > 0 ? 'bad' : r.time.Under > 0 ? 'warn' : 'ok'}`} key={r.entry} data-testid="time-assessment">
        {r.time.Over > 0 ? t('timer.over', { d: formatDuration(r.time.Over) }) : r.time.Under > 0 ? t('timer.under', { d: formatDuration(r.time.Under) }) : t('timer.within')}
      </div>
    );
  };
  const reset = async (r: Routine) => {
    const a = await sync.command('timer.reset', r.entry, { entry: r.entry, confirm: 'confirmed' });
    if (!a.accepted) setLate(rejection(a));
  };

  const clock = (r: Routine) => {
    const ms = timerReading(r.timer, now);
    const cls = r.timer && r.timer.start && !r.timer.stop ? 'running' : r.time && r.time.Over > 0 ? 'over' : r.time && r.time.Under > 0 ? 'under' : '';
    return <div class={`clock ${cls}`} data-testid="clock">{ms !== null ? formatClock(ms) : r.timer && r.timer.start ? '–:––.–' : '0:00.0'}</div>;
  };
  const who = (r: Routine) => props.routines.length > 1 ? <div class="muted">{r.competitor.name}{r.floor ? ' · ' + r.floor : ''}</div> : null;
  // The timer's buttons: Start (for all the routines here while none is started, otherwise for the
  // one that is not), Stop for a
  // routine from its start on, and Reset, which waits for something to reset. Each routine of a
  // pair keeps its Stop until it is itself published: one may be published while the other runs
  // (23.6, 23.7).
  const stopButton = (r: Routine) => r.timer && r.timer.start && r.state !== 'published'
    ? <Button key={'stop-' + r.entry} kind="danger" disabled={!ready} onClick={() => void stop(r)} testid={'stop-' + r.entry}>{t('timer.stop')}</Button> : null;
  const resetButton = (r: Routine) => r.state !== 'published'
    ? <Button key={'reset-' + r.entry} disabled={!(r.timer && r.timer.start)} onClick={() => setResetting(r)} testid={'reset-' + r.entry}>{t('timer.reset')}</Button> : null;
  const startButton = together
    ? <Button kind="primary" disabled={!ready} onClick={() => void start(first)} testid="start">{props.routines.length > 1 || props.pair ? t('timer.pair.start') : t('timer.start')}</Button> : null;
  const startOne = (r: Routine) => !together && startable.includes(r)
    ? <Button key={'start-' + r.entry} kind="primary" disabled={!ready} onClick={() => void start(r)} testid={'start-' + r.entry}>{t('timer.start')}</Button> : null;

  return (
    <div class={`timer ${props.big ? 'big' : ''} ${props.compact ? 'compact' : ''}`} data-testid="timer">
      {props.compact ? (
        // Reset at the left; the time, the under or over and what the caller adds in the middle;
        // Start or Stop at the right.
        <div class="timer-body">
          <div class="timer-side">{props.routines.map(resetButton)}</div>
          <div class="timer-main">
            {props.routines.map((r) => <div class="timer-row" key={r.entry} data-testid={'timer-' + r.entry}>{who(r)}{clock(r)}</div>)}
            {props.routines.map((r) => assessment(r, limited))}
            {props.children}
          </div>
          <div class="timer-side">{startButton || props.routines.map((r) => stopButton(r) || startOne(r))}</div>
        </div>
      ) : null}
      {!props.compact ? props.routines.map((r) => {
        const ms = timerReading(r.timer, now);
        const own = stopButton(r) || startOne(r);
        // Who the line names (6.1), by seat: whoever stopped a stopped timer, whoever started a running one.
        const by = r.timer && r.timer.start && r.timed_by ? (r.timer.stop ? r.timed_by.stop : r.timed_by.start) : undefined;
        return (
          <div class="timer-row" key={r.entry} data-testid={'timer-' + r.entry}>
            {who(r)}
            <div class="muted" data-testid="timer-state">
              {!r.timer || !r.timer.start ? t('timer.not-started') : r.timer.stop ? t('timer.stopped', { time: formatClock(ms || 0) }) : t('timer.running')}
              {by ? ' · ' + t('timer.by', { who: by.kind === 'organizer' ? t('timer.by.organizer') : seatLabel(by) }) : ''}
            </div>
            {resetButton(r)}
            {clock(r)}
            {own ? <div class="controls">{own}</div> : null}
          </div>
        );
      }) : null}
      {!props.compact && startButton ? <div class="controls">{startButton}</div> : null}
      {!props.compact ? props.children : null}
      {!ready ? <div class="warn" data-testid="timer-not-ready">{t('timer.not-ready')}</div> : null}
      {unsent > 0 ? <div class="warn" data-testid="timer-unsent">{t('timer.unsent', { n: unsent })}</div> : null}
      {late ? <div class="bad" data-testid="timer-late">{t('timer.late', { reason: late })}<Button onClick={() => setLate('')}>{t('notice.dismiss')}</Button></div> : null}
      {resetting ? (
        <Confirm text={t('timer.reset.confirm', { time: formatClock(timerReading(resetting.timer, now) || 0) })} yes={t('timer.reset')} danger
          onYes={() => { const r = resetting; setResetting(null); void reset(r); }} onNo={() => setResetting(null)} testid="reset-confirm" />
      ) : null}
    </div>
  );
}
