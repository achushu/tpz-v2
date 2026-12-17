// The ring display (task 34; Requirement 14): no login, read-only; the
// competition and the ring in the heading; the event and the competitor or
// pair on the floor with floor positions and, where the organizer has set it
// so (14.10), the running time and what the panels have decided so far
// (14.11); a published result by the ruleset's display definition for the
// configured time, each result of a pair in turn; the organizer's modes;
// self-recovery after any disconnection or server restart; legible from
// across a gym. Opened with no ring in the address, it lists the rings to go
// to. What the organizer's settings turn off never reaches this page: the
// view does not carry it.
import { render } from 'preact';
import { useEffect, useState } from 'preact/hooks';
import { Sync } from '../../sync/sync';
import type { Connection } from '../../sync/sync';
import { loadLanguage, t } from '../../shared/i18n';
import { appVersion, storageKey, wsURL } from '../../shared/net';
import { definition, rulesetsLoaded } from '../../shared/ruleset';
import { Store, usePoll, useStore, useTick } from '../../shared/store';
import { applyTheme } from '../../shared/theme';
import { formatClock, timerReading } from '../../shared/time';
import { ConnectionBadge, floorClass, floorLabel } from '../../shared/ui';
import type { DisplayElement, DisplayProgress, DisplayResult, DisplayScore, DisplayView, JoinInfo, VenueView } from '../../shared/types';

const ringID = decodeURIComponent(location.pathname.replace(/^\/display\/?/, '')) || new URLSearchParams(location.search).get('ring') || '';
const view = new Store<DisplayView | null>(null);
const venue = new Store<VenueView | null>(null);
const connection = new Store<Connection>('connecting');
let sync: Sync;
const isVenue = ringID === 'venue';

/** A display reads in the language the organizer set for the displays, which its view carries. */
function useViewLanguage(language: string | undefined): void {
  const [lang, setLang] = useState('en');
  useEffect(() => { if (language && language !== lang) { setLang(language); void loadLanguage(language as 'en' | 'zh'); } }, [language]);
}

/**
 * The venue board (14.7): every ring's current state on one screen, cycling
 * with the venue's recent results every few seconds.
 */
function Venue() {
  const v = useStore(venue);
  const conn = useStore(connection);
  useTick(1000);
  useViewLanguage(v ? v.language : undefined);
  if (!v) return <div class="disp"><p class="message">{t('display.offline')}</p></div>;
  const page = Math.floor(Date.now() / 8000) % 2 === 0 || !(v.recent || []).length ? 'rings' : 'recent';
  return (
    <div class="disp venue" data-testid="venue" data-page={page}>
      <header>
        <span class="ring">{v.competition}</span>
        <span class="event">{page === 'rings' ? '' : t('display.venue.recent')}</span>
      </header>
      {page === 'rings' ? (
        <div class="venue-grid" data-testid="venue-rings" style={{ gridTemplateColumns: `repeat(${Math.min(Math.max((v.rings || []).length, 1), 4)}, 1fr)` }}>
          {(v.rings || []).map((r) => (
            <div class="venue-ring" key={r.ring.id} data-testid={'venue-ring-' + r.ring.key}>
              <div class="venue-ring-name">{r.ring.name}</div>
              <div class="venue-event">{r.event ? r.event.name : ''}</div>
              {r.mode === 'blank' ? <div class="venue-names muted">{r.message || ''}</div>
                : (r.current || []).length ? <div class="venue-names">{(r.current || []).map((c) => <div key={c.entry}>{c.floor ? <span class="floor-tag">{floorLabel(c.floor)}</span> : null}{c.competitor.name}</div>)}</div>
                : <div class="venue-names muted">{t('display.waiting')}</div>}
              {r.last_result ? <div class="venue-last"><span class="muted">{t('display.result')}</span> {r.last_result.competitor.name} <strong class={r.last_result.status === 'under-review' ? 'review' : ''}>{r.last_result.value}</strong></div> : null}            </div>
          ))}
        </div>
      ) : (
        <div class="standings venue-recent" data-testid="venue-recent">
          <table><tbody>
            {(v.recent || []).map((r) => <tr key={r.result}><td>{r.event}</td><td>{r.competitor.name}</td><td class={`value ${r.status === 'under-review' ? 'review' : ''}`}>{r.value}</td></tr>)}
          </tbody></table>
        </div>
      )}
      {/* No badge on a public screen; the state stays readable for the scenarios. */}
      <span hidden data-testid="connection" data-state={conn} />
    </div>
  );
}

