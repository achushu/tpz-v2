// The ring display (task 34; Requirement 14): no login, read-only; the
// competition and the ring in the heading; the event and the competitor or
// pair on the floor with floor positions; a published result
// by the ruleset's display definition for the configured time, each result
// of a pair in turn; the organizer's modes; self-recovery after any
// disconnection or server restart; legible from across a gym. Opened with
// no ring in the address, it lists the rings to go to.
import { render } from 'preact';
import { useEffect, useState } from 'preact/hooks';
import { Sync } from '../../sync/sync';
import type { Connection } from '../../sync/sync';
import { loadLanguage, t } from '../../shared/i18n';
import { pageVersion } from '../../shared/device';
import { definition, rulesetsLoaded } from '../../shared/ruleset';
import { Store, useStore, useTick } from '../../shared/store';
import { applyTheme } from '../../shared/theme';
import { formatClock, timerReading } from '../../shared/time';
import { floorClass, floorLabel } from '../../shared/ui';
import type { DisplayResult, DisplayView, JoinInfo, VenueView } from '../../shared/types';

const appVersion = pageVersion();
const ringID = decodeURIComponent(location.pathname.replace(/^\/display\/?/, '')) || new URLSearchParams(location.search).get('ring') || '';
const wsURL = (location.protocol === 'https:' ? 'wss://' : 'ws://') + location.host + '/ws';
const view = new Store<DisplayView | null>(null);
const venue = new Store<VenueView | null>(null);
const connection = new Store<Connection>('connecting');
let sync: Sync;
const isVenue = ringID === 'venue';

/**
 * The venue board (14.7): every ring's current state on one screen, cycling
 * with the venue's recent results every few seconds.
 */
function Venue() {
  const v = useStore(venue);
  const conn = useStore(connection);
  useTick(1000);
  const [lang, setLang] = useState('en');
  useEffect(() => { if (v && v.language && v.language !== lang) { setLang(v.language); void loadLanguage(v.language as 'en' | 'zh'); } }, [v && v.language]);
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
  useEffect(() => {
    let gone = false;
    const load = async () => {
      try {
        const r = await fetch('/api/join', { cache: 'no-store' });
        if (!r.ok) throw new Error(String(r.status));
        const data = (await r.json()) as JoinInfo;
        if (!gone) { applyTheme(data.theme); setInfo(data); setFailed(false); }
      } catch {
        if (!gone) setFailed(true);
      }
    };
    void load();
    const id = window.setInterval(() => void load(), 5000);
    return () => { gone = true; window.clearInterval(id); };
  }, []);
  const conn = failed ? 'offline' : info ? 'connected' : 'connecting';
  const badge = <span class={`conn conn-${conn}`} data-testid="connection" data-state={conn}>{t('connection.' + conn)}</span>;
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
  const [lang, setLang] = useState('en');
  useEffect(() => { if (v && v.language && v.language !== lang) { setLang(v.language); void loadLanguage(v.language as 'en' | 'zh'); } }, [v && v.language]);
  if (!v) return <div class="disp"><p class="message">{t('display.offline')}</p></div>;

  const now = sync.clock.now();
  const showing = v.mode === 'live' && now ? whatShows(v, new Date(now.wall).getTime()) : null;
  const def = v.event ? definition(v.event.ruleset) : null;
  let body: preact.ComponentChildren;
  if (v.mode === 'blank') body = <p class="message" data-testid="blank">{v.message || ''}</p>;
  else if (v.mode === 'standings') body = <Standings v={v} />;
  else if (v.mode === 'last-result') body = v.last_result ? <Result r={v.last_result} v={v} show={def ? def.presentation.display.show : ['final']} /> : <p class="message">{t('display.waiting')}</p>;
  else if (showing) body = <Result r={showing} v={v} show={def ? def.presentation.display.show : ['final']} />;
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
  const now = sync.clock.now();
  if (!current.length) return <p class="message" data-testid="waiting">{t('display.waiting')}</p>;
  return (
    <div class="names" data-testid="floor">
      <span class="label" data-testid="disp-event">{props.v.event ? props.v.event.name : ''}</span>
      {current.map((c) => (
        <div class={floorClass(c)} key={c.entry} data-testid={'floor-' + c.entry}>
          <div class="name">{c.floor ? <span class="floor-tag">{floorLabel(c.floor)}</span> : null}{c.competitor.name}</div>
          <div class="sub">{[c.competitor.bib ? '#' + c.competitor.bib : '', c.competitor.team || ''].filter(Boolean).join(' · ')}</div>
          {c.timer && c.timer.start ? <div class="timer-big" data-testid="disp-timer">{formatClock(timerReading(c.timer, now) || 0, false)}</div> : null}
        </div>
      ))}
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

function Result(props: { r: DisplayResult; v: DisplayView; show: string[] }) {
  const { r, v } = props;
  const review = r.status === 'review' || r.status === 'under-review';
  const def = v.event ? definition(v.event.ruleset) : null;
  // A panel whose component is the result itself (the one score panel of a
  // ten-point ruleset, with no adjustment) would only repeat the value above.
  const deductions = r.deductions || [];
  // The head judge's adjustments of the result, where the ruleset's display shows them.
  const adjustments = props.show.includes('adjustments') ? r.adjustments || [] : [];
  const panels = (def ? def.presentation.display.panels : []).filter((p) => r.components[p.panel] !== undefined && !roundsTo(r.components[p.panel], r.value));
  return (
    <div class="result" data-testid="result" data-entry={r.entry}>
      <span class="label">{t('display.result')}{r.event ? ' · ' + r.event : ''}</span>
      <div class="name">{r.competitor.name}</div>
      <div class={`value ${review ? 'review' : ''}`} data-testid="result-value">{r.value}</div>
      {review ? <div class="rank">{t('display.under-review')}</div> : null}
      <div class="breakdown">
        {panels.map((p) => <span key={p.panel}>{p.panel}: {r.components[p.panel]}</span>)}
      </div>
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
    storageKey: 'tpz-display-' + location.host.replace(/[^a-z0-9]/gi, '_'),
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
