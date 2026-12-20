// Timed deduction marks (task 30; 8.1–8.4, 8.8): one touch records the
// instant; the code is attached afterwards from the ruleset's deduction
// table, with its technique (or, without one, its name) as a hint on the
// mark's own line; marks are editable until the judge gives Done (the Submit
// button), which is offered only when every mark has a code (or none were
// made), showing the uncoded count while disabled. A code deleted or changed
// to one the ruleset does not have is cleared on the server too, so that what
// counts is never a code the judge no longer sees (8.8).
//
// Done locks the marks (8.3, task 93): what is submitted stays as it is until
// the head judge reopens the position, for marks as for a score or a
// checklist. The screen is read-only from the moment Submit is pressed and
// not from the server's answer: a mark made in between would reach the server
// behind Done and be refused, and offline, where Done waits in the queue, that
// is the whole outage. A refused Done gives the marks back with the reason.
// So that the lock never comes in the middle of a performance, Submit is held
// back while the routine's timer runs, online or offline alike: the one
// control of a ring-side screen that the state disables offline (16.4). Under
// Done stands Ask to reopen (7.11, ask.tsx).
//
// Marking goes on through a network gap:
// the mark takes its instant from the held clock estimate and is queued
// until the connection returns. The space bar marks from anywhere on the
// screen (8.1, one key); a valid code moves on to the next mark without one.
// Above the list stands the time graph of the judge's own marks (8.10): the
// head judge's graph with this position's one line, placed by the server; a
// mark still on its way is placed beside them from its instant. When the head
// judge reopens the position (8.8) its Done is withdrawn, the marks are the
// judge's to change again, and the judge is told to check them and submit
// again.
//
// A mark's row reads the time into the routine, the reading of its circle on
// the graph (8.10, task 94): from the timer's start, or without one from the
// judge's own first mark. When the timer is stopped while marks lack a code,
// the first of them is brought into view and marked out, and takes the cursor
// where the judge has used a key on this routine (8.9): on a tablet without a
// keyboard the cursor would open the on-screen one over Mark, under a judge
// who may still be watching.
//
// Beside the marks stands the chart of the codes that apply to the routine's
// event style (8.11, shared/reference.tsx): a sidebar the judge shows and
// hides, which follows what is typed in a code box and fills nothing.
import { useEffect, useRef, useState } from 'preact/hooks';
import { nameOf, t } from '../../shared/i18n';
import { sync } from '../../shared/device';
import { appliesTo, codeHasLonger, codeHint, definition, findCode, rulesetsLoaded, styleGroupOf } from '../../shared/ruleset';
import { useStore, useTick } from '../../shared/store';
import { between, wallTime } from '../../shared/time';
import { MarkGraph, markClock } from '../../shared/markgraph';
import { CodeChart, OutsideSign, Sidebar, useWide } from '../../shared/reference';
import { Button } from '../../shared/ui';
import type { Mark, MarkTimeline, Panel, Routine } from '../../shared/types';
import { rejection } from '../../sync/sync';
import { AskReopen } from './ask';

const debounceMs = 300;

