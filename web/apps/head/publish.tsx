// The single publish confirmation (11.5, 11.6): competitor and result large,
// every problem listed, one confirmation, no second step. A queued publish
// carries the result the head judge confirmed; the server rejects it as
// stale if inputs changed it meanwhile (16.7). The problems are the ring
// view's, so they stay current while the dialog is open: a judge who codes
// the last mark or gives Done meanwhile leaves the list (11.2, 11.5). An
// adjustment typed but not added is known only here and is listed with them. A tap
// outside the dialog, or Escape, is Cancel: nothing is published without the
// confirmation.
import { useEffect, useState } from 'preact/hooks';
import { t } from '../../shared/i18n';
import { sync } from '../../shared/device';
import { Button, Modal } from '../../shared/ui';
import type { Confirmation, Routine } from '../../shared/types';
import { rejection } from '../../sync/sync';
import { useTyped } from './typed';

export interface PublishRequest { entry: string; both?: string }

export function PublishDialog(props: { request: PublishRequest; routines: Routine[]; onClose: () => void }) {
  const [conf, setConf] = useState<Confirmation | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const s = sync();
  const req = props.request;

  // Step one: ask the server for the confirmation (result and problems as they stand now).
  useEffect(() => {
    void (async () => {
      const payload: Record<string, unknown> = { entry: req.entry, result: '' };
      if (req.both) payload.both = { entry: req.both, result: '' };
      const a = await s.command('publish', req.entry, payload);
      if (a.code === 'needs-confirmation' && a.details) setConf(a.details as Confirmation);
      else if (a.accepted) props.onClose();
      else setError(rejection(a));
    })();
  }, [req.entry, req.both]);

  const live = (entry: string) => props.routines.find((r) => r.entry === entry);

  const confirm = async () => {
    if (!conf) return;
    setBusy(true);
    const payload: Record<string, unknown> = { entry: conf.entry, result: conf.result, confirm: 'confirmed' };
    if (conf.partner) payload.both = { entry: conf.partner.entry, result: conf.partner.result };
    const a = await s.command('publish', conf.entry, payload);
    setBusy(false);
    if (a.accepted) { props.onClose(); return; }
    setError(a.code === 'stale' ? t('head.publish.stale') + ' ' + (a.message || '') : rejection(a));
  };

  return (
    <Modal onClose={props.onClose} testid="publish-dialog" class="publish">
      <h2>{t('head.publish.title')}</h2>
      {conf ? (
        <div>
          <One c={conf} live={live(conf.entry)} />
          {conf.partner ? <One c={conf.partner} live={live(conf.partner.entry)} /> : null}
        </div>
      ) : !error ? <p class="muted">…</p> : null}
      {error ? <p class="error" data-testid="publish-error">{error}</p> : null}
      <div class="actions">
        <Button onClick={props.onClose} testid="publish-cancel">{t('head.publish.cancel')}</Button>
        <Button kind="primary" disabled={!conf || busy || !!error} onClick={() => void confirm()} testid="publish-confirm">{t('head.publish.confirm')}</Button>
      </div>
    </Modal>
  );
}

function One(props: { c: Confirmation; live?: Routine }) {
  const c = props.c;
  // The routine's problems as the latest view has them; the confirmation's own are those of the
  // moment the dialog opened, used only while the routine is not in the view.
  const problems = (props.live ? props.live.problems : c.problems) || [];
  const typed = useTyped(c.entry);
  return (
    <div data-testid="publish-one">
      <div class="big-name" data-testid="publish-competitor">{c.competitor}</div>
      <div class="big-result" data-testid="publish-result">{c.result}</div>
      <div class="components">{Object.keys(c.components || {}).sort().map((k) => <span key={k}>{k}: {c.components[k]}</span>)}</div>
      {problems.length || typed.length ? (
        <div>
          <h3>{t('head.publish.problems')}</h3>
          <ul class="problems" data-testid="publish-problems">
            {problems.map((p, i) => <li key={i}>{p.position}{p.seat ? ` (${p.seat})` : ''}: {p.message}</li>)}
            {typed.map((x, i) => <li key={'typed' + i} data-testid="publish-typed">{t('head.adjust.typed')}: {x}</li>)}
          </ul>
        </div>
      ) : null}
    </div>
  );
}
