// The time graph of a timed-marks panel (11.14): one line a position, a
// circle a mark — empty until it has a code, filled and labelled with the
// code once it has — and a thin vertical bar at the first and at the last
// matched mark of each deduction that stands, kept faint so that the marks
// are what is read. Labels of marks close together on one line are staggered
// upwards, and the line grows to hold them.
//
// On the head judge's screen each line is headed by its position's seat,
// which is how the graph stands in for the panel's rows among the inputs.
// Under the panel's title stands whatever the head judge's screen puts there
// (Add deduction, 11.3), and between that and the graph the codes of the
// matched deductions are read out in order.
//
// A timed-marks judge's own screen carries the same graph with the one line
// of the judge's own marks (8.10): `own` names the position, and nothing of
// the panel's agreement is shown, since judging is independent.
//
// The server places the marks and names the matches; nothing is computed
// here but where to draw them.
import { useEffect, useRef, useState } from 'preact/hooks';
import type { ComponentChildren } from 'preact';
import { t } from './i18n';
import type { MarkTimeline } from './types';

const STEPS = [1, 2, 5, 10, 15, 30, 60, 120, 300, 600];
// A lane's height, the height of one more row of labels, and the room a label needs.
const LANE = 46;
const ROW = 16;
const CHAR = 9;
const PAD = 8;

/**
 * The row each label sits on, 0 nearest its circle: the lowest row where it
 * clears the label before it. Positions and widths are in pixels; marks come
 * in time order.
 */
export function labelRows(labels: { at: number; width: number }[]): number[] {
  const ends: number[] = [];
  return labels.map((l) => {
    const from = l.at - l.width / 2;
    let row = 0;
    while (row < ends.length && from < ends[row]) row++;
    ends[row] = l.at + l.width / 2;
    return row;
  });
}

/** m:ss of an offset in seconds, signed: a mark before the timer's start is negative. */
function clock(sec: number): string {
  const a = Math.abs(sec);
  const m = Math.floor(a / 60);
  const s = Math.floor(a - m * 60);
  return `${sec < 0 ? '−' : ''}${m}:${s < 10 ? '0' : ''}${s}`;
}