/**
 * /display with no ring: the rings there are, each a link to its display,
 * and the venue board. The list is read from the join information, which
 * needs no sign-in, and again every few seconds, so a screen left here
 * shows a ring created later. The page holds no synchronisation
 * connection, so its connection badge tells whether the last reading
 * reached the server; whoever sets a screen up sees it here, and the
 * displays themselves carry none.
 */
function RingList() {
  const [info, setInfo] = useState<JoinInfo | null>(null);
  const [failed, setFailed] = useState(false);
  // The page is nothing but this list, so it is there for every answer.
  usePoll(async () => {
    try {
      const r = await fetch('/api/join', { cache: 'no-store' });
      if (!r.ok) throw new Error(String(r.status));
      const data = (await r.json()) as JoinInfo;
      applyTheme(data.theme); setInfo(data); setFailed(false);
    } catch {
      setFailed(true);
    }
  }, 5000);
  const badge = <ConnectionBadge connection={failed ? 'offline' : info ? 'connected' : 'connecting'} />;
  if (!info) return <div class="disp ring-list"><p class="message">{t(failed ? 'display.offline' : 'join.opening')}</p>{badge}</div>;
  const rings = info.rings || [];
  return (
    <div class="disp ring-list" data-testid="display-rings">
      <header>
        <span class="ring">{info.competition || t('display.choose')}</span>
        <span class="event">{info.competition ? t('display.choose') : ''}</span>
      </header>
      {rings.length ? (
        <nav class="ring-links">
          {rings.map((r) => <a key={r.id} href={'/display/' + encodeURIComponent(r.id)} data-testid={'display-ring-' + r.id}>{r.name}</a>)}
          <a class="venue-link" href="/display/venue" data-testid="display-ring-venue">{t('display.venue.board')}</a>
        </nav>
      ) : <p class="message" data-testid="display-no-rings">{t('display.no-rings')}</p>}
      {badge}
    </div>
  );
}

function Display() {
  const v = useStore(view);
  const conn = useStore(connection);
  useStore(rulesetsLoaded);
  useTick(250);
  useViewLanguage(v ? v.language : undefined);
  if (!v) return <div class="disp"><p class="message">{t('display.offline')}</p></div>;

  // Through a network gap the clock runs on from the estimate held, so a result keeps its time.
  const now = sync.reading();
  const showing = v.mode === 'live' && now ? whatShows(v, new Date(now.wall).getTime()) : null;
  let body: preact.ComponentChildren;
  if (v.mode === 'blank') body = <p class="message" data-testid="blank">{v.message || ''}</p>;
  else if (v.mode === 'standings') body = <Standings v={v} />;
  else if (v.mode === 'last-result') body = v.last_result ? <Result r={v.last_result} /> : <p class="message">{t('display.waiting')}</p>;
  else if (showing) body = <Result r={showing} />;
  else body = <Floor v={v} />;

  return (
    <div class="disp" data-testid="display" data-mode={v.mode} data-showing={showing ? showing.entry : ''}>
      <header>
        <span class="ring" data-testid="disp-competition">{v.competition || ''}</span>
        <span class="event" data-testid="disp-ring">{v.ring.name}</span>
      </header>
      {body}
      {/* No badge on a public screen; the state stays readable for the scenarios. */}
      <span hidden data-testid="connection" data-state={conn} />
    </div>
  );
}

/** The queued result whose turn it is (design §5.1): each gets the full time; none is cut short. */
function whatShows(v: DisplayView, nowMs: number): DisplayResult | null {
  const resultMs = v.result_time / 1e6;
  let end = 0;
  for (const q of v.queue || []) {
    const published = new Date(q.published).getTime();
    const start = Math.max(published, end);
    end = start + resultMs;
    if (nowMs < end && nowMs >= published) return q;
  }
  return null;
}

