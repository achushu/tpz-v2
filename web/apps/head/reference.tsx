// The head judge's reference (11.16; reference-charts-design.md section 5):
// the sidebar's content, which shows one thing at a time, the focus — whatever
// the head judge last clicked. A click pins it until something else is
// clicked or it is cleared; nothing shown here changes because a judge marked,
// coded or set an element, and nothing is chosen from it: no row fills a box.
//
// What stands is the server's. A matched code lists the marks the server
// named for it; the marks near a clicked mark are only those within the
// panel's agreement window, for the head judge to compare.
import { useEffect, useRef } from 'preact/hooks';
import { nameOf, t } from '../../shared/i18n';
import { agreementWindow, codeHint, definition, findCode, findDeductionIn, headJudgeTables, nearMarks, rulesetsLoaded, styleGroupOf } from '../../shared/ruleset';
import { CodeCard, CodeChart, ElementCard } from '../../shared/reference';
import { Store, useStore } from '../../shared/store';
import { Button, floorLabel } from '../../shared/ui';
import type { Definition, MarkTimeline, RingView, Routine } from '../../shared/types';

export type Focus =
  | { kind: 'mark'; entry: string; panel: string; mark: string }
  /** A code of the matched readout: the deduction by its place among those that stand. */
  | { kind: 'deduction'; entry: string; panel: string; index: number }
  /** A head judge's badge on a time graph, by its adjustment. */
  | { kind: 'head'; entry: string; panel: string; id: string }
  /** Add deduction, or an adjustment's reason: the one focus that follows what is typed. */
  | { kind: 'typing'; entry: string; from: 'deduct' | 'reason'; text: string }
  /** Declared elements: one for a matrix heading, a combination's for a click above the matrix. */
  | { kind: 'elements'; entry: string; indices: number[] };

export const focus = new Store<Focus | null>(null);
export const setFocus = (f: Focus | null) => focus.set(f);
/** Follows the typing of a box that has the focus, and of no other. */
export function typedInto(entry: string, from: 'deduct' | 'reason', text: string): void {
  const f = focus.get();
  if (f && f.kind === 'typing' && f.entry === entry && f.from === from) focus.set({ ...f, text });
}

const seconds = (ns: number) => {
  const s = ns / 1e9;
  return (s > 0 ? '+' : s < 0 ? '−' : '') + Math.abs(s).toFixed(1) + ' s';
};

/** The marks of a list, each with its position, how far it is from the mark `from`, and its code's name. */
function MarkList(props: { def: Definition; table: string; routine: Routine; tl: MarkTimeline; marks: NonNullable<MarkTimeline['marks']>; from?: string }) {
  const { def, tl } = props;
  const styleGroup = styleGroupOf(def, props.routine.event.style);
  const origin = (tl.marks || []).find((m) => m.id === props.from);
  return (
    <ul class="ref-marks" data-testid="ref-marks">
      {props.marks.map((m) => {
        const entry = m.code ? findCode(def, props.table, m.code) : null;
        return (
          <li key={m.id} data-testid="ref-mark" data-position={tl.panel + m.position} data-code={m.code || ''}>
            <b>{tl.panel}{m.position}</b>
            <span class="muted">{origin && m.id !== props.from ? seconds(m.offset - origin.offset) : ''}</span>
            <span>{m.code ? <b>{m.code}</b> : <i class="muted">{t('ref.mark.uncoded')}</i>} {entry ? nameOf(codeHint(entry, styleGroup)) : ''}</span>
          </li>
        );
      })}
    </ul>
  );
}

/** The head judge's own tables and the event's codes, following what is typed (5.2). */
function Typing(props: { def: Definition; routine: Routine; text: string }) {
  const { def, routine } = props;
  const text = props.text.trim();
  const found = text ? findDeductionIn(def, text) : null;
  const own = headJudgeTables(def);
  const marked = def.panels.filter((p) => p.input === 'timed-marks' && p.codes).map((p) => p.codes!);
  return (
    <div class="ref-typing" data-testid="ref-typing">
      {/* The card of a complete code stays at the top while the charts under it scroll to its row. */}
      {found ? <div class="ref-pinned"><CodeCard def={def} table={found.table} entry={found.entry} style={routine.event.style} /></div> : null}
      {own.concat(marked.filter((id) => own.indexOf(id) < 0)).map((id) => (
        <CodeChart key={routine.entry + id} def={def} table={id} style={routine.event.style} typed={text} flat />
      ))}
    </div>
  );
}

/**
 * What clears the focus besides Clear, for the head judge's screen to call
 * whether the reference is shown or hidden: a focus set while it is hidden is
 * the one it has when it is shown. A focus belongs to its routine, so a new
 * routine on the floor and a reopen of the routine clear it; so does Escape,
 * but not while a dialog is open: that press is the dialog's, to close itself.
 */
