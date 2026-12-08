// The timer as the head judge and the timekeeper see it (6.1–6.4, 6.7, 6.8):
// large start and stop, the time limits with under/over, restart after one
// confirmation. Taps carry their instant in server time; a device without a
// clock estimate waits (6.6). Taps made offline are queued with their
// instants and shown as unsent (16.7). The head judge's is compact: one
// routine's timer beside its result, where `pair` says its start starts both.
import { useState } from 'preact/hooks';
import type { Sync } from '../sync/sync';
import { t } from './i18n';
import { useTick } from './store';
import { formatClock, formatDuration, timerReading } from './time';
import { Button, Confirm } from './ui';
import type { Routine } from './types';

export function TimerPanel(props: { routines: Routine[]; sync: Sync; limits?: string[]; big?: boolean; compact?: boolean; pair?: boolean }) {
  const sync = props.sync;
  const [restart, setRestart] = useState<Routine | null>(null);
  const [late, setLate] = useState<string>('');
  const now = sync.instant();
  const anyRunning = props.routines.some((r) => r.timer && r.timer.start && !r.timer.stop);
  useTick(100, anyRunning);
  const ready = sync.ready();
  const unsent = sync.unsent();
  // A view can arrive just before the answer that settles the command which caused it, so the count
  // read at that render is one too many: look again until it is zero.
  useTick(500, unsent > 0);
  const first = props.routines[0];
  if (!first) return null;
  const allUnpublished = props.routines.every((r) => r.state !== 'published');
  const started = props.routines.some((r) => r.timer && r.timer.start);

  const start = async () => {
    const at = sync.instant();
    if (!at) return;
    const a = await sync.command('timer.start', first.entry, { entry: first.entry, at });
    if (!a.accepted) setLate(a.message || a.code || 'rejected');
  };
  const stop = async (r: Routine) => {
    const at = sync.instant();
    if (!at) return;
    const a = await sync.command('timer.stop', r.entry, { entry: r.entry, at });
    if (!a.accepted) setLate(a.message || a.code || 'rejected');
  };
  const reset = async (r: Routine) => {
    const a = await sync.command('timer.reset', r.entry, { entry: r.entry, confirm: 'confirmed' });
    if (!a.accepted) setLate(a.message || a.code || 'rejected');
  };

  return (
    <div class={`timer ${props.big ? 'big' : ''} ${props.compact ? 'compact' : ''}`} data-testid="timer">
      {props.routines.map((r) => {
        const ms = timerReading(r.timer, now);
        const cls = r.timer && r.timer.start && !r.timer.stop ? 'running' : r.time && r.time.Over > 0 ? 'over' : r.time && r.time.Under > 0 ? 'under' : '';
        return (
          <div class="timer-row" key={r.entry} data-testid={'timer-' + r.entry}>
            {props.routines.length > 1 ? <div class="muted">{r.competitor.name}{r.floor ? ' · ' + r.floor : ''}</div> : null}
            <div class={`clock ${cls}`} data-testid="clock">{ms === null ? '0:00.0' : formatClock(ms)}</div>
            {!props.compact ? (
              <div class="muted" data-testid="timer-state">
                {!r.timer || !r.timer.start ? t('timer.not-started') : r.timer.stop ? t('timer.stopped', { time: formatClock(ms || 0) }) : t('timer.running')}
                {r.timer && r.timer.start && r.timer.started_by ? ' · ' + t('timer.by', { who: actorLabel(r.timer.started_by) }) : ''}
              </div>
            ) : null}
            {r.time ? (
              <div class={`limits ${r.time.Over > 0 ? 'bad' : r.time.Under > 0 ? 'warn' : 'ok'}`} data-testid="time-assessment">
                {r.time.Over > 0 ? t('timer.over', { d: formatDuration(r.time.Over) }) : r.time.Under > 0 ? t('timer.under', { d: formatDuration(r.time.Under) }) : t('timer.within')}
              </div>
            ) : null}
            {r.timer && r.timer.start && !r.timer.stop && allUnpublished ? (
              <div class="controls">
                <Button kind="danger" disabled={!ready} onClick={() => void stop(r)} testid={'stop-' + r.entry}>{t('timer.stop')}</Button>
              </div>
            ) : null}
            {r.timer && r.timer.stop && r.state !== 'published' ? (
              <Button onClick={() => setRestart(r)} testid={'restart-' + r.entry}>{t('timer.restart')}</Button>
            ) : null}
          </div>
        );
      })}
      {!started && allUnpublished ? (
        <div class="controls">
          <Button kind="primary" disabled={!ready} onClick={() => void start()} testid="start">{props.routines.length > 1 || props.pair ? t('timer.pair.start') : t('timer.start')}</Button>
        </div>
      ) : null}
      {props.limits && props.limits.length ? <div class="muted" data-testid="limits">{t('timer.limits', { limits: props.limits.join('; ') })}</div> : null}
      {!ready ? <div class="warn" data-testid="timer-not-ready">{t('timer.not-ready')}</div> : null}
      {unsent > 0 ? <div class="warn" data-testid="timer-unsent">{t('timer.unsent', { n: unsent })}</div> : null}
      {late ? <div class="bad" data-testid="timer-late">{t('timer.late', { reason: late })}<Button onClick={() => setLate('')}>{t('notice.dismiss')}</Button></div> : null}
      {restart ? (
        <Confirm text={t('timer.restart.confirm', { time: formatClock(timerReading(restart.timer, now) || 0) })} yes={t('timer.restart')} danger
          onYes={() => { const r = restart; setRestart(null); void reset(r); }} onNo={() => setRestart(null)} testid="restart-confirm" />
      ) : null}
    </div>
  );
}

export function actorLabel(a: { Kind: string; ID: string }): string {
  if (a.Kind === 'seat' || a.Kind === 'user') return a.ID;
  return a.Kind;
}
