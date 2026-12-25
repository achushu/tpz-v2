// Declared difficulty confirmation (task 31; 9.1–9.4): elements and
// connections in performance order, grouped by section, with code and name;
// each set confirmed or failed, changeable until submitted, and submitted
// only when every one is set (9.3, D6), but for a connection failed with its
// technique; no valid declaration says so. Until it is submitted the count stands above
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
// mark it is queued through a network gap. Each counts at once (9.2): Submit
// says that the judge has no more to change, and locks the sheet (9.3).
// Once submitted, the judge can ask the head judge to reopen it (7.11), and
// one that was reopened says so until it is submitted again (7.14).
//
// A connection beside a technique the judge has failed is failed with it
// (9.2, D3: the IWUF rules confirm no connection before or after a technique
// that was not successfully executed). The server names the techniques each
// element fails with; here the connection shows as failed and says with which
// technique. The judge may still set it: that mark is outlined beside the
// failure, counts for nothing while the technique stays failed, and stands if
// the technique is set otherwise. Nothing else follows from a failure: a
// failed connection leaves the technique after it to be judged on its own.
//
// Above the sheet is the next technique (9.6, task 111;
// next-technique-card-design.md): a card with the first element the judge has
// not marked, its two buttons and a second Submit beside them, so that a
// routine is judged without leaving that place. It is worked out from the
// marks and kept nowhere. It asks for a connection failed with its technique
// too, only sets marks and never takes one off, and touching the previous
// element beside it brings that one back.
import { useEffect, useRef, useState } from 'preact/hooks';
import { nameOf, t } from '../../shared/i18n';
import { sync } from '../../shared/device';
import { shortOver } from '../../shared/ruleset';
import { Button } from '../../shared/ui';
import type { Element, Outcome, Panel, Routine } from '../../shared/types';
import { rejection } from '../../sync/sync';
import { AskReopen } from './ask';
import { useLastToSubmit } from './last';
import { afterCloseMs, debounceMs } from './marks';

const isConnection = (e: Element) => e.class === 'connection';
/** Whether the element at a place in its combination is a connection between two techniques. */
const joinsAt = (combo: Element[], i: number) => isConnection(combo[i]) && i + 1 < combo.length && !isConnection(combo[i + 1]);

/**
 * What each element adds to its combination as it was declared ("353B", "+", "323B", "+6"): a connection's
 * code repeats the technique before it, and one between two techniques the technique after it as well. A
 * connection standing alone ("445A+9") is the whole combination.
 */
function comboParts(combo: Element[]): string[] {
  return combo.map((e, i) => (!isConnection(e) || i === 0 ? e.code : joinsAt(combo, i) ? '+' : e.code.slice(e.code.lastIndexOf('+'))));
}

/** An element as it is named: a connection by what it adds, one between two techniques with its step limit; a technique by its short name where the table has one (9.1). */
function elementName(combo: Element[], i: number): { joins: boolean; name: string; steps: string } {
  const e = combo[i], joins = joinsAt(combo, i), short = nameOf(e.short);
  if (joins) return { joins, name: t('checklist.connection'), steps: short };
  return { joins, name: isConnection(e) ? short || nameOf(e.names, t('checklist.connection')) : nameOf(shortOver(e.names, e.short), t('checklist.technique')), steps: '' };
}

/** The combination as declared, with the part of one of its elements set out. */
function ComboTitle(props: { combo: Element[]; at: number }) {
  const parts = comboParts(props.combo);
  return (
    <div class={`next-combo ${parts.join('').length > 15 ? 'long' : ''}`} data-testid="next-combo">
      {parts.map((part, i) => (i === props.at ? <span class="now" key={i}>{part}</span> : part))}
    </div>
  );
}

