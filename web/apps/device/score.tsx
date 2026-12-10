// Score entry (task 29; 7.1, 7.3, 7.7–7.9, 23.5): keypad with the value
// shown large and a distinct submit control; sending / received / failed;
// one current score per position, revisable only after the head judge
// reopens it; the post-publish comparison shown briefly then collapsed to
// an expandable indicator (7.8).
import { useEffect, useState } from 'preact/hooks';
import { t } from '../../shared/i18n';
import { sync } from '../../shared/device';
import { Button, Keypad, formatScore, inRange } from '../../shared/ui';
import type { Comparison, Panel, Range, Routine } from '../../shared/types';
import { rejection } from '../../sync/sync';

type Status = { kind: 'idle' } | { kind: 'sending'; value: string } | { kind: 'received'; value: string } | { kind: 'failed'; value: string; reason: string };

export function ScoreEntry(props: { routine: Routine; panel: Panel; position: string; comparison?: Comparison }) {
  const { routine, panel } = props;
  const [value, setValue] = useState('');
  const [status, setStatus] = useState<Status>({ kind: 'idle' });
  const own = ((routine.inputs && routine.inputs.Scores) || [])[0];
  const range = panel.range!;
  const locked = !!own && !own.reopened && routine.state !== 'published';
  const canEnter = routine.state !== 'published' && (!own || own.reopened);

  // A new routine (or a reopen) resets the pad.
  useEffect(() => { setValue(''); setStatus({ kind: 'idle' }); }, [routine.entry, !!(own && own.reopened)]);

  const submit = async () => {
    if (!inRange(value, range)) return;
    const v = value;
    setStatus({ kind: 'sending', value: v });
    const a = await sync().command('score.submit', routine.entry, { entry: routine.entry, value: v });
    if (a.accepted) setStatus({ kind: 'received', value: v });
    else setStatus({ kind: 'failed', value: v, reason: rejection(a) });
  };

  return (
    <div class="score" data-testid="score">
      {routine.hint ? <p class="hint" data-testid="hint">{t('score.hint', { min: formatScore(routine.hint.min, range), max: formatScore(routine.hint.max, range) })}</p> : null}
      {locked ? (
        <div data-testid="score-locked">
          <div class="submitted-value" data-testid="submitted-value">{formatScore(own!.value, range)}</div>
          <p class="status received">{t('score.locked')}</p>
        </div>
      ) : routine.state === 'published' ? (
        <div class="submitted-value" data-testid="submitted-value">{own ? formatScore(own.value, range) : '—'}</div>
      ) : (
        <div>
          {own && own.reopened ? <p class="status failed" data-testid="score-reopened">{t('score.reopened')} ({formatScore(own.value, range)})</p> : null}
          <Keypad value={value} onChange={(v) => { setValue(v); if (status.kind !== 'sending') setStatus({ kind: 'idle' }); }} range={range}
            onSubmit={() => void submit()} submitLabel={t('score.submit')} valid={inRange(value, range)} disabled={!canEnter || status.kind === 'sending'} />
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
