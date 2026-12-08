// Results (Requirements 15, 24; design §9): the shapes of the results view
// and the feed, and the tables the results application, the relay's public
// application and the organizer's results page share. Names arrive already
// formatted by the server for the public (25.4), so nothing here decides
// what may be shown.
import { useState } from 'preact/hooks';
import type { ComponentChildren } from 'preact';
import { t } from './i18n';
import { Button } from './ui';
import type { Actor, Adjustment, Competitor, DisplayDeduction, Event, ResultRecord } from './types';

export interface Standing {
  rank: number; tied?: boolean; manual?: boolean; entry: string; competitor: Competitor; value: string;
  components?: Record<string, string>; status: string; decided_by?: string; tie_values?: string[]; on_behalf?: boolean;  published: string; duration_ms?: number; ruleset: { id: string; version: number }; result_id?: string; seq?: number;
}
/**
 * What counted against one entry's result, as the ring's display lists it (14.3). The organizer's
 * page asks the server for it by entry (15.8); it is never part of the results view.
 */
export interface StandingDeductions { deductions?: DisplayDeduction[] | null; adjustments?: DisplayDeduction[] | null }
export interface Unranked { entry: string; competitor: Competitor; state: string }
export interface TieResolution { id: string; scope: string; entries: string[]; reason: string; by: Actor; applied: boolean }
export interface EventStandings {
  event: Event; key: string; ring: string; ring_name: string; labels?: Record<string, string>; status: string;
  tie_breaks?: string[]; ranked: Standing[] | null; unranked: Unranked[] | null; resolutions?: TieResolution[] | null; pending_tie?: boolean;
}
export interface CountedScore { entry: string; event: string; event_name: string; value: string; placing: number; status: string; counted: boolean }
export interface AllAroundStanding {
  rank?: number; tied?: boolean; manual?: boolean; competitor: Competitor; total: string; count: number; qualified: boolean;
  scores: CountedScore[] | null; review?: boolean;
}
export interface AllAroundGroup {
  key: string; labels?: Record<string, string>; unassigned?: boolean; ranked: AllAroundStanding[] | null; not_qualified: AllAroundStanding[] | null;
  resolutions?: TieResolution[] | null; pending_tie?: boolean;
}
export interface AllAroundConfig { enabled: boolean; count: number; minimum: number; group_by: string[] | null; events?: string[] | null }
export interface AllAround { config: AllAroundConfig; groups: AllAroundGroup[] | null; warnings?: string[]; events: Event[] | null }
export interface ResultsCurrent { entry: string; event: string; competitor: Competitor; floor?: string }
export interface ResultsRing { id: string; name: string; events: string[] | null; current: ResultsCurrent[] | null }
export interface RecentResult { entry: string; event: string; event_name: string; competitor: Competitor; value: string; rank?: number; status: string; published: string }
export interface PublicOptions { results: boolean; feed: boolean; name_format: string; show_inputs: boolean }
export interface ResultsView {
  format?: string; format_version?: number; revision?: number; generated?: string; available: boolean; organizer?: boolean;
  competition?: { name: string; theme: string; status: string };
  rings: ResultsRing[] | null; events: (EventStandings | null)[] | null; recent: RecentResult[] | null; all_around?: AllAround | null;
  public?: PublicOptions; inputs?: boolean;
}

export interface InputLine { panel: string; position: string; kind: string; value: string; judge_name?: string; on_behalf?: string }
export interface RoutineDetail { entry: string; inputs: InputLine[] | null; adjustments: Adjustment[] | null; duration_ms?: number; results: ResultRecord[] | null }