export function TimedMarks(props: { routine: Routine; panel: Panel; position: string }) {
  const { routine, panel } = props;
  useStore(rulesetsLoaded);
  useTick(1000);
  const s = sync();
  const def = definition(routine.event.ruleset);
  const styleGroup = def ? styleGroupOf(def, routine.event.style) : '';
  const serverMarks = ((routine.inputs && routine.inputs.Marks) || []);
  const done = ((routine.inputs && routine.inputs.Dones) || []).length > 0;
  // Marks made here and not yet acknowledged, so the list never waits for the server (16.4).
  const [local, setLocal] = useState<Record<string, { mark: Mark; status: 'sending' | 'failed'; reason?: string }>>({});
  const [codes, setCodes] = useState<Record<string, string>>({});
  const [doneStatus, setDoneStatus] = useState<string>('');
  // Done given for this routine and then withdrawn: only the head judge's reopen does that (8.8).
  const wasDone = useRef(false);
  const [reopened, setReopened] = useState(false);
  useEffect(() => {
    if (done) { wasDone.current = true; setReopened(false); } else if (wasDone.current) setReopened(true);
  }, [done]);
  const lastTap = useRef(-Infinity); // none yet: the clock it is compared with starts at 0 with the page
  const [failed, setFailed] = useState<Record<string, string>>({});
  // The code last sent for each mark, which the server's view may not show yet.
  const sentCodes = useRef<Record<string, string>>({});

  // A key was used on this routine: the space bar to mark, or a key in a code box (8.9).
  const keyboardSeen = useRef(false);
  // The mark brought forward at the timer's stop, for a moment.
  const [forward, setForward] = useState('');

  useEffect(() => { keyboardSeen.current = false; setForward(''); sentCodes.current = {}; setLocal({}); setCodes({}); setDoneStatus(''); setFailed({}); wasDone.current = false; setReopened(false); }, [routine.entry]);
  // Acknowledged marks leave the local list.
  useEffect(() => {
    const ids = new Set(serverMarks.map((m) => m.id));
    setLocal((l) => {
      const out = { ...l };
      let changed = false;
      for (const k of Object.keys(out)) if (ids.has(k)) { delete out[k]; changed = true; }
      return changed ? out : l;
    });
  }, [serverMarks.map((m) => m.id).join('|')]);

  // Done, given or on its way, locks the marks (8.3).
  const submitting = doneStatus === 'sending';
  const editable = routine.state !== 'published' && !done && !submitting;
  // An estimate, fresh or held through a network gap, is all a mark needs (8.1).
  const ready = s.markInstant() !== null;
  const root = useRef<HTMLDivElement>(null);
  // The code box the chart follows (8.11): the one with the focus, and the
  // one that last had it for a chart opened over the whole of a narrow screen.
  const [box, setBox] = useState<{ id: string; focused: boolean }>({ id: '', focused: false });
  const wide = useWide(1024, true);

  const mark = async () => {
    const now = performance.now();
    if (now - lastTap.current < debounceMs) return; // an accidental double-tap is one mark (8.1)
    lastTap.current = now;
    const at = s.markInstant();
    if (!at) return;
    const id = 'm' + Date.now().toString(36) + Math.random().toString(36).slice(2, 6);
    const rowID = `${routine.entry}/${props.position.replace(/^[A-Za-z]+/, '')}/${id}`;
    const m: Mark = { id: rowID, entry: routine.entry, panel: panel.id, position: props.position, at };
    setLocal((l) => ({ ...l, [rowID]: { mark: m, status: 'sending' } }));
    const a = await s.command('mark.add', routine.entry, { entry: routine.entry, mark: id, at });
    if (!a.accepted) setLocal((l) => ({ ...l, [rowID]: { mark: m, status: 'failed', reason: rejection(a) } }));
  };

  const setCode = async (m: Mark, code: string) => {
    // Codes are taken in either case and kept as the ruleset writes them (70a → 70A).
    const found = def ? findCode(def, panel.codes || '', code) : null;
    setCodes((c) => ({ ...c, [m.id]: found ? String(found.code) : code }));
    if (!def) return;
    const next = found ? String(found.code) : '';
    // Nothing to clear while a first code is being typed.
    if (!next && !(sentCodes.current[m.id] ?? m.code)) return;
    // A complete code moves on; one a longer code starts with waits for Enter.
    if (next && !codeHasLonger(def, panel.codes || '', code)) focusNext(m.id);
    const markID = m.id.split('/').pop()!;
    sentCodes.current[m.id] = next;
    const a = await s.command('mark.code', routine.entry, { entry: routine.entry, mark: markID, code: next });
    if (!a.accepted) { if (sentCodes.current[m.id] === next) delete sentCodes.current[m.id]; setFailed((f) => ({ ...f, [m.id]: rejection(a) })); }
    else setFailed((f) => { const o = { ...f }; delete o[m.id]; return o; });
  };

  const remove = async (m: Mark) => {
    const markID = m.id.split('/').pop()!;
    setLocal((l) => { const o = { ...l }; delete o[m.id]; return o; });
    const a = await s.command('mark.remove', routine.entry, { entry: routine.entry, mark: markID });
    if (!a.accepted) setFailed((f) => ({ ...f, [m.id]: rejection(a) }));
  };

  const giveDone = async () => {
    setDoneStatus('sending');
    const a = await s.command('marks.done', routine.entry, { entry: routine.entry });
    setDoneStatus(a.accepted ? '' : rejection(a));
  };

  const all: { mark: Mark; local?: { status: 'sending' | 'failed'; reason?: string } }[] = serverMarks.map((m) => ({ mark: m }));
  for (const k of Object.keys(local)) if (!serverMarks.some((m) => m.id === k)) all.push({ mark: local[k].mark, local: local[k] });
  all.sort((a, b) => a.mark.at.mono - b.mark.at.mono || a.mark.at.wall.localeCompare(b.mark.at.wall));
  // A mark has its code when the box shows the one the server has, or the one last sent and not
  // refused. The server's view may be older than what was sent: a code deleted and typed again is
  // followed by the view without it, which must not take Submit back under the judge's finger.
  // Commands arrive in the order they were sent, so Submit comes to the server after the code.
  const coded = (m: Mark): boolean => {
    const shown = codes[m.id];
    if (shown === undefined || shown === m.code) return !!m.code;
    return shown !== '' && shown === sentCodes.current[m.id];
  };
  const uncoded = serverMarks.filter((m) => !coded(m)).length + Object.keys(local).length;

  const valueOf = (m: Mark) => (codes[m.id] !== undefined ? codes[m.id] : (m.code || ''));
  // Moves the cursor to the next mark that still needs a code, looking down
  // the list from the one just coded and then from the top.
  const focusNext = (from: string) => {
    const i = all.findIndex((x) => x.mark.id === from);
    if (i < 0 || !root.current) return;
    const inputs = root.current.querySelectorAll<HTMLInputElement>('[data-testid="mark-code"]');
    for (let k = 1; k < all.length; k++) {
      const j = (i + k) % all.length;
      const value = valueOf(all[j].mark);
      if (def && value && findCode(def, panel.codes || '', value)) continue;
      if (inputs[j]) inputs[j].focus();
      return;
    }
  };

  // The space bar is the mark key wherever the focus is on this screen: in a
  // code box (no code has a space), on a button here, or nowhere. The chart
  // of codes and the button that shows and hides it are part of this screen
  // (they are inside `root`): with the focus on either, the key marks and
  // presses nothing. Controls outside the marks keep their own space bar, and
  // with a pair on screen the key belongs to the routine whose marks hold the
  // focus.
  const live = useRef({ mark, editable });
  live.current = { mark, editable };
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== ' ' && e.code !== 'Space') return;
      if (e.ctrlKey || e.altKey || e.metaKey || !live.current.editable || !root.current) return;
      const target = e.target instanceof Element ? e.target : null;
      if (!target || !root.current.contains(target)) {
        if (document.querySelectorAll('[data-testid="marks"]').length !== 1) return;
        if (target && target.closest('button, a, input, textarea, select')) return;
      }
      // Also on keyup, so that a focused button here is not clicked by the key.
      e.preventDefault();
      if (e.type === 'keydown' && !e.repeat) { keyboardSeen.current = true; void live.current.mark(); }
    };
    document.addEventListener('keydown', onKey);
    document.addEventListener('keyup', onKey);
    return () => { document.removeEventListener('keydown', onKey); document.removeEventListener('keyup', onKey); };
  }, []);

  const focusCode = (e: MouseEvent) => {
    if ((e.target as Element).closest('button, input')) return;
    const input = (e.currentTarget as Element).querySelector('input');
    if (input) input.focus();
  };
  // Submit waits for the routine to end: Done locks the marks, and the judge is still marking (8.8).
  const timing = !!(routine.timer && routine.timer.start && !routine.timer.stop);
  const canDone = editable && uncoded === 0 && !timing;
  // The timer is stopped as the judge looks on (8.9): the first mark without a code comes into
  // view, marked out. A page that opens on a stopped timer, a stop taken again and a reset are no
  // such moment, and a cursor the judge put in a code box stays there.
  const wasTiming = useRef({ entry: routine.entry, timing });
  const atStop = useRef({ all, coded, editable, wide });
  atStop.current = { all, coded, editable, wide };
  useEffect(() => {
    // Another routine on the floor is no stop of this one's timer.
    const before = wasTiming.current.entry === routine.entry && wasTiming.current.timing;
    wasTiming.current = { entry: routine.entry, timing };
    const now = atStop.current;
    if (!before || timing || !(routine.timer && routine.timer.stop) || !now.editable || !root.current) return;
    const active = document.activeElement;
    if (active && active.getAttribute('data-testid') === 'mark-code') return;
    // A chart open over the whole of a narrow screen is what the judge is looking at.
    if (!now.wide && root.current.querySelector('[data-testid="sidebar"][data-shown="true"]')) return;
    const i = now.all.findIndex((x) => !now.coded(x.mark));
    if (i < 0) return;
    const row = root.current.querySelectorAll<HTMLElement>('[data-testid="mark-row"]')[i];
    if (!row) return;
    if (row.scrollIntoView) row.scrollIntoView({ block: 'nearest' });
    setForward(now.all[i].mark.id);
    const input = row.querySelector('input');
    if (keyboardSeen.current && input) input.focus();
  }, [timing, routine.entry]);
  useEffect(() => {
    if (!forward) return;
    const id = window.setTimeout(() => setForward(''), 1500);
    return () => window.clearTimeout(id);
  }, [forward]);
  const offline = s.connection() !== 'connected' && s.connection() !== 'not-ready';

  // The judge's own time graph (8.10): the server's line of this position's marks, and beside
  // them the marks made here that it has not acknowledged yet, each placed from its instant
  // against the timer's start or, without one, against a mark the server has placed.
  const position = props.position.slice(panel.id.length);
  const served = (routine.mark_timelines || []).find((x) => x.panel === panel.id);
  let timeline: MarkTimeline | null = null;
  if (served) {
    const placed = served.marks || [];
    const waiting = all.filter((x) => x.local).map((x) => x.mark);
    const start = served.timed && routine.timer && routine.timer.start ? routine.timer.start : null;
    const anchor = placed.length ? serverMarks.find((m) => m.id === placed[0].id) : undefined;
    const offsetOf = (m: Mark): number => {
      if (start) return between(start, m.at) * 1e6;
      if (anchor) return placed[0].offset + between(anchor.at, m.at) * 1e6;
      return between(waiting[0].at, m.at) * 1e6;
    };
    timeline = { ...served, marks: placed.concat(waiting.map((m) => ({ id: m.id, position, offset: offsetOf(m) }))) };
  }

  // Each row's time is its circle's (8.10): the offsets the graph is drawn from, by mark.
  const offsets: Record<string, number> = {};
  if (timeline) for (const m of timeline.marks || []) offsets[m.id] = m.offset;

  const boxMark = box.id ? all.find((x) => x.mark.id === box.id) : undefined;
  const typed = boxMark && (box.focused || !wide) ? valueOf(boxMark.mark) : '';
  const chart = def && panel.codes && def['code-tables'] && def['code-tables'][panel.codes];

  return (
    <div class={`marks-screen ${chart ? 'has-ref' : ''}`} data-testid="marks" ref={root}>
    <div class="marks-view">
      {editable ? (
        <Button kind="primary" class="mark-button" disabled={!ready} onClick={() => void mark()} testid="mark">{t('marks.mark')}</Button>
      ) : null}
      {!ready && editable ? <p class="warn" data-testid="marks-not-ready">{t('marks.not-ready')}</p> : null}
      <div class="muted" data-testid="marks-count">{all.length ? t('marks.count', { n: all.length }) : t('marks.none')}{uncoded ? ' · ' + t('marks.uncoded', { n: uncoded }) : ''}</div>
      {timeline ? <MarkGraph timeline={timeline} own={position} /> : null}
      <div class="mark-list">
        {all.map((x, i) => {
          const m = x.mark;
          const code = valueOf(m);
          const entry = def && code ? findCode(def, panel.codes || '', code) : null;
          const desc = entry ? nameOf(codeHint(entry, styleGroup)) : '';
          // A code of the table that is not among the event's is accepted like any other (8.2); its
          // name is marked as the chart marks it (8.11), by the definition's rule and nothing else.
          const table = def && def['code-tables'] ? def['code-tables'][panel.codes || ''] : undefined;
          const outside = !!(def && table && entry) && !appliesTo(def, table, entry, routine.event.style);
          // Without a time line for the panel the row keeps the time of day, so that it is never empty.
          const at = offsets[m.id];
          return (
            <div class={`mark ${coded(m) ? '' : 'uncoded'} ${forward === m.id ? 'next-code' : ''}`} key={m.id} data-testid="mark-row" data-coded={coded(m) ? 'true' : 'false'}
              data-offset-ms={at === undefined ? undefined : Math.round(at / 1e6)} onClick={focusCode}>
              <span class="n">{i + 1}</span>
              <span class="at"><span data-testid="mark-time">{at === undefined ? t('marks.at', { time: wallTime(m.at) }) : t('marks.into', { time: markClock(at, !timeline!.timed) })}</span>{x.local ? ' · ' + (x.local.status === 'failed' ? t('marks.failed', { reason: x.local.reason || '' }) : t('marks.unsent')) : ''}</span>
              <span class={`hint ${entry ? '' : 'unknown'} ${outside ? 'outside' : ''}`} data-testid={code ? 'mark-desc' : undefined}>
                {code ? (entry ? desc : t('marks.code.unknown')) : ''}{outside ? <OutsideSign code={String(entry!.code)} testid="mark-outside" /> : null}
              </span>
              <span class="code-cell">
                {editable ? (
                  <input type="text" inputMode="numeric" value={code} placeholder={t('marks.code')} aria-label={t('marks.code')} data-testid="mark-code"
                    onFocus={() => setBox({ id: m.id, focused: true })} onBlur={() => setBox((b) => (b.id === m.id ? { id: m.id, focused: false } : b))}
                    onInput={(e) => void setCode(m, (e.target as HTMLInputElement).value.trim())}
                    onKeyDown={(e) => { keyboardSeen.current = true; if (e.key === 'Enter' && def && findCode(def, panel.codes || '', code)) focusNext(m.id); }} />
                ) : <strong>{code}</strong>}
                {editable ? <Button onClick={() => void remove(m)} testid="mark-remove">{t('marks.remove')}</Button> : null}
              </span>
              {failed[m.id] ? <span class="desc unknown">{t('marks.failed', { reason: failed[m.id] })}</span> : null}
            </div>
          );
        })}
      </div>
      {routine.state !== 'published' ? (
        <div>
          <div class="done-row">
            <Button kind={done ? 'plain' : 'primary'} class="done" disabled={!canDone} onClick={() => void giveDone()} testid="done">
              {done ? t('marks.done.given') : timing ? t('marks.done.timing') : uncoded ? t('marks.done.pending', { n: uncoded }) : t('marks.done')}
            </Button>
            {done ? <AskReopen routine={routine} position={props.position} /> : null}
          </div>
          {submitting && offline ? <p class="status sending" data-testid="done-unsent">{t('score.unsent')}</p> : null}
          {!done && !submitting && reopened ? <p class="warn" data-testid="done-reopened">{t('marks.done.reopened')}</p> : null}
          {doneStatus && doneStatus !== 'sending' ? <p class="bad" data-testid="done-failed">{t('marks.failed', { reason: doneStatus })}</p> : null}
        </div>
      ) : null}
    </div>
    {chart ? (
      <Sidebar app="device" wide={wide} show={t('ref.codes')} hide={t('ref.codes.hide')}>
        <CodeChart key={routine.entry} def={def!} table={panel.codes!} style={routine.event.style} typed={typed} />
      </Sidebar>
    ) : null}
    </div>
  );
}
