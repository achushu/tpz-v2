// Declared difficulty confirmation (task 31; 9.1–9.4): elements and
// connections in performance order, grouped by section, with code and name;
// each set confirmed or failed, changeable until submitted; the submission
// summary says how untouched elements were counted (D6); no valid
// declaration says so. Until it is submitted the same count stands above
// Submit and follows every touch (9.3, task 94), a connection failed with its
// technique among the failed, so that the line before Submit is the line
// after it. It is a count and asks nothing. A connection is named by what it adds to the
// technique boxes beside it: one that ends in a landing by the landing, one
// between two techniques is titled "(Connection)" in place of its code, with
// its step limit beneath.
//
// Each confirmed or failed is sent as it is set (checklist.mark), so that the
// head judge sees it at once (11.15) and the checklist in progress stays
// with the seat through a reload or a change of device (4.9); like a timed
// mark it is queued through a network gap. Nothing counts until Submit (9.3).
// Once submitted, the judge can ask the head judge to reopen it (7.11), and
// one that was reopened says so until it is submitted again (7.14).
//
// A connection beside a technique the judge has failed is failed with it
// (9.2, D3: the IWUF rules confirm no connection before or after a technique
// that was not successfully executed). The server names the techniques each
// element fails with; here the connection shows as failed, says with which
// technique, and cannot be set while that technique stays failed. What the
// judge had set on it is kept underneath and comes back if the technique is
// set otherwise. Nothing else follows from a failure: a failed connection
// leaves the technique after it to be judged on its own.
import { useEffect, useRef, useState } from 'preact/hooks';
import { nameOf, t } from '../../shared/i18n';
import { sync } from '../../shared/device';
import { shortOver } from '../../shared/ruleset';
import { Button } from '../../shared/ui';
import type { Element, Outcome, Panel, Routine } from '../../shared/types';
import { rejection } from '../../sync/sync';
import { AskReopen } from './ask';
import { useLastToSubmit } from './last';

// The combination as it was declared ("353B+323B+6"), rebuilt from its
// elements: a connection's code repeats the technique before it, and a
// technique after a connection repeats the connection's second half.
function comboCode(combo: Element[]): string {
  const tokens: string[] = [];
  for (const e of combo) {
    for (const part of e.code.split('+')) {
      if (tokens[tokens.length - 1] !== part) tokens.push(part);
    }
  }
  return tokens.join('+');
}

