// The matrix of a checklist panel on the head judge's screen (11.15): a
// column for each declared element — the movements and the connections, in
// sheet order — and a row for each panel position, with a check mark where
// the judge confirmed the element and a cross where the judge failed it. An
// element the judge did not touch counts as confirmed (D6) and is shown as
// one. A position that has not submitted shows what its judge has marked so
// far, as it is marked and fainter than a submission, with the elements not
// set yet left empty: they are counted only when the judge submits (9.3). A
// connection beside a technique the judge has failed shows as failed with it
// (9.2), as it will be counted at the submission.
// The same holds while a reopened position is revising. Each row is
// headed by its position's seat with its Reopen button at the seat's right,
// as a line of the time graph is, which is how
// the matrix stands in for the panel's rows among the inputs; the panel's
// Reopen panel button stands beside its heading. Above the matrix the
// declared difficulty reads as it was declared, its connections not taken
// apart ("Nandu: 312A+324B 323B+1 | 323A+3"). Nothing is
// decided here: which elements stand is the server's, in the explanation.
import type { ComponentChildren } from 'preact';
import { nameOf, t } from '../../shared/i18n';
import type { Element, Outcome, Panel, Routine, ViewSeat } from '../../shared/types';
import { askedClass, ReopenButton, SeatWho } from './seat';
import { shortOver } from '../../shared/ruleset';
import { useStore } from '../../shared/store';
import { focus, setFocus } from './reference';

/** What a column is headed with: a movement by its code, a connection by the "+" that joins its two halves. */
function heading(e: Element): string {
  if (e.class !== 'connection') return e.code;
  const parts = e.code.split('+');
  return '+' + (parts.length > 1 ? parts[parts.length - 1] : '');
}

/**
 * The declared difficulty as it was declared (2.10), not laid out element by
 * element: each section's combinations as written, the sections set apart,
 * a section with nothing declared left out.
 */
function declaredCodes(sections: string[] | undefined): string {
  return (sections || []).map((s) => s.trim().replace(/\s+/g, ' ')).filter((s) => s).join(' | ');
}

/**
 * Where a column begins something: a heavier line down the matrix before a
 * new section, a thin one before a new combination within a section.
 */
function startOf(elements: Element[], i: number): string {
  if (i === 0) return '';
  if (elements[i - 1].section !== elements[i].section) return 'section-start';
  return elements[i - 1].combination !== elements[i].combination ? 'combo-start' : '';
}

