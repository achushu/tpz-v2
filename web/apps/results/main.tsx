// The results application (task 44; 15.4–15.7, 24.8, 25.12): event and
// all-around standings, CSV downloads and a printable page. On the server
// it is live over the sync module — the organizer's copy with a session,
// the public copy for anyone once the organizer makes results public. In
// relay mode (design §10.2) the same page polls the relay's local copy of
// the feed and shows when it was last updated, marked stale past the
// relay's threshold (25.11).
import { render } from 'preact';
import { useEffect, useState } from 'preact/hooks';
import { Sync } from '../../sync/sync';
import type { Connection } from '../../sync/sync';
import { language, loadLanguage, t } from '../../shared/i18n';
import { pageVersion } from '../../shared/device';
import { Store, useStore } from '../../shared/store';
import { applyTheme } from '../../shared/theme';
import { LanguageSwitch } from '../../shared/ui';
import { ExportBar, ResultsBody } from '../../shared/results';
import type { EventStandings, ResultsView, RoutineDetail } from '../../shared/results';

const appVersion = pageVersion();
const meta = document.querySelector('meta[name="tpz-mode"]');
const relayMode = !!meta && meta.getAttribute('content') === 'relay';
let token = (() => { try { return localStorage.getItem('tpz-session') || ''; } catch { return ''; } })();

const data = new Store<ResultsView | null>(null);
// The results keep to the competition's theme (20.6), the relay's copy included (25.2).
data.subscribe((v) => applyTheme(v && v.competition ? v.competition.theme : null));
const connection = new Store<Connection>('connecting');
interface RelayState { revision: number; fetched?: string; contact?: string; stale: boolean; stale_after_s: number; last_error?: string }
const relayState = new Store<RelayState | null>(null);

async function loadDetail(entry: string): Promise<RoutineDetail | null> {
  const r = await fetch('/api/results/routine/' + encodeURIComponent(entry), { headers: token ? { Authorization: 'Bearer ' + token } : {} });
  if (!r.ok) return null;
  return (await r.json()) as RoutineDetail;
}

function Results() {
  const d = useStore(data);
  const conn = useStore(connection);
  const rs = useStore(relayState);
  useStore(language);
  const [, tick] = useState(0);
  useEffect(() => { const id = window.setInterval(() => tick((n) => n + 1), 10000); return () => window.clearInterval(id); }, []);
  const events = ((d && d.events) || []).filter((e): e is EventStandings => !!e);
  return (
    <div class="results-app" data-testid="results" data-available={d ? String(d.available) : ''} data-mode={relayMode ? 'relay' : 'server'}>
      <header class="results-head">
        <h1 data-testid="results-title">{d && d.competition ? d.competition.name : t('app.title')}</h1>
        <span class="muted">{t('results.title')}</span>
        <span class="spacer" />
        {d && d.available ? <ExportBar token={token} events={events} allAround={!!d.all_around} detail={!!d.inputs} relay={relayMode} /> : null}
        <LanguageSwitch />
        {!relayMode ? <span class={`conn conn-${conn}`} data-testid="connection" data-state={conn}>{t('connection.' + conn)}</span> : null}
      </header>
      {relayMode && rs ? (
        <div class={`updated-banner ${rs.stale ? 'stale' : ''}`} data-testid="relay-updated" data-stale={String(rs.stale)}>
          {rs.contact || rs.fetched ? t(rs.stale ? 'results.relay.stale' : 'results.relay.updated', { time: new Date(rs.contact || rs.fetched!).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) }) : t('results.relay.nothing')}
        </div>
      ) : null}
      <main class="results-main">
        {!d ? <p class="muted">{t('join.opening')}</p>
          : !d.available ? <p class="message" data-testid="not-public">{t('results.not_public')}</p>
          : <ResultsBody data={d} organizer={!!d.organizer} loadDetail={!relayMode && d.inputs ? loadDetail : undefined} />}
      </main>
      <footer class="muted small">{d && d.generated ? t('results.generated', { time: new Date(d.generated).toLocaleTimeString() }) : ''}</footer>
    </div>
  );
}

async function pollRelay(): Promise<void> {
  let revision = 0;
  for (;;) {
    try {
      const r = await fetch('/relay/state?revision=' + revision, { cache: 'no-store' });
      if (r.status === 200) {
        const s = (await r.json()) as RelayState & { feed?: ResultsView };
        revision = s.revision;
        relayState.set({ revision: s.revision, fetched: s.fetched, contact: s.contact, stale: s.stale, stale_after_s: s.stale_after_s, last_error: s.last_error });
        if (s.feed) data.set(s.feed);
        else if (!data.get()) data.set({ available: false, rings: [], events: [], recent: [] });
      } else if (r.status === 304) {
        const stale = r.headers.get('X-Relay-Stale') === 'true';
        const cur = relayState.get();
        if (cur && cur.stale !== stale) relayState.set({ ...cur, stale });
        // Refresh the contact time now and then so the banner stays truthful.
        if (!stale) { const st = await fetch('/relay/status', { cache: 'no-store' }); if (st.ok) { const s = (await st.json()) as RelayState; relayState.set(s); } }
      }
    } catch { /* the relay is away; keep what we have */ }
    await new Promise((res) => setTimeout(res, 2000));
  }
}

async function main(): Promise<void> {
  await loadLanguage(language.get());
  render(<Results />, document.getElementById('app')!);
  if (relayMode) { void pollRelay(); return; }
  // A session token left by the organizer application is used only while it
  // is still signed in; otherwise the page is the public one (15.7).
  if (token) {
    try {
      const r = await fetch('/api/session', { headers: { Authorization: 'Bearer ' + token } });
      if (!r.ok) token = '';
    } catch { token = ''; }
  }
  const wsURL = (location.protocol === 'https:' ? 'wss://' : 'ws://') + location.host + '/ws';
  const sync = new Sync({
    url: wsURL, appVersion, role: token ? 'organizer' : 'public', session: token, views: ['results'],
    storageKey: 'tpz-results-' + location.host.replace(/[^a-z0-9]/gi, '_'),
    onView: (_name, v) => data.set(v as ResultsView),
    onConnection: (c) => connection.set(c),
  });
  void sync.start();
}

void main();
