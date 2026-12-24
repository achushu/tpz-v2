// The card of a judge's mark on the time graph (11.14; mark-card-design.md): a
// click on the mark opens it beside the mark, with what is needed to decide
// whether the head judge deducts the code too — the code and its name, the
// other positions' marks near it, what stands against adding it — and the
// button that adds it, or takes it back. The deduction it adds is the one a
// typed code makes, and names the mark (11.3).
//
// Whether the mark matched and whether it was added is the server's, in the
// time line. The card warns and prevents nothing, but that a mark that
// matched, or was added, has nothing to add.
import { useState } from 'preact/hooks';
import { nameOf, t } from '../../shared/i18n';
import { sync } from '../../shared/device';
import { OutsideSign } from '../../shared/reference';
import { agreementWindow, appliesTo, codeHint, findCode, nearMarks, styleGroupOf } from '../../shared/ruleset';
import { Button } from '../../shared/ui';
import type { Definition, MarkTimeline, Routine } from '../../shared/types';
import { rejection } from '../../sync/sync';
import { MarkList, setOpenCard } from './reference';

export function MarkCard(props: { def: Definition; routine: Routine; tl: MarkTimeline; mark: NonNullable<MarkTimeline['marks']>[number] }) {
  const { def, routine, tl, mark } = props;
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const code = mark.code || '';
  const table = (def.panels.find((p) => p.id === tl.panel) || { codes: '' }).codes || '';
  const codes = def['code-tables'] && def['code-tables'][table];
  const entry = code ? findCode(def, table, code) : null;
  const applies = !entry || !codes || appliesTo(def, codes, entry, routine.event.style);
  const near = nearMarks(tl, mark.id, agreementWindow(def, tl.panel));

  const published = routine.state === 'published';
  const deductions = tl.head_judge || [];
  const mine = deductions.find((d) => d.mark === mark.id);
  const matched = (tl.deductions || []).some((d) => (d.marks || []).indexOf(mark.id) >= 0);
  const adds = !!code && !mine && !matched && !published;
  const dones = (routine.inputs && routine.inputs.Dones) || [];
  const waiting: string[] = [];
  for (let n = 1; n <= tl.positions; n++) if (!dones.some((x) => x.panel === tl.panel && x.position === String(n))) waiting.push(tl.panel + n);

  const run = async (kind: string, payload: Record<string, unknown>) => {
    setError('');
    setBusy(true);
    const a = await sync().command(kind, routine.entry, { entry: routine.entry, ...payload });
    setBusy(false);
    if (a.accepted) setOpenCard(null); else setError(rejection(a));
  };

  return (
    <>
      <div class="mc-head">
        {code ? <b class="mc-code" data-testid="mark-card-code">{code}</b> : null}
        {code
          ? <span class={`mc-name ${applies ? '' : 'warn'}`}>{entry ? nameOf(codeHint(entry, styleGroupOf(def, routine.event.style))) : ''}{applies ? null : <OutsideSign code={code} testid="mark-card-outside" />}</span>
          : <span class="mc-name warn">{t('ref.mark.no-code')}</span>}
        <button type="button" class="mg-badge-x" aria-label={t('head.close')} title={t('head.close')} onClick={() => setOpenCard(null)} data-testid="mark-card-close">×</button>
      </div>
      <h4>{t('ref.marks.near', { s: String(agreementWindow(def, tl.panel) / 1e9) })}</h4>
      {near.length
        ? <MarkList def={def} table={table} routine={routine} tl={tl} marks={near} from={mark.id} named={code} />
        : <p class="muted">{t('ref.marks.none')}</p>}
      {mine || matched ? (
        <p class={mine && matched ? 'warn' : matched ? 'ok' : undefined} data-testid="mark-card-state">
          {t(mine && matched ? 'head.mark.twice' : matched ? 'head.mark.matched' : 'head.mark.added')}
        </p>
      ) : null}
      {adds && waiting.length ? <p class="warn" data-testid="mark-card-waiting">{t('head.mark.waiting', { positions: waiting.join(', ') })}</p> : null}
      {adds && deductions.some((d) => d.code === code) ? <p class="warn" data-testid="mark-card-already">{t('head.mark.already', { code })}</p> : null}
      {error ? <p class="error" data-testid="mark-card-error">{error}</p> : null}
      {adds ? <Button kind="primary" disabled={busy} onClick={() => void run('adjustment.add', { code, mark: mark.id })} testid="mark-card-add">{t('head.deduct')}</Button> : null}
      {mine && !published ? <Button disabled={busy} onClick={() => void run('adjustment.remove', { adjustment: mine.id })} testid="mark-card-remove">{t('head.mark.remove')}</Button> : null}
    </>
  );
}