export function ChecklistView(props: { routine: Routine; panel: Panel; position: string }) {
  const { routine } = props;
  const own = ((routine.inputs && routine.inputs.Checklists) || [])[0];
  const elements = routine.declaration || [];
  // The checklist as the server holds it for this position: in progress, a
  // reopened one with the marks as the judge left them, or untouched.
  const draft = ((routine.inputs && routine.inputs.ChecklistDrafts) || [])[0];
  const held: Outcome[] = draft ? draft.outcomes : [];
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
  // The element gone back to, by the previous one's card (9.6); null for the first not marked.
  const [at, setAt] = useState<number | null>(null);
  const lastPress = useRef(-Infinity);
  const identity = `${routine.entry}|${own ? own.id : ''}|${own && own.reopened ? 'reopened' : ''}`;
  useEffect(() => {
    if (shownFor.current !== identity) { shownFor.current = identity; setStatus(''); } else if (sending.current > 0) return;
    setOutcomes(held.slice());
  }, [identity, held.join(',')]);
  // A corrected declaration is another sheet, which the card begins anew (9.5).
  useEffect(() => setAt(null), [elements.map((e) => `${e.section}.${e.combination}.${e.code}`).join()]);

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
  const mark = (i: number, value: Outcome) => {
    if (!editable) return;
    setAt(null);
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
  // In the sheet a second touch of the same button takes the outcome off again.
  const set = (i: number, o: Outcome) => mark(i, (outcomes[i] || '') === o ? '' : o);
  // On the card the second press of a double tap, which would be another element's, is ignored.
  const once = (act: () => void) => {
    const now = performance.now();
    if (now - lastPress.current < debounceMs) return;
    lastPress.current = now;
    act();
  };
  const submit = async () => {
    setAt(null);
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
  let confirmed = 0, failed = 0;
  elements.forEach((e) => { const o = outcomeOf(e); if (o === 'confirmed') confirmed++; else if (o !== '') failed++; });
  const summary = t('checklist.summary', { confirmed, failed });
  // The same words with the number failed set out, when there is one: a wrong Failed is what costs the athlete.
  const failedWords = t('checklist.summary.failed', { failed });
  const cut = failed > 0 ? summary.indexOf(failedWords) : -1;
  const counts = () => (cut < 0 ? summary : [summary.slice(0, cut), <strong>{failedWords}</strong>, summary.slice(cut + failedWords.length)]);
  const reopened = () => t(routine.reopened_panel ? 'marks.done.reopened.panel' : 'marks.done.reopened');
  // The two Submits (9.3, 9.6) are one control in two places.
  const submitButton = (testid: string) => (
    <Button kind="primary" class={`done ${last && status !== 'sending' ? 'nudge' : ''}`} title={last} disabled={status === 'sending' || !elements.every((e) => outcomeOf(e) !== '')}
      onClick={() => void submit()} testid={testid}>{t('checklist.submit')}</Button>
  );
  const refused = status !== 'sending' ? status : '';

  // ---- the next technique (9.6) ----
  const unmarked = elements.findIndex((_, i) => !outcomes[i]);
  const current = !editable ? -1 : at !== null ? at : unmarked;
  const beside = (i: number, back: boolean) => {
    const e = elements[i];
    if (!e || !editable) return null;
    const combo = sections.get(e.section)!.get(e.combination)!;
    const place = combo.indexOf(e);
    const own = outcomes[i] || '';
    const body = [
      <span class="next-where">{t(back ? 'checklist.previous' : 'checklist.next')}</span>,
      <ComboTitle combo={combo} at={place} />,
      <span class="next-name">{elementName(combo, place).name}</span>,
      own ? <span class={`next-mark ${own === 'confirmed' ? 'confirmed' : 'failed'}`}>{own === 'confirmed' ? '✓ ' : '✗ '}{t(own === 'confirmed' ? 'checklist.confirmed' : 'checklist.failed')}</span> : null,
    ];
    return back
      ? <button type="button" class="next-beside previous" title={t('checklist.back')} onClick={() => once(() => setAt(i))} data-testid="next-previous">{body}</button>
      : <div class="next-beside following" data-testid="next-following">{body}</div>;
  };
  const card = () => {
    const e = elements[current];
    if (!e) {
      return (
        <div class="next-card all" data-testid="next-card">
          <div class="next-combo" data-testid="next-state">{t(locked ? 'checklist.submitted' : 'checklist.complete')}</div>
          <p class="muted checklist-summary">{counts()}</p>
          {refused ? <p class="bad">{refused}</p> : own && own.reopened && status !== 'sending' ? <p class="warn" data-testid="next-reopened">{reopened()}</p> : null}
        </div>
      );
    }
    const combo = sections.get(e.section)!.get(e.combination)!;
    const { name, steps } = elementName(combo, combo.indexOf(e));
    const cause = failedWith(e);
    const mine = outcomes[current] || '';
    return (
      <div class="next-card" data-testid="next-card" data-element={current}>
        <div class="next-where"><span>{t('checklist.section', { n: e.section + 1 })}</span><span data-testid="next-count">{current + 1} / {elements.length}</span></div>
        <ComboTitle combo={combo} at={combo.indexOf(e)} />
        <div class="next-name" data-testid="next-name">{name}{steps ? <small> {steps}</small> : null}</div>
        <div class="next-note" data-testid="next-note">{refused || (cause ? t('checklist.forced', { code: cause.code }) : '')}</div>
        <div class="outcomes">
          <button type="button" class={`confirmed ${mine === 'confirmed' ? 'on' : ''}`} onClick={() => once(() => mark(current, 'confirmed'))} data-testid="next-confirm">{t('checklist.confirmed')}</button>
          <button type="button" class={`failed ${mine === 'failed' || mine === 'mismatch' ? 'on' : ''}`} onClick={() => once(() => mark(current, 'failed'))} data-testid="next-fail">{t('checklist.failed')}</button>
        </div>
      </div>
    );
  };

  return (
    <div class="checklist" data-testid="checklist" data-locked={locked ? 'true' : 'false'}>
      {locked || editable ? (
        <div class="checklist-next">
          {beside(current < 0 ? elements.length - 1 : current - 1, true)}
          {card()}
          {current < 0 ? null : beside(current + 1, false)}
          <div class="next-submit">{locked ? <AskReopen routine={routine} position={props.position} prefix="next-" settleMs={afterCloseMs} /> : submitButton('next-submit')}</div>
        </div>
      ) : null}
      {Array.from(sections.keys()).sort((a, b) => a - b).map((sec) => (
        <div class="section" key={sec}>
          <h3>{t('checklist.section', { n: sec + 1 })}</h3>
          {Array.from(sections.get(sec)!.values()).map((combo, ci) => (
            <div class="combination" key={ci}>
              <h4 data-testid="combination-code">{comboParts(combo).join('')}</h4>
              {combo.map((e, i) => {
                const o = outcomeOf(e);
                const cause = failedWith(e);
                const { joins, name, steps } = elementName(combo, i);
                // The judge's own mark under a failure that came with a technique; a submitted sheet shows what was submitted.
                const mine = cause && editable ? outcomes[e.index] || '' : '';
                const ownLabel = (on: boolean, outcome: string) => (on ? t('checklist.own', { outcome: t(outcome) }) : undefined);
                return (
                  <div class={`element ${e.class} ${cause ? 'forced' : ''} ${current === e.index ? 'now' : ''}`} key={e.index} data-testid={'element-' + e.index} data-outcome={o} data-forced={cause ? 'true' : 'false'}>
                    <div class="code" data-testid="element-title">{joins ? name : e.code}</div>
                    {joins ? null : <div class="val" data-testid="element-name">{name}</div>}
                    {steps ? <small class="val" data-testid="element-steps">{steps}</small> : null}
                    <div class="outcomes">
                      <button type="button" class={`confirmed ${o === 'confirmed' ? 'on' : ''} ${mine === 'confirmed' ? 'own' : ''}`} disabled={!editable}
                        title={ownLabel(mine === 'confirmed', 'checklist.confirmed')} aria-label={ownLabel(mine === 'confirmed', 'checklist.confirmed')} onClick={() => set(e.index, 'confirmed')} data-testid="confirm">{t('checklist.confirmed')}</button>
                      <button type="button" class={`failed ${o === 'failed' || o === 'mismatch' ? 'on' : ''} ${mine === 'failed' ? 'own' : ''}`} disabled={!editable}
                        title={ownLabel(mine === 'failed', 'checklist.failed')} aria-label={ownLabel(mine === 'failed', 'checklist.failed')} onClick={() => set(e.index, 'failed')} data-testid="fail">{t('checklist.failed')}</button>
                    </div>
                    {/* The line is there without a failure too, so that no element changes size with one. */}
                    <small class="forced-note" data-testid={cause ? 'element-forced' : undefined}>{cause ? t('checklist.forced', { code: cause.code }) : ''}</small>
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
          <p class="muted checklist-summary" data-testid="checklist-summary">{counts()}</p>
          {own && own.reopened && status !== 'sending' ? <p class="warn" data-testid="checklist-reopened">{reopened()}</p> : null}
          {submitButton('checklist-submit')}
        </div>
      ) : null}
      {refused ? <p class="bad">{refused}</p> : null}
    </div>
  );
}