/** A file download of an endpoint, with the session token when there is one (15.5). */
export async function downloadCSV(path: string, filename: string, token: string): Promise<void> {
  const r = await fetch(path, { headers: token ? { Authorization: 'Bearer ' + token } : {} });
  if (!r.ok) return;
  const blob = await r.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url; a.download = filename; a.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function competitorLine(c: Competitor): string {
  return [c.bib ? '#' + c.bib : '', c.team || ''].filter(Boolean).join(' · ');
}

export function statusMark(status: string): ComponentChildren {
  if (status === 'under-review') return <span class="mark review" data-testid="under-review">{t('results.under_review')}</span>;
  return null;
}

export function rankCell(rank: number | undefined, tied?: boolean, manual?: boolean): ComponentChildren {
  if (!rank) return <td class="rank">–</td>;
  return <td class="rank">{rank}{tied ? <span class="mark tied" title={t('results.tied')}>=</span> : null}{manual ? <span class="mark manual" title={t('results.manual')}>*</span> : null}</td>;
}

function componentCells(components: Record<string, string> | undefined, keys: string[]): ComponentChildren {
  return keys.map((k) => <td key={k} class="num muted">{components && components[k] !== undefined ? components[k] : ''}</td>);
}

export function componentKeys(es: EventStandings): string[] {
  const keys: string[] = [];
  for (const s of es.ranked || []) for (const k of Object.keys(s.components || {})) if (!keys.includes(k)) keys.push(k);
  return keys.sort();
}

/**
 * The deduction codes that counted against a result (15.8): each deduction
 * of a panel's score, then each adjustment of the result the head judge made
 * by a code. A code that counted twice is listed twice.
 */
export function deductionCodes(d: StandingDeductions | undefined): DisplayDeduction[] {
  if (!d) return [];
  return (d.deductions || []).concat(d.adjustments || []).filter((x) => !!x.code);
}

function deductionCell(d: StandingDeductions | undefined): ComponentChildren {
  return (
    <td class="small codes" data-testid="deduction-codes">
      {deductionCodes(d).map((x, i) => <span key={i} class="code" title={(x.panel ? x.panel + ': ' : '') + '−' + x.value}>{x.code}</span>)}
    </td>
  );
}

/**
 * One event's standings (15.1–15.3). loadDetail, when given, lets a row open the routine's inputs
 * (15.6, 11.9); deductions, when given, is what counted against each entry's result (15.8).
 */
export function EventTable(props: { es: EventStandings; organizer?: boolean; loadDetail?: (entry: string) => Promise<RoutineDetail | null>; tools?: ComponentChildren; deductions?: Record<string, StandingDeductions> }) {
  const { es } = props;
  const [open, setOpen] = useState<Record<string, RoutineDetail | null>>({});
  const keys = componentKeys(es);
  // The codes have a column of their own where any result of the event has one;
  // an event of a ruleset without deduction codes keeps its table as it was.
  const by = props.deductions || {};
  const codes = (es.ranked || []).some((s) => deductionCodes(by[s.entry]).length > 0);
  const toggle = async (entry: string) => {
    if (!props.loadDetail) return;
    if (open[entry] !== undefined) { const next = { ...open }; delete next[entry]; setOpen(next); return; }
    const d = await props.loadDetail(entry);
    setOpen({ ...open, [entry]: d });
  };
  return (
    <section class="card event-standings" data-testid={'standings-' + es.key} data-status={es.status}>
      <div class="row-fields">
        <h2>{es.event.name}</h2>
        <span class="muted">{es.ring_name} · {t('results.status.' + es.status)}</span>
        {es.pending_tie ? <span class="mark tied" data-testid="pending-tie">{t('results.pending_tie')}</span> : null}
        <span class="spacer" />
        {props.tools}
      </div>
      {(es.ranked || []).length ? (
        <table class="board standings-table">
          <thead><tr><th>{t('results.rank')}</th><th>{t('results.competitor')}</th><th></th>{keys.map((k) => <th key={k} class="num">{k}</th>)}<th class="num">{t('results.result')}</th>{codes ? <th>{t('results.deductions')}</th> : null}{props.organizer ? <th>{t('results.tie_values')}</th> : null}</tr></thead>
          <tbody>
            {(es.ranked || []).map((s) => (
              <>
                <tr key={s.entry} data-testid={'standing-' + s.entry} data-rank={s.rank} class={props.loadDetail ? 'clickable' : ''} onClick={() => void toggle(s.entry)}>
                  {rankCell(s.rank, s.tied, s.manual)}
                  <td><span class="name">{s.competitor.name}</span>{s.on_behalf ? <span class="mark behalf" title={t('results.on_behalf')} data-testid="on-behalf">{t('results.on_behalf_short')}</span> : null}</td>
                  <td class="muted small">{competitorLine(s.competitor)}</td>
                  {componentCells(s.components, keys)}
                  <td class="num value" data-testid="value">{s.value}{statusMark(s.status)}</td>
                  {codes ? deductionCell(by[s.entry]) : null}
                  {props.organizer ? <td class="muted small">{(s.tie_values || []).join(' · ')}{s.decided_by ? <em> ← {s.decided_by}</em> : null}</td> : null}
                </tr>
                {open[s.entry] !== undefined ? <tr class="detail-row"><td colSpan={5 + keys.length + (codes ? 1 : 0) + (props.organizer ? 1 : 0)}><Detail d={open[s.entry]} s={s} /></td></tr> : null}
              </>
            ))}
          </tbody>
        </table>
      ) : <p class="muted">{t('results.none_yet')}</p>}
      {(es.unranked || []).length ? (
        <p class="muted unranked" data-testid="unranked">{t('results.unranked')}: {(es.unranked || []).map((u) => u.competitor.name).join(', ')}</p>
      ) : null}
      {props.organizer && es.tie_breaks && es.tie_breaks.length ? <p class="muted small">{t('results.tie_breaks')}: {es.tie_breaks.join(' → ')}</p> : null}
    </section>
  );
}

function Detail(props: { d: RoutineDetail | null; s: Standing }) {
  const { d, s } = props;
  if (!d) return <p class="muted">{t('results.detail_unavailable')}</p>;
  return (
    <div class="routine-detail" data-testid="routine-detail">
      <div class="row-fields small muted">
        <span>{t('results.ruleset')}: {s.ruleset.id} v{s.ruleset.version}</span>
        {d.duration_ms !== undefined ? <span>{t('results.duration')}: {(d.duration_ms / 1000).toFixed(1)} s</span> : null}
        <span>{t('results.published')}: {new Date(s.published).toLocaleTimeString()}</span>
      </div>
      <table class="board small">
        <tbody>
          {(d.inputs || []).map((i) => (
            <tr key={i.panel + i.position + i.kind}>
              <td>{i.panel} {i.position}</td><td>{i.kind}</td><td class="num">{i.value}</td>
              <td class="muted">{i.judge_name || ''}{i.on_behalf ? <span class="mark behalf"> {t('results.on_behalf_by', { who: i.on_behalf })}</span> : null}</td>
            </tr>
          ))}
          {(d.adjustments || []).map((a) => (
            <tr key={a.id}><td>{t('results.adjustment')}</td><td>{a.code || ''}</td><td class="num">{a.value}</td><td class="muted">{a.reason} · {a.by.ID}</td></tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** The all-around standings (24.2–24.7). */
export function AllAroundTable(props: { aa: AllAround; organizer?: boolean; tools?: (g: AllAroundGroup) => ComponentChildren }) {
  const { aa } = props;
  return (
    <section class="card all-around" data-testid="all-around">
      <div class="row-fields">
        <h2>{t('results.all_around')}</h2>
        <span class="muted">{t('results.all_around.rule', { count: aa.config.count, minimum: aa.config.minimum })}</span>
      </div>
      {(aa.warnings || []).map((w) => <p class="warning" key={w} data-testid="aa-warning">{w}</p>)}
      {(aa.groups || []).map((g) => (
        <div class="aa-group" key={g.key} data-testid={'aa-group-' + g.key}>
          <div class="row-fields">
            <h3>{g.unassigned ? t('results.unassigned') : g.key}</h3>
            {g.pending_tie ? <span class="mark tied">{t('results.pending_tie')}</span> : null}
            <span class="spacer" />
            {props.tools ? props.tools(g) : null}
          </div>
          <table class="board standings-table">
            <thead><tr><th>{t('results.rank')}</th><th>{t('results.competitor')}</th><th></th><th>{t('results.counted')}</th><th class="num">{t('results.total')}</th></tr></thead>
            <tbody>
              {(g.ranked || []).map((s) => <AARow key={s.competitor.id} s={s} />)}
              {(g.not_qualified || []).map((s) => <AARow key={s.competitor.id} s={s} notQualified />)}
            </tbody>
          </table>
        </div>
      ))}
    </section>
  );
}

function AARow(props: { s: AllAroundStanding; notQualified?: boolean }) {
  const { s } = props;
  return (
    <tr class={props.notQualified ? 'not-qualified' : ''} data-testid={'aa-' + s.competitor.id} data-rank={s.rank || ''}>
      {rankCell(s.rank, s.tied, s.manual)}
      <td><span class="name">{s.competitor.name}</span>{props.notQualified ? <span class="mark" data-testid="not-qualified"> {t('results.not_qualified', { n: s.count })}</span> : null}{s.review ? statusMark('under-review') : null}</td>
      <td class="muted small">{competitorLine(s.competitor)}</td>
      <td class="small">{(s.scores || []).map((sc) => <span key={sc.entry} class={`counted ${sc.counted ? 'yes' : 'no'}`}>{sc.event_name} {sc.value} ({sc.placing}.){sc.status === 'under-review' ? ' ?' : ''}</span>)}</td>
      <td class="num value">{s.total}</td>
    </tr>
  );
}

/** The results page's body: rings with their events, then the all-around. */
export function ResultsBody(props: { data: ResultsView; organizer?: boolean; loadDetail?: (entry: string) => Promise<RoutineDetail | null>; eventTools?: (es: EventStandings) => ComponentChildren; groupTools?: (g: AllAroundGroup) => ComponentChildren; deductions?: Record<string, StandingDeductions> }) {
  const { data } = props;
  const events = new Map<string, EventStandings>();
  for (const es of data.events || []) if (es) events.set(es.event.id, es);
  return (
    <div class="results-body">
      {(data.recent || []).length ? (
        <section class="card recent" data-testid="recent">
          <h2>{t('results.recent')}</h2>
          <ul>{(data.recent || []).slice(0, 8).map((r) => <li key={r.entry + r.published}><strong>{r.competitor.name}</strong> · {r.event_name} · <span class="value">{r.value}</span>{r.rank ? ` (${t('results.rank')} ${r.rank})` : ''}{statusMark(r.status)}</li>)}</ul>
        </section>
      ) : null}
      {(data.rings || []).map((r) => (
        <div class="ring-results" key={r.id} id={'ring-' + r.id}>
          <h2 class="ring-title">{r.name}{(r.current || []).length ? <span class="muted small"> · {t('results.on_floor')}: {(r.current || []).map((c) => c.competitor.name).join(' / ')}</span> : null}</h2>
          {(r.events || []).map((id) => { const es = events.get(id); return es ? <EventTable key={id} es={es} organizer={props.organizer} loadDetail={props.loadDetail} tools={props.eventTools ? props.eventTools(es) : null} deductions={props.deductions} /> : null; })}
        </div>
      ))}
      {data.all_around ? <AllAroundTable aa={data.all_around} organizer={props.organizer} tools={props.groupTools} /> : null}
    </div>
  );
}

/** Export and print controls (15.5). */
export function ExportBar(props: { token: string; events: EventStandings[]; allAround: boolean; detail: boolean; relay?: boolean }) {
  const [event, setEvent] = useState('');
  if (props.relay) return null;
  const path = (event ? '/api/results.csv?event=' + encodeURIComponent(event) : '/api/results.csv') + (props.detail ? (event ? '&' : '?') + 'detail=1' : '');
  return (
    <div class="row-fields export-bar no-print" data-testid="export-bar">
      <select value={event} onChange={(e) => setEvent((e.target as HTMLSelectElement).value)} data-testid="export-event">
        <option value="">{t('results.export.all')}</option>
        {props.events.map((es) => <option key={es.event.id} value={es.event.id}>{es.event.name}</option>)}
      </select>
      <Button onClick={() => void downloadCSV(path, event ? 'results-' + event + '.csv' : 'results.csv', props.token)} testid="export-csv">{t('results.export.csv')}</Button>
      {props.allAround ? <Button onClick={() => void downloadCSV('/api/all-around.csv', 'all-around.csv', props.token)} testid="export-aa">{t('results.export.all_around')}</Button> : null}
      <Button onClick={() => window.print()} testid="print">{t('results.print')}</Button>
    </div>
  );
}
