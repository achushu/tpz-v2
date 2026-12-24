// One current routine on the head judge's screen (33.2, 33.3): three panels
// in a row — the timer, the calculated result with its components, and
// Publish (Reopen once published) above the result's explanation (11.12) — then inputs by panel
// position with the seats not yet submitted, a score panel's positions as
// panels of their own in a row (seat and connection, score or Waiting, the
// position's button) under a heading that carries the spread of its scores
// (11.1), a timed-marks panel's
// positions as the lines of its time graph (11.14), score entry on a position's
// behalf, the own score, adjustments (an amount and a reason, or a deduction
// code typed as the reason) with their form closed until asked for, a
// deduction by its code above a timed-marks panel's time graph (11.3), a time
// deduction in a dialog opened from under the timer and then a badge in the
// button's place, which removes it (6.7), reopening a
// seat or a panel — a timed-marks position's Done included (8.8) — swapping a
// pair's floor positions and unpairing, and the publish buttons. A position's one button is Enter on behalf until it has a
// score, then Reopen, then Enter on behalf again (11.9). The competitor's
// name is in the header with the routine's state beside it; the card names
// its competitor only in a pair (20.3, 11.13). A pair is formed from the run of show, not here.
// A checklist panel's positions are the rows of its matrix of confirmed and
// failed elements (11.15), which stands in for the panel's rows as the time
// graph does; the declared difficulty stands above the matrix, shown and not
// edited here: correcting it is the organizer's.
import { useEffect, useRef, useState } from 'preact/hooks';
import { nameOf, t } from '../../shared/i18n';
import { sync } from '../../shared/device';
import { agreementWindow, codeFor, codeHint, codeName, definition, findDeduction, rulesetsLoaded, styleGroupOf } from '../../shared/ruleset';
import { useStore } from '../../shared/store';
import { formatDuration } from '../../shared/time';
import { TimerPanel } from '../../shared/timer';
import { Button, Confirm, Field, Keypad, Modal, floorClass, floorLabel, formatScore, inRange, seatLabel } from '../../shared/ui';
import type { Adjustment, Panel, RingView, Routine, Score, ViewSeat } from '../../shared/types';
import { ChecklistMatrix } from './checkmatrix';
import { askedClass, ReopenButton, SeatDot, SeatWho, seatWho } from './seat';
import { MarkGraph } from '../../shared/markgraph';
import type { PublishRequest } from './publish';
import { useTypedForm } from './typed';
import { rejection } from '../../sync/sync';
import { cardMark, focus, openCard, setFocus, setOpenCard, typedInto } from './reference';
import { MarkCard } from './markcard';

/**
 * How the result is made up (10.7), in a dialog over the page. It shows the
 * view's explanation as it stands, so an input arriving while it is open
 * changes it. Close, Escape or a tap outside the dialog closes it.
 */
function ExplainDialog(props: { routine: Routine; lines: string[]; onClose: () => void }) {
  return (
    <Modal onClose={props.onClose} testid="explain-dialog">
      <h2>{t('head.explain')}</h2>
      <p class="muted">{props.routine.competitor.name} · {props.routine.event.name}</p>
      <pre class="explain" data-testid="explanation">{props.lines.join('\n')}</pre>
      <div class="actions">
        <Button kind="primary" onClick={props.onClose} testid="explain-close">{t('head.close')}</Button>
      </div>
    </Modal>
  );
}

