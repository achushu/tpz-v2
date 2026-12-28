import { useEffect, useRef, useState } from 'preact/hooks';
import { language, t, textOr } from '../../shared/i18n';
import { useStore } from '../../shared/store';
import { Button, Confirm, ConnectionBadge, LanguageSwitch, NoticeArea } from '../../shared/ui';
import { api, clearError, command, keepChange, online, openAlerts, pendingTies, state, sync, undoLast } from './org';
import { SetupPage } from './pages/setup';
import { ImportPage } from './pages/import';
import { RosterPage } from './pages/roster';
import { EventsPage } from './pages/events';
import { RingsPage } from './pages/rings';
import { OpsPage } from './pages/ops';
import { DisplayPage } from './pages/display';
import { AuditPage } from './pages/audit';
import { TimingPage } from './pages/timing';
import { ResultsPage } from './pages/results';
import { SystemPage } from './pages/system';

// The pages by what the organizer is doing: preparing the competition,
// running the day, reading its results, and looking after the server. Every
// page is one click away whatever page is open. The last group is its one
// page and needs no heading. The rulesets are a part of the
// competition's page, `setup`: `#rulesets` opens that page at them. What follows a
// page's name in the address (`#results/public`, `#events/<event key>`,
// `#audit/routine/<entry>`) is the page's own to read (20.14).
const groups: { id: string; label?: string; pages: string[] }[] = [
  { id: 'prepare', label: 'org.nav.group.prepare', pages: ['setup', 'import', 'roster', 'events', 'rings'] },
  { id: 'run', label: 'org.nav.group.run', pages: ['ops', 'timing', 'display'] },
  { id: 'results', label: 'org.nav.group.results', pages: ['results', 'audit'] },
  { id: 'system', pages: ['system'] },
];

/**
 * The page the application opens on when the address names none: where the
 * work is at the competition's status. Before judging it is the
 * competition's own page, while it runs or is paused the operations view,
 * and once it is finished the results.
 */
export function openingPage(status: string): string {
  return status === 'running' || status === 'paused' ? 'ops' : status === 'finished' ? 'results' : 'setup';
}

/** The page the address names, or '' when it names none. */
export function usePage(): [string, (p: string) => void] {
  const [page, setPage] = useState(location.hash.replace('#', ''));
  useEffect(() => {
    const on = () => setPage(location.hash.replace('#', ''));
    window.addEventListener('hashchange', on);
    on(); // the address may have changed since the page was drawn, before this listened
    return () => window.removeEventListener('hashchange', on);
  }, []);
  return [page, (p) => { location.hash = p; }];
}