function Floor(props: { v: DisplayView }) {
  const current = props.v.current || [];
  const now = sync.reading();
  if (!current.length) return <p class="message" data-testid="waiting">{t('display.waiting')}</p>;
  return (
    <div class="names" data-testid="floor">
      <span class="label" data-testid="disp-event">{props.v.event ? props.v.event.name : ''}</span>
      {current.map((c) => (
        <div class={floorClass(c)} key={c.entry} data-testid={'floor-' + c.entry}>
          <div class="name">{c.floor ? <span class="floor-tag">{floorLabel(c.floor)}</span> : null}{c.competitor.name}</div>
          <div class="sub">{[c.competitor.bib ? '#' + c.competitor.bib : '', c.competitor.team || ''].filter(Boolean).join(' · ')}</div>
          {c.timer && c.timer.start ? <div class="timer-big" data-testid="disp-timer">{clockText(timerReading(c.timer, now))}</div> : null}
          {c.live ? <Live live={c.live} /> : null}
        </div>
      ))}
    </div>
  );
}

/**
 * A declared element as the difficulty line names it: a technique by its
 * code; a connection by what it adds to the technique before it, a bare plus
 * where the technique it leads to is named next.
 */
function elementLabel(group: DisplayElement[], i: number): string {
  const e = group[i];
  if (e.class !== 'connection' || i === 0) return e.code;
  const tail = e.code.slice(e.code.lastIndexOf('+') + 1);
  const next = group[i + 1];
  return next && next.class !== 'connection' && next.code === tail ? '+' : '+' + tail;
}

/**
 * What the panels have decided so far on the routine on the floor (14.11):
 * the declared difficulty, combination by combination, each element marked
 * once it is confirmed or has failed, and the deductions that stand.
 */
function Live(props: { live: DisplayProgress }) {
  const deductions = props.live.deductions || [];
  const groups: DisplayElement[][] = [];
  for (const e of props.live.elements || []) {
    const last = groups[groups.length - 1];
    if (last && last[0].section === e.section && last[0].combination === e.combination) last.push(e); else groups.push([e]);
  }
  return (
    <div class="live-results" data-testid="live">
      {groups.length ? (
        <div class="live-elements" data-testid="live-elements">
          <span class="deductions-label">{t('display.difficulty')}:</span>
          {groups.map((g, n) => (
            <span class="live-combination" key={n}>
              {g.map((e, i) => <span class={'live-element ' + (e.outcome || 'open')} key={i} data-outcome={e.outcome || 'open'}>{elementLabel(g, i)}</span>)}
            </span>
          ))}
        </div>
      ) : null}
      {deductions.length ? (
        <div class="deductions" data-testid="live-deductions">
          <span class="deductions-label">{t('display.deductions')}:</span>
          {deductions.map((d, i) => <span class="deduction" key={i}>{d.code}</span>)}
        </div>
      ) : null}
    </div>
  );
}

/**
 * Whether a component at full precision is the result as shown: within half
 * a unit of the result's last decimal place, so 7.645 is 7.65 whichever way
 * the ruleset rounds. A comparison for display only; nothing is computed.
 */
function roundsTo(component: string, value: string): boolean {
  const a = Number(component);
  const b = Number(value);
  if (!isFinite(a) || !isFinite(b)) return component === value;
  const dot = value.indexOf('.');
  const places = dot < 0 ? 0 : value.length - dot - 1;
  return Math.abs(a - b) <= 0.5 * Math.pow(10, -places) + 1e-9;
}

/** An adjustment's amount as its effect on the result: what is taken off reads as a minus. */
function signed(value: string): string {
  return value.charAt(0) === '-' ? '+' + value.slice(1) : '\u2212' + value;
}

/** The running time, or a blank clock while there is no telling it: never 0:00 for a routine under way. */
function clockText(ms: number | null): string { return ms === null ? '–:––' : formatClock(ms, false); }