export function MarkGraph(props: {
  timeline: MarkTimeline;
  /** What heads a position's line; the position's name without it. */
  lane?: (position: string) => ComponentChildren;
  /** The one position whose line is drawn: a judge's own graph (8.10). */
  own?: string;
  /** Beside the title: the panel's Reopen panel on the head judge's screen. */
  action?: ComponentChildren;
  /** Takes back one of the head judge's own deductions, by its adjustment; absent, they cannot be removed. */
  onRemove?: (id: string) => void;
  /** The tooltip of one of the head judge's own deductions: its code, value and short description. */
  describe?: (d: { id: string; code: string; value: string }) => string;
  /** Under the title, above the readout of the matched deductions. */
  children?: ComponentChildren;
}) {
  const tl = props.timeline;
  const own = props.own;
  const marks = (tl.marks || []).filter((m) => !own || m.position === own);
  const deductions = own ? [] : tl.deductions || [];
  const headJudge = own ? [] : tl.head_judge || [];
  // Offsets arrive as Go durations (nanoseconds).
  const sec = (ns: number) => ns / 1e9;
  let lo = 0;
  let hi = tl.stop != null ? sec(tl.stop) : 0;
  marks.forEach((m) => { lo = Math.min(lo, sec(m.offset)); hi = Math.max(hi, sec(m.offset)); });
  if (hi - lo < 1) hi = lo + 1;
  // Marks at either end keep their circle and label inside the plot.
  const frac = (ns: number) => 0.04 + ((sec(ns) - lo) / (hi - lo)) * 0.92;
  const x = (ns: number) => `${(frac(ns) * 100).toFixed(2)}%`;
  // Whether two labels overlap depends on the plot's width, which is the screen's.
  const plot = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(800);
  useEffect(() => {
    const measure = () => { if (plot.current && plot.current.clientWidth) setWidth(plot.current.clientWidth); };
    measure();
    window.addEventListener('resize', measure);
    return () => window.removeEventListener('resize', measure);
  }, []);
  const step = STEPS.find((s) => (hi - lo) / s <= 8) || Math.ceil((hi - lo) / 8 / 60) * 60;
  const ticks: number[] = [];
  for (let v = Math.ceil(lo / step) * step; v <= hi + 1e-9; v += step) ticks.push(v);
  const lanes: string[] = own ? [own] : [];
  if (!own) for (let n = 1; n <= tl.positions; n++) lanes.push(String(n));
  // A mark from a position the layout no longer has still gets a line.
  marks.forEach((m) => { if (lanes.indexOf(m.position) < 0) lanes.push(m.position); });
  const rows = lanes.map((p) => {
    const own = marks.filter((m) => m.position === p);
    const coded = own.filter((m) => m.code);
    const assigned = labelRows(coded.map((m) => ({ at: frac(m.offset) * width, width: m.code!.length * CHAR + PAD })));
    const row: Record<string, number> = {};
    coded.forEach((m, i) => { row[m.id] = assigned[i]; });
    return { position: p, marks: own, row, height: LANE + ROW * Math.max(0, ...assigned) };
  });

  return (
    <div class={`mark-graph ${own ? 'own' : ''}`} data-testid={'mark-graph-' + tl.panel} data-timed={tl.timed ? 'true' : 'false'}>
      {own ? null : <div class="panel-head"><h3>{t('head.marks.graph', { panel: tl.panel })}</h3>{props.action}</div>}
      {props.children}
      {/* Deductions of this panel the head judge made by code (11.3): they count on its score without
          agreement. Each is a badge of its own, and its x removes that deduction. */}
      {headJudge.length ? (
        <p class="mg-readout mg-head-judge" data-testid="mark-head-judge" data-codes={headJudge.map((d) => d.code).join(' ')}>
          <span>{t('head.marks.head-judge')}</span>
          {headJudge.map((d) => (
            <span key={d.id} class="mg-badge" data-testid="head-deduction" data-code={d.code} title={props.describe ? props.describe(d) : undefined}>
              <b>{d.code}</b>
              {props.onRemove ? (
                <button type="button" class="mg-badge-x" aria-label={t('head.marks.head-judge.remove', { code: d.code })} title={t('head.marks.head-judge.remove', { code: d.code })}
                  onClick={() => props.onRemove!(d.id)} data-testid="head-deduction-remove">×</button>
              ) : null}
            </span>
          ))}
        </p>
      ) : null}
      {own ? null : (
        <p class="mg-readout" data-testid="mark-readout" data-codes={deductions.map((d) => d.code).join(' ')}>
          {deductions.length ? t('head.marks.matched', { codes: deductions.map((d) => d.code).join(', ') }) : t('head.marks.matched.none')}
        </p>
      )}
      <div class="mg-body">
        <div class="mg-labels">{rows.map((r) => <div key={r.position} class="mg-label" style={{ height: r.height + 'px' }}>{(props.lane && props.lane(r.position)) || <b>{tl.panel}{r.position}</b>}</div>)}</div>
        <div class="mg-plot" ref={plot}>
          {deductions.map((d, i) => (
            <div key={'d' + i} data-testid="mark-deduction" data-code={d.code}>
              <i class="mg-span" style={{ left: x(d.from), width: `calc(${x(d.to)} - ${x(d.from)})` }} />
              <i class="mg-bar" style={{ left: x(d.from) }} title={`${d.code} · −${d.value} · ${clock(sec(d.from))}`} />
              {d.to !== d.from ? <i class="mg-bar" style={{ left: x(d.to) }} title={`${d.code} · −${d.value} · ${clock(sec(d.to))}`} /> : null}
            </div>
          ))}
          {rows.map((r) => (
            <div key={r.position} class="mg-lane" style={{ height: r.height + 'px' }} data-testid={'mark-lane-' + tl.panel + r.position}>
              {r.marks.map((m) => (
                <span key={m.id} class={`mg-mark ${m.code ? 'coded' : 'uncoded'}`} style={{ left: x(m.offset) }} title={clock(sec(m.offset))}
                  data-testid="mark-point" data-code={m.code || ''} data-offset-ms={Math.round(m.offset / 1e6)}>
                  {m.code ? <b style={r.row[m.id] ? { bottom: (26 + r.row[m.id] * ROW) + 'px' } : undefined} data-row={r.row[m.id]}>{m.code}</b> : null}<i />
                </span>
              ))}
            </div>
          ))}
          <div class="mg-axis">{ticks.map((v) => <span key={v} style={{ left: x(v * 1e9) }}>{clock(v)}</span>)}</div>
        </div>
      </div>
      <p class="mg-legend muted">
        {tl.timed ? <span data-testid="mark-origin">{t('head.marks.graph.timed')}</span> : null}
        <span><i class="mg-key uncoded" /> {t('head.marks.graph.uncoded')}</span>
        <span><i class="mg-key coded" /> {t('head.marks.graph.coded')}</span>
        {own ? null : <span><i class="mg-key bar" /> {t('head.marks.graph.matched')}</span>}
      </p>
    </div>
  );
}