export function ChecklistMatrix(props: { panel: Panel; seats: ViewSeat[]; routine: Routine; reopenPanel?: ComponentChildren; onReopen: (position: string) => void }) {
  const { panel, routine } = props;
  const elements = routine.declaration || [];
  const checklists = ((routine.inputs && routine.inputs.Checklists) || []).filter((x) => x.panel === panel.id);
  const drafts = ((routine.inputs && routine.inputs.ChecklistDrafts) || []).filter((x) => x.panel === panel.id);
  const published = routine.state === 'published';
  const codes = declaredCodes(routine.declared);
  // The reference (11.16): a column's heading shows its element, and a combination of the declared
  // difficulty above the matrix shows the elements it is made of. The declared combinations and the
  // elements' are the same ones in the same order; where they do not pair off, nothing is clicked.
  const focused = useStore(focus);
  const inFocus = focused && focused.kind === 'elements' && focused.entry === routine.entry ? focused.indices : [];
  const combos: number[][] = [];
  elements.forEach((e, i) => { if (i === 0 || startOf(elements, i)) combos.push([]); combos[combos.length - 1].push(e.index); });
  const declaredSections = (routine.declared || []).map((s) => s.trim().split(/\s+/).filter((x) => x)).filter((s) => s.length);
  const paired = declaredSections.reduce((n, s) => n + s.length, 0) === combos.length;
  let combo = 0;
  return (
    <div class="check-matrix" data-testid={'check-matrix-' + panel.id}>
      <div class="panel-head"><h3>{t('head.matrix', { panel: panel.id })}</h3>{props.reopenPanel}</div>
      {/* What the judges are confirming, shown and not edited here: correcting it is the organizer's. */}
      {codes ? (
        <p class="cm-declared" data-testid="declaration"><span class="muted">{t('head.nandu')}</span> <b>{!paired ? codes : declaredSections.map((s, i) => [i ? ' | ' : '', s.map((c, k) => {
          const indices = combos[combo++];
          return [k ? ' ' : '', <button key={i + '-' + k} type="button" class={`cm-combo ${inFocus.length && indices.indexOf(inFocus[0]) >= 0 ? 'focused' : ''}`} data-testid="declared-combination"
            onClick={() => setFocus({ kind: 'elements', entry: routine.entry, indices })}>{c}</button>];
        })])}</b></p>
      ) : null}
      <div class="cm-scroll">
        <table>
          <thead>
            <tr>
              <th />
              {elements.map((e, i) => {
                const connection = e.class === 'connection';
                const name = connection ? nameOf(e.short) || nameOf(e.names, t('checklist.connection')) : nameOf(shortOver(e.names, e.short), t('checklist.technique'));
                return (
                  <th key={e.index} scope="col" title={`${e.code} · ${name}`} data-testid={'matrix-element-' + e.index} data-class={e.class}
                    class={`clickable ${connection ? 'connection' : ''} ${startOf(elements, i)} ${inFocus.length === 1 && inFocus[0] === e.index ? 'focused' : ''}`}
                    onClick={() => setFocus({ kind: 'elements', entry: routine.entry, indices: [e.index] })}>
                    {heading(e)}
                  </th>
                );
              })}
            </tr>
          </thead>
          <tbody>
            {props.seats.map((seat) => {
              const pos = seat.position!.slice(panel.id.length);
              const cl = checklists.find((x) => x.position === pos);
              // Marks made and not yet submitted, by a position still judging or revising after a reopen.
              const draft = drafts.find((x) => x.position === pos);
              return (
                <tr key={seat.id} class={askedClass(routine, seat.position!).trim() || undefined} data-testid={'input-' + seat.position} data-submitted={cl ? 'true' : 'false'} data-live={draft ? 'true' : 'false'}>
                  <th scope="row">
                    <span class="cm-seat">
                      <SeatWho seat={seat} class="cm-who">
                        {cl
                          ? (cl.reopened ? <span data-testid="checklist-reopened">{t('head.reopened')}</span> : null)
                          : <span class="waiting" data-testid="waiting">{t('head.waiting.short')}</span>}
                      </SeatWho>
                      {!published && cl && !cl.reopened ? <ReopenButton routine={routine} position={seat.position!} onClick={() => props.onReopen(pos)} /> : null}
                    </span>
                  </th>
                  {elements.map((e, i) => {
                    // An element not set in a checklist in progress is not counted yet, and stays empty.
                    const forced = !!draft && (e.fails_with || []).some((k) => draft.outcomes[k] === 'failed');
                    const o: Outcome | undefined = forced ? 'failed' : draft ? draft.outcomes[e.index] || undefined : cl ? cl.outcomes[e.index] || '' : undefined;
                    const bad = o === 'failed' || o === 'mismatch';
                    const shown = o === undefined ? '' : bad ? 'failed' : 'confirmed';
                    const label = shown ? t('checklist.' + shown) + (draft ? ' · ' + t('head.matrix.live') : '') : '';
                    return (
                      <td key={e.index} data-testid={'matrix-cell-' + e.index} data-outcome={shown || 'none'} title={label} aria-label={label}
                        class={`${shown} ${draft ? 'live' : ''} ${startOf(elements, i)}`}>
                        {o === undefined ? '' : bad ? '✗' : '✓'}
                      </td>
                    );
                  })}
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      <p class="cm-legend muted">
        <span><b class="confirmed">✓</b> {t('checklist.confirmed')}</span>
        <span><b class="failed">✗</b> {t('checklist.failed')}</span>
        {published ? null : <span><b class="confirmed live">✓</b> <b class="failed live">✗</b> {t('head.matrix.live')}</span>}
      </p>
    </div>
  );
}