export function RoutineCard(props: { ring: RingView; routine: Routine; refShown: boolean; onPublish: (r: PublishRequest) => void }) {
  const { ring, routine } = props;
  const s = sync();
  useStore(rulesetsLoaded);
  // What the reference shows (11.16): a click on a mark, a matched code or a badge of a time graph sets it.
  const focused = useStore(focus);
  // The mark whose card is open on a time graph (11.14).
  const open = useStore(openCard);
  const carded = open && open.entry === routine.entry ? cardMark(routine, open) : undefined;
  // A click on a mark opens its card and shows it in the reference; on the mark whose card is open
  // it closes the card alone.
  const clickMark = (panel: string, mark: string) => {
    if (carded && carded.id === mark) { setOpenCard(null); return; }
    const tl = (routine.mark_timelines || []).find((x) => x.panel === panel);
    const at = ((tl && tl.marks) || []).find((m) => m.id === mark);
    setOpenCard({ entry: routine.entry, panel, mark, code: (at && at.code) || '' });
    setFocus({ kind: 'mark', entry: routine.entry, panel, mark });
  };
  const def = definition(routine.event.ruleset);
  const panels = ring.panels || [];
  const inputs = routine.inputs;
  const [explain, setExplain] = useState(false);
  const [behalf, setBehalf] = useState<{ panel: Panel; position: string } | null>(null);
  const [own, setOwn] = useState(false);
  const [reopen, setReopen] = useState(false);
  const [timeDeduction, setTimeDeduction] = useState(false);
  const [reason, setReason] = useState('');
  const [error, setError] = useState('');
  const published = routine.state === 'published';
  const timeDeductions = routine.time_deductions || [];
  const partner = ring.pair && ring.current ? ring.current.find((c) => c.entry !== routine.entry) : undefined;

  // A timed-marks panel's positions are the lines of its time graph (11.14), not rows of the table:
  // each line is headed by what the row said — the seat, its connection (11.10) and Done (11.2) —
  // and, once the position has given Done, by its Reopen (8.8).
  const timelines = routine.mark_timelines || [];
  // The tooltip of a head judge's deduction on a time graph (11.14): its code, its value and the
  // deduction's short name from the ruleset, in the screen's language; the name the server wrote
  // into the adjustment's reason stands in where the definition is not at hand.
  const describeDeduction = (d: { id: string; code: string; value: string }): string => {
    const def = definition(routine.event.ruleset);
    const e = def ? findDeduction(def, d.code) : null;
    const names = e && def ? codeName(e, styleGroupOf(def, routine.event.style)) : {};
    const adj = ((routine.inputs && routine.inputs.Adjustments) || []).find((a: Adjustment) => a.id === d.id);
    const written = adj && adj.reason.indexOf(d.code + ' ') === 0 ? adj.reason.slice(d.code.length + 1) : '';
    return t('head.marks.head-judge.tip', { code: d.code, value: d.value, name: nameOf(names) || written });
  };
  // A checklist panel with a declaration to confirm is a matrix (11.15), its positions the rows.
  const declared = !!(routine.declaration && routine.declaration.length);
  const matrices = declared ? panels.filter((p) => p.input === 'checklist') : [];
  const seatsOf = (p: Panel) => (ring.seats || []).filter((x) => x.kind === 'judge' && x.position && x.position.replace(/\d+$/, '') === p.id).sort((a, b) => posNum(a) - posNum(b));
  const markLane = (panel: string, position: string) => {
    const seat = (ring.seats || []).find((x) => x.kind === 'judge' && x.position === panel + position);
    if (!seat) return null;
    const done = (inputs && inputs.Dones || []).some((x) => x.panel === panel && x.position === position);
    return (
      <span class={`mg-seat${askedClass(routine, seat.position!)}`} data-testid={'input-' + seat.position} data-submitted={done ? 'true' : 'false'}>
        <SeatWho seat={seat} class="mg-who">
          {done ? <span class="ok" data-testid="marks-done">{t('marks.done.given')}</span> : <span class="waiting" data-testid="waiting">{t('head.waiting.short')}</span>}
        </SeatWho>
        {!published && done
          ? <ReopenButton routine={routine} position={seat.position!} onClick={() => void run('panel.reopen', { entry: routine.entry, panel, position })} /> : null}
      </span>
    );
  };

  const run = async (kind: string, payload: Record<string, unknown>, target = routine.entry) => {
    setError('');
    const a = await s.command(kind, target, payload);
    if (!a.accepted) setError(rejection(a));
    return a;
  };

  // Reopen panel stands beside the panel's heading. For a timed-marks panel it withdraws every
  // position's Done (8.8); the marks stay as they are (8.3).
  const reopenPanel = (p: Panel) => published ? null
    : <Button key={'r' + p.id} class="small" onClick={() => void run('panel.reopen', { entry: routine.entry, panel: p.id })} testid={'reopen-panel-' + p.id}>{t('head.reopen.panel', { panel: p.id })}</Button>;
  const tabled = panels.filter((p) => p.input !== 'score' && !timelines.some((tl) => tl.panel === p.id) && matrices.indexOf(p) < 0);

  // The components under the result (11.12). A panel with nothing to value yet reads 0 among them
  // while the result reads "--" (10.8); where the ruleset has one panel, its score is the result
  // and nothing stands for it until it has one.
  const missing = panels.length > 1 ? routine.missing || [] : [];
  const components: Record<string, string> = { ...(routine.components || {}) };
  missing.forEach((id) => { if (components[id] === undefined) components[id] = '0'; });

  return (
    <div class={`card routine ${floorClass(routine)}`} data-testid={'hj-routine-' + routine.entry} data-state={routine.state}>
      {ring.pair ? (
        <div class="who" data-testid="who">
          {routine.floor ? <span class="floor-tag">{floorLabel(routine.floor)}</span> : null}
          <span class="name">{routine.competitor.name}</span>
          {routine.competitor.bib ? <span class="muted">#{routine.competitor.bib}</span> : null}
          <span class="muted">{routine.event.name}</span>
        </div>
      ) : null}
      {error ? <p class="error" data-testid="routine-error">{error}</p> : null}

      <div class="score-row">
        <div class="score-panel timer-panel">
          {/* The limits stand beside the panel's title; the time deduction (6.7) is asked for under
              the timer's under or over and entered in a dialog. */}
          <div class="panel-head">
            <h3 data-testid="timer-title">{t('timer.title')}</h3>
            {ring.time_limits && ring.time_limits.length ? <span class="muted" data-testid="limits">{t('timer.limits', { limits: ring.time_limits.join('; ') })}</span> : null}
          </div>
          <TimerPanel routines={[routine]} sync={s} limits={ring.time_limits} compact pair={(ring.current || []).length > 1 && (ring.current || []).every((x) => !(x.timer && x.timer.start) && x.state !== 'published')}>
            {/* Once a time deduction is added it stands here as a badge, in the button's place; its x
                removes it, and the button is back (6.7). */}
            {timeDeductions.map((d) => (
              <span key={d.id} class="mg-badge" data-testid="time-deduction-badge" data-which={d.which}>
                <span>{t('head.time.badge.' + d.which, { value: d.value, s: d.seconds })}</span>
                {!published ? (
                  <button type="button" class="mg-badge-x" aria-label={t('head.time.remove')} title={t('head.time.remove')}
                    onClick={() => void run('adjustment.remove', { entry: routine.entry, adjustment: d.id })} data-testid="time-deduction-remove">×</button>
                ) : null}
              </span>
            ))}
            {!published && !timeDeductions.length ? <Button class="small" onClick={() => setTimeDeduction(true)} testid="time-open">{t('head.time.open')}</Button> : null}
          </TimerPanel>
        </div>
        <div class="score-panel score-side">
          <h3 data-testid="result-title">{t('head.result')}</h3>
          <div class="score-body">
            <div class="result-box" data-testid="result">
              {routine.result ? routine.result : <span class="muted">{t('head.no-result')}</span>}
            </div>
            <div class="components" data-testid="components">{Object.keys(components).sort().map((k) => <span key={k} data-missing={missing.indexOf(k) >= 0 ? 'true' : undefined}>{k}: {components[k]}</span>)}</div>
          </div>
        </div>
        <div class="score-panel explain-side">
          {/* Publish is here too, beside the result it publishes; the same confirmation opens (11.5).
              Once published, Reopen (12.1) takes its place. */}
          {!published
            ? <Button kind="primary" class="publish" onClick={() => props.onPublish({ entry: routine.entry })} testid="publish-top">{t('head.publish')}</Button>
            : <Button kind="danger" class="publish" onClick={() => setReopen(true)} testid="reopen-top">{t('head.reopen')}</Button>}
          <Button disabled={!(routine.explanation && routine.explanation.length)} onClick={() => setExplain(true)} testid="explain">{t('head.explain')}</Button>
        </div>
      </div>
      {routine.published ? <p class="ok" data-testid="published-value">{t('head.published.result', { value: routine.published.value })}</p> : null}
      {routine.no_declaration ? <p class="warn" data-testid="hj-no-declaration">{t('head.declaration.none', { reason: routine.no_declaration })}</p> : null}

      <div class="inputs">
        {/* The panels in the ring's order, each drawn as its input calls for. */}
        {panels.map((p) => {
          const tl = timelines.find((x) => x.panel === p.id);
          const shown = focused && focused.entry === routine.entry && (focused.kind === 'mark' || focused.kind === 'deduction' || focused.kind === 'head') && focused.panel === p.id ? focused : null;
          if (tl) return (
            <MarkGraph key={p.id} timeline={tl} lane={(position) => markLane(p.id, position)} action={reopenPanel(p)} describe={describeDeduction}
              onFocus={(w) => w.mark !== undefined ? clickMark(p.id, w.mark)
                : setFocus(w.deduction !== undefined ? { kind: 'deduction', entry: routine.entry, panel: p.id, index: w.deduction }
                  : { kind: 'head', entry: routine.entry, panel: p.id, id: w.head! })}
              focused={{
                // A mark has its halo while its card is open or a shown reference is on it.
                mark: carded && open!.panel === p.id ? carded.id : props.refShown && shown && shown.kind === 'mark' ? shown.mark : undefined,
                deduction: shown && shown.kind === 'deduction' ? shown.index : undefined, head: shown && shown.kind === 'head' ? shown.id : undefined }}
              card={def && carded && open!.panel === p.id
                ? { mark: carded.id, window: agreementWindow(def, p.id), content: <MarkCard key={carded.id} def={def} routine={routine} tl={tl} mark={carded} /> } : undefined}
              onRemove={published ? undefined : (id) => void sync().command('adjustment.remove', routine.entry, { entry: routine.entry, adjustment: id })}>
              {!published ? <AddDeduction routine={routine} /> : null}
            </MarkGraph>
          );
          if (matrices.indexOf(p) >= 0) return <ChecklistMatrix key={p.id} panel={p} seats={seatsOf(p)} routine={routine} reopenPanel={reopenPanel(p)}
            onReopen={(position) => void run('panel.reopen', { entry: routine.entry, panel: p.id, position })} />;
          if (p.input !== 'score') return null;
          const seats = seatsOf(p);
          // The own score follows the positions' rule: one current score, changed only after a reopen (7.4, 7.5).
          const head = p.head_judge ? (inputs && inputs.Scores || []).find((sc) => sc.panel === p.id && sc.position === 'head') : undefined;
          return (
            <div class="score-seats" key={p.id}>
              {/* The spread of the panel's scores (11.1) stands in its heading, before Reopen panel. */}
              <div class="panel-head"><h3>{t('head.matrix', { panel: p.id })}</h3><Spread panel={p} routine={routine} />{reopenPanel(p)}</div>
              <div class="seat-panels" data-testid={'seat-panels-' + p.id}>
                {p.head_judge ? (
                  // The head judge's own score (11.11), a panel like a position's and the first of the row.
                  <div class={`seat-panel${head ? ' submitted' : ''}`} data-testid="head-row">
                    <div class="sp-head"><span class="sp-seat"><b>{p.id}</b> {seatLabel({ kind: 'head' })}</span></div>
                    <div class="sp-score">
                      {head ? <span class="sp-value">{formatScore(head.value, p.range)}</span> : <span class="muted">—</span>}
                      {head && head.reopened ? <small class="muted">{t('head.reopened')}</small> : null}
                    </div>
                    <div class="sp-action">
                      {published ? null : head && !head.reopened
                        ? <Button class="small" onClick={() => void run('panel.reopen', { entry: routine.entry, panel: p.id, position: 'head' })} testid="reopen-head">{t('head.reopen')}</Button>
                        : <Button class="small" onClick={() => setOwn(true)} testid="own-score">{t('head.own.add')}</Button>}
                    </div>
                  </div>
                ) : null}
                {seats.map((x) => (
                  <ScoreSeat key={x.id} panel={p} seat={x} routine={routine} onBehalf={() => setBehalf({ panel: p, position: x.position!.slice(p.id.length) })}
                    onReopen={() => void run('panel.reopen', { entry: routine.entry, panel: p.id, position: x.position!.slice(p.id.length) })} />
                ))}
              </div>
            </div>
          );
        })}
        {/* A panel drawn as none of those: its positions are rows of a table, its Reopen panel below them. */}
        {tabled.length ? (
          <table>
            <tbody>
              {tabled.map((p) => seatsOf(p).map((x) => (
                <InputRow key={x.id} panel={p} seat={x} routine={routine} def={def}
                  onReopen={() => void run('panel.reopen', { entry: routine.entry, panel: p.id, position: x.position!.slice(p.id.length) })} />
              )))}
            </tbody>
          </table>
        ) : null}
        {!published && tabled.length ? <div class="hj-actions">{tabled.map(reopenPanel)}</div> : null}
      </div>

      {!published ? <Adjustments ring={ring} routine={routine} /> : null}

      {ring.pair && ring.cursor.entry === routine.entry ? (
        <div class="hj-actions">
          <Button onClick={() => void run('pair.positions', { ring: ring.ring.id, pair: ring.pair!.id }, ring.ring.id)} testid="pair-swap">{t('head.pair.swap')}</Button>
          <Button onClick={() => void run('pair.unpair', { ring: ring.ring.id, pair: ring.pair!.id, keep: routine.entry }, ring.ring.id)} testid="unpair">{t('head.pair.unpair', { name: routine.competitor.name })}</Button>
        </div>
      ) : null}

      <div class="hj-actions">
        {!published ? <Button kind="primary" class="publish" onClick={() => props.onPublish({ entry: routine.entry })} testid="publish">{t('head.publish')}</Button> : null}
        {!published && partner && partner.state !== 'published' ? <Button kind="primary" class="publish" onClick={() => props.onPublish({ entry: routine.entry, both: partner.entry })} testid="publish-both">{t('head.publish.both')}</Button> : null}
        {published ? <Button kind="danger" onClick={() => setReopen(true)} testid="reopen">{t('head.reopen')}</Button> : null}
      </div>

      {behalf ? (
        <BehalfDialog panel={behalf.panel} position={behalf.position} routine={routine} onClose={() => setBehalf(null)} />
      ) : null}
      {own ? (
        <BehalfDialog panel={panels.find((p) => p.head_judge)!} position="head" routine={routine} onClose={() => setOwn(false)} />
      ) : null}
      {timeDeduction && !published ? <TimeDeductionDialog routine={routine} onClose={() => setTimeDeduction(false)} /> : null}
      {explain && routine.explanation && routine.explanation.length ? (
        <ExplainDialog routine={routine} lines={routine.explanation} onClose={() => setExplain(false)} />
      ) : null}
      {reopen ? (
        <Confirm title={t('head.reopen.title')} text={t('head.reopen.text')} yes={t('head.reopen')} danger testid="reopen-confirm"
          onYes={() => { if (!reason.trim()) return; setReopen(false); void run('reopen', { entry: routine.entry, reason: reason.trim() }); }} onNo={() => setReopen(false)}>
          <Field label={t('head.reopen.reason')}><input type="text" value={reason} onInput={(e) => setReason(e.currentTarget.value)} data-testid="reopen-reason" /></Field>
        </Confirm>
      ) : null}
    </div>
  );
}

function posNum(x: ViewSeat): number { return Number((x.position || '').replace(/^\D+/, '')) || 0; }

/**
 * One position of a score panel as a panel of its own: the seat and its
 * connection (11.10) at the top, the submitted score or Waiting in the
 * middle, and the position's one button at the bottom — Enter on behalf
 * until it has a score, then Reopen, then Enter on behalf again (11.9).
 */
function ScoreSeat(props: { panel: Panel; seat: ViewSeat; routine: Routine; onBehalf: () => void; onReopen: () => void }) {
  const { panel, seat, routine } = props;
  const pos = seat.position!.slice(panel.id.length);
  const published = routine.state === 'published';
  const sc = (routine.inputs && routine.inputs.Scores || []).find((x) => x.panel === panel.id && x.position === pos);
  // Reopened: the position's current score is open for another (7.5).
  const locked = !!sc && !sc.reopened;
  return (
    <div class={`seat-panel${sc ? ' submitted' : ''}${askedClass(routine, seat.position!)}`} data-testid={'input-' + seat.position} data-submitted={sc ? 'true' : 'false'}>
      <div class="sp-head">
        <span class="sp-seat"><b>{seat.position}</b> <SeatDot seat={seat} /> {seat.judge_name || seatLabel(seat)}</span>
      </div>
      <div class="sp-score">
        {sc ? <span class="sp-value" data-testid="score-value">{formatScore(sc.value, panel.range)}</span> : <span class="waiting" data-testid="waiting">{t('head.waiting.short')}</span>}
        {/* Entered on the position's behalf, and by whom (11.9): a seat that does so is the head judge's. */}
        {sc && sc.on_behalf ? <small class="behalf" data-testid="behalf-mark">{t(sc.on_behalf.indexOf('seat') === 0 ? 'head.on-behalf.head' : 'head.on-behalf.organizer')}</small> : null}
        {sc && sc.reopened ? <small class="muted">{t('head.reopened')}</small> : null}
      </div>
      <div class="sp-action">
        {published ? null : locked
          ? <ReopenButton routine={routine} position={seat.position!} onClick={props.onReopen} />
          : <Button class="small" onClick={props.onBehalf} testid={'behalf-' + seat.position}>{t('head.on-behalf')}</Button>}
      </div>
    </div>
  );
}

/** A position of a panel that is neither a score panel, a time graph nor a matrix: a row of the table. */
function InputRow(props: { panel: Panel; seat: ViewSeat; routine: Routine; def: ReturnType<typeof definition>; onReopen: () => void }) {
  const { panel, seat, routine } = props;
  const pos = seat.position!.slice(panel.id.length);
  const inputs = routine.inputs;
  const published = routine.state === 'published';
  let cell: preact.ComponentChildren;
  let submitted = false;
  // Reopened: the position's current input is open for another (7.5).
  let reopened = false;
  if (panel.input === 'timed-marks') {
    const marks = (inputs && inputs.Marks || []).filter((x) => x.panel === panel.id && x.position === pos);
    const done = (inputs && inputs.Dones || []).some((x) => x.panel === panel.id && x.position === pos);
    submitted = done;
    const uncoded = marks.filter((m) => !m.code).length;
    cell = <span data-testid="marks-summary">{t('head.marks', { n: marks.length, codes: marks.map((m) => m.code || '?').join(' ') })}{uncoded ? ' · ' + t('head.marks.uncoded', { n: uncoded }) : ''}{done ? ' · ' + t('marks.done.given') : ''}</span>;
  } else {
    const cl = (inputs && inputs.Checklists || []).find((x) => x.panel === panel.id && x.position === pos);
    submitted = !!cl;
    reopened = !!cl && !!cl.reopened;
    if (cl) {
      const confirmed = cl.outcomes.filter((o) => o === 'confirmed' || o === '').length;
      cell = <span data-testid="checklist-summary">{t('head.checklist', { confirmed, failed: cl.outcomes.length - confirmed })}{cl.reopened ? ' · ' + t('head.reopened') : ''}</span>;
    }
  }
  // One button a position: Reopen while it holds a submitted input (for timed marks, Done: 8.8).
  const locked = submitted && !reopened;
  return (
    <tr class={askedClass(routine, seat.position!).trim() || undefined} data-testid={'input-' + seat.position} data-submitted={submitted ? 'true' : 'false'}>
      <td><SeatDot seat={seat} /> {seat.position} <small>{seatWho(seat)}</small></td>
      <td>{submitted ? cell : <span class="waiting" data-testid="waiting">{t('head.waiting.short')}</span>}</td>
      <td>
        {!published && locked
          ? <ReopenButton routine={routine} position={seat.position!} onClick={props.onReopen} /> : null}
      </td>
    </tr>
  );
}

function Spread(props: { panel: Panel; routine: Routine }) {
  if (props.panel.input !== 'score') return null;
  const scores = ((props.routine.inputs && props.routine.inputs.Scores) || []).filter((x: Score) => x.panel === props.panel.id).map((x) => Number(x.value));
  if (scores.length < 2) return null;
  const spread = (Math.max(...scores) - Math.min(...scores)).toFixed(2);
  return <span class="muted spread" data-testid={'spread-' + props.panel.id}>{t('head.spread', { spread })}</span>;
}

/** Score on a position's behalf (11.9) or the head judge's own (11.11). */
function BehalfDialog(props: { panel: Panel; position: string; routine: Routine; onClose: () => void }) {
  const [value, setValue] = useState('');
  const [error, setError] = useState('');
  const range = props.panel.range!;
  const own = props.position === 'head';
  const submit = async () => {
    const payload: Record<string, unknown> = { entry: props.routine.entry, value };
    if (!own) { payload.panel = props.panel.id; payload.position = props.position; }
    const a = await sync().command('score.submit', props.routine.entry, payload);
    if (a.accepted) props.onClose(); else setError(rejection(a));
  };
  // The cross at the top right is the way out, as a tap outside the dialog and Escape are.
  return (
    <Modal onClose={props.onClose} testid="behalf-dialog" x="behalf-cancel">
      <h2>{own ? t('head.own') : t('head.on-behalf.title', { position: props.panel.id + props.position })}</h2>
      <Keypad value={value} onChange={setValue} range={range} onSubmit={() => void submit()} submitLabel={t('score.submit')} valid={inRange(value, range)} testid="behalf-keypad" />
      {error ? <p class="error">{error}</p> : null}
    </Modal>
  );
}

/**
 * Add deduction (11.3), above a timed-marks panel's time graph: a deduction
 * code and nothing else. Any code of the ruleset's deduction tables is taken,
 * in either case of its letters (8.2); its value for the event's style and
 * its name are shown before it is added, and it is added under the code, on
 * the head judge's authority alone. It is the adjustment a code typed as an
 * adjustment's reason makes, and is removed by its badge on the time graph.
 */
function AddDeduction(props: { routine: Routine }) {
  const { routine } = props;
  const [code, setCode] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const def = definition(routine.event.ruleset);
  const styleGroup = def ? styleGroupOf(def, routine.event.style) : '';
  const typed = code.trim();
  useTypedForm(routine.entry, typed);
  const found = def && typed ? findDeduction(def, typed) : null;
  const add = async () => {
    if (!found || busy) return;
    setError('');
    setBusy(true);
    const a = await sync().command('adjustment.add', routine.entry, { entry: routine.entry, code: String(found.code) });
    setBusy(false);
    if (a.accepted) { setCode(''); typedInto(routine.entry, 'deduct', ''); } else setError(rejection(a));
  };
  return (
    <div class="add-deduction" data-testid="add-deduction">
      <label>
        <span>{t('head.deduct')}</span>
        <input type="text" value={code} placeholder={t('marks.code')} data-testid="deduct-code"
          onFocus={() => setFocus({ kind: 'typing', entry: routine.entry, from: 'deduct', text: code })}
          onInput={(e) => { const v = e.currentTarget.value; setCode(v); setError(''); typedInto(routine.entry, 'deduct', v); }}
          onKeyDown={(e) => { if (e.key === 'Enter') void add(); }} />
      </label>
      <Button kind="primary" class="small" disabled={!found || busy} onClick={() => void add()} testid="deduct-add">{t('head.deduct.add')}</Button>
      {typed ? (
        <span class={found ? 'ok' : 'bad'} data-testid="deduct-hint" data-found={found ? 'true' : 'false'}>
          {found ? t('head.adjust.code', { code: String(found.code), name: nameOf(codeHint(found, styleGroup)) }) : t('marks.code.unknown')}
        </span>
      ) : null}
      {typed ? <small class="warn" data-testid="deduct-typed">{t('head.deduct.typed')}</small> : null}
      {error ? <span class="error" data-testid="deduct-error">{error}</span> : null}
    </div>
  );
}

/** Seconds of a Go duration to a tenth, rounded up: any time over a limit is over it. */
function secondsOf(ns: number): string {
  return String(Math.ceil(ns / 1e8 - 1e-6) / 10);
}

/**
 * Time deduction (6.7), in a dialog opened by Add time deduction under the
 * timer: the amount, whether the routine was over or under its time,
 * and by how many seconds. Over or under and the seconds are filled from the
 * timer where it shows the routine outside the ruleset's limits, until the
 * head judge changes them; the amount is always the head judge's to enter.
 * Nothing is deducted until it is added, and it is added as an adjustment of
 * the result: the server writes its reason, over or under and by how long,
 * from what is sent here, and names it in the routine's time deductions, by
 * which the card shows it as a badge under the timer and not among the
 * adjustments (11.3). Cancel or Escape closes the dialog with nothing added.
 */
function TimeDeductionDialog(props: { routine: Routine; onClose: () => void }) {
  const { routine } = props;
  const [amount, setAmount] = useState('');
  const [which, setWhich] = useState<'over' | 'under'>('over');
  const [seconds, setSeconds] = useState('');
  // Over or under, or the seconds, changed by hand: the timer no longer fills them.
  const [byHand, setByHand] = useState(false);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const over = routine.time ? routine.time.Over : 0;
  const under = routine.time ? routine.time.Under : 0;
  useEffect(() => {
    if (byHand) return;
    if (over > 0) { setWhich('over'); setSeconds(secondsOf(over)); }
    else if (under > 0) { setWhich('under'); setSeconds(secondsOf(under)); }
    else setSeconds('');
  }, [over, under, byHand]);
  // The amount is what is always typed, so typing starts there.
  const first = useRef<HTMLInputElement>(null);
  useEffect(() => { if (first.current) first.current.focus(); }, []);
  // A number above zero, with or without the 0 before its point (0.1, .1); the server writes it out in full.
  const positive = (v: string) => /^\d*\.?\d+$/.test(v.trim()) && Number(v) > 0;
  const ready = positive(amount) && positive(seconds);
  const add = async () => {
    if (!ready || busy) return;
    setError('');
    setBusy(true);
    const a = await sync().command('adjustment.add', routine.entry, { entry: routine.entry, value: amount.trim(), time: { which, seconds: seconds.trim() } });
    setBusy(false);
    if (a.accepted) props.onClose(); else setError(rejection(a));
  };
  const onEnter = (e: KeyboardEvent) => { if (e.key === 'Enter') void add(); };
  return (
    <Modal form onClose={props.onClose} testid="time-deduction">
      <h2>{t('head.time')}</h2>
      <p class="muted">{routine.competitor.name} · {routine.event.name}</p>
      <div class="td-fields">
        <Field label={t('head.adjust.amount')}>
          <input type="text" inputMode="decimal" ref={first} value={amount} onInput={(e) => { setAmount(e.currentTarget.value); setError(''); }} onKeyDown={onEnter} data-testid="time-amount" /></Field>
        <Field label={t('head.time.which')}>
          <select value={which} onChange={(e) => { setWhich(e.currentTarget.value as 'over' | 'under'); setByHand(true); }} data-testid="time-which">
            <option value="over">{t('head.time.over')}</option>
            <option value="under">{t('head.time.under')}</option>
          </select></Field>
        <Field label={t('head.time.seconds')}>
          <input type="text" inputMode="decimal" value={seconds} onInput={(e) => { setSeconds(e.currentTarget.value); setByHand(true); }} onKeyDown={onEnter} data-testid="time-seconds" /></Field>
      </div>
      {error ? <p class="error" data-testid="time-error">{error}</p> : null}
      <div class="actions">
        <Button onClick={props.onClose} testid="time-cancel">{t('head.cancel')}</Button>
        <Button kind="primary" disabled={!ready || busy} onClick={() => void add()} testid="time-add">{t('head.time.add')}</Button>
      </div>
    </Modal>
  );
}

/**
 * Adjustments (11.3, 11.4): an amount and a reason. A deduction code typed
 * as the reason, in either case of its letters, fills the amount with the
 * code's value for the event's style and is added by code, so the record
 * carries the code and its name. The adjustments made are always listed; the
 * form to add one is closed when the screen opens and opened on request, the
 * head judge's usual deductions having inputs of their own (a deduction code
 * above the time graph, a time deduction asked for under the timer), and
 * badges of their own in place of a row here.
 */
function Adjustments(props: { ring: RingView; routine: Routine }) {
  const { ring, routine } = props;
  const [amount, setAmount] = useState('');
  const [reason, setReason] = useState('');
  // The amount last filled from a code, so that it goes when the code does.
  const [filled, setFilled] = useState('');
  const [error, setError] = useState('');
  const [open, setOpen] = useState(false);
  const def = definition(routine.event.ruleset);
  const styleGroup = def ? styleGroupOf(def, routine.event.style) : '';
  // A deduction made by code that counts on a timed-marks panel is not listed here: it is a
  // badge on that panel's time graph, and is removed there (11.3, 11.14). Nor is a time
  // deduction, which is a badge under the timer (6.7).
  const elsewhere: Record<string, boolean> = {};
  (routine.mark_timelines || []).forEach((tl) => (tl.head_judge || []).forEach((d) => { elsewhere[d.id] = true; }));
  (routine.time_deductions || []).forEach((d) => { elsewhere[d.id] = true; });
  const list = ((routine.inputs && routine.inputs.Adjustments) || []).filter((a: Adjustment) => !a.removed && !elsewhere[a.id]);
  const add = async (payload: Record<string, unknown>) => {
    setError('');
    const a = await sync().command('adjustment.add', routine.entry, { entry: routine.entry, ...payload });
    if (a.accepted) { setAmount(''); setReason(''); setFilled(''); typedInto(routine.entry, 'reason', ''); } else setError(rejection(a));
  };
  const coded = def && reason.trim() ? findDeduction(def, reason.trim()) : null;
  const codedValue = coded ? codeFor(coded, styleGroup) : null;
  // By code while the amount is still the code's; a changed amount makes it a free adjustment.
  const byCode = !!coded && !!codedValue && amount.trim() !== '' && Number(amount) === Number(codedValue.value);
  const onReason = (v: string) => {
    setReason(v);
    const e = def && v.trim() ? findDeduction(def, v.trim()) : null;
    if (e) {
      const value = codeFor(e, styleGroup).value;
      setAmount(value); setFilled(value);
    } else if (filled && amount === filled) {
      setAmount(''); setFilled('');
    }
  };
  const submit = () => void add(byCode ? { code: String(coded!.code) } : { value: amount.trim(), reason: reason.trim() });
  const typed = amount.trim() !== '' || reason.trim() !== '';
  useTypedForm(routine.entry, (amount.trim() + ' ' + reason.trim()).trim());
  return (
    <div class="adjustments" data-testid="adjustments">
      <div class="panel-head">
        <h3>{t('head.adjust')}</h3>
        <Button class="small" onClick={() => setOpen(!open)} testid="adjust-open">{t(open ? 'head.adjust.hide' : 'head.adjust.open')}</Button>
      </div>
      {list.map((a) => (
        <div class="row" key={a.id} data-testid="adjustment">
          <span>{a.value}</span><span>{a.reason}{a.code ? ` (${a.code}, ${t('head.adjust.head-judge')})` : ''}</span>
          <span class="spacer" />
          <Button class="small" onClick={() => void sync().command('adjustment.remove', routine.entry, { entry: routine.entry, adjustment: a.id })} testid="adjustment-remove">{t('head.adjust.remove')}</Button>
        </div>
      ))}
      {open ? (
        <div class="adjust-form" data-testid="adjust-form">
          <Field label={`${t('head.adjust.amount')} (${ring.adjustment_increment})`}><input type="text" inputMode="decimal" value={amount} onInput={(e) => setAmount(e.currentTarget.value)} data-testid="adjust-amount" /></Field>
          <Field label={t('head.adjust.reason')}><input type="text" value={reason} onInput={(e) => { const v = e.currentTarget.value; onReason(v); typedInto(routine.entry, 'reason', v); }}
            onFocus={() => setFocus({ kind: 'typing', entry: routine.entry, from: 'reason', text: reason })}
            onKeyDown={(e) => { if (e.key === 'Enter' && amount.trim() && reason.trim()) submit(); }} data-testid="adjust-reason" /></Field>
          <Button kind="primary" disabled={!amount.trim() || !reason.trim()} onClick={submit} testid="adjust-add">{t('head.adjust.add')}</Button>
        </div>
      ) : null}
      {open && coded && codedValue ? (
        <small class={byCode ? 'ok' : 'muted'} data-testid="adjust-code" data-by-code={byCode ? 'true' : 'false'}>
          {t(byCode ? 'head.adjust.code' : 'head.adjust.code.changed', { code: String(coded.code), value: codedValue.value, name: nameOf(codeHint(coded, styleGroup)) })}
        </small>
      ) : null}
      {/* Said whether or not the form is open: what is typed stays typed when it is closed. */}
      {typed ? <small class="warn" data-testid="adjust-typed">{t('head.adjust.typed')}</small> : null}
      {error ? <p class="error" data-testid="adjust-error">{error}</p> : null}
    </div>
  );
}

export { formatDuration };