/** A result, as the ruleset it was published under has it shown: the event on the floor may be another by now. */
function Result(props: { r: DisplayResult }) {
  const { r } = props;
  const review = r.status === 'review' || r.status === 'under-review';
  const def = definition(r.ruleset);
  const show = def ? def.presentation.display.show : ['final'];
  // A panel whose component is the result itself (the one score panel of a
  // ten-point ruleset, with no adjustment) would only repeat the value above.
  const deductions = r.deductions || [];
  // The head judge's adjustments of the result, where the ruleset's display shows them.
  const adjustments = show.includes('adjustments') ? r.adjustments || [] : [];
  const panels = (def ? def.presentation.display.panels : []).filter((p) => r.components[p.panel] !== undefined && !roundsTo(r.components[p.panel], r.value));
  // The judges' scores, panel by panel in the order the view gives them, which
  // names no judge; a score the panel's rule dropped is struck out (14.3). A
  // result of several panels names the panel each line of scores is of.
  const scores: { panel: string; scores: DisplayScore[] }[] = [];
  for (const x of r.scores || []) {
    const last = scores[scores.length - 1];
    if (last && last.panel === x.panel) last.scores.push(x); else scores.push({ panel: x.panel, scores: [x] });
  }
  const labelled = Object.keys(r.components || {}).length > 1;
  // A result with many lines beneath it gives them room, so that all of it stays on the screen (14.8).
  const lines = (panels.length ? 1 : 0) + scores.length + (deductions.length ? 1 : 0) + (adjustments.length ? 1 : 0) + (review ? 1 : 0);
  return (
    <div class="result-screen">
      <div class={`result ${lines > 3 ? 'dense' : ''}`} data-testid="result" data-entry={r.entry}>
        <span class="label">{t('display.result')}{r.event ? ' · ' + r.event : ''}</span>
        <div class="name">{r.competitor.name}</div>
        <div class={`value ${review ? 'review' : ''}`} data-testid="result-value">{r.value}</div>
        {review ? <div class="rank">{t('display.under-review')}</div> : null}
        {panels.length ? (
          <div class="breakdown">
            {panels.map((p) => <span key={p.panel}>{p.panel}: {r.components[p.panel]}</span>)}
          </div>
        ) : null}
        {scores.map((g) => (
          <div class={`result-scores ${labelled ? 'labelled' : ''}`} key={g.panel} data-testid="result-scores" data-panel={g.panel}>
            {labelled ? <span class="deductions-label">{g.panel}:</span> : null}
            {g.scores.map((x, i) => <span class={`result-score ${x.dropped ? 'dropped' : ''}`} key={i} data-dropped={x.dropped ? 'true' : 'false'}>{x.value}</span>)}
          </div>
        ))}
        {deductions.length ? (
          <div class="deductions" data-testid="result-deductions">
            <span class="deductions-label">{t('display.deductions')}:</span>
            {deductions.map((d, i) => <span class="deduction" key={i}>{d.code}</span>)}
          </div>
        ) : null}
        {adjustments.length ? (
          <div class="deductions" data-testid="result-adjustments">
            <span class="deductions-label">{t('display.adjustments')}:</span>
            {adjustments.map((a, i) => <span class="deduction" key={i}>{a.code || a.reason || ''} <span class="deduction-value">{signed(a.value)}</span></span>)}
          </div>
        ) : null}
      </div>
      {/* The rank stands at the foot of the screen, apart from the result (14.3). */}
      {!review && r.rank ? <div class="rank" data-testid="result-rank">{t(r.tied ? 'display.rank.tied' : 'display.rank', { rank: r.rank })}</div> : null}
    </div>
  );
}

function Standings(props: { v: DisplayView }) {
  const rows = props.v.standings || [];
  return (
    <div class="standings" data-testid="standings">
      <span class="label">{t('display.standings')}{props.v.event ? ' · ' + props.v.event.name : ''}</span>
      <table><tbody>
        {rows.map((s) => <tr key={s.competitor.id}><td class="rank">{s.rank}</td><td>{s.competitor.name}</td><td class="value">{s.value}</td></tr>)}
      </tbody></table>
    </div>
  );
}

async function main(): Promise<void> {
  await loadLanguage('en');
  if (!ringID) {
    // No ring to follow yet: nothing to connect for.
    render(<RingList />, document.getElementById('app')!);
    return;
  }
  sync = new Sync({
    url: wsURL, appVersion, role: 'display', display: ringID, views: [isVenue ? 'venue' : 'display:' + ringID],
    storageKey: storageKey('display'),
    onView: (name, data) => {
      applyTheme((data as VenueView | DisplayView).theme);
      if (name === 'venue') venue.set(data as VenueView); else view.set(data as DisplayView);
    },
    onConnection: (c) => connection.set(c),
  });
  void sync.start();
  render(isVenue ? <Venue /> : <Display />, document.getElementById('app')!);
}

void main();