export function useFocusRules(current: Routine[]): void {
  const floor = current.map((r) => r.entry + ':' + r.state).join(' ');
  const last = useRef(floor);
  useEffect(() => {
    if (last.current !== floor) setFocus(null);
    last.current = floor;
  }, [floor]);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape' && !document.querySelector('.dialog')) setFocus(null); };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, []);
}

export function Reference(props: { ring: RingView }) {
  useStore(rulesetsLoaded);
  const f = useStore(focus);
  const current = props.ring.current || [];

  const routine = (f && current.find((r) => r.entry === f.entry)) || current[0];
  const def = routine ? definition(routine.event.ruleset) : null;
  if (!routine || !def) return <p class="muted ref-empty">{t('ref.empty')}</p>;
  const shown = f && f.entry === routine.entry ? f : null;
  const tl = shown && (shown.kind === 'mark' || shown.kind === 'deduction' || shown.kind === 'head')
    ? (routine.mark_timelines || []).find((x) => x.panel === shown.panel) : undefined;
  const table = tl ? (def.panels.find((p) => p.id === tl.panel) || { codes: '' }).codes || '' : '';
  const card = (code: string | undefined) => {
    const e = code ? findCode(def, table, code) : null;
    return e ? <CodeCard key={String(e.code)} def={def} table={table} entry={e} style={routine.event.style} /> : null;
  };

  let body = null;
  if (shown && shown.kind === 'mark' && tl) {
    // The marks near it are the other judges': a mark cannot agree with one of its own position.
    const near = nearMarks(tl, shown.mark, agreementWindow(def, tl.panel));
    const mark = (tl.marks || []).find((m) => m.id === shown.mark);
    // The clicked mark's code first, then the other codes the other positions used near it, side by side.
    const codes = [mark && mark.code].concat(near.map((m) => m.code)).filter((c, i, all): c is string => !!c && all.indexOf(c) === i);
    body = mark ? (
      <div data-testid="ref-focus" data-kind="mark">
        {mark.code ? null : <p class="warn" data-testid="ref-uncoded">{t('ref.mark.no-code')}</p>}
        <div class={`ref-cards ${codes.length > 1 ? 'several' : ''}`}>{codes.map((c) => card(c))}</div>
        <h4>{t('ref.marks.near', { s: String(agreementWindow(def, tl.panel) / 1e9) })}</h4>
        {near.length
          ? <MarkList def={def} table={table} routine={routine} tl={tl} marks={near} from={shown.mark} />
          : <p class="muted" data-testid="ref-marks-none">{t('ref.marks.none')}</p>}
      </div>
    ) : null;
  } else if (shown && shown.kind === 'deduction' && tl) {
    const d = (tl.deductions || [])[shown.index];
    const named = d ? (tl.marks || []).filter((m) => (d.marks || []).indexOf(m.id) >= 0) : [];
    body = d ? (
      <div data-testid="ref-focus" data-kind="deduction">
        {card(d.code)}
        <h4>{t('ref.marks.matched')}</h4>
        <MarkList def={def} table={table} routine={routine} tl={tl} marks={named} from={named.length ? named[0].id : undefined} />
      </div>
    ) : null;
  } else if (shown && shown.kind === 'head' && tl) {
    const d = (tl.head_judge || []).find((x) => x.id === shown.id);
    const found = d ? findDeductionIn(def, d.code) : null;
    body = found ? <div data-testid="ref-focus" data-kind="head"><CodeCard def={def} table={found.table} entry={found.entry} style={routine.event.style} /></div> : null;
  } else if (shown && shown.kind === 'elements') {
    const elements = routine.declaration || [];
    const picked = shown.indices.map((i) => elements.find((e) => e.index === i)).filter((e) => !!e);
    body = picked.length ? (
      <div data-testid="ref-focus" data-kind="elements">
        {picked.map((e) => <ElementCard key={e!.index} element={e!} />)}
      </div>
    ) : null;
  } else if (shown && shown.kind === 'typing') {
    body = <div data-testid="ref-focus" data-kind="typing"><Typing def={def} routine={routine} text={shown.text} /></div>;
  }

  return (
    <div class="ref-head-judge" data-testid="reference">
      <div class="ref-head">
        <b data-testid="ref-routine">{current.length > 1 && routine.floor ? floorLabel(routine.floor) : ''}</b>
        {body ? <Button class="small" onClick={() => setFocus(null)} testid="ref-clear">{t('ref.clear')}</Button> : null}
      </div>
      <div class="ref-scroll">
        {body || (
          // No focus yet, or one cleared, or one whose mark or deduction is gone: the head judge's
          // own tables and the event's chart, as an empty Add deduction shows them.
          <div data-testid="ref-focus" data-kind="none">
            <p class="muted ref-empty" data-testid="ref-empty">{t('ref.empty')}</p>
            <Typing def={def} routine={routine} text="" />
          </div>
        )}
      </div>
    </div>
  );
}