export function App(props: { user: string; onSignOut: () => void }) {
  const s = useStore(state);
  useStore(language);
  const [named] = usePage();
  const live = online();
  const signOut = async () => { await api('POST', '/api/logout'); props.onSignOut(); };
  const open = s.ops && s.manage;
  const comp = s.manage ? s.manage.competition : null;
  // Chosen once, when the views arrive: a status changed afterwards (Pause in
  // the header) does not take the organizer off the page they are on.
  const opening = useRef('');
  if (open && !opening.current) opening.current = openingPage(comp ? comp.status : '');
  // The page's name ends at the first stroke; a record's identifier after it may hold more.
  const cut = named.indexOf('/');
  const first = cut < 0 ? named : named.slice(0, cut);
  const part = first === 'rulesets' ? 'rulesets' : cut < 0 ? '' : named.slice(cut + 1);
  const page = (first === 'rulesets' ? 'setup' : first) || opening.current || 'setup';
  // What waits for the organizer is flagged on the tab where it is dealt
  // with (20.15): a ring whose seats cannot run one of its events' rulesets
  // (4.3), the alerts that are open (19.5), the ties left to resolve (15.2,
  // 24.4).
  const seatsNeeded = !!s.manage && (s.manage.rings || []).some((r) => r.status === 'active' && (r.layouts || []).some((l) => !l.valid));
  const badges: Record<string, { text: string; title: string } | undefined> = {
    rings: seatsNeeded ? { text: '!', title: t('org.nav.rings.attention') } : undefined,
    ops: badge(openAlerts(s.ops), 'org.nav.ops.attention'),
    results: badge(pendingTies(s.results).total, 'org.nav.results.attention'),
  };
  return (
    <div class={`org ${live ? '' : 'offline'}`} data-testid="organizer" data-page={page}>
      <header class="org-head">
        <div class="org-bar">
          {/* The product's name leads back to the home page (20.12), as it stands at the left of that page's header. */}
          <a class="brand" href="/" data-testid="brand">{t('app.title')}</a>
          {comp ? <span class="competition" data-testid="org-competition">{comp.name}</span> : null}
          {comp ? <StatusControls status={comp.status} live={live} /> : null}
          <span class="spacer" />
          {s.undo.length ? <Button onClick={() => void undoLast()} testid="undo" disabled={!live}>{t('org.undo', { what: s.undo[s.undo.length - 1].label })}</Button> : null}
          <ConnectionBadge connection={s.connection} />
          <LanguageSwitch />
          <span class="muted">{props.user}</span>
          <Button onClick={() => void signOut()} testid="sign-out">{t('org.signout')}</Button>
        </div>
        <nav>
          {groups.map((g) => (
            <div class="nav-group" key={g.id} data-testid={'nav-group-' + g.id}>
              <span class="nav-group-name">{g.label ? t(g.label) : '\u00a0'}</span>
              <div class="nav-links">
                {g.pages.map((p) => { const b = badges[p]; return <a key={p} href={'#' + p} class={page === p ? 'on' : ''} data-testid={'nav-' + p}>{t('org.nav.' + p)}{b ? <span class="nav-badge" title={b.title} aria-label={b.title} data-testid={'nav-' + p + '-badge'}>{b.text}</span> : null}</a>; })}
              </div>
            </div>
          ))}
        </nav>
      </header>
      {!live ? <div class="offline-banner" data-testid="offline-banner">{t('org.offline')}</div> : null}
      {s.error ? <div class="error-banner" data-testid="error"><span>{s.error}</span><Button onClick={clearError}>{t('notice.dismiss')}</Button></div> : null}
      <main class="org-main">
        {!open ? <p class="muted">{t('join.opening')}</p> :
          page === 'setup' ? <SetupPage part={part} /> :
          page === 'import' ? <ImportPage /> :
          page === 'roster' ? <RosterPage /> :
          page === 'events' ? <EventsPage part={part} /> :
          page === 'rings' ? <RingsPage part={part} /> :
          page === 'ops' ? <OpsPage tab={part} /> :
          page === 'display' ? <DisplayPage /> :
          page === 'results' ? <ResultsPage tab={part} /> :
          page === 'audit' ? <AuditPage part={part} /> :
          page === 'timing' ? <TimingPage /> :
          page === 'system' ? <SystemPage /> : <SetupPage />}
      </main>
      {s.undoAsks && s.undo.length ? (
        <Confirm title={t('org.undo', { what: s.undo[s.undo.length - 1].label })} text={s.undoAsks.text} yes={t('head.confirm')} danger testid="undo-confirm"
          onYes={() => void undoLast(s.undoAsks!.agreed)} onNo={keepChange} />
      ) : null}
      <NoticeArea notices={s.notices} dismiss={(id) => sync().dismiss(id)} />
    </div>
  );
}

/** A tab's badge for a count, none for nothing. */
function badge(n: number, title: string): { text: string; title: string } | undefined {
  return n ? { text: String(n), title: t(title, { n }) } : undefined;
}

/**
 * The competition's status and the commands that change it (19.10), in the
 * header so that they are at hand on every page and stand in one place.
 * Pausing and resuming are undone by each other; finishing asks first.
 */
function StatusControls(props: { status: string; live: boolean }) {
  const [finishing, setFinishing] = useState(false);
  const set = (status: string) => void command('competition.status', 'competition', { status });
  const status = props.status;
  return (
    <span class="org-status" data-status={status}>
      <span class="status-name" data-testid="comp-status">{textOr('org.status.name.' + status, status)}</span>
      {status !== 'running' ? <Button disabled={!props.live} onClick={() => set('running')} testid="status-running">{t(status === 'setup' ? 'org.status.start' : 'org.setup.resume')}</Button> : null}
      {status === 'running' ? <Button disabled={!props.live} onClick={() => set('paused')} testid="status-paused">{t('org.setup.pause')}</Button> : null}
      {status !== 'finished' && status !== 'setup' ? <Button disabled={!props.live} onClick={() => setFinishing(true)} testid="status-finished">{t('org.setup.finish')}</Button> : null}
      {finishing ? (
        <Confirm title={t('org.status.finish.title')} text={t('org.status.finish.text')} yes={t('org.setup.finish')} testid="finish-confirm"
          onYes={() => { setFinishing(false); set('finished'); }} onNo={() => setFinishing(false)} />
      ) : null}
    </span>
  );
}