export function ChecklistView(props: { routine: Routine; panel: Panel; position: string }) {
  const { routine } = props;
  const own = ((routine.inputs && routine.inputs.Checklists) || [])[0];
  const elements = routine.declaration || [];
  // The checklist as the server holds it for this position: in progress, or
  // what was submitted and has been reopened, or untouched.
  const draft = ((routine.inputs && routine.inputs.ChecklistDrafts) || [])[0];
  const held: Outcome[] = draft ? draft.outcomes : own && own.reopened ? own.outcomes : [];
  const heldNow = useRef(held);
  heldNow.current = held;
  // What the judge sees is kept here so that a touch never waits for the
  // server (16.4). The server's copy is taken up for a new routine, a
  // submission or a reopen, and otherwise whenever no mark of this device's
  // is still on its way, which is how a device taking over the seat
  // continues the checklist.
  const [outcomes, setOutcomes] = useState<Outcome[]>([]);
  const [status, setStatus] = useState<string>('');
  const sending = useRef(0);
  const shownFor = useRef('');
  const identity = `${routine.entry}|${own ? own.id : ''}|${own && own.reopened ? 'reopened' : ''}`;
  useEffect(() => {
    if (shownFor.current !== identity) { shownFor.current = identity; setStatus(''); } else if (sending.current > 0) return;
    setOutcomes(held.slice());
  }, [identity, held.join(',')]);

  const last = useLastToSubmit(routine);

  if (routine.no_declaration) {
    return <p class="warn" data-testid="no-declaration">{t('checklist.none')}</p>;
  }
  const locked = !!own && !own.reopened;
  const editable = routine.state !== 'published' && !locked;
  const setOf = (i: number): Outcome => (locked ? own!.outcomes[i] || '' : outcomes[i] || '');
  // The failed technique an element is failed with, if any.
  const failedWith = (e: Element): Element | undefined => {
    const j = (e.fails_with || []).find((k) => setOf(k) === 'failed');
    return j === undefined ? undefined : elements.find((x) => x.index === j);
  };
  const outcomeOf = (e: Element): Outcome => (failedWith(e) ? 'failed' : setOf(e.index));
  const set = (i: number, o: Outcome) => {
    if (!editable) return;
    // A second touch of the same button takes the outcome off again.
    const value: Outcome = (outcomes[i] || '') === o ? '' : o;
    setOutcomes((prev) => { const next = prev.slice(); while (next.length < elements.length) next.push(''); next[i] = value; return next; });
    setStatus('');
    sending.current++;
    void sync().command('checklist.mark', routine.entry, { entry: routine.entry, element: i, outcome: value }).then((a) => {
      sending.current--;
      if (a.accepted) return;
      // A refused mark is said, and the checklist shows what the server holds again.
      setStatus(rejection(a));
      if (sending.current === 0) setOutcomes(heldNow.current.slice());
    });
  };
  const submit = async () => {
    setStatus('sending');
    const full = elements.map((_, i) => outcomes[i] || '');
    const a = await sync().command('checklist.submit', routine.entry, { entry: routine.entry, outcomes: full });
    setStatus(a.accepted ? '' : rejection(a));
  };

  const sections = new Map<number, Map<number, Element[]>>();
  for (const e of elements) {
    if (!sections.has(e.section)) sections.set(e.section, new Map());
    const combos = sections.get(e.section)!;
    if (!combos.has(e.combination)) combos.set(e.combination, []);
    combos.get(e.combination)!.push(e);
  }
  // The count of what stands (9.3): `outcomeOf` is what was submitted when the checklist is
  // locked, and before that what the judge set, with the connections a failed technique fails.
  let confirmed = 0, failed = 0, untouched = 0;
  elements.forEach((e) => { const o = outcomeOf(e); if (o === 'confirmed') confirmed++; else if (o === '') untouched++; else failed++; });
  const summary = t('checklist.summary', { confirmed, failed, untouched });
  // The same words with the number failed set out, when there is one: a wrong Failed is what costs the athlete.
  const failedWords = t('checklist.summary.failed', { failed });
  const cut = failed > 0 ? summary.indexOf(failedWords) : -1;

  return (
    <div class="checklist" data-testid="checklist" data-locked={locked ? 'true' : 'false'}>
      {Array.from(sections.keys()).sort((a, b) => a - b).map((sec) => (
        <div class="section" key={sec}>
          <h3>{t('checklist.section', { n: sec + 1 })}</h3>
          {Array.from(sections.get(sec)!.values()).map((combo, ci) => (
            <div class="combination" key={ci}>
              <h4 data-testid="combination-code">{comboCode(combo)}</h4>
              {combo.map((e, i) => {
                const o = outcomeOf(e);
                const cause = failedWith(e);
                const connection = e.class === 'connection';
                const joins = connection && i + 1 < combo.length && combo[i + 1].class !== 'connection';
                const short = nameOf(e.short);
                // A connection by what it adds; a technique by its short name where the table has one (9.1).
                const name = connection ? short || nameOf(e.names, t('checklist.connection')) : nameOf(shortOver(e.names, e.short), t('checklist.technique'));
                return (
                  <div class={`element ${e.class} ${cause ? 'forced' : ''}`} key={e.index} data-testid={'element-' + e.index} data-outcome={o} data-forced={cause ? 'true' : 'false'}>
                    <div class="code" data-testid="element-title">{joins ? t('checklist.connection') : e.code}</div>
                    {joins ? null : <div class="val" data-testid="element-name">{name}</div>}
                    {joins && short ? <small class="val" data-testid="element-steps">{short}</small> : null}
                    <div class="outcomes">
                      <button type="button" class={`confirmed ${o === 'confirmed' ? 'on' : ''}`} disabled={!editable || !!cause} onClick={() => set(e.index, 'confirmed')} data-testid="confirm">{t('checklist.confirmed')}</button>
                      <button type="button" class={`failed ${o === 'failed' || o === 'mismatch' ? 'on' : ''}`} disabled={!editable || !!cause} onClick={() => set(e.index, 'failed')} data-testid="fail">{t('checklist.failed')}</button>
                    </div>
                    {cause ? <small class="forced-note" data-testid="element-forced">{t('checklist.forced', { code: cause.code })}</small> : null}
                    {locked && o === '' ? <small>{t('checklist.untouched')}</small> : null}
                  </div>
                );
              })}
            </div>
          ))}
        </div>
      ))}
      {locked ? (
        <div>
          <p class="status received" data-testid="checklist-submitted">{t('checklist.submitted')}: {summary}</p>
          <AskReopen routine={routine} position={props.position} />
        </div>
      ) : editable ? (
        <div>
          <p class="muted checklist-summary" data-testid="checklist-summary">
            {cut < 0 ? summary : [summary.slice(0, cut), <strong>{failedWords}</strong>, summary.slice(cut + failedWords.length)]}
          </p>
          {own && own.reopened && status !== 'sending' ? <p class="warn" data-testid="checklist-reopened">{t(routine.reopened_panel ? 'marks.done.reopened.panel' : 'marks.done.reopened')}</p> : null}
          <Button kind="primary" class={`done ${last && status !== 'sending' ? 'nudge' : ''}`} title={last} disabled={status === 'sending'} onClick={() => void submit()} testid="checklist-submit">{t('checklist.submit')}</Button>
        </div>
      ) : null}
      {status && status !== 'sending' ? <p class="bad">{status}</p> : null}
    </div>
  );
}
